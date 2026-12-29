// tile_several.go — a tile's coding agent in a session on several tiles.
//
// Its client names the other tiles beside the working directory (ACP's
// additionalDirectories, on session/new and again on session/load, where
// the set may have changed). What differs from one tile is here: the
// wording of the prompt, of the tools' descriptions and of what an
// "always allow edits" covers, and a search with no path, which looks in
// every tile. In a session on one tile all of it is as it was.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// tileDir is one tile of a session on several: its directory, and its path
// in the workspace, which is how people name it.
type tileDir struct{ dir, name string }

// tileSet are the tiles of a session on several, the one it starts in
// first; nil in a session on one.
type tileSet []tileDir

// tileSetNow is the set of the process's session (a process serves one):
// what a text that is made without its session reads.
var tileSetNow atomic.Pointer[tileSet]

func severalTiles() tileSet {
	if s := tileSetNow.Load(); s != nil {
		return *s
	}
	return nil
}

// tileSetOf is the set of a session that starts in cwd and was given the
// further directories more. One that isn't there stays in it: the prompt
// says so.
func tileSetOf(env tileEnv, cwd string, more []string) tileSet {
	first := cwd
	if env.Tile != "" && env.Workspace != "" { // a person's partition starts in $HOME
		first = filepath.Join(env.Workspace, filepath.FromSlash(env.Tile))
	}
	dirs := []string{first}
	for _, d := range more {
		if d = filepath.Clean(d); filepath.IsAbs(d) && !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	if len(dirs) < 2 {
		return nil
	}
	var out tileSet
	for _, d := range dirs {
		name := d
		if rel, err := filepath.Rel(env.Workspace, d); env.Workspace != "" && err == nil && !strings.HasPrefix(rel, "..") {
			name = filepath.ToSlash(rel)
		}
		out = append(out, tileDir{d, name})
	}
	return out
}

// at is the tile path lies in: the deepest, "" for none of them.
func (s tileSet) at(path string) string {
	name, best := "", -1
	for _, t := range s {
		if (path == t.dir || strings.HasPrefix(path, t.dir+"/")) && len(t.dir) > best {
			name, best = t.name, len(t.dir)
		}
	}
	return name
}

// short is path as a call's title shows it: a whole path in one of the tiles
// by the tile's name, apps/shop/server.js; any other as it is.
func (s tileSet) short(path string) string {
	for _, t := range s {
		if rest, in := strings.CutPrefix(path, t.dir); in && (rest == "" || rest[0] == '/') {
			return t.name + rest
		}
	}
	return path
}

// bySet is one, or several in a session on several tiles.
func bySet(one, several string) string {
	if severalTiles() != nil {
		return several
	}
	return one
}

// --- the prompt ---------------------------------------------------------------------

// tileSeveralPrompt is tileBasePrompt for a session on several tiles. The
// section on the icon is left out: it is the first thing done for a tile
// without one, and nobody who changes six tiles asked for six icons.
func tileSeveralPrompt() string {
	return severalWords.Replace(withoutSection(tileBasePrompt, "# Its icon\n", "# Sub-agents, forks, workflows\n"))
}

var severalWords = strings.NewReplacer(
	"You work on one tile at a person's request, inside that tile's sandbox.",
	"You work on several tiles at once at a person's request, in one sandbox.",
	"Your working directory is the tile's directory. The person sees the tile's files and its live page next to this conversation, so what you change shows up there.",
	"The tiles you work on are named under Environment, each with its directory, which is a git repository of its own; you can change all of them. Usually they call each other: what you change in one must go on fitting the others. The person sees their files and their live pages next to this conversation, so what you change shows up there.",
	"Saving a file normally reloads the tile's page and rebuilds its backend; while you work, xbind may hold those reloads until your turn ends. When xbin's MCP server offers a tile_build tool (its name contains tile_build), use it to build the tile and read compile errors before you say a backend change is done.",
	"While you work, xbind holds what you save; when your turn ends, all the tiles you changed are built and go live together, by themselves. Before that, once every tile's part is written, use the tile_build tool of xbin's MCP server (its name contains tile_build): without a tile it builds every tile you changed, and what it builds is live for everybody. Read its compile errors before you say a backend change is done.",
	"how tiles, manifests, backends, grants and resources work — follow it.",
	"how tiles, manifests, backends, grants and resources work — follow it. What a tile's own AGENTS.md says holds in that tile alone: read it before you change that tile.",
	"are how you build, check and deploy the tile when it offers them.",
	"are how you build, check and deploy the tiles when it offers them; name the tile where a tool takes one.",
	"completely. For work that stands on its own and takes more than a few calls: the icon, tests",
	"completely. For work that stands on its own and takes more than a few calls: one tile's part of a change that is settled, tests",
	"You run inside the tile's sandbox: it bounds", "You run inside one sandbox for all of them: it bounds",
	"changing the tile's files", "changing the tiles' files",
	"Work inside the tile's directory unless the request is about something else; don't change other tiles,",
	"Change the tiles named under Environment, and of those only the ones the request needs; don't change other tiles,",
	"deploy to the tile's primary", "deploy to a tile's primary",
)

// tileKidWords is tileKidContract, for the tiles of the session.
func tileKidWords() string {
	return bySet(tileKidContract, severalKidWords.Replace(tileKidContract))
}

var severalKidWords = strings.NewReplacer(
	"The agent that works on this tile with the person", "The agent that works on these tiles with the person",
	"the rest of the tile is that agent's work", "the rest of them is that agent's work",
	"and the tile's settings are yours", "and a tile's settings are yours",
)

// withoutSection is s without what stands from the heading from to the
// heading to.
func withoutSection(s, from, to string) string {
	i, j := strings.Index(s, from), strings.Index(s, to)
	if i < 0 || j < i {
		return s
	}
	return s[:i] + s[j:]
}

// lines are the tiles as the prompt's environment section lists them. The
// first one's instruction files are in the prompt; another's are named.
func (s tileSet) lines(cwd string) string {
	var b strings.Builder
	b.WriteString("- Tiles you work on; name their files by these whole paths:\n")
	for i, t := range s {
		var say []string
		if t.dir == cwd || strings.HasPrefix(cwd, t.dir+"/") {
			say = append(say, "your working directory")
		}
		if fi, err := os.Stat(t.dir); err != nil || !fi.IsDir() {
			say = append(say, "not there")
		}
		if i > 0 {
			for _, n := range tileInstrNames {
				if fi, err := os.Stat(filepath.Join(t.dir, n)); err == nil && fi.Mode().IsRegular() && fi.Size() > 0 {
					say = append(say, "read its "+n+" before you change it")
					break
				}
			}
		}
		fmt.Fprintf(&b, "  - %s: %s", t.name, t.dir)
		if len(say) > 0 {
			b.WriteString(" (" + strings.Join(say, "; ") + ")")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// apiLine is what the environment section says of the tiles' APIs.
func (s tileSet) apiLine(env tileEnv) string {
	other := s[len(s)-1].name
	line := "- Tile APIs: $XBIN_URL is xbind. bx acts as the tile whose directory you stand in, or as the one you name (bx -t " + other +
		" …); bx token " + other + " prints that tile's token, for curl."
	if len(env.NoAPI) > 0 {
		line += " This session has no API of " + strings.Join(env.NoAPI, ", ") + "."
	}
	return line + "\n"
}

// setTiles makes s the session's tiles, for what reads them without it too.
func (ss *tileSession) setTiles(s tileSet) {
	ss.tiles = s
	tileSetNow.Store(&s)
}

// --- "always allow edits" -------------------------------------------------------------

// In a session on several tiles an "always" on an edit holds for the tile
// the edit is in, and one on a file in none of them for that call alone. The
// words name the rule at xbind too, which answers whatever declares the same
// ones (sdk/acp RuleFor): one meaning on both sides, as on one tile.

// editsIn is what an "always" on a write or an edit covers, in a session on
// several tiles: "edits in apps/shop"; "" when it is only itself.
func (ss *tileSession) editsIn(name string, args map[string]any) string {
	if !tileRuleWide[name] {
		return ""
	}
	if tile := ss.tiles.at(tileAbs(ss.cwd, ss.srv.env.Home, argStr(args, "path"))); tile != "" {
		return "edits in " + tile
	}
	return ""
}

// ruleKey is tileRuleKey, at the session's width.
func (ss *tileSession) ruleKey(name string, args map[string]any) string {
	if ss.tiles == nil || !tileRuleWide[name] {
		return tileRuleKey(name, args)
	}
	return tileToolKind(name) + "\x00" + orStr(ss.editsIn(name, args), tileToolTitle(name, args))
}

// permWidth declares that width with a request (_meta.permission).
func (ss *tileSession) permWidth(name string, args map[string]any) map[string]any {
	m := map[string]any{}
	switch words := ss.editsIn(name, args); {
	case words != "":
		m["rule"], m["ruleTitle"] = "named", words
	case ss.tiles == nil && tileRuleWide[name]:
		m["rule"] = "kind"
	}
	return m
}

// permOptions is tilePermOptionsFor, its "always" worded at that width.
func (ss *tileSession) permOptions(name string, args map[string]any) []acp.PermissionOption {
	opts := tilePermOptionsFor(name, args)
	if ss.tiles == nil || !tileRuleWide[name] {
		return opts
	}
	for i := range opts {
		if opts[i].Kind == acp.AllowAlways {
			opts[i].Name = "Always allow " + orStr(ss.editsIn(name, args), "this call") + " in this session"
		}
	}
	return opts
}

// --- searches -----------------------------------------------------------------------

// tileSearch is a glob or a grep that finds at most limit things: its
// answer, and how many it shows.
type tileSearch func(ctx context.Context, use *sbxUse, args map[string]any, limit int) (string, int, error)

// severalMin is what every tile may show of a search, whatever the ones
// before it found.
const severalMin = 20

// overTiles runs a search that names no path over every tile of the session,
// one after the other, within limit in all but severalMin for each.
func overTiles(ctx context.Context, use *sbxUse, args map[string]any, limit int, f tileSearch) (string, error) {
	ss := tileSessOf(ctx)
	pattern := strings.TrimSpace(str(args["pattern"]))
	if ss == nil || ss.tiles == nil || str(args["path"]) != "" || strings.HasPrefix(pattern, "/") || strings.HasPrefix(pattern, "~") {
		out, _, err := f(ctx, use, args, limit)
		return out, err
	}
	var out, failed []string
	left := limit
	for _, t := range ss.tiles {
		a := map[string]any{}
		for k, v := range args {
			a[k] = v
		}
		a["path"] = t.dir
		text, n, err := f(ctx, use, a, max(left, severalMin))
		switch {
		case ctx.Err() != nil:
			return "", ctx.Err()
		case err != nil:
			failed = append(failed, t.name+" wasn't searched: "+err.Error())
		case n > 0:
			out, left = append(out, text), left-n
		}
	}
	switch {
	case len(failed) == len(ss.tiles):
		return "", fmt.Errorf("%s", strings.Join(failed, "; "))
	case len(out) == 0:
		out = append(out, fmt.Sprintf("nothing matches %q in any of the %d tiles", pattern, len(ss.tiles)-len(failed)))
	}
	for _, s := range failed {
		out = append(out, "["+s+"]")
	}
	return strings.Join(out, "\n"), nil
}
