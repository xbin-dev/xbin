package broker

// backup_lost.go: what a backup couldn't do or read, told and remembered.
//
//   - A block of a file that can't be read is zeros in the archive (internal/
//     backup, view.go), and a kv value that doesn't decrypt isn't in it. The log
//     says so, the backup's answer, and an alert for the admins until an archive
//     under the same key has everything.
//   - Retention keeps the newest archive that has everything beyond its count,
//     while all those within it lack something: it may be the last place where
//     that is (pruneKey). Which ones lack something is in the tile's
//     data/backup-refs/<CompKey>.json.
//   - A scheduled backup that failed is an alert until one works.
//
// What a person's partition holds is theirs: of their archive the resource is
// named, never a file or a key.

import (
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/xbin-dev/xbin/internal/backup"
)

// The kinds of alert (GET /alerts), for admins.
const (
	alertBackupLacks  = "backup-incomplete"
	alertBackupFailed = "backup-failed"
)

// backupAlerts is what is wrong with the last backups, by what each is about.
type backupAlerts struct {
	mu sync.Mutex
	of map[string]backupAlert
}

type backupAlert struct {
	Alert
	key, lacks string // alertBackupLacks: the archive's key; of whom it lacks what, in words
}

// set notes a, or with nil that nothing is wrong any more.
func (as *backupAlerts) set(about string, a *backupAlert) {
	as.mu.Lock()
	defer as.mu.Unlock()
	if a == nil {
		delete(as.of, about)
		return
	}
	if as.of == nil {
		as.of = map[string]backupAlert{}
	}
	as.of[about] = *a
}

// list answers them in the order of what they are about.
func (as *backupAlerts) list() (out []backupAlert) {
	as.mu.Lock()
	defer as.mu.Unlock()
	for _, about := range slices.Sorted(maps.Keys(as.of)) {
		out = append(out, as.of[about])
	}
	return out
}

// backupTroubles are the alerts about backups of tiles that are still there: a
// line each, or one for all of a kind where they are many. An archiver that is
// down fails every tile's.
func (b *Broker) backupTroubles() (out []Alert) {
	all := b.backupAlerts.list()
	for kind, words := range map[string]string{alertBackupFailed: "scheduled backups failed", alertBackupLacks: "of the last backups aren't whole"} {
		var of []Alert
		for _, a := range all {
			if _, ok := b.Reg.Component(a.Tile); ok && a.Kind == kind {
				of = append(of, a.Alert)
			}
		}
		if n := len(of); n > mostNamed {
			of = []Alert{{Level: "warn", Kind: kind, Message: fmt.Sprintf("%d %s. One of them: %s", n, words, of[0].Message)}}
		}
		out = append(out, of...)
	}
	slices.SortStableFunc(out, func(a, b Alert) int { return strings.Compare(a.Kind, b.Kind) })
	return out
}

// lacking is what the newest archives of tile lack, in words: those under
// keys, or all of them.
func (b *Broker) lacking(tile string, keys ...string) (out []string) {
	for _, a := range b.backupAlerts.list() {
		if a.Tile == tile && a.lacks != "" && (len(keys) == 0 || slices.Contains(keys, a.key)) {
			out = append(out, a.lacks)
		}
	}
	return out
}

// noteArchived takes note of what the archive that was just stored under key,
// as version v, lacks. The caller holds the tile's backup lock.
func (b *Broker) noteArchived(provider string, s archiveSeal, key, v string, lost backup.Unreadable) {
	about := "lacks " + key
	if len(lost.Parts) == 0 {
		b.backupAlerts.set(about, nil)
		return
	}
	words := lostWords(lost, s.kind == backup.KindPartition)
	slog.Warn("backup: a part of the data can't be read; it is zeros in the archive, or isn't in it", "of", s.of, "what", words, "version", v)
	b.backupAlerts.set(about, &backupAlert{key: key, lacks: s.of + ": " + words, Alert: Alert{Level: "warn", Kind: alertBackupLacks, Tile: s.tile,
		Message: "The last backup of " + s.of + " isn't whole. This can't be read: " + words + ". The newest whole one is kept."}})
	if archiveVersion.MatchString(v) {
		r := b.loadBackupRefs(provider, s.tile)
		if r.Lacking == nil {
			r.Lacking = map[string][]string{}
		}
		r.Lacking[key] = append(r.Lacking[key], v)
		b.saveBackupRefs(s.tile, r)
	}
}

// scheduledBackupDone sets or ends the alert about the scheduled backup of
// what: a tile, a deployment of it, its people's partitions. While the vault is
// sealed there is none, which is no news of any tile.
func (b *Broker) scheduledBackupDone(tile, what string, err error) {
	if err == nil {
		b.backupAlerts.set("failed "+what, nil)
		return
	}
	slog.Warn("scheduled backup failed", "of", what, "err", err)
	if b.vaultSealed() {
		return
	}
	b.backupAlerts.set("failed "+what, &backupAlert{Alert: Alert{Level: "warn", Kind: alertBackupFailed, Tile: tile,
		Message: "The scheduled backup of " + what + " failed: " + err.Error()}})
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
	switch name = showName(name); {
	case p.Blocks == 1:
		return fmt.Sprintf("%s, block %d", name, p.Block)
	case p.Blocks > 1:
		return fmt.Sprintf("%s, blocks %d to %d", name, p.Block, p.Block+p.Blocks-1)
	}
	return name
}

// showName is a file's name for a line of text: a tile's program made it up.
func showName(name string) string {
	name = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 200 {
		return "…" + string(r[len(r)-200:]) // the end says which file it is
	}
	return name
}
