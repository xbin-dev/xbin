package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
)

// toolSides are where the tool tests run: a fake sandbox manager, and this
// machine in tile mode (D342).
var toolSides = []string{"manager", "local"}

// useLocalTools puts the process in tile mode with the local tools on a
// temporary tile: <tmp>/work is the working directory, <tmp>/home is $HOME
// (as a fake sandbox has them), <tmp>/state the session's state directory.
// The cleanup stops what is left running and leaves tile mode.
func useLocalTools(t *testing.T) (wd, home, state string) {
	t.Helper()
	dir := t.TempDir()
	wd, home, state = filepath.Join(dir, "work"), filepath.Join(dir, "home"), filepath.Join(dir, "state")
	for _, d := range []string{wd, home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/sh")
	prev := tileModeOn.Load()
	tileModeOn.Store(true)
	resetLocalTools()
	if err := localToolsSetup(wd, state); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		localToolsShutdown(time.Second)
		resetLocalTools()
		tileModeOn.Store(prev)
	})
	return wd, home, state
}

// resetLocalTools forgets the process's local environment (as a new
// process of the session would start without it).
func resetLocalTools() {
	localTools.mu.Lock()
	localTools.env = nil
	localTools.mu.Unlock()
}

// sideRun is sbxRun on a side: a coding conversation bound to a sandbox of
// a fake manager, or — local — one in tile mode, whose tools work on a
// temporary tile. box carries the working directory and the home either way.
func sideRun(t *testing.T, ag *Agent, side, name, egress string) (*Run, Config, *sbxSandbox) {
	t.Helper()
	if side == "manager" {
		bindSbx(t, "apps/cs")
		return sbxRun(t, ag, name, egress)
	}
	wd, home, _ := useLocalTools(t)
	cfg := defaultConfig()
	cfg.Class = "coding"
	cfg.Features = map[string]bool{"streaming": false}
	r, err := ag.startRunOpts(runOpts{Title: "t", Cfg: cfg, Hold: true})
	if err != nil {
		t.Fatal(err)
	}
	return r, cfg, &sbxSandbox{ID: localRef, Name: name, Workdir: wd, Home: home}
}

// jobExecEnded: job's command has ended in its sandbox — asked of the
// sandbox itself, the job table left as it is (what the tools then find
// out for themselves).
func jobExecEnded(t *testing.T, ag *Agent, r *Run, cfg Config, job int) bool {
	t.Helper()
	if j, err := ag.db.job(rootOf(r), job); err != nil || j.Exec == "" {
		return false
	} else if j.Ref == localRef {
		e, err := localEnvNow()
		if err != nil {
			return false
		}
		x, _ := e.lookup(j.Exec)
		return x != nil && x.view().State != "running"
	}
	j, use, _, err := ag.jobUse(context.Background(), r, cfg, map[string]any{"job": job})
	if err != nil || use == nil || j.Exec == "" {
		return false
	}
	ex, err := use.env().ExecGet(context.Background(), use.ID, j.Exec)
	return err == nil && ex.State != "running"
}

// forSides runs f once per side, each a subtest with an agent of its own.
func forSides(t *testing.T, f func(t *testing.T, side string)) {
	for _, side := range toolSides {
		t.Run(side, func(t *testing.T) { f(t, side) })
	}
}

// localExecOf is the running local exec a job's command is.
func localExecOf(t *testing.T, ag *Agent, root int64, job int) *localExec {
	t.Helper()
	j, err := ag.db.job(root, job)
	if err != nil {
		t.Fatal(err)
	}
	e, err := localEnvNow()
	if err != nil {
		t.Fatal(err)
	}
	x, _ := e.lookup(j.Exec)
	if x == nil {
		t.Fatalf("job %d: no local exec %q", job, j.Exec)
	}
	return x
}

// groupGone: no process of group pgid lives. One that is dead and not yet
// collected is gone: whoever adopted it (the user's systemd, which reads
// every mount anew as any test makes one) took more than five seconds to.
func groupGone(pgid int) bool {
	if errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH) {
		return true
	}
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, f := range stats {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		// pid (name) state ppid pgrp …: a name may hold anything
		rest := strings.Fields(string(raw[bytes.LastIndexByte(raw, ')')+1:]))
		if len(rest) > 2 && rest[2] == strconv.Itoa(pgid) && rest[0] != "Z" && rest[0] != "X" {
			return false
		}
	}
	return len(stats) > 0 // (no /proc: only the kernel's word counts)
}

