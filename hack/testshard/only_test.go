package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestSelectOnly(t *testing.T) {
	lists := func() map[string][]string {
		return map[string][]string{"test": {"TestA", "TestB"}, "limits": {"TestC"}, "term": {"TestD"}}
	}
	l := lists()
	if err := selectOnly(l, `^test/(TestA)$`); err != nil {
		t.Fatal(err)
	}
	if want := map[string][]string{"test": {"TestA"}}; !reflect.DeepEqual(l, want) {
		t.Errorf("one test of one suite: %v, want %v", l, want)
	}
	l = lists()
	if err := selectOnly(l, `^test/TestB$|^limits/TestC$`); err != nil {
		t.Fatal(err)
	}
	if want := map[string][]string{"test": {"TestB"}, "limits": {"TestC"}}; !reflect.DeepEqual(l, want) {
		t.Errorf("two suites: %v, want %v", l, want)
	}
	// what make leaves of ONLY='^test/(TestA)$|^limits/TestC$' (its "$|" is gone): nothing matches, and that is an error
	err := selectOnly(lists(), `^test/(TestA)^limits/TestC$`)
	if err == nil || !strings.Contains(err.Error(), "matches none of the 4 tests") {
		t.Errorf("a pattern that matches nothing: %v, want an error naming the count", err)
	}
	if err := selectOnly(lists(), `(`); err == nil {
		t.Error("a bad regexp: no error")
	}
}
