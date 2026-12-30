package main

// The format of a volume (gocryptfs, version 2), as far as the judge needs it:
// which blocks of a state can't be read, and what the same cut would have left
// without encryption.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"golang.org/x/crypto/scrypt"
)

// A file begins with a header, which has the file's ID, then come its blocks,
// each with 32 bytes more on the disk than it holds.
const (
	headerSize  = 18
	plainBlock  = 4096
	cipherBlock = plainBlock + overhead
	overhead    = 32
)

// volume opens the blocks of one volume.
type volume struct{ gcm cipher.AEAD }

// openVolume takes the content of its gocryptfs.conf.
func openVolume(conf []byte) (*volume, error) {
	var c struct {
		EncryptedKey []byte
		ScryptObject struct {
			Salt            []byte
			N, R, P, KeyLen int
		}
		FeatureFlags []string
	}
	if err := json.Unmarshal(conf, &c); err != nil {
		return nil, err
	}
	for _, f := range []string{"HKDF", "GCMIV128"} {
		if !slices.Contains(c.FeatureFlags, f) {
			return nil, fmt.Errorf("gocryptfs.conf: a volume without %s", f)
		}
	}
	outer, err := scrypt.Key([]byte(password), c.ScryptObject.Salt, c.ScryptObject.N, c.ScryptObject.R, c.ScryptObject.P, c.ScryptObject.KeyLen)
	if err != nil {
		return nil, err
	}
	v := &volume{}
	if v.gcm, err = gcmOf(outer); err != nil {
		return nil, err
	}
	master, ok := v.block(c.EncryptedKey, 0, nil)
	if !ok {
		return nil, errors.New("gocryptfs.conf: the key can't be opened")
	}
	v.gcm, err = gcmOf(master)
	return v, err
}

func gcmOf(key []byte) (cipher.AEAD, error) {
	k, err := hkdf.Key(sha256.New, key, nil, "AES-GCM file content encryption", 32)
	if err != nil {
		return nil, err
	}
	a, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithNonceSize(a, 16)
}

// block is what block n of the file id holds; false when it can't be read. A
// block of zeros is a hole.
func (v *volume) block(b []byte, n int, id []byte) ([]byte, bool) {
	if len(b) < overhead {
		return nil, false
	}
	if len(b) == cipherBlock && bytes.Equal(b, zeroBlock[:]) {
		return make([]byte, plainBlock), true
	}
	p, err := v.gcm.Open(nil, b[:16], b[16:], append(binary.BigEndian.AppendUint64(nil, uint64(n)), id...))
	return p, err == nil
}

var zeroBlock [cipherBlock]byte

// idOf is the ID in a file's header; nil when there is no whole one.
func idOf(b []byte) []byte {
	if len(b) < headerSize || b[0] != 0 || b[1] != 2 || bytes.Equal(b[2:headerSize], zeroBlock[2:headerSize]) {
		return nil
	}
	return b[2:headerSize]
}

// blockAt is block n of a file's bytes, cut where they end.
func blockAt(b []byte, n int) []byte {
	from := headerSize + n*cipherBlock
	return b[from:min(from+cipherBlock, len(b))]
}

// blocksIn is how many blocks a file of so many bytes has.
func blocksIn(size int) int { return (size - headerSize + cipherBlock - 1) / cipherBlock }

// broken lists what can't be read in the files of a state: "journal, first
// block" and the like.
func (c *cutter) broken(files []stateFile) []string {
	var out []string
	say := func(s string) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for i := range files {
		f := &files[i]
		role := c.roles[f.num]
		if role.part == "folder" || role.part == "volume" || role.part == "program" || f.size == 0 {
			continue
		}
		b := f.bytes(nil)
		id := idOf(b)
		if id == nil {
			say(role.part + ", header")
			continue
		}
		for n := range blocksIn(len(b)) {
			if _, ok := c.r.volume.block(blockAt(b, n), n, id); !ok {
				say(role.part + map[bool]string{true: ", first block", false: ", later block"}[n == 0])
			}
		}
	}
	if len(out) == 0 {
		out = []string{"nothing"}
	}
	return out
}

// plainly is what the same cut may leave without encryption: the databases with
// their journals and logs, by path. A block that can't be read here would be
// there in some version, from the oldest that a part of it comes from to the
// newest. The first answer has all of them as new as they can be, the next has
// each one version older, if there is one, and so on.
func (c *cutter) plainly(files []stateFile) (twins []map[string][]byte) {
	for back, more := 0, true; more; back++ {
		more = false
		twin := map[string][]byte{}
		for i := range files {
			if role := c.roles[files[i].num]; role.db >= 0 && role.part != "shm" {
				b, m := c.plainFile(&files[i], back)
				twin[role.name], more = b, more || m
			}
		}
		twins = append(twins, twin)
	}
	return twins
}

// plainFile is one file of such an answer; more: it could go further back.
func (c *cutter) plainFile(f *stateFile, back int) (out []byte, more bool) {
	b := f.bytes(nil)
	id := idOf(b)
	if id == nil {
		id = c.lostID(f.num, b)
	}
	for n := range blocksIn(len(b)) {
		raw := blockAt(b, n)
		p, ok := c.r.volume.block(raw, n, id)
		if !ok {
			w, m := c.written(f.num, headerSize+n*cipherBlock, raw, back)
			p, _ = c.r.volume.block(w, n, id)
			more = more || m
		}
		piece := make([]byte, max(0, len(raw)-overhead)) // the length is the state's, and zeros what isn't there
		copy(piece, p)
		out = append(out, piece...)
	}
	return out, more
}

// writes is what was ever written to a file at the offset at and behind it.
func (c *cutter) writes(file, at int) (ws [][]byte) {
	for _, l := range [][]op{c.r.base, c.r.ops} {
		for i := range l {
			if o := &l[i]; o.kind == opWrite && o.file == file && int(o.off) <= at && at < int(o.off)+len(o.data) {
				ws = append(ws, o.data[at-int(o.off):])
			}
		}
	}
	return ws
}

// lostID is the ID of a file whose header isn't there: one that it was given
// and that opens a block of it. nil: there is none, or nothing to open.
func (c *cutter) lostID(file int, b []byte) []byte {
	ws := c.writes(file, 0)
	for i := len(ws) - 1; i >= 0; i-- {
		id := idOf(ws[i])
		for n := range blocksIn(len(b)) {
			raw := blockAt(b, n)
			if _, ok := c.r.volume.block(raw, n, id); ok && id != nil && !bytes.Equal(raw, zeroBlock[:]) {
				return id
			}
		}
	}
	return nil
}

// written is a block as it was written whole, of which a state has only parts:
// raw, at the offset at of the file. Each sector of it comes from some write.
// The answer is the newest of these writes, or the one back before it, but none
// before the oldest of these; more: there are older ones. nil: nothing was
// written before.
func (c *cutter) written(file, at int, raw []byte, back int) (whole []byte, more bool) {
	ws := c.writes(file, at)
	for i := range ws {
		ws[i] = ws[i][:min(len(ws[i]), cipherBlock)]
	}
	oldest, newest := len(ws), -1
	for from := 0; from < len(raw); {
		to := min((at+from)/sector*sector+sector-at, len(raw))
		k := len(ws) - 1
		for ; k >= 0; k-- {
			w := make([]byte, len(raw))
			copy(w, ws[k])
			if bytes.Equal(w[from:to], raw[from:to]) {
				break
			}
		}
		oldest, newest = min(oldest, k), max(newest, k)
		from = to
	}
	k := max(oldest, newest-back)
	if k < 0 {
		return nil, false
	}
	return ws[k], k > oldest
}
