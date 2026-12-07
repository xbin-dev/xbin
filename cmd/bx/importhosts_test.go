package main

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// covers D295 bx — bx import hosts lists the hosts imports may reach, add
// and remove send the whole list (as the admin console does) and print
// what xbind keeps; a host on the list already, or not on it, sends
// nothing; a person who isn't an admin is told who can (exit 3); an xbind
// without the list says so.
func TestImportHosts(t *testing.T) {
	const (
		who = "GET /api/xbin/whoami"
		get = "GET /api/xbin/workspace-settings"
		put = "PUT /api/xbin/workspace-settings"
	)
	settings := func(imports string) string {
		return `{"baseAutoUpdate":true,"imports":` + imports + `}`
	}
	for _, c := range []struct {
		name  string
		args  []string
		setup func(f *dlFake)
		code  int
		reqs  []string
		out   string
	}{
		{"list", []string{"hosts"}, func(f *dlFake) {
			f.on(who, 200, `{"admin":true}`).on(get, 200, settings(`{"mode":"auto","allowHosts":["git.corp.example","10.0.0.0/8"],"privateHosts":true}`))
		}, 0, []string{who, get},
			"Imports may reach these hosts whatever their addresses, over http and git:// too:\n  git.corp.example\n  10.0.0.0/8\nEvery private host is allowed too (the workspace setting imports.privateHosts).\n"},
		{"an empty list", []string{"hosts"}, func(f *dlFake) {
			f.on(who, 200, `{"admin":true}`).on(get, 200, settings(`{"mode":"auto"}`))
		}, 0, []string{who, get}, "No host is on the list: imports reach public hosts alone, over https or ssh.\n"},
		{"add", []string{"hosts", "add", "Git.Lan.Example"}, func(f *dlFake) {
			f.on(who, 200, `{"admin":true}`).on(get, 200, settings(`{"allowHosts":["10.0.0.0/8"]}`)).
				on(put, 200, settings(`{"allowHosts":["10.0.0.0/8","git.lan.example"]}`))
		}, 0, []string{who, get, put + ` {"imports":{"allowHosts":["10.0.0.0/8","Git.Lan.Example"]}}`},
			"Imports from Git.Lan.Example are allowed.\nImports may reach these hosts whatever their addresses, over http and git:// too:\n  10.0.0.0/8\n  git.lan.example\n"},
		{"add one that is there", []string{"hosts", "add", "git.lan.example."}, func(f *dlFake) {
			f.on(who, 200, `{"admin":true}`).on(get, 200, settings(`{"allowHosts":["git.lan.example"]}`))
		}, 0, []string{who, get}, "Imports from git.lan.example. are allowed already.\nImports may reach these hosts whatever their addresses, over http and git:// too:\n  git.lan.example\n"},
		{"remove", []string{"hosts", "remove", "10.0.0.0/8"}, func(f *dlFake) {
			f.on(who, 200, `{"admin":true}`).on(get, 200, settings(`{"allowHosts":["10.0.0.0/8"]}`)).on(put, 200, settings(`{"mode":"auto"}`))
		}, 0, []string{who, get, put + ` {"imports":{"allowHosts":[]}}`},
			"Imports from 10.0.0.0/8 are no longer allowed.\nNo host is on the list: imports reach public hosts alone, over https or ssh.\n"},
		{"remove one that isn't there", []string{"hosts", "remove", "x.example"}, func(f *dlFake) {
			f.on(who, 200, `{"admin":true}`).on(get, 200, settings(`{"allowHosts":["10.0.0.0/8"]}`))
		}, 0, []string{who, get}, "x.example isn't one of the hosts imports may reach.\nImports may reach these hosts whatever their addresses, over http and git:// too:\n  10.0.0.0/8\n"},
		{"a refused entry", []string{"hosts", "add", "git.lan.example:22"}, func(f *dlFake) {
			f.on(who, 200, `{"admin":true}`).on(get, 200, settings(`{}`)).
				on(put, 400, `{"error":"imports.allowHosts: \"git.lan.example:22\" names a port: name the host alone (git.lan.example); it is allowed on every port"}`)
		}, 1, nil, "names a port"},
		{"not an admin", []string{"hosts"}, func(f *dlFake) {
			f.on(who, 200, `{"admin":false}`)
		}, 3, []string{who}, "Only a workspace admin sees and changes the hosts imports may reach"},
		{"an older xbind", []string{"hosts", "add", "x.example"}, func(f *dlFake) {
			f.on(who, 200, `{"admin":true}`).on(get, 200, settings(`{}`)).
				on(put, 400, `{"error":"need {baseAutoUpdate?, partitionConsent?, credentialResetConfirm?: bool, imports?: {mode?, wait?, every?, privateHosts?: bool}} with at least one key"}`)
		}, 1, nil, "this xbind keeps no list of hosts for imports"},
		{"usage", []string{"hosts", "add"}, func(f *dlFake) {}, 2, []string{}, "name the host to add"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newDLFake()
			c.setup(f)
			srv := httptest.NewServer(f)
			defer srv.Close()
			r := imRunT(t, srv.URL, "", false, "", c.args...)
			got := r.out + r.err
			if r.code != c.code || !strings.Contains(got, c.out) || c.code == 0 && r.out != c.out {
				t.Errorf("exit %d, said %q; want %d, %q", r.code, got, c.code, c.out)
			}
			if reqs := f.take(); c.reqs != nil && !reflect.DeepEqual(append([]string{}, reqs...), c.reqs) {
				t.Errorf("requests %q, want %q", reqs, c.reqs)
			}
		})
	}
}
