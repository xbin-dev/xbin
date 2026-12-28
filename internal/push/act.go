package push

// act.go — POST /notifications/{id}/act (D423,
// docs/protocol/notifications.md §Buttons): a person presses a button of a
// tile's notification — on the web, in the app, from a phone's lock screen —
// and xbind makes the call the tile stored with it, as that tile's own frame
// opened by that person would (Acts.Call; server.CallTile). The device never
// had the call; the tile's answer never leaves xbind but for its status.
//
// Judged before anything runs: the notification is theirs, live, and still
// the one they saw (its count); the tile is the one that sent it, there, on,
// and theirs to open now; its call is still only the tile's own. One press
// of a send runs (inbox BeginAct).

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// Acts is what a press needs of the rest of xbind (boot).
type Acts struct {
	// Known are the workspace's tile paths: a call never reaches a tile
	// nested under the one that sent it.
	Known func() []string
	// TileIs tells the tile at a path from another made there later ("" for
	// none, or where it can't be told).
	TileIs func(tile string) string
	// Off is why nothing of tile may be called now ("" it may): it is gone,
	// or switched off.
	Off func(tile string) string
	// Call makes the call for p, as tile's frame open in front of them; it
	// gives up after inbox.ActLimit.
	Call func(ctx context.Context, p auth.Principal, tile string, c inbox.ActionCall) ActAnswer
}

// ActAnswer is what a call came to. Status 0: it was cut off.
type ActAnswer struct {
	Status int
	Tile   bool // the tile's backend answered it (else xbind did, for it)
}

func (a Acts) known() []string {
	if a.Known == nil {
		return nil
	}
	return a.Known()
}

func (a Acts) tileIs(tile string, asked bool) string {
	if a.TileIs == nil || !asked {
		return ""
	}
	return a.TileIs(tile)
}

// actAnswer is how long a press waits for the tile before it is answered
// "running" (202): a phone's background time is short.
const actAnswer = 20 * time.Second

// APIAct is POST /notifications/{id}/act {action, count, text?}.
func (s *Service) APIAct(w http.ResponseWriter, r *http.Request) {
	user, via, ok := s.o.Inbox.Caller(w, r)
	if !ok {
		return
	}
	var body struct {
		Action string `json:"action"`
		Text   string `json:"text"`
		Count  int    `json:"count"`
	}
	if decode(r, &body) != nil || body.Action == "" || body.Count < 1 {
		actRefuse(w, http.StatusBadRequest, "bad", "need {action, count, text?}: the button's id, and the notification's count as you saw it", nil)
		return
	}
	id, p := r.PathValue("id"), auth.PrincipalOf(r)
	act, err := s.o.Inbox.LookAct(user, id, body.Action, body.Count)
	if err != nil {
		actErr(w, err)
		return
	}
	if code, why := s.mayAct(user, act); code != 0 {
		row := act.Row
		actRefuse(w, code, "tile", why, &row)
		return
	}
	text := inbox.ActionText(body.Text)
	switch {
	case act.Action.Input == nil && text != "":
		actRefuse(w, http.StatusBadRequest, "bad", "text: this button takes no words", nil)
		return
	case act.Action.Input != nil && (text == "" || utf8.RuneCountInString(text) > maxActText):
		actRefuse(w, http.StatusBadRequest, "bad", fmt.Sprintf("text: 1–%d characters", maxActText), nil)
		return
	}
	if act.Call.Body, err = callBody(act, text); err != nil {
		actRefuse(w, http.StatusInternalServerError, "bad", "the button's call can't be read", nil)
		return
	}
	call := act.Call
	if act, err = s.o.Inbox.BeginAct(user, id, body.Action, body.Count, via); err != nil {
		actErr(w, err) // another press was first
		return
	}
	type ended struct {
		row    inbox.Row
		counts inbox.Counts
		seq    uint64
		err    error
	}
	done := make(chan ended, 1)
	var late atomic.Bool // the press was answered "running"
	s.acts.Add(1)
	go func() {
		defer s.acts.Done()
		var e ended
		why := s.runAct(p, act.Row.Tile, call)
		e.row, e.counts, e.seq, e.err = s.o.Inbox.FinishAct(user, act, why, late.Load())
		if e.err != nil {
			s.o.Log.Warn("inbox: what a notification's button came to could not be stored", "user", user, "tile", act.Row.Tile, "err", e.err)
		}
		done <- e
	}()
	select {
	case e := <-done:
		if e.err != nil {
			actErr(w, e.err)
			return
		}
		server.WriteJSON(w, http.StatusOK, map[string]any{"row": e.row, "counts": e.counts, "seq": e.seq})
	case <-s.actWait(): // it goes on, inbox.ActLimit at most; the notifications event says how it ended
		late.Store(true)
		counts, seq, _ := s.o.Inbox.CountsOn(user, inbox.SurfaceOf(via))
		server.WriteJSON(w, http.StatusAccepted, map[string]any{"row": act.Row, "counts": counts, "seq": seq})
	case <-r.Context().Done(): // the phone went to sleep: it goes on all the same
		late.Store(true)
	}
}

