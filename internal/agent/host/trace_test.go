package host

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent/acp"
)

// covers D354 — the trace extension's frames cross the host as every other
// ACP frame of the session: the daemon's _xbin/trace/<read> request reaches
// the agent unchanged (the one _xbin/ method an agent receives; the host
// keeps only spawn, attach and its own requests' answers), and the agent's
// answer of just under 1 MiB, one line, reaches the daemon whole.
func TestTraceFramesPassThrough(t *testing.T) {
	dir := t.TempDir()
	got := filepath.Join(dir, "request")
	const size = 1<<20 - 256
	inR, inW := io.Pipe()
	var out safeBuf
	h := New(inR, &out, io.Discard)
	done := make(chan int, 1)
	go func() { done <- h.Run() }()
	defer func() {
		inW.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the host did not end")
		}
	}()
	// the agent: keeps the line it is sent, answers it with `size` bytes of text, then reads on
	script := `read -r line; printf '%s\n' "$line" > "$GOT"; printf '{"jsonrpc":"2.0","id":7,"result":{"text":"'; ` +
		`head -c ` + itoa(size) + ` /dev/zero | tr '\0' x; printf '"}}\n'; cat >/dev/null`
	spawn, _ := json.Marshal(acp.SpawnParams{Argv: []string{"sh", "-c", script}, Env: []string{"PATH=" + os.Getenv("PATH"), "GOT=" + got}, Cwd: dir})
	req := &acp.Message{JSONRPC: "2.0", ID: json.RawMessage("7"), Method: acp.MXbinTracePrefix + "head", Params: json.RawMessage(`{"sessionId":"xa-1"}`)}
	for _, m := range []*acp.Message{{Method: acp.MXbinSpawn, Params: spawn}, req} {
		var b bytes.Buffer
		_ = acp.Encode(&b, m)
		if _, err := inW.Write(b.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	var answer *acp.Message
	for answer == nil {
		if time.Now().After(deadline) {
			t.Fatalf("no answer; daemon got %d bytes", len(out.String()))
		}
		time.Sleep(20 * time.Millisecond)
		for _, line := range strings.Split(out.String(), "\n") {
			var m acp.Message
			if json.Unmarshal([]byte(line), &m) == nil && m.IsResponse() && string(m.ID) == "7" {
				answer = &m
			}
		}
	}
	var res struct{ Text string }
	if json.Unmarshal(answer.Result, &res) != nil || len(res.Text) != size || strings.Trim(res.Text, "x") != "" {
		t.Fatalf("the answer: %d bytes of text, want %d", len(res.Text), size)
	}
	b, err := os.ReadFile(got)
	var sent acp.Message
	if err != nil || json.Unmarshal(b, &sent) != nil || sent.Method != req.Method || string(sent.ID) != "7" || string(sent.Params) != string(req.Params) {
		t.Fatalf("the agent got %q (%v)", b, err)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
