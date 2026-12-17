package main

// tiledelete_view.go — what the tile-delete routes answer, as bx reads it,
// and how bx tile delete and bx tile deleted say it (tiledelete.go).

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

// --- what the routes answer ---

// tdBinding is one binding the delete undoes or undid (tiledelete.Binding).
type tdBinding struct {
	Consumer string          `json:"consumer"`
	Slot     string          `json:"slot"`
	Ref      json.RawMessage `json:"ref"` // the manifest's BindRef: "<provider>[#<instance>]" or {ref, host?, zone?, listen?}
	Provider string          `json:"provider"`
	Cap      string          `json:"cap"`
	Mine     bool            `json:"mine"`
	tdVerdict
}

// tdVerdict is xbind's verdict on one entry for the caller (B1): May, in a
// restore's offer — nil from an xbind before it, which judges nothing (bx
// then tries every entry, as it always did); NeedsAdmin, in a preview and
// an offer: only a workspace admin may put it back; Why: the route's words.
type tdVerdict struct {
	May        *bool  `json:"may"`
	NeedsAdmin bool   `json:"needsAdmin"`
	Why        string `json:"why"`
}

// held: the offer says the caller may not re-apply it.
func (v tdVerdict) held() bool { return v.May != nil && !*v.May }

// heldWhy is why, with who may when an admin may.
func (v tdVerdict) heldWhy() string {
	switch {
	case v.NeedsAdmin && v.Why != "":
		return "needs a workspace admin: " + v.Why
	case v.NeedsAdmin:
		return "needs a workspace admin"
	case v.Why != "":
		return "can't be re-applied as things stand: " + v.Why
	}
	return "can't be re-applied as things stand"
}

type tdRoute struct {
	Ref    string `json:"ref"`
	Host   string `json:"host"`
	Zone   string `json:"zone"`
	Listen string `json:"listen"`
}

// route reads the binding's ref, a string or an object.
func (b tdBinding) route() tdRoute {
	var r tdRoute
	var s string
	if json.Unmarshal(b.Ref, &s) == nil {
		r.Ref = s
	} else {
		_ = json.Unmarshal(b.Ref, &r)
	}
	if r.Ref == "" {
		r.Ref = b.Provider
	}
	return r
}

func (b tdBinding) String() string {
	r := b.route()
	who := b.Consumer
	if who == "*" {
		who = "the workspace"
	}
	s := fmt.Sprintf("%s %s → %s", who, b.Slot, r.Ref)
	var more []string
	for _, kv := range [][2]string{{"host", r.Host}, {"zone", r.Zone}, {"listen", r.Listen}, {"cap", b.Cap}} {
		if kv[1] != "" {
			more = append(more, kv[0]+" "+kv[1])
		}
	}
	if len(more) > 0 {
		s += " (" + strings.Join(more, ", ") + ")"
	}
	return s
}

// tdGrant is one grant the delete revokes or revoked.
type tdGrant struct {
	From   string `json:"from"`
	Target string `json:"target"`
	Role   string `json:"role"`
	tdVerdict
}

func (g tdGrant) String() string { return fmt.Sprintf("%s → %s : %s", g.From, g.Target, g.Role) }

// tdUnbound is a delete's unbound rows: offered back on a restore.
type tdUnbound struct {
	Bindings []tdBinding `json:"bindings"`
	Grants   []tdGrant   `json:"grants"`
	Admin    []string    `json:"admin"`
}

// tdPreview is GET /tiles/delete-preview.
type tdPreview struct {
	Tile        string      `json:"tile"`
	Refusal     string      `json:"refusal"`
	Consumers   []tdBinding `json:"consumers"`
	Own         []tdBinding `json:"own"`
	Grants      []tdGrant   `json:"grants"`
	People      int         `json:"people"`
	Names       []string    `json:"names"`
	Partitions  int         `json:"partitions"`
	Deployments []string    `json:"deployments"`
	Jobs        int         `json:"jobs"`
	Sandboxes   int         `json:"sandboxes"`
	BackupKeys  int         `json:"backupKeys"`
	Stores      int         `json:"stores"`
	WipesAt     string      `json:"wipesAt"`
	Warnings    []string    `json:"warnings"`
	Kept        []string    `json:"kept"`
}

