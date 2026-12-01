package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// -key: a request without the key as its bearer is refused 401 in OpenAI's
// error shape — the model list too — and one with it is served.
func TestKeyed(t *testing.T) {
	srv := httptest.NewServer(keyed("sk-right", newMux(false)))
	defer srv.Close()
	get := func(auth string) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/models", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	for _, auth := range []string{"", "Bearer sk-wrong", "sk-right"} {
		if st, body := get(auth); st != http.StatusUnauthorized || !strings.Contains(body, `"invalid_api_key"`) {
			t.Fatalf("%q: %d %s", auth, st, body)
		}
	}
	if st, body := get("Bearer sk-right"); st != http.StatusOK || !strings.Contains(body, "fake-chat") {
		t.Fatalf("the key: %d %s", st, body)
	}
}
