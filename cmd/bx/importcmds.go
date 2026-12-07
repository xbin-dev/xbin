package main

// importcmds.go — the bx import subcommands (D290): each reads what it
// needs, says what it will do, asks or takes --yes, sends the act, and
// waits on the deploy it started. The grammar, the wire, the calls and the
// words are import.go's.

import (
	"fmt"
	"io"
	"strings"
)

// importSource imports a repository: the dry run says what it would make,
// then the act names the path the dry run reported.
func importSource(a imArgs) error {
	if len(a.pos) == 0 {
		return usageError("import", "name the repository to import, or a command: ls, status, check, update, hold, resume, set, detach, attach, hosts, upstream")
	}
	src, err := a.source(a.pos[0])
	if err != nil {
		return err
	}
	path := ""
	switch rest := a.pos[1:]; {
	case len(rest) == 2 && rest[0] == "as", len(rest) == 1 && rest[0] != "as":
		path = strings.Trim(rest[len(rest)-1], "/")
	case len(rest) > 0:
		return usageError("import", "after the source: as <path>, or nothing")
	}
	body := map[string]any{"source": src}
	if path != "" {
		body["path"] = path
	}
	if o, ok := a.vals["--owner"]; ok {
		body["owner"] = o
	}
	if f := a.follow(); f != nil {
		body["follow"] = f
	}
	if p := a.policy(); p != nil {
		body["policy"] = p
	}
	dry := map[string]any{"dryRun": true}
	for k, v := range body {
		dry[k] = v
	}
	b, err := imCall("POST", "/api/xbin/imports", dry, imOldMsg)
	if err != nil {
		return err
	}
	var d struct {
		Path          string    `json:"path"`
		Import        imRecord  `json:"import"`
		PendingGrants []imGrant `json:"pendingGrants"`
		Notes         []string  `json:"notes"`
		MovedFrom     string    `json:"movedFrom"`
	}
	if err := decodeAnswer(b, &d); err != nil {
		return err
	}
	path = firstOf(strings.Trim(d.Path, "/"), path)
	spec := firstOf(upClean(d.Import.Spec), src)
	info := a.info()
	where := ""
	if path != "" {
		where = " as " + path
	}
	fmt.Fprintf(info, "Import %s%s\n", spec, where)
	imSourceRows(info, d.Import)
	if d.MovedFrom != "" { // what was typed redirects: it imports where the repository is
		imRow(info, "", upClean(d.MovedFrom)+" answers at "+upClean(d.Import.Spec)+" now.")
	}
	own := d.Import.Policy
	if p := a.policy(); p != nil && own.Mode == "" && own.Wait == "" {
		own.Mode, own.Wait = p["mode"], p["wait"]
	}
	imRow(info, "Updates", imCap(imOwnPolicyWords(own))+".")
	imGrantRows(info, d.PendingGrants)
	for _, n := range d.Notes {
		fmt.Fprintln(info, "  "+imSentence(n))
	}
	if a.dryRun {
		return imDry(a, b)
	}
	if err := imConfirm(a, fmt.Sprintf("Import %s%s?", spec, where)); err != nil {
		return err
	}
	if path != "" {
		body["path"] = path // where the dry run said it goes
	}
	if c := d.Import.Current.Commit; c != "" {
		body["commit"] = c // the version shown, or nothing: 409 moved when the repository names another now
	}
	b, err = imCall("POST", "/api/xbin/imports", body, imOldMsg)
	if again := imMovedOn(err); again != "" {
		// the repository changed since the look: say so, show what it names now, ask again
		fmt.Fprintln(info, again)
		body["commit"] = imCommitOf(err)
		if err := imConfirm(a, fmt.Sprintf("Import %s%s at what it names now?", spec, where)); err != nil {
			return err
		}
		b, err = imCall("POST", "/api/xbin/imports", body, imOldMsg)
	}
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
	}
	var ans struct {
		Path          string    `json:"path"`
		Import        imRecord  `json:"import"`
		PendingGrants []imGrant `json:"pendingGrants"`
		Deploy        int64     `json:"deploy"`
	}
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	tile := firstOf(strings.Trim(ans.Path, "/"), path)
	e, err := imAwait(a, tile, ans.Deploy, "The first deploy of "+tile, "bx import status "+tile+" shows where it stands.")
	if err != nil {
		return err
	}
	runs := ""
	if v := ans.Import.Current.label(); v != "" && (e != nil || ans.Deploy == 0) {
		runs = ": main runs " + v
	}
	fmt.Fprintf(info, "Imported %s as %s%s.\n", firstOf(upClean(ans.Import.Spec), spec), tile, runs)
	if n := len(ans.PendingGrants); n > 0 {
		fmt.Fprintf(info, "It asks for %s: bx grants lists them, and bx grant approves one.\n", upPlural(n, "grant"))
	}
	return nil
}

