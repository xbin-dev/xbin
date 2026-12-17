package main

// tiledelete_restore.go — bx tile restore <id|tile> [--no-rebind] [--json]
// (D351): the deleted tile back in place (POST /tiles/deleted/{id}/restore),
// then — least manual interaction, preselected — every binding and grant
// the delete undid re-applied as the caller through the ordinary routes,
// POST /bindings (add: one ref appended to its slot) and POST /grants, one
// line each: re-applied, or the server's reason it wasn't. An entry the
// offer says the caller may not re-apply (may: false — only a workspace
// admin may, or no one as things stand; B1) is never sent: it is listed
// with xbind's words, and is no failure.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
)

func cmdTileRestore(args []string) error {
	const cmd = "tile restore"
	a, err := tdParse(cmd, args, nil, []string{"--rebind", "--json"})
	if err != nil {
		return err
	}
	if a.help {
		fmt.Fprint(dcOut, tdHelp[cmd])
		return nil
	}
	id, err := tdOne(cmd, a, "the deleted tile to restore: its record id, or its path")
	if err != nil {
		return err
	}
	if !tdIDRe.MatchString(id) {
		r, err := tdResolve(cmd, id)
		if err != nil {
			return err
		}
		id = r.ID
	}
	b, err := tdCall("restoring deleted tiles", "POST", "/api/xbin/tiles/deleted/"+url.PathEscape(id)+"/restore", nil)
	if err != nil {
		return err
	}
	asJSON := a.flag("--json", false)
	if asJSON {
		printRaw(dcOut, b)
	}
	var ans struct {
		Tile      string    `json:"tile"`
		Lifecycle string    `json:"lifecycle"`
		Offer     tdUnbound `json:"offer"`
	}
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	info := tdInfo(asJSON)
	fmt.Fprintf(info, "restored %s (%s)\n", ans.Tile, firstOf(ans.Lifecycle, "enabled"))
	if !a.flag("--rebind", true) {
		tdOffer(info, ans.Offer)
		return nil
	}
	return tdRebind(info, ans.Offer)
}

// tdOffer lists what a restore offers back (--no-rebind).
func tdOffer(w io.Writer, offer tdUnbound) {
	if len(offer.Bindings)+len(offer.Grants) > 0 {
		fmt.Fprintln(w, "offered back, not applied (--no-rebind): bx bind, bx expose and bx grant re-apply each")
	}
	for _, bd := range offer.Bindings {
		if !bd.held() {
			fmt.Fprintf(w, "  binding %s\n", bd)
		}
	}
	for _, g := range offer.Grants {
		if !g.held() {
			fmt.Fprintf(w, "  grant %s\n", g)
		}
	}
	tdAdminOnly(w, offer)
}

// tdAdminOnly lists what the caller may not put back: the record's admin
// entries, and each binding and grant the offer says they may not re-apply.
func tdAdminOnly(w io.Writer, offer tdUnbound) {
	for _, bd := range offer.Bindings {
		if bd.held() {
			fmt.Fprintf(w, "left unbound: binding %s — %s\n", bd, bd.heldWhy())
		}
	}
	for _, g := range offer.Grants {
		if g.held() {
			fmt.Fprintf(w, "not granted again: grant %s — %s\n", g, g.heldWhy())
		}
	}
	for _, s := range offer.Admin {
		fmt.Fprintf(w, "only a workspace admin puts this back: %s\n", s)
	}
}

// tdRebind re-applies what a restore offers. A row the server refuses is
// said with its words and fails the command (exit 1) once every row was
// tried: the tile itself is back.
func tdRebind(w io.Writer, offer tdUnbound) error {
	failed := 0
	try := func(kind, what, path string, body map[string]any) {
		b, err := tdCall("re-applying "+kind, "POST", path, body)
		if err != nil {
			failed++
			fmt.Fprintf(w, "not re-applied: %s — %s\n", what, err) // the server's words
			return
		}
		fmt.Fprintf(w, "re-applied %s\n", what)
		var ans struct {
			Warning string `json:"warning"` // partitioned tiles (docs/partitions.md)
		}
		if json.Unmarshal(b, &ans) == nil && ans.Warning != "" {
			fmt.Fprintln(dcErr, "⚠ "+ans.Warning)
		}
	}
	tried := 0
	for _, bd := range offer.Bindings {
		if bd.held() {
			continue // (said by tdAdminOnly)
		}
		tried++
		r := bd.route()
		body := map[string]any{"component": bd.Consumer, "slot": bd.Slot, "provider": r.Ref, "add": true}
		for k, v := range map[string]string{"host": r.Host, "zone": r.Zone, "listen": r.Listen} {
			if v != "" {
				body[k] = v
			}
		}
		try("bindings", "binding "+bd.String(), "/api/xbin/bindings", body)
	}
	for _, g := range offer.Grants {
		if g.held() {
			continue
		}
		tried++
		try("grants", "grant "+g.String(), "/api/xbin/grants", map[string]any{"from": g.From, "target": g.Target, "role": g.Role})
	}
	tdAdminOnly(w, offer)
	if failed > 0 {
		return &dcError{code: exitFailed, msg: fmt.Sprintf("the tile is restored, but %d of %d bindings and grants weren't re-applied (above)",
			failed, tried)}
	}
	return nil
}
