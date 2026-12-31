package broker

// deployseed_copy.go — a seed's copies of file-backed resources (08-data
// §8.3; 06-security ledger L10, L11, L12), for deployseed.go's runSeed:
// sqlite and filesystem through rsync and python3's backup API in confine,
// seeing only the two volumes; a single-tenant volume as its ciphertext,
// copied in confine and re-wrapped under the target's label; blob in
// process, each file opened beneath its volume. Each answers the bytes the
// target's ciphertext takes, and verifies what it copied.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// seedTimeout bounds each confined copy.
const seedTimeout = 4 * time.Hour

// seedRun runs one confined copy (confine.Run); tests watch what it gets.
var seedRun = confine.Run

// What a copy's runs keep of their stdout (confine.Cmd.MaxOutput; vars for
// the tests). rsync's and cp's is unread — the exit status is the answer —
// and as long as the backend made it (rsync names each socket it skips):
// cut there, the copy runs on (Truncate). The sqlite step's report is read
// and decided on, a line per database: past its bound the seed fails, never
// passing a database whose line was cut off; confine's default bound, 1 GiB,
// holds some six million.
var (
	seedListMax   = 1 << 20
	seedReportMax = confine.DefaultMaxOutput
)

// ---- sqlite and filesystem: confined (L10, L11) ----

// seedPy is the confined sqlite step (python3 - <from> <to> <strict>): each
// regular file under <from> that starts with SQLite's header, and <strict>
// (a sqlite resource's own database), is read through the backup API from
// a mode=ro connection — one point in time while the primary keeps writing —
// into a fresh file that must pass integrity_check, which then replaces
// rsync's copy and its sidecars. No link is followed. One JSON line per
// database; nothing of the data is printed.
const seedPy = `import contextlib, json, os, sqlite3, stat, sys, urllib.parse
src, dst, strict = sys.argv[1], sys.argv[2], sys.argv[3]
def is_db(p):
    try:
        fd = os.open(p, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except OSError:
        return False
    with contextlib.closing(os.fdopen(fd, "rb")) as f:
        return stat.S_ISREG(os.fstat(fd).st_mode) and f.read(16) == b"SQLite format 3\x00"
def backup(rel):
    s, d = os.path.join(src, rel), os.path.join(dst, rel)
    st = os.lstat(s)
    if not stat.S_ISREG(st.st_mode):
        return None
    os.makedirs(os.path.dirname(d), exist_ok=True)
    tmp = d + ".xbin-seed-" + os.urandom(6).hex()
    try:
        with contextlib.closing(sqlite3.connect("file:" + urllib.parse.quote(s) + "?mode=ro", uri=True)) as sc, \
             contextlib.closing(sqlite3.connect(tmp)) as dc:
            sc.backup(dc, pages=-1)
            res = [str(r[0]) for r in dc.execute("PRAGMA integrity_check")]
    except BaseException:
        res = None
        raise
    finally:
        if res != ["ok"]:
            with contextlib.suppress(FileNotFoundError):
                os.unlink(tmp)
    if res != ["ok"]:
        return "integrity_check: " + "; ".join(res[:3])
    for side in (d + "-wal", d + "-shm", d + "-journal"):
        with contextlib.suppress(FileNotFoundError):
            os.unlink(side)
    os.replace(tmp, d)
    os.chmod(d, stat.S_IMODE(st.st_mode))
    os.utime(d, ns=(st.st_atime_ns, st.st_mtime_ns))
    return ""
for root, dirs, files in os.walk(src):
    for name in files:
        rel = os.path.relpath(os.path.join(root, name), src)
        if rel != strict and not is_db(os.path.join(src, rel)):
            continue
        try:
            err = backup(rel)
        except Exception as e:
            err = str(e) or type(e).__name__
        if err is not None:
            print(json.dumps({"rel": rel, "ok": not err, "error": err, "strict": rel == strict}), flush=True)
`

