package checkpoint

// admit_trees.go — what an imported tree must be, object by object (D293).
// A capture's trees are written by git from a work tree: they are sorted,
// name nothing twice, and hold no name git refuses to check out. An import's
// tree comes from a repository somebody else serves, through a stage; the
// transport checks what it receives (fetch.fsckObjects) where it is one
// that can, and admission doesn't rest on that: every tree object of an
// imported version is read as its bytes are and refused when it is one
// git's own tools never write —
//
//   - a name twice (as two files, or as a file and a folder): what reads a
//     path takes the first, what writes the tree out takes the last, so the
//     manifest a person was shown isn't the one that runs;
//   - entries out of git's order, which every look-up by path assumes;
//   - a name that is empty or holds a "/": the listing shows it as a path
//     in a folder, and it is none;
//   - a name some file system reads as ".git" — in any case, with the code
//     points HFS+ ignores, as NTFS's short name (git~1) or with its trailing
//     dots and spaces — or as "." or "..";
//   - a mode a checkpoint never holds;
//   - two names in one folder that differ only in case: on a file system
//     that folds case one is written over the other;
//   - at the tile's top, an xbin.json, scope.json or native.js that is a
//     symbolic link: what runs the tile follows it to another file of the
//     tree, and what showed the tile to the person who imported it read no
//     link (the broker's readStage), so the two would describe different
//     tiles.
//
// The caps and the rest of tree hygiene stay the listing's (admit).

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"
)

// treesScript lists the raw tree objects of tree $1 into $2: the tree and
// every tree under it, each as `cat-file --batch` prints an object.
const treesScript = `g rev-list --objects --no-object-names --filter=blob:none "$T" >"$Q/tree-ids" || exit 74
g cat-file --batch <"$Q/tree-ids" >"$Q/trees" || exit 74
`

