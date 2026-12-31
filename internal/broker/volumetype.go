package broker

// volumetype.go — what a file-backed resource's volume has been mounted as
// (the sweep of 2026-11-27, C2). A volume's keys are its scope key and name,
// not its type (resKeys), so declaring a resource anew in scope.json — which
// the tile's writers edit — hands the same volume to another plane. A
// filesystem or sqlite resource is bound read-write into its scope's
// backends, which write it directly; a blob one is written by xbind alone,
// through the API. The blob plane must therefore never serve a volume a
// backend has had: what a backend left there (a link to the owner token, a
// FIFO) is not a blob, and blobfs.go not following it is the first line,
// this the second.
//
// Each way, what a re-typing gives:
//   - filesystem or sqlite → blob: xbind serving a backend's files. Refused.
//   - blob → filesystem or sqlite: the scope's backend writing directly what
//     it could already write through the API. Allowed; from then on the
//     volume is a backend's, and the blob plane refuses it.
//   - filesystem ↔ sqlite: both a backend's, bound alike; xbind opens a
//     sqlite database only in a confined seed copy (deployseed_copy.go).
//     Allowed.
//
// The record is xbind's own: data/resource-types/<dir key>/<name>.json,
// never inside the volume (which the backend writes) nor beside its
// ciphertext (data/resources-enc, where every entry is a volume). It names
// the volume by its gocryptfs.diriv, which -init makes at random and nothing
// changes: a record of a volume since removed and made again at the same
// keys (a reset namespace, a restore that replaces it) is another volume's,
// and is replaced, so no removal path has to remember it. A volume with no
// record — every volume before this — takes the type it is declared with at
// the next unseal (noteOldVolumes), before a save can change it.

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// volumeTypesDir holds the records, below the workspace root.
const volumeTypesDir = "data/resource-types"

// volumeTypeRecord is one volume's record.
type volumeTypeRecord struct {
	Type   string `json:"type"`   // "filesystem" | "sqlite": a backend's since; "blob": the API's alone so far
	Volume string `json:"volume"` // the volume it is of: its gocryptfs.diriv, hex ("" for a volume without one)
}

// backendBound reports whether a resource of type typ is bound into its
// scope's backends, which write its volume directly.
func backendBound(typ string) bool { return typ == "filesystem" || typ == "sqlite" }

func (b *Broker) volumeTypePath(k resKeys) string {
	return filepath.Join(b.Reg.Root, filepath.FromSlash(volumeTypesDir), filepath.FromSlash(k.DirKey), k.Name+".json")
}

// forgetVolumeType removes k's record, once its volume is removed, and the
// directories it leaves empty (up to data/resource-types): data/ doesn't
// keep records of volumes that are gone. A record left behind would read
// as no record once a volume is made again at the keys — gocryptfs -init
// draws a new diriv — but a seed's ciphertext copy carries its source's
// diriv over (seedCipher), so the record goes where the volume goes.
func (b *Broker) forgetVolumeType(k resKeys) error {
	b.volTypeMu.Lock()
	defer b.volTypeMu.Unlock()
	p := b.volumeTypePath(k)
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	b.pruneVolumeTypes(filepath.Dir(p))
	return nil
}

// forgetVolumeTypesUnder removes the records of every volume under rel, a
// directory key's prefix in the layout data/resources-enc has — a
// namespace beyond main (".deployments/<escS>/<d>",
// ".partitions/<escS>/<d>/<pkey>"), every partition of a scope
// (".partitions/<escS>"), main's scope key — once those volumes are
// removed, and the directories that leaves empty.
func (b *Broker) forgetVolumeTypesUnder(rel string) error {
	if rel == "" || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return fmt.Errorf("volume type records under %q: not a directory key", rel)
	}
	b.volTypeMu.Lock()
	defer b.volTypeMu.Unlock()
	dir := filepath.Join(b.Reg.Root, filepath.FromSlash(volumeTypesDir), filepath.FromSlash(rel))
	if err := os.RemoveAll(dir); err != nil { // data/ is xbind's own; no sandbox sees it
		return err
	}
	b.pruneVolumeTypes(filepath.Dir(dir))
	return nil
}

// pruneVolumeTypes removes dir and its parents while they are empty, never
// data/resource-types itself.
func (b *Broker) pruneVolumeTypes(dir string) {
	top := filepath.Join(b.Reg.Root, filepath.FromSlash(volumeTypesDir))
	for d := dir; d != top && strings.HasPrefix(d, top+string(filepath.Separator)); d = filepath.Dir(d) {
		if os.Remove(d) != nil {
			return
		}
	}
}