// seedFiles copies a sqlite or filesystem resource (§8.3) into a fresh
// volume of the target's, initialized under its label: rsync -aHX with the
// primary's volume bound read-only, then the databases through the backup
// API with it bound read-write, for a WAL reader's shared memory. Only the
// two volumes are visible, each at its own path. Special files are left
// out: the sandbox refuses mknod, and a backend's can make none but a
// socket, which is its own runtime state.
func (b *Broker) seedFiles(ctx context.Context, scope string, r seedRes) (int64, error) {
	vols, err := b.seedVolumes(scope, r)
	if err != nil || vols == nil {
		return 0, err
	}
	defer vols.release()
	from, to := vols.from.Dir, vols.to.Dir
	strict, args := "", []string{"rsync", "-aHX", "--no-D", "--numeric-ids"} // no FIFO, socket or device: confine refuses mknod
	if r.typ == "sqlite" {
		strict = r.name + ".sqlite"
		for _, s := range []string{"", "-wal", "-shm", "-journal"} {
			args = append(args, "--exclude=/"+strict+s)
		}
	}
	_, err = seedRun(ctx, confine.Cmd{Argv: append(args, from+"/", to+"/"),
		Binds: []sandbox.Bind{viewBind(vols.from, true), viewBind(vols.to, false)}, Timeout: seedTimeout, MaxOutput: seedListMax, Truncate: true})
	if code, ok := confine.ExitCode(err); err != nil && (!ok || code != 24) { // 24: files vanished mid-copy
		return 0, fmt.Errorf("rsync: %w", err)
	}
	out, err := seedRun(ctx, confine.Cmd{Argv: []string{"python3", "-I", "-", from, to, strict},
		Binds: []sandbox.Bind{viewBind(vols.from, false), viewBind(vols.to, false)}, Stdin: strings.NewReader(seedPy), Timeout: seedTimeout, MaxOutput: seedReportMax})
	if err != nil {
		return 0, fmt.Errorf("sqlite backup: %w", err)
	}
	for _, line := range bytes.Split(bytes.TrimSpace(out.Stdout), []byte("\n")) {
		var db struct {
			Rel, Error string
			OK, Strict bool
		}
		switch {
		case len(line) == 0:
		case json.Unmarshal(line, &db) != nil:
			return 0, fmt.Errorf("sqlite backup: unreadable report %q", line)
		case !db.OK && db.Strict:
			return 0, fmt.Errorf("%s: %s", db.Rel, db.Error)
		case !db.OK:
			slog.Warn("seed: a database in a filesystem resource was copied file by file, not at one point in time",
				"resource", r.name, "file", db.Rel, "err", db.Error)
		}
	}
	if err := vols.check(); err != nil {
		return 0, err
	}
	n, _ := dirUsage(b.resenc.CipherDir(r.to.DirKey, r.to.Name)) // cipher dirs are xbind's own
	return n, nil
}

// viewBind is h's view at its own path in a confined run, which fails where the
// view is gone by then: a copy must not write to the bare folder under it.
func viewBind(h *resenc.Held, ro bool) sandbox.Bind {
	return sandbox.Bind{Src: h.Dir, Dst: h.Dir, RO: ro, Dev: h.Device()} // bind-ok: a resource's mount under .xbin/resenc: entries xbind made, which no backend has the parent of
}

// seedPair is the two volumes a resource is copied between through their
// views, held and mounted from before the first step of the copy to its end.
type seedPair struct{ from, to *resenc.Held }

func (p *seedPair) release() { p.from.Release(); p.to.Release() }

// check is why the copy doesn't count: a view went away in the middle, which
// ends a walk of it early and without an error (a seal, a gocryptfs that
// died).
func (p *seedPair) check() error { return cmp.Or(p.from.Err(), p.to.Err()) }

// seedVolumes has r's volume in the primary's namespace and a fresh one in
// the target's; nil when the primary's was never written, and then the target
// starts empty and nothing is made.
func (b *Broker) seedVolumes(scope string, r seedRes) (*seedPair, error) {
	if b.resenc == nil {
		return nil, nil
	}
	if made, err := b.resenc.Made(r.from.DirKey, r.from.Name); err != nil || !made {
		return nil, err
	}
	from, err := b.seedVolume(r.from, scope, r.typ)
	if err != nil {
		return nil, fmt.Errorf("the primary's %s isn't mounted: %w", r.name, err)
	}
	to, err := b.seedVolume(r.to, scope, r.typ)
	if err != nil {
		from.Release()
		return nil, fmt.Errorf("the new volume of %s didn't mount: %w", r.name, err)
	}
	return &seedPair{from, to}, nil
}

func (b *Broker) seedVolume(k resKeys, scope, typ string) (*resenc.Held, error) {
	h, err := b.actVolume(aSeed, k, scope, typ, false)
	if err != nil {
		return nil, err
	}
	if err := b.noteVolumeType(k, scope, typ, false); err != nil {
		h.Release()
		return nil, err
	}
	return h, nil
}

