package agentprefs

// idle.go — after how long at rest a person's workspace agent summarises a
// conversation before it goes on (D317, D327): Prefs.IdleCompact.
//
// The engine that does it is the agent template's backend
// (builtin-templates/agent/_backend/idle_compact.go, parseIdleAfter), which
// xbind can't import: what it accepts is ported here, and both packages'
// tests hold the same vectors. The backend reads the value from its
// person's GET /delegate/state (server/delegateapi.go), where it already
// reads their pause and their web and MCP switches, at most once a second
// and before it judges a conversation's rest.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// The choices xbin's Preferences offer (web/agent-prefs.js IDLE, the app's
// AgentIdleWords), in their order. IdleDefault is what an unset preference
// means; IdleOff is never.
const (
	IdleDefault = "6h"
	IdleOff     = "off"
)

// IdleChoices are the values the sheet offers: an hour, six hours (the
// default), a day, a week, never.
var IdleChoices = []string{"1h", IdleDefault, "1d", "7d", IdleOff}

// IdleCompact is userID's preference ("" unset: a nil store too).
func (s *Store) IdleCompact(userID string) string {
	if s == nil || userID == "" {
		return ""
	}
	return s.Get(userID).IdleCompact
}

// IdleValue is s as the preference keeps it: lower case, trimmed, never as
// "off" — or an error naming the choices for what the engine wouldn't take.
// "" is unset (the default). A duration is kept as written ("90m" stays
// "90m": the sheet shows it so).
func IdleValue(s string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	if v == "" {
		return "", nil
	}
	if _, ok := IdleAfter(v); !ok {
		return "", fmt.Errorf(`idleCompact: %q isn't one of the choices — "1h", "6h" (the default), "1d", "7d" or "off" (never) — nor another duration from a minute to a year, like "90m" or "12h"`, s)
	}
	switch v {
	case "0", "never":
		v = IdleOff
	}
	return v, nil
}

// IdleAfter reads a value as the engine does (parseIdleAfter): a duration
// ("6h", "90m", "1h30m"), days ("2d", "1.5d"), or "off" / "0" / "never" —
// 0. ok is false for anything else, and for a duration under a minute or
// over a year.
func IdleAfter(s string) (d time.Duration, ok bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "":
		return 0, false
	case "off", "0", "never":
		return 0, true
	}
	if n, isDays := strings.CutSuffix(s, "d"); isDays {
		days, err := strconv.ParseFloat(n, 64)
		if err != nil {
			return 0, false
		}
		d = time.Duration(days * float64(24*time.Hour))
	} else {
		var err error
		if d, err = time.ParseDuration(s); err != nil {
			return 0, false
		}
	}
	if d < time.Minute || d > 366*24*time.Hour {
		return 0, false
	}
	return d, true
}
