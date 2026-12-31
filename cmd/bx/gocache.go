package main

// `bx __go-cache <shared cache>…` is not a command for people: the go command
// of a tile's build runs it in place of its own build cache (GOCACHEPROG;
// internal/gocache). The cache it writes is GOCACHE, which the go command
// hands on to what it runs.

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/gocache"
)

func init() { moreCmds["__go-cache"] = cmdGoCache }

func cmdGoCache(shared []string) error {
	own := os.Getenv("GOCACHE")
	if !filepath.IsAbs(own) {
		return errors.New("GOCACHE names no directory")
	}
	return gocache.Serve(os.Stdin, os.Stdout, own, shared...)
}
