package inbox

// api.go — a person's routes (docs/protocol/notifications.md): their rows,
// counts and changes, read / dismiss / restore, their preferences. Each
// answers the caller's own inbox only — a person in their own session, or
// the root token's ("owner"); never a tile's credential, an admin's view
// of someone else, or a person's workspace agent (PersonOf: 403). There is
// no admin route into another person's inbox. Mounted by internal/boot
// (inbox.go); a store that couldn't be opened answers 503. What a route
// answers and what it changes is the surface's the caller signed in on: an
// enrolled device's session is their phones, any other the web (surface.go).

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
)

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// fail is the API's error shape (internal/server WriteError).
func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg, "docs": Docs})
}

func decode(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(v)
}

// person answers the caller's inbox and how their changes are marked (via).
func (s *Store) person(w http.ResponseWriter, r *http.Request) (user, via string, ok bool) {
	if s == nil {
		fail(w, http.StatusServiceUnavailable, ErrOff.Error())
		return "", "", false
	}
	p := auth.PrincipalOf(r)
	user, ok = PersonOf(p)
	if !ok {
		msg := "notifications are a signed-in person's own: a tile's credentials can't read or change them"
		switch {
		case p.ViewAs(), p.Preview():
			msg = "a view of another person doesn't open their notifications"
		case p.Agent != "":
			msg = "a person's notifications are theirs alone: their workspace agent can't read or change them"
		}
		fail(w, http.StatusForbidden, msg)
		return "", "", false
	}
	return user, ViaOf(p), true
}

// Caller answers whose inbox r is about and how their change is marked
// (via), or answers r itself: 403 for anyone but a person in their own
// session, 503 without a store. For a person's routes served elsewhere (the
// push plane's POST /notifications/{id}/act).
func (s *Store) Caller(w http.ResponseWriter, r *http.Request) (user, via string, ok bool) {
	return s.person(w, r)
}

// ViaOf marks a change by p: device:<id> for an enrolled device's session,
// else web.
func ViaOf(p auth.Principal) string {
	if p.Via == "device" && p.DeviceID != "" {
		return "device:" + p.DeviceID
	}
	return ViaWeb
}

// APIList is GET /notifications?view=&source=&tile=&group=&level=&needs=1&
// unread=1&cursor=&limit= — or ?since=<seq>&limit= (an app's sweep).
func (s *Store) APIList(w http.ResponseWriter, r *http.Request) {
	user, via, ok := s.person(w, r)
	if !ok {
		return
	}
	on, q := SurfaceOf(via), r.URL.Query()
	limit := 0
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			fail(w, http.StatusBadRequest, "limit: a positive number")
			return
		}
		limit = n
	}
	if q.Has("since") {
		since, err := strconv.ParseUint(q.Get("since"), 10, 64)
		if err != nil {
			fail(w, http.StatusBadRequest, "since: the seq of an earlier answer or event (0: from the start)")
			return
		}
		out, err := s.SinceOn(user, on, since, limit)
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	qu := Query{On: on, View: q.Get("view"), Source: q.Get("source"), Tile: strings.Trim(q.Get("tile"), "/"), Group: q.Get("group"),
		Needs: q.Get("needs") == "1", Unread: q.Get("unread") == "1", Cursor: q.Get("cursor"), Limit: limit}
	switch qu.View {
	case "":
		qu.View = ViewInbox
	case ViewInbox, ViewHistory, ViewAll:
	default:
		fail(w, http.StatusBadRequest, "view: inbox | history | all")
		return
	}
	if v := q.Get("level"); v != "" {
		l, ok := ParseLevel(v)
		if !ok {
			fail(w, http.StatusBadRequest, "level: quiet | normal | important")
			return
		}
		qu.Level = l
	}
	page, err := s.List(user, qu)
	if err != nil {
		code := http.StatusInternalServerError
		if strings.HasPrefix(err.Error(), "cursor:") {
			code = http.StatusBadRequest
		}
		fail(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// countsView is GET /notifications/counts's answer.
type countsView struct {
	Counts
	Seq uint64 `json:"seq"`
}

// APICounts is GET /notifications/counts.
func (s *Store) APICounts(w http.ResponseWriter, r *http.Request) {
	user, via, ok := s.person(w, r)
	if !ok {
		return
	}
	c, seq, err := s.CountsOn(user, SurfaceOf(via))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, countsView{c, seq})
}

// APIState is POST /notifications/read | dismiss | restore {ids?, seen? |
// source? tile? group? | all?}.
func (s *Store) APIState(op Op) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, via, ok := s.person(w, r)
		if !ok {
			return
		}
		var sel Selector
		if err := decode(r, &sel); err != nil || sel.Empty() {
			fail(w, http.StatusBadRequest, "need {ids, seen?} or {source?, tile?, group?} or {all: true}")
			return
		}
		if len(sel.IDs) > MaxIDs {
			fail(w, http.StatusBadRequest, "ids: at most "+strconv.Itoa(MaxIDs))
			return
		}
		sel.Tile = strings.Trim(sel.Tile, "/")
		n, c, seq, err := s.SetState(user, sel, op, via)
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"changed": n, "counts": c, "seq": seq})
	}
}

