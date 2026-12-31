package broker

// backup_lost.go: what a backup couldn't do or read, told and remembered.
//
//   - A block of a file that can't be read is zeros in the archive (internal/
//     backup, view.go), and a kv value that doesn't decrypt isn't in it. Data
//     that a seed, a reset or a restore left partial isn't whole in it. The log
//     says so, the backup's answer, the lists of versions and the restore. (The
//     admins' alert about a file is the one of its volume, whoever tried to read
//     it: kind unreadable-file.)
//   - Retention keeps the newest archive that has everything beyond its count,
//     while all those within it lack something: it may be the last place where
//     that is (pruneKey). Which ones lack something is in the tile's
//     data/backup-refs/<CompKey>.json.
//   - A scheduled backup that failed is an alert until one works.
//
// What a person's partition holds is theirs: of their archive the resource is
// named, never a file or a key.

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/xbin-dev/xbin/internal/backup"
)

// alertBackupFailed is the kind of the admins' alert (GET /alerts).
const alertBackupFailed = "backup-failed"

// lastBackups is what is wrong with the last backups.
type lastBackups struct {
	mu     sync.Mutex
	failed map[string]Alert // scheduled ones, by what each is of
	lacks  map[string]lacks // by the archive's key
}

// lacks is what an archive of tile lacks, in words.
type lacks struct{ tile, words string }

// backupTroubles are the alerts about backups of tiles that are still there: a
// line each, or one for all where they are many. An archiver that is down fails
// every tile's.
func (b *Broker) backupTroubles() (out []Alert) {
	l := &b.lastBackups
	l.mu.Lock()
	for _, what := range slices.Sorted(maps.Keys(l.failed)) {
		out = append(out, l.failed[what])
	}
	l.mu.Unlock()
	out = slices.DeleteFunc(out, func(a Alert) bool { _, ok := b.Reg.Component(a.Tile); return !ok })
	if n := len(out); n > mostNamed {
		return []Alert{{Level: "warn", Kind: alertBackupFailed, Message: fmt.Sprintf("%d scheduled backups failed. One of them: %s", n, out[0].Message)}}
	}
	return out
}

// lacking is what the newest archives of tile lack, in words: those under
// keys, or all of them.
func (b *Broker) lacking(tile string, keys ...string) (out []string) {
	l := &b.lastBackups
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, key := range slices.Sorted(maps.Keys(l.lacks)) {
		if of := l.lacks[key]; of.tile == tile && (len(keys) == 0 || slices.Contains(keys, key)) {
			out = append(out, of.words)
		}
	}
	return out
}

// noteArchived takes note of what the archive that was just stored under key,
// as version v, lacks. The caller holds the tile's backup lock.
func (b *Broker) noteArchived(provider string, s archiveSeal, key, v string, lost backup.Unreadable) {
	l, words := &b.lastBackups, lostWords(lost, s.kind == backup.KindPartition)
	l.mu.Lock()
	if delete(l.lacks, key); words != "" {
		if l.lacks == nil {
			l.lacks = map[string]lacks{}
		}
		l.lacks[key] = lacks{s.tile, s.of + ": " + words}
	}
	l.mu.Unlock()
	if words == "" {
		return
	}
	slog.Warn("backup: a part of the data can't be read; it is zeros in the archive, or isn't in it", "of", s.of, "what", words, "version", v)
	if archiveVersion.MatchString(v) {
		r := b.loadBackupRefs(provider, s.tile)
		if r.Lacking == nil {
			r.Lacking = map[string][]string{}
		}
		r.Lacking[key] = append(r.Lacking[key], v)
		b.saveBackupRefs(s.tile, r)
	}
}

// readThrough reads the archive raw to its end, and answers what it lacks.
func (b *Broker) readThrough(raw []byte) (backup.Unreadable, error) {
	br, err := b.openArchive(raw)
	if err != nil {
		return backup.Unreadable{}, err
	}
	for err == nil {
		_, _, err = br.Next()
	}
	if err == io.EOF {
		err = nil
	}
	return br.Lost, err
}

// markIncomplete adds incomplete to those of vs, versions under key of tile as
// its archiver lists them, that lack something, for whoever chooses one to
// restore, and reports whether there are any.
func (b *Broker) markIncomplete(tile, key string, vs []json.RawMessage) (any bool) {
	refs := b.loadBackupRefs(b.archiveProvider(tile), tile)
	if len(refs.Lacking) == 0 {
		return false
	}
	for i, raw := range vs {
		v := map[string]json.RawMessage{}
		var name string
		if json.Unmarshal(raw, &v) == nil && json.Unmarshal(v["version"], &name) == nil && !refs.whole(tile, key, name) {
			v["incomplete"] = json.RawMessage("true")
			vs[i], _ = json.Marshal(v)
			any = true
		}
	}
	return any
}

// scheduledBackupDone sets or ends the alert about the scheduled backup of
// what: a tile, a deployment of it, its people's partitions. While the vault is
// sealed there is none, which is no news of any tile.
func (b *Broker) scheduledBackupDone(tile, what string, err error) {
	if err != nil {
		slog.Warn("scheduled backup failed", "of", what, "err", err)
		if b.vaultSealed() {
			return
		}
	}
	l := &b.lastBackups
	l.mu.Lock()
	defer l.mu.Unlock()
	if delete(l.failed, what); err != nil {
		if l.failed == nil {
			l.failed = map[string]Alert{}
		}
		l.failed[what] = Alert{Level: "warn", Kind: alertBackupFailed, Tile: tile, Message: "The scheduled backup of " + what + " failed: " + err.Error()}
	}
}

// peopleOf names whose a backup of a tile's people is.
func peopleOf(tile string) string { return "people's partitions of " + tile }

// mostNamed is how many things an alert names; the rest is counted.
const mostNamed = 5

// few is the first of names, and how many there are more.
func few(names []string, more int) string {
	if n := len(names) - mostNamed; n > 0 {
		names, more = names[:mostNamed], more+n
	}
	if more > 0 {
		names = append(slices.Clone(names), fmt.Sprintf("and %d more", more))
	}
	return strings.Join(names, "; ")
}

// lostWords says what u is: "db/db.sqlite, block 17; files/photos/". Of a
// person's volumes it names the resource only.
func lostWords(u backup.Unreadable, person bool) string {
	var out []string
	for _, p := range u.Parts {
		typ, name, _ := strings.Cut(strings.TrimPrefix(p.Name, backup.DataPrefix), "/") // <type>/<resource>/<path>
		w := partWords(p, name)
		switch res, _, _ := strings.Cut(name, "/"); {
		case p.Name == backup.DataPrefix:
			w = "part of the data, which was left partial"
		case person && typ == "kv":
			w = "a value in " + res
		case person && strings.HasSuffix(name, "/"):
			w = "a folder in " + res
		case person:
			w = "a file in " + res
		}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return few(out, u.More)
}

// partWords is part p of the file called name.
func partWords(p backup.LostPart, name string) string {
	if name = printable(name); p.Blocks == 0 {
		return name
	}
	return name + ", " + blockWords(p)
}

func blockWords(p backup.LostPart) string {
	if p.Blocks == 1 {
		return fmt.Sprintf("block %d", p.Block)
	}
	return fmt.Sprintf("blocks %d to %d", p.Block, p.Block+p.Blocks-1)
}

// lostBlocks says which blocks of the member called name u has.
func lostBlocks(u backup.Unreadable, name string) string {
	var out []string
	for _, p := range u.Parts {
		if p.Name == name && p.Blocks > 0 {
			out = append(out, blockWords(p))
		}
	}
	return few(out, 0)
}
