package main

// tiledelete.go — deleting a tile from bx (D351; docs/bx.md §Deleting a
// tile, docs/protocol/tiles.md §Deleting a tile):
//
//	bx tile delete <tile> [--wipe-now] [--yes <tile>] [--dry-run] [--json]
//	bx tile deleted [--json]
//	bx tile wipe <id|tile> [--yes <tile>] [--json]
//	bx tile postpone <id|tile> --days N [--json]
//	bx tile disable|enable <tile>          bx disable|enable, by another name
//
// bx tile restore: tiledelete_restore.go; bx tile archive:
// tiledelete_archive.go; the answers and their words: tiledelete_view.go.
// Every route is a person's own act: xbind refuses a
// tile's credential, a terminal's or agent session's token, and bx prints
// its words as they are. The commands share deployclient.go's plumbing —
// dcError and its exit codes, and dcOut, dcErr, dcIn, dcIsTerminal and
// dcNow, which the tests replace — and add exit 6 for an xbind that doesn't
// offer the act yet.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// tileCmds are bx tile's subcommands beside ls and import (tile.go asks
// here first).
var tileCmds = map[string]func([]string) error{
	"delete":   dcCommand(cmdTileDelete),
	"deleted":  dcCommand(cmdTileDeleted),
	"restore":  dcCommand(cmdTileRestore),
	"wipe":     dcCommand(cmdTileWipe),
	"postpone": dcCommand(cmdTilePostpone),
	"archive":  dcCommand(cmdTileArchive),
	"disable":  tileLifecycle("disable", "disabled"),
	"enable":   tileLifecycle("enable", "enabled"),
}

const tileDeleteUsage = `  bx tile delete <tile> [--wipe-now] [--yes <tile>] [--dry-run] [--json]
                                        delete a tile: what it stops, unbinds and keeps
                                        shown first, then its path typed to confirm;
                                        restorable in place until its wipe
  bx tile deleted [--json]              deleted tiles: by whom, when, their wipe date
  bx tile restore <id|tile> [--no-rebind] [--json]
                                        put one back; re-applies its bindings and grants
  bx tile wipe <id|tile> [--yes <tile>] wipe a deleted tile now (admin): no way back
  bx tile postpone <id|tile> --days N   move its wipe N days (1 to 30) later (admin)
  bx tile archive <id|tile> [-o <file>] [--password-file <f> | --generate-password]
                  [--gpg-key-file <f>] [--mine] [--force]
                                        download a deleted tile's recovery archive
  bx tile disable|enable <tile>         the same as bx disable|enable
`

func init() {
	for cmd, u := range map[string]string{
		"tile delete":   "bx tile delete <tile> [--wipe-now] [--yes <tile>] [--dry-run] [--json]",
		"tile deleted":  "bx tile deleted [--json]",
		"tile restore":  "bx tile restore <id|tile> [--no-rebind] [--json]",
		"tile wipe":     "bx tile wipe <id|tile> [--yes <tile>] [--json]",
		"tile postpone": "bx tile postpone <id|tile> --days N [--json]",
		"tile archive":  "bx tile archive <id|tile> [-o <file>] [--password-file <f> | --generate-password] [--gpg-key-file <f>] [--mine] [--force]",
	} {
		dcUsage[cmd] = u
	}
}

