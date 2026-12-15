package main

// bx harness — the coding agents' managed versions (D339; docs/bx.md,
// docs/harnesses.md): GET /api/xbin/agent/harnesses and its actions, a
// workspace admin's (signed in as them: bx on the host with the owner
// token, or a device login — never a tile terminal's token). `bx
// __harness-probe` is the release check xbind runs inside its sandbox
// (internal/harness/probe), not a command for people.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/xbin-dev/xbin/internal/harness/probe"
)

const harnessUsage = `  bx harness [list] [--json] | check | update <id> [--no-wait] | use <id> builtin|<release> | auto on|off
                                        coding agents' versions: what runs, what is
                                        latest, update, switch back (admin)
`

func init() {
	moreCmds["harness"] = cmdHarness
	moreCmds["__harness-probe"] = func(args []string) error { os.Exit(probe.Main(args)); return nil }
}

// harnessView is GET /agent/harnesses as bx reads it.
type harnessView struct {
	Available  bool   `json:"available"`
	Reason     string `json:"reason"`
	AutoUpdate bool   `json:"autoUpdate"`
	CheckedAt  string `json:"checkedAt"`
	Busy       string `json:"busy"`
	Harnesses  []struct {
		ID, Name string
		Shown    bool
		Builtin  struct{ Packages []pkgVer }
		Active   struct {
			Source, Release, InstalledAt string
			Packages                     []pkgVer
		}
		Latest struct {
			Packages         []pkgVer
			CheckedAt, Error string
		}
		Update       bool
		State, Error string
		Releases     []struct {
			ID, InstalledAt, RetiredAt string
			Packages                   []pkgVer
			Active, Previous           bool
		}
	} `json:"harnesses"`
}

type pkgVer struct{ Name, Version string }

const harnessRoute = "/api/xbin/agent/harnesses"

func cmdHarness(args []string) error {
	sub := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "--") {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "list", "ls":
		asJSON := len(args) == 1 && args[0] == "--json"
		if len(args) > 0 && !asJSON {
			return errors.New("usage: bx harness list [--json]")
		}
		if asJSON {
			var raw json.RawMessage
			if err := apiJSON("GET", harnessRoute, nil, &raw); err != nil {
				return err
			}
			fmt.Println(string(raw))
			return nil
		}
		var v harnessView
		if err := apiJSON("GET", harnessRoute, nil, &v); err != nil {
			return err
		}
		v.print()
		return nil
	case "check":
		var v harnessView
		if err := apiJSON("POST", harnessRoute+"/check", nil, &v); err != nil {
			return err
		}
		v.print()
		return nil
	case "update":
		if len(args) < 1 || len(args) > 2 || (len(args) == 2 && args[1] != "--no-wait") {
			return errors.New("usage: bx harness update <id> [--no-wait]")
		}
		var v harnessView
		if err := apiJSON("POST", harnessRoute+"/"+args[0]+"/update", nil, &v); err != nil {
			return err
		}
		if len(args) == 2 {
			fmt.Printf("updating %s: `bx harness list` shows how it went\n", args[0])
			return nil
		}
		return waitHarness(args[0])
	case "use":
		if len(args) != 2 {
			return errors.New("usage: bx harness use <id> builtin|<release>")
		}
		var v harnessView
		if err := apiJSON("POST", harnessRoute+"/"+args[0]+"/use", map[string]string{"release": args[1]}, &v); err != nil {
			return err
		}
		v.print()
		return nil
	case "auto":
		if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
			return errors.New("usage: bx harness auto on|off")
		}
		return putSettings(map[string]bool{"harnessAutoUpdate": args[0] == "on"})
	}
	return fmt.Errorf("bx harness: unknown subcommand %q (list|check|update|use|auto)", sub)
}

// waitHarness follows an update until no install runs, saying each state
// it passes through, and answers how it ended.
func waitHarness(id string) error {
	last := ""
	deadline := time.Now().Add(20 * time.Minute) // the install's 15 minutes and its check
	for time.Now().Before(deadline) {
		var v harnessView
		if err := apiJSON("GET", harnessRoute, nil, &v); err != nil {
			return err
		}
		for _, h := range v.Harnesses {
			if h.ID != id {
				continue
			}
			if h.State != last {
				fmt.Printf("%s: %s\n", h.Name, h.State)
				last = h.State
			}
			if v.Busy != id {
				switch {
				case h.State == "failed":
					return fmt.Errorf("%s was not updated: %s", h.Name, h.Error)
				case h.Active.Source == "managed":
					fmt.Printf("%s runs %s now (release %s)\n", h.Name, pkgWords(h.Active.Packages), h.Active.Release)
				default:
					fmt.Printf("%s runs %s (built in)\n", h.Name, pkgWords(h.Active.Packages))
				}
				return nil
			}
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("%s: still installing after 20 minutes; `bx harness list` shows how it goes", id)
}

func pkgWords(p []pkgVer) string {
	var out []string
	for _, x := range p {
		v := x.Version
		if v == "" {
			v = "(version unknown)"
		}
		out = append(out, x.Name+" "+v)
	}
	return strings.Join(out, ", ")
}

// cliVersion is the version of a harness's CLI package in p (its last
// package: the catalog lists the adapter first), "" unknown.
func cliVersion(p []pkgVer) string {
	if len(p) == 0 {
		return ""
	}
	return p[len(p)-1].Version
}

func (v harnessView) print() {
	if !v.Available {
		fmt.Println("Coding agents' versions are not managed here:", v.Reason)
	}
	auto := "off"
	if v.AutoUpdate {
		auto = "on"
	}
	checked := "never"
	if v.CheckedAt != "" {
		checked = v.CheckedAt
	}
	fmt.Printf("auto-update %s   last checked %s\n", auto, checked)
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tSHOWN\tIN USE\tFROM\tLATEST\tSTATE")
	for _, h := range v.Harnesses {
		shown := "no"
		if h.Shown {
			shown = "yes"
		}
		inUse, from := orDash(cliVersion(h.Active.Packages)), "built in"
		if h.Active.Source == "managed" {
			from = h.Active.Release
		}
		latest := orDash(cliVersion(h.Latest.Packages))
		state := h.State
		switch {
		case h.State == "idle" && h.Update:
			state = "update available"
		case h.State == "idle" && h.Latest.CheckedAt != "":
			state = "up to date"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", h.ID, h.Name, shown, inUse, from, latest, state)
	}
	_ = tw.Flush()
	for _, h := range v.Harnesses {
		if h.Error != "" {
			fmt.Printf("%s failed: %s\n", h.Name, h.Error)
		}
		if h.Latest.Error != "" {
			fmt.Printf("%s: the last check couldn't read the latest version: %s\n", h.Name, h.Latest.Error)
		}
		for _, r := range h.Releases {
			mark := ""
			switch {
			case r.Active:
				mark = "  (in use)"
			case r.Previous:
				mark = "  (previous: bx harness use " + h.ID + " " + r.ID + ")"
			}
			fmt.Printf("%s release %s: %s, installed %s%s\n", h.ID, r.ID, pkgWords(r.Packages), r.InstalledAt, mark)
		}
	}
}
