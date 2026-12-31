package broker

// tiledelete_archivetar.go — a recovery archive's content (D352): xbind
// writes the outer tar, entry by entry, straight into the response (through
// age when a password was given); a held tree — written by sandboxes — is
// read only by a confined tar (a throwaway sandbox with that one directory
// bound read-only, no network), whose stream is re-emitted under its
// archive path, a member at a time; an encrypted volume is read through a
// read-only view of its held ciphertext, mounted under the record's holding
// root (where no sandbox looks) while the archive is made; kv values are
// decrypted by xbind from its own held kv files. Nothing is written to disk
// but the mountpoints, and memory holds one chunk at a time.
//
// What can't be read of a volume doesn't end the download: this archive may be
// the last that is made of it. Its last entry then says what it lacks.

import (
	"archive/tar"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/agefile"
	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/vault"
)

// archiveSource is one part of an archive: a held tree (confined tar), a
// held file of xbind's own, an encrypted volume (decrypted view), or a kv
// file (decrypted values), under its archive path.
type archiveSource struct {
	kind   string // tree | file | volume | kv | shut (a volume that nothing opens)
	prefix string // its path in the archive ("x/" a directory, else a file)
	rel    string // workspace-relative, in the holding area
	label  string // volume: its key's label; kv: the label prefix of its buckets
	view   string // volume: where its view is mounted, absolute (mountHeld)
	why    string // shut: why
}

