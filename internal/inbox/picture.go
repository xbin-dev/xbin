package inbox

// picture.go — the picture a tile sent with a notification (D438,
// docs/protocol/notifications.md §Pictures): xbind's own small encoding of
// it (internal/picture Small; the push plane made it), kept beside its row
// and deleted with it, at most maxPictures of a person's. Its person reads
// it by the row (PictureOf: GET /notifications/{id}/picture).
//
// The extension that draws a notification on a phone has no session, so a
// pushed one gets a link (linkPicture), which opens these bytes to whoever
// holds it and says nothing else (LinkedPicture: GET /push/picture/{token},
// open to the internet by design): 32 random bytes, made for one send of one
// notification, for a day. Kept is the token's SHA-256, so the store opens
// nothing; beside it a second index by when each ends, so that those that
// have are deleted as new ones are made, and nothing else is looked at.

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Person is who a notification's picture shows.
type Person struct {
	Name string `json:"name"`
}

// Picture is a picture as xbind encoded it.
type Picture struct {
	Mime string // image/png | image/jpeg
	Data []byte
}

// Serve answers with p; cache is its Cache-Control. Opened as a page it is a
// picture, and nothing runs.
func (p *Picture) Serve(w http.ResponseWriter, cache string) {
	h := w.Header()
	h.Set("Content-Type", p.Mime)
	h.Set("Content-Length", strconv.Itoa(len(p.Data)))
	h.Set("Cache-Control", cache)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(p.Data)
}

const (
	maxPictures = 400            // a person's; past it the oldest notification's goes
	linkFor     = 24 * time.Hour // how long a link opens its picture
	linkBytes   = 32             // of a token
)

var (
	bPics     = []byte("pics")
	bPicLinks = []byte("piclinks")
	bPicEnds  = []byte("piclinkends")
)

// picturePath is where r's person reads its picture: another path for each
// send, so an answer never changes.
func picturePath(r *Row) string {
	return "/api/xbin/notifications/" + url.PathEscape(r.ID) + "/picture?c=" + strconv.Itoa(r.Count)
}

// The first byte of a kept picture: what the rest is.
var picMimes = map[byte]string{'p': "image/png", 'j': "image/jpeg"}

func (x *Picture) encode() []byte {
	kind := byte('p')
	if x.Mime == picMimes['j'] {
		kind = 'j'
	}
	return append([]byte{kind}, x.Data...)
}

func decodePicture(raw []byte) *Picture {
	if len(raw) < 2 || picMimes[raw[0]] == "" {
		return nil
	}
	return &Picture{Mime: picMimes[raw[0]], Data: bytes.Clone(raw[1:])}
}

// putPicture keeps x as row id's picture, or drops an earlier send's (nil).
func (p *person) putPicture(id string, x *Picture) error {
	if x == nil {
		return p.dropPicture(id)
	}
	b, err := p.b.CreateBucketIfNotExists(bPics)
	if err != nil {
		return err
	}
	if err := b.Put([]byte(id), x.encode()); err != nil {
		return err
	}
	var ids [][]byte
	c := b.Cursor()
	for k, _ := c.First(); k != nil; k, _ = c.Next() {
		ids = append(ids, bytes.Clone(k))
	}
	for ; len(ids) > maxPictures; ids = ids[1:] { // (ids sort in creation order)
		if err := b.Delete(ids[0]); err != nil {
			return err
		}
	}
	return nil
}

func (p *person) dropPicture(id string) error {
	b := p.b.Bucket(bPics)
	if b == nil || b.Get([]byte(id)) == nil {
		return nil
	}
	return b.Delete([]byte(id))
}

// prunePictures drops the pictures whose row is gone: an older xbind deletes
// rows and knows of none.
func (p *person) prunePictures() error {
	b := p.b.Bucket(bPics)
	if b == nil {
		return nil
	}
	var gone [][]byte
	c := b.Cursor()
	for k, _ := c.First(); k != nil; k, _ = c.Next() {
		if p.live.Get(k) == nil && p.hist.Get(k) == nil {
			gone = append(gone, bytes.Clone(k))
		}
	}
	for _, k := range gone {
		if err := b.Delete(k); err != nil {
			return err
		}
	}
	return nil
}

// PictureOf is the picture of user's row id; nil: it has none, or isn't
// theirs.
func (s *Store) PictureOf(user, id string) *Picture {
	if s == nil || !validID(id) {
		return nil
	}
	var out *Picture
	_ = s.viewDB(func(tx *bolt.Tx) error {
		if p := s.personR(tx, user); p != nil {
			out = p.picture(id)
		}
		return nil
	})
	return out
}

func (p *person) picture(id string) *Picture {
	r := p.get(id)
	b := p.b.Bucket(bPics)
	if r == nil || r.Picture == "" || b == nil {
		return nil
	}
	return decodePicture(b.Get([]byte(id)))
}

// picLink is what a link opens: one send of one row.
type picLink struct {
	User  string `json:"u"`
	Row   string `json:"r"`
	Count int    `json:"c"`
	Until int64  `json:"t"` // unix s
}

func linkKey(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// linkPicture makes r's link, and deletes the links that have ended.
func (p *person) linkPicture(r *Row) (string, error) {
	links, err := p.tx.CreateBucketIfNotExists(bPicLinks)
	if err != nil {
		return "", err
	}
	ends, err := p.tx.CreateBucketIfNotExists(bPicEnds)
	if err != nil {
		return "", err
	}
	for {
		k, _ := ends.Cursor().First()
		if len(k) < 8 || int64(binary.BigEndian.Uint64(k)) > p.now {
			break
		}
		if err := links.Delete(k[8:]); err != nil {
			return "", err
		}
		if err := ends.Delete(k); err != nil {
			return "", err
		}
	}
	var raw [linkBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	l := picLink{User: p.user, Row: r.ID, Count: r.Count, Until: p.now + int64(linkFor/time.Second)}
	v, err := json.Marshal(&l)
	if err != nil {
		return "", err
	}
	key := linkKey(token)
	if err := links.Put(key, v); err != nil {
		return "", err
	}
	return token, ends.Put(append(binary.BigEndian.AppendUint64(nil, uint64(l.Until)), key...), nil)
}

// LinkedPicture is what token opens; nil for one that is unknown, malformed
// or over, whose row is gone or was sent again since — which of them, the
// caller can't tell and must not say.
func (s *Store) LinkedPicture(token string) *Picture {
	if s == nil || len(token) != base64.RawURLEncoding.EncodedLen(linkBytes) {
		return nil
	}
	var out *Picture
	_ = s.viewDB(func(tx *bolt.Tx) error {
		if tx == nil {
			return nil
		}
		b := tx.Bucket(bPicLinks)
		if b == nil {
			return nil
		}
		var l picLink
		if v := b.Get(linkKey(token)); v == nil || json.Unmarshal(v, &l) != nil || s.o.Now().Unix() >= l.Until {
			return nil
		}
		if p := s.personR(tx, l.User); p != nil {
			if r := p.get(l.Row); r != nil && r.Count == l.Count {
				out = p.picture(l.Row)
			}
		}
		return nil
	})
	return out
}
