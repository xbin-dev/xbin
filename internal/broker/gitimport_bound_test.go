package broker

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
)

// remote-info asks a remote for HEAD and its tags alone: the rest of what a
// remote holds (a review host's refs/changes, millions) is never listed, so
// a bound that holds what is shown holds the answer; a remote whose tags
// alone pass it is an error, never a cut list.
func TestRemoteInfoBound(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	repo := filepath.Join(t.TempDir(), "r")
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if out, err := exec.Command("git", "init", "-q", "-b", "trunk", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	git("commit", "-q", "--allow-empty", "-m", "one")
	git("tag", "v1.0.0")
	git("tag", "-a", "v1.10.0", "-m", "annotated")
	var refs strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&refs, "create refs/changes/%02d/%d/1 HEAD\n", i%100, i)
	}
	cmd := exec.Command("git", "-C", repo, "update-ref", "--stdin")
	cmd.Stdin = strings.NewReader(refs.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("update-ref: %v %s", err, out)
	}
	defer func(n int) { remoteInfoMax = n }(remoteInfoMax)
	remoteInfoMax = 4 << 10 // HEAD and two tags fit; the 2000 other refs (100 KiB) never would
	branch, tags, err := remoteInfo(context.Background(), repo, confine.NetHost)
	if err != nil || branch != "trunk" || !slices.Equal(tags, []string{"v1.10.0", "v1.0.0"}) {
		t.Fatalf("remote info: %q %q %v; want trunk, [v1.10.0 v1.0.0]", branch, tags, err)
	}
	remoteInfoMax = 100
	if _, tags, err := remoteInfo(context.Background(), repo, confine.NetHost); !errors.Is(err, confine.ErrOutputCap) || tags != nil {
		t.Fatalf("tags over the bound: %q %v; want the bound's error and no list", tags, err)
	}
}
