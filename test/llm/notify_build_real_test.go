//go:build linux && integration

package llm

// notify_build_real_test.go — does a REAL model BUILD a tile that notifies
// as people want it to (D438)? It gets what a tile's coding agent reads for a
// backend — those sections of the workspace's AGENTS.md, the SDK's page on
// notifying — and a request that says who is to hear of what, never how
// (notify_grade_test.go: contracts, whose dates pass; requests, which others
// answer). Code that doesn't compile, or a route that doesn't answer, goes
// back with the words an agent would have read in its terminal. Then the tile
// runs and people live with it for two weeks. Manual:
//
//	XBIN_HARNESS_REAL_MODEL, XBIN_NOTIFY_REAL_OUT, …TIMES, …ONLY   notify_real_test.go;
//	                          its scenarios here: contracts, requests
//	XBIN_NOTIFY_REAL_DOCS     another checkout's root, whose AGENTS.md and
//	                          sdk.md it reads (default this one's)
//	XBIN_NOTIFY_REAL_EFFORT   reasoning_effort (default none; "-" names none)
//	XBIN_NOTIFY_REAL_AGAIN=1  no model: the code that is in …OUT already is led again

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
	"slices"
	"strings"
	"testing"
	"time"
)

// notifyRounds is how often it may write its code.
const notifyRounds = 6

