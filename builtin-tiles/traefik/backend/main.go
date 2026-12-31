// Traefik ingress terminator backend (docs/ingress.md).
//
// The shape: xbind owns the ROUTE TABLE (which public hostname → which tile,
// bound by the owner); this tile owns TLS. It polls its slice of the route
// table (GET /api/xbin/ingress-routes — scoped to routes bound through it),
// renders traefik config (one router per host → the one "xbin" service:
// XBIN_INGRESS_FORWARD_URL, xbind's ingress-forward door), and supervises a
// traefik process that listens on :80/:443 inside this sandbox — published to
// the real host ports via the runtime L4 relay. Certificates come from
// traefik's native ACME (Let's Encrypt), persisted in the certs resource, so
// no certificate machinery ever lives in the xbind daemon.
//
// Traffic path: internet → host :443 → (xbind L4 relay) → traefik (TLS ends
// here) → 10.0.2.2:8642 (relay gateway forward) → xbind ingress-forward →
// target tile, as the anonymous `ingress` principal on its declared paths.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const pollEvery = 15 * time.Second

// traefikWanted is the traefik that this tile's setup installs (xbin.json's V).
// While that can't be had the tile goes on with the one it had before
// (setupFallback), and GET /state says so.
const traefikWanted = "3.8.3"

type route struct {
	Host      string `json:"host"`
	Component string `json:"component"`
	Slot      string `json:"slot"`
	Zone      string `json:"zone,omitempty"`
}

// settings is the owner-editable ACME config (index.html drives it).
type settings struct {
	Email   string `json:"email"`           // ACME account email
	Staging bool   `json:"staging"`         // Let's Encrypt staging endpoint (test without rate limits)
	NoTLS   bool   `json:"noTls,omitempty"` // plain :80 only (behind an external TLS front)
}

type state struct {
	mu       sync.Mutex
	routes   []route
	set      settings
	lastErr  string
	traefik  *exec.Cmd
	version  string // the traefik that is there; "" when it doesn't say
	restarts int
}

var st state

// changed tells who shows the tile that what it shows changed.
var changed = func() {
	go func() {
		ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_ = xbin.TileChanged(ctx)
	}()
}

var tlog = &watchLog{to: os.Stderr, now: time.Now, changed: func() { changed() }}

func dataDir() string {
	d := xbin.Resource("certs")
	if d == "" {
		fmt.Fprintln(os.Stderr, "certs resource not granted yet — approve the pending grant (kept trying)")
		d = "/tmp/traefik-unpersisted"
		_ = os.MkdirAll(d, 0o700)
	}
	return d
}

