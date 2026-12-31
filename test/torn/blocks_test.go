package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestTwins: what can't be read in a state, and what would be there without
// encryption: the block as it was before, or as it was written. The calls are
// those of a journal with two blocks, the second of which grows.
func TestTwins(t *testing.T) {
	gcm, err := gcmOf([]byte("some key"))
	if err != nil {
		t.Fatal(err)
	}
	v := &volume{gcm}
	head := append([]byte{0, 2}, bytes.Repeat([]byte{7}, 16)...)
	nonce := byte(0)
	seal := func(n int, content string) []byte {
		nonce++
		iv := bytes.Repeat([]byte{nonce}, 16)
		return gcm.Seal(iv, iv, []byte(content), append(binary.BigEndian.AppendUint64(nil, uint64(n)), head[2:]...))
	}
	text := func(c string, n int) string { return string(bytes.Repeat([]byte(c), n)) }
	const second = headerSize + cipherBlock
	const file = 1
	write := func(off int, b []byte) op { return op{kind: opWrite, file: file, off: int64(off), data: b} }
	ops := []op{
		{kind: opCreate, file: file, name: "J"},
		write(0, head),
		write(headerSize, seal(0, text("a", 4096))),
		write(second, seal(1, text("b", 1000))),
		{kind: opSync, file: file}, {kind: opSyncDir},
		write(headerSize, seal(0, text("A", 4096))),
		write(second, seal(1, text("B", 3000))),
	}
	r := &recording{ops: ops, plain: map[string]string{"J": "t.db-journal"}, dbs: []*database{{path: "t.db"}}, volume: v}
	c := &cutter{r: r, roles: r.rolesOf()}
	d := newDisk(nil, ops)
	for range ops {
		d.step()
	}
	for _, x := range []struct {
		name     string
		pick     picker
		broken   string
		old, new string
	}{
		{"all is there", newest{}, "nothing", text("A", 4096) + text("B", 3000), text("A", 4096) + text("B", 3000)},
		{"nothing is there", oldest{}, "nothing", text("a", 4096) + text("b", 1000), text("a", 4096) + text("b", 1000)},
		// the first page has the header and most of the first block, the second
		// the rest of it and most of the second block
		{"but the first page", but{newest{}, file, 0, 0}, "journal, first block", text("a", 4096) + text("B", 3000), text("A", 4096) + text("B", 3000)},
		{"but the second page", but{newest{}, file, 1, 0}, "journal, first block and journal, later block", text("a", 4096) + text("b", 1000) + text("\x00", 2000), text("A", 4096) + text("b", 1000) + text("\x00", 2000)},
		{"the length only", but{oldest{}, file, -1, -1}, "journal, later block", text("a", 4096) + text("b", 1000) + text("\x00", 2000), text("a", 4096) + text("b", 1000) + text("\x00", 2000)},
		{"but the length", but{newest{}, file, -1, 0}, "journal, later block", text("A", 4096) + text("B", 1000), text("A", 4096) + text("B", 1000)},
		{"some sectors of the first page", part{but{newest{}, file, 0, -1}, 3, true}, "journal, first block", text("a", 4096) + text("B", 3000), text("A", 4096) + text("B", 3000)},
	} {
		files, _, _ := d.build(d.at, x.pick, 0, nobody)
		if b := c.broken(files); fmt.Sprint(b) != fmt.Sprint([]string{x.broken}) && !slices.Equal(b, []string{"journal, first block", "journal, later block"}) {
			t.Errorf("%s: can't be read: %q, want %s", x.name, b, x.broken)
		}
		twins := c.plainly(files)
		for i, want := range map[int]string{0: x.new, len(twins) - 1: x.old} {
			if got := string(twins[i]["t.db-journal"]); got != want {
				t.Errorf("%s, twin %d: %d bytes %.3q…%.3q…, want %d bytes %.3q…%.3q…", x.name, i, len(got), got, got[min(len(got), 4096):], len(want), want, want[min(len(want), 4096):])
			}
		}
	}
	// a version in between: the block was written three times since the sync,
	// and a page of the first and one of the last are there
	ops = append(ops[:6:6], write(headerSize, seal(0, text("x", 4096))), write(headerSize, seal(0, text("y", 4096))), write(headerSize, seal(0, text("z", 4096))))
	r.ops = ops
	d = newDisk(nil, ops)
	for range ops {
		d.step()
	}
	files, _, _ := d.build(d.at, but{newest{}, file, 1, 1}, 0, nobody)
	var all []string
	for _, twin := range c.plainly(files) {
		all = append(all, string(twin["t.db-journal"][:1]))
	}
	if !slices.Equal(all, []string{"z", "y", "x"}) {
		t.Errorf("a block between its first and its third version may be %q, want z, y and x", all)
	}
	r.ops = ops[:4]
	// the first page never came, and the header with it
	d = newDisk(nil, ops[:4])
	for range ops[:4] {
		d.step()
	}
	files, _, _ = d.build(d.at, but{newest{}, file, 0, 0}, 0, nobody)
	twins := c.plainly(files)
	if b := c.broken(files); b[0] != "journal, header" || len(twins) != 2 || string(twins[1]["t.db-journal"]) != text("\x00", 4096)+text("b", 1000) || string(twins[0]["t.db-journal"]) != text("a", 4096)+text("b", 1000) {
		t.Errorf("without a header: can't be read: %q, %d twins", b, len(twins))
	}
}

