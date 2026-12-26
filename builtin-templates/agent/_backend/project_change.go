// project_change.go — what a task changed (API-projects.md §A task's
// change): its files against where its branch left the default branch —
// what it committed, what it has not, and files git doesn't know yet — and
// one file's patch. Read in the task's checkouts, in its sandbox, by git;
// nothing is written there. The counts are kept on the task
// (project_tasks.change) each time they are known — after a turn's refs
// check, and here — so a list says "+120 −31" without waking a sandbox.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// Bounds: the files listed per repo (the counts are of all of them), the
// untracked ones among them, a patch, and what git may take.
const (
	changeFiles     = 500
	changeUntracked = 100
	changeOutput    = 512 << 10
	changePatch     = 96 << 10
	changeTimeout   = 30 * time.Second
)

func init() {
	routeTables = append(routeTables, func() []routeDef {
		return []routeDef{
			{"GET /runs/{id}/task/changes", needViewer, handleTaskChanges},
			{"GET /runs/{id}/task/changes/{slug}", needViewer, handleTaskChange},
		}
	})
}

// TaskChange is what a task changed, in numbers (TaskView.change).
type TaskChange struct {
	Files int `json:"files"`
	Add   int `json:"add"`
	Del   int `json:"del"`
}

// changedFile is one file of it. From: where a renamed one was. A file git
// doesn't know yet has no counts.
type changedFile struct {
	Path   string `json:"path"`
	From   string `json:"from,omitempty"`
	Status string `json:"status"` // added | modified | deleted | renamed
	Add    int    `json:"add"`
	Del    int    `json:"del"`
	Binary bool   `json:"binary,omitempty"`
}

// repoChange is a repo's part of it.
type repoChange struct {
	Slug   string        `json:"slug"`
	Repo   string        `json:"repo"`
	Base   string        `json:"base"`   // the default branch it is measured against
	Branch string        `json:"branch"` // what is checked out ("" detached)
	Files  []changedFile `json:"files"`
	More   bool          `json:"more,omitempty"` // more files than are listed
	total  TaskChange
}

// changeGit is git as these reads run it: no pager, no lock taken for a
// look, none of the repository's own programs (its diff drivers, textconv, an
// fsmonitor), names as they are.
const changeGit = `g() { GIT_OPTIONAL_LOCKS=0 GIT_PAGER=cat GIT_TERMINAL_PROMPT=0 git --literal-pathspecs -c core.fsmonitor=false -c core.quotePath=false -c diff.external= "$@"; }
base() { g merge-base "origin/$1" HEAD 2>/dev/null || g rev-parse -q --verify "HEAD^{commit}"; }
`

// changeScript prints, per checkout C_i (DEF_i its default branch), four
// records: B (the branch), S (--name-status -z), N (--numstat -z), U
// (untracked names -z). A record starts with \002, its NULs are \001: what a
// sandbox prints comes back as text.
const changeScript = changeGit + `i=0
while [ "$i" -lt "$N" ]; do
  eval "C=\${C_$i}; DEF=\${DEF_$i}"
  if cd "$C" 2>/dev/null && [ -e .git ] && b=$(base "$DEF"); then
    printf '\002B%s\001%s\001' "$i" "$(g symbolic-ref -q --short HEAD || true)"
    printf '\002S%s\001' "$i"; g diff -M --no-ext-diff --no-textconv --name-status -z "$b" -- | tr '\000' '\001'
    printf '\002N%s\001' "$i"; g diff -M --no-ext-diff --no-textconv --numstat -z "$b" -- | tr '\000' '\001'
    printf '\002U%s\001' "$i"; g ls-files -o --exclude-standard -z | tr '\000' '\001' | head -c 32768
  fi
  i=$((i+1))
done
`

