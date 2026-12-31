package broker

// cutoff.go: nobody keeps an act from a tile's data for good.
//
// An act that removes or replaces data waits until nobody is at it
// (volumeacts.go). Backends and sandboxes it stops. What is left are the
// requests that xbind itself answers, a download, an upload, a key that is
// written, and a backup of the data. Each of them ends only when somebody else
// has done his part: a phone that is out of reach reads nothing more, a page
// can send one byte a minute, an archiver can hang. So the act gives them actWait,
// and then cuts off those that are in its way:
//
//   - a download ends short, which no client takes for the whole file;
//   - what an upload was writing is as it was before, and its client is answered
//     that it was cut off, and when to try again;
//   - a backup fails and says why, and nothing of it is kept. A scheduled one
//     begins again when the act is over.
//
// Only an act that gets through with that cuts anybody off: with a sandbox in
// its way that doesn't end it is refused, and the download beside it goes on.

import (
	"cmp"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// cutWait is how long an act waits for who was cut off: his handler has to come
// back, a backup to put down the file that it is reading.
var cutWait = 10 * time.Second

// Who can be cut off, as the volumes' users are named (resenc.Use).
const (
	aDownload = "a download"
	anUpload  = "an upload"
	aBackup   = "a backup"
)

// nsUse is one of them at work on a namespace's data.
type nsUse struct {
	who string
	cut func(act string)
}

// cuttable notes that who is at work on id's data until done. cut makes him let
// go of it: it returns at once, and isn't called any more once done was.
func (b *Broker) cuttable(id nsID, who string, cut func(act string)) (done func()) {
	t, u := b.nsTab(), &nsUse{who, cut}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.uses[id] == nil {
		t.uses[id] = map[*nsUse]bool{}
	}
	t.uses[id][u] = true
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if delete(t.uses[id], u); len(t.uses[id]) == 0 {
			delete(t.uses, id)
		}
	}
}

// cutOff cuts off, for act, everybody that at says of the namespaces it says.
func (b *Broker) cutOff(act string, at func(id nsID, who string) bool) {
	t := b.nsTab()
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, uses := range t.uses {
		for u := range uses {
			if at(id, u.who) {
				slog.Warn("cut off, because it kept an act from the data", "who", u.who, "act", act, "scope", id.scope, "deployment", id.dep, "partition", id.pkey)
				u.cut(act)
			}
		}
	}
}

// cutUsers cuts off, for act, those who have volumes in folders, if used names
// nobody else.
func (b *Broker) cutUsers(act string, used *resenc.InUseError, folders []string) bool {
	for _, by := range used.By {
		if by != aDownload && by != anUpload && by != aBackup {
			return false
		}
	}
	b.cutOff(act, func(id nsID, _ string) bool {
		k, err := nsKeysFor(id.scope, id.dep, id.pkey)
		at := cmp.Or(k.NS, k.DirKey) + "/"
		return err == nil && slices.ContainsFunc(folders, func(f string) bool { return strings.HasPrefix(at, f+"/") || strings.HasPrefix(f+"/", at) })
	})
	return true
}

// A request is cut off by the end of its connection's patience: the read, or the
// write, that its handler waits in returns, and none after it waits.
func stopReading(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now())
}
func stopWriting(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now())
}

// writeCutOff answers an upload that was cut off, whose body couldn't be read to
// its end for err; false if it was something else. Nothing but a cut gives the
// reading of a body a deadline.
func writeCutOff(w http.ResponseWriter, err error) bool {
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		return false
	}
	w.Header().Set("Retry-After", nsRetryAfter)
	server.WriteError(w, http.StatusServiceUnavailable, "cut off, and nothing was written: the data is being reset, restored, copied or deleted", "/docs/protocol.md")
	return true
}

// whoseData names id for people.
func (b *Broker) whoseData(id nsID) string {
	switch {
	case id.pkey != "":
		return b.partitionNSLabel(id)
	case id.dep != util.MainDeployment:
		return deploymentOf(id.scope, id.dep)
	}
	return id.scope
}