type imGrant struct {
	From   string `json:"from"`
	Target string `json:"target"`
	Role   string `json:"role"`
}

func imGrantRows(w io.Writer, gs []imGrant) {
	if len(gs) == 0 {
		imRow(w, "Asks for", "nothing")
		return
	}
	imRow(w, "Asks for", upPlural(len(gs), "grant")+". You approve them after the import:")
	for _, g := range gs {
		imRow(w, "", upClean(g.Target+":"+g.Role))
	}
}

// importLs lists every imported tile the caller can see.
func importLs(a imArgs) error {
	if len(a.pos) > 0 {
		return usageError(a.cmd(), "too many arguments: %s", strings.Join(a.pos, " "))
	}
	b, err := imCall("GET", "/api/xbin/imports", nil, imOldMsg)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
		return nil
	}
	var ans struct {
		Items []imItem `json:"items"`
	}
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	if len(ans.Items) == 0 {
		fmt.Fprintln(dcOut, "No imported tiles. bx import <source> imports one.")
		return nil
	}
	rows := [][]string{{"Tile", "Source", "Version", "State"}}
	for _, it := range ans.Items {
		rows = append(rows, []string{it.Tile, upClean(it.Import.Spec), firstOf(it.Import.Current.label(), "-"), imStateWord(it)})
	}
	width := make([]int, len(rows[0]))
	for _, r := range rows {
		for i, c := range r {
			width[i] = max(width[i], len([]rune(c)))
		}
	}
	for _, r := range rows {
		var sb strings.Builder
		for i, c := range r {
			sb.WriteString(c + strings.Repeat(" ", width[i]-len([]rune(c))+2))
		}
		fmt.Fprintln(dcOut, strings.TrimRight(sb.String(), " "))
	}
	return nil
}

// imStateWord is an import's state in a word or three (the ls column).
func imStateWord(it imItem) string {
	now := dcNow()
	pinned := it.Import.Follow.Kind == "pin"
	switch st := it.State; {
	case it.Installing != nil:
		return "Installing"
	case it.Import.Hold != nil:
		return "Held"
	case st == nil && pinned:
		return "Pinned"
	case st == nil: // a reader sees no state
		return "-"
	case st.Failed != nil:
		return "Failed"
	case st.Review != nil:
		return "Waiting for a person"
	case pinned:
		return "Pinned"
	case st.Check.Failures > 0:
		return "Can't reach the repository"
	case it.Next != nil && it.Effective != nil && it.Effective.Mode == "notify":
		return "Waiting for a person"
	case it.Next != nil:
		if t, ok := imWhen(it.Next.InstallsAt); ok && t.After(now) {
			return "Installs in " + imSpan(t.Sub(now))
		}
		return "Installs soon"
	}
	return "Up to date"
}

// importStatus prints one import in full.
func importStatus(a imArgs) error {
	tile, err := a.tile(a.pos)
	if err != nil {
		return err
	}
	it, b, err := imGet(tile)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
		return nil
	}
	w := dcOut
	fmt.Fprintln(w, it.Tile)
	imSourceRows(w, it.Import)
	if c := it.Import.Current; c.At != "" {
		imRow(w, "", "Installed "+imAgo(c.At)+imBy(c.By)+".")
	}
	if e := it.Effective; e != nil {
		imRow(w, "Updates", imCap(imPolicyWords(e.Mode, e.Wait))+".")
		if p := it.Import.Policy; p.Mode == "" && p.Wait == "" {
			imRow(w, "", "The workspace's setting.")
		} else {
			imRow(w, "", "This tile's own setting.")
		}
		if e.Error != "" {
			imRow(w, "", imSentence(e.Error))
		}
	}
	if st := it.State; st != nil {
		line := "Not yet."
		if st.Check.Last != "" {
			line = imCap(imAgo(st.Check.Last)) + "."
		}
		if st.Check.Next != "" {
			line += " Next check " + imIn(st.Check.Next) + "."
		}
		imRow(w, "Checked", line)
	}
	if lines := append(imMovedLines(it.Tile, it.Import.Spec, imMovedOf(it)), imStateLines(it)...); len(lines) > 0 {
		fmt.Fprintln(w)
		for _, l := range lines {
			fmt.Fprintln(w, "  "+l)
		}
	}
	if it.Can != nil && !it.Can.Update {
		fmt.Fprintln(w, "  A tile manager installs updates and changes these settings.")
	}
	return nil
}

