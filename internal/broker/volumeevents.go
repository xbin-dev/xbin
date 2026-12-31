package broker

// volumeevents.go: what the gocryptfs of an encrypted volume says of its files
// (resenc.Event) is a line in xbind's log. For files that can't be read it is an
// alert for the admins too, one for each volume, until one of them dismisses it:
// however many files a volume has lost, it hides no other volume's.
//
// A file that can't be read is told once while xbind runs: a page of a database
// that nobody but a backup reads stays so for months, though the database is
// whole.
//
// A volume that can't be mounted at all is an alert, too (unmountable).
//
// What is in a person's volume is theirs: the log and the alert say whose
// partition and which resource, and never name a file in it
// (docs/partitions.md).

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"path"
	"slices"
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

	mostTold  = 1000 // files of one volume: a disk that dies has more than anybody wants to read
	mostShown = 10   // volumes with an alert of their own at once, the others are counted
	mostOfWhy = 600  // letters of what gocryptfs said
)

// unreadableFiles is the files that couldn't be read since xbind started.
type unreadableFiles struct {
	mu sync.Mutex
	of map[string]*unreadableVolume // by directory key and name
}

type unreadableVolume struct {
	id    nsID // whose it is
	of    string
	named bool            // its files may be named
	res   string          // the volume's resource
	told  map[string]bool // its files that were told
	open  []string        // those of them that no admin has dismissed
}

// volumeEvent takes what a volume's gocryptfs says (resenc.Manager.OnEvent).
func (b *Broker) volumeEvent(e resenc.Event) {
	id, known := b.volumeNS(e.ScopeKey)
	v := unreadableVolume{id: id, of: b.whoseData(id), named: known && id.pkey == "", res: e.Name} // named only where it is certain that it is no person's
	if !known {
		v.of = e.ScopeKey
	}
	path, msg := printable(e.Path), ""
	switch e.Kind {
	case "up":
		return
	case resenc.Unreadable:
		if !b.lostFiles.add(e.ScopeKey+"/"+e.Name, v, path) {
			return
		}
		msg = "a file can't be read"
	case "empty":
		msg = "a block that can't be read reads as empty; SQLite puts it right"
	case "mended":
		msg = "what a power cut or a kill had left half written is whole again"
	case "cut":
		msg = "a power cut or a kill stopped a write to a database's log or journal, and the file ends before it; what was synced is there"
	case "left":
		msg = "a power cut or a kill stopped a write to a database's log or journal, and the file is left as it is; the database may refuse to open"
		if path == "" { // of all of them
			msg = "what a power cut or a kill left half written of its databases stays so until the volume is mounted again; one of them may refuse to open"
		}
	case "unprotected":
		msg = "its databases have no undo log now (a full disk, or the volume's folder is locked by another?): a power cut may damage one that is being written"
	case "full":
		msg = "the disk is full: what was there where a write stopped half way is kept in memory until there is some room; make room before xbind is stopped"
	default: // of a later gocryptfs
		msg = "its gocryptfs says: " + printable(e.Kind)
	}
	slog.Warn("resource encryption: "+msg, "of", v.of, "file", v.file(path), "block", e.Block)
}