// tdHelp is each subcommand's -h.
var tdHelp = map[string]string{
	"tile delete": `usage: bx tile delete <tile> [--wipe-now] [--yes <tile>] [--dry-run] [--json]

Shows what deleting the tile does — what stops, every binding and grant
unbound (both directions), its people and partitions, the warnings, the
wipe date, what is kept — then asks for the tile's path, typed. The path
is free at once; until the wipe, bx tile restore puts the tile back.

  --yes <tile>   the path again, in place of typing it (when the user asked)
  --wipe-now     a workspace admin: the data is wiped at once — no restore,
                 no recovery archive; asks for the path a second time
  --dry-run      show what it does; send nothing
  --json         the server's answer on stdout; the rest on stderr
`,
	"tile deleted": `usage: bx tile deleted [--json]

The deleted tiles you may restore (an admin: every one), newest first: the
record id, its state, who deleted it and when, and when it is wiped.
`,
	"tile restore": `usage: bx tile restore <id|tile> [--no-rebind] [--json]

Puts a deleted tile back in place, then re-applies every binding and grant
the delete undid, as you, through the ordinary routes: one line for each,
re-applied or the server's reason it wasn't. A tile's path stands for its
one deleted record.

  --no-rebind    list them and apply nothing
  --json         the restore's answer on stdout; the rest on stderr
`,
	"tile wipe": `usage: bx tile wipe <id|tile> [--yes <tile>] [--json]

A workspace admin: wipe a deleted tile now instead of on its date. Its
encryption keys are destroyed and its data with them; its archived backups
become unreadable; nothing restores it or downloads its archive afterwards.
Asks for the tile's path, typed, unless --yes repeats it.
`,
	"tile postpone": `usage: bx tile postpone <id|tile> --days N [--json]

A workspace admin: move a deleted tile's wipe N days later (1 to 30).
`,
	"tile archive": `usage: bx tile archive <id|tile> [-o <file>] [--password-file <f> | --generate-password]
                       [--gpg-key-file <f>] [--mine] [--force]

Downloads a deleted tile's recovery archive (a tar) through a one-time
link. bx never takes a password on its command line.

  -o <file>              where to write it (default: the name xbind gives,
                         else <tile>-<id>.tar, in this directory)
  --password-file <f>    encrypt it with the password in <f> (- reads stdin)
  --generate-password    encrypt it with a strong password bx makes and
                         prints once, on stderr: xbin does not keep it
  --gpg-key-file <f>     encrypt it to an armored OpenPGP public key
  --mine                 your own partition of a partitioned tile
  --force                replace an existing file
`,
}

// exitNotOffered: this xbind doesn't have the route (an older one).
const exitNotOffered = 6

// tdIDRe is a deleted tile's record id (internal/tiledelete NewID).
var tdIDRe = regexp.MustCompile(`^d[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}$`)

// tdConfirm reads the typed confirmation: confirmLine (backupkeys.go);
// the tests answer for it.
var tdConfirm = confirmLine

// --- the argument grammar ---

// tdArgs is one bx tile line: positionals, value flags, booleans.
type tdArgs struct {
	pos   []string
	vals  map[string]string
	bools map[string]bool
	help  bool
}

// flag is a boolean's value, def when the line doesn't say.
func (a tdArgs) flag(name string, def bool) bool {
	if v, ok := a.bools[name]; ok {
		return v
	}
	return def
}

// tdParse parses a bx tile subcommand's arguments: flags anywhere among the
// positionals, --flag value or --flag=value, each boolean with its --no-
// pair (the last one on the line wins), -h/--help. An unknown flag is a
// usage error; so is a password, which no flag takes.
func tdParse(cmd string, args, values, bools []string) (tdArgs, error) {
	a := tdArgs{vals: map[string]string{}, bools: map[string]bool{}}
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
		if name == "--password" || name == "-password" {
			return a, usageError(cmd, "%s: no password on the command line, where shell history and the process list keep it — --password-file <f> (- reads stdin), or --generate-password", name)
		}
		if slices.Contains(values, name) {
			if !inline {
				v, err := nextArg(args, &i)
				if err != nil {
					return a, usageError(cmd, "%v", err)
				}
				val = v
			}
			a.vals[name] = val
			continue
		}
		base, on := name, true
		if rest, neg := strings.CutPrefix(name, "--no-"); neg && slices.Contains(bools, "--"+rest) {
			base, on = "--"+rest, false
		}
		if !slices.Contains(bools, base) {
			return a, usageError(cmd, "%v", unknownFlag(cmd, name, false))
		}
		if inline {
			return a, usageError(cmd, "%s takes no value", name)
		}
		a.bools[base] = on
	}
	return a, nil
}

// tdOne is the line's one positional, or a usage error naming what.
func tdOne(cmd string, a tdArgs, what string) (string, error) {
	switch {
	case len(a.pos) == 0:
		return "", usageError(cmd, "name %s", what)
	case len(a.pos) > 1:
		return "", usageError(cmd, "too many arguments: %s", strings.Join(a.pos, " "))
	}
	s := strings.Trim(a.pos[0], "/")
	if s == "" {
		return "", usageError(cmd, "name %s", what)
	}
	return s, nil
}

// tdInfo is where a person's reading goes: stdout, or stderr when stdout
// carries the JSON.
func tdInfo(asJSON bool) io.Writer {
	if asJSON {
		return dcErr
	}
	return dcOut
}

// --- the wire ---

