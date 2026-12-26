package main

// certs.go — what the tile's native view shows beside the routes: each
// host's certificate (read from traefik's acme.json: names and dates, never
// a key) and what traefik said went wrong (its error lines, as they pass
// through to the tile's log).

import (
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// cert is a certificate as GET /state says it (times are unix ms).
type cert struct {
	Hosts    []string `json:"hosts"`
	From     int64    `json:"from"`
	Until    int64    `json:"until"`
	Issuer   string   `json:"issuer"`
	SelfTest bool     `json:"test,omitempty"` // of Let's Encrypt's staging: browsers refuse it
}

// readCerts reads the certificates out of an acme.json. Nothing for a file
// that isn't there or can't be read: there are none yet.
func readCerts(path string) []cert {
	out := []cert{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	var f map[string]struct {
		Certificates []struct {
			Domain struct {
				Main string   `json:"main"`
				SANs []string `json:"sans"`
			} `json:"domain"`
			Certificate string `json:"certificate"`
		}
	}
	if json.Unmarshal(b, &f) != nil {
		return out
	}
	for _, r := range f {
		for _, c := range r.Certificates {
			chain, err := base64.StdEncoding.DecodeString(c.Certificate)
			if err != nil {
				continue
			}
			p, _ := pem.Decode(chain)
			if p == nil {
				continue
			}
			x, err := x509.ParseCertificate(p.Bytes)
			if err != nil {
				continue
			}
			issuer := x.Issuer.CommonName
			if len(x.Issuer.Organization) > 0 {
				issuer = x.Issuer.Organization[0]
			}
			out = append(out, cert{Hosts: append([]string{c.Domain.Main}, c.Domain.SANs...), From: x.NotBefore.UnixMilli(), Until: x.NotAfter.UnixMilli(),
				Issuer: issuer, SelfTest: strings.Contains(issuer, "STAGING") || strings.Contains(x.Issuer.CommonName, "STAGING")})
		}
	}
	slices.SortFunc(out, func(a, b cert) int { return strings.Compare(a.Hosts[0], b.Hosts[0]) })
	return out
}

// trouble is an error traefik logged, the newest of its kind for its host.
type trouble struct {
	At    int64  `json:"at"` // unix ms
	Host  string `json:"host,omitempty"`
	Text  string `json:"text"`
	Count int    `json:"count"`
}

const maxTroubles = 20

// watchLog passes traefik's output on to the tile's log and keeps its last
// errors.
type watchLog struct {
	to      io.Writer
	now     func() time.Time
	changed func() // called after an error was kept

	mu   sync.Mutex
	part []byte // a line not ended yet
	last []trouble
}

func (l *watchLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.part = append(l.part, p...)
	kept := false
	for {
		i := bytes.IndexByte(l.part, '\n')
		if i < 0 {
			break
		}
		kept = l.line(string(l.part[:i])) || kept
		l.part = l.part[i+1:]
	}
	if len(l.part) > 64<<10 {
		l.part = nil // no line is that long
	}
	l.mu.Unlock()
	if kept {
		l.changed()
	}
	return l.to.Write(p)
}

var (
	errLine  = regexp.MustCompile(`(?:^|\s)(?:ERR|level=error)\s+(.*)$`)
	ansi     = regexp.MustCompile("\x1b\\[[0-9;]*m")
	errField = regexp.MustCompile(`(?:^|\s)error="((?:[^"\\]|\\.)*)"`)
	domField = regexp.MustCompile(`domains?=\[?"?\\?"?([a-zA-Z0-9.*-]+\.[a-zA-Z0-9-]+)`)
	field    = regexp.MustCompile(`\s(?:ACME )?[a-zA-Z]+=(?:"(?:[^"\\]|\\.)*"|\[[^\]]*\]|\S+)`)
)

// line keeps a line that is an error (l.mu held), and reports whether it was.
func (l *watchLog) line(s string) bool {
	m := errLine.FindStringSubmatch(ansi.ReplaceAllString(s, ""))
	if m == nil {
		return false
	}
	t := trouble{At: l.now().UnixMilli(), Count: 1}
	if d := domField.FindStringSubmatch(m[1]); d != nil {
		t.Host = strings.ToLower(d[1])
	}
	t.Text = strings.TrimSpace(field.ReplaceAllString(" "+m[1], ""))
	if e := errField.FindStringSubmatch(m[1]); e != nil {
		why := strings.TrimSpace(strings.NewReplacer(`\"`, `"`, `\n`, " ", `\\`, `\`).Replace(e[1]))
		if t.Text != "" {
			t.Text += ": "
		}
		t.Text += why
	}
	if r := []rune(t.Text); len(r) > 400 {
		t.Text = string(r[:400]) + "…"
	}
	for i, o := range l.last { // the same host's again: the newest, counted
		if o.Host == t.Host && (o.Host != "" || o.Text == t.Text) {
			t.Count += o.Count
			l.last = slices.Delete(l.last, i, i+1)
			break
		}
	}
	l.last = append(l.last, t)
	if n := len(l.last) - maxTroubles; n > 0 {
		l.last = slices.Delete(l.last, 0, n)
	}
	return true
}

// troubles are the errors kept, the newest first; one about a host whose
// certificate came after it is over.
func (l *watchLog) troubles(certs []cert) []trouble {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []trouble{}
	for i := len(l.last) - 1; i >= 0; i-- {
		t := l.last[i]
		over := t.Host != "" && slices.ContainsFunc(certs, func(c cert) bool {
			return slices.Contains(c.Hosts, t.Host) && c.From+int64(time.Hour/time.Millisecond) > t.At // issued an hour in the past, as they are
		})
		if !over {
			out = append(out, t)
		}
	}
	return out
}

func acmeFile() string { return filepath.Join(dataDir(), "acme.json") }
