package docscheck

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/delegation"
)

// Every "decision:<what>" class xbind writes to a person's log has its own
// sentence in the chrome's log words (web/agent-chrome-words.js
// DECISION_WORDS, drawn by did()): the log once read every class but a
// deny and a revoke as "You allowed a request" — a plan's lines asked of
// the admins and taken back, a reject (D269's find). The classes are read
// from xbind's own source — a literal "decision:x", or "decision:" + an
// expression this test resolves — so a new one fails here until it has
// its words (and its line in hack/agent-did-words.test.mjs).
func TestDecisionClassesHaveWords(t *testing.T) {
	literal := regexp.MustCompile(`"decision:([a-z-]+)"`)
	joined := regexp.MustCompile(`"decision:"\s*\+\s*([A-Za-z_.]+)`)
	// what each expression xbind joins can be when it writes the row
	resolved := map[string][]string{
		"req.State":              {delegation.Approved, delegation.Denied}, // an approve or a deny (apiDelegateDecide)
		"delegation.SetRejected": {delegation.SetRejected},
	}
	classes := map[string]string{}
	err := filepath.WalkDir(filepath.Join(repo, "internal"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range literal.FindAllStringSubmatch(string(b), -1) {
			classes[m[1]] = p
		}
		for _, m := range joined.FindAllStringSubmatch(string(b), -1) {
			vs, ok := resolved[m[1]]
			if !ok {
				t.Errorf(`%s writes "decision:" + %s, which this test can't resolve: name its values in resolved, and give each its sentence in web/agent-chrome-words.js DECISION_WORDS`, p, m[1])
			}
			for _, v := range vs {
				classes[v] = p
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile(filepath.Join(repo, "web", "agent-chrome-words.js"))
	if err != nil {
		t.Fatal(err)
	}
	_, table, ok := strings.Cut(string(js), "export const DECISION_WORDS = Object.freeze({")
	table, _, _ = strings.Cut(table, "});")
	if !ok {
		t.Fatal("web/agent-chrome-words.js has no DECISION_WORDS table")
	}
	keys := regexp.MustCompile(`(?m)^\s*'?([a-z-]+)'?\s*:`).FindAllStringSubmatch(table, -1)
	words := map[string]bool{}
	for _, k := range keys {
		words[k[1]] = true
	}
	var names []string
	for c, at := range classes {
		names = append(names, c)
		if !words[c] {
			t.Errorf(`%s writes the log class "decision:%s", which has no sentence in web/agent-chrome-words.js DECISION_WORDS: the log would say something untrue of it`, at, c)
		}
	}
	slices.Sort(names)
	for _, want := range []string{"approved", "denied", "rejected", "ask", "retract", "retry", "approval"} {
		if _, ok := classes[want]; !ok {
			t.Errorf("the scan found no %q among %v: is it still reading xbind's source?", want, names)
		}
	}
}
