package broker

// volumeevents.go: what the gocryptfs of an encrypted volume says of its files
// (resenc.Event). Each file is told once while xbind runs: a page of a database
// that nobody but a backup reads stays unreadable for months, though the
// database is whole. It is a line in xbind's log, and for files that can't be
// read an alert for the admins, one for each volume, until one of them dismisses
// it. However many files a volume has lost, it hides no other volume's.
//
// What is in a person's volume is theirs: the log and the alert say whose
// partition and which resource, and never name a file in it
// (docs/partitions.md).

import (
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	unreadableKind    = "unreadable-file" // the alert's kind in GET /alerts
	unreadableDismiss = "/unreadable-files/dismiss"
	unreadableDocs    = "/docs/resources.md"

	mostTold    = 1000 // files of a volume, of each kind: a disk that dies has more than anybody wants to read
	mostInAlert = 3    // of them by name in an alert, the others are counted
	mostShown   = 10   // volumes with an alert of their own at once, the others are counted
)

// volumeTroubles is what the volumes' gocryptfs have said since xbind started.
type volumeTroubles struct {
	mu sync.Mutex
	of map[string]*volumeTrouble // by directory key and name
}

type volumeTrouble struct {
	volumeOwner
	res  string                     // the volume's resource
	told map[string]map[string]bool // of which files each kind was told
	open []string                   // the files that can't be read, but for those an admin has dismissed
}

// volumeOwner says whose a volume is.
type volumeOwner struct {
	words      string // for admins
	scope, dep string // the tile's, "" for the workspace's own; the deployment beyond main
	named      bool   // its files may be named
}

// volumeEvent takes what a volume's gocryptfs says (resenc.Manager.OnEvent).
func (b *Broker) volumeEvent(e resenc.Event) {
	var msg string
	switch e.Kind {
	case "up":
		return
	case resenc.Unreadable:
		msg = "a file can't be read"
	case "empty":
		msg = "a block that can't be read reads as empty; SQLite puts it right"
	case "mended":
		msg = "a name that was lost, or a folder's names, are back"
	default: // of a later gocryptfs
		msg = "its gocryptfs says: " + printable(e.Kind)
	}
	if v, news := b.troubles.take(e, b.volumeOwnerOf); news {
		slog.Warn("resource encryption: "+msg, "of", v.words, "file", v.file(printable(e.Path)), "block", e.Block)
	}
}

// volumeOwnerOf says whose the volume with directory key dirKey is. What is in
// it may be named only where it is certain that it is no person's.
func (b *Broker) volumeOwnerOf(dirKey string) volumeOwner {
	if scope, dep, pkey, ok := partitionNS(strings.TrimSuffix(dirKey, "/fs")); ok {
		o := volumeOwner{words: b.partitionNSLabel(nsID{scope: scope, dep: dep, pkey: pkey}), scope: scope}
		if dep != util.MainDeployment {
			o.words, o.dep = o.words+" in deployment "+dep, dep
		}
		return o
	}
	if scope, dep, ok := nsVolume(dirKey); ok {
		return volumeOwner{words: scope + "'s deployment " + dep, scope: scope, dep: dep, named: true}
	}
	if scope := b.Reg.ScopeKeyHolder(dirKey); scope != "" {
		return volumeOwner{words: scope, scope: scope, named: true}
	}
	if dirKey == "workspace" {
		return volumeOwner{words: "the workspace", named: true}
	}
	return volumeOwner{words: dirKey}
}

// file is what may be said of the file at path ("": it is about them all).
func (v *volumeTrouble) file(path string) string {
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

// take notes e and answers its volume, and whether it is news.
func (t *volumeTroubles) take(e resenc.Event, ownerOf func(dirKey string) volumeOwner) (*volumeTrouble, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	key := e.ScopeKey + "/" + e.Name
	v := t.of[key]
	if v == nil {
		v = &volumeTrouble{volumeOwner: ownerOf(e.ScopeKey), res: e.Name, told: map[string]map[string]bool{}}
		if t.of == nil {
			t.of = map[string]*volumeTrouble{}
		}
		t.of[key] = v
	}
	path, told := printable(e.Path), v.told[e.Kind]
	if told == nil {
		told = map[string]bool{}
		v.told[e.Kind] = told
	}
	if told[path] || len(told) >= mostTold {
		return v, false
	}
	told[path] = true
	if e.Kind == resenc.Unreadable {
		v.open = append(v.open, path)
	}
	return v, true
}

// text is the alert's message: how many files, and the first few by name.
func (v *volumeTrouble) text() string {
	n := len(v.open)
	what, whole := fmt.Sprintf("%d files of %s", n, v.words), " A database may be whole all the same."
	switch {
	case len(v.told[resenc.Unreadable]) >= mostTold: // the others weren't counted
		what = "At least " + what
	case n == 1 && strings.HasSuffix(v.open[0], "/"):
		what, whole = "A folder of "+v.words, ""
	case n == 1:
		what = "A file of " + v.words
	}
	if !v.named {
		return fmt.Sprintf("%s can't be read (resource %s).%s", what, v.res, whole)
	}
	var names []string
	for _, path := range v.open[:min(n, mostInAlert)] {
		names = append(names, v.file(path))
	}
	if n > mostInAlert {
		names = append(names, fmt.Sprintf("%d more in xbind's log", n-mostInAlert))
	}
	return fmt.Sprintf("%s can't be read: %s.%s", what, strings.Join(names, ", "), whole)
}

// alerts is what admins see: a volume each, and how many more there are.
func (t *volumeTroubles) alerts() (out []Alert) {
	t.mu.Lock()
	defer t.mu.Unlock()
	more := 0
	for _, key := range slices.Sorted(maps.Keys(t.of)) {
		v := t.of[key]
		switch {
		case len(v.open) == 0:
		case len(out) == mostShown:
			more++
		default:
			out = append(out, Alert{Level: "warn", Kind: unreadableKind, Tile: v.scope, Deployment: v.dep, Message: v.text(),
				Dismiss: unreadableDismiss + "?volume=" + url.QueryEscape(key) + "&files=" + strconv.Itoa(len(v.open))})
		}
	}
	if more > 0 {
		out = append(out, Alert{Level: "warn", Kind: unreadableKind, Dismiss: unreadableDismiss,
			Message: fmt.Sprintf("Files of %d more volumes can't be read. xbind's log names them.", more)})
	}
	return out
}

// dismiss ends the alert of volume, or all of them for "", and answers how many
// files that were. files is how many the alert had (0: all there are): what came
// to it after that stays.
func (t *volumeTroubles) dismiss(volume string, files int) (n int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for key, v := range t.of {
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
	n := b.troubles.dismiss(volume, files)
	slog.Info("audit", "who", p.From(), "method", "POST", "path", unreadableDismiss, "status", http.StatusOK, "volume", printable(volume), "dismissed", n)
	server.WriteJSON(w, http.StatusOK, map[string]int{"dismissed": n})
}
