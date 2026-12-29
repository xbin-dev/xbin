package main

// several.go — bx in a session on several tiles. The session has a token for
// each of its tiles ($XBIN_TILES: tile → token, "" without that tile's API),
// and a command acts as one of them: the one it names, else the one the
// working directory lies in, else the one the session starts in
// ($XBIN_COMPONENT). That is decided once, before the command runs, and put
// where every command looks: $XBIN_COMPONENT and $XBIN_TOKEN, always the two
// of one tile. In every other session nothing here changes anything.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const severalUsage = `  bx token [<tile>]                    this session's token for its tile, for curl:
                                        curl -H "Authorization: Bearer $(bx token)" $XBIN_URL/api/…
  bx -t <tile> <command> …             in a session on several tiles: act as that one (default:
                                        the tile the command names, else this directory's)
`

func init() {
	moreCmds["token"] = cmdToken
}

// tileTokens is $XBIN_TILES, nil outside a session on several tiles; tiles
// are its tiles, the one the session starts in first.
var (
	tileTokens map[string]string
	tiles      []string
	firstTile  string
)

func readTiles() {
	tileTokens, tiles = nil, nil
	if json.Unmarshal([]byte(os.Getenv("XBIN_TILES")), &tileTokens) != nil || len(tileTokens) == 0 {
		tileTokens = nil
		return
	}
	first := os.Getenv("XBIN_COMPONENT")
	firstTile = first
	for t := range tileTokens {
		tiles = append(tiles, t)
	}
	slices.SortFunc(tiles, func(a, b string) int {
		if (a == first) != (b == first) {
			if a == first {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
}

// actAs picks the tile bx's arguments are for and makes it the command's:
// what is left of the arguments (-t taken out), or why it can't. The
// commands xbind itself starts in a sandbox (__…) keep the environment they
// hand on.
func actAs(args []string) ([]string, error) {
	readTiles()
	if len(args) > 0 && strings.HasPrefix(args[0], "__") {
		return args, nil
	}
	args, named, err := takeTile(args)
	if err != nil || tileTokens == nil {
		return args, err
	}
	tile := firstOf(named, tileNamed(args), tileOfDir(), firstTile)
	if tile == firstTile {
		return args, nil
	}
	_ = os.Setenv("XBIN_COMPONENT", tile)
	_ = os.Unsetenv("XBIN_DEPLOYMENT") // the first tile's: sessionDeployment
	if tok := tileTokens[tile]; tok != "" {
		return args, os.Setenv("XBIN_TOKEN", tok)
	}
	return args, os.Unsetenv("XBIN_TOKEN")
}

// takeTile takes -t <tile> from the arguments: before the command, and in a
// session on several tiles after it too, where what follows is one of them.
func takeTile(args []string) (rest []string, tile string, err error) {
	at := -1
	for i, a := range args {
		if a == "--" {
			break
		}
		if a == "-t" && (i == 0 || i+1 < len(args) && sessionHas(args[i+1])) {
			at = i
			break
		}
	}
	if at < 0 {
		return args, "", nil
	}
	if at+1 >= len(args) {
		return nil, "", fmt.Errorf("-t needs a tile")
	}
	tile = tileRef(args[at+1])
	switch own := os.Getenv("XBIN_COMPONENT"); {
	case tileTokens != nil && !sessionHas(tile):
		return nil, "", fmt.Errorf("-t %s: this session is on %s", args[at+1], tileList(tiles))
	case tileTokens == nil && own == "":
		return nil, "", fmt.Errorf("-t picks one of a session's tiles, and this is no tile's session: name the tile in the command")
	case tileTokens == nil && own != tile:
		return nil, "", fmt.Errorf("-t %s: this session is on %s", args[at+1], own)
	}
	return slices.Concat(args[:at], args[at+2:]), tile, nil
}

func sessionHas(ref string) bool { _, ok := tileTokens[tileRef(ref)]; return ok }

// tileNamed is the first of the session's tiles the arguments name: by its
// path, as the commands take one (bx logs apps/shop, --tile apps/shop,
// apps/shop+dev), or by its directory. "" when they name none.
func tileNamed(args []string) string {
	if len(args) > 3 && args[0] == "code" && args[1] == "pr" && sessionHas(args[2]) {
		args = args[3:] // bx code pr <target>: what is proposed to a tile comes from another
	}
	for _, a := range args {
		if a == "--" {
			break
		}
		if v, ok := strings.CutPrefix(a, "--tile="); ok {
			a = v
		}
		if args[0] == "preview" { // a link to the tile's page names it too
			a, _, _ = previewLink(a)
		}
		if sessionHas(a) {
			return tileRef(a)
		}
	}
	return ""
}

// tileRef is a tile as somebody typed it, by its path in the workspace.
func tileRef(s string) string {
	if root := workspaceRoot(); root != "" && filepath.IsAbs(s) {
		if rel, err := filepath.Rel(root, s); err == nil {
			s = filepath.ToSlash(rel)
		}
	}
	s = strings.TrimPrefix(strings.Trim(s, "/"), "c/")
	if _, ok := tileTokens[s]; ok {
		return s // a tile whose name holds a +
	}
	s, _, _ = strings.Cut(s, "+")
	return s
}

// tileOfDir is the session's tile the working directory lies in, "" for
// none ($HOME, another tile). Of two that hold it, the inner one.
func tileOfDir() string {
	root := workspaceRoot()
	wd, err := os.Getwd()
	if root == "" || err != nil {
		return ""
	}
	for _, dir := range []string{wd, realPath(wd)} {
		best := ""
		for _, t := range tiles {
			d := filepath.Join(root, filepath.FromSlash(t))
			if (dir == d || strings.HasPrefix(dir, d+string(filepath.Separator))) && len(t) > len(best) {
				best = t
			}
		}
		if best != "" {
			return best
		}
	}
	return ""
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// sessionDeployment is the deployment of its tile this session acts on
// ($XBIN_DEPLOYMENT; "" the primary). The environment names the first
// tile's; for another of several, xbind is asked what its token is bound to.
func sessionDeployment() string {
	tile := os.Getenv("XBIN_COMPONENT")
	if tileTokens == nil || tile == firstTile || tileTokens[tile] == "" {
		return os.Getenv("XBIN_DEPLOYMENT")
	}
	if dep, ok := boundTo[tile]; ok {
		return dep
	}
	var st struct {
		Caller struct {
			Bound string `json:"bound"`
		} `json:"caller"`
	}
	if b, err := dcCall("GET", "/api/xbin/deployments?tile="+url.QueryEscape(tile), nil); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	boundTo[tile] = st.Caller.Bound
	return st.Caller.Bound
}

var boundTo = map[string]string{}

// scopeHint is what a refusal says of a session's credential: which tile it
// acted as, and which it could have. rest is what the command needs instead.
func scopeHint(status int, rest string) string {
	c := os.Getenv("XBIN_COMPONENT")
	switch {
	case c == "":
		return ""
	case status == http.StatusForbidden && tileTokens == nil:
		return fmt.Sprintf(" — this terminal is scoped to %s; %s", c, rest)
	case status == http.StatusForbidden:
		return fmt.Sprintf(" — this session is scoped to its tiles (%s), and this command acted as %s; %s", strings.Join(tiles, ", "), c, rest)
	case status == http.StatusUnauthorized && tileTokens != nil && tileTokens[c] == "":
		return " — this session has no API of " + c
	}
	return ""
}

// tileList is "a", "a and b", "a, b and c".
func tileList(ts []string) string {
	if n := len(ts); n > 1 {
		return strings.Join(ts[:n-1], ", ") + " and " + ts[n-1]
	}
	return strings.Join(ts, "")
}

// alsoOn is the note after a listed session that has more tiles than the
// one in its row: "" for every other.
func alsoOn(ts []string) string {
	if len(ts) < 2 {
		return ""
	}
	return "  (also on " + strings.Join(ts[1:], ", ") + ")"
}

// cmdToken prints the session's token for one of its tiles.
func cmdToken(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("usage: bx token [<tile>]")
	}
	c := os.Getenv("XBIN_COMPONENT")
	switch {
	case len(args) == 1 && tileRef(args[0]) != c && tileTokens != nil:
		return fmt.Errorf("this session is on %s: it has no token for %s", tileList(tiles), args[0])
	case len(args) == 1 && c != "" && tileRef(args[0]) != c:
		return fmt.Errorf("this session is on %s: it has no token for %s", c, args[0])
	}
	tok := os.Getenv("XBIN_TOKEN")
	switch {
	case tok == "" && c == "":
		return fmt.Errorf("this is no tile's session: there is no token here")
	case tok == "":
		return fmt.Errorf("this session has no API of %s, so no token for it", c)
	}
	fmt.Println(tok)
	return nil
}
