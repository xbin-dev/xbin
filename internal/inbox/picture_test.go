package inbox

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/auth"
)

func pic(s string) *Picture { return &Picture{Mime: "image/jpeg", Data: []byte(s)} }

// A picture is its person's to read, by its row; a new send has its own or
// none, and it goes with the row.
func TestPictureOfARow(t *testing.T) {
	r := newStore(t, nil)
	a := r.add(Note{User: "alice", Title: "a", Ref: "k", Picture: pic("one"), Person: "Ann"})
	row := r.row("alice", a.ID)
	if row.Picture != "/api/xbin/notifications/"+a.ID+"/picture?c=1" || row.Person == nil || row.Person.Name != "Ann" {
		t.Fatalf("the row: %+v", row)
	}
	if p := r.s.PictureOf("alice", a.ID); p == nil || p.Mime != "image/jpeg" || string(p.Data) != "one" {
		t.Fatalf("hers: %+v", p)
	}
	if p := r.s.PictureOf("bob", a.ID); p != nil {
		t.Fatal("bob reads alice's picture")
	}
	r.add(Note{User: "alice", Title: "b", Ref: "k", Picture: &Picture{Mime: "image/png", Data: []byte("two")}})
	if p, row := r.s.PictureOf("alice", a.ID), r.row("alice", a.ID); string(p.Data) != "two" || p.Mime != "image/png" || !strings.HasSuffix(row.Picture, "?c=2") || row.Person != nil {
		t.Fatalf("a new send's: %+v %+v", p, row)
	}
	r.add(Note{User: "alice", Title: "c", Ref: "k"})
	if p, row := r.s.PictureOf("alice", a.ID), r.row("alice", a.ID); p != nil || row.Picture != "" {
		t.Fatalf("a send without one: %+v %+v", p, row)
	}
}