// tdRecord is a deleted tile's record as GET /tiles/deleted lists it.
// Times stay strings: one bx can't read is left out, never an error.
type tdRecord struct {
	ID      string `json:"id"`
	Tile    string `json:"tile"`
	State   string `json:"state"`
	At      string `json:"at"`
	By      tdWho  `json:"by"`
	WipesAt string `json:"wipesAt"`
	WipeNow bool   `json:"wipeNow"`
	// Unbound is the record's own; Partitions, BackupKeys and Stores counts.
	Unbound      tdUnbound `json:"unbound"`
	Partitions   int       `json:"partitions"`
	BackupKeys   int       `json:"backupKeys"`
	Error        string    `json:"error"`
	RestoreError string    `json:"restoreError"`
	// Wipe and Archive come with the wipe service (an xbind without it
	// leaves them out).
	Wipe *struct {
		At           string `json:"at"`
		OverdueSince string `json:"overdueSince"`
		State        string `json:"state"`
		Error        string `json:"error"`
		Shred        *struct {
			Viable bool   `json:"viable"`
			Why    string `json:"why"`
		} `json:"shred"`
	} `json:"wipe"`
	Archive *struct {
		Available  bool `json:"available"`
		Partitions int  `json:"partitions"`
		Mine       bool `json:"mine"`
	} `json:"archive"`
}

type tdWho struct {
	User  string `json:"user"`
	Owner bool   `json:"owner"`
}

func (w tdWho) String() string {
	switch {
	case w.User != "":
		return w.User
	case w.Owner:
		return "the root token"
	}
	return "xbind"
}

// wipeAt is when the record's wipe is due.
func (r tdRecord) wipeAt() (time.Time, bool) {
	if r.Wipe != nil {
		if t, ok := tdWhen(r.Wipe.At); ok {
			return t, true
		}
	}
	return tdWhen(r.WipesAt)
}

type tdList struct {
	Deleted    []tdRecord        `json:"deleted"`
	Unreadable map[string]string `json:"unreadable"`
}

// --- words ---

func tdWhen(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.Year() <= 1 {
		return time.Time{}, false
	}
	return t, true
}

func tdDate(t time.Time) string { return t.Local().Format("2006-01-02 15:04 MST") }

// tdDue is when t comes, from now: "in 7 days", "in 5 hours", "due now".
func tdDue(t, now time.Time) string {
	d := t.Sub(now)
	switch {
	case d <= 0:
		return "due now"
	case d < time.Hour:
		return "in " + tdCount(max(1, int(d.Round(time.Minute)/time.Minute)), "minute")
	case d < 48*time.Hour:
		return "in " + tdCount(int(d.Round(time.Hour)/time.Hour), "hour")
	}
	return "in " + tdCount(int(math.Round(d.Hours()/24)), "day")
}

