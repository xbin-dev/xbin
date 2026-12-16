package acp

import (
	"encoding/json"
	"testing"
)

// covers D354 — the trace extension's advertisement and params.
func TestTraceExtension(t *testing.T) {
	for _, c := range []struct {
		meta string
		v    int
	}{
		{`{}`, 0}, {`{"trace":{"v":1}}`, 1}, {`{"trace":{"v":2}}`, 2}, {`{"trace":{"v":0}}`, 0},
		{`{"trace":{"v":1.5}}`, 0}, {`{"trace":true}`, 0}, {`{"trace":{"v":"1"}}`, 0},
	} {
		var m map[string]any
		_ = json.Unmarshal([]byte(c.meta), &m)
		if got := TraceVersion(m); got != c.v {
			t.Errorf("%s: %d, want %d", c.meta, got, c.v)
		}
	}
	for _, c := range []struct{ req, want string }{
		{``, `{"sessionId":"xa-1"}`},
		{`null`, `{"sessionId":"xa-1"}`},
		{`{"n":3,"from":2}`, `{"from":2,"n":3,"sessionId":"xa-1"}`},
		{`{"sessionId":"other","n":1}`, `{"n":1,"sessionId":"xa-1"}`}, // the session's own id, never the request's
	} {
		got, err := TraceParams("xa-1", json.RawMessage(c.req))
		if err != nil || string(got) != c.want {
			t.Errorf("%q: %s %v, want %s", c.req, got, err, c.want)
		}
	}
	for _, bad := range []string{`[1]`, `"x"`, `3`} {
		if _, err := TraceParams("xa-1", json.RawMessage(bad)); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}
