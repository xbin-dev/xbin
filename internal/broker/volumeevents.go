package broker

// volumeevents.go: what the gocryptfs of an encrypted volume says of its files
// (resenc.Event): a line in xbind's log, and for a file that can't be read an
// alert for the admins, until one of them dismisses it.
//
// What is in a person's volume is theirs: the log and the alert say whose
// partition and which resource, and never name a file in it
// (docs/partitions.md).

import (
	"cmp"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/server"
)

const (
	unreadableKind    = "unreadable-file" // the alert's kind in GET /alerts
	unreadableDismiss = "/unreadable-files/dismiss"
	unreadableDocs    = "/docs/resources.md"

	// So many files are told of at most, dismissed or not, while xbind runs,
	// and so many alerts are shown at once: a disk that dies has thousands.
	mostUnreadable, mostUnreadableShown = 1000, 10
)

// unreadableFiles is the files that couldn't be read since xbind started. Each
// is told once: a page of a database that nobody but a backup reads stays
// unreadable for months, though the database is whole.
type unreadableFiles struct {
	mu    sync.Mutex
	known map[string]bool // volume and path; the volume alone where no path may be told
	open  []unreadableFile
	last  int
}

// unreadableFile is one that nobody has dismissed.
type unreadableFile struct {
	id    int
	alert Alert
}

// volumeEvent takes what a volume's gocryptfs says (resenc.Manager.OnEvent).
func (b *Broker) volumeEvent(e resenc.Event) {
	owner, tile, named := b.volumeOwner(e.ScopeKey)
	where := e.Name // the resource
	if named && e.Path != "" {
		where += "/" + printable(e.Path)
	}
	log := func(msg string) {
		slog.Warn("resource encryption: "+msg, "of", owner, "file", where, "block", e.Block)
	}
	switch e.Kind {
	case "up":
	case resenc.Unreadable:
		log("a file can't be read")
		b.lostFiles.add(e, tile, named, unreadableText(owner, where, named, strings.HasSuffix(e.Path, "/")))
	case "empty":
		log("a block that can't be read reads as empty; SQLite puts it right")
	case "mended":
		log("what a power cut or a kill had left half written is whole again")
	case "cut":
		log("a power cut or a kill stopped a write to a database's log or journal, and the file ends before it; what was synced is there")
	case "left":
		log("a power cut or a kill stopped a write to a database's log or journal, and the file is left as it is; the database may refuse to open")
	case "unprotected":
		log("its databases have no undo log now (a full disk?): a power cut may damage one that is being written")
	default: // of a later gocryptfs
		log("its gocryptfs says: " + printable(e.Kind))
	}
}

// volumeOwner says whose volume the one with directory key dirKey is, in words
// for admins, and which tile's (its scope; "" for the workspace's own). named:
// what is in it may be named too. That is so only where it is certain that it
// is no person's.
func (b *Broker) volumeOwner(dirKey string) (owner, tile string, named bool) {
	if scope, dep, pkey, ok := partitionNS(strings.TrimSuffix(dirKey, "/fs")); ok {
		return b.partitionNSLabel(nsID{scope: scope, dep: dep, pkey: pkey}), scope, false
	}
	if scope, dep, ok := nsVolume(dirKey); ok {
		return scope + "'s deployment " + dep, scope, true
	}
	if scope := b.Reg.ScopeKeyHolder(dirKey); scope != "" {
		return scope, scope, true
	}
	if dirKey == "workspace" {
		return "the workspace", "", true
	}
	return cmp.Or(dirKey, "a deleted tile"), "", false
}

// unreadableText is the alert's message.
func unreadableText(owner, where string, named, folder bool) string {
	switch {
	case !named:
		return fmt.Sprintf("A file in %s can't be read (resource %s). A database may be whole all the same.", owner, where)
	case folder:
		return fmt.Sprintf("A folder of %s can't be read: %s", owner, where)
	}
	return fmt.Sprintf("A file of %s can't be read: %s. A database may be whole all the same.", owner, where)
}

// printable is a name for a line of text: any program may have made it.
func printable(name string) string {
	name = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 200 { // the end says which file it is
		return "…" + string(r[len(r)-200:])
	}
	return name
}

// add takes a file that can't be read, unless it was told before.
func (u *unreadableFiles) add(e resenc.Event, tile string, named bool, text string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	key := e.ScopeKey + "\x00" + e.Name + "\x00" + e.Path
	if !named {
		key = e.ScopeKey + "\x00" + e.Name // the alert would say the same again
	}
	if u.known[key] || len(u.known) >= mostUnreadable {
		return
	}
	if u.known == nil {
		u.known = map[string]bool{}
	}
	u.known[key] = true
	u.last++
	u.open = append(u.open, unreadableFile{u.last, Alert{Level: "warn", Kind: unreadableKind, Tile: tile, Message: text,
		Dismiss: unreadableDismiss + "?id=" + strconv.Itoa(u.last)}})
}

// alerts is what admins see: the first few, and how many there are more.
func (u *unreadableFiles) alerts() []Alert {
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []Alert
	for i, f := range u.open {
		if i == mostUnreadableShown {
			out = append(out, Alert{Level: "warn", Kind: unreadableKind, Dismiss: unreadableDismiss,
				Message: fmt.Sprintf("%d more files can't be read: the server's disk may be failing. xbind's log names them.", len(u.open)-i)})
			break
		}
		out = append(out, f.alert)
	}
	return out
}

// dismiss ends the alert id, or all of them for "", and answers how many.
func (u *unreadableFiles) dismiss(id string) (n int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	keep := u.open[:0]
	for _, f := range u.open {
		if id == "" || id == strconv.Itoa(f.id) {
			n++
		} else {
			keep = append(keep, f)
		}
	}
	u.open = keep
	return n
}

// apiUnreadableDismiss is POST /unreadable-files/dismiss?id=: an admin's, and
// the shell's that an admin drives, which shows the alert.
func (b *Broker) apiUnreadableDismiss(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	if !b.IsAdmin(p) && !b.AdminShell(p) {
		server.WriteError(w, http.StatusForbidden, "admin only", unreadableDocs)
		return
	}
	n := b.lostFiles.dismiss(r.URL.Query().Get("id"))
	slog.Info("audit", "who", p.From(), "method", "POST", "path", unreadableDismiss, "status", http.StatusOK, "dismissed", n)
	server.WriteJSON(w, http.StatusOK, map[string]int{"dismissed": n})
}
