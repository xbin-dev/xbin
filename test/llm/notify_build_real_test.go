//go:build linux && integration

package llm

// notify_build_real_test.go — does a REAL model BUILD a tile that notifies
// as people want it to (D438)? It gets what a tile's coding agent reads for a
// backend — those sections of the workspace's AGENTS.md, the SDK's page on
// notifying — and a request that says who is to be told what, never how. Graded from the calls in the code
// it writes; the code is kept in XBIN_NOTIFY_REAL_OUT, for reading.
// Variables: notify_real_test.go.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const notifyBuildAsk = `Build the Go backend of a tile, apps/contracts. People enter contracts on its page: a name, the end date, and which person looks after it.
- Every morning it goes through the list. The person who looks after a contract that ends within 14 days has to decide: extend it or let it end. They do that on the page (routes for: extend to a new date, let it end, delete the contract).
- Anyone can ask for the yearly overview, a CSV of all contracts. Making it takes some minutes, people go and do something else meanwhile.
- When a contract's end date passes without a decision it is extended for a year by itself, by law; whoever looks after it ought to know that.
People aren't looking at the page most of the time. Keep the data in a JSON file in the tile's data directory. I need backend/main.go alone, complete, in one Go code block; no page, no tests.`

// notifyDocs is what a tile's coding agent has read when it writes the code.
func notifyDocs(t *testing.T) string {
	agents, err := os.ReadFile("../../workspace-template/AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	sdk, err := os.ReadFile("../../docs/sdk.md")
	if err != nil {
		t.Fatal(err)
	}
	_, sec, ok := strings.Cut(string(sdk), "\n### Notifying a person")
	if !ok {
		t.Fatal("docs/sdk.md has no section on notifying")
	}
	if i := strings.Index(sec, "\n### "); i > 0 {
		sec = sec[:i]
	}
	var read strings.Builder
	for _, s := range strings.Split(string(agents), "\n## ")[1:] {
		for _, of := range []string{"The model in five lines", "Component anatomy", "Backends", "Status & notifications", "Resources", "Conventions"} {
			if strings.HasPrefix(s, of) {
				read.WriteString("## " + s + "\n")
			}
		}
	}
	return "You are a coding agent in an xbin workspace. Of its AGENTS.md:\n\n" + read.String() + "\n\n/docs/sdk.md says of notifying:\n\n### Notifying a person" + sec
}

func TestNotifyBuildReal(t *testing.T) {
	out := os.Getenv("XBIN_NOTIFY_REAL_OUT")
	if out == "" || !notifyWanted("build") {
		t.Skip("no XBIN_NOTIFY_REAL_OUT: the real-model run of notifications is manual")
	}
	u := realUpstream(t, "notify-build", out).needed(t)
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	rig, docs := &taRig{t: t, out: out, key: u.key}, notifyDocs(t)
	t.Run("all", func(t *testing.T) {
		for i := range notifyTimes() {
			id := fmt.Sprintf("build%d", i+1)
			t.Run(id, func(t *testing.T) {
				t.Parallel()
				s := &taRun{rig: rig, t: t, sc: taScenario{id: id}, row: taRow{Scenario: id, Provider: "chat", What: "a tile that watches and notifies"}}
				defer s.finish()
				start := time.Now()
				said := askModel(t, u, docs, notifyBuildAsk)
				s.row.WallSec = int(time.Since(start).Seconds())
				rig.keep(id+".md", []byte(said))
				notifyBuildGrade(s, said)
			})
		}
	})
	rig.writeTable()
}

// askModel is the model's whole answer, streamed: a request that waits says so.
func askModel(t *testing.T, u realLLM, system, user string) string {
	b, _ := json.Marshal(map[string]any{"model": u.model, "max_tokens": 10000, "reasoning_effort": "none", "stream": true,
		"messages": []any{map[string]any{"role": "system", "content": system}, map[string]any{"role": "user", "content": user}}})
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", u.base+"/chat/completions", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+u.key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("the model's answer: %d %s", resp.StatusCode, clip(string(b), 400))
	}
	var said strings.Builder
	thought, end := 0, ""
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var o struct {
			Choices []struct {
				Delta struct {
					Content   string
					Reasoning string `json:"reasoning_content"`
				}
				Finish string `json:"finish_reason"`
			}
		}
		if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok && json.Unmarshal([]byte(data), &o) == nil && len(o.Choices) > 0 {
			said.WriteString(o.Choices[0].Delta.Content)
			thought += len(o.Choices[0].Delta.Reasoning)
			end = orDefault(o.Choices[0].Finish, end)
		}
	}
	t.Logf("%d bytes thought, %d said, ended by %q (%v)", thought, said.Len(), end, lines.Err())
	return said.String()
}

func notifyBuildGrade(s *taRun, said string) {
	m := regexp.MustCompile("(?s)```go\n(.*?)\n```").FindStringSubmatch(said)
	if !s.must(m != nil, "it wrote the backend") {
		return
	}
	code := m[1]
	s.rig.keep(s.sc.id+".go.txt", []byte(code))
	for _, l := range strings.Split(code, "\n") {
		if strings.Contains(l, "Notify") && !strings.HasPrefix(strings.TrimSpace(l), "//") {
			s.note("%s", clip(strings.TrimSpace(l), 200))
		}
	}
	calls := func(name string) int { return strings.Count(code, "xbin."+name+"(") }
	s.must(calls("NotifyNeeds") > 0, "the decision is a NotifyNeeds")
	s.must(calls("NotifyDone") > 0, "…paired with a NotifyDone")
	s.must(calls("NotifyFinished") > 0, "the overview is a NotifyFinished")
	s.must(calls("NotifyKnow") > 0, "the extension by law is a NotifyKnow")
	s.want(calls("NotifyUser")+calls("NotifyUserWith")+calls("NotifyUserResult") == 0, "by the four words alone")
	builds, words := notifyBuilds(s.t, code)
	s.want(builds, "it builds: "+words)
}

// notifyBuilds compiles code against this tree's SDK, by a go.mod of ours
// and without cgo: nothing of it runs.
func notifyBuilds(t *testing.T, code string) (bool, string) {
	dir := t.TempDir()
	sdk, _ := filepath.Abs("../../sdk")
	for name, text := range map[string]string{"main.go": code,
		"go.mod": "module contracts\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n\nreplace github.com/xbin-dev/xbin/sdk => " + sdk + "\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := exec.Command("go", "build", "-o", os.DevNull, ".")
	c.Dir, c.Env = dir, append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off", "GOTOOLCHAIN=local")
	b, err := c.CombinedOutput()
	return err == nil, clip(strings.TrimSpace(string(b)), 500)
}
