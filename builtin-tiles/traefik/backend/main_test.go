package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On a disk that is full (here: a folder that takes no file) the configuration of
// before stays whole: traefik can start with it.
func TestRenderKeepsWhatItCannotReplace(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	dir := t.TempDir()
	t.Setenv("XBIN_RES_CERTS", dir)
	t.Setenv("XBIN_INGRESS_FORWARD_URL", "http://127.0.0.1:8642")
	rs := []route{{Host: "a.example.com"}}
	if changed, err := render(rs, settings{Email: "a@example.com"}); err != nil || !changed {
		t.Fatal(changed, err)
	}
	read := func() (out string) {
		for _, f := range []string{"traefik.toml", "dynamic/routes.toml"} {
			b, _ := os.ReadFile(filepath.Join(dir, f))
			out += string(b)
		}
		return out
	}
	before := read()
	_ = os.Chmod(dir, 0o500)
	defer os.Chmod(dir, 0o700)
	for _, s := range []settings{{Email: "b@example.com"}, {Email: "a@example.com"}} {
		if _, err := render(append(rs, route{Host: "b.example.com"}), s); err == nil {
			t.Error("it was written")
		}
	}
	if read() != before || !strings.Contains(before, "a.example.com") {
		t.Errorf("what was there is\n%s", read())
	}
}

// The two renderers are the tile's whole output: traefik's static config
// (entry points, the file provider, ACME) and the per-host dynamic routers.
// Pinned exactly, so a change to what traefik is told is a deliberate diff.
func TestStaticConfig(t *testing.T) {
	got := staticConfig("/data", settings{Email: "ops@example.com", Staging: true})
	want := `[global]
  checkNewVersion = false

[entryPoints]
  [entryPoints.web]
    address = ":80"
  [entryPoints.websecure]
    address = ":443"

[providers]
  [providers.file]
    directory = "/data/dynamic"
    watch = true

[log]
  level = "INFO"

[ping]
  entryPoint = "web"

[certificatesResolvers.le.acme]
  email = "ops@example.com"
  storage = "/data/acme.json"
  caServer = "https://acme-staging-v02.api.letsencrypt.org/directory"
  [certificatesResolvers.le.acme.tlsChallenge]
`
	if got != want {
		t.Errorf("staticConfig (staging):\n%s\nwant:\n%s", got, want)
	}
	prod := staticConfig("/data", settings{Email: "ops@example.com"})
	if !strings.Contains(prod, `caServer = "https://acme-v02.api.letsencrypt.org/directory"`) {
		t.Errorf("production ACME endpoint missing:\n%s", prod)
	}
	plain := staticConfig("/data", settings{NoTLS: true})
	if strings.Contains(plain, "certificatesResolvers") {
		t.Errorf("--noTls must not configure ACME:\n%s", plain)
	}
}

func TestDynamicConfig(t *testing.T) {
	routes := []route{{Host: "a.example.com", Component: "apps/a", Slot: "web"}, {Host: "b.example.com", Component: "apps/b", Slot: "web"}}
	got := dynamicConfig(routes, settings{}, "http://127.0.0.1:8080")
	want := "[http.routers.ready]\n  rule = \"Host(`ready.xbin.invalid`)\"\n  entryPoints = [\"web\"]\n  service = \"noop@internal\"\n\n" +
		"[http.services.xbin.loadBalancer]\n" +
		"  [[http.services.xbin.loadBalancer.servers]]\n    url = \"http://127.0.0.1:8080\"\n\n" +
		"[http.routers.r0]\n  rule = \"Host(`a.example.com`)\"\n  entryPoints = [\"websecure\"]\n  service = \"xbin\"\n  [http.routers.r0.tls]\n    certResolver = \"le\"\n\n" +
		"[http.routers.r0_http]\n  rule = \"Host(`a.example.com`)\"\n  entryPoints = [\"web\"]\n  service = \"xbin\"\n  middlewares = [\"to-https\"]\n\n" +
		"[http.routers.r1]\n  rule = \"Host(`b.example.com`)\"\n  entryPoints = [\"websecure\"]\n  service = \"xbin\"\n  [http.routers.r1.tls]\n    certResolver = \"le\"\n\n" +
		"[http.routers.r1_http]\n  rule = \"Host(`b.example.com`)\"\n  entryPoints = [\"web\"]\n  service = \"xbin\"\n  middlewares = [\"to-https\"]\n\n" +
		"[http.middlewares.to-https.redirectScheme]\n  scheme = \"https\"\n  permanent = true\n"
	if got != want {
		t.Errorf("dynamicConfig (tls):\n%s\nwant:\n%s", got, want)
	}
	plain := dynamicConfig(routes[:1], settings{NoTLS: true}, "http://127.0.0.1:8080")
	if strings.Contains(plain, "websecure") || strings.Contains(plain, "to-https") || !strings.Contains(plain, "entryPoints = [\"web\"]") {
		t.Errorf("--noTls must route :80 only, no redirect:\n%s", plain)
	}
	if empty := dynamicConfig(nil, settings{}, "http://x"); strings.Contains(empty, "to-https") || !strings.Contains(empty, readyHost) {
		t.Errorf("no routes ⇒ no redirect middleware, and the ready route:\n%s", empty)
	}
	// one tile under several hostnames (xbind D79): a router — and so a
	// certificate — per host, all to the same xbind door
	multi := dynamicConfig([]route{{Host: "shop.example.com", Component: "apps/web", Slot: "web"},
		{Host: "www.example.net", Component: "apps/web", Slot: "web"}}, settings{}, "http://x")
	for _, want := range []string{"Host(`shop.example.com`)", "Host(`www.example.net`)", "[http.routers.r1.tls]"} {
		if !strings.Contains(multi, want) {
			t.Errorf("two hostnames of one tile: missing %q in\n%s", want, multi)
		}
	}
}

// Traefik listens before it has read its routes, and answers every host with
// its 404 meanwhile: the tile isn't up until the ready route is there.
func TestServesOnceTheRoutesAreThere(t *testing.T) {
	routes := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != readyHost {
			t.Errorf("a tile's site is asked: %s", r.Host)
		}
		if routes {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	defer func(a string) { webAddr = a }(webAddr)
	webAddr = srv.Listener.Addr().String()
	if serves("") {
		t.Error("up with no route read")
	}
	if routes = true; !serves("") {
		t.Error("not up with the routes read")
	}
}