// heldDirs lists the directories in the held workspace-relative directory
// rel — one level xbind made (deployments, partition keys, layer keys,
// volume names) — that don't start with ".".
func (b *Broker) heldDirs(rel string) []string {
	var out []string
	for _, e := range b.listDir(rel) {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out
}

// archiveSources is what an archive of rec holds: the whole tile's (part
// "") — never people's partitions — or user's own partitions (part mine).
func (b *Broker) archiveSources(rec *tiledelete.Record, part, user string) ([]archiveSource, error) {
	tile, tk, ck, es := rec.Tile, util.TileKey(rec.Tile), util.CompKey(rec.Tile), escS(rec.Tile)
	var out []archiveSource
	add := func(kind, prefix, rel, label string) {
		if len(b.existing(rel)) > 0 {
			out = append(out, archiveSource{kind: kind, prefix: prefix, rel: rel, label: label})
		}
	}
	volumes := func(prefix, ns string) { // ns: the namespace's key under data/resources-enc
		base := heldPath(rec, "data/resources-enc/"+ns)
		fsDir, label := base, ns
		if strings.HasPrefix(ns, ".") {
			fsDir, label = base+"/fs", ns+"/fs"
			add("kv", prefix+"kv/", base+"/kv.db", "kv:"+ns+"/")
		}
		for _, name := range b.heldDirs(fsDir) {
			if len(b.existing(fsDir+"/"+name+"/gocryptfs.conf")) > 0 {
				add("volume", prefix+"files/"+name+"/", fsDir+"/"+name, label+"/"+name)
			} else if len(b.listDir(fsDir+"/"+name)) > 0 { // (one never written has no key, and nothing to read)
				out = append(out, archiveSource{kind: "shut", prefix: prefix + "files/" + name + "/", rel: fsDir + "/" + name,
					why: "its key is gone (no gocryptfs.conf is with its encrypted files), so nothing opens it"})
			}
		}
	}
	if part == partMine {
		pk := b.mineKey(user)
		if pk == "" {
			return nil, errors.New("your account has no partition key: nothing of yours is held")
		}
		for _, dep := range b.heldDirs(heldPath(rec, "data/"+partitionsDir+"/"+tk)) {
			add("tree", "partition/"+dep+"/records/", heldPath(rec, "data/"+partitionsDir+"/"+tk+"/"+dep+"/"+pk), "")
			if ns, err := nsKeysFor(rec.Tile, dep, pk); err == nil {
				volumes("partition/"+dep+"/", ns.NS)
			}
		}
		add("tree", "term/", heldPath(rec, ".xbin/term-part/"+tk+"/"+pk), "")
		add("tree", "agent-history/", heldPath(rec, path.Join(historyPartitionsRel, pk, tk)), "")
		return out, b.needsVault(out)
	}
	add("tree", "source/", heldPath(rec, tile), "")
	for _, layer := range b.heldDirs(heldPath(rec, ".xbin/term")) {
		if t, isDir := util.DirKeyTile(layer); layer == ck || isDir && t == ck {
			add("tree", "term/"+layer+"/", heldPath(rec, ".xbin/term/"+layer), "")
		}
	}
	if rec.RootsScope {
		sk := scopeDataKey(tile)
		volumes("data/", sk)
		add("kv", "data/kv/", tiledelete.HoldRel(tiledelete.Dir, rec.ID)+"/kv.db", "kv:")
		add("tree", "data/plain/", heldPath(rec, "data/resources/"+sk), "")
		for _, dep := range b.heldDirs(heldPath(rec, "data/resources-enc/"+deploymentsLevel+"/"+es)) {
			if ns, err := scopeKeys(rec.Tile, dep); err == nil {
				volumes("deployments/"+dep+"/", ns.NS)
			}
		}
	}
	add("file", "deployments/record.json", heldPath(rec, "data/deployments/"+tk+".json"), "")
	add("tree", "deployments/checkpoints.git/", heldPath(rec, "data/checkpoints/"+tk+".git"), "")
	add("tree", "prs/", heldPath(rec, "data/prs/"+ck), "")
	return out, b.needsVault(out)
}

// needsVault refuses an archive with encrypted parts while the vault is
// sealed: its data is decrypted for it.
func (b *Broker) needsVault(src []archiveSource) error {
	for _, s := range src {
		if (s.kind == "volume" || s.kind == "kv") && b.barrier != nil && b.barrier.Initialized() && b.barrier.Sealed() {
			return errors.New("the vault is sealed: its data is decrypted for the archive — unseal it, then download")
		}
	}
	return nil
}

// archiveReadme is the archive's first entry: what is in it and what is
// not, and why.
func archiveReadme(rec *tiledelete.Record, part string, src []archiveSource, by string, now time.Time, encrypted bool) string {
	var w strings.Builder
	if part == partMine {
		fmt.Fprintf(&w, "Your own data in the deleted tile %s (record %s), downloaded by %s at %s.\n", rec.Tile, rec.ID, by, now.Format(time.RFC3339))
	} else {
		fmt.Fprintf(&w, "Recovery archive of the deleted tile %s (record %s), downloaded by %s at %s.\n", rec.Tile, rec.ID, by, now.Format(time.RFC3339))
	}
	fmt.Fprintf(&w, "It was deleted by %s at %s; its wipe is due at %s.\n\nWhat is in it:\n", rec.By.Name(), rec.Committed.Format(time.RFC3339), tiledelete.Due(rec).Format(time.RFC3339))
	words := map[string]string{
		"source/":                      "the tile's directory as it was: its code, its .git, everything in it",
		"deleted.json":                 "the delete's record: who deleted it and when, what was unbound and revoked (bindings and grants, both directions), its owner and managers",
		"data/kv/":                     "each kv value, decrypted: data/kv/<resource>/<key>, a file per key, named by the key path-escaped (RFC 3986)",
		"data/plain/":                  "data stored before resources were encrypted, as it was",
		"deployments/record.json":      "its deployment record",
		"deployments/checkpoints.git/": "its deployments' checkpoints (a bare git store)",
		"prs/":                         "changes proposed to it (patches)",
		"term/":                        "its terminal layers: what its terminal sessions installed and wrote outside the tile's directory",
		"agent-history/":               "your agent conversations in it",
	}
	seen := map[string]bool{}
	say := func(k, v string) {
		if !seen[k] {
			seen[k] = true
			fmt.Fprintf(&w, "  %-30s %s\n", k, v)
		}
	}
	if part != partMine {
		say("deleted.json", words["deleted.json"])
	}
	for _, s := range src {
		switch {
		case s.kind == "shut":
		case s.kind == "volume":
			say(path.Dir(strings.TrimSuffix(s.prefix, "/"))+"/<name>/", "each filesystem or sqlite resource's files, decrypted")
			say(unreadableEntry, "the last entry, there if something of that can't be read: what")
		case s.kind == "kv":
			say(s.prefix+"<resource>/<key>", "each kv value, decrypted, a file per key, named by the key path-escaped (RFC 3986)")
			say(unreadableEntry, "the last entry, there if something of that can't be read: what")
		case strings.HasPrefix(s.prefix, "term/"):
			say("term/", words["term/"])
		case strings.HasPrefix(s.prefix, "partition/"):
			say("partition/<deployment>/records/", "your partition's own records: partition.json, its ledgers, its mail (mail.db, sealed under the workspace's key: read by xbin only)")
		default:
			say(s.prefix, words[s.prefix])
		}
	}
	w.WriteString("\nWhat is not in it, and why:\n")
	for _, s := range src {
		if s.kind == "shut" {
			fmt.Fprintf(&w, "  - %s: %s\n", s.prefix, s.why)
		}
	}
	if part == partMine {
		w.WriteString("  - the tile's own code and data, and other people's partitions: not yours\n")
		w.WriteString("  - your secrets in its vault: set them again where you use them\n")
	} else {
		w.WriteString("  - people's own data in their partitions of it: each person downloads their own (Your partitions); an admin's archive never holds it\n")
		w.WriteString("  - its vault's values (secrets): set them again where it is restored\n")
		w.WriteString("  - its backup keys: never in an archive\n")
		w.WriteString("  - people's agent conversations in it and their preferences for it: theirs\n")
		w.WriteString("  - its runtime: build output, caches, logs, tile sandboxes and pinned deployment trees — made again from the code\n")
		w.WriteString("  - data it stored in other tiles through their APIs: theirs\n")
		if !rec.RootsScope {
			w.WriteString("  - its data: it didn't root its scope, so its data is its scope's and stays there\n")
		}
	}
	w.WriteString("\nOpening it: ")
	if encrypted {
		w.WriteString("you have opened its encryption already (age, https://age-encryption.org) to read this.\n")
	} else {
		w.WriteString("a plain tar (tar -xf).\n")
	}
	return w.String()
}

// streamArchive writes rec's archive of src, whose views are mounted (there:
// mountHeld), to w: through age to password when one is given.
func (b *Broker) streamArchive(ctx context.Context, w io.Writer, rec *tiledelete.Record, part string, src []archiveSource, there func() error, password []byte, by interface{ Name() string }) error {
	var out io.Writer = w
	var enc io.WriteCloser
	if len(password) > 0 {
		var err error
		ageSem <- struct{}{} // one scrypt (256 MiB) at a time
		enc, err = agefile.NewWriter(w, password, 0)
		<-ageSem
		if err != nil {
			return err
		}
		out = enc
	}
	tw := tar.NewWriter(out)
	now := time.Now().UTC()
	put := func(name string, data []byte) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), ModTime: now, Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	if err := put("README.txt", []byte(archiveReadme(rec, part, src, by.Name(), now, enc != nil))); err != nil {
		return err
	}
	if part == "" {
		rb, _ := json.MarshalIndent(rec, "", " ")
		if err := put("deleted.json", rb); err != nil {
			return err
		}
	}
	var lost backup.Unreadable
	for _, s := range src {
		if err := ctx.Err(); err != nil {
			return err
		}
		var err error
		switch s.kind {
		case "tree":
			err = b.tarHeld(ctx, tw, s.prefix, s.rel)
		case "file":
			err = b.fileHeld(tw, s.prefix, s.rel, now)
		case "volume":
			err = b.tarVolume(ctx, tw, s, there, &lost)
		case "kv":
			err = b.kvHeld(tw, s, rec.Tile, now, &lost)
		case "shut":
			lost.Lacks(s.prefix)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", s.prefix, err)
		}
	}
	if len(lost.Parts) > 0 {
		slog.Warn("tile archive: a part of its data can't be read; it is zeros in the archive, or isn't in it", "tile", rec.Tile, "id", rec.ID, "parts", len(lost.Parts)+lost.More)
		if err := put(unreadableEntry, []byte(unreadableText(lost))); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if enc != nil {
		return enc.Close()
	}
	return nil
}

// unreadableEntry is the archive's last entry, if it lacks something.
const unreadableEntry = "UNREADABLE.txt"

func unreadableText(lost backup.Unreadable) string {
	var w strings.Builder
	fmt.Fprintf(&w, "This couldn't be read when the archive was made. A block is %d bytes, counted from 0, and is zeros in its file here.\n\n", backup.BlockSize)
	for _, p := range lost.Parts {
		fmt.Fprintf(&w, "  %s\n", partWords(p, p.Name))
	}
	if lost.More > 0 {
		fmt.Fprintf(&w, "  and %d more\n", lost.More)
	}
	return w.String()
}

var ageSem = make(chan struct{}, 1)

// tarHeld re-emits a confined tar of the held directory rel under prefix.
func (b *Broker) tarHeld(ctx context.Context, tw *tar.Writer, prefix, rel string) error {
	return b.confinedTar(ctx, tw, prefix, filepath.Join(b.Reg.Root, filepath.FromSlash(rel)))
}

// confinedTar runs tar over dir (reached from the workspace root with no
// link on the way, bound read-only, the run's only view of the workspace)
// and re-emits its members under prefix: names made relative and clean, a
// member naming ".." or an absolute path dropped, a hard link's target
// prefixed too. One member is in flight at a time.
func (b *Broker) confinedTar(ctx context.Context, tw *tar.Writer, prefix, dir string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pr, pw := io.Pipe()
	var runErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err := confine.Run(ctx, confine.Cmd{Argv: []string{"tar", "--create", "--file=-", "--numeric-owner", "--one-file-system", "--format=pax", "."},
			Dir: dir, Root: b.Reg.Root, ReadOnlyDir: true, FSCaps: true, Env: []string{"LC_ALL=C"}, Timeout: 12 * time.Hour, Stdout: pw})
		runErr = err
		pw.CloseWithError(err)
	}()
	err := reemit(tw, tar.NewReader(pr), prefix)
	if err != nil {
		cancel()
	}
	_, _ = io.Copy(io.Discard, pr) // (a tar's trailing blocks)
	wg.Wait()
	if err == nil && runErr != nil {
		err = runErr
	}
	return err
}