// mayAct judges the tile of a press by user, now: code 0, or why not.
func (s *Service) mayAct(user string, act inbox.Act) (code int, why string) {
	tile, name := act.Row.Tile, tileBase(act.Row.Tile)
	path, own := util.TileAPIPath(act.Call.Path, tile, s.o.Acts.known())
	switch {
	case s.o.Acts.Call == nil:
		return http.StatusServiceUnavailable, "this xbind can't call its tiles"
	case !s.o.CanRead(user, tile):
		return http.StatusForbidden, "you can no longer open " + name
	case s.o.Acts.tileIs(tile, true) != act.Of:
		return http.StatusConflict, name + " was deleted or replaced since it sent this"
	case !own || path != act.Call.Path:
		return http.StatusConflict, "this button no longer reaches " + name + "'s own API"
	}
	if s.o.Acts.Off != nil {
		if why := s.o.Acts.Off(tile); why != "" {
			return http.StatusConflict, why
		}
	}
	return 0, ""
}

// runAct makes the call and says why it failed, in xbind's words ("": done).
// The tile's answer is its status alone: its body may hold anything.
func (s *Service) runAct(p auth.Principal, tile string, c inbox.ActionCall) string {
	name := tileBase(tile)
	a := s.o.Acts.Call(s.actCtx, p, tile, c)
	switch {
	case a.Status == 0 && s.actCtx.Err() != nil:
		return "xbin stopped before " + name + " answered: it may have been done all the same."
	case a.Status == 0:
		return fmt.Sprintf("%s didn't answer within %d minutes: it may have been done all the same.", name, int(inbox.ActLimit/time.Minute))
	case a.Tile && a.Status >= 200 && a.Status < 300:
		return ""
	case a.Tile && (a.Status == http.StatusConflict || a.Status == http.StatusGone):
		return fmt.Sprintf("%s says it was already decided, or has changed since (%d).", name, a.Status)
	case a.Tile && a.Status == http.StatusForbidden:
		return fmt.Sprintf("%s says you may not do this (403).", name)
	case a.Tile:
		return fmt.Sprintf("%s answered %d.", name, a.Status)
	case a.Status == http.StatusForbidden:
		return "You may not do this in " + name + " (403)."
	}
	return fmt.Sprintf("%s couldn't be reached (%d).", name, a.Status)
}

func actErr(w http.ResponseWriter, err error) {
	e, ok := inbox.IsActError(err)
	if !ok {
		code := http.StatusInternalServerError
		if inbox.IsOff(err) {
			code = http.StatusServiceUnavailable
		}
		actRefuse(w, code, "store", err.Error(), nil)
		return
	}
	code := http.StatusConflict
	switch e.Code {
	case "gone":
		code = http.StatusNotFound
	case "action":
		code = http.StatusBadRequest
	}
	actRefuse(w, code, e.Code, e.Msg, e.Row)
}

// actRefuse answers a press that ran nothing: why, a code, and the row as
// it is (row.acted: what an earlier press did).
func actRefuse(w http.ResponseWriter, status int, code, msg string, row *inbox.Row) {
	out := map[string]any{"error": msg, "code": code, "docs": inbox.Docs}
	if row != nil {
		out["row"] = row
	}
	server.WriteJSON(w, status, out)
}