// TestHalfMade: which ciphertext folders are those of a volume whose making was
// cut short, and what becomes of them. Anything else in there, and nothing is
// touched; a key never is.
func TestHalfMade(t *testing.T) {
	const conf, names, temp = "gocryptfs.conf", "gocryptfs.diriv", "gocryptfs.conf.tmp"
	const key = "0123456789abcdef"
	for _, c := range []struct {
		name  string
		files map[string]string
		want  rest
	}{
		{"nothing", nil, noRest},
		{"half a conf", map[string]string{temp: "{"}, halfConf},
		{"no key file", map[string]string{conf: "{}"}, noNames},
		{"an empty key file", map[string]string{conf: "{}", names: ""}, noNames},
		{"half a key file", map[string]string{conf: "{}", names: "01234567"}, noNames},
		{"a key file of zeros", map[string]string{conf: "{}", names: strings.Repeat("\x00", 16)}, noNames},
		{"whole", map[string]string{conf: "{}", names: key}, noRest},
		{"whole, and a file", map[string]string{conf: "{}", names: key, "x": ""}, noRest},
		{"an empty key file, and a file", map[string]string{conf: "{}", names: "", "x": ""}, noRest},
		{"an empty key file, and an undo log", map[string]string{conf: "{}", names: "", "gocryptfs.xbin-undo": ""}, noRest},
		// no cut leaves these: somebody is bringing the volume back
		{"a key file only", map[string]string{names: key}, noRest},
		{"half a conf and a key file", map[string]string{temp: "{", names: key}, noRest},
	} {
		dir := t.TempDir()
		for n, b := range c.files {
			if err := os.WriteFile(filepath.Join(dir, n), []byte(b), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		got := halfMade(dir)
		if got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		if err := finish(dir, got); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if left := halfMade(dir); left != noRest {
			t.Errorf("%s: it was finished and is %v", c.name, left)
		}
		now := map[string]string{}
		es, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			now[e.Name()] = string(b)
		}
		want := maps.Clone(c.files)
		switch c.want {
		case halfConf:
			delete(want, temp)
		case noNames:
			want[names] = now[names] // (halfMade says that it is whole)
		}
		if !maps.Equal(now, want) {
			t.Errorf("%s: the folder has %q, want %q", c.name, now, want)
		}
	}
}

// TestLeftovers: a clean unmount leaves nothing but the volume.
func TestLeftovers(t *testing.T) {
	const name = "IMQfiCUviGogbIfQCmDCgw" // an encrypted one
	for _, c := range []struct{ file, want string }{
		{"gocryptfs.conf", ""}, {"gocryptfs.diriv", ""}, {name, ""}, {name + "/gocryptfs.diriv", ""}, {name + "/" + name, ""},
		{"gocryptfs.longname.x", ""}, {"gocryptfs.longname.x.name", ""},
		{"gocryptfs.conf.tmp", "gocryptfs.conf.tmp"}, {"gocryptfs.undo", "gocryptfs.undo"}, {"undo", "undo"},
		{name + "/gocryptfs.conf", name + "/gocryptfs.conf"}, {name + "/.x", name + "/.x"},
	} {
		dir := t.TempDir()
		p := filepath.Join(dir, c.file)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := leftovers(dir); got != c.want {
			t.Errorf("%s: %q, want %q", c.file, got, c.want)
		}
	}
}
