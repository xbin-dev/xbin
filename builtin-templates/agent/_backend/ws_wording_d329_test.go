package main

import (
	"strings"
	"testing"
)

// The words a real-model run (2026-12-14) showed were read otherwise than
// meant (D329): the person's own sessions are theirs to keep (asked to tidy
// up, a model asked to end three of the person's idle sessions); a terminal
// is described only by what xbind knows of it (a model called one
// "empty"); and the summarizer is told that the newest messages stay word
// for word after it (a summary called a request unanswered whose answer was
// in the kept tail) and to keep each of the person's decisions (one lost
// that the person had unticked a session).
func TestWsWordsTheRealRunAskedFor(t *testing.T) {
	desc := map[string]string{}
	for _, tl := range wsSessionTools() {
		desc[tl.Spec.Function.Name] = tl.Spec.Function.Description
	}
	if !strings.Contains(desc["session_end"], "Your person's own sessions are theirs to keep: ask to end one only when they asked for it, or when a start of yours needs the slot.") {
		t.Errorf("session_end: %s", desc["session_end"])
	}
	if !strings.Contains(desc["sessions"], "Describe a terminal only by its name, its tile and when bytes last went through it; xbin does not know what runs in it or whether it is empty.") {
		t.Errorf("sessions: %s", desc["sessions"])
	}
	for _, w := range []string{"The newest messages stay word for word after your summary: don't call something unanswered or open only because its answer comes after the part you fold.",
		"Keep, item by item, what the person decided on each request: which ones they approved, which they unticked or denied."} {
		if !strings.Contains(summarizerSystem, w) {
			t.Errorf("the summarizer's instruction lacks %q", w)
		}
	}
	if !strings.HasPrefix(summarizerSystem, "You compact an AI agent's working context.") { // (hack/fakeopenai knows the summarizer by it)
		t.Error("the summarizer's first sentence moved")
	}
}
