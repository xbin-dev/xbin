package main

// import.go — bx import (D288–D290): import a git repository, or a folder
// of one, as a tile whose code stays the repository's, and look after an
// imported tile: its version and state (ls, status), a check, an update or
// a roll back, holding updates, its settings, stopping following (detach),
// and making an existing tile follow a repository (attach). Each subcommand
// is one or two calls of /api/xbin/imports…; the prompt or --yes, the exit
// codes and the wait on a deploy are deployclient.go's. bx import upstream
// is importupstream.go's: it runs git in the work tree and asks xbind
// nothing.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const importUsage = `  bx import <source> [as <path>] [--follow branch:<name>|tags|pin:<ref>] [--notify|--auto] [--wait 24h] [--owner org:<id>]
                                        import a git repository, or a folder of one, as a
                                        tile whose code stays the repository's (source:
                                        github.com/owner/repo[/folder][@ref], or an address)
  bx import ls                          every imported tile you can see: its source,
                                        version and state
  bx import status [<tile>]             one import in full
  bx import check [<tile>]              ask the repository for a newer version now
  bx import update [<tile>] [--to <version>]
                                        install the newest version seen, or <version>;
                                        one it ran before is a roll back, and holds there
  bx import hold|resume [<tile>]        stop updates at the version it runs, or let them
                                        go on
  bx import set [<tile>] [--follow …] [--notify|--auto|--default] [--wait <duration>]
                                        what it follows, and how its updates install
  bx import detach [<tile>]             stop following the repository: it keeps the
                                        version it runs and becomes a tile you edit here
  bx import attach <source> [<tile>] [--follow …] [--notify|--auto] [--wait <duration>]
                                        make an existing tile follow a repository
                                        (shows what changes first)
  bx import moved [<tile>] [--stay]     its repository moved: follow it there, or stay
                                        with the old address once it answers again
                                        Changing commands ask first (--yes without a
                                        terminal) and take --dry-run; all take --json
