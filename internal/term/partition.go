package term

// partition.go — terminal and agent sessions on partitioned tiles
// (plans/partitions/06 §1-§3; PD-09, PD-10, PD-22). A tile whose recorded
// mode has user partitions keeps each person's data apart, and a session
// opened on it belongs to its opener's partition:
//
//   - its terminal token needs no change: the broker's addressedPartition
//     puts a person's terminal in `user:<id>` (the owner token's in
//     `global`), so every API call from the shell reaches that partition;
//     XBIN_PARTITION says which (sessionEnv), and a session with no person
//     on a tile without a global instance opens without the tile API
//     (PD-10);
//   - it starts in $HOME, not in the tile directory, which is shared code
//     (S16);
//   - a person's persistent layer is their own, .xbin/term-part/<TileKey>/
//     <pkey>, never the tile's (PD-22), and their agent sessions' history
//     goes to data/agent-history/.partitions/<pkey>/<TileKey>/ (history.go);
//   - admins keep no pass into other people's sessions there: no reattach,
//     no drive, no names in listings — they may still end them (PD-09).
//
// The broker answers through hooks boot installs (SessionPartition,
// TilePartitioned, PersonPartitionKey); without them no tile is partitioned
// and every session is today's, byte for byte. A partition mode switch
// stops the tile's sessions and deletes the person layers and partition
// history (StopTileSessions, WipePartitionTile: the broker's wipe hook).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// ErrPartitionSwitching refuses a session while a partition mode switch of
// its tile runs (409): the switch is stopping the tile's sessions and
// deleting their layers.
var ErrPartitionSwitching = errors.New("a partition mode switch is running")

// ErrPartitionEnding refuses a person's session while their partition of
// the tile ends (409): a reset, purge or sweep is stopping its sessions and
// deleting its layer and history (HoldPartition, partitionhold.go).
var ErrPartitionEnding = errors.New("this partition is being reset or removed")

// Partition is the broker's answer about a new session's tile
// (SessionPartitionFunc).
type Partition struct {
	// Partitioned: the tile keeps each person's data apart (its recorded
	// mode has user partitions, or its record can't be read). false: every
	// field but Tile is empty and the session is today's.
	Partitioned bool
	// Tile is the tile holding the session's cwd ("" when none does); on a
	// partitioned tile the key of the person layer and the partition
	// history. A switch's stop and a mode change match sessions by it, so a
	// session opened on a sub-path of the tile is its tile's too.
	Tile string
	// Part is what the session's tile API reaches: "user:<id>" for a
	// person, "global" for a session with no person (or one targeting a
	// non-primary deployment) when there is a global instance; "" when
	// NoAPI.
	Part string
	// Key is the opener's partition id (util.PartitionKey) — their layer's
	// and history's storage key; "" for a session with no person.
	Key string
	// NoAPI says why a session with no person opens without the tile API:
	// the tile has no global instance (PD-10). "" otherwise.
	NoAPI string
}

// SessionPartitionFunc answers Partition for a session p opens on tile
// targeting deployment dep ("" follows the primary). An error refuses the
// session: ErrPartitionSwitching (409), or a person who reaches no
// partition of the tile (403).
type SessionPartitionFunc func(p auth.Principal, tile, dep string) (Partition, error)

// partLayerDir is where people's layers live under .xbin (PD-22).
const partLayerDir = "term-part"

// partHistoryDir is where partition agent history lives under
// data/agent-history. No user id starts with a dot, so no person's own
// history directory is ever called this.
const partHistoryDir = ".partitions"

// sessionPart is what a session keeps of its partition, fixed at start.
// One with on false is a session on a tile that isn't partitioned: today's
// (tile only names its owning tile).
type sessionPart struct {
	on     bool   // the tile was partitioned when the session opened
	tile   string // the tile holding its cwd (Partition.Tile), partitioned or not
	part   string // XBIN_PARTITION and the session frame's partition ("" none)
	key    string // the opener's partition id: their layer and history
	note   string // the session frame's partitionNote
	apiOff bool   // the session lost its tile API to PD-10: the frame echoes api:false
	beside bool   // the tile is one of a session on several, not its first (several.go)
}