// reemit copies every member of tr into tw under prefix.
func reemit(tw *tar.Writer, tr *tar.Reader, prefix string) error {
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name, ok := memberName(prefix, h.Name)
		if !ok {
			continue
		}
		h.Name = name
		if h.Typeflag == tar.TypeLink {
			if h.Linkname, ok = memberName(prefix, h.Linkname); !ok {
				continue
			}
		}
		h.Format = tar.FormatPAX
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			return err
		}
	}
}

// memberName is a member's name under prefix: relative and clean; false
// for one that would leave it.
func memberName(prefix, name string) (string, bool) {
	dir := strings.HasSuffix(name, "/")
	n := strings.TrimPrefix(path.Clean("/"+name), "/")
	if n == "" || n == "." {
		return strings.TrimSuffix(prefix, "/") + "/", true
	}
	if !filepath.IsLocal(n) {
		return "", false
	}
	if dir {
		n += "/"
	}
	return prefix + n, true
}

// fileHeld puts a held file of xbind's own (a deployment record) at name.
func (b *Broker) fileHeld(tw *tar.Writer, name, rel string, now time.Time) error {
	f, err := fsutil.OpenNoSymlinks(b.Reg.Root, rel)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is no file", rel)
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: fi.Size(), ModTime: fi.ModTime(), Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
		return err
	}
	_, err = io.CopyN(tw, f, fi.Size())
	return err
}

