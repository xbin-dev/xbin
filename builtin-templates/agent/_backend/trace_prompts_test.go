package main

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Every entry of promptSources names the line its declaration is on: a
// const or var of that name (alone or in a block), or a func (a method
// too) — read from the file, so the table cannot drift as files change.
func TestPromptSourcesTrue(t *testing.T) {
	names := make([]string, 0, len(promptSources))
	for n := range promptSources {
		names = append(names, n)
	}
	sort.Strings(names)
	var fix []string
	for _, name := range names {
		d := promptSources[name]
		raw, err := os.ReadFile(d.file)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		re := regexp.MustCompile(`^(?:const |var |\t)?` + regexp.QuoteMeta(name) + `\s+(?:[A-Za-z.]+\s+)?=|^func (?:\([^)]*\) )?` + regexp.QuoteMeta(name) + `\(`)
		found := 0
		for i, line := range strings.Split(string(raw), "\n") {
			if re.MatchString(line) {
				found = i + 1
				break
			}
		}
		if found == 0 {
			t.Errorf("%s: no declaration in %s", name, d.file)
			continue
		}
		if found != d.line {
			fix = append(fix, fmt.Sprintf("%q: {%q, %d},", name, d.file, found))
		}
	}
	if len(fix) > 0 {
		t.Errorf("promptSources is out of date; the lines are now:\n%s", strings.Join(fix, "\n"))
	}
}
