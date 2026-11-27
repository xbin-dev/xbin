package main

// hometree.go — the tools a home's migration runs inside its confined runs
// (D256; internal/hometree): bx __treesum [--stat] <dir>, bx __homecheck <dir>, bx __treediff <a> <b>,
// bx __homecopy (its spec on stdin). Hidden: xbind runs them, in a
// throwaway sandbox with the file capabilities and only the trees they
// need; each prints one JSON object.

import (
	"os"

	"github.com/xbin-dev/xbin/internal/hometree"
)

func init() {
	for _, cmd := range []string{"__treesum", "__homecheck", "__homecopy", "__treediff"} {
		moreCmds[cmd] = func(args []string) error {
			os.Exit(hometree.Main(cmd, args, os.Stdin, os.Stdout))
			return nil
		}
	}
}