// heldViews numbers the views of held volumes: two downloads of one tile each
// have their own (read-only ones, of which two do one ciphertext no harm).
var heldViews atomic.Int64

// mountHeld mounts a read-only view of each held volume of src under the
// record's views/ (in data/deleted/<id>, where no sandbox looks), until done.
// That is before the first byte is sent. Where nothing can be mounted now, that
// is an answer in words then, and no download that ends short. Where it is this
// volume alone, it will never be: the archive goes without it, and says so. there
// says whether a seal took them since: a read that it cuts short fails as at a
// damaged block.
func (b *Broker) mountHeld(rec *tiledelete.Record, src []archiveSource) (done func(), there func() error, err error) {
	var ends []func() error
	var seals uint64
	if b.resenc != nil {
		seals = b.resenc.Seals()
	}
	there = func() error {
		if b.resenc != nil && b.resenc.Seals() != seals {
			return resenc.ErrMeanwhile
		}
		return nil
	}
	done = func() {
		for _, end := range ends {
			if err := end(); err != nil {
				slog.Warn("tile archive: a volume's view couldn't be taken down; the wipe takes it down first", "tile", rec.Tile, "id", rec.ID, "err", err)
			}
		}
	}
	at := func(rel string) string { return filepath.Join(b.Reg.Root, filepath.FromSlash(rel)) }
	for i := range src {
		s := &src[i]
		if s.kind != "volume" {
			continue
		}
		view := tiledelete.HoldRel(tiledelete.Dir, rec.ID) + "/views/" + strconv.FormatInt(heldViews.Add(1), 10)
		var end func() error
		if b.resenc == nil {
			err = resenc.ErrNoGocryptfs
		} else if err = fsutil.MkdirAllIn(b.Reg.Root, view, 0o700); err == nil {
			s.view = at(view)
			end, err = b.resenc.MountView(s.label, at(s.rel), s.view)
		}
		if err != nil && b.canMount() && there() == nil {
			slog.Warn("tile archive: a volume of its data can't be opened; the archive says so and goes on", "tile", rec.Tile, "id", rec.ID, "volume", s.prefix, "err", err)
			s.kind, s.why = "shut", "it can't be opened: "+b.hostErr(err).Error()
			continue
		}
		if err != nil {
			done()
			return nil, nil, fmt.Errorf("%s can't be mounted to be archived: %w", strings.TrimSuffix(s.prefix, "/"), b.hostErr(err))
		}
		ends = append(ends, end)
	}
	return done, there, nil
}

