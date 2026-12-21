package relay

import (
	"bytes"
	"log/slog"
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
