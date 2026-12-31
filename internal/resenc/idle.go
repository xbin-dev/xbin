package resenc

// idle.go: a volume that nobody has is unmounted after a while.

import (
	"log/slog"
	"runtime"
	"slices"
	"time"
)

// There are two kinds of volumes. At each mount the password is stretched as
// its gocryptfs.conf says: hardly, for one made since v0.3.107
// (volumeScryptN); 2^16 times for one made before, which takes 0.1 to 0.3 s
// and 76 MB. A dear one stays mounted longer, and few are mounted at once.
const (
	cheap = iota
	dear
)

// mountPlaces is how many volumes are mounted at a time, by kind: a page with
// twenty tiles asks for forty at once, and forty dear ones want 3.7 GB. The
// cheap ones only wait so that the first are there early. Not fewer than eight,
// because on a slow disk a mount waits more than it works: sixty people at once
// on two processors, where each mount waits 0.1 s for the disk, had all their
// volumes after 8 to 15 s with two places and after 3 to 4 with eight; on a fast
// disk after 2 to 3 s with either.
func mountPlaces() [2]int { return [2]int{cheap: max(8, runtime.GOMAXPROCS(0)/4), dear: 2} }

// idleEnv sets how long a volume that nobody has stays mounted: a Go
// duration for every one, or "off", which leaves them all mounted until the
// vault is sealed or xbind stops.
const idleEnv = "XBIN_VOLUME_IDLE"

// idleSetting reads idleEnv's value: the times by kind.
func idleSetting(s string) [2]time.Duration {
	if s == "off" {
		return [2]time.Duration{forever, forever}
	}
	if s != "" {
		if d, err := time.ParseDuration(s); err == nil && d >= 0 {
			return [2]time.Duration{d, d}
		}
		slog.Warn(idleEnv+" is neither a duration (5m) nor off: ignored", "value", s)
	}
	return [2]time.Duration{cheap: 5 * time.Minute, dear: time.Hour}
}

// CloseIdle unmounts what nobody has and nobody has had for as long as its
// kind stays (idleSetting), and answers it. What it finds somebody at work on
// is left for the next time.
func (m *Manager) CloseIdle(now time.Time) []Mount {
	return m.closeWhere(forever, func(vol *volume) bool {
		stays := m.idle[vol.view.kind]
		return stays >= 0 && now.Sub(vol.used) >= stays
	})
}

// Expire has a volume that nobody has closed at the next round, however lately
// it was used: whoever had it was put out because memory is short. If somebody
// has it, it changes nothing.
func (m *Manager) Expire(scopeKey, name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if vol := m.volumes[scopeKey+"/"+name]; vol != nil && len(vol.holds) == 0 {
		vol.used = time.Time{}
	}
}

// WatchIdle has CloseIdle called every so often until Close: every 30 s, or
// more often where volumes stay for less than two minutes.
func (m *Manager) WatchIdle() {
	every := 30 * time.Second
	for _, stays := range m.idle {
		if stays >= 0 {
			every = min(every, max(stays/4, 50*time.Millisecond))
		}
	}
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				m.CloseIdle(m.now())
			case <-m.over:
				return
			}
		}
	}()
}

// roomAtLimit is how many volumes a mount closes that the server refused
// because it has as many FUSE mounts as it allows (ErrMountLimit): more than
// the one it needs, so that who mounts beside it doesn't take its room.
const roomAtLimit = 4

// closeWhere unmounts volumes that nobody has and due names (nil: any), the
// longest unused first and n at most (forever: all), and answers them.
func (m *Manager) closeWhere(n int, due func(*volume) bool) (out []Mount) {
	quiet := func(vol *volume) bool { return due == nil || due(vol) }
	m.mu.Lock()
	var vols []*volume
	for _, vol := range m.volumes {
		if vol.view != nil && len(vol.holds) == 0 && quiet(vol) {
			vols = append(vols, vol)
		}
	}
	slices.SortFunc(vols, func(a, b *volume) int { return a.used.Compare(b.used) })
	m.mu.Unlock()
	for _, vol := range vols {
		if len(out) == n {
			break
		}
		if mt, ok := m.closeOne(vol, func() bool { return quiet(vol) }); ok {
			out = append(out, mt)
		}
	}
	return out
}

// closeOne unmounts vol if nobody has it and due still says so, and waits for
// its gocryptfs to end: the memory it held is free then. It waits for nobody
// else: not for who works on vol, not for who has a file of it open.
func (m *Manager) closeOne(vol *volume, due func() bool) (mt Mount, ok bool) {
	if vol.take(0) != nil {
		return mt, false
	}
	defer vol.let()
	m.mu.Lock()
	w := vol.view
	if w == nil || len(vol.holds) > 0 || !due() {
		m.mu.Unlock()
		return mt, false
	}
	vol.closing = true // judged and shut in one step: who comes now waits, and mounts it again
	mt = vol.mount()
	m.mu.Unlock()
	m.step("close: nobody has it")
	if err := m.unmount(vol, 0, false); err != nil {
		m.mu.Lock()
		said := w.busy
		w.busy = true
		m.mu.Unlock()
		if !said {
			slog.Warn("resource encryption: a volume that nobody has can't be unmounted, a program on the host has it open; it is tried again", "volume", vol.key, "err", err)
		}
		return mt, false
	}
	m.uncounted(vol, m.settle(vol, exitGrace))
	return mt, true
}
