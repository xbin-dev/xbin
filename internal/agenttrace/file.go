package agenttrace

// file.go — one capture is one file, append-only: a magic line, then
// frames. A frame is its type (one byte), its payload's length (four bytes,
// big-endian) and the payload.
//
//	H  the header, IN THE CLEAR: {v, id, user, stamp, created} — whose
//	   capture it is, which a reader's key is derived for. No content.
//	M  the session's meta, sealed: provider, its name, tile, parent.
//	K  a chunk: u32 len(A) | A | B. A is sealed (its ordinal, SHA-256,
//	   kind, encoding, length, UTF-16 units and what it says of itself),
//	   B is sealed and bound to the hash (a flag byte — 0 raw, 1 deflated —
//	   then the bytes). A loader opens every A and no B: content is opened
//	   only when it is read.
//	C  a call, sealed: its timing, attempts, answer, and its two recipes
//	   (client, upstream) as edits of an earlier call's.
//	E  an event, sealed: a sub-agent session began, the session ended.
//	G  a gap, IN THE CLEAR: {n, why} — calls that were numbered and not
//	   kept (the vault was sealed, capture fell behind). Numbers and a
//	   reason only.
//	X  chunks the cap dropped, sealed: their ordinals.
//
// A crash leaves at most a torn last frame: a loader stops at the first
// frame that does not read whole, and the next write cuts it off.

import (
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const magic = "XBTRACE1\n"

// The frame types.
const (
	frHeader = 'H'
	frMeta   = 'M'
	frChunk  = 'K'
	frCall   = 'C'
	frEvent  = 'E'
	frGap    = 'G'
	frEvict  = 'X'
)

// maxFrame bounds one frame's payload a loader takes: a chunk is at most a
// request's 32 MiB, sealed and with its header.
const maxFrame = 40 << 20

// header is the H frame.
type header struct {
	V       int    `json:"v"`
	ID      string `json:"id"`
	User    string `json:"user"`  // the connector's name of the person ("owner": the root token's)
	Stamp   int64  `json:"stamp"` // their account's creation stamp (0: the root token, or not known)
	Created int64  `json:"created"`
}

// meta is the M frame.
type meta struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Tile     string `json:"tile"`
	Parent   string `json:"parent,omitempty"`
	ToolCall string `json:"toolCall,omitempty"`
}

// chunkHead is a K frame's A part.
type chunkHead struct {
	Ord   int      `json:"o"`
	H     string   `json:"h"`
	Kind  string   `json:"k"`
	Enc   string   `json:"e"`
	N     int      `json:"n"`
	Units int      `json:"u"`
	Meta  partMeta `json:"m"`
}

// event is an E frame.
type event struct {
	T     string `json:"t"` // "child" | "closed"
	At    int64  `json:"at"`
	ID    string `json:"id,omitempty"`    // child: its session
	Prov  string `json:"prov,omitempty"`  // child: its provider
	Tile  string `json:"tile,omitempty"`  // child: its tile
	Tool  string `json:"tool,omitempty"`  // child: the tool call that started it
	Title string `json:"title,omitempty"` // closed: the session's name then
	Kept  bool   `json:"kept,omitempty"`  // closed: a history entry was saved
}

// gap is a G frame.
type gap struct {
	N   []int  `json:"n"`
	Why string `json:"why"`
}

// The reasons of a gap.
const (
	gapSealed = "sealed" // the vault was sealed
	gapBehind = "behind" // capture fell behind, or failed to write
)

// frame appends one frame to buf.
func frame(buf *bytes.Buffer, typ byte, payload ...[]byte) {
	n := 0
	for _, p := range payload {
		n += len(p)
	}
	var h [5]byte
	h[0] = typ
	binary.BigEndian.PutUint32(h[1:], uint32(n))
	buf.Write(h[:])
	for _, p := range payload {
		buf.Write(p)
	}
}

// chunkFrame is a K frame's payload: u32 len(A) | A | B; at is where B
// starts within the payload.
func chunkPayload(a, b []byte) ([]byte, int) {
	p := make([]byte, 4, 4+len(a)+len(b))
	binary.BigEndian.PutUint32(p, uint32(len(a)))
	p = append(append(p, a...), b...)
	return p, 4 + len(a)
}

// pack is a chunk's B plaintext: deflated when that is worth it (a KiB and
// more that shrinks).
func pack(b []byte) []byte {
	if len(b) >= 1024 {
		var z bytes.Buffer
		z.WriteByte(1)
		w, _ := flate.NewWriter(&z, flate.BestSpeed)
		_, _ = w.Write(b)
		_ = w.Close()
		if z.Len() < len(b)*9/10 {
			return z.Bytes()
		}
	}
	out := make([]byte, 1+len(b))
	copy(out[1:], b)
	return out
}

