// files_give.go — subagent_spawn's `files` (D358): which of its session
// files a run gives the subagent it starts (files_grant.go is what a grant
// means afterwards).
//
//	files: [{"path": "docs/", "mode": "ro"}, {"path": "out/", "mode": "rw"},
//	        {"path": "notes.md", "mode": "copy"}]
//
// A path is a session key — a file, or a folder (everything under it) —
// never a host or sandbox path: normReplPath's shape, no leading slash, no
// "..", and not the whole store. It resolves in the GIVER's view, so a
// subagent passes on only what it sees, and never more than it has: a path
// it was given read-only can only be passed on read-only (or copied). A
// read-write path another live run holds is refused, as is a copy over the
// limits — whole, never cut; sharing read-only is the way past them.
//
// A coding agent spawned as a subagent works in the sandbox and has no
// session-file tools: files is refused there, with the way to hand it
// files (sandbox_upload).
package main

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"
)

const (
	maxGiveEntries = 32       // entries in one files argument
	maxCopyFiles   = 48       // files one spawn copies (a run holds maxReplFiles)
	maxCopyBinary  = 64 << 20 // attachment bytes one spawn copies (objects are duplicated)
)

// filesSpawnProp is the argument's schema: one list, one shape.
func filesSpawnProp() map[string]any {
	return map[string]any{
		"type": "array",
		"description": "your session files to give it — it sees none of yours otherwise. Each {path, mode}: path a file or folder ('docs/', 'report.md'); " +
			`mode "ro": it reads them (now and as they change); "rw": it can also write there and you see its writes at once — give it a folder for its output, e.g. out/; ` +
			`"copy": its own snapshot to change freely (you won't see its changes). Nothing else of yours is visible to it.`,
		"items": map[string]any{
			"type":     "object",
			"required": []string{"path", "mode"},
			"properties": map[string]any{
				"path": strProp("a session file or folder, e.g. 'docs/', 'out/', 'notes.md'"),
				"mode": map[string]any{"type": "string", "enum": []string{grantRO, grantRW, grantCopy}},
			},
		},
	}
}

// giveEntry is one entry, normalized.
type giveEntry struct {
	path, mode string
	dir        bool // given with a trailing /
}

const modeWords = `mode is "ro" (it reads them), "rw" (it also writes there; you see it at once) or "copy" (its own snapshot)`

// parseGive reads the files argument: a list of {path, mode} — or, as
// models also write it, a bare path (read-only) or {path: mode}.
func parseGive(v any, sbx bool) ([]giveEntry, error) {
	var raw [][2]string
	switch t := v.(type) {
	case nil:
		return nil, nil
	case []any:
		for _, it := range t {
			switch e := it.(type) {
			case string:
				raw = append(raw, [2]string{e, grantRO})
			case map[string]any:
				p, _ := e["path"].(string)
				m, _ := e["mode"].(string)
				if p == "" {
					return nil, fmt.Errorf(`files: each entry is {"path": "docs/", "mode": "ro"} — one has no path`)
				}
				raw = append(raw, [2]string{p, orStr(m, grantRO)})
			default:
				return nil, fmt.Errorf(`files: each entry is {"path": "docs/", "mode": "ro"}`)
			}
		}
	case map[string]any:
		for p, m := range t {
			s, _ := m.(string)
			raw = append(raw, [2]string{p, s})
		}
		sort.Slice(raw, func(i, j int) bool { return raw[i][0] < raw[j][0] })
	case string:
		if strings.TrimSpace(t) == "" {
			return nil, nil
		}
		raw = append(raw, [2]string{t, grantRO})
	default:
		return nil, fmt.Errorf(`files is a list: [{"path": "docs/", "mode": "ro"}, {"path": "out/", "mode": "rw"}]`)
	}
	if len(raw) > maxGiveEntries {
		return nil, fmt.Errorf("files: at most %d entries — give folders rather than every file", maxGiveEntries)
	}
	var out []giveEntry
	seen := map[string]bool{}
	for _, r := range raw {
		e, err := giveOne(r[0], strings.ToLower(strings.TrimSpace(r[1])), sbx)
		if err != nil {
			return nil, err
		}
		if seen[e.path] {
			return nil, fmt.Errorf("files: %s is named twice — once, with one mode", e.path)
		}
		seen[e.path] = true
		out = append(out, e)
	}
	for _, a := range out {
		for _, b := range out {
			if a.path != b.path && (a.mode == grantCopy || b.mode == grantCopy) && keyCovers(a.path, b.path) {
				return nil, fmt.Errorf("files: %s is inside %s — a copy and another entry can't cover the same files; name it once", b.path, a.path)
			}
		}
	}
	return out, nil
}