// tdDo sends one request; an answer of 400 or more is a *dcError with the
// server's words. act names what the route does, for an xbind without it.
func tdDo(act, method, path string, body any) ([]byte, int, error) {
	resp, err := api(method, path, body)
	if err != nil {
		return nil, 0, &dcError{code: exitFailed, msg: err.Error(), transport: true}
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, &dcError{code: exitFailed, msg: err.Error(), transport: true}
	}
	if resp.StatusCode < 400 {
		return b, resp.StatusCode, nil
	}
	return nil, resp.StatusCode, tdRefusal(act, resp.StatusCode, b)
}

func tdCall(act, method, path string, body any) ([]byte, error) {
	b, _, err := tdDo(act, method, path, body)
	return b, err
}

// tdRefusal words an error answer. A 404 or 405 that isn't a JSON object
// with "error" is Go's mux, and a 501 the route standing in for one: this
// xbind doesn't offer the act yet (exit 6). Otherwise the server's own
// words, as they are: a 403 exits 3, the rest 1.
func tdRefusal(act string, status int, b []byte) *dcError {
	var e struct {
		Error *string `json:"error"`
	}
	isErr := json.Unmarshal(b, &e) == nil && e.Error != nil
	d := &dcError{code: exitFailed, msg: strings.TrimSpace(string(b))}
	if isErr {
		d.msg, d.json = *e.Error, b
	}
	switch {
	case status == 501 || !isErr && (status == 404 || status == 405):
		words := d.msg
		d.code, d.msg = exitNotOffered, "this xbind does not offer "+act+" yet (update xbind)"
		if isErr && words != "" {
			d.msg += ": " + words
		}
		return d
	case status == 403:
		d.code = exitRefused
	}
	if d.msg == "" {
		d.msg = fmt.Sprintf("%d %s", status, http.StatusText(status))
	}
	return d
}

// --- the commands ---

func cmdTileDelete(args []string) error {
	const cmd = "tile delete"
	a, err := tdParse(cmd, args, []string{"--yes"}, []string{"--wipe-now", "--dry-run", "--json"})
	if err != nil {
		return err
	}
	if a.help {
		fmt.Fprint(dcOut, tdHelp[cmd])
		return nil
	}
	tile, err := tdOne(cmd, a, "the tile to delete")
	if err != nil {
		return err
	}
	yes, hasYes := a.vals["--yes"]
	if hasYes && strings.Trim(yes, "/") != tile {
		return usageError(cmd, "--yes %q isn't %s: --yes repeats the tile's path exactly (nothing was sent)", yes, tile)
	}
	asJSON, wipeNow := a.flag("--json", false), a.flag("--wipe-now", false)
	info := tdInfo(asJSON)
	const act = "deleting tiles"
	b, err := tdCall(act, "GET", "/api/xbin/tiles/delete-preview?tile="+url.QueryEscape(tile), nil)
	if err != nil {
		return err
	}
	var pv tdPreview
	if err := decodeAnswer(b, &pv); err != nil {
		return err
	}
	if pv.Refusal != "" {
		return &dcError{code: exitFailed, msg: tile + " can't be deleted: " + pv.Refusal, json: b}
	}
	pv.print(info, wipeNow, dcNow())
	if a.flag("--dry-run", false) {
		if asJSON {
			printRaw(dcOut, b)
		} else {
			fmt.Fprintln(dcOut, "dry run: nothing deleted")
		}
		return nil
	}
	if !hasYes {
		if !dcIsTerminal() {
			return &dcError{code: exitNotConfirmed, msg: "not confirmed: deleting " + tile + " takes its path, typed on a terminal — without one, add --yes " + tile + " when the user asked for it"}
		}
		fmt.Fprint(dcErr, "Type the tile's path to delete it: ")
		if !tdConfirm(tile) {
			return &dcError{code: exitNotConfirmed, msg: "not confirmed: nothing was deleted"}
		}
		if wipeNow {
			fmt.Fprintf(dcErr, "--wipe-now: %s's data is wiped at once: no restore, no recovery archive; its archived backups become unreadable. This can't be undone.\nType the tile's path again to wipe it at once: ", tile)
			if !tdConfirm(tile) {
				return &dcError{code: exitNotConfirmed, msg: "not confirmed: nothing was deleted"}
			}
		}
	}
	body := map[string]any{"tile": tile, "confirm": tile}
	if wipeNow {
		body["wipe"], body["confirmWipe"] = "now", tile
	}
	if b, err = tdCall(act, "POST", "/api/xbin/tiles/delete", body); err != nil {
		return err
	}
	if asJSON {
		printRaw(dcOut, b)
	}
	var ans struct {
		ID      string    `json:"id"`
		Tile    string    `json:"tile"`
		WipesAt string    `json:"wipesAt"`
		WipeNow bool      `json:"wipeNow"`
		Unbound tdUnbound `json:"unbound"`
	}
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	fmt.Fprintf(info, "deleted %s (record %s): its path is free now\n", firstOf(ans.Tile, tile), ans.ID)
	if n := len(ans.Unbound.Bindings) + len(ans.Unbound.Grants); n > 0 {
		fmt.Fprintf(info, "  unbound %s and %s, recorded: a restore offers them back\n", tdCount(len(ans.Unbound.Bindings), "binding"), tdCount(len(ans.Unbound.Grants), "grant"))
	}
	switch at, ok := tdWhen(ans.WipesAt); {
	case ans.WipeNow:
		fmt.Fprintln(info, "  its wipe is due at once: it can't be restored")
	case ok:
		fmt.Fprintf(info, "  wipe: %s (%s); until then: bx tile restore %s\n", tdDate(at), tdDue(at, dcNow()), ans.ID)
	}
	return nil
}

