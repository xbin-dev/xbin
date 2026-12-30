package main

// `bx __go-cache [-keep] <shared cache>…` is not a command for people: the go
// command of a tile's build runs it in place of its own build cache
// (GOCACHEPROG; internal/gocache). The cache it writes is GOCACHE, which the
// go command hands on to what it runs.

import (
	"errors"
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
	_, err := gocache.Serve(os.Stdin, os.Stdout, c)
	return err
}