// imSourceRows are the source's rows: what it is, what it follows, the
// version main runs.
func imSourceRows(w io.Writer, r imRecord) {
	imRow(w, "Source", upClean(r.Spec))
	if r.URL != "" {
		imRow(w, "Repository", upClean(r.URL))
	}
	if r.Folder != "" {
		imRow(w, "Folder", upClean(r.Folder))
	}
	if r.Follow.Kind != "" {
		imRow(w, "Follows", imFollowWords(r.Follow))
	}
	if c := r.Current; c.Commit != "" {
		imRow(w, "Version", imVerLine(c.Commit, c.Tag, c.Subject))
	}
}

func imRow(w io.Writer, k, v string) { fmt.Fprintf(w, "  %-11s %s\n", k, v) }

// imStateLines say how an import's updates stand, each a sentence that
// says what to do (ui.md B2); none for an import that is up to date.
func imStateLines(it imItem) []string {
	var out []string
	t, st := it.Tile, it.State
	cur := it.Import.Current.label()
	if in := it.Installing; in != nil {
		s := "Installing " + imVer(in.Commit, in.Tag)
		if in.Deploy != 0 {
			s += fmt.Sprintf(" (deploy %d)", in.Deploy)
		}
		out = append(out, s+".")
	}
	if h := it.Import.Hold; h != nil {
		at := cur
		if h.Commit != "" && h.Commit != it.Import.Current.Commit {
			at = imVer(h.Commit, "")
		}
		s := "Updates are held at " + at
		if tm, ok := imWhen(h.At); ok {
			s += " since " + tm.Local().Format("2 January")
		}
		if why := strings.TrimSpace(upClean(h.Why) + imBy(h.By)); why != "" {
			s += " (" + why + ")"
		}
		out = append(out, s+". bx import resume "+t+" resumes them.")
	}
	if st == nil {
		return out
	}
	shown := map[string]bool{}
	if f := st.Failed; f != nil {
		shown[f.Commit] = true
		out = append(out, fmt.Sprintf("The update to %s didn't go through%s. main keeps running %s. bx import update %s tries again.",
			imVer(f.Commit, f.Tag), strings.TrimSuffix(imColon(f.Error), "."), cur, t))
	}
	if r := st.Review; r != nil {
		shown[r.Commit] = true
		v := imVer(r.Commit, r.Tag)
		out = append(out, fmt.Sprintf("An update needs a person: %s %s. bx import update %s --to %s installs it.",
			v, strings.TrimSuffix(upClean(r.Why), "."), t, v))
	}
	if it.Import.Follow.Kind == "pin" {
		s := "Pinned to " + imVer(it.Import.Follow.Name, "") + ": it doesn't update."
		if n := st.Check.NewerTags; len(n) > 0 {
			s += " Newer tags: " + upClean(strings.Join(n, ", ")) + ". bx import set " + t + " --follow tags follows them."
		}
		out = append(out, s)
	}
	if c := st.Check; c.Failures > 0 {
		s := "The last check failed"
		if c.Last != "" {
			s += " " + imAgo(c.Last)
		}
		s += strings.TrimSuffix(imColon(c.Error), ".") + "."
		if c.Next != "" {
			s += " Next try " + imIn(c.Next) + "."
		}
		out = append(out, s)
	}
	if n := it.Next; n != nil && it.Installing == nil && !shown[n.Commit] {
		s := "An update is available: " + imVerLine(n.Commit, n.Tag, n.Subject) + "."
		if n.Seen != "" {
			s += " First seen " + imAgo(n.Seen) + "."
		}
		tm, timed := imWhen(n.InstallsAt)
		switch {
		case it.Import.Hold != nil:
			s += " bx import update " + t + " installs it."
		case it.Effective != nil && it.Effective.Mode == "notify":
			s += " It waits for you: bx import update " + t + " installs it."
		case timed && tm.After(dcNow()):
			s += " It installs by itself " + imIn(n.InstallsAt) + "; bx import update " + t + " installs it now."
		case timed:
			s += " It installs by itself shortly."
		default:
			s += " bx import update " + t + " installs it."
		}
		out = append(out, s)
	}
	return out
}

