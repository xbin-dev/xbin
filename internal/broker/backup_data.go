package broker

// backup_data.go: the data of a namespace in an archive: main's, a
// deployment's, a person's partition's. All of its volumes are mounted, and
// held, before the first byte is sent. One that can't be is an error then, and
// nothing is sent: an archive that lacks it would call itself a backup, and
// retention would delete the one before that has it.

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/vault"
)

// archiveData is what an archive holds of namespace id: the resources declared
// as it was begun, and the volumes among them.
type archiveData struct {
	id       nsID
	declared map[string]registry.Resource
	vols     []archiveVolume
	partial  bool   // an act that failed, or that xbind was stopped in, left a part of it
	done     func() // an act on the data can't cut this backup off any more (cutoff.go)
}

type archiveVolume struct {
	prefix string // where its files go in the archive
	what   string // it, in words
	held   *resenc.Held
}

var archivePrefixes = map[string]string{"sqlite": backup.SQLitePrefix, "filesystem": backup.FSPrefix, "blob": backup.BlobPrefix}

// holdData has every volume mounted that an archive of id's data takes in,
// until drop. While an act changes that data it is the act's error: it is half
// emptied, half written, and the next backup takes it.
func (b *Broker) holdData(id nsID, declared map[string]registry.Resource) (*archiveData, error) {
	for {
		acts, busy := b.actsOn(id)
		if busy != nil {
			return nil, busy
		}
		d := &archiveData{id: id, declared: declared, done: b.cuttable(id, aBackup, func(act string) { b.cutBackup(id.scope, act) })}
		err := b.holdVolumes(d)
		m, _, unknown := b.readNS(id)
		d.partial = unknown != nil || m.State == nsPartial || m.Busy != "" // (no act is under way: one of an xbind that was stopped)
		// An act that began meanwhile had the volumes for itself before we were
		// counted, and we may have looked for one while it was at its work. One
		// that begins from here on finds us.
		now, busy := b.actsOn(id)
		if err == nil && busy == nil && now == acts {
			return d, nil
		}
		d.drop()
		if busy != nil || now == acts {
			return nil, cmp.Or(busy, err)
		}
	}
}

// holdVolumes has d's volumes mounted. One that was never made holds nothing
// and is left out; one of which that can't be said is an error, like one that
// can't be mounted.
func (b *Broker) holdVolumes(d *archiveData) error {
	for _, name := range slices.Sorted(maps.Keys(d.declared)) {
		typ := d.declared[name].Type
		if !fileBackedType(typ) {
			continue
		}
		k, err := b.resKeysIn(resTarget{Scope: d.id.scope, Name: name}, d.id.dep, d.id.pkey)
		if err != nil {
			return err
		}
		made, err := b.resenc.Made(k.DirKey, k.Name)
		if err == nil && !made {
			continue
		}
		v := archiveVolume{prefix: archivePrefixes[typ] + name + "/", what: b.volumeWords(k.volume())}
		if err == nil {
			v.held, err = b.actVolume(aBackup, k, d.id.scope, typ, false)
		}
		if err != nil {
			return fmt.Errorf("%s can't be mounted to be archived: %w", v.what, b.hostErr(err))
		}
		d.vols = append(d.vols, v)
	}
	return nil
}

// drop lets the volumes go; one that was mounted for the archive alone is
// unmounted at once.
func (d *archiveData) drop() {
	for _, v := range d.vols {
		v.held.Drop()
	}
	d.done()
}

// resources is the manifest's list: name → type.
func (d *archiveData) resources() map[string]string { return resourceTypes(d.declared) }

func resourceTypes(declared map[string]registry.Resource) map[string]string {
	out := map[string]string{}
	for name, res := range declared {
		out[name] = res.Type
	}
	return out
}

// writeData archives d: each volume's files, read through its decrypted view
// and following nothing, then the kv values, decoded (the archive is sealed
// under a backup key instead: backup_seal.go). What an act left half done is
// archived, too: it may be all there is, and a tile's backup is one for all its
// deployments, those that work among them. But that is no whole backup, or it
// would take the place of the last one that is.
func (b *Broker) writeData(bw *backup.Writer, d *archiveData) error {
	if d.partial {
		bw.Lacks(backup.DataPrefix)
	}
	for _, v := range d.vols {
		top, err := openTop(v.held)
		if err == nil {
			err = bw.View(v.prefix, top, v.held.Err)
			top.Close()
		}
		// A view that goes away in the middle can end the walk of it early, and
		// without an error.
		if err = cmp.Or(err, v.held.Err()); err != nil {
			if d.id.pkey != "" {
				err = hostless(err) // a file's name is the person's to know
			}
			return fmt.Errorf("%s: %w", v.what, b.hostErr(err))
		}
	}
	kvs := map[string]resKeys{}
	for name, res := range d.declared {
		if res.Type != "kv" {
			continue
		}
		k, err := b.resKeysIn(resTarget{Scope: d.id.scope, Name: name}, d.id.dep, d.id.pkey)
		if err != nil {
			return err
		}
		kvs[name] = k
	}
	if d.id.pkey != "" {
		defer b.usePartitionKV(nsFolder(d.id))() // the idle close leaves it meanwhile
	}
	kv, err := b.dumpKV(kvs, func(name, key string) { bw.Lacks(backup.KVPrefix + name + "/" + key) })
	if err != nil {
		return err
	}
	if len(kv) == 0 {
		return nil
	}
	j, _ := json.Marshal(kv)
	return bw.File(backup.KVName, 0o644, j)
}

// dumpKV reads the kv resources of one namespace, whose keys are ks by their
// names: name → {key: base64(value)}. All of them as they are at one moment, for
// they are in one file: an act on the data waits for whoever has a volume of it,
// and a tile that has kv alone holds none. So a restore that came between two of
// them would have left one from before it in the archive and one from after. A
// value that doesn't decrypt is left out, and lost is told its key. (It ended
// main's dump: the archive lacked every key after it, too, and said nothing. For
// the others it was the end of the backup.)
func (b *Broker) dumpKV(ks map[string]resKeys, lost func(name, key string)) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	var db *bolt.DB
	for name, k := range ks {
		var err error
		if db, err = b.kvDB(k, false); err != nil { // (the same for each)
			return nil, fmt.Errorf("%s: %w", b.volumeWords(k.volume()), err)
		}
		out[name] = map[string]string{}
	}
	return out, kvView(db, func(tx *bolt.Tx) error {
		for _, name := range slices.Sorted(maps.Keys(ks)) {
			k := ks[name]
			bk := tx.Bucket([]byte(k.Bucket))
			if bk == nil {
				continue
			}
			err := bk.ForEach(func(key, v []byte) error {
				switch pv, err := b.decodeKV(k.KVLabel, append([]byte(nil), v...)); {
				case errors.Is(err, vault.ErrSealed):
					return err // they all are, for now
				case err != nil:
					lost(name, string(key))
				default:
					out[name][string(key)] = base64.StdEncoding.EncodeToString(pv)
				}
				return nil
			})
			if err != nil {
				return fmt.Errorf("%s: %w", b.volumeWords(k.volume()), err)
			}
		}
		return nil
	})
}