// parseChange reads changeScript's answer: a part per checkout that is there.
func parseChange(out string, n int) map[int]*repoChange {
	res := map[int]*repoChange{}
	for _, rec := range strings.Split(out, "\002") {
		if len(rec) < 2 {
			continue
		}
		f := strings.Split(rec[1:], "\001")
		i, err := strconv.Atoi(f[0])
		if err != nil || i < 0 || i >= n {
			continue
		}
		f = f[1:]
		if len(f) > 0 && f[len(f)-1] == "" { // each name ends with one
			f = f[:len(f)-1]
		}
		c := res[i]
		if c == nil {
			c = &repoChange{Files: []changedFile{}}
			res[i] = c
		}
		switch rec[0] {
		case 'B':
			if len(f) > 0 {
				c.Branch = f[0]
			}
		case 'S':
			for j := 0; j+1 < len(f); j += 2 {
				cf := changedFile{Path: f[j+1], Status: changeStatus(f[j])}
				if cf.Status == "renamed" && j+2 < len(f) {
					cf.From, cf.Path = f[j+1], f[j+2]
					j++
				}
				c.Files = append(c.Files, cf)
			}
		case 'N':
			at := map[string]int{}
			for x := range c.Files {
				at[c.Files[x].Path] = x
			}
			for j := 0; j < len(f); j++ {
				t := strings.SplitN(f[j], "\t", 3)
				if len(t) != 3 {
					continue
				}
				name := t[2]
				if name == "" && j+2 < len(f) { // a rename: "add\tdel\t", then the two names
					name = f[j+2]
					j += 2
				}
				add, errA := strconv.Atoi(t[0])
				del, errD := strconv.Atoi(t[1])
				c.total.Add, c.total.Del = c.total.Add+add, c.total.Del+del
				if x, ok := at[name]; ok {
					c.Files[x].Add, c.Files[x].Del = add, del
					c.Files[x].Binary = errA != nil && errD != nil // "-\t-"
				}
			}
		case 'U':
			for _, name := range f[:min(len(f), changeUntracked)] {
				c.Files = append(c.Files, changedFile{Path: name, Status: "added"})
			}
			c.More = len(f) > changeUntracked
		}
	}
	for _, c := range res {
		c.total.Files = len(c.Files)
		if len(c.Files) > changeFiles {
			c.Files, c.More = c.Files[:changeFiles], true
		}
	}
	return res
}

func changeStatus(s string) string {
	switch s[:min(1, len(s))] {
	case "A":
		return "added"
	case "D":
		return "deleted"
	case "R":
		return "renamed"
	case "C":
		return "renamed" // a copy: it came from somewhere, as a rename did
	}
	return "modified"
}

// errChange is why a task's change can't be read now; refusal the view's word for it.
type errChange struct{ refusal, msg string }

func (e *errChange) Error() string { return e.msg }

// changeBox is where task k's checkouts are, open to a read. A sandbox that
// sleeps is woken only when start says so.
func changeBox(ctx context.Context, p *Project, k *ProjectTask, start bool) (*wsbx, []ProjectCheckout, error) {
	switch k.WS {
	case wsCleaned, wsCleaning:
		return nil, nil, &errChange{"cleaned", "this task's workspace was cleaned up"}
	}
	var cos []ProjectCheckout
	for _, c := range projAg().db.checkouts(k.ID) {
		if c.Path != "" && c.State != "removed" {
			cos = append(cos, c)
		}
	}
	if len(cos) == 0 {
		return nil, nil, nil // nothing is checked out yet: nothing changed
	}
	s, err := openWsbx(ctx, p, taskRef(p, k))
	if err != nil {
		return nil, nil, err
	}
	if s.box.State != "running" && !start {
		return nil, nil, &errChange{"asleep", "the task's sandbox is " + orStr(s.box.State, "stopped")}
	}
	return s, cos, nil
}