// A dead process nobody has collected yet leaves its group gone; a living
// one doesn't.
func TestGroupGoneCountsTheLiving(t *testing.T) {
	c := exec.Command("sleep", "300")
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	if groupGone(c.Process.Pid) {
		t.Error("a living process's group is gone")
	}
	_ = c.Process.Kill()
	waitFor(t, "the dead process's group to be gone", func() bool { return groupGone(c.Process.Pid) }) // (it is ours, uncollected)
	if err := syscall.Kill(-c.Process.Pid, 0); err != nil {
		t.Errorf("it was collected already, so this showed nothing: %v", err)
	}
	_ = c.Wait()
}

// Outside tile mode the local side can't be reached: no environment, no
// local use, no process — the tools need a bound sandbox as they always did.
func TestLocalToolsOnlyInTileMode(t *testing.T) {
	if tileMode() {
		t.Fatal("the tests start outside tile mode")
	}
	resetLocalTools()
	if _, err := localEnvNow(); !errors.Is(err, errNotTileMode) {
		t.Fatalf("localEnvNow outside tile mode: %v", err)
	}
	if err := localToolsSetup(t.TempDir(), ""); !errors.Is(err, errNotTileMode) {
		t.Fatalf("localToolsSetup outside tile mode: %v", err)
	}
	if _, err := localUse(withSbxCall(context.Background(), sbxCall{name: "bash"})); !errors.Is(err, errNotTileMode) {
		t.Fatalf("localUse outside tile mode: %v", err)
	}
	if n := localToolsShutdown(time.Second); n != 0 {
		t.Fatalf("shutdown with no environment: %d", n)
	}
	ag := newTestAgent(t, newTestDB(t))
	cfg := defaultConfig()
	cfg.Class = "coding"
	r, err := ag.startRunOpts(runOpts{Title: "t", Cfg: cfg, Hold: true})
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "ran")
	for _, name := range []string{"bash", "read", "ls", "jobs"} {
		_, err := tool(t, ag, r, cfg, "c-"+name, name, map[string]any{"command": "touch " + marker, "path": "/etc/hostname"})
		if name == "jobs" {
			continue // lists the table: none
		}
		if sbxRefusal(err) != "none" {
			t.Errorf("%s with no sandbox bound, outside tile mode: %v", name, err)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a command ran on this machine outside tile mode")
	}
	if localToolsOn(cfg) || localToolsPrompt(cfg) != "" {
		t.Fatal("the local tools are offered outside tile mode")
	}
	if specs := sandboxToolSpecs(cfg, 0); len(specs) != 0 {
		var names []string
		for _, s := range specs {
			names = append(names, s.Function.Name)
		}
		if strings.Contains(" "+strings.Join(names, " ")+" ", " bash ") {
			t.Fatalf("unbound, outside tile mode: %v", names)
		}
	}
	if env, _, err := jobEnv(cfg, &sbxJob{Ref: localRef}); env != nil || err != nil {
		t.Fatalf("a job's environment outside tile mode: %v %v", env, err)
	}
	localTools.mu.Lock()
	made := localTools.env != nil
	localTools.mu.Unlock()
	if made {
		t.Fatal("a local environment was made outside tile mode")
	}
}