// volumeID is the identity of k's volume: its gocryptfs.diriv, hex; "" when
// it has none (not initialized, or a test's stand-in). data/resources-enc is
// xbind's own: gocryptfs, run by xbind, writes it, and no sandbox sees it.
func (b *Broker) volumeID(k resKeys) string {
	if b.resenc == nil {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(b.resenc.CipherDir(k.DirKey, k.Name), "gocryptfs.diriv"))
	if err != nil {
		return ""
	}
	return hex.EncodeToString(raw)
}

// volumeType is the type k's volume is recorded as: "" when there is no
// record of this volume.
func (b *Broker) volumeType(k resKeys) string {
	raw, err := os.ReadFile(b.volumeTypePath(k)) // data/ is xbind's own; no sandbox sees it
	if err != nil {
		return ""
	}
	var rec volumeTypeRecord
	if json.Unmarshal(raw, &rec) != nil || rec.Volume != b.volumeID(k) {
		return ""
	}
	return rec.Type
}

// noteVolumeType records that k's volume, of scope, is had as a
// resource of type typ: a backend's type is kept for good, a blob only when
// there is no record of this volume. Nothing is recorded where scopeRefuses
// says no (fresh as there): the record would stand at a deleted tile's place.
//
// Whoever gets a volume asks, each start and each blob request, and nearly always
// finds it noted. That is a look at two files, which everybody has side by side:
// on a slow drive they stood in one line before.
func (b *Broker) noteVolumeType(k resKeys, scope, typ string, fresh bool) error {
	b.volTypeMu.RLock() // (holdScopeForDelete sets its flag while nobody has it)
	noted, err := b.volumeTypeStands(k, scope, typ, fresh)
	b.volTypeMu.RUnlock()
	if noted || err != nil {
		return err
	}
	b.volTypeMu.Lock()
	defer b.volTypeMu.Unlock()
	if noted, err = b.volumeTypeStands(k, scope, typ, fresh); noted || err != nil {
		return err
	}
	raw, err := json.Marshal(volumeTypeRecord{Type: typ, Volume: b.volumeID(k)})
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomicIn(b.volumeTypePath(k), raw, 0o600)
}

// volumeTypeStands: noteVolumeType has nothing to write, or may not (err).
// Callers hold volTypeMu.
func (b *Broker) volumeTypeStands(k resKeys, scope, typ string, fresh bool) (noted bool, err error) {
	if err := b.scopeRefuses(scope, fresh); err != nil || !fileBackedType(typ) {
		return err == nil, err
	}
	cur := b.volumeType(k)
	return backendBound(cur) /* for good */ || cur == "blob" && !backendBound(typ), nil
}

// The invariant: a volume's type is recorded before any backend can bind it.
// Every bind of a backend or a tile sandbox comes from a hold (HoldVolumes,
// HoldResourceMount), and a hold is given only for what was recorded
// (haveOne). A volume that a blob request makes is recorded as a blob
// (blobVolume), and moves on to the backend's type when one gets it.

// recordHanded records that k's volume, of scope, is handed out as a resource
// of type typ (the record only ever moves toward a backend's type); false when
// that can't be recorded — then nothing may be handed.
func (b *Broker) recordHanded(k resKeys, scope, typ string) bool {
	if err := b.noteVolumeType(k, scope, typ, false); err != nil {
		slog.Error("resource volume: what it is handed out as can't be recorded: not handed", "res", k.FSLabel, "type", typ, "err", err)
		return false
	}
	return true
}

// noteOldVolumes records what each volume of main's data is that has no
// record: one made before v0.3.86, when there were none. It has been what its
// resource is declared as now. That is said before the vault opens: from then
// on a save can declare a backend's volume a blob, and the blob API would take
// it for one. It reads two small files of xbind's own for each volume the
// registry knows, and mounts none.
func (b *Broker) noteOldVolumes() {
	b.eachMainVolume(func(scope, typ string, k resKeys) {
		if b.volumeType(k) != "" || b.volumeID(k) == "" {
			return // it has its record, as nearly all have; or it was never made
		}
		if err := b.noteVolumeType(k, scope, typ, false); err != nil {
			slog.Error("resource volume: what it is can't be recorded", "res", k.FSLabel, "type", typ, "err", err)
		}
	})
}

// blobKindRefusal says why the blob plane refuses rt's volume k ("" when it
// doesn't): it was mounted as a filesystem or sqlite resource, so its
// scope's backends wrote it directly.
func (b *Broker) blobKindRefusal(k resKeys, rt resTarget) string {
	if typ := b.volumeType(k); backendBound(typ) {
		return blobKindWords(typ, rt)
	}
	return ""
}

func blobKindWords(typ string, rt resTarget) string {
	return rt.String() + " is declared a blob, but its volume was mounted as a " + typ + " resource: " +
		"its backends wrote its files directly, and the blob API doesn't serve a volume a backend wrote — " +
		"declare it " + typ + " again, or declare the blob under a new name (and copy what it needs through the backend)"
}