func unpack(p []byte, n int) ([]byte, error) {
	if len(p) == 0 {
		return nil, errors.New("an empty chunk")
	}
	switch p[0] {
	case 0:
		return p[1:], nil
	case 1:
		out := make([]byte, 0, n)
		r := flate.NewReader(bytes.NewReader(p[1:]))
		defer r.Close()
		var buf bytes.Buffer
		buf.Grow(n)
		if _, err := io.Copy(&buf, io.LimitReader(r, int64(n)+1)); err != nil {
			return nil, err
		}
		out = append(out, buf.Bytes()...)
		if len(out) != n {
			return nil, errors.New("a chunk inflated to another length")
		}
		return out, nil
	}
	return nil, fmt.Errorf("a chunk of an unknown packing %d", p[0])
}

// rawFrame is one frame as a loader meets it.
type rawFrame struct {
	typ     byte
	off     int64  // the frame's first byte
	payload []byte // nil for K: its A alone is in a
	a       []byte // K: A
	bOff    int64  // K: where B starts in the file
	bLen    int    // K: its length
	end     int64  // after the frame
}

// readFrames reads path's frames in order, telling each to fn, and
// answers where the last whole frame ends (the size a writer cuts the file
// back to). B parts are skipped, not read.
func readFrames(path string, fn func(rawFrame) error) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64<<10)
	m := make([]byte, len(magic))
	if _, err := io.ReadFull(r, m); err != nil || string(m) != magic {
		return 0, errors.New("not a capture file")
	}
	off := int64(len(magic))
	for {
		var h [5]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return off, nil // the end, or a torn frame header
		}
		n := int64(binary.BigEndian.Uint32(h[1:]))
		if n > maxFrame {
			return off, nil
		}
		fr := rawFrame{typ: h[0], off: off, end: off + 5 + n}
		if h[0] == frChunk {
			var l [4]byte
			if n < 4 {
				return off, nil
			}
			if _, err := io.ReadFull(r, l[:]); err != nil {
				return off, nil
			}
			la := int64(binary.BigEndian.Uint32(l[:]))
			if la > n-4 {
				return off, nil
			}
			fr.a = make([]byte, la)
			if _, err := io.ReadFull(r, fr.a); err != nil {
				return off, nil
			}
			fr.bOff, fr.bLen = off+5+4+la, int(n-4-la)
			if d, err := r.Discard(fr.bLen); err != nil || d != fr.bLen {
				return off, nil
			}
		} else {
			fr.payload = make([]byte, n)
			if _, err := io.ReadFull(r, fr.payload); err != nil {
				return off, nil
			}
		}
		if err := fn(fr); err != nil {
			return off, err
		}
		off = fr.end
	}
}

// readAt reads n bytes of path at off.
func readAt(path string, off int64, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, n)
	if _, err := f.ReadAt(b, off); err != nil {
		return nil, err
	}
	return b, nil
}

// appendFrames writes buf at the end of path (made with its magic when it
// does not exist yet), first cutting the file back to size — a torn frame
// a crash left goes. It answers the file's new size and where buf landed.
func appendFrames(path string, size int64, buf []byte) (newSize, at int64, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return size, 0, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return size, 0, err
	}
	defer f.Close()
	if size == 0 {
		if err := f.Truncate(0); err != nil {
			return size, 0, err
		}
		if _, err := f.WriteAt([]byte(magic), 0); err != nil {
			return size, 0, err
		}
		size = int64(len(magic))
	} else if fi, err := f.Stat(); err == nil && fi.Size() != size {
		if err := f.Truncate(size); err != nil {
			return size, 0, err
		}
	}
	if _, err := f.WriteAt(buf, size); err != nil {
		_ = f.Truncate(size) // nothing half-written stays
		return size, 0, err
	}
	return size + int64(len(buf)), size, nil
}

// errStop ends a readFrames walk early.
var errStop = errors.New("stop")

// readHeader is path's H frame.
func readHeader(path string) (header, error) {
	var h header
	found := false
	_, err := readFrames(path, func(fr rawFrame) error {
		if fr.typ != frHeader {
			return errors.New("a capture file that does not begin with its header")
		}
		found = true
		if err := json.Unmarshal(fr.payload, &h); err != nil {
			return err
		}
		return errStop
	})
	if err != nil && !errors.Is(err, errStop) {
		return h, err
	}
	if !found || h.V != 1 || h.ID == "" {
		return h, errors.New("a capture file without its header")
	}
	return h, nil
}
