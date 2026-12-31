package resenc

import "time"

// What the tests outside of the package (resenc_test, over the stand-in) see
// of its inside.

// Counts are a volume's holds, how many of those were told its view, and
// whether it is mounted.
func (m *Manager) Counts(key string) (holds, users int, up bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	vol := m.volumes[key]
	if vol == nil {
		return 0, 0, false
	}
	return len(vol.holds), len(vol.users()), vol.view != nil
}

// Closing reports whether a volume's view is being taken down, or waits for
// those who have it to be.
func (m *Manager) Closing(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	vol := m.volumes[key]
	return vol != nil && vol.closing
}

// SetPlaces sets how many cheap and dear volumes mount at a time.
func (m *Manager) SetPlaces(few, dearOnes int) { m.places = [2]int{cheap: few, dear: dearOnes} }

// SetIdle sets how long a volume stays that nobody has, by XBIN_VOLUME_IDLE's
// value.
func (m *Manager) SetIdle(s string) { m.idle = idleSetting(s) }

// SetBoot sets how long an earlier xbind's gocryptfs may take to end, and how
// long somebody waits for the look for them.
func SetBoot(grace, wait time.Duration) (restore func()) {
	g, w := bootGrace, sweepWait
	bootGrace, sweepWait = grace, wait
	return func() { bootGrace, sweepWait = g, w }
}

// SetSealWait sets how long a seal waits for a mount that is under way.
func SetSealWait(d time.Duration) (restore func()) {
	was := sealWait
	sealWait = d
	return func() { sealWait = was }
}

// SetGraces sets how long a gocryptfs may take to end and how long an unmount
// that is refused is tried, and answers what puts them back.
func SetGraces(exit, busy time.Duration) (restore func()) {
	e, b := exitGrace, busyGrace
	exitGrace, busyGrace = exit, busy
	return func() { exitGrace, busyGrace = e, b }
}

// Check looks for what must not be at any moment, between any two steps.
func (m *Manager) Check() (wrong []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	up := 0
	for key, vol := range m.volumes {
		w := vol.view
		if w != nil {
			up++
		}
		switch mounted := m.kernel.Mounted(vol.dir); {
		case w != nil && w.epoch == m.epoch && !vol.closing && !mounted:
			wrong = append(wrong, key+": people are told a view that isn't mounted")
		case w == nil && mounted && len(vol.work) == 0:
			wrong = append(wrong, key+": it is mounted, and nobody knows")
		case w != nil && w.epoch > m.epoch:
			wrong = append(wrong, key+": a view from the future")
		}
		for h := range vol.holds {
			if h.vol != vol {
				wrong = append(wrong, key+": somebody else's hold")
			}
		}
	}
	if up != m.up {
		wrong = append(wrong, "the count of views is off")
	}
	for kind, n := range m.mounting {
		if n < 0 || n > m.places[kind] {
			wrong = append(wrong, "more mounts under way than there are places")
		}
	}
	return wrong
}

const (
	Forever       = forever
	FailureStands = 5 * time.Second
	IdleCheap     = 5 * time.Minute
	IdleDear      = time.Hour
	RoomAtLimit   = roomAtLimit
)
