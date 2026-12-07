package imports

// policy.go — an import's effective policy: its own mode and wait over the
// workspace's defaults (wssettings key imports), the period of checks the
// workspace's alone. Values out of bounds never install anything on a
// guess: they read as mode notify.

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/wssettings"
)

// Policy is how one import is updated.
type Policy struct {
	Mode  string        // deployments.ImportAuto or ImportNotify
	Wait  time.Duration // how long a version must have been seen before it installs by itself
	Every time.Duration // the period of checks
}

// PolicyWire is a Policy on the wire: {mode, wait, every}, durations as
// "24h".
type PolicyWire struct {
	Mode  string `json:"mode"`
	Wait  string `json:"wait"`
	Every string `json:"every"`
	Error string `json:"error,omitempty"` // a value out of bounds, why the mode reads notify
}

// Wire is p as GET /imports shows it.
func (p Policy) Wire() PolicyWire {
	return PolicyWire{Mode: p.Mode, Wait: wssettings.FormatImportDuration(p.Wait), Every: wssettings.FormatImportDuration(p.Every)}
}

// DefaultPolicy is the built-in policy: auto, a day's wait, daily
// (wssettings.DefaultImports, D294).
func DefaultPolicy() Policy {
	return Policy{Mode: deployments.ImportAuto, Wait: 24 * time.Hour, Every: 24 * time.Hour}
}

// failSafe is what a value that can't be read leaves: told, never
// installed by itself.
func (p Policy) failSafe() Policy {
	p.Mode = deployments.ImportNotify
	return p
}

// Effective is the policy an import with tile policy own follows in a
// workspace with defaults d. It is always usable: a value out of bounds
// makes it mode notify, and the error says which value (a sentence).
func Effective(d wssettings.ImportDefaults, own deployments.ImportPolicy) (Policy, error) {
	p := DefaultPolicy()
	var bad []string
	if d.Mode != "" {
		if err := wssettings.CheckImportMode(d.Mode); err != nil {
			bad = append(bad, "the workspace's "+err.Error())
		} else {
			p.Mode = d.Mode
		}
	}
	if d.Wait != "" {
		if w, err := wssettings.ParseImportWait(d.Wait); err != nil {
			bad = append(bad, "the workspace's "+err.Error())
		} else {
			p.Wait = w
		}
	}
	if d.Every != "" {
		if e, err := wssettings.ParseImportEvery(d.Every); err != nil {
			bad = append(bad, "the workspace's "+err.Error())
		} else {
			p.Every = e
		}
	}
	if own.Mode != "" {
		if err := wssettings.CheckImportMode(own.Mode); err != nil {
			bad = append(bad, "the tile's "+err.Error())
		} else {
			p.Mode = own.Mode
		}
	}
	if own.Wait != "" {
		if w, err := wssettings.ParseImportWait(own.Wait); err != nil {
			bad = append(bad, "the tile's "+err.Error())
		} else {
			p.Wait = w
		}
	}
	if len(bad) > 0 {
		return p.failSafe(), fmt.Errorf("updates wait for a person: %s", strings.Join(bad, "; "))
	}
	return p, nil
}

// CheckPolicy is nil for a tile policy a person may set; it returns the
// policy as it is stored (durations in one form).
func CheckPolicy(p deployments.ImportPolicy) (deployments.ImportPolicy, error) {
	if p.Mode != "" {
		if err := wssettings.CheckImportMode(p.Mode); err != nil {
			return p, err
		}
	}
	if p.Wait != "" {
		w, err := wssettings.ParseImportWait(p.Wait)
		if err != nil {
			return p, err
		}
		p.Wait = wssettings.FormatImportDuration(w)
	}
	return p, nil
}

// CheckFollow is nil for what an import may follow: a branch by name, the
// version tags, or a pin to a tag or commit. Whether the name exists is the
// repository's to answer (a check).
func CheckFollow(f gitsrc.Follow) error {
	switch f.Kind {
	case gitsrc.FollowTags: // Name is the tags' prefix: "" the repository's own v1.2.3, "calendar-", "tiles/calendar/"
		if len(f.Name) > 200 || strings.HasPrefix(f.Name, "-") || strings.ContainsAny(f.Name, "*?[\\:~^") ||
			strings.ContainsFunc(f.Name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			return fmt.Errorf("%q can't begin a version tag's name: write a prefix as calendar- or tiles/calendar/", cut(f.Name, 40))
		}
		return nil
	case gitsrc.FollowBranch, gitsrc.FollowPin:
	default:
		return fmt.Errorf("an import follows a branch, the version tags or a pin, not %q", cut(f.Kind, 40))
	}
	what := map[string]string{gitsrc.FollowBranch: "a branch", gitsrc.FollowPin: "a tag or commit"}[f.Kind]
	switch {
	case f.Name == "":
		return fmt.Errorf("name %s to follow", what)
	case len(f.Name) > 255, strings.HasPrefix(f.Name, "-"), strings.ContainsFunc(f.Name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }):
		return fmt.Errorf("%q isn't %s name git accepts", cut(f.Name, 40), what)
	}
	return nil
}
