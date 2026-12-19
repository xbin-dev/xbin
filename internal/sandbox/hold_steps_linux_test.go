//go:build linux && integration

package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// covers D254 — a hold's start that is not answered says how far its init
// got: held after each step of its start (testHoldStall), the error names
// that step and the one it waits on, in words, with the times — and nothing
// but the fixed names. The start up to the step has the whole of holdWait,
// as everywhere; once the step is reported xbind waits testHoldStallWait
// (the init is held: no answer will come), so nothing here is a race with
// the machine. The steps before gocryptfs runs with a stand-in (it is never
// started); the rest with the real gocryptfs.
func TestHoldStartSaysWhereItStopped(t *testing.T) {
	_, gocryptfs := stackEnv(t)
	t.Cleanup(func() { testHoldStall = "" })
	standIn := filepath.Join(t.TempDir(), "gocryptfs")
	if err := os.WriteFile(standIn, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cipher := stackVolume(t, gocryptfs)
	says := func(t *testing.T, err error, step, next string) {
		t.Helper()
		msg := err.Error()
		for _, want := range []string{
			"the overlay's hold did not start: its start stopped at \"" + holdStepWords[step] + "\"",
			"waiting on \"" + next + "\"",
			"i/o timeout",
		} {
			if !strings.Contains(msg, want) {
				t.Errorf("the error doesn't say %q:\n%s", want, msg)
			}
		}
		t.Logf("%s", msg)
	}
	for _, c := range []struct {
		step, bin, next string
	}{
		{holdStepStarted, standIn, holdStepWords[holdStepRoot]},
		{holdStepRoot, standIn, holdStepWords[holdStepFuse]},
		{holdStepFuse, standIn, holdStepWords[holdStepPivot]},
		{holdStepPivot, standIn, holdStepWords[holdStepGocryptfs]},
		{holdStepGocryptfs, gocryptfs, holdStepWords[holdStepVolume]},
		{holdStepVolume, gocryptfs, "overlay 1 of 1 to be mounted"},
		{holdStepOverlay, gocryptfs, "its answer"},
	} {
		t.Run(c.step, func(t *testing.T) {
			testHoldStall = c.step
			defer func() { testHoldStall = "" }()
			hd, err := StartHoldWith(HoldSpec{
				Volume:   &HoldVolume{Cipher: cipher, Bin: c.bin, Key: stackKey(t, stackPassword)},
				Overlays: []HoldOverlay{ownOverlay},
			}, stackOpts())
			if err == nil {
				hd.Close()
				t.Fatal("a start held at a step was answered")
			}
			says(t, err, c.step, c.next)
			if msg := err.Error(); strings.Contains(msg, cipher) || strings.Contains(msg, stackPassword) {
				t.Errorf("the error carries a path or the key:\n%s", msg)
			}
		})
	}
	// a hold of one overlay (D245) reports "started" and then answers: what
	// it waits on is its overlay, never a step of a volume it has not got
	t.Run("one overlay", func(t *testing.T) {
		testHoldStall = holdStepStarted
		defer func() { testHoldStall = "" }()
		lower, upper, work := holdDirs(t)
		hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work}, os.Getuid(), os.Getgid())
		if err == nil {
			hd.Close()
			t.Fatal("a start held at a step was answered")
		}
		says(t, err, holdStepStarted, "its overlay to be mounted")
		for _, p := range []string{lower, upper, work} {
			if strings.Contains(err.Error(), p) {
				t.Errorf("the error carries a path:\n%s", err)
			}
		}
	})
}
