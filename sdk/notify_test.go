package xbin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// NotifyUser posts the notification through the gateway with the tile's
// token; refusals come back as errors, the rate limit as a typed one.
func TestNotifyUser(t *testing.T) {
	sock := sockPath(t, "gw.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var bodies []map[string]string
	var auths []string
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/xbin/notify" {
			http.Error(w, "bad route", 404)
			return
		}
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		bodies = append(bodies, b)
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		switch b["user"] {
		case "bob":
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"error":"that user cannot read this tile"}`))
		case "busy":
			w.WriteHeader(429)
			_, _ = w.Write([]byte(`{"error":"too many notifications for this user; try later"}`))
		default:
			w.WriteHeader(202)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	})}
	go srv.Serve(ln)
	defer srv.Close()
	t.Setenv("XBIN_GATEWAY", sock)
	t.Setenv("XBIN_TOKEN", "tok")
	clientOnce = sync.Once{}
	defer func() { clientOnce = sync.Once{} }()

	ctx := context.Background()
	if err := NotifyUser(ctx, "alice", "Approval needed", "Deploy?", "#a/17"); err != nil {
		t.Fatal(err)
	}
	if err := NotifyUserWith(ctx, UserNotification{User: "alice", Title: "t", Kind: "approval", CollapseID: "a17"}); err != nil {
		t.Fatal(err)
	}
	err = NotifyUser(ctx, "bob", "x", "", "")
	if err == nil || errors.Is(err, ErrNotifyRateLimited) || !strings.Contains(err.Error(), "cannot read this tile") {
		t.Fatalf("403: %v", err)
	}
	if err := NotifyUser(ctx, "busy", "x", "", ""); !errors.Is(err, ErrNotifyRateLimited) {
		t.Fatalf("429: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := map[string]string{"user": "alice", "title": "Approval needed", "body": "Deploy?", "link": "#a/17", "kind": "", "collapseId": ""}
	for k, v := range want {
		if bodies[0][k] != v {
			t.Fatalf("body[%s] = %q, want %q (%v)", k, bodies[0][k], v, bodies[0])
		}
	}
	if bodies[1]["kind"] != "approval" || bodies[1]["collapseId"] != "a17" || auths[0] != "Bearer tok" {
		t.Fatalf("second call %v, auth %q", bodies[1], auths[0])
	}
}

// The inbox's fields (D347): absent when unset, so an older xbind reads
// today's bytes; set, they ride the body; the answer's row comes back.
// ResolveNotification against an xbind without the route is a clear "not
// supported".
func TestNotifyInboxFieldsAndResolve(t *testing.T) {
	sock := sockPath(t, "gw.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var raws []string
	resolve := true
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		raws = append(raws, r.URL.Path+" "+string(b))
		on := resolve
		mu.Unlock()
		switch {
		case r.URL.Path == "/api/xbin/notify":
			w.WriteHeader(202)
			_, _ = w.Write([]byte(`{"ok":true,"id":"n_0123456789abcdefghij","level":"normal","limited":true,"why":"past the flood bound"}`))
		case r.URL.Path == "/api/xbin/notify/resolve" && on:
			_, _ = w.Write([]byte(`{"ok":true}`))
		default: // an xbind without the route
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		}
	})}
	go srv.Serve(ln)
	defer srv.Close()
	t.Setenv("XBIN_GATEWAY", sock)
	t.Setenv("XBIN_TOKEN", "tok")
	clientOnce = sync.Once{}
	defer func() { clientOnce = sync.Once{} }()
	ctx := context.Background()

	if err := NotifyUserWith(ctx, UserNotification{User: "alice", Title: "Approval needed", Body: "Deploy?", Link: "#a/17"}); err != nil {
		t.Fatal(err)
	}
	exp := time.Unix(1797427200, 0)
	res, err := NotifyUserResult(ctx, UserNotification{User: "alice", Title: "t", CollapseID: "needs:42", Level: NotificationImportant,
		Group: "c=42", GroupTitle: "Plan", Expires: exp, Needs: true})
	if err != nil || res.ID != "n_0123456789abcdefghij" || res.Level != "normal" || !res.Limited || res.Why != "past the flood bound" || res.Suppressed {
		t.Fatalf("result: %+v %v", res, err)
	}
	if err := ResolveNotification(ctx, "", "needs:42", NotificationResolved); err != nil {
		t.Fatal(err)
	}
	if err := ResolveNotification(ctx, "alice", "needs:42", NotificationRead); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	resolve = false
	mu.Unlock()
	if err := ResolveNotification(ctx, "", "needs:42", ""); !errors.Is(err, ErrNotificationsUnsupported) {
		t.Fatalf("older xbind: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{
		// today's bytes, exactly
		`/api/xbin/notify {"body":"Deploy?","collapseId":"","kind":"","link":"#a/17","title":"Approval needed","user":"alice"}`,
		`/api/xbin/notify {"body":"","collapseId":"needs:42","expires":1797427200,"group":{"key":"c=42","title":"Plan"},"kind":"","level":"important","link":"","needs":true,"title":"t","user":"alice"}`,
		`/api/xbin/notify/resolve {"ref":"needs:42","state":"resolved"}`,
		`/api/xbin/notify/resolve {"ref":"needs:42","state":"read","user":"alice"}`,
		`/api/xbin/notify/resolve {"ref":"needs:42"}`,
	}
	if strings.Join(raws, "\n") != strings.Join(want, "\n") {
		t.Fatalf("bodies:\n%s\nwant:\n%s", strings.Join(raws, "\n"), strings.Join(want, "\n"))
	}
}