// person reports a session acting in a person's partition.
func (sp sessionPart) person() bool { return strings.HasPrefix(sp.part, "user:") }

// personal reports a person's session on a partitioned tile — acting in
// their partition, or in global when it targets a non-primary deployment:
// either way its layer and history are their partition's (key), and its
// name stays out of other people's listings (PD-09).
func (sp sessionPart) personal() bool { return sp.on && sp.key != "" }

// pickPartition asks the broker about a new session's tile (both kinds,
// after pickTarget) and keeps the answer in o. The int is the HTTP status
// of a refusal. An open it lets through counts as in flight until the
// caller's partOpened (partitionhold.go), so a stop that follows sees it.
func (m *Manager) pickPartition(p auth.Principal, o *openOpts, rel string) (int, error) {
	if m.SessionPartition == nil {
		return 0, nil
	}
	if len(o.others) > 0 {
		m.openingTiles(o, rel) // from before the first of them is asked: a stop of any waits for this open
	}
	sp, code, err := m.partitionOn(p, rel, o.target.Deployment, &o.api)
	if err != nil {
		m.partOpened(o)
		return code, o.set(rel).about(rel, err)
	}
	o.part = sp
	for i := range o.others { // each of the other tiles' own (several.go)
		t := &o.others[i]
		api := !t.target.NoAPI
		if t.part, code, err = m.partitionOn(p, t.tile, t.target.Deployment, &api); err != nil {
			m.partOpened(o)
			return code, o.set(rel).about(t.tile, err)
		}
		t.part.beside = true
		if t.part.tile == "" { // (it is on its way out of the registry, say: a stop of it still waits for this open)
			t.part.tile = t.tile
		}
		if t.target.NoAPI = !api; t.part.apiOff {
			o.target.note = strings.TrimPrefix(o.target.note+"; "+t.tile+": "+t.part.note, "; ")
		}
	}
	if held, ok := m.opening(o); !ok {
		m.partOpened(o)
		return 409, o.set(rel).about(held, fmt.Errorf("%w: %s — open the session once it is done", ErrPartitionEnding, held))
	}
	return 0, nil
}

// partitionOn is what a session p opens keeps of its partition on tile rel, and
// api switched off where it has no instance to reach (PD-10).
func (m *Manager) partitionOn(p auth.Principal, rel, dep string, api *bool) (sessionPart, int, error) {
	ans, err := m.SessionPartition(p, rel, dep)
	switch {
	case errors.Is(err, ErrPartitionSwitching):
		return sessionPart{}, 409, err
	case err != nil:
		return sessionPart{}, 403, err
	case !ans.Partitioned:
		return sessionPart{tile: ans.Tile}, 0, nil // today's session; its tile for a stop's match
	}
	sp := sessionPart{on: true, tile: ans.Tile, part: ans.Part, key: ans.Key}
	if sp.tile == "" {
		sp.tile = rel
	}
	switch {
	case ans.NoAPI != "" && *api:
		*api, sp.apiOff = false, true
		sp.note = "tile API off: " + ans.NoAPI
	case ans.NoAPI != "":
	case sp.key != "" && !m.Isolate:
		// no sandbox: the shell runs on the host as xbind, which reads every
		// partition's files (bx doctor flags the tile) — say so, promise nothing
		sp.note = "partition: " + sp.part + ". No isolation: this shell runs on the host and can read every partition's data"
	case sp.person():
		sp.note = "partition: yours (" + sp.part + "). The tile directory is shared code — keep your own files in $HOME"
	case sp.part != "":
		sp.note = "partition: " + sp.part + ". The tile directory is shared code"
	}
	return sp, 0, nil
}

// resumeHere refuses resuming a past session into a new one that saves to
// the other store (409, as a resume the agent can't do: the UI offers a
// fresh start): a partition's history (fromPart) continues only in its
// person's session on the partitioned tile, their own history only outside
// one — a continuation never carries a partition's transcript into history
// that outlives the partition, nor the other way (PD-22).
func (m *Manager) resumeHere(resume string, fromPart bool, o openOpts) (int, error) {
	switch {
	case resume == "" || o.continues(fromPart):
		return 0, nil
	case fromPart:
		return 409, errors.New("that past session ran in your partition of the tile, and this session isn't in it (the tile no longer keeps each person's data apart) — start a new one")
	}
	return 409, errors.New("that past session ran before the tile kept each person's data apart, and can't continue in your partition — start a new one")
}

