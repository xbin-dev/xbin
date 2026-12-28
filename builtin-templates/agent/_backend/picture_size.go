// picture_size.go — how large a picture among the session files is, so a
// page makes its box before its bytes are there (D417): nothing moves when
// it arrives.
//
// A picture's width and height are read from its bytes when they are at
// hand: a file that is stored carries them in its `source` (files_meta.go;
// no column of their own: an older backend reads past what it doesn't
// know). One stored before has none, and is read once it is asked for — a
// page that names it, never a walk over a run's files —, its first few KB
// alone, and remembered for as long as this process runs, by its blob (an
// object never changes).
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	pictureHead     = 4 << 10   // enough for a PNG, GIF, WebP and most JPEGs…
	pictureHeadLong = 256 << 10 // …and for a JPEG whose metadata comes first
	pictureReads    = 4         // of one page, at a time
	pictureWait     = time.Second
)

// sniffPicture is what a picture's first bytes say: its type, and its size
// as it is shown (a turned photo's sides swapped; 0 when it can't be read).
// "": none of PNG, JPEG, GIF and WebP — the rules of xbind's chat kit
// (/vendor/chat/media-model.js sniff).
func sniffPicture(b []byte) (mime string, w, h int) {
	switch {
	case len(b) >= 24 && bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png", int(binary.BigEndian.Uint32(b[16:]) & 0x7FFFFFFF), int(binary.BigEndian.Uint32(b[20:]) & 0x7FFFFFFF)
	case len(b) >= 10 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a"):
		return "image/gif", int(binary.LittleEndian.Uint16(b[6:])), int(binary.LittleEndian.Uint16(b[8:]))
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		w, h = webpSize(b)
		return "image/webp", w, h
	case bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}):
		c, err := jpeg.DecodeConfig(bytes.NewReader(b))
		switch {
		case err != nil:
			return "image/jpeg", 0, 0
		case jpegOrientation(b) >= 5:
			return "image/jpeg", c.Height, c.Width
		}
		return "image/jpeg", c.Width, c.Height
	}
	return "", 0, 0
}

// webpSize reads a WebP's canvas from its first chunk (this backend can't
// decode one: the standard library has no WebP).
func webpSize(b []byte) (w, h int) {
	if len(b) < 30 {
		return 0, 0
	}
	u24 := func(i int) int { return int(b[i]) | int(b[i+1])<<8 | int(b[i+2])<<16 }
	switch string(b[12:16]) {
	case "VP8X":
		return 1 + u24(24), 1 + u24(27)
	case "VP8L":
		return 1 + (int(b[22]&0x3F)<<8 | int(b[21])), 1 + (int(b[24]&0x0F)<<10 | int(b[23])<<2 | int(b[22]>>6))
	case "VP8 ":
		return (int(b[26]) | int(b[27])<<8) & 0x3FFF, (int(b[28]) | int(b[29])<<8) & 0x3FFF
	}
	return 0, 0
}

// sized is src saying the size of the picture data is (src as it is for
// anything else).
func (s *fileSource) sized(data []byte) *fileSource {
	_, w, h := sniffPicture(data)
	if w <= 0 || h <= 0 {
		return s
	}
	var c fileSource
	if s != nil {
		c = *s
	}
	c.W, c.H = w, h
	return &c
}

// pictureSizes remembers what was read of the files stored without one.
var pictureSizes = struct {
	sync.Mutex
	m map[string][2]int
}{m: map[string][2]int{}}

// pictureSize is the size of a session file that is a picture; read: from
// its bytes when nothing here knows it (0, 0 else).
func (ag *Agent) pictureSize(ctx context.Context, f *ReplFile, read bool) (w, h int) {
	if f.W > 0 || !f.Binary || !strings.HasPrefix(f.Mime, "image/") {
		return f.W, f.H
	}
	pictureSizes.Lock()
	got, ok := pictureSizes.m[f.Blob]
	pictureSizes.Unlock()
	if ok || !read {
		return got[0], got[1]
	}
	b, err := ag.blobHead(ctx, f.Blob, pictureHead)
	if err != nil {
		return 0, 0 // asked again with the next page
	}
	mime, w, h := sniffPicture(b)
	if mime == "image/jpeg" && w == 0 && len(b) >= pictureHead {
		if b, err = ag.blobHead(ctx, f.Blob, pictureHeadLong); err != nil {
			return 0, 0
		}
		_, w, h = sniffPicture(b)
	}
	pictureSizes.Lock()
	if len(pictureSizes.m) >= 4096 {
		clear(pictureSizes.m)
	}
	pictureSizes.m[f.Blob] = [2]int{w, h}
	pictureSizes.Unlock()
	return w, h
}

