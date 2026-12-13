package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xbin-dev/xbin/internal/users"
)

// The SSO address rule, on the address a socket connects to: literal
// addresses straight into the dialer's Control, then through the dialer
// ssoClient connects with (refused before connect(2): nothing leaves).
func TestSSODialControl(t *testing.T) {
	for _, tc := range []struct {
		addr string
		ok   bool
	}{
		{"127.0.0.1:8080", true}, // a Keycloak beside xbind
		{"[::1]:8443", true},
		{"10.1.2.3:443", true}, // a LAN IdP
		{"172.16.5.4:443", true},
		{"192.168.1.20:443", true},
		{"100.101.102.103:443", true},     // a tailnet
		{"[fd12:3456:789a::1]:443", true}, // IPv6 ULA
		{"198.18.0.7:443", true},          // a local proxy's fake-IP answer
		{"142.250.74.110:443", true},
		{"[2a00:1450:4001:82a::200e]:443", true},
		{"[64:ff9b::8efa:4a6e]:443", true}, // NAT64 to a public address
		{"169.254.169.254:80", false},      // the clouds' metadata service
		{"169.254.10.1:80", false},
		{"[fe80::1]:80", false},
		{"[fe80::1%eth0]:80", false},
		{"[fd00:ec2::254]:80", false},
		{"[fd20:ce::254]:80", false},
		{"100.100.100.200:80", false},
		{"168.63.129.16:80", false},
		{"[::ffff:169.254.169.254]:80", false},
		{"[64:ff9b::a9fe:a9fe]:80", false}, // NAT64 to the metadata service
		{"[::a9fe:a9fe]:80", false},        // IPv4-compatible
		{"0.0.0.0:80", false},
		{"0.1.2.3:80", false},
		{"[::]:80", false},
		{"255.255.255.255:80", false},
		{"224.0.0.251:5353", false},
		{"[ff02::1]:80", false},
		{"not-an-address", false},
	} {
		err := ssoDialControl("tcp", tc.addr, nil)
		if (err == nil) != tc.ok {
			t.Errorf("%s: allowed=%v, want %v (%v)", tc.addr, err == nil, tc.ok, err)
		}
		var fe *ssoFetchError
		if err != nil && !errors.As(err, &fe) {
			t.Errorf("%s: refusal isn't xbind's own: %T", tc.addr, err)
		}
	}
	for _, addr := range []string{"169.254.169.254:80", "[fe80::1]:80"} {
		_, err := ssoDialer.DialContext(context.Background(), "tcp", addr)
		var fe *ssoFetchError
		if !errors.As(err, &fe) || !strings.Contains(err.Error(), "link-local") {
			t.Errorf("dialer to %s: %v", addr, err)
		}
	}
}

const ssoMarker = "XBIN-INTERNAL-7f3a"

// idpDoc is a discovery document for an IdP at base.
func idpDoc(base string) map[string]any {
	return map[string]any{"issuer": base, "authorization_endpoint": base + "/auth", "token_endpoint": base + "/token", "jwks_uri": base + "/jwks"}
}

type idpRoute func(base string, w http.ResponseWriter, r *http.Request)