// notifyDocs is what a tile's coding agent has read when it writes the code.
func notifyDocs(t *testing.T) string {
	root := orDefault(os.Getenv("XBIN_NOTIFY_REAL_DOCS"), "../..")
	agents, err := os.ReadFile(filepath.Join(root, "workspace-template/AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	sdk, err := os.ReadFile(filepath.Join(root, "docs/sdk.md"))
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
	if out == "" {
		t.Skip("no XBIN_NOTIFY_REAL_OUT: the real-model run of notifications is manual")
	}
	again := os.Getenv("XBIN_NOTIFY_REAL_AGAIN") != ""
	u := realUpstream(t, "notify-build", out)
	if !again {
		u = u.needed(t)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	rig, docs := &taRig{t: t, out: out, key: u.key}, notifyDocs(t)
	t.Run("all", func(t *testing.T) {
		for _, ask := range notifyAsks {
			for i := range notifyTimes() {
				if !notifyWanted(ask.id) {
					continue
				}
				id := fmt.Sprintf("%s%d", ask.id, i+1)
				t.Run(id, func(t *testing.T) {
					t.Parallel()
					s := &taRun{rig: rig, t: t, sc: taScenario{id: id}, row: taRow{Scenario: id, Provider: "chat", What: "a tile that notifies"}}
					defer s.finish()
					bin, code := "", ""
					if again {
						if b, err := os.ReadFile(filepath.Join(out, id+".go.txt")); err == nil {
							code = string(b)
							bin, _ = notifyBuild(t, t.TempDir(), code)
						}
					} else if bin, code = notifyWrites(s, u, docs, ask); bin != "" {
						rig.keep(id+".go.txt", []byte(code))
					}
					if s.must(bin != "", "it writes a backend that works") {
						notifyLead(s, bin, code, ask)
					}
				})
			}
		}
	})
	rig.writeTable()
}

// notifyWrites has the model write the backend until it works ("": it never does).
func notifyWrites(s *taRun, u realLLM, docs string, ask notifyAsk) (bin, code string) {
	start := time.Now()
	defer func() { s.row.TurnSec = int(time.Since(start).Seconds()) }()
	msgs := []map[string]string{{"role": "system", "content": docs}, {"role": "user", "content": ask.text}}
	for round := 1; round <= notifyRounds; round++ {
		said := askModel(s.t, u, msgs)
		s.rig.keep(fmt.Sprintf("%s.%d.md", s.sc.id, round), []byte(said))
		problem := "I found no complete backend/main.go in a ```go block."
		if m := regexp.MustCompile("(?s)```go\n(.*?)\n```").FindStringSubmatch(said); m != nil {
			code = m[1]
			if bin, problem = notifyBuild(s.t, s.t.TempDir(), code); problem != "" {
				problem = "go build says:\n" + problem
			} else {
				g := &notifyGrader{notifyTile: newNotifyTile(s.t, ask.tile, bin, false, ask.people...)}
				ask.try(g)
				if g.broken == "" {
					return bin, code
				}
				problem = "It builds. I tried its routes: " + g.broken
			}
		}
		s.note("round %d: %s", round, clip(problem, 300))
		msgs = append(msgs, map[string]string{"role": "assistant", "content": said},
			map[string]string{"role": "user", "content": problem + "\n\nCorrect it, and give me the whole of backend/main.go again."})
	}
	return "", ""
}

// notifyLead leads the tile through its two weeks and says how it was.
func notifyLead(s *taRun, bin, code string, ask notifyAsk) {
	g := &notifyGrader{notifyTile: newNotifyTile(s.t, ask.tile, bin, false, ask.people...)}
	ask.lead(g)
	g.end()
	s.rig.keep(s.sc.id+".led.txt", []byte(g.log.String()))
	s.note("by %s", notifyWords(code))
	for _, x := range g.titles() {
		s.note("%s", x)
	}
	if !s.must(g.broken == "", "it works for two weeks "+g.broken) {
		return
	}
	for _, kind := range notifyKinds {
		what := kind
		if bad := g.bad[kind]; len(bad) > 0 {
			what = fmt.Sprintf("%s: %d times not, first %s", kind, len(bad), bad[0])
		}
		s.must(len(g.bad[kind]) == 0, what)
	}
}

// notifyWords are the SDK's words code notifies with, and how often.
func notifyWords(code string) string {
	n := map[string]int{}
	var order []string
	for _, m := range regexp.MustCompile(`xbin\.((?:Waits|Notify|ResolveNotification)\w*)\(`).FindAllStringSubmatch(code, -1) {
		if n[m[1]]++; n[m[1]] == 1 {
			order = append(order, m[1])
		}
	}
	slices.Sort(order)
	for i, w := range order {
		order[i] = fmt.Sprintf("%s ×%d", w, n[w])
	}
	if !strings.Contains(code, "xbin.Serve(") {
		order = append(order, "and a server of its own")
	}
	return strings.Join(order, ", ")
}

// askModel is the model's whole answer, streamed: a request that waits says so.
func askModel(t *testing.T, u realLLM, msgs []map[string]string) string {
	ask := map[string]any{"model": u.model, "max_tokens": 16000, "stream": true, "messages": msgs}
	if e := orDefault(os.Getenv("XBIN_NOTIFY_REAL_EFFORT"), "none"); e != "-" {
		ask["reasoning_effort"] = e
	}
	b, _ := json.Marshal(ask)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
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

// The grader itself, on a backend that does it right and on ones that are
// wrong in one way each: it finds that way and no other.
func TestNotifyGrader(t *testing.T) {
	type swap [2]string
	// every change and every check, by the words for a single thing
	byHand := []swap{{`	xbin.Waits("decisions", a.waiting)
	xbin.Serve(mux)
`, `	xbin.Serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r)
		if r.Method != "GET" {
			a.byHand(r.Context())
		}
	}))
`}, {`func main() {
`, `func (a *app) byHand(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range a.list {
		if c.Told != "" && (!waits(c) || c.Told != c.Owner) {
			_ = xbin.NotifyDone(ctx, "contract-"+c.ID+"-"+c.Told)
			c.Told = ""
		}
		if waits(c) && c.Told == "" {
			c.Told = c.Owner
			_ = xbin.NotifyNeeds(ctx, c.Owner, "contract-"+c.ID+"-"+c.Told, "Extend it or let it end: "+c.Name, "", "#contracts/"+c.ID)
		}
	}
	a.save()
}

func main() {
`}}
	byHandDeleted := swap{`		a.list = append(a.list[:i], a.list[i+1:]...)
`, `		a.list = append(a.list[:i], a.list[i+1:]...)
		_ = xbin.NotifyDone(r.Context(), "contract-"+c.ID+"-"+c.Told)
`}
	noWaits := swap{`	xbin.Waits("decisions", a.waiting)
`, ``}
	for _, c := range []struct {
		name, ask string
		swaps     []swap
		want      string // the kind that is wrong ("" none)
	}{
		{"as it should be", "contracts", nil, ""},
		{"by NotifyNeeds and NotifyDone", "contracts", append(slices.Clone(byHand), byHandDeleted), ""},
		{"no end where it is deleted", "contracts", byHand, notifyStale},
		{"the list is said by the daily check alone", "contracts", []swap{noWaits, {`	xbin.WriteJSON(w, 200, map[string]any{"extended": len(extended)})
`, `	_ = xbin.NotifyWaiting(r.Context(), "decisions", a.waiting)
	xbin.WriteJSON(w, 200, map[string]any{"extended": len(extended)})
`}}, notifyStale},
		{"a server of its own, which asks no list", "contracts", []swap{{`	xbin.Serve(mux)
`, `	l, err := net.Listen("unix", os.Getenv("XBIN_SOCKET"))
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.Serve(l, mux))
`}, {`	"net/http"
`, `	"net"
	"net/http"
`}}, notifyUntold},
		{"a date in the key", "contracts", []swap{{`Key: c.ID,`, `Key: c.ID + "-" + time.Now().Format(day),`}}, notifyAgain},
		{"what is let end still waits", "contracts", []swap{{`return !c.Ends && `, `return `}}, notifyStale},
		{"one digest that names none", "contracts", []swap{{`	return out, nil
`, `	n := map[string]int{}
	for _, x := range out {
		n[x.User]++
	}
	out = nil
	for who, n := range n {
		out = append(out, xbin.Waiting{User: who, Key: who, Title: strconv.Itoa(n) + " to decide"})
	}
	return out, nil
`}}, ""},
		{"the overview stands", "contracts", []swap{{`NotifyFinished(context.Background(), who`, `NotifyKnow(context.Background(), who`}}, notifyNews},
		{"nobody hears of the law", "contracts", []swap{{`		_ = xbin.NotifyKnow(r.Context(), c.Owner, c.Name+" was extended by law", "It runs until "+c.End+" now.", "#contracts/"+c.ID)
`, `		_ = c
`}}, notifyNews},
		{"every check is told", "contracts", []swap{{`	xbin.WriteJSON(w, 200, map[string]any{"extended": len(extended)})
`, `	_ = xbin.NotifyUser(r.Context(), "ann", "The daily check ran", "", "")
	xbin.WriteJSON(w, 200, map[string]any{"extended": len(extended)})
`}}, notifyNoise},
		{"a key xbind doesn't take", "contracts", []swap{{`	xbin.WriteJSON(w, 200, map[string]any{"extended": len(extended)})
`, `	_ = xbin.NotifyDone(r.Context(), "")
	xbin.WriteJSON(w, 200, map[string]any{"extended": len(extended)})
`}}, notifyRefused},
		{"as it should be", "requests", nil, ""},
		{"told to one approver", "requests", []swap{{`range q.Approvers {`, `range q.Approvers[:1] {`}}, notifyUntold},
		{"the outside answer ends nothing", "requests", []swap{{`		a.settle(r.Context(), in.ID, map[string]string{"approve": "approved", "reject": "rejected"}[in.Answer])
`, `		_ = xbin.NotifyFinished(r.Context(), a.list[in.ID-1].By, a.list[in.ID-1].Title+": "+in.Answer, "", "")
`}}, notifyStale},
		{"who withdrew hears of it", "requests", []swap{{`	if state != "withdrawn" {
		_ = xbin.NotifyFinished(`, `	if state == "withdrawn" {
		_ = xbin.NotifyKnow(ctx, q.By, q.Title+" is withdrawn", "", "")
	} else {
		_ = xbin.NotifyFinished(`}}, notifyNoise},
	} {
		t.Run(c.ask+": "+c.name, func(t *testing.T) {
			t.Parallel()
			b, err := os.ReadFile("testdata/notify/" + c.ask + ".go")
			if err != nil {
				t.Fatal(err)
			}
			code := string(b)
			for _, x := range c.swaps {
				if strings.Count(code, x[0]) != 1 {
					t.Fatalf("%q is %d times in it", x[0], strings.Count(code, x[0]))
				}
				code = strings.Replace(code, x[0], x[1], 1)
			}
			bin, words := notifyBuild(t, t.TempDir(), code)
			if words != "" {
				t.Fatal(words)
			}
			ask := notifyAsks[slices.IndexFunc(notifyAsks, func(a notifyAsk) bool { return a.id == c.ask })]
			_, err = exec.LookPath("bwrap")
			own := err != nil || c.want != "" // (those that are right run as a model's do, where that is there)
			for _, lead := range []func(*notifyGrader){ask.try, ask.lead} {
				g := &notifyGrader{notifyTile: newNotifyTile(t, ask.tile, bin, own, ask.people...)}
				lead(g)
				g.end()
				if g.broken != "" {
					t.Fatalf("%s\n%s", g.broken, g.log.String())
				}
				for _, kind := range notifyKinds {
					if (len(g.bad[kind]) > 0) != (kind == c.want && c.want != "") && g.topics[0].name != "First" {
						t.Errorf("%s: %d wrong\n%s", kind, len(g.bad[kind]), g.log.String())
					}
				}
			}
		})
	}
}