// file is what may be said of v's file at path. ("": it is about the volume.)
func (v unreadableVolume) file(path string) string {
	if !v.named || path == "" {
		return v.res
	}
	return v.res + "/" + strings.TrimPrefix(path, "/") // (its top folder is "/")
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

// add takes a file of volume, which is v, that can't be read. It answers false
// if that was told before.
func (u *unreadableFiles) add(volume string, v unreadableVolume, path string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.of == nil {
		u.of = map[string]*unreadableVolume{}
	}
	if u.of[volume] == nil {
		v.told = map[string]bool{}
		u.of[volume] = &v
	}
	was := u.of[volume]
	if was.told[path] || len(was.told) >= mostTold {
		return false
	}
	was.told[path] = true
	was.open = append(was.open, path)
	return true
}

// text is the alert's message, with the first few files by name.
func (v *unreadableVolume) text() string {
	what := " (resource " + v.res + ")"
	if v.named {
		var names []string
		for _, path := range v.open {
			names = append(names, v.file(path))
		}
		what = ": " + few(names, 0)
	}
	return "Files of " + v.of + " can't be read" + what + ". A database may be whole all the same."
}

// volumeAlerts is what admins, and the shell an admin drives, see of encrypted
// volumes, and of data that an act left half done (restoredata.go).
func (b *Broker) volumeAlerts() []Alert {
	return slices.Concat(b.unmountable(), b.lostFiles.alerts(), b.partialAlerts())
}

// brief is a reason as an alert has it: on one line, and not all of a long one.
func brief(why string) string {
	why = strings.Join(strings.Fields(why), " ")
	if r := []rune(why); len(r) > mostOfWhy {
		why = string(r[:mostOfWhy]) + "…"
	}
	return why
}

// alerts is what admins see: a volume each, and how many more there are.
func (u *unreadableFiles) alerts() (out []Alert) {
	u.mu.Lock()
	defer u.mu.Unlock()
	more := 0
	for _, key := range slices.Sorted(maps.Keys(u.of)) {
		v := u.of[key]
		switch {
		case len(v.open) == 0:
		case len(out) == mostShown:
			more++
		default:
			out = append(out, v.id.alert(Alert{Level: "warn", Kind: unreadableKind, Message: v.text(),
				Dismiss: unreadableDismiss + "?volume=" + url.QueryEscape(key) + "&files=" + strconv.Itoa(len(v.open))}))
		}
	}
	if more > 0 {
		out = append(out, Alert{Level: "warn", Kind: unreadableKind, Dismiss: unreadableDismiss,
			Message: fmt.Sprintf("Files of %d more volumes can't be read. xbind's log names them.", more)})
	}
	return out
}

// unmountableKind is the alert's kind for volumes that can't be mounted.
const unmountableKind = "unmountable-volume"

// unmountable is what admins see of volumes that couldn't be mounted the last
// time somebody needed them: what needs one doesn't start, and only an admin can
// bring back a key that is lost, or change what the server allows. A row for each
// cause, which is the same for all of them where the server allows no more mounts.
// It goes once a mount works, with the volume, or once nobody declares it: that is
// how an old one that nothing opens is let be.
func (b *Broker) unmountable() (out []Alert) {
	if b.resenc == nil {
		return nil
	}
	of := map[string][]string{} // why → the volumes
	for key, err := range b.resenc.Failures() {
		id, known := b.volumeNS(path.Dir(key))
		if res, unread := b.declaredIn(id.scope, id.dep); !known || res[path.Base(key)].Type == "" && unread == nil {
			continue // its tile is gone, or has no such resource any more
		}
		if inner := errors.Unwrap(err); inner != nil {
			err = inner // without the volume's name
		}
		why := brief(b.hostErr(err).Error())
		of[why] = append(of[why], key)
	}
	whys := slices.Sorted(maps.Keys(of))
	for i, why := range whys {
		if i == mostShown {
			more := 0
			for _, why := range whys[i:] {
				more += len(of[why])
			}
			return append(out, Alert{Level: "warn", Kind: unmountableKind,
				Message: fmt.Sprintf("%d more volumes couldn't be mounted when they were last needed. xbind's log says why.", more)})
		}
		var names []string
		for _, key := range slices.Sorted(slices.Values(of[why])) {
			names = append(names, b.volumeWords(key))
		}
		a := Alert{Level: "warn", Kind: unmountableKind, Message: few(names, 0) + " couldn't be mounted when last needed: " + why}
		if id, known := b.volumeNS(path.Dir(of[why][0])); known && len(names) == 1 {
			a = id.alert(a)
		}
		out = append(out, a)
	}
	return out
}

// dismiss ends the alert of volume, or all of them for "", and answers how many
// files that were. files is how many the alert had (0: all there are): what came
// to it after that stays.
func (u *unreadableFiles) dismiss(volume string, files int) (n int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for key, v := range u.of {
		if volume == "" || volume == key {
			k := len(v.open)
			if files > 0 {
				k = min(k, files)
			}
			v.open = v.open[k:]
			n += k
		}
	}
	return n
}

// apiUnreadableDismiss is POST /unreadable-files/dismiss?volume=&files=: an
// admin's, and the shell's that an admin drives, which shows the alert.
func (b *Broker) apiUnreadableDismiss(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	if !b.IsAdmin(p) && !b.AdminShell(p) {
		server.WriteError(w, http.StatusForbidden, "admin only", unreadableDocs)
		return
	}
	volume := r.URL.Query().Get("volume")
	files, _ := strconv.Atoi(r.URL.Query().Get("files"))
	n := b.lostFiles.dismiss(volume, files)
	slog.Info("audit", "who", p.From(), "method", "POST", "path", unreadableDismiss, "status", http.StatusOK, "volume", printable(volume), "dismissed", n)
	server.WriteJSON(w, http.StatusOK, map[string]int{"dismissed": n})
}
