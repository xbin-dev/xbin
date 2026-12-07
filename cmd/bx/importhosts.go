package main

// importhosts.go — bx import hosts (D295): the hosts imports may reach
// whatever their addresses, and over http or git:// too — the workspace
// setting imports.allowHosts, a workspace admin's. It lists them, adds one
// or removes one (a PUT of the whole list, as the admin console sends it),
// and prints the list after.

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const importHostsUsage = `  bx import hosts                       the hosts imports may reach whatever their
                                        addresses, over http and git:// too (admins)
  bx import hosts add|remove <host>     allow imports from a host (a name, *.name for
                                        the names under it, an address or a range like
                                        10.0.0.0/8), or stop allowing it
`

// imHosts is the setting as the workspace settings answer it.
type imHosts struct {
	AllowHosts   []string `json:"allowHosts"`
	PrivateHosts bool     `json:"privateHosts"`
}

const imHostsOld = "this xbind keeps no list of hosts for imports; upgrade xbind (imports.privateHosts allows every private host)"

// importHosts is bx import hosts [add|remove <host>].
func importHosts(a imArgs) error {
	op, host := "", ""
	switch {
	case len(a.pos) == 0:
	case len(a.pos) == 2 && (a.pos[0] == "add" || a.pos[0] == "remove"):
		op, host = a.pos[0], strings.TrimSpace(a.pos[1])
	case len(a.pos) == 1 && (a.pos[0] == "add" || a.pos[0] == "remove"):
		return usageError(a.cmd(), "name the host to %s", a.pos[0])
	default:
		return usageError(a.cmd(), "after hosts: add <host>, remove <host>, or nothing")
	}
	var who struct {
		Admin bool `json:"admin"`
	}
	b, err := dcCall("GET", "/api/xbin/whoami", nil)
	if err != nil {
		return err
	}
	if err := decodeAnswer(b, &who); err != nil {
		return err
	}
	if !who.Admin {
		return &dcError{code: exitRefused, msg: "Only a workspace admin sees and changes the hosts imports may reach (the workspace setting imports.allowHosts): ask one to allow the host."}
	}
	cur, raw, err := imHostsGet()
	if err != nil {
		return err
	}
	info := a.info()
	switch op {
	case "add":
		if imHostsHas(cur.AllowHosts, host) {
			fmt.Fprintf(info, "Imports from %s are allowed already.\n", host)
			break
		}
		if cur, raw, err = imHostsPut(append(cur.AllowHosts, host)); err != nil {
			return err
		}
		fmt.Fprintf(info, "Imports from %s are allowed.\n", host)
	case "remove":
		if !imHostsHas(cur.AllowHosts, host) {
			fmt.Fprintf(info, "%s isn't one of the hosts imports may reach.\n", host)
			break
		}
		var keep []string
		for _, h := range cur.AllowHosts {
			if imHostKey(h) != imHostKey(host) {
				keep = append(keep, h)
			}
		}
		if cur, raw, err = imHostsPut(keep); err != nil {
			return err
		}
		fmt.Fprintf(info, "Imports from %s are no longer allowed.\n", host)
	}
	if a.json {
		printRaw(dcOut, raw)
	}
	imHostsPrint(info, cur)
	return nil
}

// imHostsGet reads the setting: the list (the admins' to read) and
// whether every private host is allowed.
func imHostsGet() (imHosts, []byte, error) {
	b, err := dcCall("GET", "/api/xbin/workspace-settings", nil)
	if err != nil {
		return imHosts{}, nil, err
	}
	return imHostsOf(b)
}

// imHostsPut writes the whole list ([] clears it) and reads what xbind
// keeps: each host in its one form.
func imHostsPut(list []string) (imHosts, []byte, error) {
	if list == nil {
		list = []string{}
	}
	b, err := dcCall("PUT", "/api/xbin/workspace-settings", map[string]any{"imports": map[string]any{"allowHosts": list}})
	if e, ok := err.(*dcError); ok && strings.HasPrefix(e.msg, "need {") && !strings.Contains(e.msg, "allowHosts") {
		return imHosts{}, nil, &dcError{code: exitFailed, msg: imHostsOld}
	}
	if err != nil {
		return imHosts{}, nil, err
	}
	return imHostsOf(b)
}

func imHostsOf(b []byte) (imHosts, []byte, error) {
	var v struct {
		Imports json.RawMessage `json:"imports"`
	}
	if err := decodeAnswer(b, &v); err != nil {
		return imHosts{}, nil, err
	}
	var h imHosts
	if len(v.Imports) > 0 {
		if err := decodeAnswer(v.Imports, &h); err != nil {
			return imHosts{}, nil, err
		}
	}
	out, _ := json.Marshal(map[string]any{"allowHosts": append([]string{}, h.AllowHosts...), "privateHosts": h.PrivateHosts})
	return h, out, nil
}

// imHostKey is a host as typed, compared with the list's entries: xbind
// keeps each lower case, without a trailing dot or brackets.
func imHostKey(h string) string {
	return strings.TrimSuffix(strings.ToLower(strings.Trim(strings.TrimSpace(h), "[]")), ".")
}

func imHostsHas(list []string, host string) bool {
	for _, h := range list {
		if imHostKey(h) == imHostKey(host) {
			return true
		}
	}
	return false
}

func imHostsPrint(w io.Writer, h imHosts) {
	if len(h.AllowHosts) == 0 {
		fmt.Fprintln(w, "No host is on the list: imports reach public hosts alone, over https or ssh.")
	} else {
		fmt.Fprintln(w, "Imports may reach these hosts whatever their addresses, over http and git:// too:")
		for _, e := range h.AllowHosts {
			fmt.Fprintln(w, "  "+e)
		}
	}
	if h.PrivateHosts {
		fmt.Fprintln(w, "Every private host is allowed too (the workspace setting imports.privateHosts).")
	}
}
