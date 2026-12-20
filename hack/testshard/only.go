package main

// only.go — `make integration ONLY=<regexp>`: the tests a run is narrowed to.

import (
	"fmt"
	"regexp"
)

// selectOnly keeps in lists the tests whose <suite>/<Test> pattern matches.
// A pattern that matches none is an error, not a green run of nothing: a
// selection mistyped — or one make ate a part of ("$|" in ONLY='a$|b' is
// make's own variable: write one suite a run, or "$$|") — must not read as
// its tests having passed.
func selectOnly(lists map[string][]string, pattern string) error {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return fmt.Errorf("-only: %w", err)
	}
	total, kept := 0, 0
	for s, names := range lists {
		var keep []string
		for _, n := range names {
			if re.MatchString(s + "/" + n) {
				keep = append(keep, n)
			}
		}
		total, kept = total+len(names), kept+len(keep)
		if len(keep) == 0 {
			delete(lists, s)
		} else {
			lists[s] = keep
		}
	}
	if kept == 0 {
		return fmt.Errorf("-only %q matches none of the %d tests (it is matched against <suite>/<Test>; from make, a \"$|\" inside ONLY is make's own variable and vanishes)", pattern, total)
	}
	return nil
}
