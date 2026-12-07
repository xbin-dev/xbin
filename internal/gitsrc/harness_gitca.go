//go:build xbin_harness_gitca

package gitsrc

// harness_gitca.go — in the UI harness's own build alone (hack/ui-harness,
// profile gitca: the importSignIn pass), never a release's: git trusts the
// certificate of the pass's https git server, a self-signed one it writes
// to the file XBIN_HARNESS_GIT_CAINFO names, so a token sign-in is driven
// over https end to end on a machine with no network (D296). Without this
// tag there is no such switch: git trusts the system's roots alone.

import "os"

func init() {
	if f := os.Getenv("XBIN_HARNESS_GIT_CAINFO"); f != "" {
		gitEnv = append(gitEnv, "GIT_SSL_CAINFO="+f)
	}
}
