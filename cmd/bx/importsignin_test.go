package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

const imTestToken = "bx-test-secret-0123456789-not-a-real-token"

// imSignInAnswer is a sign-in as xbind answers it: never a secret.
func imSignInAnswer(kind string) string {
	s := map[string]any{"id": "sg_0123456789ab", "kind": kind, "scope": "tile", "tile": "apps/cal", "maker": "user:ana", "host": "github.com", "prefix": "acme/tiles"}
	if kind == "token" {
		s["username"] = "ana"
	} else {
		s["keyType"], s["publicKey"], s["fingerprint"] = "rsa4096", "ssh-rsa AAAAB3Nza xbin-import", "SHA256:key"
		s["why"] = "github.com does not accept post-quantum keys yet"
		s["hostKeys"] = []any{map[string]any{"type": "ssh-ed25519", "fingerprint": "SHA256:host1"}}
	}
	return imJSON(map[string]any{"signin": s})
}

// covers D296 bx — a token is never taken from the command line: the flag
// is refused with why, nothing is sent, and the value isn't repeated.
func TestImportSignInRefusesATokenFlag(t *testing.T) {
	f := newDLFake()
	srv := httptest.NewServer(f)
	defer srv.Close()
	for _, args := range [][]string{
		{"signin", "apps/cal", "--token", imTestToken},
		{"signin", "apps/cal", "--token=" + imTestToken},
		{"signin", "--password", imTestToken, "apps/cal"},
		{"key", "apps/cal", "--secret=" + imTestToken},
	} {
		r := imRunT(t, srv.URL, "", false, "", args...)
		if r.code != exitUsage || !strings.Contains(r.err, "on the command line") || !strings.Contains(r.err, "shell's history") {
			t.Errorf("%v: exit %d, %q", args, r.code, r.err)
		}
		if strings.Contains(r.out+r.err, imTestToken) {
			t.Errorf("%v: the refusal repeats the token: %q", args, r.out+r.err)
		}
	}
	if reqs := f.take(); len(reqs) != 0 {
		t.Errorf("sent: %v", reqs)
	}
}