// readChange is k's change now, a part per repo; the counts are kept.
func readChange(ctx context.Context, p *Project, k *ProjectTask, s *wsbx, cos []ProjectCheckout) ([]*repoChange, TaskChange, error) {
	repos, err := taskReposAll(p)
	if err != nil {
		return nil, TaskChange{}, err
	}
	bySlug := map[string]ProjectRepo{}
	for _, r := range repos {
		bySlug[r.Slug] = r
	}
	env := map[string]string{"N": strconv.Itoa(len(cos))}
	for i, c := range cos {
		env[fmt.Sprintf("C_%d", i)], env[fmt.Sprintf("DEF_%d", i)] = c.Path, orStr(bySlug[c.Repo].DefaultBranch, "main")
	}
	out, cut, err := changeRun(ctx, s, changeScript, env, changeOutput)
	if err != nil {
		return nil, TaskChange{}, err
	}
	parts, sum, list := parseChange(out, len(cos)), TaskChange{}, []*repoChange{}
	for i, c := range cos {
		part := parts[i]
		if part == nil {
			continue
		}
		r := bySlug[c.Repo]
		part.Slug, part.Repo, part.Base, part.More = c.Repo, r.Repo, orStr(r.DefaultBranch, "main"), part.More || cut
		sum.Files, sum.Add, sum.Del = sum.Files+part.total.Files, sum.Add+part.total.Add, sum.Del+part.total.Del
		list = append(list, part)
	}
	if !cut {
		keepChange(p, k, sum)
	}
	return list, sum, nil
}

// changeRun runs a read-only script in s: its output, and whether it was cut.
func changeRun(ctx context.Context, s *wsbx, script string, env map[string]string, most int) (string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, changeTimeout+5*time.Second)
	defer cancel()
	res, err := s.conn.Run(ctx, s.id, sbxRunReq{Cmd: script, Env: env, TimeoutMs: int(changeTimeout.Milliseconds()), Merge: true, MaxOutput: most})
	if err != nil {
		return "", false, err
	}
	if res.TimedOut {
		return "", false, errors.New("reading the change took too long")
	}
	if res.Output == nil {
		return "", false, nil
	}
	if res.Output.Elided > 0 {
		return res.Output.Head, true, nil // whole records or lines are the reader's to keep
	}
	return res.Output.Head + res.Output.Tail, false, nil
}

// keepChange writes the counts on the task when they moved — not a change of
// the task itself (updated_ms stays) — and tells its watchers.
func keepChange(p *Project, k *ProjectTask, c TaskChange) {
	b, _ := json.Marshal(c)
	if c == (TaskChange{}) {
		b = nil
	}
	if string(b) == k.Change {
		return
	}
	_ = projAg().db.Tx(func(t *DB) error {
		if _, err := t.q.Exec(`UPDATE project_tasks SET change=? WHERE id=?`, string(b), k.ID); err != nil {
			return err
		}
		emitProject(t, p.ID, "task", k.N)
		return nil
	})
	k.Change = string(b)
}

// changeView is the counts kept on the task (nil: not known, or nothing).
func (k *ProjectTask) changeView() *TaskChange {
	if k.Change == "" {
		return nil
	}
	var c TaskChange
	if json.Unmarshal([]byte(k.Change), &c) != nil || c.Files == 0 {
		return nil
	}
	return &c
}

// noteChange (jobRefs, after a turn): the counts read while the sandbox is
// up anyway; a failure is nobody's news.
func noteChange(ctx context.Context, p *Project, k *ProjectTask, s *wsbx, cos []ProjectCheckout) {
	if _, _, err := readChange(ctx, p, k, s, cos); err != nil {
		logf("project %d task %d: reading what it changed: %v", p.ID, k.N, err)
	}
}

func writeChangeErr(w http.ResponseWriter, err error) {
	var ce *errChange
	if errors.As(err, &ce) {
		xbin.WriteJSON(w, http.StatusConflict, map[string]string{"error": ce.msg, "refusal": ce.refusal})
		return
	}
	writeProjErr(w, err)
}

