//go:build linux && integration

package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// covers D254 — a hold's start that is not answered within holdWait says
// how far its init got: held after each step of its start (testHoldStall),
// the error names that step and the one it waits on, in words, with the
// times — and nothing but the fixed names. The steps before gocryptfs runs
// with a stand-in (it is never started); the rest with the real gocryptfs.
func TestHoldStartSaysWhereItStopped(t *testing.T) {
	_, gocryptfs := stackEnv(t)
	old := holdWait
	holdWait = 4 * time.Second
	t.Cleanup(func() { holdWait = old; testHoldStall = "" })
	standIn := filepath.Join(t.TempDir(), "gocryptfs")
	if err := os.WriteFile(standIn, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cipher := stackVolume(t, gocryptfs)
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
			msg := err.Error()
			for _, want := range []string{
				"the overlay's hold did not start: its start stopped at \"" + holdStepWords[c.step] + "\"",
				"waiting on \"" + c.next + "\"",
				"i/o timeout",
			} {
				if !strings.Contains(msg, want) {
					t.Errorf("the error doesn't say %q:\n%s", want, msg)
				}
			}
			if strings.Contains(msg, cipher) || strings.Contains(msg, stackPassword) {
				t.Errorf("the error carries a path or the key:\n%s", msg)
			}
			t.Logf("%s", msg)
		})
	}
}
