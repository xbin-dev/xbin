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
	"fmt"
	"maps"
	"slices"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
)

// archiveData is what an archive holds of namespace id: the resources declared
// as it was begun, and the volumes among them.
type archiveData struct {
	id       nsID
	declared map[string]registry.Resource
	vols     []archiveVolume
}

type archiveVolume struct {
	prefix string // where its files go in the archive
	what   string // it, in words
	held   *resenc.Held
}

var archivePrefixes = map[string]string{"sqlite": backup.SQLitePrefix, "filesystem": backup.FSPrefix, "blob": backup.BlobPrefix}

// holdData has every volume mounted that an archive of id's data takes in,
// until drop. One that was never made holds nothing and is left out; one of
// which that can't be said is an error, like one that can't be mounted.
func (b *Broker) holdData(id nsID, declared map[string]registry.Resource) (_ *archiveData, err error) {
	if act := b.busyAct(id); act != "" && act != nsCopied {
		return nil, nsBusy(id.dep, act) // half emptied, half written: the next backup takes it
	}
	d := &archiveData{id: id, declared: declared}
	defer func() {
		if err != nil {
			d.drop()
		}
	}()
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		typ := declared[name].Type
		if !fileBackedType(typ) {
			continue
		}
		k, err := b.resKeysIn(resTarget{Scope: id.scope, Name: name}, id.dep, id.pkey)
		if err != nil {
			return nil, err
		}
		made, err := b.resenc.Made(k.DirKey, k.Name)
		if err == nil && !made {
			continue
		}
		v := archiveVolume{prefix: archivePrefixes[typ] + name + "/", what: b.volumeWords(k.volume())}
		if err == nil {
			v.held, err = b.actVolume("a backup", k, id.scope, typ, false)
		}
		if err != nil {
			return nil, fmt.Errorf("%s can't be mounted to be archived: %w", v.what, b.hostErr(err))
		}
		d.vols = append(d.vols, v)
	}
	return d, nil
}

// drop lets the volumes go; one that was mounted for the archive alone is
// unmounted at once.
func (d *archiveData) drop() {
	for _, v := range d.vols {
		v.held.Drop()
	}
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
// under a backup key instead: backup_seal.go).
func (b *Broker) writeData(bw *backup.Writer, d *archiveData) error {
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
	kv := map[string]map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(d.declared)) {
		if d.declared[name].Type != "kv" {
			continue
		}
		k, err := b.resKeysIn(resTarget{Scope: d.id.scope, Name: name}, d.id.dep, d.id.pkey)
		if err != nil {
			return err
		}
		if d.id.pkey != "" {
			defer b.usePartitionKV(k.NS)() // the idle close leaves it meanwhile
		}
		if kv[name], err = b.dumpKV(k); err != nil {
			return fmt.Errorf("%s: %w", b.volumeWords(k.volume()), err)
		}
	}
	if len(kv) == 0 {
		return nil
	}
	j, _ := json.Marshal(kv)
	return bw.File(backup.KVName, 0o644, j)
}

// dumpKV reads every key of one kv resource's bucket into {key:
// base64(value)}. A value that doesn't decode is an error: it ended main's
// dump before, and the archive lacked it and every key after it without a word.
func (b *Broker) dumpKV(k resKeys) (map[string]string, error) {
	out := map[string]string{}
	db, err := b.kvDB(k, false)
	if err != nil {
		return nil, err
	}
	return out, kvView(db, func(tx *bolt.Tx) error {
		bk := tx.Bucket([]byte(k.Bucket))
		if bk == nil {
			return nil
		}
		return bk.ForEach(func(key, v []byte) error {
			pv, err := b.decodeKV(k.KVLabel, append([]byte(nil), v...))
			if err != nil {
				if _, _, _, person := partitionNS(k.NS); person {
					return fmt.Errorf("a value doesn't decode: %w", err) // which one is theirs to know
				}
				return fmt.Errorf("the value of %q doesn't decode: %w", key, err)
			}
			out[string(key)] = base64.StdEncoding.EncodeToString(pv)
			return nil
		})
	})
}