// importCheck asks the repository what it publishes now; a person's check
// applies the policy (install: true), so an update may start.
func importCheck(a imArgs) error {
	tile, err := a.tile(a.pos)
	if err != nil {
		return err
	}
	b, err := imCall("POST", "/api/xbin/imports/check", map[string]any{"tile": tile, "install": true}, imOldMsg)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
	}
	var ans imActAnswer
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	it, info := ans.item(), a.info()
	tile = firstOf(it.Tile, tile)
	if st := it.State; st != nil && st.Check.Failures > 0 {
		return &dcError{code: exitFailed, msg: "the check failed" + strings.TrimSuffix(imColon(st.Check.Error), ".") + ". bx import status " + tile + " says when xbind tries again."}
	}
	lines := imStateLines(it)
	if len(lines) == 0 {
		fmt.Fprintf(info, "Checked %s: it is up to date at %s.\n", tile, firstOf(it.Import.Current.label(), "the version it runs"))
		return nil
	}
	fmt.Fprintf(info, "Checked %s.\n", tile)
	for _, l := range lines {
		fmt.Fprintln(info, "  "+l)
	}
	if ans.Note != "" { // from a tile's terminal the check only looks: xbind says so
		fmt.Fprintln(info, upClean(ans.Note))
	}
	return imInstalled(a, tile, ans.Deploy, it)
}

// imInstalled waits on the update an act started, and says what main runs
// after it.
func imInstalled(a imArgs, tile string, deploy int64, it imItem) error {
	if deploy == 0 {
		return nil
	}
	to := ""
	if in := it.Installing; in != nil {
		to = imVer(in.Commit, in.Tag)
	} else if it.Next != nil {
		to = imVer(it.Next.Commit, it.Next.Tag)
	}
	e, err := imAwait(a, tile, deploy, strings.TrimSpace("The update to "+to), "main keeps running "+firstOf(it.Import.Current.label(), "the version it ran")+".")
	if err != nil {
		return err
	}
	if e != nil && to != "" {
		fmt.Fprintf(a.info(), "%s runs %s now.\n", tile, to)
	}
	return nil
}

// importUpdate installs the newest version seen, or --to's: a version the
// import ran before rolls back and holds there. It asks first, naming both
// versions, and sends what main ran when it asked (expect).
func importUpdate(a imArgs) error {
	tile, err := a.tile(a.pos)
	if err != nil {
		return err
	}
	it, b, err := imGet(tile)
	if err != nil {
		return err
	}
	if err := it.manages("update it", false); err != nil {
		return err
	}
	tile = firstOf(it.Tile, tile)
	cur := it.Import.Current
	info := a.info()
	to, label, back := "", "", false
	if want := a.vals["--to"]; want == "" {
		if it.Next == nil {
			fmt.Fprintf(info, "%s is up to date: it runs %s, and no newer version was seen. bx import check %s asks the repository now.\n", tile, firstOf(cur.label(), "its version"), tile)
			return imUnchanged(a, b)
		}
		to, label = it.Next.Commit, imVer(it.Next.Commit, it.Next.Tag)
	} else {
		switch v, ok := imMatch(want, imKnown(it)); {
		case imIs(want, cur.Commit, cur.Tag):
			fmt.Fprintf(info, "%s already runs %s.\n", tile, cur.label())
			return imUnchanged(a, b)
		case ok: // a version seen: named by its full commit, as shown
			to, label = firstOf(v.Commit, want), imVer(v.Commit, v.Tag)
		default:
			to, label, back = want, imVer(want, ""), true
		}
	}
	q := fmt.Sprintf("Update %s from %s to %s?", tile, firstOf(cur.label(), "its version"), label)
	if back {
		q = fmt.Sprintf("Roll %s back to %s and hold updates there?", tile, label)
	}
	if a.dryRun {
		fmt.Fprintln(info, strings.TrimSuffix(q, "?")+".")
		return imDry(a, b)
	}
	if err := imConfirm(a, q); err != nil {
		return err
	}
	body := map[string]any{"tile": tile, "to": to}
	if cur.Commit != "" {
		body["expect"] = cur.Commit // 409 moved if main moved since the question
	}
	b, err = imCall("POST", "/api/xbin/imports/update", body, imOldMsg)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
	}
	var ans imActAnswer
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	e, err := imAwait(a, tile, ans.Deploy, "The update to "+label, "main keeps running "+firstOf(cur.label(), "the version it ran")+".")
	if err != nil {
		return err
	}
	switch {
	case e == nil && ans.Deploy != 0: // --no-wait said so
	case ans.Deploy == 0:
		fmt.Fprintf(info, "xbind took the update of %s to %s: bx import status %s shows how it goes.\n", tile, label, tile)
	case back:
		fmt.Fprintf(info, "%s runs %s now. Updates are held there: bx import resume %s resumes them.\n", tile, label, tile)
	default:
		fmt.Fprintf(info, "%s runs %s now.\n", tile, label)
	}
	return nil
}

