package broker

// tiledelete_archive.go — a deleted tile's recovery archive (D352; the
// owner: "before that data can be retrieved from admin UI as recovery
// archive"): a raw tar of what the record holds, made from the holding
// area by confined tools and streamed (tiledelete_archivetar.go), never on
// disk as plaintext. The download is a one-time link:
//
//	POST /tiles/deleted/{id}/archive {password?, recipient?, part?: "mine"}
//	     → {url, expires, file, encrypted?, open}
//	GET  /tiles/deleted/{id}/archive/{ticket}   the tar (Content-Disposition: attachment)
//
// The ticket lives 60 seconds, is used once and only by the session that
// asked for it (its person and login generation); the password stays in
// xbind's memory with it, never in a URL or a log. The whole tile's archive
// is a workspace admin's; part "mine" is a person's own partition data of a
// partitioned tile, for that person alone — the admin's never holds it.

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agefile"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	// archiveTicketTTL is how long a download link lives.
	archiveTicketTTL = 60 * time.Second
	// maxArchivePassword bounds a password.
	maxArchivePassword = 1024
	partMine           = "mine"
)

// ---- the downloads under way: a wipe waits for them or cuts them, a restore cuts them ----

// archiveRun is one download under way.
type archiveRun struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// startArchive registers a download of record id: under the record's lock,
// only while it is deleted — a wipe or a restore begun first refuses it, one
// begun after finds it (cutArchives).
func (b *Broker) startArchive(id string, cancel context.CancelFunc) (*archiveRun, error) {
	area := b.tdel().area
	unlock := area.Lock(id)
	defer unlock()
	rec, err := area.Load(id)
	if err != nil {
		return nil, err
	}
	if rec.State != tiledelete.Deleted {
		return nil, &tiledelete.ErrState{ID: id, State: rec.State}
	}
	run := &archiveRun{cancel: cancel, done: make(chan struct{})}
	w := b.tdel()
	w.mu.Lock()
	if w.archives == nil {
		w.archives = map[string]map[*archiveRun]struct{}{}
	}
	if w.archives[id] == nil {
		w.archives[id] = map[*archiveRun]struct{}{}
	}
	w.archives[id][run] = struct{}{}
	w.mu.Unlock()
	return run, nil
}

// endArchive drops a finished download.
func (b *Broker) endArchive(id string, run *archiveRun) {
	w := b.tdel()
	w.mu.Lock()
	delete(w.archives[id], run)
	if len(w.archives[id]) == 0 {
		delete(w.archives, id)
	}
	w.mu.Unlock()
	close(run.done)
}

// archiveRunning reports a download of record id under way.
func (b *Broker) archiveRunning(id string) bool {
	w := b.tdel()
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.archives[id]) > 0
}

// cutArchives ends every download of record id and waits for them.
func (b *Broker) cutArchives(id string) {
	w := b.tdel()
	w.mu.Lock()
	var runs []*archiveRun
	for r := range w.archives[id] {
		runs = append(runs, r)
	}
	w.mu.Unlock()
	for _, r := range runs {
		r.cancel()
		<-r.done
	}
}

// ---- tickets ----

// archiveTicket is one download link: what it downloads, for whom, until
// when. The password lives here and nowhere else.
type archiveTicket struct {
	id, part string
	user     string
	owner    bool
	gen      string
	password []byte
	exp      time.Time
}

var archiveTickets = struct {
	sync.Mutex
	m map[string]*archiveTicket
}{m: map[string]*archiveTicket{}}

// mintArchiveTicket keeps t under a fresh random ticket, dropping expired
// ones.
func mintArchiveTicket(t *archiveTicket) (string, error) {
	var r [32]byte
	if _, err := rand.Read(r[:]); err != nil {
		return "", err
	}
	tok := base64.RawURLEncoding.EncodeToString(r[:])
	archiveTickets.Lock()
	defer archiveTickets.Unlock()
	now := time.Now()
	for k, old := range archiveTickets.m {
		if now.After(old.exp) {
			clear(old.password)
			delete(archiveTickets.m, k)
		}
	}
	archiveTickets.m[tok] = t
	return tok, nil
}

// takeArchiveTicket takes tok out (single use: any try spends it) and
// answers it while it is alive.
func takeArchiveTicket(tok string) (*archiveTicket, bool) {
	archiveTickets.Lock()
	defer archiveTickets.Unlock()
	t, ok := archiveTickets.m[tok]
	delete(archiveTickets.m, tok)
	if !ok || time.Now().After(t.exp) {
		if ok {
			clear(t.password)
		}
		return nil, false
	}
	return t, true
}

// sameSession: p is the session the ticket was minted for — the same
// person (or the root token) under the same login generation.
func (t *archiveTicket) sameSession(p auth.Principal) bool {
	return p.UserID == t.user && (p.Owner && p.UserID == "") == t.owner && p.Gen == t.gen && t.gen != ""
}

