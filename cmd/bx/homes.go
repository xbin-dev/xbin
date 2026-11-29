package main

// homes.go — bx homes status: where each person's home is kept, and the
// unencrypted homes kept on this host (D254, D262; GET /api/xbin/homes,
// docs/protocol/homes.md). Admins only.

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

func init() { moreCmds["homes"] = cmdHomes }

const homesUsage = "usage: bx homes status (docs/bx.md)"

func cmdHomes(args []string) error {
	if len(args) != 1 || args[0] != "status" {
		return errors.New(homesUsage)
	}
	var out struct {
		Homes []struct {
			User, Encryption, Why, Says, Refused string
			New, Replaces                        bool
			TileHomes                            int
			KeptTiles                            []string
		}
		NewHomes struct {
			Encrypted bool
			Says      string
		}
		Volumes []struct {
			Name, ID, State, Err, Path string
			Retired                    bool
		}
		Kept []struct {
			User, Path, What  string
			Since, MeasuredAt int64
			Bytes             int64
		}
		Problems []string
	}
	if err := apiJSON("GET", "/api/xbin/homes", nil, &out); err != nil {
		return err
	}
	if out.NewHomes.Encrypted {
		fmt.Println("new homes: created encrypted")
	} else {
		fmt.Printf("new homes: created unencrypted — %s\n", out.NewHomes.Says)
	}
	for _, h := range out.Homes {
		switch {
		case h.Refused != "":
			fmt.Printf("  %-20s refused: %s\n", h.User, h.Refused)
		case h.Replaces:
			fmt.Printf("  %-20s unencrypted: their next session starts a new, encrypted home (nothing is carried over; this one is kept)\n", h.User)
		case h.New:
			fmt.Printf("  %-20s no home yet (it will be %s)\n", h.User, h.Encryption)
		case h.Why == "link" || h.Why == "not-a-directory":
			what := "a link"
			if h.Why != "link" {
				what = "not a plain directory"
			}
			fmt.Printf("  %-20s not encrypted: %s (homes/%s) — kept as it is, never replaced\n", h.User, what, h.User)
			fmt.Printf("  %-20s   to give them an encrypted home: make homes/%s a plain directory, or move it away; their next session then starts a new encrypted home\n", "", h.User)
		case h.Says != "":
			fmt.Printf("  %-20s %s: %s\n", h.User, h.Encryption, h.Says)
		default:
			fmt.Printf("  %-20s %s\n", h.User, h.Encryption)
		}
		for _, k := range h.KeptTiles {
			fmt.Printf("  %-20s   kept tile home from before the home was encrypted: %s (not carried over; unencrypted on this host; never removed by xbind)\n", "", k)
		}
		if h.TileHomes > 0 {
			fmt.Printf("  %-20s   the volume holds %d of their homes on tiles they have not trusted\n", "", h.TileHomes)
		}
	}
	for _, v := range out.Volumes {
		if v.Err != "" {
			fmt.Printf("  volume %s: %s\n", v.Name, v.Err)
		}
	}
	if len(out.Kept) > 0 {
		fmt.Printf("\nunencrypted homes kept on this host (%d): anyone with access to the host can read them until they are removed\n", len(out.Kept))
		for _, k := range out.Kept {
			size := "size not measured yet"
			if k.Bytes >= 0 {
				size = homeSize(k.Bytes) + " (measured " + homeWhen(k.MeasuredAt) + ")"
			}
			fmt.Printf("  %-20s %s\n", k.User, k.Path)
			fmt.Printf("  %-20s   %s, %s\n", "", keptWhat(k.What, k.Since), size)
		}
		fmt.Print(keptHelp)
	}
	var retired []string
	for _, v := range out.Volumes {
		if v.Retired {
			retired = append(retired, v.Path)
		}
	}
	if len(retired) > 0 {
		fmt.Printf("\nencrypted homes of deleted accounts (%d): unreadable without the vault, never opened again\n", len(retired))
		for _, p := range retired {
			fmt.Printf("  %s\n", p)
		}
		fmt.Println("  To remove one, on the host: sudo rm -rf --one-file-system -- '<path>'")
	}
	for _, p := range out.Problems {
		fmt.Println("  ! " + p)
	}
	if len(out.Problems) > 0 {
		return fmt.Errorf("%d problem(s) with encrypted homes: %s", len(out.Problems), strings.Join(out.Problems, "; "))
	}
	return nil
}

// keptWhat says what a kept home is.
func keptWhat(what string, since int64) string {
	switch what {
	case "previous":
		return "their previous home, replaced by a new encrypted one " + homeWhen(since) + "; nothing of it was carried over"
	case "earlier-account":
		return "the previous home of an earlier, deleted account with this id; nobody's now"
	}
	return "not the home their encrypted home replaced (made since, or restored from a backup): never used"
}

// keptHelp is what an admin does with a kept unencrypted home.
const keptHelp = `
  What they are: the homes people had before their home was encrypted.
  xbind never uses one again (but while encryption is switched off,
  XBIN_HOMES_ENCRYPT=off, when its person's sessions use it again), and
  never changes or removes one. Not in the new homes: coding-agent logins
  kept in the home, SSH keys, git config, shell history. Saved sign-ins
  (sign-in settings) are kept in the vault and are still there.
  To hand a file to its person: copy it on the host into a directory of a
  tile only that person can read, owned as the tile's own files are, and
  tell them where it is. Or switch encryption off for a while: their
  sessions use the old home again, and they copy what they need into a
  tile of theirs, then from there into their new home once it is back on.
  To remove one, on the host: sudo rm -rf --one-file-system -- '<path>'
  Its row and the admins' notice go once the directory is gone.
`

func homeWhen(ms int64) string {
	if ms == 0 {
		return "?"
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02 15:04 UTC")
}

func homeSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