func cmdTileDeleted(args []string) error {
	const cmd = "tile deleted"
	a, err := tdParse(cmd, args, nil, []string{"--json"})
	if err != nil {
		return err
	}
	if a.help {
		fmt.Fprint(dcOut, tdHelp[cmd])
		return nil
	}
	if len(a.pos) > 0 {
		return usageError(cmd, "too many arguments: %s", strings.Join(a.pos, " "))
	}
	b, err := tdCall("deleting tiles", "GET", "/api/xbin/tiles/deleted", nil)
	if err != nil {
		return err
	}
	if a.flag("--json", false) {
		printRaw(dcOut, b)
		return nil
	}
	var l tdList
	if err := decodeAnswer(b, &l); err != nil {
		return err
	}
	if len(l.Deleted) == 0 && len(l.Unreadable) == 0 {
		fmt.Fprintln(dcOut, "no deleted tiles")
	}
	now := dcNow()
	for _, r := range l.Deleted {
		r.print(dcOut, now)
	}
	ids := make([]string, 0, len(l.Unreadable))
	for id := range l.Unreadable {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		fmt.Fprintf(dcOut, "unreadable record %s: %s\n", id, l.Unreadable[id])
	}
	return nil
}

// tdResolve finds the record arg names: an id, read as it is, or a tile's
// path — its one record in state deleted (GET /tiles/deleted, newest
// first); several are a usage error listing their ids.
func tdResolve(cmd, arg string) (tdRecord, error) {
	const act = "deleting tiles"
	var r tdRecord
	if tdIDRe.MatchString(arg) {
		b, err := tdCall(act, "GET", "/api/xbin/tiles/deleted/"+url.PathEscape(arg), nil)
		if err != nil {
			return r, err
		}
		return r, decodeAnswer(b, &r)
	}
	tile := strings.Trim(arg, "/")
	b, err := tdCall(act, "GET", "/api/xbin/tiles/deleted", nil)
	if err != nil {
		return r, err
	}
	var l tdList
	if err := decodeAnswer(b, &l); err != nil {
		return r, err
	}
	var match, other []tdRecord
	for _, x := range l.Deleted {
		switch {
		case x.Tile != tile:
		case x.State == "deleted":
			match = append(match, x)
		default:
			other = append(other, x)
		}
	}
	switch {
	case len(match) == 1:
		return match[0], nil
	case len(match) == 0 && len(other) > 0:
		return r, &dcError{code: exitFailed, msg: fmt.Sprintf("%s's record %s is %s, not deleted", tile, other[0].ID, other[0].State)}
	case len(match) == 0:
		return r, &dcError{code: exitFailed, msg: "no deleted tile at " + tile + " you may see (bx tile deleted lists them)"}
	}
	lines := make([]string, 0, len(match))
	for _, x := range match {
		when := ""
		if at, ok := tdWhen(x.At); ok {
			when = " on " + tdDate(at)
		}
		lines = append(lines, fmt.Sprintf("  %s  deleted by %s%s", x.ID, x.By, when))
	}
	return r, usageError(cmd, "%s has %d deleted records: name one by its id\n%s", tile, len(match), strings.Join(lines, "\n"))
}