// ---- views ----

// hasPartitionIn: p is a person whose partition rec holds.
func (b *Broker) hasPartitionIn(p auth.Principal, rec *tiledelete.Record) bool {
	return p.UserID != "" && slices.Contains(rec.Partitions, p.UserID)
}

// archiveView is a record's archive as the caller may take it: available
// (the whole tile's: a workspace admin, while it is deleted), the people
// whose partitions it holds, mine (the caller's own is in it), recipient
// (a GPG key is taken: never, in this version).
func (b *Broker) archiveView(p auth.Principal, rec *tiledelete.Record) map[string]any {
	deleted := rec.State == tiledelete.Deleted
	// recipient: whether POST …/archive encrypts to a GPG key — not in this
	// version (501), so the UI offers a password alone
	return map[string]any{"available": deleted && b.IsAdmin(p), "partitions": len(rec.Partitions),
		"mine": deleted && b.hasPartitionIn(p, rec), "recipient": false}
}

// deletedViewFor is a record as its admins and managers list it, with its
// wipe and archive (D352).
func (b *Broker) deletedViewFor(p auth.Principal, rec *tiledelete.Record) map[string]any {
	v := deletedView(rec)
	if wv := b.wipeView(rec); wv != nil {
		v["wipe"] = wv
	}
	v["archive"] = b.archiveView(p, rec)
	if len(rec.Postponed) > 0 {
		v["postponed"] = rec.Postponed
	}
	return v
}

// partitionViewFor is a record as a person whose partition it holds sees
// it: the tile, when its wipe runs, their own archive — nothing of who did
// what to it.
func (b *Broker) partitionViewFor(p auth.Principal, rec *tiledelete.Record) map[string]any {
	av := b.archiveView(p, rec)
	delete(av, "partitions") // (how many others' it holds: not theirs to know)
	v := map[string]any{"id": rec.ID, "tile": rec.Tile, "state": rec.State, "committed": rec.Committed, "archive": av, "mine": true}
	if wv := b.wipeView(rec); wv != nil {
		v["wipe"] = map[string]any{"at": wv["at"], "state": wv["state"]}
	}
	return v
}

// ---- routes ----

type archiveBody struct {
	Password  string `json:"password,omitempty"`
	Recipient string `json:"recipient,omitempty"`
	Part      string `json:"part,omitempty"`
}

// archiveFileName is the download's file name: the tile's path made one
// name, the record, .tar (and .age when encrypted).
func archiveFileName(rec *tiledelete.Record, part string, encrypted bool) string {
	name := strings.ReplaceAll(rec.Tile, "/", "-") + "-" + rec.ID
	if part == partMine {
		name += "-mine"
	}
	name += ".tar"
	if encrypted {
		name += agefile.Ext
	}
	return name
}

// openWords is how the downloaded file is opened, in a person's words: the
// unencrypted companion of the README inside (the UI shows it beside the
// link; docs/protocol/tile-wipe.md says it too).
func openWords(file string, encrypted bool) string {
	if !encrypted {
		return "a plain tar: tar -xf " + file
	}
	tarName := strings.TrimSuffix(file, agefile.Ext)
	return "encrypted with age to the password (https://age-encryption.org): age -d -o " + tarName + " " + file +
		" (it asks for the password), then tar -xf " + tarName + "; or in one go: age -d " + file + " | tar -xf -"
}

