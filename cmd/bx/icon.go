package main

// icon.go — bx icon [<tile>]: what xbind makes of a tile's icon (D368,
// GET /api/xbin/tile-icon/check, docs/protocol/tiles.md §Tile icons) — the
// file it found, valid or why not, each size — and, with --out, the PNG
// xbind serves, so whoever made the icon (a coding agent) can check it and
// look at it. Exit status 1 when the tile has no usable icon.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
)

const iconUsage = `  bx icon [<tile>] [--out f.png] [--size 512] [--ground day|night] [--json]
                                        what xbind makes of the tile's icon.svg/icon.png
                                        (the file, valid or why not, the sizes); --out
                                        writes the PNG it serves. Exit 1: no usable icon
`

func init() { moreCmds["icon"] = cmdIcon }

type iconCheckAnswer struct {
	Tile     string `json:"tile"`
	File     string `json:"file"`
	Tag      string `json:"tag"`
	Problem  string `json:"problem"`
	Findings []struct {
		Rule    string `json:"rule"`
		Level   string `json:"level"`
		Line    int    `json:"line"`
		Message string `json:"message"`
	} `json:"findings"`
	Sizes  []int          `json:"sizes"`
	Bytes  map[string]int `json:"bytes"`
	MS     int64          `json:"ms"`
	Limits struct {
		SVGBytes    int `json:"svgBytes"`
		PNGBytes    int `json:"pngBytes"`
		PNGMin      int `json:"pngMin"`
		PNGMax      int `json:"pngMax"`
		PNGBest     int `json:"pngRecommended"`
		SVGElements int `json:"svgElements"`
		SVGDepth    int `json:"svgDepth"`
	} `json:"limits"`
}

func cmdIcon(args []string) error {
	tile, out, ground, asJSON, size := "", "", "", false, 512
	for i := 0; i < len(args); i++ {
		next := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("bx icon: %s needs a value", args[i])
			}
			i++
			return args[i], nil
		}
		var err error
		switch a := args[i]; a {
		case "--out", "-o":
			out, err = next()
		case "--ground":
			ground, err = next()
		case "--size":
			var v string
			if v, err = next(); err == nil {
				if size, err = strconv.Atoi(v); err != nil {
					err = fmt.Errorf("bx icon: --size wants pixels, e.g. 512")
				}
			}
		case "--json":
			asJSON = true
		case "-h", "--help":
			fmt.Print(iconUsage)
			return nil
		default:
			if strings.HasPrefix(a, "-") {
				return fmt.Errorf("bx icon: unknown flag %s\n%s", a, iconUsage)
			}
			tile = strings.Trim(a, "/")
		}
		if err != nil {
			return err
		}
	}
	if tile == "" {
		if tile = os.Getenv("XBIN_COMPONENT"); tile == "" { // a tile's terminal: that tile
			return fmt.Errorf("bx icon: which tile? (bx icon <tile>)")
		}
	}
	var raw json.RawMessage
	if err := apiJSON("GET", "/api/xbin/tile-icon/check?tile="+url.QueryEscape(tile), nil, &raw); err != nil {
		return err
	}
	var c iconCheckAnswer
	if err := json.Unmarshal(raw, &c); err != nil {
		return fmt.Errorf("bx icon: the answer is unreadable: %v", err)
	}
	if asJSON {
		fmt.Println(string(raw))
	} else {
		printIconCheck(os.Stdout, c)
	}
	if c.Tag == "" {
		return errors.New(c.Tile + ": no usable icon")
	}
	if out == "" {
		return nil
	}
	q := url.Values{"tile": {tile}, "size": {strconv.Itoa(size)}, "v": {c.Tag}}
	if ground != "" {
		q.Set("ground", ground)
	}
	resp, err := api("GET", "/api/xbin/tile-icon?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != 200 {
		var e struct{ Error string }
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return fmt.Errorf("bx icon: %s (%s)", e.Error, resp.Status)
		}
		return fmt.Errorf("bx icon: %s", resp.Status)
	}
	// never written through a link someone left at the name
	_ = os.Remove(out)
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("bx icon: writing %s: %v", out, err)
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if !asJSON {
		fmt.Printf("wrote %s (%d×%d PNG, %d bytes)\n", out, size, size, len(b))
	}
	return nil
}

func printIconCheck(w io.Writer, c iconCheckAnswer) {
	switch {
	case c.File == "":
		fmt.Fprintf(w, "%s has no icon: put an icon.svg (xbind draws it) or an icon.png at its root\n", c.Tile)
		fmt.Fprintf(w, "  icon.svg: at most %s, a square viewBox, at most %d elements nested %d deep; letters as paths (no fonts)\n",
			kib(c.Limits.SVGBytes), c.Limits.SVGElements, c.Limits.SVGDepth)
		fmt.Fprintf(w, "  icon.png: square, %d to %d px a side (%d recommended), 8-bit RGB/RGBA or a palette, at most %s\n",
			c.Limits.PNGMin, c.Limits.PNGMax, c.Limits.PNGBest, kib(c.Limits.PNGBytes))
	case c.Tag == "":
		fmt.Fprintf(w, "%s: %s — no icon: %s\n", c.Tile, c.File, c.Problem)
	default:
		fmt.Fprintf(w, "%s: %s — ok, tag %s", c.Tile, c.File, c.Tag)
		if c.MS > 0 {
			fmt.Fprintf(w, ", made in %d ms", c.MS)
		}
		fmt.Fprintln(w)
		var parts []string
		sizes := append([]int(nil), c.Sizes...)
		sort.Ints(sizes)
		for _, n := range sizes {
			parts = append(parts, fmt.Sprintf("%d (%d B)", n, c.Bytes[strconv.Itoa(n)]))
		}
		fmt.Fprintf(w, "  sizes: %s\n", strings.Join(parts, ", "))
	}
	for _, f := range c.Findings {
		at := ""
		if f.Line > 0 {
			at = fmt.Sprintf(" (line %d)", f.Line)
		}
		fmt.Fprintf(w, "  %s%s: %s\n", f.Level, at, f.Message)
	}
}

// kib says a byte limit the way the docs do: 64 KiB, 1 MiB.
func kib(n int) string {
	if n >= 1<<20 && n%(1<<20) == 0 {
		return strconv.Itoa(n>>20) + " MiB"
	}
	return strconv.Itoa(n>>10) + " KiB"
}