// hostileIdP is an httptest IdP (on 127.0.0.1, which SSO may reach) that
// serves a valid discovery document and JWKS unless routes answer a path.
func hostileIdP(t *testing.T, routes map[string]idpRoute) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := routes[r.URL.Path]; h != nil {
			h(srv.URL, w, r)
			return
		}
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(idpDoc(srv.URL))
		case "/jwks":
			io.WriteString(w, `{"keys":[{"kty":"RSA","kid":"k"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func docWith(edit func(base string, d map[string]any)) idpRoute {
	return func(base string, w http.ResponseWriter, _ *http.Request) {
		d := idpDoc(base)
		edit(base, d)
		_ = json.NewEncoder(w).Encode(d)
	}
}

func redirectTo(loc func(base string, r *http.Request) string) idpRoute {
	return func(base string, w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, loc(base, r), http.StatusFound)
	}
}

// raw answers with bytes of its own on the bare connection: a status line
// the server words, or something that isn't HTTP at all.
func raw(s string) idpRoute {
	return func(_ string, w http.ResponseWriter, _ *http.Request) {
		c, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		io.WriteString(c, s)
		c.Close()
	}
}

func ssoProbe(srvURL string) SSOTestResult {
	s := &Server{ExternalURL: "http://xbin.test"}
	return s.SSOTest(context.Background(), &users.SSOConfig{Kind: "oidc", Issuer: srvURL, ClientID: "x"})
}

// The connection test's redirects: a few, on the request's own scheme and
// host; never to another host, the same server under another name, or the
// metadata address. A loopback IdP passes, by address or by name.
func TestSSOTestRedirects(t *testing.T) {
	var otherHits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA"}}})
	}))
	t.Cleanup(other.Close)
	const wk = "/.well-known/openid-configuration"
	hops := func(n int) idpRoute { // n redirects on the same host, then the document
		return func(base string, w http.ResponseWriter, r *http.Request) {
			if i := len(r.URL.Query().Get("h")); i < n {
				http.Redirect(w, r, wk+"?h="+strings.Repeat("x", i+1), http.StatusFound)
				return
			}
			_ = json.NewEncoder(w).Encode(idpDoc(base))
		}
	}
	for _, tc := range []struct {
		name   string
		routes map[string]idpRoute
		issuer func(base string) string
		want   string // "" = ok
	}{
		{name: "a loopback IdP passes"},
		{name: "a name for loopback passes",
			routes: map[string]idpRoute{wk: docWith(func(base string, d map[string]any) {
				for k, v := range idpDoc(strings.Replace(base, "127.0.0.1", "localhost", 1)) {
					d[k] = v
				}
			})},
			issuer: func(base string) string { return strings.Replace(base, "127.0.0.1", "localhost", 1) }},
		{name: "a redirect on the same host is followed",
			routes: map[string]idpRoute{
				wk:         redirectTo(func(string, *http.Request) string { return "/v2" + wk }),
				"/v2" + wk: docWith(func(string, map[string]any) {}),
			}},
		{name: "three redirects are followed", routes: map[string]idpRoute{wk: hops(3)}},
		{name: "a fourth is refused", routes: map[string]idpRoute{wk: hops(4)}, want: "redirected more than 3 times"},
		{name: "a redirect to another host is refused",
			routes: map[string]idpRoute{wk: redirectTo(func(string, *http.Request) string { return other.URL + wk })},
			want:   "another scheme or host"},
		{name: "a redirect to the same server under another name is refused",
			routes: map[string]idpRoute{wk: redirectTo(func(base string, _ *http.Request) string {
				return strings.Replace(base, "127.0.0.1", "localhost", 1) + "/v2" + wk
			})},
			want: "another scheme or host"},
		{name: "a JWKS redirect to another host is refused",
			routes: map[string]idpRoute{"/jwks": redirectTo(func(string, *http.Request) string { return other.URL + "/jwks" })},
			want:   "another scheme or host"},
		{name: "a JWKS redirect to the metadata address is refused",
			routes: map[string]idpRoute{"/jwks": redirectTo(func(string, *http.Request) string { return "http://169.254.169.254/latest/meta-data/" })},
			want:   "another scheme or host"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := hostileIdP(t, tc.routes)
			issuer := srv.URL
			if tc.issuer != nil {
				issuer = tc.issuer(srv.URL)
			}
			res := ssoProbe(issuer)
			switch {
			case tc.want == "" && (!res.OK || res.JWKSKeys != 1):
				t.Fatalf("want ok: %+v", res)
			case tc.want != "" && (res.OK || !strings.Contains(res.Error, tc.want)):
				t.Fatalf("want %q: %+v", tc.want, res)
			}
		})
	}
	if n := otherHits.Load(); n != 0 {
		t.Fatalf("another host was reached %d times", n)
	}
}

// What the connection test says when the IdP's answers are wrong: a
// status and a fixed sentence — never the body, the reason phrase, or the
// first line of something that isn't HTTP — and refusals for every URL
// of the document that names an address SSO never connects to.
func TestSSOTestSaysItsOwnWords(t *testing.T) {
	logs := captureSlog(t)
	const wk = "/.well-known/openid-configuration"
	body := func(code int, ctype, b string) idpRoute {
		return func(_ string, w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", ctype)
			w.WriteHeader(code)
			io.WriteString(w, b)
		}
	}
	jwksAt := func(u string) map[string]idpRoute {
		return map[string]idpRoute{wk: docWith(func(_ string, d map[string]any) { d["jwks_uri"] = u })}
	}
	for _, tc := range []struct {
		name   string
		routes map[string]idpRoute
		want   string
	}{
		{"discovery answers 500", map[string]idpRoute{wk: body(500, "text/plain", ssoMarker)}, "answered 500 Internal Server Error"},
		{"discovery's reason phrase", map[string]idpRoute{wk: raw("HTTP/1.1 503 " + ssoMarker + "\r\nContent-Length: 0\r\n\r\n")}, "answered 503 Service Unavailable"},
		{"discovery isn't HTTP", map[string]idpRoute{wk: raw("SSH-2.0-" + ssoMarker + "\r\n")}, "the request failed"},
		{"discovery isn't JSON", map[string]idpRoute{wk: body(200, "text/html", "<html>"+ssoMarker)}, "the answer isn't JSON"},
		{"discovery names another issuer", map[string]idpRoute{wk: docWith(func(_ string, d map[string]any) { d["issuer"] = ssoMarker })},
			"names another issuer (one that isn't an http(s) URL)"},
		{"discovery is too large", map[string]idpRoute{wk: func(_ string, w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, `{"issuer":"`+ssoMarker)
			for i := 0; i < 40; i++ { // streamed: no Content-Length to refuse it by
				io.WriteString(w, strings.Repeat("a", 64<<10))
				w.(http.Flusher).Flush()
			}
		}}, "more than 1 MiB"},
		{"the JWKS answers 404", map[string]idpRoute{"/jwks": body(404, "application/json", `{"error":"`+ssoMarker+`"}`)}, "answered 404 Not Found"},
		{"the JWKS isn't JSON", map[string]idpRoute{"/jwks": body(200, "text/plain", ssoMarker)}, "the answer isn't JSON"},
		{"the JWKS is at the metadata address", jwksAt("http://169.254.169.254/latest/meta-data/iam/"), "169.254.169.254 is a link-local"},
		{"the JWKS is at a link-local IPv6 address", jwksAt("http://[fe80::a9fe:a9fe]/jwks"), "link-local"},
		{"the JWKS is at the metadata address, IPv4-mapped", jwksAt("http://[::ffff:169.254.169.254]/jwks"), "link-local"},
		{"the JWKS is at AWS's IPv6 metadata address", jwksAt("http://[fd00:ec2::254]/latest/"), "link-local, cloud-metadata"},
		{"the JWKS isn't http(s)", jwksAt("file:///etc/passwd"), "names no http(s) jwks_uri"},
		{"the token endpoint isn't http(s)", map[string]idpRoute{wk: docWith(func(_ string, d map[string]any) { d["token_endpoint"] = "gopher://x/" })},
			"names no http(s) token_endpoint"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := ssoProbe(hostileIdP(t, tc.routes).URL)
			if res.OK || !strings.Contains(res.Error, tc.want) {
				t.Fatalf("want %q: %+v", tc.want, res)
			}
			if b, _ := json.Marshal(res); strings.Contains(string(b), ssoMarker) {
				t.Fatalf("the report quotes the IdP: %s", b)
			}
		})
	}
	if strings.Contains(logs.String(), ssoMarker) {
		t.Fatalf("the log quotes the IdP: %s", logs.String())
	}
}

