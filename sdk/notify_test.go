package xbin

import (
	"bytes"
	"context"
	"encoding/base64"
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
	if err := NotifyUserWith(ctx, UserNotification{User: "alice", Title: "Mail", Actions: []NotificationAction{
		{ID: "archive", Label: "Archive", Icon: "archive", Unlock: true, Path: "archive", Body: map[string]string{"id": "m-1"}},
		{ID: "reply", Label: "Reply…", Input: &NotificationInput{Placeholder: "Your words", Button: "Send"}, Path: "/reply?id=m-1"},
		{ID: "delete", Label: "Delete", Destructive: true, Method: "DELETE", Path: "mail/m-1"},
		{ID: "see", Label: "See it", Open: "#m-1"}}}); err != nil {
		t.Fatal(err)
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
		`/api/xbin/notify {"actions":[{"call":{"body":{"id":"m-1"},"path":"archive"},"icon":"archive","id":"archive","label":"Archive","unlock":true},` +
			`{"call":{"path":"/reply?id=m-1"},"id":"reply","input":{"placeholder":"Your words","button":"Send"},"label":"Reply…"},` +
			`{"call":{"method":"DELETE","path":"mail/m-1"},"destructive":true,"id":"delete","label":"Delete"},{"id":"see","label":"See it","open":"#m-1"}],` +
			`"body":"","collapseId":"","kind":"","link":"","title":"Mail","user":"alice"}`,
		`/api/xbin/notify/resolve {"ref":"needs:42","state":"resolved"}`,
		`/api/xbin/notify/resolve {"ref":"needs:42","state":"read","user":"alice"}`,
		`/api/xbin/notify/resolve {"ref":"needs:42"}`,
	}
	if strings.Join(raws, "\n") != strings.Join(want, "\n") {
		t.Fatalf("bodies:\n%s\nwant:\n%s", strings.Join(raws, "\n"), strings.Join(want, "\n"))
	}
}

// The four words of a notification (D438): what each sends, every NotifyNeeds
// with a key NotifyDone can name; a picture as its bytes or a path; the
// answer's hint.
func TestNotifyWords(t *testing.T) {
	var mu sync.Mutex
	var raws []string
	most, refuse := 0, 400 // the longest body read (0: any), and the answer past it: an xbind before pictures reads 64 KB
	fakeGateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if most > 0 && len(b) > most {
			w.WriteHeader(refuse)
			_, _ = w.Write([]byte(`{"error":"need {user, title}"}`))
			return
		}
		raws = append(raws, strings.TrimPrefix(r.URL.Path, "/api/xbin")+" "+string(b))
		if r.URL.Path == "/api/xbin/notify" {
			w.WriteHeader(202)
			if most > 0 { // (it knows no hint)
				_, _ = w.Write([]byte(`{"ok":true,"id":"n_2","level":"normal"}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true,"id":"n_1","level":"normal","hint":"names no place to act"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	ctx := context.Background()
	for _, err := range []error{
		NotifyFinished(ctx, "alice", "Your export is ready", "4 MB", "#exports/9"),
		NotifyNeeds(ctx, "alice", "approval-17", "Approve v2.3?", "", "#a/17", NotificationAction{ID: "no", Label: "Reject", Path: "a/17/no"}),
		NotifyKnow(ctx, "alice", "Your card was declined", "", "#billing"),
		NotifyDone(ctx, "approval-17"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := NotifyNeeds(ctx, "alice", "", "Approve?", "", ""); err == nil || !strings.Contains(err.Error(), "NotifyDone") {
		t.Fatalf("NotifyNeeds without a key: %v", err)
	}
	face := bytes.Repeat([]byte{0xff}, 60<<10)
	if res, err := NotifyUserResult(ctx, UserNotification{User: "alice", Title: "Ann: hi", Picture: face, Person: "Ann"}); err != nil || res.Hint != "names no place to act" {
		t.Fatalf("a picture: %+v %v", res, err)
	}
	if err := NotifyUserWith(ctx, UserNotification{User: "alice", Title: "Ann: hi", PicturePath: "faces/ann"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	most = 64 << 10
	mu.Unlock()
	if res, err := NotifyUserResult(ctx, UserNotification{User: "alice", Title: "to an older xbind", Picture: face, Person: "Ann"}); err != nil || !strings.HasPrefix(res.Hint, "The picture was left out") {
		t.Fatalf("an older xbind: %+v %v", res, err)
	}
	mu.Lock()
	refuse = 413 // …and one of today, past what it reads
	mu.Unlock()
	if err := NotifyUserWith(ctx, UserNotification{User: "alice", Title: "huge", Picture: face}); err != nil {
		t.Fatalf("a picture past what is read: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{
		`/notify {"body":"4 MB","collapseId":"","kind":"","level":"quiet","link":"#exports/9","title":"Your export is ready","user":"alice"}`,
		`/notify {"actions":[{"call":{"path":"a/17/no"},"id":"no","label":"Reject"}],"body":"","collapseId":"approval-17","kind":"","level":"important","link":"#a/17","needs":true,"title":"Approve v2.3?","user":"alice"}`,
		`/notify {"body":"","collapseId":"","kind":"","level":"normal","link":"#billing","title":"Your card was declined","user":"alice"}`,
		`/notify/resolve {"ref":"approval-17","state":"resolved"}`,
		`/notify {"body":"","collapseId":"","kind":"","link":"","person":{"name":"Ann"},"picture":"data:;base64,` + base64.StdEncoding.EncodeToString(face) + `","title":"Ann: hi","user":"alice"}`,
		`/notify {"body":"","collapseId":"","kind":"","link":"","picture":"faces/ann","title":"Ann: hi","user":"alice"}`,
		`/notify {"body":"","collapseId":"","kind":"","link":"","person":{"name":"Ann"},"title":"to an older xbind","user":"alice"}`,
		`/notify {"body":"","collapseId":"","kind":"","link":"","title":"huge","user":"alice"}`,
	}
	for i, w := range want {
		if i >= len(raws) || raws[i] != w {
			t.Fatalf("%d: %.300s\nwant %.300s", i, strings.Join(raws[min(i, len(raws)):], "\n"), w)
		}
	}
}