// The route answers its person's own session alone; its bytes are named what
// they are and can run nothing.
func TestPictureRoute(t *testing.T) {
	r := newStore(t, nil)
	m := r.mux()
	m.HandleFunc("GET /notifications/{id}/picture", r.s.APIPicture)
	a := r.add(Note{User: "alice", Title: "a", Picture: pic("bytes")})
	get := func(p auth.Principal, id string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/notifications/"+id+"/picture?c=1", nil)
		m.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		return w
	}
	w := get(pAlice, a.ID)
	if w.Code != 200 || w.Body.String() != "bytes" || w.Header().Get("Content-Type") != "image/jpeg" || w.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!strings.HasPrefix(w.Header().Get("Cache-Control"), "private,") {
		t.Fatalf("alice: %d %q %v", w.Code, w.Body, w.Header())
	}
	for name, p := range map[string]auth.Principal{
		"her tile's frame":      {UserID: "alice", Component: "apps/cal", Via: "frame"},
		"an admin viewing her":  {UserID: "alice", Impersonator: "root", Via: "session"},
		"her workspace agent":   {UserID: "alice", Agent: "xbin/wsagent", Via: "delegate"},
		"nobody":                {},
		"the tile that sent it": {Component: "apps/cal", Via: "instance"},
	} {
		if w := get(p, a.ID); w.Code != 403 {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	for _, id := range []string{"n_00000000000000000000", "x", r.add(Note{User: "alice", Title: "none"}).ID, r.add(Note{User: "bob", Title: "b", Picture: pic("b")}).ID} {
		if w := get(pAlice, id); w.Code != 404 {
			t.Errorf("%s: %d", id, w.Code)
		}
	}
}

// A link opens one send's picture for a day, and nothing else: not a guess,
// not after its row, its send or the picture is gone. The store holds no
// token, and what is over is deleted as new ones are made.
func TestPictureLink(t *testing.T) {
	r := newStore(t, nil)
	gate := PendingPush(1, r.c.now().Unix())
	add := func(ref string) Result {
		return r.add(Note{User: "alice", Title: "a", Ref: ref, Picture: pic("p " + ref), Push: &gate})
	}
	a, b := add("a"), add("b")
	if len(a.PictureLink) != 43 || a.PictureLink == b.PictureLink {
		t.Fatalf("links: %q %q", a.PictureLink, b.PictureLink)
	}
	if p := r.s.LinkedPicture(a.PictureLink); p == nil || string(p.Data) != "p a" {
		t.Fatalf("a's: %+v", p)
	}
	for _, bad := range []string{"", "x", strings.Repeat("A", 43), strings.Repeat("A", 44), a.ID, a.PictureLink[:42], a.PictureLink + "=", strings.ToUpper(a.PictureLink)} {
		if r.s.LinkedPicture(bad) != nil {
			t.Errorf("%q opens something", bad)
		}
	}
	// sent again: the old link shows nothing of the new
	a2 := add("a")
	if r.s.LinkedPicture(a.PictureLink) != nil || r.s.LinkedPicture(a2.PictureLink) == nil {
		t.Fatal("the link of an earlier send")
	}
	// one that isn't pushed has none
	if res := r.add(Note{User: "alice", Title: "q", Level: Quiet, Read: true, Picture: pic("q"), Push: &gate}); res.PictureLink != "" {
		t.Fatalf("not pushed: %q", res.PictureLink)
	}
	// the token is nowhere in the store
	r.s.dbp.Load().Sync()
	raw, err := os.ReadFile(filepath.Join(r.dir, "inbox.db"))
	if err != nil || bytes.Contains(raw, []byte(a2.PictureLink)) {
		t.Fatalf("the store has the token (%v)", err)
	}
	// the last second of its day, and after
	r.c.add(24*time.Hour - time.Second)
	if r.s.LinkedPicture(b.PictureLink) == nil {
		t.Fatal("within the day")
	}
	r.c.add(time.Second)
	if r.s.LinkedPicture(b.PictureLink) != nil {
		t.Fatal("after its day")
	}
	c := add("c") // …which also deletes what is over
	count := func(b []byte) (n int) {
		_ = r.s.viewDB(func(tx *bolt.Tx) error {
			return tx.Bucket(b).ForEach(func(k, v []byte) error {
				n++
				if len(v) == 0 && int64(binary.BigEndian.Uint64(k)) <= r.c.now().Unix() {
					t.Error("one that is over is still there")
				}
				return nil
			})
		})
		return n
	}
	if l, e := count(bPicLinks), count(bPicEnds); l != 1 || e != 1 {
		t.Fatalf("%d links, %d ends", l, e)
	}
	// its person gone
	if err := r.s.ForgetUser("alice"); err != nil || r.s.LinkedPicture(c.PictureLink) != nil {
		t.Fatalf("after the account went (%v)", err)
	}
}

// A person's pictures are bounded, the newest kept; and those an older xbind
// left behind when it deleted their rows go with the day's sweep.
func TestPicturesAreBounded(t *testing.T) {
	r := newStore(t, func(o *Options) {
		o.Budgets.Quiet, o.Budgets.Normal = Rate{}, Rate{Per: 1e6, Window: time.Hour, Burst: 1e6}
		o.Limits = Limits{Live: 1000, History: 1000, ReadTTL: 7 * 24 * time.Hour, HistoryTTL: 30 * 24 * time.Hour}
	})
	var ids []string
	for i := range maxPictures + 3 {
		ids = append(ids, r.add(Note{User: "alice", Title: "x", Picture: pic(fmt.Sprint(i))}).ID)
	}
	if r.s.PictureOf("alice", ids[2]) != nil || r.s.PictureOf("alice", ids[3]) == nil || r.s.PictureOf("alice", ids[len(ids)-1]) == nil {
		t.Fatal("the newest are kept")
	}
	kept := func() (n int) {
		_ = r.s.viewDB(func(tx *bolt.Tx) error {
			return tx.Bucket(personKey("alice")).Bucket(bPics).ForEach(func(_, _ []byte) error { n++; return nil })
		})
		return n
	}
	if n := kept(); n != maxPictures {
		t.Fatalf("%d kept", n)
	}
	_ = r.s.updateDB(func(tx *bolt.Tx) error { // as an older xbind deletes a row
		return tx.Bucket(personKey("alice")).Bucket(bLive).Delete([]byte(ids[len(ids)-1]))
	})
	r.state("alice", OpDismiss, ViaWeb, ids[0]) // (a history, so the day's sweep runs)
	r.c.add(25 * time.Hour)
	_ = r.counts("alice")
	if n := kept(); n != maxPictures-1 {
		t.Fatalf("%d after the sweep", n)
	}
}
