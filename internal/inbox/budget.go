package inbox

// budget.go — the rows' budgets (D347; docs/protocol/notifications.md
// §Budgets): what one source may store at each level for one person, and
// what all sources together may store as important for one person. Over a
// budget nothing is lost: the row is stored a level lower (important →
// normal → quiet) and marked limited, saying why with the numbers; past
// the quiet budget a source's rows of the hour collapse into one "N more"
// row. A source that keeps going past its important budget is held to
// normal for a day. In memory, like the push plane's budgets: a restart
// refills them. Push budgets are the push plane's and unchanged.

import (
	"fmt"
	"sync"
	"time"
)

// Rate is a token bucket: Burst tokens, refilled at Per tokens a Window.
// A zero Rate never limits.
type Rate struct {
	Per    float64
	Window time.Duration
	Burst  float64
}

func (r Rate) zero() bool { return r.Per <= 0 || r.Window <= 0 || r.Burst <= 0 }

// Budgets is the table. Source budgets are per (source, person); a source
// is a sender and its tile (a tile, xbind about a tile, the workspace
// agent).
type Budgets struct {
	Quiet         Rate // per source → person
	Normal        Rate
	ImportantHour Rate
	ImportantDay  Rate
	// PersonImportant is what all sources together store as important for
	// one person.
	PersonImportant Rate
	// LowerAfter refusals of a source's important rows within LowerWindow
	// hold it to normal for LowerFor.
	LowerAfter  int
	LowerWindow time.Duration
	LowerFor    time.Duration
}

// DefaultBudgets are D347's table.
var DefaultBudgets = Budgets{
	Quiet:           Rate{Per: 120, Window: time.Hour, Burst: 120},
	Normal:          Rate{Per: 30, Window: time.Hour, Burst: 10},
	ImportantHour:   Rate{Per: 6, Window: time.Hour, Burst: 6},
	ImportantDay:    Rate{Per: 20, Window: 24 * time.Hour, Burst: 20},
	PersonImportant: Rate{Per: 40, Window: 24 * time.Hour, Burst: 40},
	LowerAfter:      3, LowerWindow: 24 * time.Hour, LowerFor: 24 * time.Hour,
}

// limiter is token buckets by key; full idle buckets are forgotten, so
// it holds only keys active within a refill.
type limiter struct {
	rate    Rate
	buckets map[string]*tokens
	sweep   time.Time
}

type tokens struct {
	n  float64
	at time.Time
}

func (l *limiter) level(key string, now time.Time) *tokens {
	perSec := l.rate.Per / l.rate.Window.Seconds()
	if now.Sub(l.sweep) > 10*time.Minute {
		l.sweep = now
		for k, b := range l.buckets {
			if b.n+now.Sub(b.at).Seconds()*perSec >= l.rate.Burst {
				delete(l.buckets, k)
			}
		}
	}
	b := l.buckets[key]
	if b == nil {
		b = &tokens{n: l.rate.Burst, at: now}
		l.buckets[key] = b
	}
	b.n = min(l.rate.Burst, b.n+now.Sub(b.at).Seconds()*perSec)
	b.at = now
	return b
}

// has reports whether key has a token, take spends it.
func (l *limiter) has(key string, now time.Time) bool {
	return l.rate.zero() || l.level(key, now).n >= 1
}

func (l *limiter) take(key string, now time.Time) {
	if !l.rate.zero() {
		l.level(key, now).n--
	}
}

type budgets struct {
	b   Budgets
	now func() time.Time

	mu                       sync.Mutex
	quiet, normal, hour, day *limiter
	person                   *limiter
	refused                  map[string][]time.Time // source key → its important refusals within LowerWindow
	lowered                  map[string]time.Time   // source key → held to normal until
}

func newBudgets(b Budgets, now func() time.Time) *budgets {
	l := func(r Rate) *limiter { return &limiter{rate: r, buckets: map[string]*tokens{}} }
	return &budgets{b: b, now: now, quiet: l(b.Quiet), normal: l(b.Normal), hour: l(b.ImportantHour), day: l(b.ImportantDay),
		person: l(b.PersonImportant), refused: map[string][]time.Time{}, lowered: map[string]time.Time{}}
}