// canMount reports whether a volume can be mounted now, whichever.
func (b *Broker) canMount() bool {
	if b.resenc == nil {
		return false
	}
	probing.Lock() // (they all mount at one place)
	defer probing.Unlock()
	return b.resenc.Probe(false) == nil
}

var probing sync.Mutex

// tarVolume puts the files of the held volume s, read through its view. From a
// block on that can't be read, tar fills a file with zeros. Such a file comes
// a second time, with everything that can be read of it: of two entries with
// one name an unpacked tar has the last. What it lacks is noted in lost.
func (b *Broker) tarVolume(ctx context.Context, tw *tar.Writer, s archiveSource, there func() error, lost *backup.Unreadable) error {
	err := b.confinedTar(ctx, tw, s.prefix, s.view)
	if readErrors(err) {
		err = damagedAgain(ctx, tw, s, there, lost)
	}
	return cmp.Or(err, there())
}

// readErrors reports whether all that kept tar from ending well is that
// something can't be read. Where that is in the middle of what tar read at once
// it takes it for the file's end, and says that the file shrank: nothing changes
// a held one. (It says other things, too, that are no failure: a socket is
// passed over.)
func readErrors(err error) bool {
	ee := (*confine.ExitError)(nil)
	if !errors.As(err, &ee) {
		return false
	}
	found := false
	for _, line := range strings.Split(ee.Stderr, "\n") {
		switch {
		case strings.HasSuffix(line, ": Input/output error"), strings.HasSuffix(line, "; padding with zeros"):
			found = true
		case strings.Contains(line, ": Cannot "): // anything else that it couldn't do
			return false
		}
	}
	return found
}

