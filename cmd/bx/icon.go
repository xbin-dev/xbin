package main

// icon.go — bx icon [<tile>]: what xbind makes of a tile's icon (D368,
// GET /api/xbin/tile-icon/check, docs/protocol/tiles.md §Tile icons) — the
// file it found, valid or why not, each size, what the design profile
// says of it (D369, docs/tile-icons.md) — and the pictures to look at
// (iconlook.go), so whoever made the icon (a coding agent's sub-agent)
// can loop until it is clean and then look. Exit status 1 when the tile
// has no usable icon, 3 when it has one the design profile has findings
// on.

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

const iconUsage = `  bx icon [<tile>] [--look <dir>] [--out f.png] [--size 512] [--ground day|night] [--json]
                                        what xbind makes of the tile's icon.svg/icon.png
                                        (the file, valid or why not, the sizes, the
                                        design profile's findings, the nearest icons)
                                        and pictures to look at (look-16.png …, in
                                        --look); --out writes the PNG it serves.
                                        Exit 1: no usable icon; 3: design findings
`

// exitIconDesign is bx icon's exit status when the icon is usable but the
// design profile has findings on it: a building agent loops until 0.
const exitIconDesign = 3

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
	Sizes   []int          `json:"sizes"`
	Bytes   map[string]int `json:"bytes"`
	MS      int64          `json:"ms"`
	Profile *struct {
		Name    string `json:"name"`
		Version int    `json:"version"`
		Guide   string `json:"guide"`
		Brief   string `json:"brief"`
	} `json:"profile"`
	Design []struct {
		Rule    string `json:"rule"`
		Line    int    `json:"line"`
		Detail  string `json:"detail"`
		Message string `json:"message"`
	} `json:"design"`
	Plate      string `json:"plate"`
	Coverage   *int   `json:"coverage"`
	Neighbours []struct {
		Tile   string `json:"tile"`
		Tag    string `json:"tag"`
		Pixels int    `json:"pixels"`
		Need   int    `json:"need"`
		Plate  string `json:"plate"`
	} `json:"neighbours"`
	Fallback *struct {
		Char string `json:"char"`
		Tag  string `json:"tag"`
	} `json:"fallback"`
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
	tile, out, ground, look, asJSON, size := "", "", "", "", false, 512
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
		case "--look":
			look, err = next()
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
	if out != "" {
		b, err := iconPNG(tile, c.Tag, size, ground)
		if err != nil {
			return err
		}
		if err := writeNew(out, b); err != nil {
			return err
		}
		if !asJSON {
			fmt.Printf("wrote %s (%d×%d PNG, %d bytes)\n", out, size, size, len(b))
		}
	}
	if c.Profile != nil { // an xbind with the design system (D369): the pictures to look at
		dir, files, err := writeIconLook(look, c)
		if err != nil {
			return err
		}
		if !asJSON {
			fmt.Printf("pictures in %s: %s\n", dir, strings.Join(files, " "))
			fmt.Println("  look-16.png: yours first, then the nearest icons, 16 px enlarged; top row on the day theme, bottom on the night theme. Look at it.")
		}
	}
	if len(c.Design) > 0 {
		os.Exit(exitIconDesign)
	}
	return nil
}

// iconPNG is the picture xbind serves for tile at size, asked for under
// its tag (so it is the one checked).
func iconPNG(tile, tag string, size int, ground string) ([]byte, error) {
	q := url.Values{"tile": {tile}, "size": {strconv.Itoa(size)}, "v": {tag}}
	if ground != "" {
		q.Set("ground", ground)
	}
	resp, err := api("GET", "/api/xbin/tile-icon?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		var e struct{ Error string }
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return nil, fmt.Errorf("bx icon: %s (%s)", e.Error, resp.Status)
		}
		return nil, fmt.Errorf("bx icon: %s", resp.Status)
	}
	return b, nil
}

// writeNew writes b at name, replacing what is there — never through a
// link someone left at the name.
func writeNew(name string, b []byte) error {
	_ = os.Remove(name)
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("bx icon: writing %s: %v", name, err)
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func printIconCheck(w io.Writer, c iconCheckAnswer) {
	switch {
	case c.File == "":
		fmt.Fprintf(w, "%s has no icon: put an icon.svg (xbind draws it) or an icon.png at its root\n", c.Tile)
		if c.Fallback != nil {
			fmt.Fprintf(w, "  until then it shows the fallback, a grey plate with the letter %s: a placeholder that reads as not finished\n", c.Fallback.Char)
		}
		if c.Profile != nil {
			fmt.Fprintf(w, "  draw it: hand %s (with the tile's title and what it does) to a sub-agent of your own; the guide: %s\n", c.Profile.Brief, c.Profile.Guide)
		}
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
	printIconDesign(w, c)
}

// printIconDesign is what the design profile says (D369): each finding
// with the profile's sentence on what to change, or clean; the plate and
// its coverage; the nearest icons.
func printIconDesign(w io.Writer, c iconCheckAnswer) {
	if c.Profile == nil || c.Tag == "" {
		return
	}
	where := ""
	if c.Plate != "" && c.Coverage != nil {
		where = fmt.Sprintf("plate %s, the pictogram covers %d%%", c.Plate, *c.Coverage)
	}
	if len(c.Design) == 0 {
		fmt.Fprintf(w, "  design: clean under %s v%d", c.Profile.Name, c.Profile.Version)
		if where != "" {
			fmt.Fprintf(w, "; %s", where)
		}
		fmt.Fprintln(w)
	} else {
		fmt.Fprintf(w, "  design: %d finding(s) under %s v%d (%s); fix each, then run bx icon again:\n", len(c.Design), c.Profile.Name, c.Profile.Version, c.Profile.Guide)
		for _, f := range c.Design {
			at := ""
			if f.Line > 0 {
				at = fmt.Sprintf(" (line %d)", f.Line)
			}
			fmt.Fprintf(w, "    FAIL [%s]%s %s\n      %s\n", f.Rule, at, f.Detail, f.Message)
		}
		if where != "" {
			fmt.Fprintf(w, "  %s\n", where)
		}
	}
	if len(c.Neighbours) > 0 {
		var parts []string
		for _, n := range c.Neighbours {
			parts = append(parts, fmt.Sprintf("%s %d px (needs %d)", n.Tile, n.Pixels, n.Need))
		}
		fmt.Fprintf(w, "  nearest at 16 px: %s\n", strings.Join(parts, ", "))
	}
}

// kib says a byte limit the way the docs do: 64 KiB, 1 MiB.
func kib(n int) string {
	if n >= 1<<20 && n%(1<<20) == 0 {
		return strconv.Itoa(n>>20) + " MiB"
	}
	return strconv.Itoa(n>>10) + " KiB"
}