// changeStart: may this caller wake the sandbox for a look, and do they ask to?
func changeStart(r *http.Request, run *Run) bool {
	if r.URL.Query().Get("start") != "1" {
		return false
	}
	a, err := agent.aclOf(rootOf(run))
	return err == nil && a.level(callerOf(r)) >= lvParticipant
}

// handleTaskChanges: GET /runs/{id}/task/changes[?start=1].
func handleTaskChanges(w http.ResponseWriter, r *http.Request) {
	p, k, ok := runTask(w, r)
	if !ok {
		return
	}
	run, err := projAg().db.getRun(k.RunID)
	if err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	s, cos, err := changeBox(r.Context(), p, k, changeStart(r, run))
	if err != nil {
		writeChangeErr(w, err)
		return
	}
	list, sum := []*repoChange{}, TaskChange{}
	if s != nil {
		if list, sum, err = readChange(r.Context(), p, k, s, cos); err != nil {
			writeChangeErr(w, err)
			return
		}
	}
	xbin.WriteJSON(w, 200, map[string]any{"repos": list, "count": sum.Files, "add": sum.Add, "del": sum.Del})
}

// patchScript prints one file's patch: P its path, F where it was before a
// rename. A file git doesn't know is shown against nothing.
const patchScript = changeGit + `cd "$C" && b=$(base "$DEF") || exit 3
if [ -n "$(g ls-files -o --exclude-standard -- "$P")" ]; then
  g diff --no-index --no-ext-diff --no-textconv -- /dev/null "$P" || true
elif [ -n "$F" ]; then g diff -M --no-ext-diff --no-textconv "$b" -- "$F" "$P"
else g diff -M --no-ext-diff --no-textconv "$b" -- "$P"; fi
`

// changePathOK: a name of a file inside the checkout, as git says it.
func changePathOK(p string) bool {
	return p != "" && len(p) <= 4096 && !strings.ContainsAny(p, "\x00\x01\x02") && !path.IsAbs(p) && p != ".." && !strings.HasPrefix(path.Clean(p), "../")
}

// handleTaskChange: GET /runs/{id}/task/changes/{slug}?path=&from= — one
// file's patch, cut at a hunk's end past changePatch.
func handleTaskChange(w http.ResponseWriter, r *http.Request) {
	p, k, ok := runTask(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	name, from := q.Get("path"), q.Get("from")
	if !changePathOK(name) || (from != "" && !changePathOK(from)) {
		xbin.WriteError(w, 400, "path: a file of the change")
		return
	}
	s, cos, err := changeBox(r.Context(), p, k, false)
	if err != nil {
		writeChangeErr(w, err)
		return
	}
	for _, c := range cos {
		if c.Repo != r.PathValue("slug") {
			continue
		}
		repo, _ := projAg().db.projectRepo(p.ID, c.Repo)
		out, cut, err := changeRun(r.Context(), s, patchScript, map[string]string{"C": c.Path, "DEF": orStr(repo.DefaultBranch, "main"), "P": name, "F": from}, changePatch+8<<10)
		if err != nil {
			writeChangeErr(w, err)
			return
		}
		patch, cut2 := clipPatch(out, changePatch)
		binary := !strings.Contains(patch, "\n@@ ") && strings.Contains(patch, "\nBinary files ")
		if binary {
			patch = ""
		}
		xbin.WriteJSON(w, 200, map[string]any{"path": name, "patch": projRedact(patch), "truncated": cut || cut2, "binary": binary})
		return
	}
	xbin.WriteError(w, 404, "no checkout of that repo in this task")
}

// clipPatch is patch cut to most bytes, where a hunk ends if it can, else a line.
func clipPatch(patch string, most int) (string, bool) {
	if len(patch) <= most {
		return patch, false
	}
	head := patch[:most]
	if i := strings.LastIndex(head, "\n@@ "); i > strings.Index(head, "\n@@ ") {
		return head[:i+1], true
	}
	return head[:strings.LastIndex(head, "\n")+1], true
}