// blobHead is an object's first n bytes, or all of a shorter one.
func (ag *Agent) blobHead(ctx context.Context, path string, n int) ([]byte, error) {
	if b, ok := ag.blobCache.get(path); ok {
		return b, nil
	}
	if s, ok := ag.blobs.(interface {
		Head(ctx context.Context, path string, n int) ([]byte, error)
	}); ok {
		return s.Head(ctx, path, n)
	}
	return ag.readBlob(ctx, path)
}

// Head reads an object's first n bytes (a Range; a store that answers with
// all of it is read no further).
func (g gatewayBlobs) Head(ctx context.Context, path string, n int) ([]byte, error) {
	u, err := g.url(path)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, blobCallTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", n-1))
	resp, err := xbin.Client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("blob get: %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, int64(n)))
}

// --- the pictures a message names by path alone ------------------------------------

// A row says what its call showed the model (`images`, files_shown.go). Two
// kinds name a session file in their text alone: a person's message its
// attachments, and a call from before `images`. Their pictures, as the
// files are now, go with the row as `pictures`: [{path, version, mime,
// bytes, w, h, sha}].

// addPictures puts them on the views of msgs, rows of run id; files: which
// files each message carried. read: a size nothing knows is read from the
// file.
func (e *Engine) addPictures(ctx context.Context, id int64, msgs []*Message, views []map[string]any, files map[int64][]string, read bool) {
	named := map[int][]string{} // a view's place → the paths it names
	for i, m := range msgs {
		if p := namedPictures(m, views[i], files[m.ID]); len(p) > 0 {
			named[i] = p
		}
	}
	if len(named) == 0 {
		return
	}
	list, _ := e.db.replFiles(id)
	at := make(map[string]*ReplFile, len(list))
	for _, f := range list {
		if f.Binary && visionMimes[f.Mime] {
			at[f.Path] = f
		}
	}
	var ask []*ReplFile
	seen := map[string]bool{}
	for _, ps := range named {
		for _, p := range ps {
			if f := at[p]; f != nil && !seen[p] {
				seen[p] = true
				ask = append(ask, f)
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, pictureWait)
	defer cancel()
	var wg sync.WaitGroup
	slots := make(chan struct{}, pictureReads)
	for _, f := range ask {
		if f.W, f.H = e.ag.pictureSize(ctx, f, false); f.W > 0 || !read {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			f.W, f.H = e.ag.pictureSize(ctx, f, true)
		}()
	}
	wg.Wait()
	for i, ps := range named {
		var out []shownImage
		for _, p := range ps {
			if f := at[p]; f != nil {
				out = append(out, shownImage{Path: f.Path, Version: f.Version, Mime: f.Mime, Bytes: f.Bytes, W: f.W, H: f.H, SHA: shortSHA(f.SHA256)})
			}
		}
		if len(out) > 0 {
			views[i]["pictures"] = out
		}
	}
}

// namedPictures are the files row m names by path alone: a person's
// attachments (carried), or what a call without `images` says it showed —
// this agent's own tools alone, as the page reads them (model/shown.js).
func namedPictures(m *Message, view map[string]any, carried []string) []string {
	switch m.Role {
	case "user":
		return carried
	case "tool":
		if _, ok := view["images"]; ok || strings.HasPrefix(m.Name, "mcp:") || view["acp"] != nil {
			return nil
		}
		var c toolCall
		c.Function.Name = m.Name
		return shownImages(c, m.Content)
	}
	return nil
}

// messageEvent is messageView for the `message` event, with the pictures of
// a person's message: what is known without reading a file.
func (e *Engine) messageEvent(m *Message) map[string]any {
	v := messageView(m)
	if m.Role == "tool" && m.Name == "notify_user" { // …and how what it told stands (notify_done.go)
		e.addNotices(m.RunID, []*Message{m}, []map[string]any{v})
	}
	if m.Role != "user" || !strings.Contains(m.Content, "[attached: ") {
		return v
	}
	e.addPictures(context.Background(), m.RunID, []*Message{m}, []map[string]any{v}, map[int64][]string{m.ID: e.db.filesOfMessage(m.ID)}, false)
	return v
}

// filesOfMessage are the paths one message carried.
func (d *DB) filesOfMessage(id int64) []string {
	rows, err := d.q.Query(`SELECT path FROM message_files WHERE msg_id=? ORDER BY path`, id)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil {
			out = append(out, p)
		}
	}
	return out
}

// weighs is how long v is as the answer carries it.
func weighs(v any) int {
	b, _ := json.Marshal(v)
	return len(b)
}