// A sign-in whose IdP answers wrongly fails (or, for groups, records the
// failure) in xbind's words: the log line and the user's sync error carry
// a status, an RFC 6749 error code and a fixed sentence, never the body.
// The JWKS and token endpoint the discovery document names are refused at
// an address SSO never connects to.
func TestSSOSignInSaysItsOwnWords(t *testing.T) {
	logs := captureSlog(t)
	jsonBody := func(code int, b string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			io.WriteString(w, b)
		}
	}
	for _, tc := range []struct {
		name  string
		serve map[string]http.HandlerFunc
		doc   func(map[string]any)
		want  string
	}{
		{name: "the token endpoint refuses", want: "answered 400 Bad Request (invalid_grant)",
			serve: map[string]http.HandlerFunc{"/token": jsonBody(400, `{"error":"invalid_grant","error_description":"`+ssoMarker+`"}`)}},
		{name: "the token endpoint refuses with a 200", want: "refused the code (invalid_client)",
			serve: map[string]http.HandlerFunc{"/token": jsonBody(200, `{"error":"invalid_client","error_description":"`+ssoMarker+`"}`)}},
		{name: "the token endpoint fails", want: "answered 502 Bad Gateway",
			serve: map[string]http.HandlerFunc{"/token": func(w http.ResponseWriter, _ *http.Request) { http.Error(w, ssoMarker, 502) }}},
		{name: "the JWKS isn't JSON", want: "signature didn't verify against the issuer's keys",
			serve: map[string]http.HandlerFunc{"/jwks": jsonBody(200, ssoMarker)}},
		{name: "the JWKS is link-local", want: "fe80::a9fe:a9fe is a link-local",
			doc: func(d map[string]any) { d["jwks_uri"] = "http://[fe80::a9fe:a9fe]/jwks" }},
		{name: "the token endpoint is the metadata address", want: "169.254.169.254 is a link-local",
			doc: func(d map[string]any) { d["token_endpoint"] = "http://169.254.169.254/latest/meta-data/" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeIdP(t)
			f.email, f.serve, f.doc = "jane@corp.com", tc.serve, tc.doc
			h, _, _ := ssoTestServerCfg(t, f, func(c *users.SSOConfig) { c.AllowedDomains = []string{"corp.com"} })
			before := len(logs.String())
			w := ssoRoundTrip(t, h, f, nil)
			if !strings.Contains(w.Header().Get("Location"), "sso_err=failed") {
				t.Fatalf("sign-in: %d → %q", w.Code, w.Header().Get("Location"))
			}
			if got := logs.String()[before:]; !strings.Contains(got, tc.want) {
				t.Fatalf("log wants %q: %s", tc.want, got)
			}
		})
	}

	// UserInfo failing for groups: the sign-in goes on, the failure is
	// recorded on the user (and shown in the console) in xbind's words.
	f := newFakeIdP(t)
	f.email, f.groups, f.omitGroupsClaim = "jane@corp.com", []string{"eng"}, true
	f.serve = map[string]http.HandlerFunc{"/userinfo": func(w http.ResponseWriter, _ *http.Request) { http.Error(w, ssoMarker, 500) }}
	h, _, st := ssoTestServerCfg(t, f, func(c *users.SSOConfig) { c.AllowedDomains = []string{"corp.com"} })
	if _, err := st.UpsertOrg(users.Org{ID: "eng"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetOrgSSOGroups("eng", []users.GroupRule{{Group: "eng", Level: users.LevelWrite}}); err != nil {
		t.Fatal(err)
	}
	ssoLogin(t, h, f)
	u, _ := st.FindByEmail("jane@corp.com")
	if !strings.Contains(u.SSOSyncError, "answered 500 Internal Server Error") || strings.Contains(u.SSOSyncError, ssoMarker) {
		t.Fatalf("sync error: %q", u.SSOSyncError)
	}

	if strings.Contains(logs.String(), ssoMarker) {
		t.Fatalf("the log quotes the IdP: %s", logs.String())
	}
}

// ssoOAuthErrorField reads an RFC 6749 refusal in JSON or form encoding;
// ssoOAuthCode keeps only the codes it knows.
func TestSSOOAuthCode(t *testing.T) {
	for in, want := range map[string]string{
		`{"error":"invalid_client","error_description":"x"}`: "invalid_client",
		`error=bad_verification_code&error_description=x`:    "bad_verification_code",
		`{"error":"` + ssoMarker + `"}`:                      "",
		`<html>` + ssoMarker:                                 "",
		url.Values{"error": {ssoMarker}}.Encode():            "",
	} {
		if got := ssoOAuthCode(ssoOAuthErrorField(strings.NewReader(in))); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