const tdWipeWords = `Wiping %s (record %s) destroys it for good:
  its encryption keys are destroyed, and its data with them
  its archived backups become unreadable
  nothing restores it, and its recovery archive can't be downloaded, afterwards
This can't be undone.
`

func cmdTileWipe(args []string) error {
	const cmd = "tile wipe"
	a, err := tdParse(cmd, args, []string{"--yes"}, []string{"--json"})
	if err != nil {
		return err
	}
	if a.help {
		fmt.Fprint(dcOut, tdHelp[cmd])
		return nil
	}
	arg, err := tdOne(cmd, a, "the deleted tile to wipe: its record id, or its path")
	if err != nil {
		return err
	}
	r, err := tdResolve(cmd, arg)
	if err != nil {
		return err
	}
	yes, hasYes := a.vals["--yes"]
	if hasYes && strings.Trim(yes, "/") != r.Tile {
		return usageError(cmd, "--yes %q isn't %s: --yes repeats the deleted tile's path exactly (nothing was wiped)", yes, r.Tile)
	}
	fmt.Fprintf(dcErr, tdWipeWords, r.Tile, r.ID)
	if !hasYes {
		if !dcIsTerminal() {
			return &dcError{code: exitNotConfirmed, msg: "not confirmed: wiping " + r.Tile + " takes its path, typed on a terminal — without one, add --yes " + r.Tile + " when the user asked for it"}
		}
		fmt.Fprint(dcErr, "Type the tile's path to wipe it: ")
		if !tdConfirm(r.Tile) {
			return &dcError{code: exitNotConfirmed, msg: "not confirmed: nothing was wiped"}
		}
	}
	b, err := tdCall("wiping a deleted tile", "POST", "/api/xbin/tiles/deleted/"+url.PathEscape(r.ID)+"/wipe", map[string]any{"confirm": r.Tile})
	if err != nil {
		return err
	}
	asJSON := a.flag("--json", false)
	if asJSON {
		printRaw(dcOut, b)
	}
	fmt.Fprintf(tdInfo(asJSON), "wiping %s (record %s): bx tile deleted shows when it is done\n", r.Tile, r.ID)
	return nil
}

func cmdTilePostpone(args []string) error {
	const cmd = "tile postpone"
	a, err := tdParse(cmd, args, []string{"--days"}, []string{"--json"})
	if err != nil {
		return err
	}
	if a.help {
		fmt.Fprint(dcOut, tdHelp[cmd])
		return nil
	}
	arg, err := tdOne(cmd, a, "the deleted tile: its record id, or its path")
	if err != nil {
		return err
	}
	v, ok := a.vals["--days"]
	if !ok {
		return usageError(cmd, "--days N: how many days later its wipe is (1 to 30)")
	}
	days, err := strconv.Atoi(v)
	if err != nil || days < 1 || days > 30 {
		return usageError(cmd, "--days %q: a whole number of days, 1 to 30", v)
	}
	r, err := tdResolve(cmd, arg)
	if err != nil {
		return err
	}
	b, err := tdCall("postponing a wipe", "POST", "/api/xbin/tiles/deleted/"+url.PathEscape(r.ID)+"/postpone", map[string]any{"days": days})
	if err != nil {
		return err
	}
	asJSON := a.flag("--json", false)
	if asJSON {
		printRaw(dcOut, b)
	}
	var ans tdRecord
	_ = json.Unmarshal(b, &ans)
	if at, ok := ans.wipeAt(); ok {
		fmt.Fprintf(tdInfo(asJSON), "%s's wipe is postponed: %s (%s)\n", r.Tile, tdDate(at), tdDue(at, dcNow()))
	} else {
		fmt.Fprintf(tdInfo(asJSON), "%s's wipe is postponed by %s\n", r.Tile, tdCount(days, "day"))
	}
	return nil
}

// tileLifecycle is bx tile disable|enable: bx disable|enable by another
// name (main.go's cmdLifecycle), with -h and the unknown-flag error.
func tileLifecycle(word, state string) func([]string) error {
	return func(args []string) error {
		for _, a := range args {
			if a == "-h" || a == "--help" {
				fmt.Fprintf(dcOut, "usage: bx tile %s <tile>   (the same as bx %s <tile>)\n", word, word)
				return nil
			}
			if isFlag(a) {
				return fmt.Errorf("%v\nusage: bx tile %s <tile>", unknownFlag("tile "+word, a, false), word)
			}
		}
		return cmdLifecycle(args, state)
	}
}
