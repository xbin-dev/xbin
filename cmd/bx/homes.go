package main

// homes.go — bx homes status: where each person's home is kept (D254;
// GET /api/xbin/homes, docs/protocol/homes.md); bx homes migrate <user>:
// move a person's unencrypted home into their encrypted volume now (D256;
// POST /api/xbin/homes/{user}/migrate). Admins only.

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

func init() { moreCmds["homes"] = cmdHomes }

const homesUsage = "usage: bx homes status | bx homes migrate [--drop] <user> (docs/bx.md)"

func cmdHomes(args []string) error {
	if len(args) == 2 && args[0] == "migrate" && !strings.HasPrefix(args[1], "-") {
		return cmdHomesMigrate(args[1])
	}
	if len(args) == 3 && args[0] == "migrate" && args[1] == "--drop" {
		return cmdHomesMigrateDrop(args[2])
	}
	if len(args) == 0 || args[0] != "status" {
		return errors.New(homesUsage)
	}
	var out struct {
		Homes []struct {
			User, Encryption, Why, Says, Refused, State string
			New                                         bool
			Migration                                   *struct {
				Result, Why, Path string
				At                int64
			}
			Verified *struct {
				Digest string
				At     int64
			}
			Kept      *homeKept
			TileHomes int
			KeptTiles []string
		}
		NewHomes struct {
			Encrypted bool
			Says      string
		}
		Volumes []struct {
			Name, ID, State, Err string
			Retired              bool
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
		case h.New:
			fmt.Printf("  %-20s no home yet (it will be %s)\n", h.User, h.Encryption)
		case h.Says != "":
			fmt.Printf("  %-20s %s: %s\n", h.User, h.Encryption, h.Says)
		default:
			fmt.Printf("  %-20s %s\n", h.User, h.Encryption)
		}
		if v := h.Verified; v != nil {
			fmt.Printf("  %-20s   moved into its volume %s, verified digest %s\n", "", homeWhen(v.At), v.Digest)
		}
		if k := h.Kept; k != nil {
			fmt.Printf("  %-20s   kept original: %s, %s, since %s (unencrypted on this host; never removed by xbind)\n", "", k.Path, homeSize(k.Bytes), homeWhen(k.Since))
		}
		for _, k := range h.KeptTiles {
			fmt.Printf("  %-20s   kept original of a tile home: %s (unencrypted on this host; never removed by xbind)\n", "", k)
		}
		if h.TileHomes > 0 {
			fmt.Printf("  %-20s   the volume holds %d of their homes on tiles they have not trusted\n", "", h.TileHomes)
		}
		if m := h.Migration; m != nil && m.Result != "encrypted" {
			line := m.Result + ": " + m.Why
			if m.Path != "" {
				line += " (" + m.Path + ")"
			}
			fmt.Printf("  %-20s   last move %s — %s\n", "", homeWhen(m.At), line)
		}
	}
	for _, v := range out.Volumes {
		if v.Retired {
			fmt.Printf("  kept volume %s: a deleted account's home (never opened, never removed by xbind)\n", v.Name)
		}
		if v.Err != "" {
			fmt.Printf("  volume %s: %s\n", v.Name, v.Err)
		}
	}
	for _, p := range out.Problems {
		fmt.Println("  ! " + p)
	}
	if len(out.Problems) > 0 {
		return fmt.Errorf("%d problem(s) with encrypted homes: %s", len(out.Problems), strings.Join(out.Problems, "; "))
	}
	return nil
}

// homeKept is a migrated home's kept original, as the API says it.
type homeKept struct {
	Path      string
	Bytes     int64
	Allocated int64
	Entries   int64
	Since     int64
}

// cmdHomesMigrate asks xbind to move user's home into its volume and
// prints the outcome; it fails unless the home is encrypted at the end.
func cmdHomesMigrate(user string) error {
	apiTimeout = 0 // the run takes as long as the home's copy and its digests
	var out struct {
		Result, State, Why, Path, Digest, Partial string
		Verified                                  int64
		Kept                                      *homeKept
		Trees                                     []struct{ ID, Tile, Source, Digest string }
		Copied, Skipped, Written                  int64
		Notes                                     []string
	}
	if err := apiJSON("POST", "/api/xbin/homes/"+url.PathEscape(user)+"/migrate", nil, &out); err != nil {
		return err
	}
	for _, n := range out.Notes {
		fmt.Println("note: " + n)
	}
	switch out.Result {
	case "encrypted":
		fmt.Printf("%s: encrypted — the volume is the home; verified digest %s (%s)\n", user, out.Digest, homeWhen(out.Verified))
		if out.Copied+out.Skipped > 0 {
			fmt.Printf("  copied %d file(s), %s; %d were copied already\n", out.Copied, homeSize(out.Written), out.Skipped)
		}
		if k := out.Kept; k != nil {
			fmt.Printf("  kept original: %s (%s) — unencrypted on this host, never mounted again, never removed by xbind\n", k.Path, homeSize(k.Bytes))
		}
		for _, t := range out.Trees {
			if t.ID != "" {
				fmt.Printf("  its home on tile %s moved with it, verified digest %s; kept original: %s (unencrypted on this host, never removed by xbind)\n", t.Tile, t.Digest, t.Source)
			}
		}
		return nil
	case "not-migrated":
		return fmt.Errorf("%s: not moved — %s%s", user, out.Why, inPath(out.Path))
	}
	if out.Partial != "" {
		fmt.Printf("  the unfinished copy is kept at %s: run this again to resume it, or `bx homes migrate --drop %s` to remove it\n", out.Partial, user)
	}
	return fmt.Errorf("%s: still migrating (the unencrypted home is in use) — %s%s", user, out.Why, inPath(out.Path))
}

// cmdHomesMigrateDrop removes user's unfinished copy (DELETE
// /api/xbin/homes/{user}/migrate): never a home, never the unencrypted
// home.
func cmdHomesMigrateDrop(user string) error {
	apiTimeout = 0 // (a look inside the volume, then its removal)
	var out struct{ Dropped string }
	if err := apiJSON("DELETE", "/api/xbin/homes/"+url.PathEscape(user)+"/migrate", nil, &out); err != nil {
		return err
	}
	fmt.Printf("%s: the unfinished copy %s was removed; the unencrypted home is as it was, and a move starts afresh\n", user, out.Dropped)
	return nil
}

func inPath(p string) string {
	if p == "" {
		return ""
	}
	return " (at " + p + ")"
}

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
