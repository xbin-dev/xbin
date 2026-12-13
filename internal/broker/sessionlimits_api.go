package broker

// sessionlimits_api.go — the session limits' routes (D320,
// docs/protocol/orgs.md §Limits), beside the tile limits' (D203):
//
//	GET /limits/sessions                  the scopes the caller governs, and their own
//	GET /limits/sessions/mine[?tile=]     what applies to the caller, and their counts
//	PUT /limits/sessions                  {org?, perPerson?, total?}: a scope's settings
//	PUT /limits/sessions/people/{user}    {org?, limit}: a person's own limit in a scope
//
// Who: a workspace admin governs the workspace's settings and every org's;
// an admin of an org that org's. Every write is a person's own act
// (limitsActor: their session, app or device, the root token, the shell's
// frame, the admin console driven by a workspace admin) — never a tile's
// credentials, never a person's workspace agent (the delegation gate
// refuses these routes; refused here too), never view-as. Reading: any
// person; a tile's own credentials read none (element principals are
// default-deny). Writes are audited (who, what, old → new) and publish a
// `limits` event.

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/sesslimits"
)

const sessLimitsDocs = "/docs/isolation.md"

func (b *Broker) registerSessionLimits(srv *server.Server) {
	srv.RegisterAPI("GET /limits/sessions", b.apiSessLimitsGet)
	srv.RegisterAPI("GET /limits/sessions/mine", b.apiSessLimitsMine)
	srv.RegisterAPI("PUT /limits/sessions", b.apiSessLimitsPut)
	srv.RegisterAPI("PUT /limits/sessions/people/{user}", b.apiSessLimitsPerson)
}

// sessReader is the viewer of a read, or a 403 (answered): a person, never
// a tile's own credentials.
func (b *Broker) sessReader(w http.ResponseWriter, p auth.Principal) (limitsViewer, bool) {
	v := b.limitsViewerOf(p)
	if v.self != "" || !v.p.Owner && v.p.UserID == "" {
		server.WriteError(w, http.StatusForbidden, "the session limits are read by people; a tile's own credentials read none", sessLimitsDocs)
		return v, false
	}
	return v, true
}

// sessActor is the viewer of a write — a person acting themselves — or a
// 403 (answered).
func (b *Broker) sessActor(w http.ResponseWriter, p auth.Principal) (limitsViewer, bool) {
	if p.Agent != "" || p.Via == "delegate" {
		server.WriteError(w, http.StatusForbidden, "session limits are set by the people who govern them, never by their workspace agent", sessLimitsDocs)
		return limitsViewer{}, false
	}
	return b.limitsActor(w, p)
}

// sessGoverns reports whether v sets org's settings ("" the workspace's).
func (b *Broker) sessGoverns(v limitsViewer, org string) bool {
	if !v.person {
		return false
	}
	if v.admin {
		return true
	}
	return org != "" && v.p.Component == "" && v.p.Access.IsAdminOrg(org)
}

// sessView is everything v may see: the scopes v governs (the workspace's
// to a workspace admin with every org's; each org v admins) and v's own.
func (b *Broker) sessView(v limitsViewer, tile string) map[string]any {
	st := b.sessLimits()
	doc := st.Doc()
	c := b.sessCount()
	out := map[string]any{
		"defaults":        map[string]int{"perPerson": sesslimits.DefaultPerPerson, "total": sesslimits.DefaultTotal},
		"bounds":          map[string]int{"min": sesslimits.MinLimit, "max": sesslimits.MaxLimit},
		"canSetWorkspace": b.sessGoverns(v, ""),
		"orgs":            []sessScopeView{},
	}
	if err := st.Unreadable(); err != nil {
		out["unreadable"] = sesslimits.FileRel + " can't be read (" + err.Error() + "): xbin's default limits apply, and nothing is saved until it is fixed or removed by hand"
	}
	if v.admin {
		out["workspace"] = b.sessWorkspaceView(doc, c, b.sessGoverns(v, ""))
	}
	if b.Users != nil {
		var orgs []sessScopeView
		for _, o := range b.Users.Orgs() {
			if !v.admin && (v.p.Access == nil || !v.p.Access.IsAdminOrg(o.ID)) {
				continue
			}
			ref := sesslimits.OrgRef{ID: o.ID, Name: o.Name, Created: o.Created}
			orgs = append(orgs, b.sessOrgView(doc, c, ref, b.sessGoverns(v, o.ID)))
		}
		if orgs != nil {
			out["orgs"] = orgs
		}
	}
	out["mine"] = b.sessMine(doc, c, v.p.UserID, tile)
	return out
}

