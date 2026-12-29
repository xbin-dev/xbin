package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// preview.go — bx preview <tile> | --screen <name>: the page as the caller
// sees it, rendered by xbind's preview browser (POST /api/xbin/preview,
// docs/protocol/preview.md, D234). In a tile's terminal it renders that tile
// for the terminal's person; with a person's own credential (XBIN_TOKEN = an
// app sign-in's bearer), any tile or screen they see. The root token is
// nobody's view. (bx preview --native <tile> is the native runtime's
// reference picture: native.go.)

const previewUsage = `  bx preview [<tile>[?query]] [--viewport WxH] [--out f.png] [--text]   the tile as you see it: a picture + a text rendering
     bx preview --screen <name|id> [--tile <tile>] …  a screen of the shell   --shell: the tile on its screen
     --wait <ms>  --full (whole page)  --json (the whole answer)  --status (can this xbind render?)
`

// previewLink takes a link to a tile's page apart: apps/x?order=17#top, also
// as the address bar has it (/c/apps/x/?order=17).
func previewLink(s string) (tile, query, at string) {
	if u := strings.TrimRight(os.Getenv("XBIN_URL"), "/"); u != "" {
		s = strings.TrimPrefix(s, u)
	}
	s, at, _ = strings.Cut(s, "#")
	s, query, _ = strings.Cut(s, "?")
	return strings.Trim(strings.TrimPrefix(s, "/c/"), "/"), query, at
}

func cmdPreviewPage(args []string) error {
	body := map[string]any{}
	link := func(s string) {
		tile, query, at := previewLink(s)
		if tile != "" || query == "" && at == "" { // (?order=17 alone: this terminal's tile)
			body["tile"] = tile
		}
		if query != "" {
			body["query"] = query
		}
		if at != "" {
			body["at"] = at
		}
	}
	out, text, asJSON := "", false, false
	for i := 0; i < len(args); i++ {
		next := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("bx preview: %s needs a value", args[i])
			}
			i++
			return args[i], nil
		}
		var err error
		var v string
		switch a := args[i]; a {
		case "--screen", "--at":
			if v, err = next(); err == nil {
				body[strings.TrimPrefix(a, "--")] = v
			}
		case "--tile":
			if v, err = next(); err == nil {
				link(v)
			}
		case "--viewport", "--size":
			if v, err = next(); err == nil {
				w, h, ok := strings.Cut(strings.ToLower(v), "x")
				wn, e1 := strconv.Atoi(w)
				hn, e2 := strconv.Atoi(h)
				if !ok || e1 != nil || e2 != nil {
					return fmt.Errorf("bx preview: --viewport wants WxH, e.g. 390x844")
				}
				body["viewport"] = map[string]int{"width": wn, "height": hn}
			}
		case "--wait":
			if v, err = next(); err == nil {
				n, e := strconv.Atoi(v)
				if e != nil {
					return fmt.Errorf("bx preview: --wait wants milliseconds")
				}
				body["wait"] = n
			}
		case "--full":
			body["fullPage"] = true
		case "--shell":
			body["shell"] = true
		case "--text":
			text = true
		case "--json":
			asJSON = true
		case "--status":
			var st map[string]any
			if err := apiJSON("GET", "/api/xbin/preview", nil, &st); err != nil {
				return err
			}
			b, _ := json.MarshalIndent(st, "", "  ")
			fmt.Println(string(b))
			return nil
		case "--out", "-o":
			out, err = next()
		default:
			if strings.HasPrefix(a, "-") {
				return fmt.Errorf("bx preview: unknown flag %s\n%s", a, previewUsage)
			}
			link(a)
		}
		if err != nil {
			return err
		}
	}
	if body["tile"] == nil && body["screen"] == nil {
		if c := os.Getenv("XBIN_COMPONENT"); c != "" { // a tile's terminal: that tile
			body["tile"] = c
		} else {
			return fmt.Errorf("bx preview: which tile? (bx preview <tile>, or --screen <name>)")
		}
	}
	var raw json.RawMessage
	apiTimeout = 3 * time.Minute // a render takes up to xbind's own limit (45 s by default)
	if err := apiJSON("POST", "/api/xbin/preview", body, &raw); err != nil {
		if body["query"] != nil && strings.Contains(err.Error(), `unknown field "query"`) {
			return fmt.Errorf("bx preview: this xbind is older than bx and can't open a page with a ?query: name the tile alone")
		}
		return err
	}
	var res struct {
		URL, Title, Snapshot, Notice, Browser, Ready string
		PNG                                          string `json:"png"`
		Width, Height                                int
		Frames                                       []struct{ URL, Snapshot string }
		Console, PageErrors, RequestsFailed          []map[string]any
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return fmt.Errorf("bx preview: the answer is unreadable: %v", err)
	}
	png, err := base64.StdEncoding.DecodeString(res.PNG)
	if err != nil {
		return fmt.Errorf("bx preview: the picture is unreadable: %v", err)
	}
	name, _ := body["tile"].(string)
	if name == "" {
		name, _ = body["screen"].(string)
	}
	f, err := previewFile(out, name)
	if err != nil {
		return err
	}
	out = f.Name()
	if _, err := f.Write(png); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if asJSON {
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		m["png"] = out // the picture is in the file
		b, _ := json.MarshalIndent(m, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("%s  %dx%d  %s\n", out, res.Width, res.Height, res.URL)
	fmt.Printf("%d console errors/warnings, %d page errors, %d failed requests (%s)\n", len(res.Console), len(res.PageErrors), len(res.RequestsFailed), res.Browser)
	if text {
		fmt.Println("# " + res.Notice)
		fmt.Println(res.Snapshot)
		for _, f := range res.Frames {
			fmt.Printf("--- frame %s\n%s\n", f.URL, f.Snapshot)
		}
	}
	return nil
}

// previewFile makes the picture's file: at out, else where it is in nobody's
// way. The directory one stands in is that, except in the workspace: there
// it is a tile's, and a picture left in it is a change of the tile. So from
// there it goes to the temp directory, as a native UI's does (previewOut).
//
// The picture is what the person sees: theirs alone to read (0600), and
// never written through a link someone left at the name.
func previewFile(out, name string) (*os.File, error) {
	name = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' {
			return r
		}
		return '-'
	}, name)
	if out == "" && inWorkspace() {
		out, err := previewOut(name)
		if err == nil {
			out, err = filepath.Abs(out)
		}
		if err != nil {
			return nil, fmt.Errorf("bx preview: %w", err)
		}
		return os.OpenFile(out, os.O_WRONLY, 0)
	}
	out = firstOf(out, "preview-"+name+".png")
	_ = os.Remove(out)
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("bx preview: writing %s: %v", out, err)
	}
	return f, nil
}

// inWorkspace reports whether the current directory lies in the workspace.
func inWorkspace() bool {
	root := workspaceRoot()
	wd, err := os.Getwd()
	if root == "" || err != nil {
		return false
	}
	rel, err := filepath.Rel(realPath(root), realPath(wd))
	return err == nil && filepath.IsLocal(rel)
}
