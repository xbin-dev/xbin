package main

// bx limits sessions — the limits on open sessions per person (D320,
// docs/bx.md "Tile limits", docs/isolation.md §Sessions per person):
// terminals and agent sessions together, per person in the workspace (a
// default and a person's own), all together, and per person on an org's
// tiles. Lists the scopes the caller governs — each person with sessions
// open now, the limit that applies and where it comes from — or, for
// someone who governs none, their own; sets a scope's limits. Against an
// xbind without session limits every command exits 6.

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

const noSessLimitsMsg = "this xbind has no session limits (no /api/xbin/limits/sessions); upgrade xbind"

// sessCall is one request of bx limits sessions (an older xbind: exit 6).
func sessCall(method, path string, body any) ([]byte, error) {
	b, err := dcCall(method, path, body)
	var e *dcError
	if errors.As(err, &e) && e.code == exitNoDeployments && e.msg == oldXbindMsg {
		e.msg = noSessLimitsMsg
	}
	return b, err
}

// sessLimitJSON mirrors a Limit (GET /limits/sessions).
type sessLimitJSON struct {
	Value  int
	Source string
	Set    bool
	By     string
	At     time.Time
	Open   int
}

type sessPersonJSON struct {
	User, Name string
	Open       int
	Limit      sessLimitJSON
	Workspace  *sessLimitJSON
	Gone       bool
}

type sessScopeJSON struct {
	Scope, Org, Name string
	PerPerson        sessLimitJSON
	Total            *sessLimitJSON
	People           []sessPersonJSON
	CanSet           bool
}

type sessMineJSON struct {
	User  string
	Open  int
	Limit sessLimitJSON
	Total sessLimitJSON
	Orgs  []struct {
		Org, Name string
		Open      int
		Limit     sessLimitJSON
	}
	Tile *struct{ Tile, Org, Refusal, Cap string }
}

type sessViewJSON struct {
	Unreadable string
	Workspace  *sessScopeJSON
	Orgs       []sessScopeJSON
	Mine       sessMineJSON
}

func cmdLimitsSessions(args []string) error {
	cmd := "limits"
	sub := "ls"
	if len(args) > 0 && !isFlag(args[0]) {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "ls":
		a, err := parseLimitsArgs(cmd, args, "--org", "--json")
		if err != nil {
			return err
		}
		if len(a.pos) > 0 {
			return usageError(cmd, "bx limits sessions takes no arguments (mine, per-person, total, person)")
		}
		return sessList(a)
	case "mine":
		a, err := parseLimitsArgs(cmd, args, "--tile", "--json")
		if err != nil {
			return err
		}
		if len(a.pos) > 0 {
			return usageError(cmd, "bx limits sessions mine takes no arguments")
		}
		return sessMine(a)
	case "per-person", "total":
		a, err := parseLimitsArgs(cmd, args, "--org")
		if err != nil {
			return err
		}
		if len(a.pos) != 1 {
			return usageError(cmd, "bx limits sessions %s <n|default>", sub)
		}
		if sub == "total" && a.org != "" {
			return usageError(cmd, "total is the workspace's alone: an org sets per-person")
		}
		v, err := sessArg(cmd, a.pos[0])
		if err != nil {
			return err
		}
		key := map[string]string{"per-person": "perPerson", "total": "total"}[sub]
		body := map[string]any{key: v}
		if a.org != "" {
			body["org"] = a.org
		}
		return sessSet("PUT", "/api/xbin/limits/sessions", body, a.org, sub, v)
	case "person":
		a, err := parseLimitsArgs(cmd, args, "--org")
		if err != nil {
			return err
		}
		if len(a.pos) != 2 {
			return usageError(cmd, "bx limits sessions person <user> <n|default>")
		}
		v, err := sessArg(cmd, a.pos[1])
		if err != nil {
			return err
		}
		body := map[string]any{"limit": v}
		if a.org != "" {
			body["org"] = a.org
		}
		return sessSet("PUT", "/api/xbin/limits/sessions/people/"+url.PathEscape(a.pos[0]), body, a.org, a.pos[0]+"'s own", v)
	}
	return usageError(cmd, "unknown subcommand %q for bx limits sessions (ls|mine|per-person|total|person)", sub)
}

