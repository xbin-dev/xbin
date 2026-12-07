package broker

// importsource.go — the source a tile.import or import.attach line names,
// read with no network (D291): internal/gitsrc's reading of what a person
// types (gitsrc.Parse, spec of 2026-12-07 §2.1), made into what the line
// shows and sends — the canonical spec, what was named after '@', and the
// name a new tile takes from it by default. Nothing here dials: a line is
// written from the text alone, and the route that applies it resolves the
// source again, as the approver.

import (
	"errors"
	"path"
	"regexp"
	"strings"

	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// importSource is a source as an import line reads it.
type importSource struct {
	// Spec is what the line shows and sends as the source: the canonical
	// spec of the one repository and folder the text names (gitsrc's), or —
	// for an address whose split between repository and folder only the
	// host can tell — the whole path as gitsrc writes it, which the route
	// probes exactly as it would the text.
	Spec string
	// Ref is what the text names after '@' in gitsrc's normal form: ""
	// none, "latest", "<prefix>*" (version tags of that prefix; "*" the
	// repository's own), or a branch, tag or commit. A browser address's
	// ref is the first segment after tree/ (no dial tells a branch holding
	// '/' from a folder).
	Ref string
}

// parseImportSource reads a source (the file comment). The error is a
// sentence that never repeats what was typed (an address may carry a
// credential): gitsrc's own, with the parts it quotes of the text left out.
func parseImportSource(text string) (importSource, error) {
	c, err := gitsrc.Parse(text)
	if err != nil {
		return importSource{}, errors.New(importSourceRefusal(c.Text, err))
	}
	switch {
	case len(c.Splits) == 0:
		return importSource{}, errors.New("That names no repository: write it as github.com/owner/repo, or by its https:// or ssh:// address.")
	case c.TreePath != "":
		// a browser address: <ref>/<folder>, Resolve matching the ref against
		// the repository's refs, longest first. Without dialing, the ref is
		// the first segment; the route refuses a reading the repository
		// doesn't bear out (no such branch, no such folder).
		ref, folder, _ := strings.Cut(c.TreePath, "/")
		return importSource{Spec: c.Splits[0].WithFolder(folder).Spec, Ref: ref}, nil
	case len(c.Splits) == 1:
		return importSource{Spec: c.Splits[0].Spec, Ref: c.Ref}, nil
	}
	// Several splits to probe: the one that takes the whole path as the
	// repository is written as the text's own path, and probes the same way.
	for _, sp := range c.Splits {
		if sp.Folder == "" && sameProbes(sp.Spec, c.Splits) {
			return importSource{Spec: sp.Spec, Ref: c.Ref}, nil
		}
	}
	return importSource{}, errors.New("Say where the repository ends: put // between the repository and the folder (example.com/group/repo//tiles/calendar).")
}

// sameProbes: spec, read again, names exactly the repositories and folders
// splits does, in the same order.
func sameProbes(spec string, splits []gitsrc.Split) bool {
	c, err := gitsrc.Parse(spec)
	if err != nil || c.Ref != "" || c.TreePath != "" || len(c.Splits) != len(splits) {
		return false
	}
	for i, sp := range c.Splits {
		if sp.URL != splits[i].URL || sp.Folder != splits[i].Folder || sp.Spec != splits[i].Spec {
			return false
		}
	}
	return true
}

var quotedPart = regexp.MustCompile(`"[^"]*"`)

// sentenceLiterals are the parts gitsrc's sentences quote of their own: the
// characters and names a source can't hold.
var sentenceLiterals = map[string]bool{`".git"`: true, `".."`: true, `"."`: true, `"-"`: true, `"/"`: true, `"//"`: true,
	`"@"`: true, `"?"`: true, `"#"`: true, `"\"`: true}

// importSourceRefusal is gitsrc's sentence for text without what it repeats
// of the text: any other quoted part is said as "This" (at the start) or
// "it", and the text itself as "owner/repo".
func importSourceRefusal(text string, err error) string {
	msg := err.Error()
	t := strings.TrimSpace(text)
	msg = quotedPart.ReplaceAllStringFunc(msg, func(q string) string {
		if sentenceLiterals[q] {
			return q
		}
		return "\x00"
	})
	if strings.HasPrefix(msg, "\x00") {
		msg = "This" + msg[1:]
	}
	msg = strings.ReplaceAll(msg, "\x00", "it")
	if len(t) >= 3 {
		msg = strings.ReplaceAll(msg, t, "owner/repo")
	}
	return msg
}

// importSourceBase is the name a new tile takes from its source by default:
// the last segment of its spec, .git dropped ("calendar" for
// github.com/acme/tiles/calendar).
func importSourceBase(spec string) string {
	spec = strings.TrimSuffix(strings.TrimRight(spec, "/"), ".git")
	if i := strings.LastIndexAny(spec, "/:"); i >= 0 {
		spec = spec[i+1:]
	}
	return path.Base(strings.TrimSuffix(spec, ".git"))
}

var (
	// versionTagRe: a version tag of the repository's own (v1, v1.2, v1.2.3,
	// the v optional); prefixedTagRe one with a prefix (calendar-v1.2.0,
	// tiles/calendar/v1.2.0, calendar@1.2.0) — gitsrc's reading of a version
	// tag, as a ref is read without asking the repository (a pin).
	versionTagRe  = regexp.MustCompile(`^v?[0-9]+(\.[0-9]+){0,2}$`)
	prefixedTagRe = regexp.MustCompile(`^.+[-/@](v[0-9]+(\.[0-9]+){0,2}|[0-9]+\.[0-9]+(\.[0-9]+)?)$`)
	commitRe      = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
	slugRun       = regexp.MustCompile(`[^a-z0-9]+`)
)

// importSlug is a bare name as a path segment: lower case, any run of
// other characters one '-'.
func importSlug(name string) string {
	return strings.Trim(slugRun.ReplaceAllString(strings.ToLower(name), "-"), "-")
}