func (b *Broker) apiSessLimitsGet(w http.ResponseWriter, r *http.Request) {
	v, ok := b.sessReader(w, auth.PrincipalOf(r))
	if !ok {
		return
	}
	server.WriteJSON(w, http.StatusOK, b.sessView(v, ""))
}

func (b *Broker) apiSessLimitsMine(w http.ResponseWriter, r *http.Request) {
	v, ok := b.sessReader(w, auth.PrincipalOf(r))
	if !ok {
		return
	}
	tile := strings.Trim(r.URL.Query().Get("tile"), "/")
	server.WriteJSON(w, http.StatusOK, b.sessMine(b.sessLimits().Doc(), b.sessCount(), v.p.UserID, tile))
}

// sessValue reads one setting of a body: absent (ok false), null (nil:
// back to the default, or none), or a limit within the bounds.
func sessValue(body map[string]json.RawMessage, key string) (val *int, present bool, err error) {
	raw, ok := body[key]
	if !ok {
		return nil, false, nil
	}
	if strings.TrimSpace(string(raw)) == "null" {
		return nil, true, nil
	}
	var n int
	if json.Unmarshal(raw, &n) != nil {
		return nil, true, fmt.Errorf("%s: a whole number from %d to %d, or null", key, sesslimits.MinLimit, sesslimits.MaxLimit)
	}
	if why := sesslimits.ValidLimit(n); why != "" {
		return nil, true, fmt.Errorf("%s: %s (null goes back to the default)", key, why)
	}
	return &n, true, nil
}

// sessScope resolves body's org ("" the workspace) and v's authority over
// it; on a refusal it has answered.
func (b *Broker) sessScope(w http.ResponseWriter, v limitsViewer, body map[string]json.RawMessage) (sesslimits.OrgRef, bool) {
	var id string
	if raw, ok := body["org"]; ok && strings.TrimSpace(string(raw)) != "null" {
		if json.Unmarshal(raw, &id) != nil {
			server.WriteError(w, http.StatusBadRequest, "org: an org's id", sessLimitsDocs)
			return sesslimits.OrgRef{}, false
		}
	}
	id = strings.TrimSpace(id)
	if id == "" {
		if !b.sessGoverns(v, "") {
			server.WriteError(w, http.StatusForbidden, "the workspace's session limits are set by a workspace admin", sessLimitsDocs)
			return sesslimits.OrgRef{}, false
		}
		return sesslimits.OrgRef{}, true
	}
	o := b.sessOrg(id)
	switch {
	case o.ID == "" && !v.admin && (v.p.Access == nil || !v.p.Access.IsAdminOrg(id)):
		server.WriteError(w, http.StatusForbidden, "an org's session limits are set by its admins or a workspace admin", sessLimitsDocs)
		return o, false
	case o.ID == "":
		server.WriteError(w, http.StatusNotFound, "no such org: "+id, sessLimitsDocs)
		return o, false
	case !b.sessGoverns(v, o.ID):
		server.WriteError(w, http.StatusForbidden, o.Label()+"'s session limits are set by its admins or a workspace admin", sessLimitsDocs)
		return o, false
	}
	return o, true
}

// sessScopeName names a scope in the audit log.
func sessScopeName(o sesslimits.OrgRef) string {
	if o.ID == "" {
		return "workspace"
	}
	return "org:" + o.ID
}

// settingWas / personWas are a setting's value for the audit log: its
// number, or what applies without one.
func settingWas(s *sesslimits.Setting, unset string) any {
	if s == nil {
		return unset
	}
	return s.Value
}

func personWas(p *sesslimits.Person, unset string) any {
	if p == nil {
		return unset
	}
	return p.Value
}

