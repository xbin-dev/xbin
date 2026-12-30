package main

// `bx __go-cache [-keep] <shared cache>…` is not a command for people: the go command
// of a tile's build runs it in place of its own build cache (GOCACHEPROG;
// internal/gocache). The cache it writes is GOCACHE, which the go command
// hands on to what it runs.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/gocache"
)

func init() { moreCmds["__go-cache"] = cmdGoCache }

func cmdGoCache(args []string) error {
	c := gocache.Caches{Own: os.Getenv("GOCACHE"), Shared: args}
	if len(args) > 0 && args[0] == "-keep" {
		c.Keep, c.Shared = true, args[1:]
	}
	if !filepath.IsAbs(c.Own) {
		return errors.New("GOCACHE names no directory")
	}
	n, err := gocache.Serve(os.Stdin, os.Stdout, c)
	if p := os.Getenv("XBIN_GO_CACHE_COUNTS"); p != "" { // the tests count what a build compiled
		if f, ferr := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644); ferr == nil {
			fmt.Fprintf(f, "shared %d own %d miss %d put %d\n", n.Shared, n.Own, n.Miss, n.Put)
			f.Close()
		}
	}
	return err
}
