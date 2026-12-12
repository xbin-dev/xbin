package host

// opencode.go — keep opencode from installing packages as a session starts
// (D306).
//
// When a session's instance loads, opencode (1.18.32) starts a background
// install of @opencode-ai/plugin in every config directory it reads — its
// global one ($XDG_CONFIG_HOME/opencode), ~/.opencode, $OPENCODE_CONFIG_DIR
// and each .opencode from the session's directory up to its worktree — with
// an npm of its own, in process, from the public registry. Where the
// registry answers, that install doesn't end: it holds 1 to 9 GB within a
// minute (measured, a fresh home and an empty project; 350 MB where no
// network reaches the registry), never writes the lock file that would
// mark it done, and so starts again with the next session. In a sandbox
// with a memory cap the agent is the process that grows into it.
//
// No switch of opencode's turns it off (OPENCODE_PURE and
// OPENCODE_DISABLE_DEFAULT_PLUGINS don't). Its own check skips a directory
// that isn't writable, or that has a node_modules and a package-lock.json
// naming every dependency package.json declares, @opencode-ai/plugin
// among them (its Npm.install: checkNodeModules, checkDirty). seedOpencode
// puts a directory in that second state before the agent starts, and
// changes nothing else: a package.json the person wrote is not rewritten,
// packages they installed stay, and a lock that is already whole is left
// alone. What it costs: the plugin package is not fetched, so a tool or a
// plugin of the person's own that imports it needs `npm install` run once
// in that directory (the package.json names it).
//
// Read from opencode 1.18.32. With another version, check that a session
// start with the registry in reach fetches nothing from it
// (TestSeedHoldsForOpencode, opt-in).

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const opencodePlugin = "@opencode-ai/plugin"

// The four tables of a package.json, and of a lock's root package, that
// opencode's check reads.
var depTables = []string{"dependencies", "devDependencies", "peerDependencies", "optionalDependencies"}

// seedOpencode is called with what the agent is about to be started with.
// It answers a line for the session's log for each directory it changed;
// what it can't write it leaves (opencode skips a directory it can't write
// to as well), and it never stops a session.
func seedOpencode(argv, env []string, cwd string) (notes []string) {
	if len(argv) == 0 || filepath.Base(argv[0]) != "opencode" {
		return nil
	}
	for _, dir := range opencodeConfigDirs(env, cwd) {
		if changed, err := seedOpencodeDir(dir); err != nil {
			notes = append(notes, "opencode: "+dir+": its package install could not be kept from starting: "+err.Error())
		} else if changed {
			notes = append(notes, "opencode: "+dir+": marked as having its packages, so opencode starts no install of its own (run `npm install` there if a plugin of yours needs "+opencodePlugin+")")
		}
	}
	return notes
}

// opencodeConfigDirs are the directories opencode would install into: its
// global config directory (made if it isn't there: opencode makes it too),
// and those of the rest that exist.
func opencodeConfigDirs(env []string, cwd string) []string {
	get := func(name string) string {
		for i := len(env) - 1; i >= 0; i-- {
			if v, ok := strings.CutPrefix(env[i], name+"="); ok {
				return v
			}
		}
		return ""
	}
	home := get("HOME")
	var dirs []string
	add := func(d string) {
		for _, have := range dirs {
			if have == d {
				return
			}
		}
		dirs = append(dirs, d)
	}
	if cfg := get("XDG_CONFIG_HOME"); filepath.IsAbs(cfg) {
		add(filepath.Join(cfg, "opencode"))
	} else if filepath.IsAbs(home) {
		add(filepath.Join(home, ".config", "opencode"))
	}
	isDir := func(d string) bool { st, err := os.Stat(d); return err == nil && st.IsDir() }
	if d := get("OPENCODE_CONFIG_DIR"); filepath.IsAbs(d) && isDir(d) {
		add(d)
	}
	if filepath.IsAbs(home) && isDir(filepath.Join(home, ".opencode")) {
		add(filepath.Join(home, ".opencode"))
	}
	// from the session's directory up: opencode stops at its worktree, the
	// git repository's root — the filesystem's for a directory in none
	for p := filepath.Clean(cwd); filepath.IsAbs(p); p = filepath.Dir(p) {
		if d := filepath.Join(p, ".opencode"); isDir(d) {
			add(d)
		}
		if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil || p == filepath.Dir(p) {
			break
		}
	}
	return dirs
}

// seedOpencodeDir leaves dir with a node_modules and a lock file whose root
// names every dependency opencode's check will look for. changed reports
// that it wrote something.
func seedOpencodeDir(dir string) (changed bool, err error) {
	if _, statErr := os.Stat(filepath.Join(dir, "node_modules")); statErr != nil {
		if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755); err != nil {
			return false, err
		}
		changed = true
	}
	// what package.json declares; absent, it is written with the one
	// package opencode would add. One that is there is the person's.
	want := map[string]string{opencodePlugin: "*"}
	pkgPath := filepath.Join(dir, "package.json")
	if raw, readErr := os.ReadFile(pkgPath); os.IsNotExist(readErr) {
		if err := writeJSON(pkgPath, map[string]any{"dependencies": map[string]any{opencodePlugin: "*"}}); err != nil {
			return changed, err
		}
		changed = true
	} else if readErr == nil {
		for name, rng := range declared(decodeObject(raw)) {
			want[name] = rng
		}
	}
	lockPath := filepath.Join(dir, "package-lock.json")
	raw, readErr := os.ReadFile(lockPath)
	if readErr != nil && !os.IsNotExist(readErr) {
		return changed, readErr
	}
	lock := decodeObject(raw)
	if lock == nil {
		lock = map[string]any{"lockfileVersion": json.Number("3"), "requires": true}
	}
	pkgs, _ := lock["packages"].(map[string]any)
	if pkgs == nil {
		pkgs = map[string]any{}
		lock["packages"] = pkgs
	}
	root, _ := pkgs[""].(map[string]any)
	if root == nil {
		root = map[string]any{}
		pkgs[""] = root
	}
	have := declared(root)
	var missing []string
	for name := range want {
		if _, ok := have[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return changed, nil
	}
	sort.Strings(missing)
	deps, _ := root["dependencies"].(map[string]any)
	if deps == nil {
		deps = map[string]any{}
		root["dependencies"] = deps
	}
	for _, name := range missing {
		deps[name] = want[name]
	}
	if err := writeJSON(lockPath, lock); err != nil {
		return changed, err
	}
	return true, nil
}

// declared are the names (and ranges) in the four dependency tables of a
// package.json, or of a lock's root package.
func declared(obj map[string]any) map[string]string {
	out := map[string]string{}
	for _, table := range depTables {
		t, _ := obj[table].(map[string]any)
		for name, v := range t {
			rng, _ := v.(string)
			if rng == "" {
				rng = "*"
			}
			out[name] = rng
		}
	}
	return out
}

// decodeObject is raw as a JSON object, nil when it isn't one (opencode
// reads such a file as empty too). Numbers keep their text.
func decodeObject(raw []byte) map[string]any {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var obj map[string]any
	if dec.Decode(&obj) != nil {
		return nil
	}
	return obj
}

// writeJSON writes v as npm writes these files (two spaces, a final
// newline), whole or not at all.
func writeJSON(path string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(buf.Bytes())
	if err == nil {
		err = tmp.Chmod(0o644)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
