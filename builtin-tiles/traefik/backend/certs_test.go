package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// certPEM is a certificate for host, valid 90 days from at.
func certPEM(t *testing.T, host, org string, at time.Time) string {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	x := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: host, Organization: []string{org}}, NotBefore: at, NotAfter: at.Add(90 * 24 * time.Hour), DNSNames: []string{host}}
	der, err := x509.CreateCertificate(rand.Reader, x, x, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestReadCerts(t *testing.T) {
	at := time.Unix(1_790_000_000, 0)
	f := filepath.Join(t.TempDir(), "acme.json")
	entry := func(host, org string) map[string]any {
		return map[string]any{"domain": map[string]any{"main": host}, "certificate": certPEM(t, host, org, at), "key": "THE-KEY", "Store": "default"}
	}
	b, _ := json.Marshal(map[string]any{"le": map[string]any{"Account": map[string]any{"Email": "ops@example.com"},
		"Certificates": []any{entry("shop.example.com", "Let's Encrypt"), entry("blog.example.com", "(STAGING) Let's Encrypt"), map[string]any{"domain": map[string]any{"main": "bad"}, "certificate": "!!"}}}})
	if err := os.WriteFile(f, b, 0o600); err != nil {
		t.Fatal(err)
	}
	c := readCerts(f)
	if len(c) != 2 || c[0].Hosts[0] != "blog.example.com" || !c[0].SelfTest || c[1].SelfTest || c[1].Issuer != "Let's Encrypt" ||
		c[1].Until != at.Add(90*24*time.Hour).UnixMilli() || c[1].From != at.UnixMilli() {
		t.Fatalf("%+v", c)
	}
	if out, _ := json.Marshal(c); strings.Contains(string(out), "THE-KEY") {
		t.Fatal("a key came out")
	}
	for _, path := range []string{filepath.Join(t.TempDir(), "none.json"), f + "x"} {
		_ = os.WriteFile(f+"x", []byte("{"), 0o600)
		if c := readCerts(path); c == nil || len(c) != 0 {
			t.Fatalf("%s: %v", path, c)
		}
	}
}

// traefik's error lines are kept with their host and the reason, a host's
// repeats counted; all of it still reaches the log.
func TestWatchLog(t *testing.T) {
	var to bytes.Buffer
	now, changes := time.Unix(1_790_000_000, 0), 0
	l := &watchLog{to: &to, now: func() time.Time { return now }, changed: func() { changes++ }}
	acme := `2026-12-26T14:00:00Z ERR Unable to obtain ACME certificate for domains error="unable to generate a certificate for the domains [shop.example.com]: error: one or more domains had a problem:\n[shop.example.com] acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A for shop.example.com" ACME CA=https://acme-v02.api.letsencrypt.org/directory acmeCA=https://acme-v02.api.letsencrypt.org/directory domains=["shop.example.com"] providerName=le.acme routerName=r0@file rule=Host(` + "`shop.example.com`" + `)`
	in := "2026-12-26T13:59:00Z INF Starting provider *acme.Provider\n" + acme + "\n" + "2026-12-26T14:01:00Z ERR error=\"accept tcp [::]:80: use of closed network connection\" entryPointName=web\n"
	for _, part := range []string{in[:40], in[40:300], in[300:], acme + "\n"} { // as it comes: cut anywhere
		if n, err := l.Write([]byte(part)); n != len(part) || err != nil {
			t.Fatal(n, err)
		}
	}
	if to.String() != in+acme+"\n" || changes != 2 {
		t.Fatalf("passed on: %d bytes, %d changes", to.Len(), changes)
	}
	got := l.troubles(nil)
	if len(got) != 2 || got[0].Host != "shop.example.com" || got[0].Count != 2 || !strings.HasPrefix(got[0].Text, "Unable to obtain ACME certificate for domains: ") || !strings.Contains(got[0].Text, "NXDOMAIN") {
		t.Fatalf("%+v", got)
	}
	if got[1].Host != "" || got[1].Text != "accept tcp [::]:80: use of closed network connection" {
		t.Fatalf("%+v", got[1])
	}
	// the certificate came: it is over
	if got := l.troubles([]cert{{Hosts: []string{"shop.example.com"}, From: now.Add(-30 * time.Minute).UnixMilli()}}); len(got) != 1 {
		t.Fatalf("after the certificate: %+v", got)
	}
}