// giveOne normalizes one entry's path and mode.
func giveOne(p, mode string, sbx bool) (giveEntry, error) {
	switch mode {
	case grantRO, grantRW, grantCopy:
	case "r", "read", "readonly", "read-only":
		mode = grantRO
	case "w", "write", "readwrite", "read-write":
		mode = grantRW
	default:
		return giveEntry{}, fmt.Errorf("files: %s has mode %q — %s", p, mode, modeWords)
	}
	s := strings.TrimSpace(p)
	s = strings.TrimPrefix(s, "session:")
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~") || strings.HasPrefix(s, "sandbox:") {
		if sbx {
			return giveEntry{}, fmt.Errorf("files: %q is a sandbox path — files gives session files (file_list shows yours); the subagent works in your sandbox already", p)
		}
		return giveEntry{}, fmt.Errorf("files: %q — a session file's path has no leading / (e.g. 'docs/', 'out/report.md'; file_list shows yours)", p)
	}
	for strings.HasPrefix(s, "./") {
		s = s[2:]
	}
	e := giveEntry{mode: mode, dir: strings.HasSuffix(s, "/")}
	s = strings.TrimRight(s, "/")
	if s == "" || s == "." || s == "*" {
		return giveEntry{}, fmt.Errorf("files: name the files or folders to give ('docs/', 'out/') — not all of your session files at once (file_list shows yours)")
	}
	k, err := normReplPath(s)
	if err != nil {
		return giveEntry{}, fmt.Errorf("files: bad path %q — a session file or folder, like 'docs/' or 'out/report.md': letters, digits, . _ - /, no '..'", p)
	}
	e.path = k
	return e, nil
}

// filePlan is what a spawn gives, worked out before its transaction: the
// grant rows, and the copies with their objects already stored.
type filePlan struct {
	giver  int64
	grants []fileGrant
	copies []copyItem
	blobs  []string // objects stored for binary copies: dropped if the spawn fails
}

type copyItem struct {
	f    *ReplFile // the giver's file: content (text) or metadata (binary)
	blob string    // the copy's own object (binary)
}

// planFiles resolves entries in giver's view. after: the new subagent's
// dependencies, which finish before it starts (a path they hold isn't
// refused).
func (ag *Agent) planFiles(ctx context.Context, giver int64, entries []giveEntry, after []*Run) (*filePlan, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	db := ag.db
	giver = db.filesRun(giver) // a fork gives what it works on: its source's (fork_read.go)
	gs := db.fileGrants(giver)
	ms := mountsOf(gs)
	view, err := db.replFiles(giver)
	if err != nil {
		return nil, err
	}
	skip := map[int64]bool{}
	for _, r := range after {
		skip[r.ID] = true
	}
	plan := &filePlan{giver: giver}
	named := map[string]bool{}
	for _, e := range entries {
		named[e.path] = true
	}
	var copyN, textB, binB int
	for _, e := range entries {
		var under []*ReplFile
		for _, f := range view {
			if keyCovers(e.path, f.Path) {
				under = append(under, f)
			}
		}
		dir := e.dir || len(under) > 1 || (len(under) == 1 && under[0].Path != e.path)
		g := fileGrant{Path: e.path, Mode: e.mode, Owner: giver, Dir: dir}
		if len(under) == 0 && e.mode != grantRW {
			return nil, fmt.Errorf("files: you have no file or folder %s (file_list shows yours)%s", g.shown(), missWords(gs))
		}
		if e.mode == grantCopy {
			for _, f := range under {
				copyN++
				full, err := db.replFile(giver, f.Path)
				if err != nil {
					return nil, err
				}
				it := copyItem{f: full}
				if full.Binary {
					binB += full.Bytes
				} else {
					textB += full.Bytes
				}
				if copyN > maxCopyFiles || textB > maxReplTotalBytes || binB > maxCopyBinary {
					plan.drop(ag)
					return nil, fmt.Errorf("files: copying %s is over what one spawn copies (%d files, %d KiB of text, %d MiB of attachments) — "+
						`share it read-only instead ({"path": %q, "mode": "ro"}): nothing is copied, and it reads the same`,
						g.shown(), maxCopyFiles, maxReplTotalBytes>>10, maxCopyBinary>>20, g.shown())
				}
				if full.Binary {
					data, err := ag.readBlob(ctx, full.Blob)
					if err != nil {
						plan.drop(ag)
						return nil, fmt.Errorf("files: reading %s to copy it failed: %v", full.Path, err)
					}
					it.blob = newBlobPath(giver)
					if err := ag.blobs.Put(ctx, it.blob, data, full.Mime); err != nil {
						plan.drop(ag)
						return nil, fmt.Errorf("files: copying %s failed: %v", full.Path, err)
					}
					plan.blobs = append(plan.blobs, it.blob)
				}
				plan.copies = append(plan.copies, it)
			}
			g.Files = len(under)
			plan.grants = append(plan.grants, g)
			continue
		}
		// shared: the files' owner, and never more than the giver has
		if m := mountFor(ms, e.path); m != nil {
			if e.mode == grantRW && m.Mode != grantRW {
				return nil, fmt.Errorf(`files: %s is read-only for you (your parent shared %s read-only), so you can pass it on read-only ("ro") or as a "copy", not "rw"`, g.shown(), m.shown())
			}
			g.Owner = m.Owner
		}
		gl := []fileGrant{g}
		for _, m := range ms { // the giver's own grants inside it: theirs, narrowed
			if m.Path != e.path && keyCovers(e.path, m.Path) && !named[m.Path] {
				d := m
				if e.mode == grantRO {
					d.Mode = grantRO
				}
				gl = append(gl, d)
			}
		}
		for _, x := range gl {
			if x.Mode != grantRW {
				continue
			}
			if h, hp := db.holder(x.Owner, x.Path, giver, true, skip); h != 0 {
				return nil, fmt.Errorf("files: %s overlaps %s, which subagent #%d was given read-write and is still working — "+
					"two runs never write the same files at once; give this one a folder of its own (say %s), or start it after:[%d]",
					x.shown(), hp, h, path.Join(x.Path, "part-2")+"/", h)
			}
		}
		plan.grants = append(plan.grants, gl...)
	}
	return plan, nil
}