// admitTrees checks the raw tree objects of one imported version (the
// output of treesScript), root first. paths names each tree by its path for
// the refusal; a tree two paths hold is checked once, as the first.
func admitTrees(tile, root string, raw []byte) *Refusal {
	hygiene := func(detail, p string) *Refusal {
		return &Refusal{Tile: tile, Rule: RuleHygiene, Detail: detail, Paths: []string{shorten(p)}}
	}
	paths := map[string]string{root: ""} // tree id → its path ("" the root)
	seen := map[string]bool{}
	for len(raw) > 0 {
		line, rest, ok := bytes.Cut(raw, []byte{'\n'})
		f := strings.Fields(string(line))
		if !ok || len(f) < 2 || !fullID(f[0]) {
			return hygiene("an unreadable tree", string(line))
		}
		id := f[0]
		if len(f) != 3 || f[1] != "tree" {
			if f[1] == "tree" || f[1] == "missing" || len(f) != 3 {
				return hygiene("a tree that can't be read", id)
			}
			// (a filter the stage's git doesn't apply lists other objects: skipped)
			var size int
			if _, err := fmt.Sscanf(f[2], "%d", &size); err != nil || size < 0 || size+1 > len(rest) {
				return hygiene("an unreadable tree", id)
			}
			raw = rest[size+1:]
			continue
		}
		var size int
		if _, err := fmt.Sscanf(f[2], "%d", &size); err != nil || size < 0 || size+1 > len(rest) || rest[size] != '\n' {
			return hygiene("an unreadable tree", id)
		}
		body := rest[:size]
		raw = rest[size+1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		dir, known := paths[id]
		if !known {
			continue // not under the version's tree by any path read so far: nothing lists it
		}
		at := func(name string) string {
			if dir == "" {
				return name
			}
			return dir + "/" + name
		}
		var prev string // the entry before, as git orders it: a folder's name ends in "/"
		names := map[string]bool{}
		folded := map[string]string{} // a name in lower case → as it is written
		for len(body) > 0 {
			sp := bytes.IndexByte(body, ' ')
			nul := bytes.IndexByte(body, 0)
			idLen := len(id) / 2
			if sp <= 0 || nul < sp || nul+1+idLen > len(body) {
				return hygiene("a tree that isn't one (an entry cut short)", at("?"))
			}
			mode, name := string(body[:sp]), string(body[sp+1:nul])
			child := hex.EncodeToString(body[nul+1 : nul+1+idLen])
			body = body[nul+1+idLen:]
			isDir := mode == "40000"
			switch {
			case name == "":
				return hygiene("an entry with no name", at(""))
			case strings.Contains(name, "/"):
				return hygiene(`a name that holds a "/" (a path in a folder is an entry of that folder's tree, never one name)`, at(name))
			case name == "." || name == "..":
				return hygiene("a path component "+name, at(name))
			case dotGit(name):
				return hygiene("a path component that is .git, or that a file system reads as .git ("+printable(name)+")", at(name))
			case !isDir && mode != "100644" && mode != "100755" && mode != "120000" && mode != "160000":
				return hygiene("mode "+printable(mode)+", which a checkpoint never holds", at(name))
			case names[name]:
				return hygiene("the same name twice in one folder (what reads it and what writes it out would take different ones)", at(name))
			case mode == "120000" && dir == "" && readByName[name]:
				return hygiene(name+" is a symbolic link, and a tile's "+name+" must be a file (what runs the tile would read another file than the one it was shown by)", at(name))
			}
			if other, ok := folded[strings.ToLower(name)]; ok {
				return hygiene("two names in one folder that differ only in case ("+printable(other)+", "+printable(name)+"): where the file system folds case, one replaces the other", at(name))
			}
			folded[strings.ToLower(name)] = name
			names[name] = true
			key := name
			if isDir {
				key += "/"
			}
			if prev != "" && key <= prev {
				return hygiene("entries out of order (a tree git never writes: a look-up by path may miss what is there)", at(name))
			}
			prev = key
			if isDir {
				if _, ok := paths[child]; !ok {
					paths[child] = at(name)
				}
			}
		}
	}
	if !seen[root] {
		return hygiene("a tree that can't be read", root)
	}
	return nil
}

// readByName are the files at a tile's top that xbind reads by name to know
// what the tile is.
var readByName = map[string]bool{"xbin.json": true, "scope.json": true, "native.js": true}

// dotGit reports a name that is ".git", or that a file system xbind's
// trees may be written to reads as it: in any case; with the code points
// HFS+ ignores anywhere in it; as NTFS's short name "git~1"; or followed by
// the dots, spaces and stream names NTFS drops (git's is_hfs_dotgit and
// is_ntfs_dotgit).
func dotGit(name string) bool {
	return ntfsDotGit(name) || hfsDotGit(name)
}

func ntfsDotGit(name string) bool {
	rest := ""
	switch low := strings.ToLower(name); {
	case strings.HasPrefix(low, ".git"):
		rest = name[4:]
	case strings.HasPrefix(low, "git~1"):
		rest = name[5:]
	default:
		return false
	}
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case '.', ' ':
		case ':', '\\', '/':
			return true
		default:
			return false
		}
	}
	return true
}

func hfsDotGit(name string) bool {
	var b strings.Builder
	for len(name) > 0 {
		r, n := utf8.DecodeRuneInString(name)
		name = name[n:]
		switch {
		case r >= 0x200c && r <= 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x206a && r <= 0x206f, r == 0xfeff:
			continue // ignored by HFS+
		case r >= 0x80:
			return false
		}
		b.WriteRune(r)
		if b.Len() > 4 {
			return false
		}
	}
	return strings.EqualFold(b.String(), ".git")
}

// printable is s for a sentence: what isn't printable ASCII as \x.., cut.
func printable(s string) string {
	var b strings.Builder
	for i := 0; i < len(s) && b.Len() < 60; i++ {
		if c := s[i]; c >= 0x20 && c < 0x7f {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "\\x%02x", c)
		}
	}
	return b.String()
}