// partitionEnv is the session's XBIN_PARTITION: only on a partitioned tile,
// for a session that has a partition; nil otherwise, so every other
// session's env is today's.
func (o openOpts) partitionEnv() []string {
	if o.part.part == "" {
		return nil
	}
	return []string{"XBIN_PARTITION=" + o.part.part}
}

// startDir is where a new session starts: $HOME on a partitioned tile (the
// tile directory is shared code, S16), else the tile directory.
func (o openOpts) startDir(tileDir, homeDir string) string {
	if o.part.on {
		return homeDir
	}
	return tileDir
}

// sessionLayer is the persistent layer a new session asks for: its
// person's own on a partitioned tile (PD-22), else its directory's
// (dirLayer: the tile's own, or a directory's inside it).
func (m *Manager) sessionLayer(o openOpts, rel string) string {
	if o.traceRead { // a trace reader holds no layer: an ephemeral upper, so no session is kept off its own (tracehist.go)
		return ""
	}
	if o.part.key != "" {
		return partLayerKey(o.part.tile, o.part.key)
	}
	return m.dirLayer(rel)
}

// partLayerKey is a person's layer key on tile: a path under .xbin. A
// tile's own key (termKey) never holds a '/'.
func partLayerKey(tile, pkey string) string {
	return partLayerDir + "/" + util.TileKey(tile) + "/" + pkey
}

// layerDir is where layer key lives.
func (m *Manager) layerDir(key string) string {
	if strings.HasPrefix(key, partLayerDir+"/") {
		return filepath.Join(m.Root, ".xbin", filepath.FromSlash(key))
	}
	return filepath.Join(m.Root, ".xbin", "term", key)
}

// partitioned reports whether s's tile keeps each person's data apart —
// when s opened, or now (a tile an empty manifest partitioned since): the
// admin gates (PD-09) fail closed on either.
func (m *Manager) partitioned(s *Session) bool {
	if slices.ContainsFunc(s.parts(), func(sp sessionPart) bool { return sp.on }) {
		return true
	}
	if m.TilePartitioned == nil {
		return false
	}
	return slices.ContainsFunc(m.setOf(s).all(), func(t string) bool {
		_, on := m.TilePartitioned(t)
		return on
	})
}

// adminPass reports whether admin p may act on s, another person's
// session, as an admin: never on a partitioned tile (PD-09).
func (m *Manager) adminPass(s *Session, p auth.Principal) bool {
	// nor in a session that carries its person's saved sign-in, on any tile
	// (signin.go): driving it would be a way to its environment
	// nor in one that has its person's real home (home.go): driving it is
	// writing that home; nor in one whose home is in its person's encrypted
	// volume (their real home or a tile home of theirs)
	return p.IsAdmin() && (s.homeKey == HomeKey(p) || !(m.partitioned(s) || s.theirsAlone()))
}

// theirsAlone reports a session that is its person's alone on any tile: it
// has their real home, a home in their encrypted volume, or carries their
// saved sign-in. No admin has a pass into it (adminPass), and none follows
// its events either (SessionEvent.Private): what the session's routes
// refuse an admin, the events stream must not hand them — its log is the
// transcript, tool output and patches. One rule for both, so they cannot
// drift apart again. One on several tiles is its person's alone whatever
// home it has (several.go).
func (s *Session) theirsAlone() bool {
	return s.several() || s.realHome() || s.home.enc != nil || s.carriesSignin()
}

// realHomeRefusal is the refusal of an admin on another person's session
// that has that person's real home.
const realHomeRefusal = "session belongs to another user: it has their own home, which typing there would change, so an admin can't open it (ending it is allowed)"