// drop deletes the objects a plan stored, when its spawn didn't happen.
func (p *filePlan) drop(ag *Agent) {
	if p != nil && len(p.blobs) > 0 {
		ag.dropBlobs(p.blobs)
		p.blobs = nil
	}
}

// apply writes the plan for the new subagent child, in the spawn's
// transaction: its grants, and its copies as its own files.
func (p *filePlan) apply(t *DB, child int64) error {
	if p == nil {
		return nil
	}
	for _, g := range p.grants {
		if _, err := t.q.Exec(`INSERT INTO file_grants (run_id, path, mode, owner, dir, files) VALUES (?, ?, ?, ?, ?, ?)`,
			child, g.Path, g.Mode, g.Owner, g.Dir, g.Files); err != nil {
			return err
		}
	}
	for _, c := range p.copies {
		src := &fileSource{Kind: "parent", Path: c.f.Path, Run: p.giver, W: c.f.W, H: c.f.H}
		var err error
		if c.f.Binary {
			_, err = t.replPutBinaryAt(child, c.f.Path, c.f.Mime, c.f.Bytes, c.blob, c.f.SHA256, src)
		} else {
			var f *ReplFile
			if f, err = t.replPutFileAt(child, c.f.Path, c.f.Content, 0, src); err == nil && c.f.Mime != "" {
				_, err = t.q.Exec(`UPDATE repl_files SET mime=? WHERE run_id=? AND path=?`, c.f.Mime, child, f.Path)
			}
		}
		if err != nil {
			return fmt.Errorf("files: copying %s: %v", c.f.Path, err)
		}
	}
	return nil
}

// words: what the subagent was given, for its task and the spawn's answer.
func (p *filePlan) words(child bool) string {
	if p == nil || len(p.grants) == 0 {
		return ""
	}
	var ro, rw, cp []string
	n := 0
	for _, g := range p.grants {
		switch g.Mode {
		case grantRO:
			ro = append(ro, g.shown())
		case grantRW:
			rw = append(rw, g.shown())
		case grantCopy:
			cp = append(cp, g.shown())
			n += g.Files
		}
	}
	var parts []string
	if child {
		if len(ro) > 0 {
			parts = append(parts, "read-only, your parent's: "+strings.Join(ro, ", "))
		}
		if len(rw) > 0 {
			parts = append(parts, "read-write, your parent's — what you write there they see at once: "+strings.Join(rw, ", "))
		}
		if len(cp) > 0 {
			parts = append(parts, fmt.Sprintf("copied into your own files (%d) — yours to change, your parent won't see it: %s", n, strings.Join(cp, ", ")))
		}
		return "\n\n[session files your parent gave you — " + strings.Join(parts, "; ") +
			". Everything else you write is your own, and your parent doesn't see it.]"
	}
	if len(ro) > 0 {
		parts = append(parts, strings.Join(ro, ", ")+" read-only")
	}
	if len(rw) > 0 {
		parts = append(parts, strings.Join(rw, ", ")+" read-write")
	}
	if len(cp) > 0 {
		parts = append(parts, fmt.Sprintf("%d file(s) copied (%s)", n, strings.Join(cp, ", ")))
	}
	return "it was given " + strings.Join(parts, "; ")
}

// givesFiles: the agent has session files, so its spawn takes files. Not
// the workspace agent, xbin Agent's tile mode or an analysis, which share
// this engine: what they are offered stays as it was.
func givesFiles(cfg Config) bool {
	return classOf(cfg).has(tsFiles) && cfg.feature("files") && !wsMode() && !tileMode() && !analystMode()
}
