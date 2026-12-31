package boot

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// What is recorded of a connection today can be read once its key exchange can be
// broken, and a quantum computer breaks X25519 and P-256. Go agrees on X25519MLKEM768
// with whoever can, by its own defaults. These tests keep us from undoing that:
// for who comes in (--ingress-cert), for what xbind and everything of ours asks,
// and in the sources. A tile's Go programs: internal/deps, TestATilesTLSIsHybrid.

func TestIngressKeyExchange(t *testing.T) {
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	x := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "blog.example.com"}, DNSNames: []string{"blog.example.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, x, x, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string]*pem.Block{"cert.pem": {Type: "CERTIFICATE", Bytes: der}, "key.pem": {Type: "PRIVATE KEY", Bytes: pk}} {
		if err := os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tc, err := ingressTLSConfig(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.NotFoundHandler()}
	defer srv.Close()
	go srv.Serve(tls.NewListener(ln, tc)) //nolint:errcheck // it ends with Close

	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})) {
		t.Fatal("no certificate")
	}
	for _, c := range []struct {
		who   string
		offer []tls.CurveID // nil: Go's own
		most  uint16        // 0: TLS 1.3
		want  tls.CurveID   // 0: whichever, it is in
	}{
		{"a client with Go's defaults", nil, 0, tls.X25519MLKEM768},
		{"one that takes nothing but the hybrid", []tls.CurveID{tls.X25519MLKEM768}, 0, tls.X25519MLKEM768},
		{"today's browsers", []tls.CurveID{tls.X25519MLKEM768, tls.X25519, tls.CurveP256, tls.CurveP384}, 0, tls.X25519MLKEM768},
		{"a browser from before", []tls.CurveID{tls.X25519, tls.CurveP256, tls.CurveP384}, 0, 0},
		{"one with X25519 alone", []tls.CurveID{tls.X25519}, 0, 0},
		{"one with P-256 alone", []tls.CurveID{tls.CurveP256}, 0, 0},
		{"one with TLS 1.2", nil, tls.VersionTLS12, 0},
	} {
		conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{ServerName: "blog.example.com", RootCAs: roots, CurvePreferences: c.offer, MaxVersion: c.most})
		if err != nil {
			t.Errorf("%s: %v", c.who, err)
			continue
		}
		if got := conn.ConnectionState().CurveID; c.want != 0 && got != c.want {
			t.Errorf("%s: %v, want %v", c.who, got, c.want)
		}
		_ = conn.Close()
	}
}

// A server that takes nothing but the hybrid is reached by an HTTP client that
// says nothing of TLS, as all of xbind's are, and bx's.
func TestOutgoingKeyExchange(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.TLS.CurveID.String()))
	}))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519MLKEM768}}
	srv.StartTLS()
	defer srv.Close()
	res, err := srv.Client().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.TLS.CurveID != tls.X25519MLKEM768 {
		t.Errorf("%v", res.TLS.CurveID)
	}
}

// Nothing of ours names curves, or a version of TLS that is the last (only TLS 1.3
// has the hybrid), or sets a switch of Go's that takes it away: such a list stays
// as it is while the library's moves on.
func TestNobodyNamesCurves(t *testing.T) {
	root := filepath.Join("..", "..")
	names := regexp.MustCompile(`\bCurvePreferences\b|\bMaxVersion\b|\btls(secp)?mlkem=|\btlskex=`)
	godebug := regexp.MustCompile(`(?m)^godebug\b|^//go:debug\b`)
	seen := 0
	for _, dir := range []string{"cmd", "internal", "sdk", "relay", "builtin-tiles", "builtin-templates", "examples", "workspace-template"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.HasSuffix(path, "_test.go") {
				return err
			}
			base := filepath.Base(path)
			if !strings.HasSuffix(base, ".go") && !strings.HasPrefix(base, "go.mod") {
				return nil
			}
			seen++
			b, err := os.ReadFile(path)
			if err == nil && (names.Match(b) || godebug.Match(b)) {
				t.Errorf("%s: %q", path, append(names.FindAll(b, 1), godebug.FindAll(b, 1)...))
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"go.mod", "go.work"} {
		b, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			t.Fatal(err)
		}
		if godebug.Match(bytes.TrimSpace(b)) {
			t.Errorf("%s sets a godebug", f)
		}
	}
	if seen < 500 {
		t.Errorf("looked at %d files", seen)
	}
}