// encHomeRefusal: an admin's attach to a session whose home is in another
// person's encrypted volume (their real home, or a tile home of theirs).
const encHomeRefusal = "session belongs to another user: its home is kept encrypted for that person — their home, or their home on this tile — so an admin can't open it (ending it is allowed)"

// viewAsBarred is the refusal of p, an admin viewing as a person
// (read-only), on s when s's tile keeps each person's data apart: view-as
// opens no partition (PD-08), so no session there either — nor its events,
// log or diff (PD-09). "" otherwise, the view-as pass of today.
func (m *Manager) viewAsBarred(s *Session, p auth.Principal) string {
	if !p.ViewAs() { // a preview is the person's own read (D234)
		return ""
	}
	if !m.partitioned(s) {
		return s.viewerBar()
	}
	return viewAsRefusal(m.tileOf(s))
}

// viewerBar is viewAsBarred by what the session itself has, wherever it is:
// its person's sign-in, a home in their encrypted volume. Its events say it
// too (SessionEvent.Unviewed).
func (s *Session) viewerBar() string {
	switch {
	case s.carriesSignin(): // its person's alone (signin.go)
		return "viewing as someone opens no session that runs on their saved sign-in"
	case s.home.enc != nil: // its home is in its person's encrypted volume: what it shows is theirs
		return "viewing as someone opens no session whose home is kept encrypted for them — their home, or their home on this tile"
	}
	return ""
}

func viewAsRefusal(tile string) string {
	return "viewing as someone opens no session on " + tile + ": it keeps each person's data apart"
}

// notYours is the refusal of an admin on another person's session of a
// partitioned tile.
func notYours(tile string) string {
	return "session belongs to another user: " + tile + " keeps each person's data apart, so an admin can't open other people's sessions there (ending one is allowed)"
}

// MayKill is the gate on ending a session (DELETE /term/sessions/<id> and
// /ws/term?session=<id>): an admin — on a partitioned tile too (PD-09:
// governance keeps kill) — or its person: in their own login whatever level
// they still have on the tile, so that losing it never keeps their process
// running; through a tile's credential by the drive rule, its own tile's
// sessions alone. ErrNoSession for an unknown id.
func (m *Manager) MayKill(id string, p auth.Principal) error {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		return ErrNoSession
	}
	if p.IsAdmin() || p.Component == "" && p.Agent == "" && !p.ReadOnly() && s.homeKey == HomeKey(p) {
		return nil
	}
	return m.MayDrive(id, p)
}

// MayRename is the rename gate (PATCH /term/sessions/<id>): the creator, or
// an admin where the admin pass holds (never another person's session on a
// partitioned tile). Unknown ids pass, so the handler answers 404.
func (m *Manager) MayRename(id string, p auth.Principal) bool {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s != nil && s.several() {
		return m.severalBar(s, p) == ""
	}
	return s == nil || s.homeKey == HomeKey(p) || m.adminPass(s, p)
}

// PartitionModeChanged ends the sessions on tile that opened under the
// other mode (a tile whose recorded mode gained or lost user partitions
// without a switch — an empty tile's manifest decides at once — or right
// around one): their layer, working directory and tile API were chosen for
// the mode they opened in. Returns how many were ended. Boot calls it from
// the registry's partition-change hook; it doesn't wait.
func (m *Manager) PartitionModeChanged(tile string, partitioned bool) int {
	n := 0
	for _, s := range m.sorted() {
		if s.onTile(tile) && s.partOn(tile).on != partitioned {
			m.tellEnd(s, tile, TileSwitched)
			s.kill()
			n++
		}
	}
	return n
}

// stopWait bounds how long StopTileSessions waits for sessions to end.
var stopWait = 15 * time.Second

// StopTileSessions ends every session on tile — a partition mode switch's
// stop (plans/partitions/01 §2.5) — and waits until each has torn down: an
// agent session's history saved, every layer released, the row gone. So
// nothing the switch deletes next is written again. An error: a session
// didn't end in time (the switch then fails before deleting anything of
// the terminals'). why, when it is given, is said in each that is on
// several tiles (tileend.go).
func (m *Manager) StopTileSessions(tile string, why ...TileEnd) error {
	return m.stopWhere(func(s sessionPart) bool { return s.tile == tile }, func(s *Session) bool { return s.onTile(tile) }, tile, m.telling(tile, why...))
}

