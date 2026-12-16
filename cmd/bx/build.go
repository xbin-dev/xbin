package main

// bx build [<tile>] [--json] (D344): build and reload a tile now and wait
// — POST /api/xbin/tile-build, the same operation as the tile window's
// Reload now. It prints the result: built, with the generation, the time
// and the backend's first lines; or failed, with the phase, the compiler's
// or the start's words. A tile a coding agent works on stays held (its
// later saves wait for the turn's end); what waited is built. Exit status:
// 0 built, 1 the build failed (or any error), 3 refused, 6 an xbind
// without the route. With no tile: this terminal's.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

const buildUsage = `  bx build [<tile>] [--json]            build and reload a tile now, and wait: built (its
                                        generation, its first log lines) or why not —
                                        the compiler's or the start's words (default:
                                        this terminal's tile; exit 1 when it failed)
`

// buildResult is POST /tile-build's answer (runner.BuildResult).
type buildResult struct {
	Tile       string   `json:"tile"`
	Deployment string   `json:"deployment"`
	OK         bool     `json:"ok"`
	Backend    bool     `json:"backend"`
	Phase      string   `json:"phase"`
	Error      string   `json:"error"`
	Gen        int      `json:"gen"`
	Log        []string `json:"log"`
	DurationMs int64    `json:"durationMs"`
}

// buildWait bounds how long bx waits for the build (xbind's own bound is
// ten minutes).
const buildWait = 11 * time.Minute

func init() {
	moreCmds["build"] = dcCommand(cmdBuild)
	dcUsage["build"] = "bx build [<tile>] [--json]"
}

func cmdBuild(args []string) error {
	tile, asJSON := "", false
	for _, a := range args {
		switch {
		case a == "--json":
			asJSON = true
		case a == "--no-json":
			asJSON = false
		case strings.HasPrefix(a, "-"):
			return usageError("build", "unknown flag %s", a)
		case tile != "":
			return usageError("build", "one tile at a time")
		default:
			tile = strings.Trim(a, "/")
		}
	}
	path := "/api/xbin/tile-build"
	if tile != "" {
		path += "?tile=" + url.QueryEscape(tile)
	}
	prev := apiTimeout
	apiTimeout = buildWait
	defer func() { apiTimeout = prev }()
	b, err := dcCall("POST", path, nil)
	if err != nil {
		var e *dcError
		if errors.As(err, &e) && e.code == exitNoDeployments {
			e.msg = "this xbind can't build a tile on demand (no /api/xbin/tile-build); upgrade xbind"
		}
		return err
	}
	var res buildResult
	if err := json.Unmarshal(b, &res); err != nil {
		return &dcError{code: exitFailed, msg: "xbind's answer isn't a build result: " + err.Error()}
	}
	if asJSON {
		printRaw(dcOut, b)
	} else {
		printBuild(dcOut, res)
	}
	if !res.OK {
		return &dcError{code: exitFailed, msg: "the build of " + res.Tile + " failed"}
	}
	return nil
}

// printBuild is a result in words.
func printBuild(w io.Writer, r buildResult) {
	name := r.Tile
	if r.Deployment != "" {
		name += " (" + r.Deployment + ")"
	}
	took := (time.Duration(r.DurationMs) * time.Millisecond).Round(100 * time.Millisecond)
	switch {
	case r.OK && !r.Backend:
		fmt.Fprintf(w, "%s has no backend: its frames reloaded\n", name)
	case r.OK:
		fmt.Fprintf(w, "%s: built and started generation %d in %s\n", name, r.Gen, took)
		if len(r.Log) > 0 {
			fmt.Fprintln(w, "its first lines:")
			for _, l := range r.Log {
				fmt.Fprintln(w, "  "+l)
			}
		}
	default:
		what := "the build failed"
		if r.Phase == "start" {
			what = "it built, and the backend didn't start"
		}
		serving := "nothing serves it"
		if r.Gen > 0 {
			serving = fmt.Sprintf("generation %d keeps serving", r.Gen)
		}
		fmt.Fprintf(w, "%s: %s (%s); %s\n", name, what, took, serving)
		if e := strings.TrimRight(r.Error, "\n"); e != "" {
			fmt.Fprintln(w, e)
		}
		if len(r.Log) > 0 {
			fmt.Fprintln(w, "what it printed:")
			for _, l := range r.Log {
				fmt.Fprintln(w, "  "+l)
			}
		}
	}
}