// imKnown are the versions an update installs as an update, not a roll
// back: the newest seen, every one seen, a failed one and one waiting for a
// review.
func imKnown(it imItem) []imSeen {
	var vs []imSeen
	if it.Next != nil {
		vs = append(vs, *it.Next)
	}
	if st := it.State; st != nil {
		vs = append(vs, st.Seen...)
		if f := st.Failed; f != nil {
			vs = append(vs, imSeen{Commit: f.Commit, Tag: f.Tag})
		}
		if r := st.Review; r != nil {
			vs = append(vs, imSeen{Commit: r.Commit, Tag: r.Tag})
		}
	}
	return vs
}

func imMatch(want string, vs []imSeen) (imSeen, bool) {
	for _, v := range vs {
		if imIs(want, v.Commit, v.Tag) {
			return v, true
		}
	}
	return imSeen{}, false
}

// imIs: want names the version commit (tag): its tag, or 7 or more of its
// hex digits.
func imIs(want, commit, tag string) bool {
	if commit == "" && tag == "" {
		return false
	}
	if tag != "" && want == tag {
		return true
	}
	w := strings.ToLower(want)
	return len(w) >= 7 && strings.Trim(w, "0123456789abcdef") == "" && strings.HasPrefix(strings.ToLower(commit), w)
}

// importHold holds updates at the version main runs, or resumes them.
func importHold(a imArgs, hold bool) error {
	tile, err := a.tile(a.pos)
	if err != nil {
		return err
	}
	it, b, err := imGet(tile)
	if err != nil {
		return err
	}
	act := map[bool]string{true: "hold its updates", false: "resume its updates"}[hold]
	if err := it.manages(act, true); err != nil {
		return err
	}
	tile, info := firstOf(it.Tile, tile), a.info()
	cur := firstOf(it.Import.Current.label(), "the version it runs")
	switch {
	case hold && it.Import.Hold != nil:
		fmt.Fprintf(info, "Updates of %s are already held. bx import resume %s resumes them.\n", tile, tile)
		return imUnchanged(a, b)
	case !hold && it.Import.Hold == nil:
		fmt.Fprintf(info, "Updates of %s aren't held.\n", tile)
		return imUnchanged(a, b)
	}
	q := fmt.Sprintf("Hold updates of %s at %s?", tile, cur)
	if !hold {
		q = fmt.Sprintf("Resume updates of %s?", tile)
	}
	if a.dryRun {
		fmt.Fprintln(info, strings.TrimSuffix(q, "?")+".")
		return imDry(a, b)
	}
	if err := imConfirm(a, q); err != nil {
		return err
	}
	b, err = imCall("POST", "/api/xbin/imports/settings", map[string]any{"tile": tile, "hold": hold}, imOldMsg)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
	}
	var ans imActAnswer
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	if hold {
		fmt.Fprintf(info, "Updates of %s are held at %s. bx import resume %s resumes them.\n", tile, cur, tile)
		return nil
	}
	fmt.Fprintf(info, "Updates of %s go on.\n", tile)
	for _, l := range imStateLines(ans.item()) {
		fmt.Fprintln(info, "  "+l)
	}
	return imInstalled(a, tile, ans.Deploy, ans.item())
}

