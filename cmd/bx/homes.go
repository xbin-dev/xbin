package main

// homes.go — bx homes status: where each person's home is kept (D254;
// GET /api/xbin/homes, docs/protocol/homes.md). Admins only.

import (
	"errors"
	"fmt"
	"strings"
)

func init() { moreCmds["homes"] = cmdHomes }

func cmdHomes(args []string) error {
	if len(args) == 0 || args[0] != "status" {
		return errors.New("usage: bx homes status (docs/bx.md)")
	}
	var out struct {
		Homes []struct {
			User, Encryption, Why, Says, Refused string
			New                                  bool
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