// tdCount is "1 grant", "2 grants".
func tdCount(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// print is the preview as a person reads it before confirming.
func (p *tdPreview) print(w io.Writer, wipeNow bool, now time.Time) {
	fmt.Fprintf(w, "Deleting %s stops it and frees its path at once: a new tile there inherits nothing.\n", p.Tile)
	if len(p.Consumers)+len(p.Own)+len(p.Grants) == 0 {
		fmt.Fprintln(w, "  nothing is bound to it, it binds nothing, and no grant names it")
	} else {
		fmt.Fprintln(w, "  unbound and revoked, both directions (recorded; offered back on a restore):")
		need := func(v tdVerdict) string {
			if v.NeedsAdmin {
				return "  (only a workspace admin may put it back)"
			}
			return ""
		}
		for _, b := range p.Consumers {
			fmt.Fprintf(w, "    bound to it   %s%s\n", b, need(b.tdVerdict))
		}
		for _, b := range p.Own {
			fmt.Fprintf(w, "    its own       %s%s\n", b, need(b.tdVerdict))
		}
		for _, g := range p.Grants {
			fmt.Fprintf(w, "    grant         %s%s\n", g, need(g.tdVerdict))
		}
	}
	var stops []string
	if p.Jobs > 0 {
		stops = append(stops, tdCount(p.Jobs, "job"))
	}
	if p.Sandboxes > 0 {
		stops = append(stops, tdCount(p.Sandboxes, "sandbox")+" left over")
	}
	if len(p.Deployments) > 0 {
		stops = append(stops, "its deployments "+strings.Join(p.Deployments, ", "))
	}
	if len(stops) > 0 {
		fmt.Fprintf(w, "  stops: %s\n", strings.Join(stops, "; "))
	}
	if p.People > 0 {
		line := fmt.Sprintf("  people with an entry for it: %d", p.People)
		if len(p.Names) > 0 {
			line += " (" + strings.Join(p.Names, ", ") + ")"
		}
		fmt.Fprintln(w, line)
	}
	if p.Partitions > 0 {
		fmt.Fprintf(w, "  people's partitions held with it: %d\n", p.Partitions)
	}
	if p.BackupKeys > 0 {
		fmt.Fprintf(w, "  backup keys held with it: %d (no tile at that path lists or restores those backups)\n", p.BackupKeys)
	}
	if p.Stores > 0 {
		fmt.Fprintf(w, "  stores moved aside, nothing destroyed yet: %d\n", p.Stores)
	}
	for _, s := range p.Warnings {
		fmt.Fprintf(w, "  ⚠ %s\n", s)
	}
	switch at, ok := tdWhen(p.WipesAt); {
	case wipeNow:
		fmt.Fprintln(w, "  wipe: at once (--wipe-now): no restore, no recovery archive; its archived backups become unreadable")
	case ok:
		fmt.Fprintf(w, "  wipe: %s (%s); until then bx tile restore puts it back in place\n", tdDate(at), tdDue(at, now))
	}
	if len(p.Kept) > 0 {
		fmt.Fprintln(w, "  kept:")
		for _, k := range p.Kept {
			fmt.Fprintf(w, "    %s\n", k)
		}
	}
}

// print is one record of bx tile deleted.
func (r tdRecord) print(w io.Writer, now time.Time) {
	fmt.Fprintf(w, "%s  %s  %s\n", r.Tile, r.ID, r.State)
	line := "  deleted by " + r.By.String()
	if at, ok := tdWhen(r.At); ok {
		line += " on " + tdDate(at)
	}
	fmt.Fprintln(w, line)
	if at, ok := r.wipeAt(); ok {
		line = fmt.Sprintf("  wipe: %s (%s)", tdDate(at), tdDue(at, now))
		if r.WipeNow {
			line += ", asked at once"
		}
		if r.Wipe != nil {
			if r.Wipe.State != "" {
				line += ", " + r.Wipe.State
			}
			if since, ok := tdWhen(r.Wipe.OverdueSince); ok {
				line += ", overdue since " + tdDate(since)
			}
		}
		fmt.Fprintln(w, line)
	}
	if r.Wipe != nil && r.Wipe.Error != "" {
		fmt.Fprintf(w, "  wipe error: %s\n", r.Wipe.Error)
	}
	if r.Wipe != nil && r.Wipe.Shred != nil && !r.Wipe.Shred.Viable && r.Wipe.Shred.Why != "" {
		fmt.Fprintf(w, "  the wipe can't shred its data here: %s\n", r.Wipe.Shred.Why)
	}
	var held []string
	if n := len(r.Unbound.Bindings) + len(r.Unbound.Grants); n > 0 {
		held = append(held, fmt.Sprintf("%s and %s unbound", tdCount(len(r.Unbound.Bindings), "binding"), tdCount(len(r.Unbound.Grants), "grant")))
	}
	if r.Partitions > 0 {
		held = append(held, fmt.Sprintf("%d people's partitions held", r.Partitions))
	}
	if r.BackupKeys > 0 {
		held = append(held, tdCount(r.BackupKeys, "backup key")+" held")
	}
	if len(held) > 0 {
		fmt.Fprintf(w, "  %s\n", strings.Join(held, "; "))
	}
	if a := r.Archive; a != nil && (a.Available || a.Mine) {
		switch {
		case a.Available:
			fmt.Fprintf(w, "  recovery archive: bx tile archive %s\n", r.ID)
		default:
			fmt.Fprintf(w, "  your partition's archive: bx tile archive %s --mine\n", r.ID)
		}
	}
	if r.Error != "" {
		fmt.Fprintf(w, "  error: %s\n", r.Error)
	}
	if r.RestoreError != "" {
		fmt.Fprintf(w, "  restore refused: %s\n", r.RestoreError)
	}
}