// importSet changes what an import follows and how its updates install. A
// policy goes whole: the value not given is the tile's own, as it is.
func importSet(a imArgs) error {
	tile, err := a.tile(a.pos)
	if err != nil {
		return err
	}
	f, p := a.follow(), a.policy()
	if f == nil && p == nil && a.mode != "default" {
		return usageError(a.cmd(), "name what to change: --follow, --notify, --auto, --default or --wait")
	}
	if a.mode == "default" && p != nil {
		return usageError(a.cmd(), "--default puts both the mode and the wait back to the workspace's: give it alone")
	}
	it, b, err := imGet(tile)
	if err != nil {
		return err
	}
	if err := it.manages("change its settings", true); err != nil {
		return err
	}
	tile, info := firstOf(it.Tile, tile), a.info()
	own := it.Import.Policy
	body := map[string]any{"tile": tile}
	var lines []string
	if f != nil && *f != it.Import.Follow {
		body["follow"] = f
		lines = append(lines, fmt.Sprintf("Follows: %s (was: %s).", imFollowWords(*f), imFollowWords(it.Import.Follow)))
	}
	if p != nil || a.mode == "default" {
		next := imPolicy{Mode: own.Mode, Wait: own.Wait}
		if a.mode == "default" {
			next = imPolicy{}
		}
		if m, ok := p["mode"]; ok {
			next.Mode = m
		}
		if w, ok := p["wait"]; ok {
			next.Wait = w
		}
		if next.Mode != own.Mode || next.Wait != own.Wait {
			body["policy"] = map[string]string{"mode": next.Mode, "wait": next.Wait}
			lines = append(lines, fmt.Sprintf("Updates: %s (was: %s).", imOwnPolicyWords(next), imOwnPolicyWords(own)))
		}
	}
	if len(lines) == 0 {
		fmt.Fprintf(info, "%s already has these settings.\n", tile)
		return imUnchanged(a, b)
	}
	for _, l := range lines {
		fmt.Fprintln(info, l)
	}
	if a.dryRun {
		return imDry(a, b)
	}
	if err := imConfirm(a, fmt.Sprintf("Change how %s updates?", tile)); err != nil {
		return err
	}
	b, err = imCall("POST", "/api/xbin/imports/settings", body, imOldMsg)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
	}
	var ans imActAnswer
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	now := ans.item()
	if e := now.Effective; e != nil {
		fmt.Fprintf(info, "%s: updates %s. It follows %s.\n", tile, imPolicyWords(e.Mode, e.Wait), imFollowWords(firstFollow(now.Import.Follow, it.Import.Follow)))
	}
	return imInstalled(a, tile, ans.Deploy, now)
}

func firstFollow(a, b imFollow) imFollow {
	if a.Kind != "" {
		return a
	}
	return b
}

// importDetach stops following: the tile keeps the version it runs.
func importDetach(a imArgs) error {
	tile, err := a.tile(a.pos)
	if err != nil {
		return err
	}
	it, b, err := imGet(tile)
	if err != nil {
		return err
	}
	if err := it.manages("stop following its repository", true); err != nil {
		return err
	}
	tile, info := firstOf(it.Tile, tile), a.info()
	ver, spec := firstOf(it.Import.Current.label(), "the version it runs"), upClean(it.Import.Spec)
	fmt.Fprintf(info, "%s keeps running %s and stops updating. It becomes a tile you edit here. To follow the repository again later: bx import attach %s %s.\n", tile, ver, spec, tile)
	if a.dryRun {
		return imDry(a, b)
	}
	if err := imConfirm(a, fmt.Sprintf("Stop following %s?", spec)); err != nil {
		return err
	}
	b, err = imCall("POST", "/api/xbin/imports/detach", map[string]any{"tile": tile}, imOldMsg)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
	}
	fmt.Fprintf(info, "%s no longer follows %s. main keeps running %s: bx live-reload resume %s makes it an ordinary tile again.\n", tile, spec, ver, tile)
	return nil
}