// POST /tiles/deleted/{id}/archive {password?, recipient?, part?} — a
// one-time link to the archive.
func (b *Broker) apiTileArchiveTicket(w http.ResponseWriter, r *http.Request) {
	p, ok := b.deletePerson(w, r, true)
	if !ok {
		return
	}
	rec, err := b.tdel().area.Load(r.PathValue("id"))
	if err != nil || !b.mayRestore(p, rec) && !b.hasPartitionIn(p, rec) {
		server.WriteError(w, http.StatusNotFound, "no such deleted tile", tileWipeDocs)
		return
	}
	var body archiveBody
	if err := server.DecodeJSON(r, &body); err != nil {
		server.WriteError(w, http.StatusBadRequest, "need {password?, recipient?, part?}", tileWipeDocs)
		return
	}
	switch {
	case body.Recipient != "":
		server.WriteError(w, http.StatusNotImplemented, "encrypting to a GPG key isn't built in this version: give a password (the archive is then an age file, opened with `age -d`)", tileWipeDocs)
		return
	case body.Part != "" && body.Part != partMine:
		server.WriteError(w, http.StatusBadRequest, `part is "mine" or absent`, tileWipeDocs)
		return
	case body.Part == partMine && !b.hasPartitionIn(p, rec):
		server.WriteError(w, http.StatusForbidden, "this deleted tile holds no partition of yours", tileWipeDocs)
		return
	case body.Part == "" && !b.IsAdmin(p):
		server.WriteError(w, http.StatusForbidden, "a deleted tile's archive is a workspace admin's to download (people's own data: part \"mine\")", tileWipeDocs)
		return
	case len(body.Password) > maxArchivePassword:
		server.WriteError(w, http.StatusBadRequest, fmt.Sprintf("a password of at most %d bytes", maxArchivePassword), tileWipeDocs)
		return
	case rec.State != tiledelete.Deleted:
		server.WriteJSON(w, http.StatusConflict, map[string]any{"error": fmt.Sprintf("the deleted tile %s is %s: its archive is gone with its data", rec.Tile, rec.State),
			"state": rec.State, "docs": tileWipeDocs})
		return
	}
	if p.Gen == "" {
		server.WriteError(w, http.StatusForbidden, "a download link is bound to a session: this credential names none", tileWipeDocs)
		return
	}
	t := &archiveTicket{id: rec.ID, part: body.Part, user: p.UserID, owner: p.Owner && p.UserID == "", gen: p.Gen,
		exp: time.Now().Add(archiveTicketTTL)}
	if body.Password != "" {
		t.password = []byte(body.Password)
	}
	tok, err := mintArchiveTicket(t)
	if err != nil {
		server.WriteError(w, http.StatusInternalServerError, err.Error(), tileWipeDocs)
		return
	}
	enc := body.Password != ""
	file := archiveFileName(rec, body.Part, enc)
	out := map[string]any{"url": "/api/xbin/tiles/deleted/" + rec.ID + "/archive/" + tok, "expires": t.exp.UTC(), "file": file, "open": openWords(file, enc)}
	if enc {
		out["encrypted"] = "age"
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// GET /tiles/deleted/{id}/archive/{ticket} — the archive, streamed.
func (b *Broker) apiTileArchive(w http.ResponseWriter, r *http.Request) {
	p, ok := b.deletePerson(w, r, true)
	if !ok {
		return
	}
	t, ok := takeArchiveTicket(r.PathValue("ticket"))
	if !ok || t.id != r.PathValue("id") || !t.sameSession(p) {
		server.WriteError(w, http.StatusNotFound, "no such download link: it lives 60 seconds, once, for the session that asked for it — ask for another", tileWipeDocs)
		return
	}
	defer clear(t.password)
	rec, err := b.tdel().area.Load(t.id)
	switch {
	case err != nil:
		server.WriteError(w, http.StatusNotFound, "no such deleted tile", tileWipeDocs)
		return
	case t.part == partMine && !b.hasPartitionIn(p, rec), t.part == "" && !b.IsAdmin(p):
		server.WriteError(w, http.StatusForbidden, "not yours to download", tileWipeDocs)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	run, err := b.startArchive(rec.ID, cancel)
	if err != nil {
		var es *tiledelete.ErrState
		if errors.As(err, &es) {
			server.WriteJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "state": es.State, "docs": tileWipeDocs})
			return
		}
		server.WriteError(w, http.StatusInternalServerError, err.Error(), tileWipeDocs)
		return
	}
	defer b.endArchive(rec.ID, run)
	src, err := b.archiveSources(rec, t.part, p.UserID)
	var unmount func()
	var there func() error
	if err == nil {
		unmount, there, err = b.mountHeld(rec, src)
	}
	if err != nil {
		server.WriteError(w, http.StatusConflict, err.Error(), tileWipeDocs)
		return
	}
	defer unmount()
	// a client that has stopped reading holds up no cut: its write ends too
	defer context.AfterFunc(ctx, func() { _ = http.NewResponseController(w).SetWriteDeadline(time.Now()) })()
	enc := len(t.password) > 0
	file := archiveFileName(rec, t.part, enc)
	w.Header().Set("Content-Type", "application/x-tar")
	if enc {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	by := whoOf(p, time.Now())
	if err := b.streamArchive(ctx, w, rec, t.part, src, there, t.password, by); err != nil {
		// the status is sent: the stream ends short, which no tar or age
		// reader takes for a whole archive
		logArchiveCut(rec, cmp.Or(ctx.Err(), err))
		panic(http.ErrAbortHandler)
	}
}

// heldPath is a store's held place: rel (workspace-relative, the store's
// own) in the record's holding root that store went to.
func heldPath(rec *tiledelete.Record, rel string) string {
	if strings.HasPrefix(rel, ".xbin/") && len(rec.Holds) > 1 {
		return tiledelete.TreeRel(rec.Holds[1], rel)
	}
	return tiledelete.TreeRel(rec.Holds[0], rel)
}

// mineKeys is the partition key of user's own partitions in a tile (their
// current incarnation's: an account deleted and made again under the same
// id is another person).
func (b *Broker) mineKey(user string) string {
	if b.Users == nil {
		return ""
	}
	u, ok := b.Users.Get(user)
	if !ok || u.UID == "" {
		return ""
	}
	return util.PartitionKey(user, u.UID)
}