// In tile mode the tools are the local ones, with no binding: the ones that
// need a manager are neither offered nor run, and the words say where they
// work.
func TestLocalToolsInTileMode(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	r, cfg, box := sideRun(t, ag, "local", "tile", "")
	names := specLine(cfg, 0)
	for _, n := range []string{"bash", "bash_output", "bash_kill", "jobs", "read", "write", "edit", "ls", "glob", "grep"} {
		if !strings.Contains(names, " "+n+" ") {
			t.Errorf("%s not offered in tile mode: %s", n, names)
		}
	}
	for _, n := range []string{"sandbox_create", "sandbox_upload", "sandbox_download", "sandbox_copy", "sandbox_info", "browser_check", "preview_port"} {
		if strings.Contains(names, " "+n+" ") {
			t.Errorf("%s offered in tile mode", n)
		}
		if _, err := tool(t, ag, r, cfg, "x", n, map[string]any{"name": "x", "path": "x"}); err == nil || !strings.Contains(err.Error(), "needs a sandbox manager") {
			t.Errorf("%s in tile mode: %v", n, err)
		}
	}
	for _, s := range toolSpecs(cfg, 0, nil) {
		if !localToolNames[s.Function.Name] && s.Function.Name != "yield" {
			continue
		}
		d := s.Function.Description
		if strings.Contains(d, "sandbox") || strings.Contains(d, "separate machine") || strings.Contains(d, "session file") {
			t.Errorf("%s speaks of a sandbox in tile mode: %s", s.Function.Name, d)
		}
	}
	for name, want := range map[string]string{
		"bash": "Run a shell command here, as the person whose session this is — on this tile's files, the ones people see",
		"read": "you work in this tile's directory, on the files people see",
	} {
		if d := specDesc(cfg, name); !strings.Contains(d, want) {
			t.Errorf("%s in tile mode: %q lacks %q", name, d, want)
		}
	}
	if d := specDesc(cfg, "yield"); !strings.Contains(d, "early when a job you started ends") {
		t.Errorf("yield in tile mode: %q", d)
	}
	p := sandboxPrompt(cfg)
	for _, want := range []string{"# Files and commands", box.Workdir, box.Home, "bash_kill {job}", "2000 lines or 50 KB"} {
		if !strings.Contains(p, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "# Sandbox") {
		t.Fatalf("a sandbox section in tile mode:\n%s", p)
	}
	// a fifo is no file to edit (an open would wait for a writer)
	if err := syscall.Mkfifo(filepath.Join(box.Workdir, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := tool(t, ag, r, cfg, "e", "edit", map[string]any{"path": "pipe", "old_string": "a", "new_string": "b"}); err == nil || !strings.Contains(err.Error(), "isn't a regular file") {
		t.Fatalf("editing a fifo: %v", err)
	}
	// relative paths resolve against the working directory, ~ against $HOME
	put(t, box, "../home/note.txt", "at home\n")
	if out := mustTool(t, ag, r, cfg, "r", "read", map[string]any{"path": "~/note.txt"}); out != "     1\tat home" {
		t.Fatalf("~: %q", out)
	}
	// AGENT=1, the session's environment, the agent's own variable dropped
	t.Setenv("XBIN_COMPONENT", "apps/site")
	t.Setenv(wsModeEnv, tileModeValue)
	out := mustTool(t, ag, r, cfg, "e", "bash", map[string]any{"command": "echo agent=$AGENT comp=$XBIN_COMPONENT mode=${XBIN_AGENT_MODE:-unset} term=$TERM; pwd"})
	if !strings.HasPrefix(out, "agent=1 comp=apps/site mode=unset term=dumb\n"+box.Workdir+"\n[exit 0 · ") {
		t.Fatalf("the environment: %q", out)
	}
}

func specDesc(cfg Config, name string) string {
	for _, s := range toolSpecs(cfg, 0, nil) {
		if s.Function.Name == name {
			return s.Function.Description
		}
	}
	return ""
}

// A job's command and everything it started are killed by group; nothing
// is left, nor any of the env's goroutines, after a kill or a shutdown.
func TestLocalJobsKilledWithTheirChildren(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	shortGrace(t)
	r, cfg, box := sideRun(t, ag, "local", "kids", "")
	base := runtime.NumGoroutine()
	mustTool(t, ag, r, cfg, "c1", "bash", map[string]any{"command": "sleep 300 & sleep 300 & (sleep 300; echo never) & echo started; wait", "background": true})
	waitFor(t, "it to start", func() bool {
		return strings.HasPrefix(mustTool(t, ag, r, cfg, "p1", "bash_output", map[string]any{"job": 1, "offset": 0}), "started\n")
	})
	x := localExecOf(t, ag, r.ID, 1)
	if groupGone(x.pid) {
		t.Fatal("no group")
	}
	out := mustTool(t, ag, r, cfg, "k1", "bash_kill", map[string]any{"job": 1})
	if !strings.Contains(out, "[job 1 stopped · killed by TERM]") {
		t.Fatalf("killed: %q", out)
	}
	// (dead at once — the job ends when the last of them closes its output —
	// but whoever adopted them reaps them in its own time)
	waitFor(t, "the children to be gone", func() bool { return groupGone(x.pid) })
	// a server that ignores TERM, a child holding the output open after its
	// shell exited: KILL after the grace, and the job ends
	mustTool(t, ag, r, cfg, "c2", "bash", map[string]any{"command": "trap '' TERM; : > armed; sleep 300", "background": true})
	waitFor(t, "the trap", func() bool { _, err := os.Stat(filepath.Join(box.Workdir, "armed")); return err == nil })
	mustTool(t, ag, r, cfg, "c3", "bash", map[string]any{"command": "(trap '' TERM; sleep 300) & echo left", "timeout_s": 1})
	if out := mustTool(t, ag, r, cfg, "o3", "bash_output", map[string]any{"job": 3}); !strings.Contains(out, "running") {
		t.Fatalf("a child holding the output keeps the job running: %q", out)
	}
	x2, x3 := localExecOf(t, ag, r.ID, 2), localExecOf(t, ag, r.ID, 3)
	for _, job := range []int{2, 3} {
		if out := mustTool(t, ag, r, cfg, "k", "bash_kill", map[string]any{"job": job}); !strings.Contains(out, "stopped") {
			t.Fatalf("job %d: %q", job, out)
		}
	}
	for _, x := range []*localExec{x2, x3} {
		waitFor(t, "exec "+x.id+"'s group to be gone", func() bool { return groupGone(x.pid) })
	}
	// shutdown: every running group, TERM then KILL; no goroutine of the env stays
	mustTool(t, ag, r, cfg, "c4", "bash", map[string]any{"command": "sleep 300 & sleep 300", "background": true})
	mustTool(t, ag, r, cfg, "c5", "bash", map[string]any{"command": "trap '' TERM; sleep 300 & wait", "background": true})
	x4, x5 := localExecOf(t, ag, r.ID, 4), localExecOf(t, ag, r.ID, 5)
	if n := localToolsShutdown(300 * time.Millisecond); n != 2 {
		t.Fatalf("shutdown stopped %d", n)
	}
	for _, x := range []*localExec{x4, x5} {
		if x.running() {
			t.Fatalf("exec %s is running after shutdown", x.id)
		}
		waitFor(t, "exec "+x.id+"'s group to be gone", func() bool { return groupGone(x.pid) })
	}
	if _, err := tool(t, ag, r, cfg, "c6", "bash", map[string]any{"command": "true"}); err == nil || !strings.Contains(err.Error(), "ending") {
		t.Fatalf("a command after shutdown: %v", err)
	}
	waitFor(t, "the env's goroutines to end", func() bool { return runtime.NumGoroutine() <= base })
}

// A restart (a resumed session: a new process, the same state directory)
// reports the jobs the earlier process left running as ended with it, and
// what they wrote is still readable.
func TestLocalJobsAfterARestart(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	shortGrace(t)
	r, cfg, _ := sideRun(t, ag, "local", "resume", "")
	_, _, state := func() (string, string, string) {
		e, _ := localEnvNow()
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.wd, e.home, e.state
	}()
	mustTool(t, ag, r, cfg, "c1", "bash", map[string]any{"command": "echo before the restart; sleep 300", "background": true})
	mustTool(t, ag, r, cfg, "c2", "bash", map[string]any{"command": "echo second; sleep 300", "background": true})
	waitFor(t, "its output", func() bool {
		return strings.HasPrefix(mustTool(t, ag, r, cfg, "p", "bash_output", map[string]any{"job": 1, "offset": 0}), "before the restart\n")
	})
	x := localExecOf(t, ag, r.ID, 1)
	wd, _ := func() (string, string) { e, _ := localEnvNow(); return e.dirs() }()
	// the process ends (its jobs with it), another starts on the same session
	localToolsShutdown(300 * time.Millisecond)
	resetLocalTools()
	if err := localToolsSetup(wd, state); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the job to be gone with its agent", func() bool { return groupGone(x.pid) })
	out := mustTool(t, ag, r, cfg, "o1", "bash_output", map[string]any{"job": 1, "offset": 0})
	if !strings.HasPrefix(out, "before the restart\n[ended with an earlier session of this agent") {
		t.Fatalf("after the restart: %q", out)
	}
	if j, _ := ag.db.job(r.ID, 1); j.running() {
		t.Fatalf("still running: %+v", j)
	}
	if out := mustTool(t, ag, r, cfg, "j", "jobs", nil); strings.Contains(out, "running") || !strings.Contains(out, "job 2 · ended with an earlier session") {
		t.Fatalf("jobs after the restart: %q", out)
	}
	if out := mustTool(t, ag, r, cfg, "k", "bash_kill", map[string]any{"job": 1}); !strings.Contains(out, "isn't running") {
		t.Fatalf("killing an ended job: %q", out)
	}
	// a cut-off call's answer says the command ended with the session
	if got := ag.db.lostResultText(r.ID, tc("c1", "bash", "{}")); !strings.Contains(got, "ended with the session it ran in") || strings.Contains(got, "went on") {
		t.Fatalf("the lost call's answer: %q", got)
	}
	// the sweep tileMain runs at session/load
	mustTool(t, ag, r, cfg, "c3", "bash", map[string]any{"command": "sleep 300", "background": true})
	localToolsShutdown(300 * time.Millisecond)
	resetLocalTools()
	if err := localToolsSetup(wd, state); err != nil {
		t.Fatal(err)
	}
	if n := localJobsResumed(ag.db); n != 1 {
		t.Fatalf("the sweep: %d", n)
	}
	if j, _ := ag.db.job(r.ID, 3); j.State != "lost" || j.Ended == 0 {
		t.Fatalf("swept: %+v", j)
	}
	// numbers carry on; the new process runs commands
	if out := mustTool(t, ag, r, cfg, "c4", "bash", map[string]any{"command": "echo fresh"}); !strings.HasPrefix(out, "fresh\n[exit 0 · ") || !strings.HasSuffix(out, "job 4]") {
		t.Fatalf("after the sweep: %q", out)
	}
}

// A result over 2,000 lines or 50 KiB is cut in tile mode, its whole text
// saved under the state directory; outside tile mode the 16 KiB cap stands.
func TestTileResultSpill(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 5000; i++ {
		b.WriteString("row ")
		b.WriteString(strings.Repeat("x", i%7))
		b.WriteString("\n")
	}
	long := b.String()
	if got := capToolResult(long); len(got) > maxToolResult+200 || !strings.Contains(got, "bytes elided") {
		t.Fatalf("outside tile mode: %d bytes", len(got))
	}
	_, _, state := useLocalTools(t)
	got := capToolResult(long)
	if lineCount(got) > tileResultLines+1 || len(got) > tileResultBytes+600 {
		t.Fatalf("in tile mode: %d lines, %d bytes", lineCount(got), len(got))
	}
	i := strings.LastIndex(got, "\n[showing lines 1–2000 of 5000")
	if i < 0 || !strings.HasPrefix(got, "row x\nrow xx\n") {
		t.Fatalf("the marker: %q", got[max(0, len(got)-300):])
	}
	file := filepath.Join(state, spillDir)
	if !strings.Contains(got, "the whole result is in "+file) || !strings.Contains(got, `"offset": 2001`) {
		t.Fatalf("names the file and how to read on: %q", got[i:])
	}
	ents, _ := os.ReadDir(file)
	if len(ents) != 1 {
		t.Fatalf("spill files: %d", len(ents))
	}
	if whole, _ := os.ReadFile(filepath.Join(file, ents[0].Name())); string(whole) != long {
		t.Fatal("the saved text isn't the whole result")
	}
	// the byte cap first: few, long lines
	wide := strings.Repeat(strings.Repeat("é", 300)+"\n", 200)
	got = capToolResult(wide)
	if len(got) > tileResultBytes+600 || !strings.Contains(got, "[showing lines 1–") || !strings.Contains(got, "of 200") {
		t.Fatalf("the byte cap: %d bytes, %q", len(got), got[max(0, len(got)-300):])
	}
	if short := "a\nb\n"; capToolResult(short) != short {
		t.Fatal("a short result is left alone")
	}
	// the newest spillKeep are kept
	for i := 0; i < spillKeep+5; i++ {
		capToolResult(long)
	}
	if ents, _ := os.ReadDir(file); len(ents) != spillKeep {
		t.Fatalf("kept %d spill files", len(ents))
	}
}

// A job's output on disk keeps its latest segments only.
func TestLocalSpoolSegments(t *testing.T) {
	old := spoolSeg
	spoolSeg = 1000
	t.Cleanup(func() { spoolSeg = old })
	base := filepath.Join(t.TempDir(), "x.out")
	s, err := newLocalSpool(base)
	if err != nil {
		t.Fatal(err)
	}
	var all []byte
	for i := 0; i < 47; i++ {
		chunk := []byte(strings.Repeat(string(rune('a'+i%26)), 97))
		all = append(all, chunk...)
		s.write(chunk)
	}
	s.close()
	total, closed, ringStart := s.totals()
	if total != int64(len(all)) || !closed || ringStart != 3000 {
		t.Fatalf("totals: %d %v %d", total, closed, ringStart)
	}
	if files := s.files(); len(files) != 2 || files[0] != base+".3" || files[1] != base+".4" {
		t.Fatalf("segments kept: %v", files)
	}
	if _, err := os.Stat(base); !os.IsNotExist(err) {
		t.Fatal("the oldest segment is still there")
	}
	start, end, _, _, data, err := s.read(0, 5000)
	if err != nil || start != 3000 || end != total || string(data) != string(all[3000:]) {
		t.Fatalf("read from 0: %d–%d %v", start, end, err)
	}
	start, end, _, _, data, err = s.read(3990, 20)
	if err != nil || start != 3990 || end != 4010 || string(data) != string(all[3990:4010]) {
		t.Fatalf("across a segment's end: %d–%d %q %v", start, end, data, err)
	}
	o := openOldSpool(base)
	if o == nil || o.total != total || o.first != 3 {
		t.Fatalf("as an earlier process's: %+v", o)
	}
	if st, en, d, err := o.read(4500, 100); err != nil || st != 4500 || en != 4559 || string(d) != string(all[4500:]) {
		t.Fatalf("read as an earlier process's: %d–%d %v", st, en, err)
	}
}

// A helper command (run and wait): argv or the login shell, its streams'
// head and tail, its timeout (TERM, then KILL), a caller gone kills its
// group, a missing cwd or program is refused.
func TestLocalRun(t *testing.T) {
	wd, _, _ := useLocalTools(t)
	old := localRunKillAfter
	localRunKillAfter = 300 * time.Millisecond
	t.Cleanup(func() { localRunKillAfter = old })
	e, _ := localEnvNow()
	ctx := context.Background()
	res, err := e.Run(ctx, localRef, sbxRunReq{Argv: []string{"sh", "-c", "pwd; echo err >&2; exit 4"}})
	if err != nil || res.ExitCode == nil || *res.ExitCode != 4 || res.Stdout.Head != wd+"\n" || res.Stderr.Head != "err\n" {
		t.Fatalf("argv: %+v %v", res, err)
	}
	res, err = e.Run(ctx, localRef, sbxRunReq{Cmd: "echo $0-$X", Env: map[string]string{"X": "y"}, Merge: true})
	if err != nil || res.Output == nil || !strings.HasSuffix(res.Output.Head, "-y\n") {
		t.Fatalf("cmd through the login shell: %+v %v", res, err)
	}
	res, err = e.Run(ctx, localRef, sbxRunReq{Argv: []string{"seq", "1", "100000"}, MaxOutput: 4096})
	if err != nil || res.Stdout.Elided == 0 || !strings.HasPrefix(res.Stdout.Head, "1\n2\n") || !strings.HasSuffix(res.Stdout.Tail, "100000\n") ||
		len(res.Stdout.Head) != 1024 || len(res.Stdout.Tail) != 3072 {
		t.Fatalf("head and tail: head %d, tail %d, elided %d, %v", len(res.Stdout.Head), len(res.Stdout.Tail), res.Stdout.Elided, err)
	}
	t0 := time.Now()
	res, err = e.Run(ctx, localRef, sbxRunReq{Argv: []string{"sh", "-c", "trap '' TERM; sleep 30 & wait"}, TimeoutMs: 200})
	if err != nil || !res.TimedOut || res.Signal != "KILL" || time.Since(t0) > 5*time.Second {
		t.Fatalf("a timeout: %+v %v after %s", res, err, time.Since(t0))
	}
	cctx, cancel := context.WithCancel(ctx)
	time.AfterFunc(200*time.Millisecond, cancel)
	if _, err := e.Run(cctx, localRef, sbxRunReq{Argv: []string{"sleep", "30"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("a caller gone: %v", err)
	}
	if _, err := e.Run(ctx, localRef, sbxRunReq{Argv: []string{"true"}, Cwd: filepath.Join(wd, "missing")}); sbxRefusal(err) != "invalid" || !strings.Contains(err.Error(), "missing isn't a directory") {
		t.Fatalf("a missing cwd: %v", err)
	}
	if _, err := e.Run(ctx, localRef, sbxRunReq{Argv: []string{"no-such-program-x7"}}); sbxRefusal(err) != "invalid" {
		t.Fatalf("a missing program: %v", err)
	}
	// the login shell: $SHELL, else the passwd entry's, else /bin/sh
	t.Setenv("SHELL", "relative/sh")
	if s := loginShell(); !filepath.IsAbs(s) || !executable(s) {
		t.Fatalf("the login shell without $SHELL: %q", s)
	}
}

type sessDirsKey struct{}

// One process, two sessions: each call works in its session's directory,
// keeps its job output and cut results in its session's state directory
// (localSessionDirs), and a command's output reaches the person live
// (localOutputHook) — whole characters, within its cap.
func TestLocalSessionsAndLiveOutput(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	r, cfg, _ := sideRun(t, ag, "local", "two", "")
	dirs := map[string][2]string{}
	for _, s := range []string{"a", "b"} {
		dirs[s] = [2]string{t.TempDir(), t.TempDir()}
	}
	localSessionDirs = func(ctx context.Context) (string, string) {
		s, _ := ctx.Value(sessDirsKey{}).(string)
		return dirs[s][0], dirs[s][1]
	}
	var mu sync.Mutex
	live := map[string]string{}
	localOutputHook = func(ctx context.Context, chunk string) {
		mu.Lock()
		defer mu.Unlock()
		if !utf8.ValidString(chunk) {
			t.Errorf("a live chunk cut a character: %q", chunk)
		}
		live[toolCallOf(ctx)] += chunk
	}
	t.Cleanup(func() { drainEngine(t, ag.eng); localSessionDirs, localOutputHook = nil, nil }) // (its engine reads them: ended first)
	in := func(s string) context.Context { return context.WithValue(context.Background(), sessDirsKey{}, s) }
	run := func(s, id, name string, args map[string]any) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(withToolCall(in(s), id), time.Duration(cfg.ToolTimeout)*time.Second)
		defer cancel()
		out, err := ag.runTool(ctx, r, cfg, name, args)
		if err != nil {
			t.Fatalf("%s %s: %v", s, name, err)
		}
		return out
	}
	if out := run("a", "a1", "bash", map[string]any{"command": "pwd; printf 'é%.0s' $(seq 1 3000)"}); !strings.HasPrefix(out, dirs["a"][0]+"\n") {
		t.Fatalf("session a's directory: %q", out)
	}
	if out := run("b", "b1", "bash", map[string]any{"command": "pwd"}); !strings.HasPrefix(out, dirs["b"][0]+"\n") {
		t.Fatalf("session b's directory: %q", out)
	}
	// the same call id in both sessions: a command each, each session's listing its own
	run("a", "same", "bash", map[string]any{"command": "echo in-a"})
	if out := run("b", "same", "bash", map[string]any{"command": "echo in-b"}); !strings.HasPrefix(out, "in-b\n") {
		t.Fatalf("session b's own command under a call id session a used: %q", out)
	}
	e, _ := localEnvNow()
	for s, n := range map[string]int{"a": 2, "b": 2} {
		if l, _ := e.ExecList(in(s), localRef); len(l) != n {
			t.Errorf("session %s lists %d commands", s, len(l))
		}
	}
	for s, n := range map[string]int{"a": 2, "b": 2} {
		if ents, _ := os.ReadDir(filepath.Join(dirs[s][1], "jobs")); len(ents) != n {
			t.Errorf("session %s's job output: %d files", s, len(ents))
		}
	}
	mu.Lock()
	got := live["a1"]
	mu.Unlock()
	if got != dirs["a"][0]+"\n"+strings.Repeat("é", 3000) {
		t.Fatalf("live output: %d bytes", len(got))
	}
	// cut results go to the call's session
	long := strings.Repeat("line\n", 3000)
	if out := capResultNow(in("b"), long); !strings.Contains(out, filepath.Join(dirs["b"][1], spillDir)) {
		t.Fatalf("a cut result in session b: %q", out[len(out)-200:])
	}
	// the live stream stops at its cap
	var l liveOut
	n := 0
	localOutputHook = func(_ context.Context, chunk string) { n += len(chunk) }
	for i := 0; i < 100; i++ {
		l.stream(context.Background(), []byte(strings.Repeat("ü", 2000)))
	}
	if n > localOutputLive || n < localOutputLive-4 {
		t.Fatalf("live bytes: %d", n)
	}
}

// What the review found (D342): a command that closed its output waits for
// its end without spinning; a group emptied by an escaped child is never
// signalled again, and stopping the job ends it; a fish login shell runs
// jobs under bash; read's 2,000 lines and its footer aren't cut again.
func TestLocalEdges(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	shortGrace(t)
	r, cfg, box := sideRun(t, ag, "local", "edges", "")
	cpu := func() time.Duration {
		var ru syscall.Rusage
		_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
		return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
	}
	c0, t0 := cpu(), time.Now()
	out := mustTool(t, ag, r, cfg, "c1", "bash", map[string]any{"command": "echo before; exec >&- 2>&-; sleep 1.5", "timeout_s": 10})
	if !strings.HasPrefix(out, "before\n[exit 0 · ") || time.Since(t0) < 1400*time.Millisecond {
		t.Fatalf("closed output: %q after %s", out, time.Since(t0))
	}
	if used := cpu() - c0; used > 700*time.Millisecond {
		t.Fatalf("waiting on a command with its output closed used %s of CPU", used)
	}
	// an escaped child holds the output: the job runs; stopping it ends it
	pidFile := filepath.Join(box.Workdir, "escaped.pid")
	mustTool(t, ag, r, cfg, "c2", "bash", map[string]any{"command": "setsid sleep 30 & echo $! > " + pidFile + "; echo left", "timeout_s": 1})
	t.Cleanup(func() {
		if b, err := os.ReadFile(pidFile); err == nil {
			var pid int
			if _, err := fmt.Sscan(string(b), &pid); err == nil && pid > 1 {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
	x := localExecOf(t, ag, r.ID, 2)
	waitFor(t, "its leader to be reaped", func() bool {
		select {
		case <-x.reaped:
			return true
		default:
			return false
		}
	})
	if !x.running() {
		t.Fatal("the job ended while something held its output")
	}
	if out := mustTool(t, ag, r, cfg, "k2", "bash_kill", map[string]any{"job": 2}); !strings.Contains(out, "[job 2 stopped · exit 0]") {
		t.Fatalf("stopping it: %q", out)
	}
	x.mu.Lock()
	gone := x.groupGone
	x.mu.Unlock()
	if !gone {
		t.Fatal("its empty group is still signalled")
	}
	// read's whole page and its footer go out as they are
	put(t, box, "words.txt", lines(3000, "w%d"))
	page := mustTool(t, ag, r, cfg, "r", "read", map[string]any{"path": "words.txt"})
	if capToolResult(page) != page || !strings.HasSuffix(page, "read with offset=2001]") {
		t.Fatalf("a full page was cut again: %q", page[len(page)-120:])
	}
	// a login shell that isn't POSIX: jobs run under bash (or sh)
	fish := filepath.Join(t.TempDir(), "fish")
	if err := os.WriteFile(fish, []byte("#!/bin/sh\nexit 9\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", fish)
	if s := jobShell(); filepath.Base(s) == "fish" {
		t.Fatalf("a fish login shell runs jobs: %s", s)
	}
	if out := mustTool(t, ag, r, cfg, "c3", "bash", map[string]any{"command": "for i in 1 2; do echo $i; done"}); !strings.HasPrefix(out, "1\n2\n[exit 0") {
		t.Fatalf("under a fish login shell: %q", out)
	}
}