// telling is what a stop of tile's sessions does with each before it ends
// it: nothing without a reason.
func (m *Manager) telling(tile string, why ...TileEnd) func(*Session) {
	return func(s *Session) {
		if len(why) > 0 {
			m.tellEnd(s, tile, why[0])
		}
	}
}

// onTile reports whether s is a session on tile: opened on it or on a
// sub-path of it (its owning tile, recorded at open: the gate's, and the
// partition hook's), or — a session opened without either — in its
// directory. A session on several tiles is on each of them (several.go).
func (s *Session) onTile(tile string) bool {
	return s.Cwd == tile || s.tile == tile || s.part.tile == tile || s.other(tile) != nil
}

// stopWhere ends every session on matches and waits for their teardown,
// and for the opens in flight that opening matches (partitionhold.go) to
// register or fail; what names them in the error, and tell says in each why.
func (m *Manager) stopWhere(opening func(sessionPart) bool, on func(*Session) bool, what string, tell func(*Session)) error {
	deadline := time.Now().Add(stopWait)
	killed := map[*Session]bool{}
	for {
		// who is opening first, then who is there: an open is in one of the two at every
		// moment, and one that lands between the reads is among the sessions
		inflight := m.inFlight(opening)
		var live []*Session
		for _, s := range m.sorted() {
			if on(s) {
				live = append(live, s)
			}
		}
		if len(live) == 0 && inflight == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%d terminal or agent session(s) of %s did not end in time", len(live)+inflight, what)
		}
		for _, s := range live {
			if !killed[s] {
				killed[s] = true
				tell(s)
				s.kill()
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// StopPartitionSessions ends the sessions acting in partition id pkey — on
// tile, or on every tile when tile is "" — and waits for their teardown,
// as StopTileSessions does: the stop before WipePartitionKey (a partition's
// reset or purge, a deleted person's sweep). The caller holds the partition
// (HoldPartition) from before the stop until the wipe is done, so no
// session of it opens in between.
func (m *Manager) StopPartitionSessions(tile, pkey string) error {
	match := func(sp sessionPart) bool { return pkey != "" && sp.key == pkey && (tile == "" || sp.tile == tile) }
	why := []TileEnd{TileDataGone}
	if tile == "" { // the person is deleted: nobody is left to tell
		why = nil
	}
	return m.stopWhere(match, func(s *Session) bool { return slices.ContainsFunc(s.parts(), match) }, pkey, m.telling(tile, why...))
}

// WipePartitionKey deletes partition id pkey's person layer and partition
// agent history — of tile, or of every tile when tile is "" — as
// WipePartitionTile does for a whole tile; dry only counts. For a
// partition's reset or purge and a deleted person's sweep (F7b's people
// and partitions hooks); the caller holds the partition (HoldPartition)
// and has stopped its sessions (StopPartitionSessions).
func (m *Manager) WipePartitionKey(tile, pkey string, dry bool) (PartitionTileWipe, error) {
	var out PartitionTileWipe
	if pkey == "" || strings.ContainsAny(pkey, `/\.`) {
		return out, fmt.Errorf("%q is no partition id", pkey)
	}
	var layers, hists []string
	if tile != "" {
		tk := util.TileKey(tile)
		layers = []string{filepath.Join(m.Root, ".xbin", partLayerDir, tk, pkey)}
		hists = []string{filepath.Join(m.Root, "data", "agent-history", partHistoryDir, pkey, tk)}
		n, err := m.wipeSeveral(pkey, tile, dry) // the sessions it was one of several tiles of (severalhist.go)
		if out.Histories += n; err != nil {
			return out, err
		}
	} else {
		tiles, _ := os.ReadDir(filepath.Join(m.Root, ".xbin", partLayerDir)) // walk-ok: .xbin is xbind's own
		for _, e := range tiles {
			if e.IsDir() {
				layers = append(layers, filepath.Join(m.Root, ".xbin", partLayerDir, e.Name(), pkey))
			}
		}
		hists = []string{filepath.Join(m.Root, "data", "agent-history", partHistoryDir, pkey)}
	}
	for _, d := range layers {
		if fi, err := os.Lstat(d); err != nil || !fi.IsDir() {
			continue
		}
		out.Layers++
		if !dry {
			if err := m.removeLayer(d); err != nil { // bind-ok: d is .xbin/term-part/<TileKey>/<partition id>, built above from a tile key and a checked id: a terminal layer's directory under .xbin/term or .xbin/term-part, an entry xbind made; its session writes inside upper/, never the layer's entry
				return out, fmt.Errorf("a person's terminal layer: %w", err)
			}
		}
	}
	for _, d := range hists {
		if !dry {
			m.traceRemoveDir(d) // what its sessions sent their models goes with their history (llmtrace.go, D354)
		}
		if fi, err := os.Lstat(d); err != nil || !fi.IsDir() {
			continue
		}
		out.Histories++
		if !dry {
			if err := os.RemoveAll(d); err != nil {
				return out, fmt.Errorf("a person's agent history: %w", err)
			}
		}
	}
	if out.Layers+out.Histories > 0 {
		out.Keys = []string{pkey}
	}
	return out, nil
}

// PartitionTileWipe is what WipePartitionTile removed (or, dry, would):
// the person layers and the partition histories of a tile, and whose
// (partition ids).
type PartitionTileWipe struct {
	Layers, Histories int
	Keys              []string // the partition ids that had either, sorted
}

// WipePartitionTile deletes every person's layer of tile
// (.xbin/term-part/<TileKey>/) and every person's partition agent-session
// history of it (data/agent-history/.partitions/*/<TileKey>/) — a switch's
// wipe (plans/partitions/01 §2.6, PD-22); dry only counts. The layers are
// trees a sandbox wrote, removed confined (removeLayer, D78); the history
// is xbind's own. The tile's own layer and people's own history stay. The
// caller has stopped the tile's sessions (StopTileSessions).
func (m *Manager) WipePartitionTile(tile string, dry bool) (PartitionTileWipe, error) {
	var out PartitionTileWipe
	keys := map[string]bool{}
	tk := util.TileKey(tile)
	layers := filepath.Join(m.Root, ".xbin", partLayerDir, tk)
	ents, err := os.ReadDir(layers) // walk-ok: .xbin is xbind's own, masked from every sandbox
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return out, err
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		out.Layers++
		keys[e.Name()] = true
		if !dry {
			if err := m.removeLayer(filepath.Join(layers, e.Name())); err != nil { // bind-ok: an entry of .xbin/term-part/<TileKey>, listed by xbind from its own tree: a terminal layer's directory under .xbin/term or .xbin/term-part, an entry xbind made; its session writes inside upper/, never the layer's entry
				return out, fmt.Errorf("a person's terminal layer of %s: %w", tile, err)
			}
		}
	}
	if !dry && len(ents) > 0 {
		if err := os.Remove(layers); err != nil && !errors.Is(err, os.ErrNotExist) {
			return out, err
		}
	}
	parts := filepath.Join(m.Root, "data", "agent-history", partHistoryDir)
	people, err := os.ReadDir(parts) // walk-ok: data/agent-history is xbind's own
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return out, err
	}
	for _, e := range people {
		n, err := m.wipeSeveral(e.Name(), tile, dry) // (severalhist.go)
		if err != nil {
			return out, err
		}
		if n > 0 {
			out.Histories += n
			keys[e.Name()] = true
		}
		dir := filepath.Join(parts, e.Name(), tk)
		if !dry {
			m.traceRemoveDir(dir) // (llmtrace.go, D354)
		}
		if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
			continue
		}
		out.Histories++
		keys[e.Name()] = true
		if !dry {
			if err := os.RemoveAll(dir); err != nil {
				return out, fmt.Errorf("a person's agent history of %s: %w", tile, err)
			}
		}
	}
	for k := range keys {
		out.Keys = append(out.Keys, k)
	}
	sort.Strings(out.Keys)
	return out, nil
}
