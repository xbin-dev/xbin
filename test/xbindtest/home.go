//go:build linux

package xbindtest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// WriteHome writes files (paths relative to the home) into the home of the
// person cred authenticates, THROUGH A SESSION of theirs — a terminal on
// tile — never from the host: a person's home may be an encrypted volume
// that exists only inside their sessions (D254; plans/homes/
// encrypted-homes.md §4.3). Contents travel base64-encoded; files are made
// mode 0600 and their directories 0700. The session is ended after.
func (d *Daemon) WriteHome(t testing.TB, tile string, files map[string]string, cred ...Header) {
	t.Helper()
	var script strings.Builder
	script.WriteString("set -e; umask 077; ")
	for rel, body := range files {
		p := "$HOME/" + strings.TrimPrefix(path.Clean("/"+rel), "/")
		fmt.Fprintf(&script, "mkdir -p \"$(dirname %q)\"; printf %%s %s | base64 -d > %q; ", p, base64.StdEncoding.EncodeToString([]byte(body)), p)
	}
	out, code := d.RunInSession(t, tile, script.String(), cred...)
	if code != 0 {
		t.Fatalf("writing into the home through a session on %s: exit %d\n%s", tile, code, out)
	}
}

// RunInSession runs script in a new terminal session on tile as cred and
// returns what it printed and its exit status; the session is ended after.
func (d *Daemon) RunInSession(t testing.TB, tile, script string, cred ...Header) (string, int) {
	t.Helper()
	conn, r, err := d.Dial(t, "/ws/term?cwd="+tile, cred...)
	if err != nil {
		t.Fatalf("/ws/term on %s: %v (%d %s)", tile, err, r.Status, r)
	}
	defer conn.Close()
	id := ""
	var out strings.Builder
	const begin, end = "__XBT_BEGIN__", "__XBT_END__"
	// (the markers are typed split by an empty quote: the echoed command
	// line never holds them)
	line := "stty -echo; echo __XBT_BEGIN''__; ( " + script + " ); echo __XBT_END''__=$?\n"
	sent := false
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		kind, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("the session on %s ended: %v\n%s", tile, err, out.String())
		}
		if kind == websocket.TextMessage {
			var c struct{ Op, ID string }
			if json.Unmarshal(msg, &c) == nil && c.Op == "session" && c.ID != "" {
				id = c.ID
				if !sent {
					sent = true
					if err := conn.WriteMessage(websocket.BinaryMessage, []byte(line)); err != nil {
						t.Fatal(err)
					}
				}
			}
			continue
		}
		out.Write(msg)
		text := strings.ReplaceAll(out.String(), "\r", "")
		if i := strings.LastIndex(text, end+"="); i >= 0 {
			rest := text[i+len(end)+1:]
			if j := strings.IndexByte(rest, '\n'); j >= 0 {
				code := 0
				fmt.Sscanf(rest[:j], "%d", &code)
				body := text[:i]
				if k := strings.Index(body, begin+"\n"); k >= 0 {
					body = body[k+len(begin)+1:]
				}
				if id != "" {
					d.Call(t, "DELETE", "/ws/term?session="+id, nil, cred...)
				}
				return strings.TrimSpace(body), code
			}
		}
	}
	t.Fatalf("the session on %s never finished:\n%s", tile, out.String())
	return "", -1
}
