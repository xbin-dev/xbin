package homestore

// space.go — a migration's space rule (migrate.go, migratetiles.go).

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"syscall"

	"github.com/xbin-dev/xbin/internal/confine"
)

// fitSpace is the space rule over the trees: after the copy the
// filesystem that holds homes/.enc keeps the larger of the margin's share
// of its size and its minimum free. The HOME first — it does not fit: the
// run's refusal (why) — then each tile tree in its order as far as what is
// left allows: one that does not fit is left out, saying so. What a
// partial volume already holds is counted as copied.
func (s *Store) fitSpace(ctx context.Context, a Account, o MigrateOptions, trees []*mtree, partial bool) string {
	at := s.encRoot()
	if _, err := os.Lstat(at); err != nil {
		at = s.homesRoot()
	}
	var fs syscall.Statfs_t
	statfs := syscall.Statfs
	if s.statfsHook != nil {
		statfs = s.statfsHook
	}
	if err := statfs(at, &fs); err != nil {
		return fmt.Sprintf("the free space of %s could not be read: %v", at, err)
	}
	total := int64(fs.Blocks) * int64(fs.Bsize)
	avail := int64(fs.Bavail) * int64(fs.Bsize)
	pct, min := o.MarginPercent, o.MarginMin
	if pct <= 0 {
		pct = defaultMarginPercent
	}
	if min <= 0 {
		min = defaultMarginMin
	}
	margin := max(int64(math.Ceil(float64(total)*pct/100)), min)
	var credit int64
	if partial {
		// bind-ok: homes/.enc/<id>.<instance>/vol — homes/ is given to no sandbox (a session gets homes/<id> alone, D257), .enc and the account's directory are xbind's own (0700); a volume's server writes INSIDE vol, never renames it
		if used, err := confine.DiskUsage(ctx, filepath.Join(s.dir(a), volumeDir)); err == nil {
			credit = used
		}
	}
	room := avail - margin + credit
	need := trees[0].chk.Cipher
	if need > room {
		return fmt.Sprintf("not enough free space: the copy needs about %s, %s is free on the filesystem of %s, and %s must stay free after it (the larger of %g %% of its %s and %s) — needs %s free, %s available",
			gib(need), gib(avail), at, gib(margin), pct, gib(total), gib(min), gib(need+margin-credit), gib(avail))
	}
	for _, t := range taken(trees)[1:] {
		if need+t.chk.Cipher > room {
			t.leave(fmt.Sprintf("not enough free space for it after the home and the homes on tiles before it: it needs about %s, %s is left (%s must stay free on the filesystem of %s)",
				gib(t.chk.Cipher), gib(max(room-need, 0)), gib(margin), at), "")
			continue
		}
		need += t.chk.Cipher
	}
	return ""
}

// gib is a size in GiB, for a sentence.
func gib(n int64) string { return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30)) }