// PUT /limits/sessions {org?, perPerson?: n|null, total?: n|null}.
func (b *Broker) apiSessLimitsPut(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	v, ok := b.sessActor(w, p)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var body map[string]json.RawMessage
	if err := server.DecodeJSON(r, &body); err != nil || body == nil {
		server.WriteError(w, http.StatusBadRequest, "need {org?, perPerson?: n|null, total?: n|null}", sessLimitsDocs)
		return
	}
	o, ok := b.sessScope(w, v, body)
	if !ok {
		return
	}
	per, hasPer, err := sessValue(body, "perPerson")
	if err == nil && !hasPer && body["total"] == nil {
		err = fmt.Errorf("name perPerson or total (null goes back to the default)")
	}
	tot, hasTot, terr := sessValue(body, "total")
	switch {
	case err != nil:
	case terr != nil:
		err = terr
	case hasTot && o.ID != "":
		err = fmt.Errorf("total is the workspace's alone: an org sets a limit for each person on its tiles (perPerson)")
	}
	if err != nil {
		server.WriteError(w, http.StatusBadRequest, err.Error(), sessLimitsDocs)
		return
	}
	by, at := v.p.From(), time.Now().UTC().Truncate(time.Second)
	set := func(n *int) *sesslimits.Setting {
		if n == nil {
			return nil
		}
		return &sesslimits.Setting{Value: *n, By: by, At: at}
	}
	var audits [][]any
	unset := map[bool]string{true: "default", false: "none"}[o.ID == ""]
	_, err = b.sessLimits().Update(func(f *sesslimits.File) error {
		b.sessSweep(f)
		var slot **sesslimits.Setting
		if o.ID == "" {
			slot = &f.Workspace.PerPerson
		} else {
			slot = &f.OrgFor(o).PerPerson
		}
		change := func(name string, slot **sesslimits.Setting, n *int, unset string) {
			if old, nw := settingWas(*slot, unset), settingWas(set(n), unset); old != nw {
				audits = append(audits, []any{"setting", name, "old", old, "new", nw})
			}
			*slot = set(n)
		}
		if hasPer {
			change("perPerson", slot, per, unset)
		}
		if hasTot {
			change("total", &f.Workspace.Total, tot, "default")
		}
		return nil
	})
	if err != nil {
		server.WriteError(w, http.StatusInternalServerError, err.Error(), sessLimitsDocs)
		return
	}
	for _, a := range audits {
		slog.Info("audit", append([]any{"who", by, "method", "PUT", "path", "/limits/sessions", "status", http.StatusOK, "scope", sessScopeName(o)}, a...)...)
	}
	b.publishLimits("")
	server.WriteJSON(w, http.StatusOK, b.sessView(v, ""))
}

// PUT /limits/sessions/people/{user} {org?, limit: n|null}.
func (b *Broker) apiSessLimitsPerson(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	v, ok := b.sessActor(w, p)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var body map[string]json.RawMessage
	if err := server.DecodeJSON(r, &body); err != nil || body == nil {
		server.WriteError(w, http.StatusBadRequest, "need {org?, limit: n|null}", sessLimitsDocs)
		return
	}
	o, ok := b.sessScope(w, v, body)
	if !ok {
		return
	}
	n, has, err := sessValue(body, "limit")
	if err == nil && !has {
		err = fmt.Errorf("need limit: a whole number from %d to %d, or null for the default", sesslimits.MinLimit, sesslimits.MaxLimit)
	}
	if err != nil {
		server.WriteError(w, http.StatusBadRequest, err.Error(), sessLimitsDocs)
		return
	}
	a := b.sessAccount(r.PathValue("user"))
	if a.ID == "" {
		server.WriteError(w, http.StatusNotFound, "no such account: "+r.PathValue("user")+
			" (the root token is no account: the limit for each person applies to it)", sessLimitsDocs)
		return
	}
	by := v.p.From()
	unset := map[bool]string{true: "default", false: "the org's"}[o.ID == ""]
	var old any
	_, err = b.sessLimits().Update(func(f *sesslimits.File) error {
		b.sessSweep(f)
		people := &f.Workspace.People
		if o.ID != "" {
			people = &f.OrgFor(o).People
		}
		old = personWas((*people)[a.ID], unset)
		if n == nil {
			delete(*people, a.ID)
			return nil
		}
		if *people == nil {
			*people = map[string]*sesslimits.Person{}
		}
		(*people)[a.ID] = &sesslimits.Person{Value: *n, By: by, At: time.Now().UTC().Truncate(time.Second), Created: a.Created}
		return nil
	})
	if err != nil {
		server.WriteError(w, http.StatusInternalServerError, err.Error(), sessLimitsDocs)
		return
	}
	var nv any = unset
	if n != nil {
		nv = *n
	}
	if old != nv {
		slog.Info("audit", "who", by, "method", "PUT", "path", "/limits/sessions/people/"+a.ID, "status", http.StatusOK,
			"scope", sessScopeName(o), "user", a.ID, "old", old, "new", nv)
	}
	b.publishLimits("")
	server.WriteJSON(w, http.StatusOK, b.sessView(v, ""))
}