// APIReadOne is POST /notifications/{id}/read: the person opened it.
func (s *Store) APIReadOne(w http.ResponseWriter, r *http.Request) {
	user, via, ok := s.person(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if _, found := s.Get(user, id); !found {
		fail(w, http.StatusNotFound, "no such notification of yours")
		return
	}
	_, c, seq, err := s.SetState(user, Selector{IDs: []string{id}}, OpRead, via)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	row, _ := s.Get(user, id)
	writeJSON(w, http.StatusOK, map[string]any{"row": row.On(SurfaceOf(via)), "counts": c, "seq": seq})
}

// APIPicture is GET /notifications/{id}/picture: the picture its tile sent
// with it, as xbind encoded it. The row's path to it changes with each send,
// so what it answers never does.
func (s *Store) APIPicture(w http.ResponseWriter, r *http.Request) {
	user, _, ok := s.person(w, r)
	if !ok {
		return
	}
	pic := s.PictureOf(user, r.PathValue("id"))
	if pic == nil {
		fail(w, http.StatusNotFound, "no picture with that notification")
		return
	}
	pic.Serve(w, "private, max-age=604800, immutable")
}

// prefsView is GET /notifications/prefs's answer.
type prefsView struct {
	Prefs
	Caps  []string `json:"caps"`  // the caps a source may have
	Known []Known  `json:"known"` // the sources of the person's rows
}

func (s *Store) prefsAnswer(user string) (prefsView, error) {
	pr, err := s.Prefs(user)
	if err != nil {
		return prefsView{}, err
	}
	pr.PhoneQuiet = pr.phoneQuiet() // as it applies, whether they chose or not
	known, err := s.Known(user)
	if known == nil {
		known = []Known{}
	}
	return prefsView{Prefs: pr, Caps: []string{CapAll, CapNormal, CapQuiet, CapOff}, Known: known}, err
}

// APIPrefs is GET /notifications/prefs.
func (s *Store) APIPrefs(w http.ResponseWriter, r *http.Request) {
	user, _, ok := s.person(w, r)
	if !ok {
		return
	}
	out, err := s.prefsAnswer(user)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// APISetPrefs is PUT /notifications/prefs {sources?, quietHours?,
// phoneQuiet?}: replaces the person's preferences.
func (s *Store) APISetPrefs(w http.ResponseWriter, r *http.Request) {
	user, _, ok := s.person(w, r)
	if !ok {
		return
	}
	if p := auth.PrincipalOf(r); p.ViewAs() {
		fail(w, http.StatusForbidden, "read-only view")
		return
	}
	var pr Prefs
	if err := decode(r, &pr); err != nil {
		fail(w, http.StatusBadRequest, `need {sources?: {<tile>|xbin|wsagent: all|normal|quiet|off}, quietHours?: {from, to, tz?}, phoneQuiet?: none|silent}`)
		return
	}
	if err := pr.Validate(); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.SetPrefs(user, pr); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	out, err := s.prefsAnswer(user)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// IsOff reports ErrOff.
func IsOff(err error) bool { return errors.Is(err, ErrOff) }
