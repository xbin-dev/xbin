package push

// picture.go — a tile's own picture on its notification (D438,
// docs/protocol/notifications.md §Pictures): POST /notify's `picture`, the
// bytes or a path of the tile's own API, and `person`, whom it shows. What
// is sent is a stranger's file as often as not (an email's sender's), so it
// is hostile: internal/picture reads what it is from its first bytes and
// holds it to its bounds before anything decodes it, and what is kept is
// xbind's own encoding of the pixels. One that can't be used is left out and
// the sender told why: a picture never costs a notification.
//
// And the link by which a phone's notification extension, which has no
// session, fetches one (APIPicture: GET /push/picture/{token}): open to the
// internet by design. The threat model stands in the docs page; in short,
// the token is the only thing a caller can say and it names nothing, every
// refusal is one answer, and how often anyone may ask is bounded before a
// token is looked at.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/picture"
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	pictureSide = 128             // what is kept fits in this square
	pictureWait = 3 * time.Second // …a path of the tile's own API has this long to answer
	maxDecoding = 2               // pictures decoded at once (picture.Small bounds each one's memory and time)
	maxPerson   = 80              // characters of a name
	// maxNotifyBody is POST /notify's body: a picture past what is taken still
	// gets its notification through, up to here.
	maxNotifyBody = 4 << 20
)

// Pictures is what a tile's picture needs of the rest of xbind (boot).
type Pictures struct {
	// Get is GET path, a path of p's own tile's API (util.TileAPIPath), as p:
	// the status its backend answered (0: it didn't in time) and at most max
	// bytes of the body.
	Get func(ctx context.Context, p auth.Principal, path string, max int) (status int, body []byte)
	// ClientIP is whose request r is, for the link's rate. nil: the peer's.
	ClientIP func(r *http.Request) string
}

// takePicture is the picture f names, as xbind keeps it, for a notification
// p's tile sends; nil without one, or with why it is left out: a sentence
// for the tile's author, which says nothing of the notification (NotifyHint
// shows it to who builds the tile).
func (s *Service) takePicture(ctx context.Context, p auth.Principal, tile string, f notifyFields) (*inbox.Picture, string) {
	if f.Picture == "" {
		return nil, ""
	}
	left := func(format string, a ...any) (*inbox.Picture, string) {
		return nil, "The picture was left out: " + fmt.Sprintf(format, a...) + "."
	}
	src, err := []byte(nil), error(nil)
	if head, data, ok := strings.Cut(f.Picture, ","); strings.HasPrefix(f.Picture, "data:") {
		switch {
		case !ok || !strings.HasSuffix(head, ";base64"):
			return left("its data: URL isn't base64 (data:image/png;base64,…)")
		case len(data) > picture.SmallBytes*3/2:
			return left("it is over %d KB", picture.SmallBytes>>10)
		}
		if src, err = picture.Decode([]byte(data)); err != nil {
			return left("its base64 is broken")
		}
	} else {
		path, ok := util.TileAPIPath(f.Picture, tile, s.o.Acts.known())
		switch {
		case !ok:
			return left("it is neither a data: URL nor a path of this tile's own API (/api/%s/…)", tile)
		case s.o.Pictures.Get == nil:
			return left("this xbind reads none from a tile")
		}
		get, cancel := context.WithTimeout(ctx, pictureWait)
		defer cancel()
		status, body := s.o.Pictures.Get(get, p, path, picture.SmallBytes+1)
		switch {
		case status == 0:
			return left("its path didn't answer within %d seconds", int(pictureWait/time.Second))
		case status != http.StatusOK:
			return left("its path answered %d", status)
		}
		src = body
	}
	select {
	case s.decoding <- struct{}{}:
		defer func() { <-s.decoding }()
	case <-ctx.Done():
		return left("the request ended")
	case <-s.done:
		return left("xbind is stopping")
	}
	out, mime, err := picture.Small(ctx, src, pictureSide)
	if err != nil {
		return left("%v", err)
	}
	return &inbox.Picture{Mime: mime, Data: out}, ""
}

// personName is whom f's picture shows, as it can be shown: one line, no
// character that hides or reorders the rest, at most maxPerson of them.
func (f notifyFields) personName() string {
	if f.Person == nil {
		return ""
	}
	n := strings.Map(func(r rune) rune {
		switch {
		case r == '\u200c' || r == '\u200d': // (joiners some scripts and emoji need)
			return r
		case unicode.IsSpace(r):
			return ' '
		case r == utf8.RuneError || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Cs):
			return -1
		}
		return r
	}, f.Person.Name)
	return cut(strings.Join(strings.Fields(n), " "), maxPerson)
}

// ---- the link ----

// PictureLinkPath is the link's route, the token after it.
const PictureLinkPath = "/push/picture/"

// noPicture is every refusal of the link's: unknown, malformed, over, its
// row or its picture gone.
var noPicture = []byte(`{"error":"no such picture"}` + "\n")