// sessArg reads a value: a whole number, or default/none (null: back to
// the default; an org's: none).
func sessArg(cmd, s string) (any, error) {
	switch strings.ToLower(s) {
	case "default", "none", "reset":
		return nil, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 1024 {
		return nil, usageError(cmd, "%q: a whole number from 1 to 1024, or default", s)
	}
	return n, nil
}

func sessSet(method, path string, body map[string]any, org, what string, v any) error {
	if _, err := sessCall(method, path, body); err != nil {
		return err
	}
	where := "the workspace"
	if org != "" {
		where = "org " + org
	}
	if v == nil {
		fmt.Fprintf(dcOut, "%s: %s limit is back to the default\n", where, what)
		return nil
	}
	fmt.Fprintf(dcOut, "%s: %s limit is %v open sessions (a lower limit ends none: it refuses new ones)\n", where, what, v)
	return nil
}

// sessFrom says where a limit comes from, for a person's row.
func sessFrom(l sessLimitJSON) string {
	switch {
	case l.Value == 0:
		return "none (the workspace's applies)"
	case l.Source == "own":
		return "own (by " + l.By + ")"
	case l.Source == "org":
		return "the org's for each person"
	case l.Set:
		return "the default (by " + l.By + ")"
	}
	return "the default (xbin's)"
}

// sessSetting is a scope's setting on one line.
func sessSetting(l sessLimitJSON) string {
	switch {
	case l.Value == 0:
		return "none"
	case l.Source == "default" && !l.Set:
		return strconv.Itoa(l.Value) + " (xbin's default)"
	}
	return strconv.Itoa(l.Value) + " (set by " + l.By + ")"
}

func sessList(a limitsArgs) error {
	b, err := sessCall("GET", "/api/xbin/limits/sessions", nil)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
		return nil
	}
	var v sessViewJSON
	if err := decodeAnswer(b, &v); err != nil {
		return err
	}
	if v.Unreadable != "" {
		fmt.Fprintln(dcOut, "NOTE: "+v.Unreadable)
	}
	var scopes []sessScopeJSON
	if v.Workspace != nil && a.org == "" {
		scopes = append(scopes, *v.Workspace)
	}
	for _, o := range v.Orgs {
		if a.org == "" || o.Org == a.org {
			scopes = append(scopes, o)
		}
	}
	if len(scopes) == 0 {
		if a.org != "" {
			return &dcError{code: exitUsage, msg: "you don't govern org " + a.org + "'s session limits (its admins and workspace admins do)"}
		}
		printSessMine(v.Mine)
		return nil
	}
	for i, s := range scopes {
		if i > 0 {
			fmt.Fprintln(dcOut)
		}
		set := tabwriter.NewWriter(dcOut, 0, 2, 2, ' ', 0)
		if s.Scope == "workspace" {
			fmt.Fprintln(set, "workspace")
			fmt.Fprintf(set, "  per person\t%s\tmost open now: %d\n", sessSetting(s.PerPerson), s.PerPerson.Open)
			if s.Total != nil {
				fmt.Fprintf(set, "  together\t%s\topen now: %d\n", sessSetting(*s.Total), s.Total.Open)
				if s.PerPerson.Value > s.Total.Value {
					fmt.Fprintf(set, "  \tthe per-person default is above the total: the total holds first\t\n")
				}
			}
		} else {
			head := "org " + s.Org
			if s.Name != "" && s.Name != s.Org {
				head += " (" + s.Name + ")"
			}
			fmt.Fprintln(set, head)
			fmt.Fprintf(set, "  per person on its tiles\t%s\tmost open now: %d\n", sessSetting(s.PerPerson), s.PerPerson.Open)
		}
		if err := set.Flush(); err != nil {
			return err
		}
		if len(s.People) == 0 {
			fmt.Fprintln(dcOut, "  no one has a session open here, or a limit of their own")
			continue
		}
		tw := tabwriter.NewWriter(dcOut, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "  PERSON\tOPEN\tLIMIT\tFROM")
		for _, p := range s.People {
			who := p.User
			switch {
			case who == "":
				who = "(the root token)"
			case p.Gone:
				who += " (account deleted)"
			}
			lim := strconv.Itoa(p.Limit.Value)
			if p.Limit.Value == 0 && p.Workspace != nil {
				lim = strconv.Itoa(p.Workspace.Value)
			}
			fmt.Fprintf(tw, "  %s\t%d\t%s\t%s\n", who, p.Open, lim, sessFrom(p.Limit))
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}
	return nil
}

func sessMine(a limitsArgs) error {
	path := "/api/xbin/limits/sessions/mine"
	if a.tile != "" {
		path += "?tile=" + url.QueryEscape(a.tile)
	}
	b, err := sessCall("GET", path, nil)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
		return nil
	}
	var m sessMineJSON
	if err := decodeAnswer(b, &m); err != nil {
		return err
	}
	printSessMine(m)
	return nil
}

func printSessMine(m sessMineJSON) {
	tw := tabwriter.NewWriter(dcOut, 0, 2, 2, ' ', 0)
	fmt.Fprintf(tw, "you\t%d open\tlimit %d\t%s\n", m.Open, m.Limit.Value, sessFrom(m.Limit))
	fmt.Fprintf(tw, "the workspace\t%d open\tlimit %d\tfor everyone together\n", m.Total.Open, m.Total.Value)
	for _, o := range m.Orgs {
		name := o.Name
		if name == "" {
			name = o.Org
		}
		fmt.Fprintf(tw, "on %s's tiles\t%d open\tlimit %d\t%s\n", name, o.Open, o.Limit.Value, sessFrom(o.Limit))
	}
	_ = tw.Flush()
	if t := m.Tile; t != nil {
		if t.Refusal != "" {
			fmt.Fprintf(dcOut, "a new session on %s would be refused: %s\n", t.Tile, t.Refusal)
		} else {
			fmt.Fprintf(dcOut, "a new session on %s would open\n", t.Tile)
		}
	}
}