// admission is what the budgets made of a row.
type admission struct {
	level Level
	told  Level // the level the source's own budgets allow (what it is told)
	own   bool  // its own budget lowered it
	whole bool  // the person-wide budget lowered it
	more  bool  // past the quiet budget: the hour's "N more" row
	why   string
}

func rateWords(r Rate) string {
	switch r.Window {
	case time.Hour:
		return fmt.Sprintf("%g an hour", r.Per)
	case 24 * time.Hour:
		return fmt.Sprintf("%g a day", r.Per)
	}
	return fmt.Sprintf("%g every %s", r.Per, r.Window)
}

// admit runs a row of level lvl from source (named name in the words) to
// user through the budgets. stands: one that never goes below normal (it
// waits for the person, or is xbind's own word on what is theirs): the
// busiest hour is when a question would be missed.
func (b *budgets) admit(source, user, name string, lvl Level, stands bool) admission {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	key := source + "\x00" + user
	a := admission{level: lvl, told: lvl}
	if lvl == Important {
		until, held := b.lowered[key]
		if held && now.After(until) {
			delete(b.lowered, key)
			held = false
		}
		switch {
		case held:
			a.level, a.told, a.own = Normal, Normal, true
			a.why = fmt.Sprintf("Stored as normal: %s kept sending past its budget of important notifications (%s, %s), so they are normal until %s.",
				name, rateWords(b.b.ImportantHour), rateWords(b.b.ImportantDay), until.UTC().Format("2006-01-02 15:04 UTC"))
		case !b.hour.has(key, now) || !b.day.has(key, now):
			which := rateWords(b.b.ImportantHour)
			if b.hour.has(key, now) {
				which = rateWords(b.b.ImportantDay)
			}
			a.level, a.told, a.own = Normal, Normal, true
			a.why = fmt.Sprintf("Stored as normal: %s sent you more important notifications than its budget allows (%s, %s; this one went past %s).",
				name, rateWords(b.b.ImportantHour), rateWords(b.b.ImportantDay), which)
			b.refuse(key, now)
		case !b.person.has(user, now):
			b.hour.take(key, now)
			b.day.take(key, now)
			a.level, a.whole = Normal, true
			a.why = fmt.Sprintf("Stored as normal: you got more than %s important notifications from all sources together.", rateWords(b.b.PersonImportant))
		default:
			b.hour.take(key, now)
			b.day.take(key, now)
			b.person.take(user, now)
			return a
		}
	}
	if a.level == Normal {
		if b.normal.has(key, now) {
			b.normal.take(key, now)
			return a
		}
		if stands {
			return a
		}
		a.level, a.told, a.own = Quiet, Quiet, true
		a.why = fmt.Sprintf("Stored as quiet: %s sent you more notifications than its budget allows (%s, %g at once).", name, rateWords(b.b.Normal), b.b.Normal.Burst)
	}
	if b.quiet.has(key, now) {
		b.quiet.take(key, now)
		return a
	}
	a.level, a.told, a.own, a.more = Quiet, Quiet, true, true
	a.why = fmt.Sprintf("Counted here: %s sent you more than %s quiet notifications; the rest of the hour's are counted in this row.", name, rateWords(b.b.Quiet))
	return a
}

// refuse counts an important refusal of key; LowerAfter of them within
// LowerWindow hold it to normal for LowerFor.
func (b *budgets) refuse(key string, now time.Time) {
	if b.b.LowerAfter <= 0 {
		return
	}
	keep := b.refused[key][:0]
	for _, t := range b.refused[key] {
		if now.Sub(t) < b.b.LowerWindow {
			keep = append(keep, t)
		}
	}
	keep = append(keep, now)
	if len(keep) >= b.b.LowerAfter {
		b.lowered[key] = now.Add(b.b.LowerFor)
		delete(b.refused, key)
		return
	}
	b.refused[key] = keep
	if len(b.refused) > 10000 { // bounded: forget the quiet ones
		for k, ts := range b.refused {
			if len(ts) == 0 || now.Sub(ts[len(ts)-1]) >= b.b.LowerWindow {
				delete(b.refused, k)
			}
		}
	}
}
