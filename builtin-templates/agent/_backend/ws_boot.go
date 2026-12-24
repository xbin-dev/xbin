// ws_boot.go — POST /ws/boot: what the page opens with, in one answer
// (D415; API.md §Workspace mode).
//
// The page used to ask for its state, then again beside its sessions and
// its prefs, then for a view, then for four more things about it: a round
// trip each time, four in all before a word could be typed, and the first
// of them waited for the connector's list of models, which waits for each
// provider's. Now it asks once. Each part is the answer of the route it is
// named after, asked as the page would ask it — the same caller, the same
// gates — so there is nothing here to keep true but their names; a part
// that was refused is left out, and the page asks for it itself and says
// what it is told.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const wsBootPath = "POST /ws/boot"

// wsBootHandler answers from mux, the backend's own routes. It is a POST
// for what it makes: a person's first is when Main begins.
//
//	{session, state?, sessions?, prefs?, view?, cards?, empty?}
//
// session is the conversation to show — the one last shown, else Main —
// and view, cards and empty (only where nothing was said in it yet) are
// its. state has the models only where they are known already
// (?models=known): the page asks for them once it is on screen.
func wsBootHandler(mux http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		owner, ok := wsCaller(w, r)
		if !ok {
			return
		}
		out := map[string]any{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		part := func(name, path string) []byte {
			b := wsPart(mux, r, path)
			if b != nil {
				mu.Lock()
				out[name] = json.RawMessage(b)
				mu.Unlock()
			}
			return b
		}
		beside := func(name, path string) {
			wg.Add(1)
			go func() { defer wg.Done(); part(name, path) }()
		}
		beside("state", "/ws/state?models=known")
		_, _ = agent.wsEnsureMain(r.Context(), owner) // (refused: the page's own try says why)
		var list struct {
			Sessions []struct {
				ID         int64 `json:"id"`
				Main       bool  `json:"main"`
				ArchivedAt int64 `json:"archivedAt"`
			} `json:"sessions"`
		}
		_ = json.Unmarshal(part("sessions", "/ws/sessions"), &list)
		part("prefs", "/ws/prefs")
		last, sel := wsPrefs(agent.db).LastSession, int64(0)
		for _, s := range list.Sessions {
			if s.ID == last || s.Main && sel == 0 {
				sel = s.ID
			}
		}
		if sel != 0 {
			mu.Lock()
			out["session"] = sel
			mu.Unlock()
			beside("cards", fmt.Sprintf("/ws/sessions/%d/cards", sel))
			var v struct {
				Messages []json.RawMessage `json:"messages"`
				HasOlder bool              `json:"hasOlder"`
			}
			if b := part("view", fmt.Sprintf("/runs/%d/view?limit=%d&bytes=%d&compacted=1", sel, wsBootPage, wsBootBytes)); json.Unmarshal(b, &v) == nil && len(v.Messages) == 0 && !v.HasOlder {
				part("empty", fmt.Sprintf("/ws/empty?session=%d", sel))
			}
		}
		wg.Wait()
		xbin.WriteJSON(w, http.StatusOK, out)
	}
}

// wsModelsKnown: the models and the default among them are known without
// asking anyone (their caches' minute, llm_providers.go and llm.go).
func wsModelsKnown() bool {
	catalogMu.Lock()
	known := catalogCache != nil && catalogCache.fresh()
	catalogMu.Unlock()
	prefMu.Lock()
	defer prefMu.Unlock()
	e, ok := prefCache["agent"]
	return known && ok && time.Since(e.at) < 60*time.Second
}

// wsDefaultModel is the model a new session starts on where its person
// picked none: the connector's agent role's. An xbind that can say it alone
// (wsHTTP) isn't asked for its whole list, which waits for every provider.
func wsDefaultModel(ctx context.Context) (string, error) {
	if x, ok := wsX.(interface{ DefaultModel(context.Context) string }); ok {
		return x.DefaultModel(ctx), nil
	}
	ms, err := wsX.Models(ctx)
	return orStr(ms.Default, wsRoleModel), err
}

// wsBootPage is how many messages the page reads of a conversation at a
// time, and what they weigh at most (model/session.js VIEW_PAGE).
const (
	wsBootPage  = 60
	wsBootBytes = 128 << 10
)

// wsPart is what a GET of path answers the caller of r; nil for anything
// but a 200.
func wsPart(mux http.Handler, r *http.Request, path string) []byte {
	u, err := url.Parse(path)
	if err != nil {
		return nil
	}
	q := r.Clone(r.Context())
	q.Method, q.URL, q.RequestURI, q.Body, q.ContentLength, q.Pattern = http.MethodGet, u, path, http.NoBody, 0, ""
	rec := &wsPartWriter{h: http.Header{}, code: http.StatusOK}
	mux.ServeHTTP(rec, q)
	if rec.code != http.StatusOK || !json.Valid(rec.b.Bytes()) {
		return nil
	}
	return rec.b.Bytes()
}

// wsPartWriter keeps an answer.
type wsPartWriter struct {
	h    http.Header
	code int
	b    bytes.Buffer
}

func (w *wsPartWriter) Header() http.Header         { return w.h }
func (w *wsPartWriter) WriteHeader(code int)        { w.code = code }
func (w *wsPartWriter) Write(p []byte) (int, error) { return w.b.Write(p) }