// seedCipher copies a single-tenant volume, whose virtual owners, modes and
// whiteouts no copy through the mount keeps (§8.3; stopped only): nobody has
// either volume meanwhile, and every cached write of the primary's has
// reached its ciphertext, because its gocryptfs has ended. The cipher
// directory is copied with cp -a in confine, and its config re-wrapped under
// the target's label. The copy shares the primary volume's master key, as
// documented for this mode.
func (b *Broker) seedCipher(ctx context.Context, scope string, r seedRes) (int64, error) {
	if b.resenc == nil {
		return 0, nil
	}
	if made, err := b.resenc.Made(r.from.DirKey, r.from.Name); err != nil || !made {
		return 0, err
	}
	done, err := b.excludeVolumes("a seed", r.from.volume(), r.to.volume())
	if err != nil {
		return 0, err
	}
	defer done()
	src, dst := b.resenc.CipherDir(r.from.DirKey, r.from.Name), b.resenc.CipherDir(r.to.DirKey, r.to.Name)
	err = os.RemoveAll(dst) // xbind's own, and empty after the wipe
	if err == nil {
		err = b.forgetVolumeType(r.to) // the copy carries the source's diriv: no record of the target's from before
	}
	if err == nil {
		err = os.MkdirAll(dst, 0o700)
	}
	if err != nil {
		return 0, err
	}
	// bind-ok: src and dst are two resources' ciphertext directories under data/resources-enc, which no sandbox is given (dst removed and made again by xbind just above)
	if _, err := seedRun(ctx, confine.Cmd{Argv: []string{"cp", "-a", "--reflink=auto", src + "/.", dst + "/"},
		Dir: dst, Binds: []sandbox.Bind{confine.RO(src)}, Timeout: seedTimeout, MaxOutput: seedListMax, Truncate: true}); err != nil {
		return 0, fmt.Errorf("cp: %w", err)
	}
	if err := seedRewrap(b, dst, r.from.FSLabel, r.to.FSLabel); err != nil {
		return 0, err
	}
	done()
	to, err := b.seedVolume(r.to, scope, r.typ)
	if err != nil {
		return 0, fmt.Errorf("%s doesn't open under its new key after the re-wrap: %w", r.name, err)
	}
	to.Release()
	n, _ := dirUsage(dst)
	return n, nil
}

// seedRewrap is rewrap; a test whose volumes are no real ones stands in.
var seedRewrap = (*Broker).rewrap

// rewrap re-encrypts cipher's gocryptfs.conf (the master key) from label
// from's password to label to's: gocryptfs -passwd reads both on stdin, fed
// as resenc feeds its runs.
func (b *Broker) rewrap(cipher, from, to string) error {
	bin := resenc.Resolve()
	if bin == "" || b.barrier == nil {
		return errors.New("gocryptfs isn't available")
	}
	var pw [2]string
	for i, label := range []string{from, to} {
		k, err := b.barrier.DeriveKey("fs:" + label)
		if err != nil {
			return err
		}
		pw[i] = base64.RawStdEncoding.EncodeToString(k) // resenc's password encoding
		clear(k)
	}
	cmd := exec.Command(bin, "-passwd", "-q", cipher) // exec-ok: gocryptfs -passwd on a cipher dir under data/, xbind's own (L12)
	cmd.Stdin = strings.NewReader(pw[0] + "\n" + pw[1] + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("gocryptfs -passwd: %v: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// ---- blob: in process, beneath the volume ----

// seedWalk is backup.Walk; tests do something in the middle of a copy.
var seedWalk = backup.Walk

// seedBlob copies a blob volume's regular files and directories (§8.3),
// which only the API writes and no sandbox is bound to, each opened beneath
// the primary's mount, links and special files skipped; then counts what
// the target holds: file counts and bytes must match. A volume a backend
// had (mounted as a filesystem or sqlite resource, volumetype.go) is no
// blob, and is refused as the blob plane refuses it.
func (b *Broker) seedBlob(ctx context.Context, scope string, r seedRes) (int64, error) {
	if msg := b.blobKindRefusal(r.from, resTarget{Scope: scope, Name: r.name}); msg != "" {
		return 0, errors.New(msg) // a backend's volume is no blob to copy, as the blob plane says (volumetype.go)
	}
	vols, err := b.seedVolumes(scope, r)
	if err != nil || vols == nil {
		return 0, err
	}
	defer vols.release()
	from, err := openTop(vols.from)
	if err != nil {
		return 0, err
	}
	defer from.Close()
	root, err := vols.to.Root() // everything is written beneath it: once its view is gone, by a path it would land on the disk in plain
	if err != nil {
		return 0, err
	}
	defer root.Close()
	to := newDestTree(root)
	var files, got [2]int64 // count, bytes
	err = seedWalk(from, nil, func(rel string, f *os.File, isDir bool) error {
		if isDir {
			return to.mkdirAll(rel)
		}
		fi, err := f.Stat()
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		r := &countReader{r: f}
		err = to.write(rel, fi.Mode().Perm(), r)
		files[0], files[1] = files[0]+1, files[1]+r.n
		return err
	})
	if err != nil {
		return 0, err
	}
	copied, err := openTop(vols.to)
	if err != nil {
		return 0, err
	}
	defer copied.Close()
	err = backup.Walk(copied, nil, func(_ string, f *os.File, isDir bool) error {
		if isDir {
			return nil
		}
		fi, err := f.Stat()
		if err == nil {
			got[0], got[1] = got[0]+1, got[1]+fi.Size()
		}
		return err
	})
	if err = cmp.Or(err, vols.check()); err != nil || got != files {
		return 0, cmp.Or(err, fmt.Errorf("verifying: copied %d files (%d bytes), the copy holds %d (%d bytes)", files[0], files[1], got[0], got[1]))
	}
	n, _ := dirUsage(b.resenc.CipherDir(r.to.DirKey, r.to.Name)) // cipher dirs are xbind's own
	return n, nil
}

// countReader counts what is read through it.
type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}