func damagedAgain(ctx context.Context, tw *tar.Writer, s archiveSource, there func() error, lost *backup.Unreadable) error {
	top, err := os.Open(s.view) // under data/deleted, xbind's own
	if err != nil {
		return err
	}
	defer top.Close()
	return lost.Damaged(ctx, s.prefix, top, there, func(rel string, f *os.File, r io.Reader) error {
		fi, err := f.Stat()
		if err != nil {
			return err
		}
		h, err := tar.FileInfoHeader(fi, "")
		if err != nil {
			return err
		}
		h.Name, h.Uname, h.Gname, h.Format = s.prefix+rel, "", "", tar.FormatPAX
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		_, err = io.Copy(tw, r)
		return err
	})
}

// kvHeld puts each value of a held kv file (xbind's own bbolt, its values
// sealed under labels of the vault's key) at <prefix><resource>/<key>,
// decrypted: one value in memory at a time. Its buckets are the tile's
// scope's resources, res:<scope>/<resource>; any other is left out. A value that
// doesn't decrypt, or a file that can't be opened, is left out, too, and noted in
// lost.
func (b *Broker) kvHeld(tw *tar.Writer, s archiveSource, scope string, now time.Time, lost *backup.Unreadable) error {
	f, err := fsutil.OpenNoSymlinks(b.Reg.Root, s.rel) // reached with no link on the way; bbolt opens the path
	if err != nil {
		return err
	}
	f.Close()
	db, err := bolt.Open(filepath.Join(b.Reg.Root, filepath.FromSlash(s.rel)), 0o600, &bolt.Options{ReadOnly: true, Timeout: 5 * time.Second})
	if err != nil { // a damaged one: the rest of the archive is no worse for it
		slog.Warn("tile archive: a kv file can't be opened", "file", s.rel, "err", err)
		lost.Lacks(s.prefix)
		return nil
	}
	defer db.Close()
	return db.View(func(tx *bolt.Tx) error {
		return tx.ForEach(func(name []byte, bk *bolt.Bucket) error {
			bucket := string(name)
			res, ok := strings.CutPrefix(bucket, resTarget{Scope: scope}.String()) // res:<scope>/<resource>
			if !ok {
				return nil
			}
			for _, seg := range strings.Split(res, "/") {
				if seg == "" || seg == "." || seg == ".." {
					return nil
				}
			}
			return bk.ForEach(func(k, v []byte) error {
				if v == nil {
					return nil // a nested bucket: none in a kv resource
				}
				name := s.prefix + res + "/" + url.PathEscape(string(k))
				val, err := b.decodeKV(s.label+bucket, v)
				if errors.Is(err, vault.ErrSealed) {
					return fmt.Errorf("%s: %w", bucket, err)
				}
				if err != nil {
					lost.Lacks(name)
					return nil
				}
				if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(val)), ModTime: now, Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
					return err
				}
				_, err = tw.Write(val)
				clear(val)
				return err
			})
		})
	})
}

// logArchiveCut says why a download ended short.
func logArchiveCut(rec *tiledelete.Record, err error) {
	if errors.Is(err, context.Canceled) {
		slog.Warn("tile archive: a download was cut (its wipe or its restore began, or the person left)", "tile", rec.Tile, "id", rec.ID)
		return
	}
	slog.Error("tile archive: a download failed; it ended short", "tile", rec.Tile, "id", rec.ID, "err", err)
}