func loadSettings() settings {
	var s settings
	if b, err := os.ReadFile(filepath.Join(dataDir(), "settings.json")); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func saveSettings(s settings) error {
	b, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(filepath.Join(dataDir(), "settings.json"), b, 0o600)
}

// fetchRoutes pulls this terminator's route slice from xbind.
func fetchRoutes(ctx context.Context) ([]route, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://xbin/api/xbin/ingress-routes", nil)
	resp, err := xbin.Client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ingress-routes: %s", resp.Status)
	}
	var out struct {
		Routes []route `json:"routes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	sort.Slice(out.Routes, func(i, j int) bool { return out.Routes[i].Host < out.Routes[j].Host })
	return out.Routes, nil
}

// staticConfig renders traefik's static config. The file provider watches the
// dynamic dir, so route changes hot-reload without a traefik restart; only a
// settings change (ACME email/staging/TLS mode) restarts the process.
//
// Which key exchange a visitor gets is left to traefik's own list: it has
// X25519MLKEM768 first and the ones older browsers need after it. A list of
// ours (tls.options' curvePreferences) would stay as it is while theirs moves.
// The look for a newer traefik is off: which one runs is the setup's pin, and
// traefik says that it collects usage data with it.
func staticConfig(dir string, s settings) string {
	var b strings.Builder
	fmt.Fprintf(&b, `[global]
  checkNewVersion = false

[entryPoints]
  [entryPoints.web]
    address = ":80"
  [entryPoints.websecure]
    address = ":443"

[providers]
  [providers.file]
    directory = %q
    watch = true

[log]
  level = "INFO"

[ping]
  entryPoint = "web"
`, filepath.Join(dir, "dynamic"))
	if !s.NoTLS {
		acme := "https://acme-v02.api.letsencrypt.org/directory"
		if s.Staging {
			acme = "https://acme-staging-v02.api.letsencrypt.org/directory"
		}
		fmt.Fprintf(&b, `
[certificatesResolvers.le.acme]
  email = %q
  storage = %q
  caServer = %q
  [certificatesResolvers.le.acme.tlsChallenge]
`, s.Email, filepath.Join(dir, "acme.json"), acme)
	}
	return b.String()
}

// dynamicConfig renders the per-host routers. Every router forwards to the
// one xbin service — xbind re-resolves the Host and enforces the target
// tile's public paths, so a rogue config here can't reroute anything.
func dynamicConfig(routes []route, s settings, forwardURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[http.routers.ready]\n  rule = \"Host(`%s`)\"\n  entryPoints = [\"web\"]\n  service = \"noop@internal\"\n\n", readyHost)
	fmt.Fprintf(&b, "[http.services.xbin.loadBalancer]\n")
	fmt.Fprintf(&b, "  [[http.services.xbin.loadBalancer.servers]]\n    url = %q\n\n", forwardURL)
	for i, r := range routes {
		name := fmt.Sprintf("r%d", i)
		if s.NoTLS {
			fmt.Fprintf(&b, "[http.routers.%s]\n  rule = \"Host(`%s`)\"\n  entryPoints = [\"web\"]\n  service = \"xbin\"\n\n", name, r.Host)
			continue
		}
		// HTTPS router with ACME…
		fmt.Fprintf(&b, "[http.routers.%s]\n  rule = \"Host(`%s`)\"\n  entryPoints = [\"websecure\"]\n  service = \"xbin\"\n  [http.routers.%s.tls]\n    certResolver = \"le\"\n\n", name, r.Host, name)
		// …and an http→https redirect for the same host.
		fmt.Fprintf(&b, "[http.routers.%s_http]\n  rule = \"Host(`%s`)\"\n  entryPoints = [\"web\"]\n  service = \"xbin\"\n  middlewares = [\"to-https\"]\n\n", name, r.Host)
	}
	if !s.NoTLS && len(routes) > 0 {
		b.WriteString("[http.middlewares.to-https.redirectScheme]\n  scheme = \"https\"\n  permanent = true\n")
	}
	return b.String()
}

// replaceFile writes a file whole or not at all: on a disk that is full the one
// that is there stays, which traefik can still start with.
func replaceFile(path, tmp string, b []byte) error {
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// render writes config; reports whether the STATIC half changed (→ restart).
func render(routes []route, s settings) (staticChanged bool, err error) {
	dir := dataDir()
	dyn := filepath.Join(dir, "dynamic")
	if err := os.MkdirAll(dyn, 0o700); err != nil {
		return false, err
	}
	fwd := os.Getenv("XBIN_INGRESS_FORWARD_URL")
	if fwd == "" {
		return false, fmt.Errorf("XBIN_INGRESS_FORWARD_URL not set — is this tile's provides {kind:\"ingress\"} intact?")
	}
	stat := staticConfig(dir, s)
	statPath := filepath.Join(dir, "traefik.toml")
	old, _ := os.ReadFile(statPath)
	if string(old) != stat {
		if err := replaceFile(statPath, statPath+".new", []byte(stat)); err != nil {
			return false, err
		}
		staticChanged = true
	}
	dynCfg := dynamicConfig(routes, s, fwd)
	dynPath := filepath.Join(dyn, "routes.toml")
	oldDyn, _ := os.ReadFile(dynPath)
	if string(oldDyn) != dynCfg {
		if err := replaceFile(dynPath, filepath.Join(dir, "routes.new"), []byte(dynCfg)); err != nil { // (not beside it: traefik watches that folder)
			return false, err
		}
	}
	return staticChanged, nil
}

// traefikVersion is the version that the traefik there is says it has.
func traefikVersion() string {
	out, _ := exec.Command("traefik", "version").Output()
	if m := regexp.MustCompile(`(?m)^Version:\s*(\S+)`).FindSubmatch(out); m != nil {
		return string(m[1])
	}
	return ""
}

// supervise (re)starts traefik on the current static config.
func supervise(restart bool) {
	version := traefikVersion()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.version = version
	if st.traefik != nil && !restart {
		return
	}
	if st.traefik != nil && st.traefik.Process != nil {
		_ = st.traefik.Process.Kill()
		_, _ = st.traefik.Process.Wait()
		st.traefik = nil
	}
	cmd := exec.Command("traefik", "--configfile", filepath.Join(dataDir(), "traefik.toml"))
	cmd.Stdout, cmd.Stderr = tlog, tlog // the tile's log, its errors kept (certs.go)
	if err := cmd.Start(); err != nil {
		st.lastErr = "traefik start: " + err.Error()
		return
	}
	st.traefik = cmd
	st.restarts++
	go func() {
		_ = cmd.Wait()
		st.mu.Lock()
		if st.traefik == cmd {
			st.traefik = nil
			st.lastErr = "traefik exited"
		}
		st.mu.Unlock()
		changed()
	}()
}

// reconcile is the whole control loop body: routes → config → process.
func reconcile(ctx context.Context) {
	routes, err := fetchRoutes(ctx)
	st.mu.Lock()
	if err != nil {
		st.lastErr = err.Error()
		st.mu.Unlock()
		return
	}
	if !reflect.DeepEqual(routes, st.routes) {
		defer changed()
	}
	st.routes = routes
	set := st.set
	running := st.traefik != nil
	st.lastErr = ""
	// ACME can't run without an account email — serve plain :80 until the
	// owner sets one, and say so, rather than crash-looping traefik.
	if !set.NoTLS && set.Email == "" {
		set.NoTLS = true
		st.lastErr = "TLS is OFF until you set an ACME email in settings"
	}
	st.mu.Unlock()

	staticChanged, err := render(routes, set)
	if err != nil {
		st.mu.Lock()
		st.lastErr = err.Error()
		st.mu.Unlock()
		if _, none := os.Stat(filepath.Join(dataDir(), "traefik.toml")); running || none != nil {
			return
		}
		// better the sites of before than none
	}
	// the dynamic config is hot-reloaded by traefik's file watcher
	if staticChanged || !running {
		supervise(true)
	}
}

// awaitTraefik returns once traefik has its routes and serves the certificates
// that are there, or ctx ends. As soon as this backend answers, a visitor's connection comes: the
// one that started the tile, or the next after a change to it. Traefik listens
// before it has read its routes, and gives a certificate of its own meanwhile,
// which browsers warn of, or none.
func awaitTraefik(ctx context.Context) {
	st.mu.Lock()
	routes, runs := st.routes, st.traefik != nil
	st.mu.Unlock()
	if !runs {
		return
	}
	host := ""
	for _, c := range readCerts(acmeFile()) {
		if i := slices.IndexFunc(routes, func(r route) bool { return slices.Contains(c.Hosts, r.Host) }); i >= 0 {
			host = routes[i].Host
		}
	}
	for ctx.Err() == nil && !serves(host) {
		time.Sleep(10 * time.Millisecond)
	}
}

// readyHost is a route that traefik answers by itself (418). It reads the
// file with the routes as one, so where this one is, all are: until then every
// host gets its 404. No tile is asked, for that would start it.
const readyHost = "ready.xbin.invalid"

var webAddr = "127.0.0.1:80" // (a test's own)

// serves: traefik has its routes, and host's own certificate where it has one.
func serves(host string) bool {
	r, err := http.NewRequest("GET", "http://"+webAddr+"/", nil)
	if err != nil {
		return false
	}
	r.Host, r.Close = readyHost, true
	res, err := (&http.Client{Timeout: time.Second}).Do(r)
	if err != nil {
		return false
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusTeapot {
		return false
	}
	if host == "" || st.withoutTLS() {
		return true
	}
	// (whether it is a good one is the visitor's to say, not whether it is served)
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", "127.0.0.1:443", &tls.Config{ServerName: host, InsecureSkipVerify: true})
	if err != nil {
		return false
	}
	defer c.Close()
	return c.ConnectionState().PeerCertificates[0].VerifyHostname(host) == nil
}

func (s *state) withoutTLS() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set.NoTLS || s.set.Email == ""
}

func main() {
	st.set = loadSettings()

	first, done := context.WithTimeout(context.Background(), 3*time.Second) // (xbind gives a start five)
	reconcile(first)
	awaitTraefik(first)
	done()
	go func() {
		ctx := context.Background()
		for range time.Tick(pollEvery) {
			reconcile(ctx)
		}
	}()

	mux := http.NewServeMux()
	// Status for the tile UI (its own frontend is admin of it).
	mux.Handle("GET /state", xbin.RoleFunc("reader", func(w http.ResponseWriter, r *http.Request) {
		certs := readCerts(acmeFile())
		st.mu.Lock()
		defer st.mu.Unlock()
		c := xbin.Caller(r)
		wanted := ""
		if st.version != "" && st.version != traefikWanted {
			wanted = traefikWanted
		}
		_, _ = xbin.JSONETag(w, r, map[string]any{
			"version": st.version, "wanted": wanted,
			"routes": st.routes, "settings": st.set,
			"running": st.traefik != nil, "restarts": st.restarts,
			"error":     st.lastErr,
			"acmeReady": st.set.NoTLS || st.set.Email != "",
			"certs":     certs, "troubles": tlog.troubles(certs),
			"mayChange": xbin.RoleSatisfies(c.Role, "writer") && (c.User == "" || c.UserCanWrite()),
		})
	}))
	mux.Handle("POST /settings", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		var s settings
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := saveSettings(s); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		st.mu.Lock()
		st.set = s
		st.mu.Unlock()
		go reconcile(context.Background()) // outlives this request
		w.WriteHeader(http.StatusNoContent)
	}))
	xbin.Serve(mux)
}
