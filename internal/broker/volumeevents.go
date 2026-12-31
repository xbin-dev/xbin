package broker

// volumeevents.go: what the gocryptfs of an encrypted volume says of its files
// (resenc.Event) is a line in xbind's log. For files that can't be read it is an
// alert for the admins too, one for each volume, until one of them dismisses it.
// However many files a volume has lost, it hides no other volume's.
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
	"cmp"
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
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	unreadableKind    = "unreadable-file" // the alert's kind in GET /alerts
	unreadableDismiss = "/unreadable-files/dismiss"
	unreadableDocs    = "/docs/resources.md"

	mostTold    = 1000 // files of one volume: a disk that dies has more than anybody wants to read
	mostInAlert = 3    // of them by name in an alert, the others are counted
	mostShown   = 10   // volumes with an alert of their own at once, the others are counted
	mostOfWhy   = 600  // letters of what gocryptfs said
)

// unreadableFiles is the files that couldn't be read since xbind started.
type unreadableFiles struct {
	mu sync.Mutex
	of map[string]*unreadableVolume // by directory key and name
}

type unreadableVolume struct {
	volumeOwner
	res  string          // the volume's resource
	told map[string]bool // its files that were told
	open []string        // those of them that no admin has dismissed
}

// volumeOwner says whose a volume is.
type volumeOwner struct {
	words      string // for admins
	scope, dep string // the tile's, "" for the workspace's own; the deployment beyond main
	named      bool   // its files may be named
}

// volumeEvent takes what a volume's gocryptfs says (resenc.Manager.OnEvent).
func (b *Broker) volumeEvent(e resenc.Event) {
	owner, path, msg := b.volumeOwnerOf(e.ScopeKey), printable(e.Path), ""
	switch e.Kind {
	case "up":
		return
	case resenc.Unreadable:
		if !b.lostFiles.add(e.ScopeKey+"/"+e.Name, owner, e.Name, path) {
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
	slog.Warn("resource encryption: "+msg, "of", owner.words, "file", owner.file(e.Name, path), "block", e.Block)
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

// file is what may be said of the file at path in the volume of res. ("": it is
// about the volume.)
func (o volumeOwner) file(res, path string) string {
	if !o.named || path == "" {
		return res
	}
	return res + "/" + strings.TrimPrefix(path, "/") // (its top folder is "/")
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

// add takes a file of volume, owner's, that can't be read. It answers false if
// that was told before.
func (u *unreadableFiles) add(volume string, owner volumeOwner, res, path string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	v := u.of[volume]
	if v == nil {
		if u.of == nil {
			u.of = map[string]*unreadableVolume{}
		}
		v = &unreadableVolume{volumeOwner: owner, res: res, told: map[string]bool{}}
		u.of[volume] = v
	}
	if v.told[path] || len(v.told) >= mostTold {
		return false
	}
	v.told[path] = true
	v.open = append(v.open, path)
	return true
}

// text is the alert's message: how many files, and the first few by name.
func (v *unreadableVolume) text() string {
	n := len(v.open)
	what, whole := fmt.Sprintf("%d files of %s", n, v.words), " A database may be whole all the same."
	switch {
	case len(v.told) >= mostTold: // the others weren't counted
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
		names = append(names, v.file(v.res, path))
	}
	if n > mostInAlert {
		names = append(names, fmt.Sprintf("%d more in xbind's log", n-mostInAlert))
	}
	return fmt.Sprintf("%s can't be read: %s.%s", what, strings.Join(names, ", "), whole)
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
		o := b.volumeOwnerOf(path.Dir(key))
		if res, unread := b.declaredIn(o.scope, cmp.Or(o.dep, util.MainDeployment)); res[path.Base(key)].Type == "" && unread == nil {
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
		if len(names) == 1 {
			o := b.volumeOwnerOf(path.Dir(of[why][0]))
			a.Tile, a.Deployment = o.scope, o.dep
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
