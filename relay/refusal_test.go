package relay

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// lockedBuf is a log sink the relay's handlers may write from their own
// goroutines.
type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// D392: a refusal from Apple reaches the workspace with Apple's reason and
// status — 400 apns_refused and the 502 alike — and the relay logs it with
// the handle's first 8 characters; nothing of the envelope, the device
// token or the whole handle is in the log line.
func TestAPNsRefusalSaysWhy(t *testing.T) {
	logs := &lockedBuf{}
	r := newRig(t, func(c *Config) { c.Log = slog.New(slog.NewTextHandler(logs, nil)) })
	key, h := r.workspace(), r.handle(tokenOK)
	r.fake.answer[tokenOK] = []answer{{400, "BadTopic"}, {403, "Forbidden"}, {500, "InternalServerError"}}

	code, out, _ := r.push(key, h, nil)
	if code != 400 || out["code"] != ErrAPNsRefused || out["reason"] != "BadTopic" || out["apnsStatus"] != float64(400) {
		t.Fatalf("APNs 400 → %d %v", code, out)
	}
	code, out, _ = r.push(key, h, nil)
	if code != 502 || out["code"] != ErrAPNsUnavailable || out["reason"] != "Forbidden" || out["apnsStatus"] != float64(403) {
		t.Fatalf("APNs 403 → %d %v", code, out)
	}
	code, out, _ = r.push(key, h, nil)
	if code != 502 || out["reason"] != "InternalServerError" || out["apnsStatus"] != float64(500) {
		t.Fatalf("APNs 500 → %d %v", code, out)
	}

	got := logs.String()
	for _, want := range []string{"reason=BadTopic", "reason=Forbidden", "handle=" + h[:8], "apnsStatus=400"} {
		if !strings.Contains(got, want) {
			t.Errorf("the log lacks %q:\n%s", want, got)
		}
	}
	env := envelope()
	for _, never := range []string{h, tokenOK, env["ct"].(string), env["epk"].(string), env["n"].(string), "New activity"} {
		if strings.Contains(got, never) {
			t.Errorf("the log carries %q:\n%s", never, got)
		}
	}
}

// A transport failure towards APNs names the request's URL, which holds
// the device token: the relay's log lines carry the operation and the
// cause, the handle's first 8 characters — never the token (D94). So for a
// push and for the token check at registration.
func TestTransportFailureLogsNoToken(t *testing.T) {
	logs := &lockedBuf{}
	gone := httptest.NewServer(http.NotFoundHandler())
	dead := gone.URL
	gone.Close() // nothing listens there now: a dial error naming the URL
	deadAPNs := func(verify bool) func(*Config) {
		return func(c *Config) {
			c.Log = slog.New(slog.NewTextHandler(logs, nil))
			c.APNs.Production, c.APNs.Development, c.VerifyTokens = dead, dead, verify
		}
	}
	r := newRig(t, deadAPNs(false))
	key, h := r.workspace(), r.handle(tokenOK)
	if code, out, _ := r.push(key, h, nil); code != 502 || out["code"] != ErrAPNsUnavailable {
		t.Fatalf("push: %d %v", code, out)
	}
	r2 := newRig(t, deadAPNs(true))
	if code, out, _ := r2.call("POST", "/v1/handles", "", map[string]string{"apnsToken": token2, "topic": topic, "env": "production"}); code != 502 {
		t.Fatalf("the token check: %d %v", code, out)
	}
	got := logs.String()
	for _, want := range []string{"relay: APNs send failed", "relay: APNs token check failed", "handle=" + h[:8], "Post: dial tcp"} {
		if !strings.Contains(got, want) {
			t.Errorf("the log lacks %q:\n%s", want, got)
		}
	}
	for _, never := range []string{tokenOK, token2, h, "/3/device/" + tokenOK[:8], key} {
		if strings.Contains(got, never) {
			t.Errorf("the log carries %q:\n%s", never, got)
		}
	}
	// whatever still looks like the path is cut
	if s := logErr(errors.New(`weird: POST "https://x/3/device/` + tokenOK + `" failed`)); strings.Contains(s, tokenOK) {
		t.Fatalf("logErr kept the token: %s", s)
	}
}
