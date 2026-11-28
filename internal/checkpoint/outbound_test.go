package checkpoint

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// The estimate's walk is decided on — what it lists is counted and refused
// — so past its bound it is a refusal in words, the walk ended there, never
// an estimate of the part that fit (up to v0.3.85 the whole listing was held
// in xbind's memory, whatever its size, before the length told it).
func TestEstimateOverItsBound(t *testing.T) {
	needGit(t)
	s, rec := testStore(t)
	files := map[string]string{}
	for i := range 50 {
		files[fmt.Sprintf("dir/file-%02d.txt", i)] = "x\n"
	}
	src := tile(t, s, "apps/crm", files)
	if e, err := s.Estimate(context.Background(), src); err != nil || e.Entries != 51 {
		t.Fatalf("under the bound: %+v %v", e, err)
	}
	defer func(n int) { estimateMax = n }(estimateMax)
	estimateMax = 256
	_, err := s.Estimate(context.Background(), src)
	var r *Refusal
	if !errors.As(err, &r) || r.Rule != RuleEntries || r.Detail != "the work tree's listing is over 256 bytes" {
		t.Fatalf("a listing over its bound: %v, want the entries refusal in words", err)
	}
	if kept := rec.lastKept(); kept > 256 {
		t.Errorf("a listing over its bound: xbind held %d bytes of it, the bound is 256", kept)
	}
}

// A deploy log read past its bound is the error that says so, and xbind
// held no more of it than the bound and the one byte that tells "past it".
func TestLogOverItsBound(t *testing.T) {
	needGit(t)
	s, rec := testStore(t)
	ctx := context.Background()
	src := tile(t, s, "apps/crm", map[string]string{"a.txt": "a\n"})
	c := capture(t, s, src, true)
	for i := range 5 {
		at := logAt.Add(time.Duration(i) * time.Minute)
		if err := s.AppendLog(ctx, "apps/crm", LogEntry{ID: int64(i + 1), Deployment: "main", How: "deploy", Checkpoint: c.Hash, Feed: FeedWorkTree,
			By: "user:ana", Result: LogOK, RequestedAt: at, FinishedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	if all, _, err := s.Log(ctx, "apps/crm", LogQuery{}); err != nil || len(all) != 5 {
		t.Fatalf("under the bound: %d entries, %v", len(all), err)
	}
	defer func(n int) { logReadMax = n }(logReadMax)
	logReadMax = 200
	_, _, err := s.Log(ctx, "apps/crm", LogQuery{})
	if err == nil || err.Error() != "apps/crm: the deploy log is over 200 bytes: GC trims it" {
		t.Fatalf("a log over its bound: %v", err)
	}
	if kept := rec.lastKept(); kept > 201 {
		t.Errorf("a log over its bound: xbind held %d bytes of it, the bound is 200", kept)
	}
}