` + importHostsUsage + importSignInUsage + importUpstreamUsage

// importSubUsage is each subcommand's usage line ("" is the import itself).
var importSubUsage = map[string]string{
	"":       "bx import <source> [as <path>] [--follow branch:<name>|tags|pin:<ref>] [--notify|--auto] [--wait <duration>] [--owner org:<id>] [--dry-run] [--yes] [--json] [--no-wait] (bx import --help: every import command)",
	"ls":     "bx import ls [--json]",
	"status": "bx import status [<tile>] [--json]",
	"check":  "bx import check [<tile>] [--json] [--no-wait]",
	"update": "bx import update [<tile>] [--to <version>] [--dry-run] [--yes] [--json] [--no-wait]",
	"hold":   "bx import hold [<tile>] [--dry-run] [--yes] [--json]",
	"resume": "bx import resume [<tile>] [--dry-run] [--yes] [--json] [--no-wait]",
	"set":    "bx import set [<tile>] [--follow branch:<name>|tags|pin:<ref>] [--notify|--auto|--default] [--wait <duration>] [--dry-run] [--yes] [--json] [--no-wait]",
	"detach": "bx import detach [<tile>] [--dry-run] [--yes] [--json]",
	"attach": "bx import attach <source> [<tile>] [--follow branch:<name>|tags|pin:<ref>] [--notify|--auto] [--wait <duration>] [--dry-run] [--yes] [--json] [--no-wait]",
	"hosts":  "bx import hosts [add|remove <host>] [--json]",
}

// importFlags are the flags each subcommand takes.
var importFlags = map[string][]string{
	"":       {"--follow", "--notify", "--auto", "--wait", "--owner", "--yes", "--dry-run", "--json", "--no-wait"},
	"ls":     {"--json"},
	"status": {"--json"},
	"check":  {"--json", "--no-wait"},
	"update": {"--to", "--yes", "--dry-run", "--json", "--no-wait"},
	"hold":   {"--yes", "--dry-run", "--json"},
	"resume": {"--yes", "--dry-run", "--json", "--no-wait"},
	"set":    {"--follow", "--notify", "--auto", "--default", "--wait", "--yes", "--dry-run", "--json", "--no-wait"},
	"detach": {"--yes", "--dry-run", "--json"},
	"attach": {"--follow", "--notify", "--auto", "--wait", "--yes", "--dry-run", "--json", "--no-wait"},
	"hosts":  {"--json"},
}

func init() {
	moreCmds["import"] = cmdImport
	for sub, u := range importSubUsage {
		dcUsage[strings.TrimSpace("import "+sub)] = u
	}
}

const (
	imOldMsg       = "this xbind doesn't import tiles from git repositories; upgrade xbind"
	imOldAttachMsg = "this xbind can't make an existing tile follow a repository yet; upgrade xbind"
	// imTimeout outlasts what an import's calls do before they answer: an
	// ls-remote and a fetch of one commit of the repository.
	imTimeout = 5 * time.Minute
)

// cmdImport is bx import. upstream has its own grammar and prints its own
// errors; every other subcommand is runImport's.
func cmdImport(args []string) error {
	if len(args) > 0 && args[0] == "upstream" {
		if code := runImportUpstream(args[1:]); code != 0 {
			os.Exit(code)
		}
		return nil
	}
	if code := imRun(args); code != 0 {
		os.Exit(code)
	}
	return nil
}

// imRun runs bx import args and answers its exit code, having printed what
// went wrong as every tile-deployments command does. A refusal that is good
// news (up-to-date) is said on stdout and exits 0.
func imRun(args []string) int {
	err := runImport(args)
	var e *dcError
	if errors.As(err, &e) && e.code == 0 {
		if dcWantsJSON(args) && e.json != nil {
			printRaw(dcOut, e.json)
			fmt.Fprintln(dcErr, e.msg)
		} else {
			fmt.Fprintln(dcOut, e.msg)
		}
		return 0
	}
	return dcRun(func([]string) error { return err }, args)
}

func runImport(args []string) error {
	a, err := parseImportArgs(args)
	if err != nil {
		return err
	}
	if a.help {
		fmt.Fprint(dcOut, importUsage)
		return nil
	}
	switch a.sub {
	case "ls":
		return importLs(a)
	case "status":
		return importStatus(a)
	case "check":
		return importCheck(a)
	case "update":
		return importUpdate(a)
	case "hold", "resume":
		return importHold(a, a.sub == "hold")
	case "set":
		return importSet(a)
	case "detach":
		return importDetach(a)
	case "attach":
		return importAttach(a)
	case "hosts":
		return importHosts(a)
	case "signin", "key", "signins", "signout", "hostkey": // importsignin.go (D296)
		return importSignInCmd(a)
	case "moved": // importmoved.go
		return importMoved(a)
	}
	return importSource(a)
}

// --- the grammar ---

// imArgs is one bx import line: deployclient.go's grammar (flags anywhere
// among the positionals, --flag value or --flag=value, a boolean's --no-
// pair, the last one winning), with --wait taking a duration. --no-wait is
// bx deploy's: don't wait on the deploy an act started.
type imArgs struct {
	sub                       string
	pos                       []string
	vals                      map[string]string // --follow, --wait, --owner, --to (checked)
	mode                      string            // notify | auto | default
	yes, dryRun, json, noWait bool
	help                      bool
	trust                     bool // hostkey --trust (D296)
	stay                      bool // moved --stay (importmoved.go)
}

var (
	imValueFlags = map[string]bool{"--follow": true, "--wait": true, "--owner": true, "--to": true}
	imBoolFlags  = map[string]bool{"--notify": true, "--auto": true, "--default": true, "--yes": true,
		"--dry-run": true, "--json": true, "--no-wait": true}
	imSubs = map[string]bool{"ls": true, "status": true, "check": true, "update": true, "hold": true,
		"resume": true, "set": true, "detach": true, "attach": true, "hosts": true}
)

func (a imArgs) cmd() string { return strings.TrimSpace("import " + a.sub) }

// info is where a person's words go: stdout, or stderr when stdout carries
// the JSON.
func (a imArgs) info() io.Writer {
	if a.json {
		return dcErr
	}
	return dcOut
}

func parseImportArgs(args []string) (imArgs, error) {
	a := imArgs{vals: map[string]string{}}
	if err := imSecretFlagRefusal(args); err != nil { // a token never on the command line (D296)
		return a, err
	}
	var given, unknown []string
	modes := map[string]bool{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			a.pos = append(a.pos, args[i+1:]...)
			break
		}
		if !isFlag(arg) {
			a.pos = append(a.pos, arg)
			continue
		}
		if arg == "-h" || arg == "--help" {
			a.help = true
			continue
		}
		name, val, inline := strings.Cut(arg, "=")
		base, on := name, true
		if rest, neg := strings.CutPrefix(name, "--no-"); neg && name != "--no-wait" && imBoolFlags["--"+rest] {
			base, on = "--"+rest, false
		}
		switch {
		case imValueFlags[base]:
			if !inline {
				v, err := nextArg(args, &i)
				if err != nil {
					return a, usageError("import", "%v", err)
				}
				val = v
			}
			a.vals[base] = val
		case imBoolFlags[base]:
			if inline {
				return a, usageError("import", "%s takes no value", name)
			}
			switch base {
			case "--yes":
				a.yes = on
			case "--dry-run":
				a.dryRun = on
			case "--json":
				a.json = on
			case "--no-wait":
				a.noWait = true
			case "--trust":
				a.trust = on
			case "--stay": // bx import moved (importmoved.go)
				a.stay = on
			default:
				modes[strings.TrimPrefix(base, "--")] = on
			}
		default:
			unknown = append(unknown, name)
			continue
		}
		given = append(given, base)
	}
	if len(a.pos) > 0 && imSubs[a.pos[0]] {
		a.sub, a.pos = a.pos[0], a.pos[1:]
	} else if len(a.pos) > 0 && a.pos[0] == "upstream" {
		return a, usageError("import upstream", "upstream goes first, before any flag: its flags are its own")
	}
	if a.help {
		return a, nil
	}
	if len(unknown) > 0 {
		return a, usageError(a.cmd(), "%v", unknownFlag(a.cmd(), unknown[0], false))
	}
	allowed := map[string]bool{}
	for _, f := range importFlags[a.sub] {
		allowed[f] = true
	}
	for _, f := range given {
		if !allowed[f] {
			what := "bx " + a.cmd()
			if a.sub == "" {
				what = "bx import <source>"
			}
			return a, usageError(a.cmd(), "%s doesn't apply to %s", f, what)
		}
	}
	for m, on := range modes {
		if !on {
			continue
		}
		if a.mode != "" {
			return a, usageError(a.cmd(), "choose one of --notify, --auto and --default")
		}
		a.mode = m
	}
	if v, ok := a.vals["--follow"]; ok {
		if _, err := imParseFollow(v); err != nil {
			return a, usageError(a.cmd(), "--follow %q: %v", v, err)
		}
	}
	if v, ok := a.vals["--wait"]; ok {
		w, err := imParseWait(v)
		if err != nil {
			return a, usageError(a.cmd(), "--wait %q: %v", v, err)
		}
		a.vals["--wait"] = w
	}
	for _, f := range []string{"--to", "--owner"} {
		if v, ok := a.vals[f]; ok && (strings.TrimSpace(v) == "" || strings.ContainsAny(v, " \t\n") || strings.HasPrefix(v, "-")) {
			return a, usageError(a.cmd(), "%s %q: %s", f, v, map[string]string{"--to": "a version tag or a commit (7 hex digits or more)", "--owner": "user:<id> or org:<id>"}[f])
		}
	}
	return a, nil
}

// imFollow is what an import follows (spec §1): a branch, the version
// tags, or one pinned tag or commit.
type imFollow struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

func imParseFollow(s string) (imFollow, error) {
	kind, name, _ := strings.Cut(s, ":")
	switch {
	case s == "tags":
		return imFollow{Kind: "tags"}, nil
	case (kind == "branch" || kind == "pin") && strings.TrimSpace(name) != "":
		return imFollow{Kind: kind, Name: name}, nil
	}
	return imFollow{}, errors.New("branch:<name>, tags, or pin:<tag or commit>")
}

// imParseWait reads a wait: a Go duration ("24h", "0s") or whole days
// ("3d"), and answers it as xbind writes one.
func imParseWait(s string) (string, error) {
	var d time.Duration
	if n, ok := strings.CutSuffix(s, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil || days > 3650 {
			return "", errors.New(`a duration: 0s, 24h, 3d`)
		}
		d = time.Duration(days) * 24 * time.Hour
	} else if v, err := time.ParseDuration(s); err == nil {
		d = v
	} else {
		return "", errors.New(`a duration: 0s, 24h, 3d`)
	}
	switch {
	case d < 0:
		return "", errors.New("a wait can't be negative")
	case d == 0:
		return "0s", nil
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour), nil
	case d%time.Minute == 0:
		return fmt.Sprintf("%dm", d/time.Minute), nil
	}
	return d.String(), nil
}

// tile is the tile a subcommand acts on: the one named, else the
// terminal's ($XBIN_COMPONENT), as bx deploy [<tile>] takes it.
func (a imArgs) tile(pos []string) (string, error) {
	switch len(pos) {
	case 0:
		if c := os.Getenv("XBIN_COMPONENT"); c != "" {
			return c, nil
		}
		return "", usageError(a.cmd(), "which tile? name it, or run bx in the tile's terminal")
	case 1:
		if t := strings.Trim(pos[0], "/"); t != "" {
			return t, nil
		}
		return "", usageError(a.cmd(), "which tile? name it, or run bx in the tile's terminal")
	}
	return "", usageError(a.cmd(), "too many arguments: %s", strings.Join(pos, " "))
}

// source checks what a person typed as a source. Every accepted form holds
// a / or a : (a host and a path, or an address); anything else is a typo of
// a command, and nothing is asked of the repository's host.
func (a imArgs) source(s string) (string, error) {
	if s = strings.TrimSpace(s); !strings.ContainsAny(s, "/:") {
		return "", usageError(a.cmd(), "%q is neither a bx import command nor a repository address. Try github.com/owner/repo, or github.com/owner/repo/folder", s)
	}
	return s, nil
}

// follow and policy are the body's follow and policy, from the flags; nil
// when none says.
func (a imArgs) follow() *imFollow {
	v, ok := a.vals["--follow"]
	if !ok {
		return nil
	}
	f, _ := imParseFollow(v) // checked when parsed
	return &f
}

func (a imArgs) policy() map[string]string {
	p := map[string]string{}
	if a.mode == "notify" || a.mode == "auto" {
		p["mode"] = a.mode
	}
	if w, ok := a.vals["--wait"]; ok {
		p["wait"] = w
	}
	if len(p) == 0 {
		return nil
	}
	return p
}

// --- the wire ---

type imVersion struct {
	Commit    string `json:"commit"`
	Tag       string `json:"tag"`
	Subject   string `json:"subject"`
	Committed string `json:"committed"`
	At        string `json:"at"`
	By        string `json:"by"`
}

func (v imVersion) label() string { return imVer(v.Commit, v.Tag) }

type imPolicy struct {
	Mode  string `json:"mode"`
	Wait  string `json:"wait"`
	Every string `json:"every"`
	Error string `json:"error"`
}

// imRecord is the import object (spec §3).
type imRecord struct {
	Spec    string    `json:"spec"`
	URL     string    `json:"url"`
	Folder  string    `json:"folder"`
	Follow  imFollow  `json:"follow"`
	Policy  imPolicy  `json:"policy"`
	Current imVersion `json:"current"`
	Hold    *struct {
		Commit string `json:"commit"`
		At     string `json:"at"`
		By     string `json:"by"`
		Why    string `json:"why"`
	} `json:"hold"`
}

type imSeen struct {
	Commit     string `json:"commit"`
	Tag        string `json:"tag"`
	Subject    string `json:"subject"`
	Seen       string `json:"seen"`
	InstallsAt string `json:"installsAt"`
}

// imItem is one import as GET /imports lists it. A reader who can't write
// the tile gets the source and what runs, no state, and every can false.
type imItem struct {
	Tile   string   `json:"tile"`
	Import imRecord `json:"import"`
	State  *struct {
		Seen   []imSeen `json:"seen"`
		Failed *struct {
			Commit string `json:"commit"`
			Tag    string `json:"tag"`
			Error  string `json:"error"`
			At     string `json:"at"`
		} `json:"failed"`
		Review *struct {
			Commit string `json:"commit"`
			Tag    string `json:"tag"`
			Why    string `json:"why"`
		} `json:"review"`
		Check struct {
			Last      string   `json:"last"`
			Next      string   `json:"next"`
			Error     string   `json:"error"`
			Failures  int      `json:"failures"`
			NewerTags []string `json:"newerTags"`
		} `json:"check"`
		Moved *imMoved `json:"moved"` // its address redirects: nothing installs until a manager follows it there (importmoved.go)
	} `json:"state"`
	Effective  *imPolicy `json:"effective"`
	Next       *imSeen   `json:"next"`
	Installing *struct {
		Commit string `json:"commit"`
		Tag    string `json:"tag"`
		Deploy int64  `json:"deploy"`
	} `json:"installing"`
	Can *struct {
		Check    bool `json:"check"`
		Update   bool `json:"update"`
		Settings bool `json:"settings"`
	} `json:"can"`
}

// imActAnswer is what the acts answer: the item at the top level (check,
// settings) or under item (update, attach), and the deploy they started.
type imActAnswer struct {
	imItem
	Item   *imItem `json:"item"`
	Deploy int64   `json:"deploy"`
	Note   string  `json:"note"` // a check that only looked says why (a tile's own session's)
}

func (ans *imActAnswer) item() imItem {
	if ans.Item != nil {
		return *ans.Item
	}
	return ans.imItem
}

// importBrief is the import of a /components row: what bx ls says of an
// imported tile, and bx status where /tile-status carries it too.
type importBrief struct {
	Spec    string `json:"spec"`
	Version string `json:"version"`
	Update  bool   `json:"update"`
	Held    bool   `json:"held"`
}

// words is " imported from <spec>, version <v>…", "" for a tile that
// isn't imported.
func (b *importBrief) words() string {
	if b == nil || b.Spec == "" {
		return ""
	}
	s := " imported from " + upClean(b.Spec)
	if b.Version != "" {
		s += ", version " + upClean(b.Version)
	}
	switch {
	case b.Held:
		s += ", updates held"
	case b.Update:
		s += ", an update is available"
	}
	return s
}

// imCall sends one request of the family. Beyond dcCall's reading: a route
// this xbind doesn't have says old (exit 1), the refusals that are a
// person's or another act's (moved, busy, pinned, …) exit 3, and
// up-to-date is good news (code 0, said by imRun).
func imCall(method, path string, body any, old string) ([]byte, error) {
	b, _, err := dcRequest(method, path, body, imTimeout)
	var e *dcError
	if !errors.As(err, &e) {
		return b, err
	}
	if e.code == exitNoDeployments {
		return nil, &dcError{code: exitFailed, msg: old}
	}
	e.msg = upClean(e.msg)
	var r struct {
		Refusal string `json:"refusal"`
	}
	if e.json != nil && json.Unmarshal(e.json, &r) == nil {
		switch r.Refusal {
		case "up-to-date":
			e.code = 0
		case "moved", "busy", "pinned", "unknown-version", "review", "imported", "held", "repository-moved", "not-moved", "elsewhere":
			e.code = exitRefused
		}
	}
	return nil, e
}

// imGet reads tile's item (GET /imports?tile=) and the answer as sent.
func imGet(tile string) (imItem, []byte, error) {
	b, err := imCall("GET", "/api/xbin/imports?tile="+url.QueryEscape(tile), nil, imOldMsg)
	if err != nil {
		return imItem{}, nil, err
	}
	var ans struct {
		Items []imItem `json:"items"`
	}
	if err := decodeAnswer(b, &ans); err != nil {
		return imItem{}, nil, err
	}
	for _, it := range ans.Items {
		if it.Tile == tile {
			return it, b, nil
		}
	}
	if len(ans.Items) == 1 { // the server's own spelling of the tile
		return ans.Items[0], b, nil
	}
	return imItem{}, b, &dcError{code: exitFailed, msg: tile + " isn't an imported tile: bx import ls lists the imported tiles you can see"}
}

// manages refuses an act the item says the caller can't do (exit 3, as a
// refusal of authority), before anything is asked or sent: an update
// (can.update) or a change of settings (can.settings). An item without can
// leaves it to the server.
func (it imItem) manages(act string, settings bool) error {
	if it.Can == nil || !settings && it.Can.Update || settings && it.Can.Settings {
		return nil
	}
	return &dcError{code: exitRefused, msg: fmt.Sprintf("only a tile manager of %s can %s, in their own session, not from a tile's terminal: use the Deploy panel of the tile's window, or ask one of its managers", it.Tile, act)}
}

// imConfirm asks question on a terminal, or takes --yes; without either it
// refuses with exit 4, as bx deploy does.
func imConfirm(a imArgs, question string) error {
	if a.yes {
		return nil
	}
	if !dcIsTerminal() {
		return &dcError{code: exitNotConfirmed, msg: "not confirmed: " + strings.TrimSuffix(question, "?") + " — without a terminal, add --yes when the user asked for it"}
	}
	fmt.Fprintf(dcErr, "%s [y/N] ", question)
	line, _ := bufio.NewReader(dcIn).ReadString('\n')
	if l := strings.ToLower(strings.TrimSpace(line)); l != "y" && l != "yes" {
		return &dcError{code: exitNotConfirmed, msg: "not confirmed: nothing changed"}
	}
	return nil
}

// imDry ends a --dry-run: the answer bx read under --json, else the line.
func imDry(a imArgs, b []byte) error {
	if a.json {
		printRaw(dcOut, b)
	} else {
		fmt.Fprintln(dcOut, "dry run: nothing changed")
	}
	return nil
}

// imUnchanged ends a command that found nothing to do and sent nothing:
// under --json, the answer it read.
func imUnchanged(a imArgs, b []byte) error {
	if a.json {
		printRaw(dcOut, b)
	}
	return nil
}

// imAwait waits on deploy id of tile's main as bx deploy waits (phases on
// stderr), unless --no-wait. nil when there is nothing to wait on or bx
// doesn't. A deploy that failed is an error saying what didn't go through
// and what stays.
func imAwait(a imArgs, tile string, id int64, what, stays string) (*deployEntry, error) {
	if id == 0 {
		return nil, nil
	}
	if a.noWait {
		fmt.Fprintf(a.info(), "Deploy %d of %s goes on without bx: bx deployment log %s shows how it ends.\n", id, tile, tile)
		return nil, nil
	}
	e, err := waitDeploy(tile, deployEntry{ID: id, How: "import", Deployment: "main", Result: "queued"})
	if err != nil {
		return nil, err
	}
	if e.Result == "failed" || e.Result == "cancelled" {
		why := imColon(e.Error)
		if e.Result == "cancelled" {
			why = ": its deploy was cancelled"
		}
		return &e, &dcError{code: exitFailed, msg: what + " didn't go through" + strings.TrimSuffix(why, ".") + ". " + stays}
	}
	return &e, nil
}

func imColon(s string) string {
	if s = upClean(s); s != "" {
		return ": " + s
	}
	return ""
}

// --- words ---

// imVer is a version as people read it: its tag, else its 7-digit commit.
func imVer(commit, tag string) string {
	if tag != "" {
		return upClean(tag)
	}
	if len(commit) > 7 {
		return commit[:7]
	}
	return upClean(commit)
}

// imVerLine is a version and its subject, where there is room.
func imVerLine(commit, tag, subject string) string {
	v := imVer(commit, tag)
	if s := upClean(subject); s != "" {
		v += "   " + s
	}
	return v
}

func imFollowWords(f imFollow) string {
	switch f.Kind {
	case "branch":
		return "branch " + upClean(f.Name)
	case "tags":
		if f.Name != "" {
			return "version tags starting " + upClean(f.Name)
		}
		return "version tags"
	case "pin":
		return "only " + imVer(f.Name, "") + " (pinned)"
	}
	return upClean(f.Kind)
}

// imPolicyWords is how updates install under mode and wait, completing
// "Updates …".
func imPolicyWords(mode, wait string) string {
	if mode == "notify" {
		return "wait for a tile manager to install them"
	}
	if w := imWaitWords(wait); w != "" {
		return "install by themselves, " + w + " after a version is first seen"
	}
	return "install by themselves, with no wait"
}

// imOwnPolicyWords is a tile's own policy, where "" takes the workspace's
// mode or wait.
func imOwnPolicyWords(p imPolicy) string {
	wait := "with no wait"
	if w := imWaitWords(p.Wait); w != "" {
		wait = "with a wait of " + w
	}
	switch {
	case p.Mode == "" && p.Wait == "":
		return "the workspace's setting"
	case p.Mode == "":
		return "the workspace's mode, " + wait
	case p.Mode == "auto" && p.Wait == "":
		return "install by themselves, after the workspace's wait"
	}
	return imPolicyWords(p.Mode, p.Wait)
}

// imWaitWords is a wait as people say it ("one day"), "" for none.
func imWaitWords(wait string) string {
	d, err := time.ParseDuration(wait)
	switch {
	case wait == "" || err == nil && d <= 0:
		return ""
	case err != nil:
		return upClean(wait)
	case d == 24*time.Hour:
		return "one day"
	case d%(24*time.Hour) == 0:
		return fmt.Sprintf("%d days", d/(24*time.Hour))
	}
	return imSpan(d)
}

// imWhen reads an RFC 3339 time; false for none (and Go's zero time).
func imWhen(at string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil || t.Year() <= 1 {
		return time.Time{}, false
	}
	return t, true
}

// imAgo is "3 hours ago"; imIn is "in 19 hours".
func imAgo(at string) string {
	t, ok := imWhen(at)
	if !ok {
		return ""
	}
	if d := dcNow().Sub(t); d >= time.Minute {
		return imSpan(d) + " ago"
	}
	return "just now"
}

func imIn(at string) string {
	t, ok := imWhen(at)
	if !ok {
		return ""
	}
	if d := t.Sub(dcNow()); d >= time.Minute {
		return "in " + imSpan(d)
	}
	return "in a moment"
}

func imSpan(d time.Duration) string {
	n, unit := int(d/time.Minute), "minute"
	switch {
	case d < time.Minute:
		return "less than a minute"
	case d >= 48*time.Hour:
		n, unit = int(d/(24*time.Hour)), "day"
	case d >= time.Hour:
		n, unit = int(d/time.Hour), "hour"
	}
	return upPlural(n, unit)
}

// imBy is " by ana" for a stamp's author ("xbind" stays itself).
func imBy(by string) string {
	if by = upClean(who(by)); by != "" {
		return " by " + by
	}
	return ""
}

func imCap(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// imSentence is a server's sentence fit for a terminal, ending in a stop.
func imSentence(s string) string {
	s = upClean(s)
	if s != "" && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, "?") && !strings.HasSuffix(s, "!") {
		s += "."
	}
	return s
}
