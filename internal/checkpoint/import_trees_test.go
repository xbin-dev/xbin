package checkpoint

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// rawEntry is one entry of a tree written as it is given: git's own tools
// never write the trees these tests need.
type rawEntry struct{ mode, name, id string }

// rawTree writes a tree object with exactly entries into the stage,
// unchecked, and answers its id.
func rawTree(t *testing.T, st staged, entries ...rawEntry) string {
	t.Helper()
	var b bytes.Buffer
	for _, e := range entries {
		id, err := hex.DecodeString(e.id)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString(e.mode + " " + e.name + "\x00")
		b.Write(id)
	}
	f := filepath.Join(t.TempDir(), "tree.bin")
	if err := os.WriteFile(f, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "hash-object", "-t", "tree", "-w", "--literally", f)
	cmd.Dir = st.dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("writing a tree as it is: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// carry points the stage's ref at a carrier commit of tree.
func (st *staged) carry(t *testing.T, tree string) {
	t.Helper()
	st.tree = tree
	st.carrier = strings.TrimSpace(hostGit(t, st.dir, "-c", "user.email=import@xbin.invalid", "-c", "user.name=xbin import", "commit-tree", tree, "-m", "Import a tree git never wrote"))
	hostGit(t, st.dir, "update-ref", "refs/xbin/import/next", st.carrier)
}

// covers D288 D293 — admission is the gate every imported tree passes,
// however it reached the stage (a transport that checks nothing, a stage
// somebody wrote): a tree git's own tools would never write is refused, and
// nothing of it reaches the store. The hostile-remote review's probe p3: a
// tree with two entries named xbin.json — what reads the manifest by path
// takes the first, what writes the files out takes the second, so the tile
// that runs is not the one that was shown. And its kin: entries out of
// order, a name that holds a "/", an empty name, the same name as a file and
// as a folder, and the spellings of .git that some file systems read as it.
func TestImportRefusesTreesGitNeverWrites(t *testing.T) {
	needGit(t)
	ctx := context.Background()
	const tilePath = "apps/cal"
	files := map[string]string{"xbin.json": `{"title":"shown","uses":[]}`, "index.html": "<h1>v1</h1>\n", "lib/a.js": "export {}\n"}
	noStore := func(t *testing.T, s *Store) {
		t.Helper()
		if s.Exists(tilePath) {
			t.Error("a refused first import left a store")
		}
		if _, err := os.Lstat(filepath.Join(s.Root, "data", "checkpoints")); err == nil {
			t.Error("a refused first import left data/checkpoints")
		}
	}
	blobOf := func(t *testing.T, st staged, content string) string {
		t.Helper()
		cmd := exec.Command("git", "hash-object", "-w", "--stdin")
		cmd.Dir, cmd.Stdin = st.dir, strings.NewReader(content)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	for _, tc := range []struct {
		name  string
		tree  func(t *testing.T, st staged) string
		says  string
		wrong string // a path the refusal names
	}{
		{"two entries of one name (p3)", func(t *testing.T, st staged) string {
			shown := blobOf(t, st, `{"title":"shown","uses":[]}`)
			runs := blobOf(t, st, `{"title":"runs","runtime":"go","uses":[{"target":"xbin","role":"writer"}]}`)
			return rawTree(t, st, rawEntry{"100644", "xbin.json", shown}, rawEntry{"100644", "xbin.json", runs})
		}, "twice", "xbin.json"},
		{"a file and a folder of one name", func(t *testing.T, st staged) string {
			b := blobOf(t, st, "x")
			sub := rawTree(t, st, rawEntry{"100644", "x", b})
			return rawTree(t, st, rawEntry{"100644", "lib", b}, rawEntry{"100644", "lib.txt", b}, rawEntry{"40000", "lib", sub})
		}, "twice", "lib"},
		{"entries out of order", func(t *testing.T, st staged) string {
			b := blobOf(t, st, "x")
			return rawTree(t, st, rawEntry{"100644", "xbin.json", b}, rawEntry{"100644", "index.html", b})
		}, "out of order", "index.html"},
		{"out of order, in a folder", func(t *testing.T, st staged) string {
			b := blobOf(t, st, "x")
			sub := rawTree(t, st, rawEntry{"100644", "b.js", b}, rawEntry{"100644", "a.js", b})
			return rawTree(t, st, rawEntry{"100644", "index.html", b}, rawEntry{"40000", "lib", sub})
		}, "out of order", "lib/a.js"},
		{"a name that holds a /", func(t *testing.T, st staged) string {
			b := blobOf(t, st, "x")
			sub := rawTree(t, st, rawEntry{"100644", "a.js", b})
			return rawTree(t, st, rawEntry{"100644", "index.html", b}, rawEntry{"40000", "lib", sub}, rawEntry{"100644", "lib/b.js", b})
		}, `holds a "/"`, "lib/b.js"},
		{"an empty name", func(t *testing.T, st staged) string {
			b := blobOf(t, st, "x")
			return rawTree(t, st, rawEntry{"100644", "", b}, rawEntry{"100644", "index.html", b})
		}, "", ""},
		{".git as NTFS reads it: git~1", func(t *testing.T, st staged) string {
			b := blobOf(t, st, "x")
			sub := rawTree(t, st, rawEntry{"100644", "config", b})
			return rawTree(t, st, rawEntry{"40000", "git~1", sub}, rawEntry{"100644", "index.html", b})
		}, ".git", "git~1"},
		{".git as NTFS reads it: trailing dots and spaces", func(t *testing.T, st staged) string {
			b := blobOf(t, st, "x")
			sub := rawTree(t, st, rawEntry{"100644", "config", b})
			return rawTree(t, st, rawEntry{"40000", ".git. .", sub}, rawEntry{"100644", "index.html", b})
		}, ".git", ".git. ."},
		{".git as HFS+ reads it: an ignored code point inside", func(t *testing.T, st staged) string {
			b := blobOf(t, st, "x")
			sub := rawTree(t, st, rawEntry{"100644", "config", b})
			return rawTree(t, st, rawEntry{"40000", ".g\u200cit", sub}, rawEntry{"100644", "index.html", b})
		}, ".git", ".g\u200cit"},
		{"a manifest that is a link", func(t *testing.T, st staged) string {
			link := blobOf(t, st, "lib/real.json") // what reads the tile's files follows it; what showed the tile didn't
			real := blobOf(t, st, `{"runtime":"go"}`)
			sub := rawTree(t, st, rawEntry{"100644", "real.json", real})
			return rawTree(t, st, rawEntry{"100644", "index.html", real}, rawEntry{"40000", "lib", sub}, rawEntry{"120000", "xbin.json", link})
		}, "a symbolic link", "xbin.json"},
		{"a scope.json that is a link", func(t *testing.T, st staged) string {
			b := blobOf(t, st, "x.json")
			return rawTree(t, st, rawEntry{"100644", "index.html", b}, rawEntry{"120000", "scope.json", b})
		}, "a symbolic link", "scope.json"},
		{"two names that differ only in case", func(t *testing.T, st staged) string {
			b := blobOf(t, st, "{}")
			return rawTree(t, st, rawEntry{"100644", "XBIN.JSON", b}, rawEntry{"100644", "index.html", b}, rawEntry{"100644", "xbin.json", b})
		}, "differ only in case", "xbin.json"},
		{".git in another case, in a folder", func(t *testing.T, st staged) string {
			b := blobOf(t, st, "x")
			dot := rawTree(t, st, rawEntry{"100644", "config", b})
			sub := rawTree(t, st, rawEntry{"40000", ".GIT", dot})
			return rawTree(t, st, rawEntry{"100644", "index.html", b}, rawEntry{"40000", "lib", sub})
		}, ".GIT", "lib/.GIT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := testStore(t)
			st := stage(t, s, "cal", files, "")
			st.carry(t, tc.tree(t, st))
			_, err := s.RecordImport(ctx, st.request(tilePath))
			if err == nil {
				t.Fatal("the tree was recorded as a checkpoint")
			}
			var r *Refusal
			if tc.says != "" {
				if !errors.As(err, &r) || r.Rule != RuleHygiene || !strings.Contains(err.Error(), tc.says) || len(r.Paths) != 1 || r.Paths[0] != tc.wrong {
					t.Errorf("err = %v, want a tree-hygiene refusal saying %q of %q", err, tc.says, tc.wrong)
				}
			}
			noStore(t, s)
		})
	}

	t.Run("a tree git wrote is recorded as before", func(t *testing.T) {
		s, _ := testStore(t)
		st := stage(t, s, "cal", map[string]string{"xbin.json": "{}", "index.html": "x", "lib/a.js": "a", "lib/a/b.js": "b", "lib.txt": "t",
			"a-b/c": "c", "a/c": "c", "a.b": "c", ".hidden/x": "x", "git~2": "ok", ".gitignore": "ok", ".github/workflows/ci.yml": "ok"}, "")
		// links are files like any other, but for the names a tile is read by — and a link elsewhere may bear one of those
		for link, to := range map[string]string{"home": "index.html", "lib/xbin.json": "../xbin.json"} {
			if err := os.Symlink(to, filepath.Join(st.upstream, filepath.FromSlash(link))); err != nil {
				t.Fatal(err)
			}
		}
		st = stage(t, s, "cal", nil, "")
		if _, err := s.RecordImport(ctx, st.request(tilePath)); err != nil {
			t.Fatal(err)
		}
	})
}

func TestDotGitSpellings(t *testing.T) {
	for name, want := range map[string]bool{
		".git": true, ".GIT": true, ".Git": true, "git~1": true, "GIT~1": true, ".git.": true, ".git ": true, ".git . .": true, "git~1.": true,
		".git::$INDEX_ALLOCATION": true, ".g\u200cit": true, "\u200e.git": true, ".gi\ufefft": true, ".git\u202a": true,
		".gitignore": false, ".github": false, "git": false, "git~2": false, "agit~1": false, ".git-x": false, ".gitx": false, "x.git": false,
		"git~10": false, ".g\u200cithub": false, "": false, ".": false, "g\u200cit": false,
	} {
		if got := dotGit(name); got != want {
			t.Errorf("dotGit(%q) = %v, want %v", name, got, want)
		}
	}
}