// APIPicture is GET /push/picture/{token}, for whoever asks: the picture the
// token opens, or the one refusal.
func (s *Service) APIPicture(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	addr := r.RemoteAddr
	if s.o.Pictures.ClientIP != nil {
		addr = s.o.Pictures.ClientIP(r)
	}
	if ok, wait := s.links.allow(addr); !ok {
		tooMany(w, wait, "too many pictures asked for; try later")
		return
	}
	if p := s.o.Inbox.LinkedPicture(r.PathValue("token")); p != nil {
		p.Serve(w, "no-store")
		return
	}
	h.Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write(noPicture)
}

// How often the link may be asked: each address, and everyone together.
var (
	linkEach = Rate{PerHour: 3600, Burst: 60}
	linkAll  = Rate{PerHour: 36000, Burst: 300}
)

// maxLinkAddrs bounds the addresses with a bucket of their own; what comes
// from more than that at once shares one.
const maxLinkAddrs = 4096

// linkLimit is the link's rate: an address's own bucket, then everyone's, so
// that one address can't spend what the others need. Anyone can make up
// addresses (an IPv6 network has as many as it likes: one bucket a /64), so
// the buckets are bounded.
type linkLimit struct {
	now func() time.Time
	all *limiter

	mu    sync.Mutex
	addrs map[string]*bucket
	rest  *bucket
}

func newLinkLimit(now func() time.Time) *linkLimit {
	return &linkLimit{now: now, all: newLimiter(linkAll, now), addrs: map[string]*bucket{}, rest: &bucket{tokens: linkEach.Burst, at: now()}}
}

// linkKeyOf is addr's bucket: an IPv4 address, an IPv6 /64, or what else
// names a caller (a tunnel's device).
func linkKeyOf(addr string) string {
	host := addr
	if ap, err := netip.ParseAddrPort(addr); err == nil {
		host = ap.Addr().String()
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return clip(addr, 100)
	}
	if a = a.Unmap(); a.Is6() {
		if p, err := a.WithZone("").Prefix(64); err == nil {
			return p.String()
		}
	}
	return a.String()
}

func (l *linkLimit) allow(addr string) (bool, time.Duration) {
	key, now, perSec := linkKeyOf(addr), l.now(), linkEach.PerHour/3600
	full := func(b *bucket) bool { return b.tokens+now.Sub(b.at).Seconds()*perSec >= linkEach.Burst }
	l.mu.Lock()
	b := l.addrs[key]
	if b == nil {
		if len(l.addrs) >= maxLinkAddrs {
			for k, x := range l.addrs {
				if full(x) {
					delete(l.addrs, k)
				}
			}
		}
		if b = l.rest; len(l.addrs) < maxLinkAddrs {
			b = &bucket{tokens: linkEach.Burst, at: now}
			l.addrs[key] = b
		}
	}
	b.tokens = min(linkEach.Burst, b.tokens+now.Sub(b.at).Seconds()*perSec)
	b.at = now
	if b.tokens < 1 {
		wait := time.Duration((1 - b.tokens) / perSec * float64(time.Second))
		l.mu.Unlock()
		return false, wait
	}
	b.tokens--
	l.mu.Unlock()
	return l.all.allow("")
}

// ---- how a notification could be better ----

// hints are the last thing each tile was told of how it notifies
// (NotifyHint), in memory: since xbind started. No time and no number: who
// builds a tile isn't told when it notified someone.
type hints struct {
	mu sync.Mutex
	m  map[string]string
}

const maxHints = 4096 // tiles

func (h *hints) put(tile, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.m == nil {
		h.m = map[string]string{}
	}
	if _, ok := h.m[tile]; !ok && len(h.m) >= maxHints {
		for k := range h.m { // a random one: tiles come and go
			delete(h.m, k)
			break
		}
	}
	h.m[tile] = text
}

func (h *hints) get(tile string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.m[tile]
}

// What a sender is told of a notification that stands.
const (
	hintPlace = "It stands in front of the person until it is done or they put it away, and names no place to act: give it a link into the tile, or a button."
	hintKey   = "It waits for the person and has no collapseId, so nothing can say it is done: name one, and POST /notify/resolve it when it is (the SDK's NotifyNeeds and NotifyDone)."
)

// hintOf is how a notification its tile sent could be better ("": it is
// fine): link and buttons as the tile gave them, pic why its picture was
// left out.
func hintOf(level inbox.Level, needs bool, link, ref string, buttons int, pic string) string {
	var out []string
	if level != inbox.Quiet && link == "" && buttons == 0 {
		out = append(out, hintPlace)
	}
	if needs && ref == "" {
		out = append(out, hintKey)
	}
	if pic != "" {
		out = append(out, pic)
	}
	return strings.Join(out, " ")
}

// NotifyHint is the last hint of tile since xbind started ("": none), for
// who builds it: GET /tile-status's notifyHint.
func (s *Service) NotifyHint(tile string) string {
	if s == nil {
		return ""
	}
	return s.hints.get(tile)
}

// decodeNotify reads POST /notify's body: a picture rides in it, so more is
// taken than of any other. over: it is past what is.
func decodeNotify(r *http.Request, v any) (over bool, err error) {
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, maxNotifyBody+1))
	if err != nil || len(b) > maxNotifyBody {
		return err == nil, errors.New("the body can't be read")
	}
	return false, json.NewDecoder(bytes.NewReader(b)).Decode(v)
}