// covers D296 bx — the token comes from stdin (or a prompt that doesn't
// echo it), goes in the request's body alone, and nothing printed carries
// it; the other sign-in commands' requests and words.
func TestImportSignInCommands(t *testing.T) {
	f := newDLFake().
		on("POST /api/xbin/imports/signins", 201, imSignInAnswer("token")).
		on("POST /api/xbin/imports/signins", 201, imSignInAnswer("token")).
		on("POST /api/xbin/imports/signins", 201, imSignInAnswer("token")).
		on("POST /api/xbin/imports/signins", 201, imSignInAnswer("ssh")).
		on("GET /api/xbin/imports/signins", 200, imJSON(map[string]any{"vault": "sealed", "signins": []any{map[string]any{"id": "sg_0123456789ab", "kind": "token", "scope": "workspace", "host": "github.com", "prefix": "acme", "username": "ana"}}})).
		on("DELETE /api/xbin/imports/signins/sg_0123456789ab", 200, imSignInAnswer("token")).
		on("POST /api/xbin/imports/signins/sg_0123456789ab/hostkey", 200, imJSON(map[string]any{"signin": map[string]any{"id": "sg_0123456789ab", "host": "github.com"},
			"trusted": []any{map[string]any{"type": "ssh-ed25519", "fingerprint": "SHA256:old"}}, "now": []any{map[string]any{"type": "ssh-ed25519", "fingerprint": "SHA256:new"}}, "same": false})).
		on("POST /api/xbin/imports/signins/sg_0123456789ab/hostkey", 200, imJSON(map[string]any{"signin": map[string]any{"id": "sg_0123456789ab", "host": "github.com"},
			"trusted": []any{map[string]any{"type": "ssh-ed25519", "fingerprint": "SHA256:old"}}, "now": []any{map[string]any{"type": "ssh-ed25519", "fingerprint": "SHA256:new"}}, "same": false})).
		on("POST /api/xbin/imports/signins/sg_0123456789ab/hostkey", 200, imJSON(map[string]any{"signin": map[string]any{"id": "sg_0123456789ab", "host": "github.com"}}))
	srv := httptest.NewServer(f)
	defer srv.Close()

	// from stdin (not a terminal): its first line, the line end dropped
	r := imRunT(t, srv.URL, "", false, imTestToken+"\r\n", "signin", "apps/cal", "--user", "ana")
	if r.code != 0 || !strings.Contains(r.out, "Kept the token of ana for apps/cal (github.com)") {
		t.Fatalf("signin: %+v", r)
	}
	reqs := f.take()
	if len(reqs) != 1 || reqs[0] != `POST /api/xbin/imports/signins {"kind":"token","scope":"tile","secret":"`+imTestToken+`","tile":"apps/cal","username":"ana"}` {
		t.Errorf("the request: %v", reqs)
	}
	// at a prompt: the prompt says it isn't shown, on stderr
	old := imReadToken
	var prompt string
	imReadToken = func(p string) ([]byte, error) { prompt = p; return []byte(imTestToken), nil }
	r = imRunT(t, srv.URL, "apps/cal", true, "", "signin", "--json")
	imReadToken = old
	if r.code != 0 || !strings.Contains(prompt, "not shown") {
		t.Errorf("signin at a prompt: %+v (prompt %q)", r, prompt)
	}
	f.take()
	// --workspace host/prefix
	r = imRunT(t, srv.URL, "", false, imTestToken, "signin", "--workspace", "github.com/acme")
	if reqs := f.take(); r.code != 0 || len(reqs) != 1 || !strings.Contains(reqs[0], `"scope":"workspace"`) || !strings.Contains(reqs[0], `"host":"github.com","kind":"token","prefix":"acme"`) {
		t.Errorf("signin --workspace: %+v %v", r, reqs)
	}
	// an ssh key: its public half and the host's keys
	r = imRunT(t, srv.URL, "", false, "", "key", "apps/cal", "--type", "rsa4096")
	if reqs := f.take(); r.code != 0 || len(reqs) != 1 || reqs[0] != `POST /api/xbin/imports/signins {"kind":"ssh","scope":"tile","tile":"apps/cal","type":"rsa4096"}` ||
		!strings.Contains(r.out, "ssh-rsa AAAAB3Nza xbin-import") || !strings.Contains(r.out, "SHA256:host1") || !strings.Contains(r.out, "does not accept post-quantum keys yet") {
		t.Errorf("key: %+v %v", r, reqs)
	}
	if r := imRunT(t, srv.URL, "", false, "", "key", "apps/cal", "--type", "ed25519"); r.code != exitUsage {
		t.Errorf("an elliptic-curve key type: %+v", r)
	}
	r = imRunT(t, srv.URL, "", false, "", "signins")
	if r.code != 0 || !strings.Contains(r.out, "vault is sealed") || !strings.Contains(r.out, "every import under github.com/acme") {
		t.Errorf("signins: %+v", r)
	}
	f.take()
	if r := imRunT(t, srv.URL, "", false, "", "signout", "sg_0123456789ab"); r.code != exitNotConfirmed {
		t.Errorf("signout without --yes: %+v", r)
	}
	if r := imRunT(t, srv.URL, "", false, "", "signout", "sg_0123456789ab", "--yes"); r.code != 0 {
		t.Errorf("signout: %+v", r)
	}
	if reqs := f.take(); len(reqs) != 1 || reqs[0] != "DELETE /api/xbin/imports/signins/sg_0123456789ab" {
		t.Errorf("signout's request: %v", reqs)
	}
	// host keys: a look that finds others exits 3; --trust names exactly the ones now
	if r := imRunT(t, srv.URL, "", false, "", "hostkey", "sg_0123456789ab"); r.code != exitRefused || !strings.Contains(r.out, "SHA256:new") {
		t.Errorf("hostkey: %+v", r)
	}
	r = imRunT(t, srv.URL, "", false, "", "hostkey", "sg_0123456789ab", "--trust", "--yes")
	reqs = f.take()
	if r.code != 0 || len(reqs) != 3 || reqs[2] != `POST /api/xbin/imports/signins/sg_0123456789ab/hostkey {"fingerprints":["SHA256:new"]}` {
		t.Errorf("hostkey --trust: %+v %v", r, reqs)
	}
}

// covers D296 bx — nothing bx prints carries the token, its answers
// included.
func TestImportSignInPrintsNoToken(t *testing.T) {
	f := newDLFake().on("POST /api/xbin/imports/signins", 201, imSignInAnswer("token"))
	srv := httptest.NewServer(f)
	defer srv.Close()
	r := imRunT(t, srv.URL, "", false, imTestToken, "signin", "apps/cal", "--json")
	if r.code != 0 || strings.Contains(r.out+r.err, imTestToken) {
		t.Errorf("%+v", r)
	}
	// a refusal's words are the server's, which carry no secret either
	f = newDLFake().on("POST /api/xbin/imports/signins", 400, `{"error":"secret: the token or password, one line","refusal":"invalid"}`)
	srv2 := httptest.NewServer(f)
	defer srv2.Close()
	r = imRunT(t, srv2.URL, "", false, imTestToken, "signin", "apps/cal")
	if r.code == 0 || strings.Contains(r.out+r.err, imTestToken) {
		t.Errorf("%+v", r)
	}
}