// importAttach makes an existing tile follow a repository: the dry run says
// what main will run instead, the act names the commit it reported.
func importAttach(a imArgs) error {
	if len(a.pos) == 0 {
		return usageError(a.cmd(), "name the repository the tile should follow")
	}
	src, err := a.source(a.pos[0])
	if err != nil {
		return err
	}
	tile, err := a.tile(a.pos[1:])
	if err != nil {
		return err
	}
	body := map[string]any{"tile": tile, "source": src}
	if f := a.follow(); f != nil {
		body["follow"] = f
	}
	if p := a.policy(); p != nil {
		body["policy"] = p
	}
	dry := map[string]any{"dryRun": true}
	for k, v := range body {
		dry[k] = v
	}
	b, err := imCall("POST", "/api/xbin/imports/attach", dry, imOldAttachMsg)
	if err != nil {
		return err
	}
	var d struct {
		Source     imRecord      `json:"source"`
		Version    imVersion     `json:"version"`
		Same       *bool         `json:"same"`
		Changed    *int          `json:"changed"`
		Checkpoint string        `json:"checkpoint"`
		Impact     *deployImpact `json:"impact"`
		Seq        *int64        `json:"seq"`  // the record's, sent back with the act (a protected primary requires it)
		Note       string        `json:"note"` // why same is null: a tile without deployments has no checkpoint to compare
		MovedFrom  string        `json:"movedFrom"`
	}
	if err := decodeAnswer(b, &d); err != nil {
		return err
	}
	spec, info := firstOf(upClean(d.Source.Spec), src), a.info()
	d.Source.Current = d.Version
	fmt.Fprintf(info, "%s follows %s\n", tile, spec)
	imSourceRows(info, d.Source)
	if d.MovedFrom != "" { // what was typed redirects: it follows where the repository is
		imRow(info, "", upClean(d.MovedFrom)+" answers at "+spec+" now.")
	}
	fmt.Fprintln(info, "main runs the repository's code from now on, and updates with it.")
	switch {
	case d.Same != nil && *d.Same:
		fmt.Fprintln(info, "The repository's version is identical to what main runs now.")
	case d.Changed != nil && dcCheckpointRe.MatchString(d.Checkpoint):
		fmt.Fprintf(info, "%s from what main runs now: bx deployment diff %s main %s shows how.\n", imDiffer(*d.Changed), tile, d.Checkpoint)
	case d.Changed != nil:
		fmt.Fprintf(info, "%s from what main runs now.\n", imDiffer(*d.Changed))
	case d.Note != "":
		fmt.Fprintln(info, upClean(d.Note))
	default:
		fmt.Fprintln(info, "bx can't tell how the repository's version differs from what main runs now.")
	}
	if imp := d.Impact; imp != nil {
		if imp.PausesLiveReload {
			fmt.Fprintln(info, "Live reload leaves main.")
		}
		if imp.Partition != "" {
			fmt.Fprintf(info, "The repository's version asks for another partition mode: %s.\n", upClean(imp.Partition))
		}
	}
	fmt.Fprintln(info, "Your files here stay as they are. You change main by getting changes into the repository.")
	if a.dryRun {
		return imDry(a, b)
	}
	if err := imConfirm(a, fmt.Sprintf("Make %s follow %s?", tile, spec)); err != nil {
		return err
	}
	// The act installs the commit the dry run showed, or nothing: its full id
	// is what binds the two (the checkpoint's short id is sent as before, and
	// is no more than a second look).
	if c := strings.ToLower(d.Version.Commit); len(c) == 40 && strings.Trim(c, "0123456789abcdef") == "" {
		body["commit"] = c
	}
	if d.Checkpoint != "" {
		body["expect"] = d.Checkpoint
	}
	if d.Seq != nil {
		body["seq"] = *d.Seq // and the record it was judged against
	}
	b, err = imCall("POST", "/api/xbin/imports/attach", body, imOldAttachMsg)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
	}
	var ans imActAnswer
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	e, err := imAwait(a, tile, ans.Deploy, "Following "+spec, tile+" stays as it was: main keeps running its code, and it doesn't follow the repository.")
	if err != nil {
		return err
	}
	if e == nil && ans.Deploy != 0 {
		return nil // --no-wait said so
	}
	fmt.Fprintf(info, "%s follows %s: main runs %s.\n", tile, spec, firstOf(ans.item().Import.Current.label(), d.Version.label()))
	fmt.Fprintln(info, "Your files here aren't linked to the repository's history yet. To link them, in the tile's terminal:")
	fmt.Fprintln(info, "  git fetch xbin-deploy && git merge --allow-unrelated-histories import/main")
	return nil
}

func imDiffer(n int) string {
	if n == 1 {
		return "1 file differs"
	}
	return fmt.Sprintf("%d files differ", n)
}
