package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// slowTell is a teller as it runs, whose sends wait for let: what was told and
// taken back, in the order xbin had it.
type slowTell struct {
	mu   sync.Mutex
	did  []string // "+<title>", "-<kind>"
	at   chan string
	let  chan struct{}
	tell *teller
}

func withSlowTell(s *srv) *slowTell {
	l := &slowTell{at: make(chan string, 20), let: make(chan struct{})}
	l.tell = newTeller()
	l.tell.wait = func(time.Duration) {}
	l.tell.send = func(_ context.Context, n xbin.UserNotification) error {
		l.at <- n.Title
		<-l.let
		l.add("+" + n.Title)
		return nil
	}
	l.tell.resolve = func(_ context.Context, _, ref string) error {
		l.add("-" + ref[strings.LastIndex(ref, "-")+1:])
		return nil
	}
	s.tell = l.tell
	return l
}

func (l *slowTell) add(what string) { l.mu.Lock(); l.did = append(l.did, what); l.mu.Unlock() }

// when is the place of the last what in what was done (-1: not yet).
func (l *slowTell) when(what string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(l.did) - 1; i >= 0; i-- {
		if l.did[i] == what {
			return i
		}
	}
	return -1
}

func (l *slowTell) until(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !is(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			l.mu.Lock()
			defer l.mu.Unlock()
			t.Fatalf("timed out: %s; %q", what, l.did)
		}
	}
}

// covers D438 — a pull request that is merged while a person is being told
// they are asked to review it: that is over after it was told, not before,
// where it would stand for good. And an end is never left out, however busy.
func TestTellKeepsOrder(t *testing.T) {
	ee := newEvEnv(t)
	seedMine(ee.env)
	log := withSlowTell(ee.global)
	hook := func(action string, n int, more map[string]any) {
		t.Helper()
		body := map[string]any{"action": action, "sender": map[string]any{"login": "hubot", "type": "User"},
			"repository":   map[string]any{"id": 55, "full_name": "acme/web", "private": false, "owner": map[string]any{"login": "acme"}},
			"installation": map[string]any{"id": 100},
			"pull_request": map[string]any{"number": n, "title": "Dark mode", "state": "open", "user": map[string]any{"login": "hubot", "type": "User"},
				"head": map[string]any{"sha": shaB, "ref": "x"}, "base": map[string]any{"ref": "main"}}}
		for k, v := range more {
			body[k] = v
		}
		b, _ := json.Marshal(body)
		ok(t, ee.hook("pull_request", b), 202)
	}
	asked := func(n int) {
		hook("review_requested", n, map[string]any{"requested_reviewer": map[string]any{"login": "octocat", "type": "User"}})
	}
	alice, page := ee.signIn("alice", "octocat").routes(), pageC("alice")
	want := func(on bool) {
		ok(t, ee.call(alice, page, "PUT", "/api/tell", map[string]any{"reviews": on}), 200)
	}
	want(true)
	line := func(n int) chan struct{} {
		log.tell.mu.Lock()
		defer log.tell.mu.Unlock()
		return log.tell.lines[tellAbout("acme/web", n)]
	}
	const told, over = "+Review asked: Dark mode", "-review"

	asked(2)
	<-log.at // it is on its way
	mine := line(2)
	hook("closed", 2, nil)
	log.until(t, "the end is asked for", func() bool { return log.when(over) >= 0 || line(2) != mine })
	log.let <- struct{}{}
	log.until(t, "told, and over", func() bool { return log.when(told) >= 0 && log.when(over) >= 0 })
	if log.when(over) < log.when(told) {
		t.Fatalf("told after its end: %q", log.did)
	}

	// they want to be told no more, as it goes out
	asked(3)
	<-log.at
	was := log.when(over)
	want(false)
	log.until(t, "taken back", func() bool { return log.when(over) > was })
	was = log.when(over)
	log.let <- struct{}{}
	log.until(t, "told", func() bool { return log.when(told) > was })
	log.until(t, "over after it was told", func() bool { return log.when(over) > log.when(told) })
	want(true)

	// all that work at once are at work: an end waits its turn
	for n := 10; n < 10+tellAtWork; n++ {
		asked(n)
		<-log.at
	}
	was = log.when(over)
	hook("closed", 2, nil)
	for range tellAtWork {
		log.let <- struct{}{}
	}
	log.until(t, "the end was left out", func() bool { return log.when(over) > was })
}

// What is asked about one pull request is done one after another, as it was
// asked; one that is slow holds up no other.
func TestTellLines(t *testing.T) {
	l := newTeller()
	var mu sync.Mutex
	var did []int
	slow, done := make(chan struct{}), make(chan struct{})
	l.run("slow#1", false, func(context.Context) { <-slow }, time.Minute)
	const n = 300
	for i := range n {
		l.run("acme/web#2", true, func(context.Context) {
			mu.Lock()
			did = append(did, i)
			mu.Unlock()
			if i == n-1 {
				close(done)
			}
		}, time.Minute)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("held up by another")
	}
	close(slow)
	mu.Lock()
	defer mu.Unlock()
	if len(did) != n || !slices.IsSorted(did) {
		t.Fatalf("out of order: %v", did)
	}
}
