//go:build linux && integration

package llm

// realllm_test.go — the endpoint the real-model rigs of this package ask
// (TestTileAgentReal, TestAgentReal, TestHarnessReal, TestNxRealHold, the
// door probe):
//
//	XBIN_HARNESS_REAL_MODEL  the model's id at the provider
//
// and either, for one rig by itself,
//
//	XBIN_HARNESS_REAL_BASE, XBIN_HARNESS_REAL_KEYFILE
//
// or, for several side by side within one limit and one allowance,
//
//	XBIN_LLM_GATE            the address of a running hack/llmgate
//	                         (http://127.0.0.1:28080): it knows the
//	                         provider and holds the key; each rig is a
//	                         client of its own there, named after the test
//	                         and the folder of its -OUT

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// gateKey is what a rig on the gate has for a key: xbind wants a file, the
// gate wants nothing.
const gateKey = "no-key-the-llmgate-adds-it"

type realLLM struct {
	base, model, keyFile string
	key                  string // only to check that nothing kept holds it
}

// realUpstream is the endpoint for the rig called name whose files go to
// out; base is "" when none is configured.
func realUpstream(t *testing.T, name, out string) realLLM {
	t.Helper()
	u := realLLM{base: os.Getenv("XBIN_HARNESS_REAL_BASE"), model: os.Getenv("XBIN_HARNESS_REAL_MODEL"), keyFile: os.Getenv("XBIN_HARNESS_REAL_KEYFILE")}
	if gate := os.Getenv("XBIN_LLM_GATE"); gate != "" && u.model != "" {
		client := regexp.MustCompile(`[^A-Za-z0-9._-]+`).ReplaceAllString(name+"-"+filepath.Base(out), "-")
		u.base = strings.TrimRight(gate, "/") + "/c/" + client[:min(len(client), 64)] + "/v1"
		u.keyFile = filepath.Join(t.TempDir(), "key")
		if err := os.WriteFile(u.keyFile, []byte(gateKey+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if u.base == "" {
		return u
	}
	if u.model == "" || u.keyFile == "" {
		t.Fatal("XBIN_HARNESS_REAL_MODEL, and XBIN_HARNESS_REAL_BASE with XBIN_HARNESS_REAL_KEYFILE or XBIN_LLM_GATE, are needed")
	}
	u.keyFile, _ = filepath.Abs(u.keyFile)
	b, err := os.ReadFile(u.keyFile)
	if err != nil {
		t.Fatalf("the key file: %v", err)
	}
	u.key = strings.TrimSpace(string(b))
	return u
}

// needed is u, or the test's end when none is configured.
func (u realLLM) needed(t *testing.T) realLLM {
	t.Helper()
	if u.base == "" {
		t.Fatal("no model: set XBIN_HARNESS_REAL_MODEL, and XBIN_LLM_GATE or XBIN_HARNESS_REAL_BASE with XBIN_HARNESS_REAL_KEYFILE")
	}
	return u
}
