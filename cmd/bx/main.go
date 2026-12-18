// bx — the xbin workspace CLI, available in every terminal session and inside
// component sandboxes. A thin client of xbind's API plus local scaffolding: it
// talks HTTP via XBIN_URL (terminals / the owner plane) or, inside a component,
// over the XBIN_GATEWAY unix socket (works with no net egress, RBAC-gated by
// XBIN_TOKEN). Builder reference: /docs/bx.md.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "ls":
		err = cmdLs()
	case "system":
		err = cmdSystem(os.Args[2:])
	case "new":
		err = cmdNew(os.Args[2:])
	case "tile":
		err = cmdTile(os.Args[2:])
	case "template":
		err = cmdTemplate(os.Args[2:])
	case "builtin":
		err = cmdBuiltin(os.Args[2:])
	case "user":
		err = cmdUser(os.Args[2:])
	case "org":
		err = cmdOrg(os.Args[2:])
	case "owner":
		err = cmdOwner(os.Args[2:])
	case "permset":
		err = cmdPermset(os.Args[2:])
	case "access":
		err = cmdAccess(os.Args[2:])
	case "defaults":
		err = cmdDefaults(os.Args[2:])
	case "netset":
		err = cmdNetset(os.Args[2:])
	case "code":
		err = cmdCode(os.Args[2:])
	case "logs":
		err = cmdLogs(os.Args[2:])
	case "doctor":
		err = cmdDoctor()
	case "api":
		err = cmdAPI(os.Args[2:])
	case "grant":
		err = cmdGrant(os.Args[2:])
	case "grants":
		err = cmdGrants()
	case "bind":
		err = cmdBindAny(os.Args[2:]) // --personal: personalbind.go
	case "expose":
		err = cmdExpose(os.Args[2:])
	case "unexpose":
		err = cmdUnexpose(os.Args[2:])
	case "ingress":
		err = cmdIngress(os.Args[2:])
	case "iface", "ifaces":
		err = cmdIface()
	case "vault":
		err = cmdVault(os.Args[2:])
	case "cron":
		err = cmdCron(os.Args[2:])
	case "status":
		err = cmdStatus(os.Args[2:])
	case "enable":
		err = cmdLifecycle(os.Args[2:], "enabled")
	case "disable":
		err = cmdLifecycle(os.Args[2:], "disabled")
	case "hide":
		err = cmdLifecycle(os.Args[2:], "hidden")
	case "unhide":
		err = cmdLifecycle(os.Args[2:], "enabled")
	case "offload":
		err = cmdOffload(os.Args[2:])
	case "backup":
		err = cmdBackup(os.Args[2:])
	case "backups":
		err = cmdBackups(os.Args[2:])
	case "restore":
		err = cmdRestore(os.Args[2:])
	case "backup-schedule":
		err = cmdBackupSchedule(os.Args[2:])
	default:
		err = cmdExtra(os.Args[1], os.Args[2:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "bx:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `bx — xbin workspace CLI (docs: /docs/bx.md)

  bx ls                                 list components
  bx system [<name>]                    xbin's system components: state, version,
                                        access, connections (docs/sealed.md)
  bx status [<component>] [--all]        one tile's runtime metrics (defaults
                                        to this terminal's tile); --all = global
  bx new <path> [--runtime go|node|python] [--expose]
                                        scaffold a component
  bx tile ls | import <name> [as <path>]
                                        list/install builtin tiles
  bx template ls | new <source> [as <path>] [--no-partition]
                                        list/instantiate template components
  bx builtin updates | update <id> [--replace|--merge|--safe|--pr]
                                        update copied builtins (scaffold, tiles)
  bx logs [-f] <component>              show backend logs
  bx code prs [<component>|--from] [--all|--state=S]
                                        change proposals: a tile's inbox
                                        (default: this terminal's), or yours
  bx code pr <target> --title <t> [-m <msg>] <patch.mbox>…
                                        propose changes to a tile you can read
  bx code pr show|fetch|comment|close <n> [<component>] [flags]
                                        review · apply (fetch | git am) · decide
  bx api <component> [API-<part>.md]    roles + API.md of a component (or a
                                        part its API.md names)
  bx grants                             grant table + pending requests
  bx grant <caller> <target>:<role>     approve/add a grant
  bx grant --revoke <caller> <target>:<role>
  bx org ls|add|set|rm <id> [flags]     organizations (docs/auth.md, D24-D28)
  bx org member <org> [<user> --level L [--create] [--admin] [--detach] | rm <user>]
  bx org sso-groups <org> [--add g[:level[:create]] | --rm g]   IdP-group rules (D53)
  bx user signout <id> [--devices]      end every session + token (--devices: app devices too)
  bx org set <id> [--sets +s|-s] [--net +n|-n] [--allow +t|-t]   delegation + network (ws-admin)
  bx netset ls|set <name> [--rules a,b|--add r|--rm r]|rm <name>   org network sets (D54)
  bx org policy [<org>] [--set '<json>'] policy-ceiling rows (workspace/org)
  bx owner <tile> [--transfer user:U|org:O|workspace]  tile ownership
  bx permset ls|set|rm <name> [--allow a,b] [--term-net]  permission sets
  bx defaults [set --tile-creation any|org-only --org o[:level[:create]] …]
                                        new-account defaults + creation policy
  bx access <tile> [set|rm user:…|org:…] per-tile access entries (owner/admin)
  bx iface                              interface requests, providers, bindings
  bx bind <component> <slot>=<provider> wire an interface to a provider (net:
                                        internet|host|org|none|lan:<cidr>|
                                        internet:<spec>|<provider tile>)
  bx bind <component> <slot>+=<p[#i]> | <slot>-=<p[#i]>
                                        add/remove on a multi slot (# = instance)
  bx bind --unset <component> <slot>   (--personal [--unset] <tile> <slot>=<your tile>: your partition only)
  bx expose <tile> <slot>=<source> [--host H|--zone '*.Z'|--listen :P] [--add]
                                        publish an exposed endpoint (--add: one more route)
  bx unexpose <tile> <slot> [--host H|--zone '*.Z'|--listen :P]  a route, or all
  bx ingress [routes]                   published endpoints + live routing
  bx enable|disable <component>         component lifecycle (plans/lifecycle.md)
  bx hide|unhide <component>            hidden = disabled (D42); the shell lists neither (D351)
  bx offload <component> [--full]       archive + free local bytes
  bx backup <component>                 back up now to the bound archiver
  bx backup keys status|export|import <file>
                                        sealed backups' keys: export for disaster recovery
  bx backup erase <tile> --data|--all   crypto-erase a tile's backups (every archive)
  bx backups <component>                list archived versions
  bx restore <component> [--version v] [--file path] [--confirm <date>]
                                        restore a version, or one file to stdout
  bx backups|restore <tile> --partition [--user <id>] …
                                        a person's partition's backups (docs/partitions.md)
  bx backup-schedule [<component> --every 24h|--cron "expr" [--keep N] | --rm]   scheduled backups
  bx vault status|unseal|seal|rekey     encryption-at-rest barrier
  bx vault ls|get|set|rm <component> [key] [value]
  bx homes status                       where each person's home is kept:
                                        encrypted, or not yet and why (admin)
  bx homes migrate [--drop] <user>      move an unencrypted home into its
                                        encrypted volume now; --drop: remove
                                        an unfinished move's copy (admin)
  bx agent run|send|permit|attach|ls|stop
                                        drive a coding agent in a tile's sandbox
  bx cron ls                            scheduled jobs
  bx doctor | bx fix assets <tile> [--write]   workspace problems | absolute /c/ URLs → relative
`+tileDeleteUsage+nativeUsage+previewUsage+chromeUsage+policiesUsage+partitionUsage+settingsUsage+harnessUsage+deployUsage+buildUsage+limitsUsage+tileNamesUsage+appUsage+llmUsage+importUsage+iconUsage)
	os.Exit(2)
}

// --- xbind API plumbing ---

func api(method, path string, body any) (*http.Response, error) {
	base, client := transport()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, base+path, rd)
	if err != nil {
		return nil, err
	}
	if tok := ownerToken(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return client.Do(req)
}

// ownerToken resolves the bearer token bx sends. Inside a terminal or component
// sandbox, xbind injects XBIN_TOKEN (the scoped identity). On the HOST — a plain
// root/operator shell where nothing is injected — fall back to reading the
// workspace's owner token (.xbin/token) so `sudo -u xbin bx …` / `sudo bx …`
// just work. Never read a file inside a sandbox (XBIN_GATEWAY set): there the
// injected token IS the identity, and the host workspace isn't even in view.
func ownerToken() string {
	if t := os.Getenv("XBIN_TOKEN"); t != "" {
		return t
	}
	if os.Getenv("XBIN_GATEWAY") != "" {
		return "" // inside a component sandbox — no host token to borrow
	}
	var paths []string
	if ws := workspaceRoot(); ws != "" { // XBIN_WORKSPACE, or walk up from cwd
		paths = append(paths, filepath.Join(ws, ".xbin", "token"))
	}
	paths = append(paths, "/opt/xbin/workspace/.xbin/token") // the reference deployment
	for _, p := range paths {
		if b, err := os.ReadFile(p); err == nil {
			if t := strings.TrimSpace(string(b)); t != "" {
				return t
			}
		}
	}
	return ""
}

// transport picks how bx reaches xbind:
//   - XBIN_URL set (a terminal / the owner plane) → plain HTTP to that URL.
//   - else XBIN_GATEWAY set (running inside a component sandbox) → the gateway
//     unix socket. This is a component's *only* door to xbind and does not
//     depend on any net egress — an unbound `net` interface (no internet) still
//     leaves `bx api …` working, gated by the element's instance token (RBAC,
//     default-deny). This is the dedicated per-component API tap.
//   - else → the local default (host).
//
// sealTimeout bounds `bx vault seal`'s call: the seal ends the sessions on
// encrypted homes and their servers — every account at once, a minute and
// a half at the most — after it sealed the barrier (a var: tests shorten it).
var sealTimeout = 5 * time.Minute

// apiTimeout bounds one API call; a command whose call renders something
// (bx preview) raises it first.
var apiTimeout = 30 * time.Second

func transport() (string, *http.Client) {
	if base := os.Getenv("XBIN_URL"); base != "" {
		return base, &http.Client{Timeout: apiTimeout}
	}
	if gw := os.Getenv("XBIN_GATEWAY"); gw != "" {
		return "http://xbin", &http.Client{
			Timeout: apiTimeout,
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, "unix", gw)
				},
			},
		}
	}
	return "http://127.0.0.1:8642", &http.Client{Timeout: apiTimeout}
}

func apiJSON(method, path string, body, out any) error {
	resp, err := api(method, path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		// In a tile terminal XBIN_TOKEN is scoped to that tile
		// (plans/terminal-tokens.md) — say so on permission errors instead of
		// letting "admin only" read like a bug.
		hint := ""
		if c := os.Getenv("XBIN_COMPONENT"); resp.StatusCode == http.StatusForbidden && c != "" {
			hint = fmt.Sprintf(" — this terminal is scoped to %s; admin/cross-tile ops need the admin tile or bx from the host", c)
		} else if resp.StatusCode == http.StatusUnauthorized && os.Getenv("XBIN_COMPONENT") == "" && ownerToken() == "" {
			hint = " — no owner token found; run bx as root or the xbin user so it can read <workspace>/.xbin/token (set XBIN_WORKSPACE if it isn't /opt/xbin/workspace), or export XBIN_TOKEN"
		}
		var e struct{ Error string }
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return fmt.Errorf("%s (%s)%s", e.Error, resp.Status, apiHint(resp.StatusCode, e.Error, hint))
		}
		return fmt.Errorf("%s: %s%s", resp.Status, strings.TrimSpace(string(b)), hint)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

func workspaceRoot() string {
	if ws := os.Getenv("XBIN_WORKSPACE"); ws != "" {
		return ws
	}
	// Walk up from cwd looking for xbin.json.
	dir, _ := os.Getwd()
	for d := dir; d != "/"; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "xbin.json")); err == nil {
			if _, err := os.Stat(filepath.Join(d, ".xbin")); err == nil {
				return d
			}
		}
	}
	return ""
}

type compInfo struct {
	Path        string            `json:"path"`
	Scope       string            `json:"scope"`
	Runtime     string            `json:"runtime"`
	HasIndex    bool              `json:"hasIndex"`
	Roles       map[string]string `json:"roles"`
	Deps        []string          `json:"deps"`
	ManifestErr string            `json:"manifestError"`
	Import      *importBrief      `json:"import"` // an imported tile's source and version (import.go)
}

func components() ([]compInfo, error) {
	var out []compInfo
	err := apiJSON("GET", "/api/xbin/components", nil, &out)
	return out, err
}

// --- commands ---

func cmdLs() error {
	comps, err := components()
	if err != nil {
		return err
	}
	for _, c := range comps {
		rt := c.Runtime
		if rt == "" {
			rt = "static"
		}
		flags := ""
		if len(c.Roles) > 0 {
			var rs []string
			for r := range c.Roles {
				rs = append(rs, r)
			}
			sort.Strings(rs)
			flags = " exposes:" + strings.Join(rs, ",")
		}
		if c.ManifestErr != "" {
			flags += " MANIFEST-ERROR"
		}
		flags += c.Import.words() // "" for a tile that isn't imported
		fmt.Printf("%-40s %-8s%s\n", c.Path, rt, flags)
	}
	return nil
}

func cmdAPI(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: bx api <component> [API-<part>.md]")
	}
	if len(args) > 1 {
		return cmdAPIPart(args[0], args[1])
	}
	var out struct {
		Component compInfo `json:"component"`
		APIDoc    string   `json:"apiDoc"`
	}
	if err := apiJSON("GET", "/api/xbin/components/"+args[0], nil, &out); err != nil {
		return err
	}
	c := out.Component
	fmt.Printf("component: %s   runtime: %s   scope: %s\n", c.Path, orStatic(c.Runtime), orDash(c.Scope))
	if len(c.Roles) > 0 {
		fmt.Println("\nroles:")
		var rs []string
		for r := range c.Roles {
			rs = append(rs, r)
		}
		sort.Strings(rs)
		for _, r := range rs {
			fmt.Printf("  %-8s %s\n", r, c.Roles[r])
		}
	}
	if out.APIDoc != "" {
		fmt.Println("\n" + strings.TrimSpace(out.APIDoc))
	} else if len(c.Roles) > 0 {
		fmt.Println("\n(no API.md — the author should add one; see /docs/elements.md)")
	}
	return nil
}

// cmdIface lists interface requests, providers, and current bindings.
func cmdIface() error {
	var out struct {
		Bindings   map[string]map[string]any    `json:"bindings"` // ref string, or []refs (multi)
		Instances  map[string]map[string]string `json:"instances"`
		Components []struct {
			Component  string                    `json:"component"`
			Interfaces map[string]map[string]any `json:"interfaces"`
			Provides   map[string]map[string]any `json:"provides"`
		} `json:"components"`
		Pending []struct { // unbound slots; default:"org" = satisfied by the org network (D54)
			Component string `json:"component"`
			Slot      string `json:"slot"`
			Default   string `json:"default"`
		} `json:"pending"`
		Inert map[string]map[string]string `json:"inert"` // stored net bindings resolving to no egress
	}
	if err := apiJSON("GET", "/api/xbin/bindings", nil, &out); err != nil {
		return err
	}
	fmt.Println("providers:")
	for _, c := range out.Components {
		for slot, def := range c.Provides {
			extra := ""
			if inst, _ := def["instances"].(bool); inst {
				ids := make([]string, 0, len(out.Instances[c.Component]))
				for id := range out.Instances[c.Component] {
					ids = append(ids, c.Component+"#"+id)
				}
				sort.Strings(ids)
				extra = " instances: " + strings.Join(ids, ", ")
				if len(ids) == 0 {
					extra = " (no instances registered yet)"
				}
			}
			fmt.Printf("  %-30s provides %s (%v)%s\n", c.Component, slot, def["kind"], extra)
		}
	}
	defaults := map[string]string{}
	for _, p := range out.Pending {
		if p.Default != "" {
			defaults[p.Component+"\x00"+p.Slot] = p.Default
		}
	}
	fmt.Println("requests → binding:")
	for _, c := range out.Components {
		for slot := range c.Interfaces {
			bound := bindingRefs(out.Bindings[c.Component][slot])
			display := strings.Join(bound, ", ")
			if display == "" {
				display = "(unbound — no capability)"
				if d := defaults[c.Component+"\x00"+slot]; d != "" {
					display = d + " (default — the owning org's network sets)"
				}
			} else if display == "org" {
				display = "org (the owning org's network sets)"
			}
			if reason := out.Inert[c.Component][slot]; reason != "" {
				display += "  ⚠ inert: " + reason
			}
			fmt.Printf("  %-30s %s → %s\n", c.Component, slot, display)
		}
	}
	return nil
}

// bindingRefs normalizes a binding value from the API — a plain ref string,
// a {ref,…} object carrying ingress route config, or an array of either —
// into a ref list.
func bindingRefs(v any) []string {
	switch t := v.(type) {
	case string:
		if t == "" {
			return nil
		}
		return []string{t}
	case map[string]any:
		if s, ok := t["ref"].(string); ok && s != "" {
			return []string{s}
		}
		return nil
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			out = append(out, bindingRefs(e)...)
		}
		return out
	}
	return nil
}

// cmdBind wires a component's interface slots to providers:
//
//	bx bind <component> <slot>=<provider> [<slot>=<provider> …]
//	bx bind --unset <component> <slot>
//
// cmdBackupSchedule manages scheduled backups (plans/lifecycle.md LC-5):
//
//	bx backup-schedule                                       list schedules
//	bx backup-schedule <comp> --every 24h [--keep N]         schedule (interval)
//	bx backup-schedule <comp> --cron "0 3 * * *" [--keep N]  schedule (cron)
//	bx backup-schedule <comp> --rm                           remove a schedule
func cmdBackupSchedule(args []string) error {
	if len(args) == 0 {
		var out struct {
			Schedules []struct {
				Component string `json:"component"`
				Schedule  string `json:"schedule"`
				Retention int    `json:"retention"`
			} `json:"schedules"`
		}
		if err := apiJSON("GET", "/api/xbin/backup-schedule", nil, &out); err != nil {
			return err
		}
		if len(out.Schedules) == 0 {
			fmt.Println("no backup schedules")
			return nil
		}
		for _, s := range out.Schedules {
			keep := "keep all"
			if s.Retention > 0 {
				keep = fmt.Sprintf("keep %d", s.Retention)
			}
			fmt.Printf("%-32s %-16s %s\n", s.Component, s.Schedule, keep)
		}
		return nil
	}
	var comp, schedule string
	keep := 0
	rm := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--rm":
			rm = true
		case "--cron":
			i++
			if i < len(args) {
				schedule = args[i]
			}
		case "--every":
			i++
			if i < len(args) {
				schedule = "@every " + args[i]
			}
		case "--keep":
			i++
			if i < len(args) {
				fmt.Sscanf(args[i], "%d", &keep)
			}
		default:
			if isFlag(args[i]) {
				if err := unknownFlag("backup-schedule", args[i], true); err != nil {
					return err
				}
				continue
			}
			comp = args[i]
		}
	}
	if comp == "" {
		return fmt.Errorf("usage: bx backup-schedule <component> [--every 24h | --cron \"expr\"] [--keep N] | --rm")
	}
	if rm {
		if err := apiJSON("DELETE", "/api/xbin/backup-schedule?component="+queryPath(comp), nil, nil); err != nil {
			return err
		}
		fmt.Printf("unscheduled %s\n", comp)
		return nil
	}
	if schedule == "" {
		return fmt.Errorf("need --every <dur> or --cron \"<expr>\"")
	}
	if err := apiJSON("POST", "/api/xbin/backup-schedule", map[string]any{"component": comp, "schedule": schedule, "retention": keep}, nil); err != nil {
		return err
	}
	fmt.Printf("scheduled %s (%s)\n", comp, schedule)
	return nil
}

// cmdOffload archives a component and frees local bytes (plans/lifecycle.md):
//
//	bx offload <component> [--full]   (--full also removes source + term-env)
func cmdOffload(args []string) error {
	full := false
	var comp string
	for _, a := range args {
		if a == "--full" {
			full = true
		} else {
			comp = a
		}
	}
	if comp == "" {
		return fmt.Errorf("usage: bx offload <component> [--full]")
	}
	state := "offloaded"
	if full {
		state = "offloaded-full"
	}
	if err := apiJSON("POST", "/api/xbin/lifecycle", map[string]string{"component": comp, "state": state}, nil); err != nil {
		return err
	}
	fmt.Printf("%s %s\n", comp, state)
	return nil
}

func cmdBackup(args []string) error {
	if len(args) >= 2 && args[0] == "keys" {
		return cmdBackupKeys(args[1:]) // sealed backups' keys (backupkeys.go)
	}
	if len(args) >= 2 && args[0] == "erase" {
		return cmdBackupErase(args[1:])
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: bx backup <component>")
	}
	var out struct {
		Version    string
		Partitions *partitionBackupsAnswer `json:"partitions"` // partitionbackup.go
	}
	if err := apiJSON("POST", "/api/xbin/backup", map[string]string{"component": args[0]}, &out); err != nil {
		return err
	}
	fmt.Printf("backed up %s → version %s\n", args[0], out.Version)
	return out.Partitions.report(args[0])
}

func cmdBackups(args []string) error {
	if hasFlag(args, "--partition") {
		return cmdBackupsPartition(args) // a person's partition's (partitionbackup.go)
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: bx backups <component>")
	}
	var out struct {
		Versions []struct {
			Version string `json:"version"`
			Time    string `json:"time"`
			Size    int64  `json:"size"`
		} `json:"versions"`
	}
	if err := apiJSON("GET", "/api/xbin/backups?component="+queryPath(args[0]), nil, &out); err != nil {
		return err
	}
	if len(out.Versions) == 0 {
		fmt.Println("no backups")
		return nil
	}
	for _, v := range out.Versions {
		fmt.Printf("%-32s %s\t%d bytes\n", v.Version, v.Time, v.Size)
	}
	return nil
}

// cmdRestore restores a whole version or a single file (--file):
//
//	bx restore <component> [--version v] [--confirm <date>]
//	bx restore <component> --file <path> [--version v]   (streams the file to stdout)
//	bx restore <tile> --partition …                       a person's partition (partitionbackup.go)
//
// --confirm names the tile's last partition mode switch (its date) when
// the backup is older than it (docs/partitions.md §Backups).
func cmdRestore(args []string) error {
	if hasFlag(args, "--partition") {
		return cmdRestorePartition(args)
	}
	var comp, version, file, confirm string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--version":
			i++
			if i < len(args) {
				version = args[i]
			}
		case "--file":
			i++
			if i < len(args) {
				file = args[i]
			}
		case "--confirm":
			var err error
			if confirm, err = nextArg(args, &i); err != nil {
				return fmt.Errorf("--confirm needs the date of the tile's partition mode switch (YYYY-MM-DD), as the refusal names it")
			}
		default:
			if isFlag(args[i]) {
				if err := unknownFlag("restore", args[i], true); err != nil {
					return err
				}
				continue
			}
			comp = args[i]
		}
	}
	if comp == "" {
		return fmt.Errorf("usage: bx restore <component> [--version v] [--file path] [--confirm <date>]")
	}
	body := map[string]string{"component": comp, "version": version, "file": file}
	if confirm != "" {
		body["confirm"] = confirm // an xbind without partitions refuses the field (400): predatesConfirm
	}
	if file != "" {
		resp, err := api("POST", "/api/xbin/restore", body)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return fmt.Errorf("%s", resp.Status)
		}
		_, err = io.Copy(os.Stdout, resp.Body)
		return err
	}
	if err := apiJSON("POST", "/api/xbin/restore", body, nil); err != nil {
		return predatesConfirm(err, confirm)
	}
	fmt.Printf("restored %s\n", comp)
	return nil
}

// cmdLifecycle sets a component's lifecycle state (plans/lifecycle.md).
func cmdLifecycle(args []string, state string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: bx %s <component>", map[string]string{"enabled": "enable", "disabled": "disable", "hidden": "hide"}[state])
	}
	if err := apiJSON("POST", "/api/xbin/lifecycle", map[string]string{"component": args[0], "state": state}, nil); err != nil {
		return err
	}
	fmt.Printf("%s %s\n", args[0], state)
	return nil
}

func cmdBind(args []string) error {
	if len(args) >= 3 && args[0] == "--unset" {
		body := map[string]string{"component": args[1], "slot": args[2]}
		if err := apiJSON("DELETE", "/api/xbin/bindings", body, nil); err != nil {
			return err
		}
		fmt.Println("ok")
		return nil
	}
	if len(args) < 2 {
		return fmt.Errorf("usage: bx bind <component> <slot>=<provider> | <slot>+=<ref> | <slot>-=<ref> …  |  bx bind --unset <component> <slot>")
	}
	comp := args[0]
	var ans struct {
		Warning string `json:"warning"` // partitioned tiles (docs/partitions.md)
	}
	var warnings []string // printed on stderr once every pair is bound
	for _, pair := range args[1:] {
		if ans.Warning != "" && !slices.Contains(warnings, ans.Warning) {
			warnings = append(warnings, ans.Warning)
		}
		ans.Warning = ""
		// <slot>=<ref> replaces; <slot>+=<ref> adds to and <slot>-=<ref> removes
		// from a multi slot's set. Refs are "<provider>[#<instance>]".
		var op byte
		slot, ref, ok := strings.Cut(pair, "=")
		if !ok {
			return fmt.Errorf("expected <slot>=<provider>, got %q", pair)
		}
		if n := len(slot); n > 0 && (slot[n-1] == '+' || slot[n-1] == '-') {
			op, slot = slot[n-1], slot[:n-1]
		}
		if op == 0 {
			body := map[string]string{"component": comp, "slot": slot, "provider": ref}
			if err := apiJSON("POST", "/api/xbin/bindings", body, &ans); err != nil {
				if strings.Contains(err.Error(), "not covered") {
					// The org's network sets are the ceiling (D54).
					return fmt.Errorf("%w\nhint: bx org ls shows the org's reach; bx netset set <set> --add <rule> widens it, or bind net=org (the org network) / net=none", err)
				}
				if strings.Contains(err.Error(), "org egress is for org-owned") {
					return fmt.Errorf("%w\nhint: net refs are internet | host | org | none | set:<name> (workspace admin) | lan:<cidr> | internet:<host|cidr>[:port] | <provider tile>", err)
				}
				return err
			}
			continue
		}
		// Read-modify-write the slot's current set.
		var cur struct {
			Bindings map[string]map[string]any `json:"bindings"`
		}
		if err := apiJSON("GET", "/api/xbin/bindings", nil, &cur); err != nil {
			return err
		}
		set := bindingRefs(cur.Bindings[comp][slot])
		switch op {
		case '+':
			dup := false
			for _, r := range set {
				dup = dup || r == ref
			}
			if !dup {
				set = append(set, ref)
			}
		case '-':
			out := set[:0]
			for _, r := range set {
				if r != ref {
					out = append(out, r)
				}
			}
			set = out
		}
		method, body := "POST", map[string]any{"component": comp, "slot": slot, "providers": set}
		if len(set) == 0 {
			method, body = "DELETE", map[string]any{"component": comp, "slot": slot}
		}
		if err := apiJSON(method, "/api/xbin/bindings", body, &ans); err != nil {
			return err
		}
	}
	if ans.Warning != "" && !slices.Contains(warnings, ans.Warning) {
		warnings = append(warnings, ans.Warning)
	}
	fmt.Println("ok")
	for _, w := range warnings {
		fmt.Fprintln(os.Stderr, "⚠ "+w)
	}
	return nil
}

func cmdGrants() error {
	type row struct{ From, Target, Role, Blocked, Warning string } // pending rows carry approvers[] too
	var out struct {
		Grants  []row `json:"grants"`
		Pending []row `json:"pending"`
	}
	if err := apiJSON("GET", "/api/xbin/grants", nil, &out); err != nil {
		return err
	}
	fmt.Println("granted:")
	for _, g := range out.Grants {
		fmt.Printf("  %-30s → %s : %s\n", g.From, g.Target, g.Role)
	}
	if len(out.Pending) > 0 {
		fmt.Println("pending (approve with bx grant <caller> <target>:<role>):")
		for _, g := range out.Pending {
			fmt.Printf("  %-30s → %s : %s", g.From, g.Target, g.Role)
			if g.Blocked != "" {
				fmt.Printf("   ⛔ %s", g.Blocked)
			}
			if g.Warning != "" { // a partitioned tile on another's people's data
				fmt.Printf("\n      ⚠ %s", g.Warning)
			}
			fmt.Println()
		}
	}
	return nil
}

func cmdGrant(args []string) error {
	revoke := false
	var rest []string
	for _, a := range args {
		if a == "--revoke" {
			revoke = true
		} else {
			rest = append(rest, a)
		}
	}
	// Split on the LAST colon: targets may be "res:apps/calendar/bus".
	i := -1
	if len(rest) == 2 {
		i = strings.LastIndex(rest[1], ":")
	}
	if i <= 0 || i == len(rest[1])-1 {
		return fmt.Errorf("usage: bx grant [--revoke] <caller> <target>:<role>")
	}
	body := map[string]string{"from": rest[0], "target": rest[1][:i], "role": rest[1][i+1:]}
	method := "POST"
	if revoke {
		method = "DELETE"
	}
	var out struct {
		Warning string `json:"warning"` // partitioned tiles (docs/partitions.md)
	}
	if err := apiJSON(method, "/api/xbin/grants", body, &out); err != nil {
		return err
	}
	fmt.Println("ok")
	if out.Warning != "" {
		fmt.Fprintln(os.Stderr, "⚠ "+out.Warning)
	}
	return nil
}

func cmdVault(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: bx vault status|unseal|seal|rekey | ls|get|set|rm <component> [key] [value]")
	}
	// Barrier lifecycle ops take no component.
	switch args[0] {
	case "status":
		var st struct {
			Mode string `json:"mode"`
		}
		if err := apiJSON("GET", "/api/xbin/vault-status", nil, &st); err != nil {
			return err
		}
		switch st.Mode {
		case "unsealed":
			fmt.Println("unsealed: encryption at rest active")
		case "sealed":
			fmt.Println("sealed: encrypted, locked. Run: bx vault unseal")
		case "plaintext":
			fmt.Println("plaintext: NO encryption at rest (dev/--insecure-vault). Run: bx vault unseal to encrypt.")
		default: // unconfigured
			fmt.Println("unconfigured: locked, no encryption set up. Run: bx vault unseal to create the barrier (secret storage is refused until then).")
		}
		return nil
	case "unseal":
		pass, err := readPassphrase("vault passphrase (creates the barrier on first use): ")
		if err != nil {
			return err
		}
		var out struct {
			Created bool `json:"created"`
		}
		if err := apiJSON("POST", "/api/xbin/vault-unseal", map[string]string{"passphrase": pass}, &out); err != nil {
			return err
		}
		if out.Created {
			fmt.Println("vault barrier created and unsealed — existing secrets encrypted. Keep this passphrase safe: it cannot be recovered.")
		} else {
			fmt.Println("vault unsealed")
		}
		return nil
	case "seal":
		var out struct {
			EndedSessions int      `json:"endedSessions"`
			HomesError    string   `json:"homesError"`
			HomesStuck    []string `json:"homesStuck"`
		}
		// a seal ends the sessions on encrypted homes and their servers —
		// every account at once, a minute and a half at the most — after
		// it has sealed the barrier, which is its first step
		apiTimeout = sealTimeout
		if err := apiJSON("POST", "/api/xbin/vault-seal", map[string]any{}, &out); err != nil {
			if os.IsTimeout(err) || errors.Is(err, context.DeadlineExceeded) {
				return fmt.Errorf("xbind did not answer within %s: the vault IS sealed — its key is dropped first, before anything else — but the encrypted homes may still be closing; `bx homes status` and GET /alerts say whether one could not be closed (%v)", apiTimeout, err)
			}
			return err
		}
		fmt.Println("vault sealed")
		if out.EndedSessions > 0 {
			fmt.Printf("%d session(s) on encrypted homes ended\n", out.EndedSessions)
		}
		if out.HomesError != "" {
			// the barrier is sealed; a home's hold that would not end may
			// still hold that home's key (D254)
			return fmt.Errorf("not every encrypted home could be closed (%s): %s", strings.Join(out.HomesStuck, ", "), out.HomesError)
		}
		return nil
	case "rekey":
		cur, err := readPassphrase("current passphrase: ")
		if err != nil {
			return err
		}
		nw, err := readPassphrase("new passphrase: ")
		if err != nil {
			return err
		}
		if err := apiJSON("POST", "/api/xbin/vault-rekey", map[string]string{"current": cur, "new": nw}, nil); err != nil {
			return err
		}
		fmt.Println("passphrase changed (data key unchanged — no re-encryption needed)")
		return nil
	}

	if len(args) < 2 {
		return fmt.Errorf("usage: bx vault status|unseal|seal|rekey | ls|get|set|rm <component> [key] [value]")
	}
	op, comp := args[0], args[1]
	switch op {
	case "ls":
		var out struct {
			Keys []string `json:"keys"`
		}
		if err := apiJSON("GET", "/api/xbin/vault/"+comp, nil, &out); err != nil {
			return err
		}
		for _, k := range out.Keys {
			fmt.Println(k)
		}
	case "get":
		if len(args) < 3 {
			return fmt.Errorf("usage: bx vault get <component> <key>")
		}
		var out struct {
			Value string `json:"value"`
		}
		if err := apiJSON("GET", "/api/xbin/vault/"+comp+"/"+args[2], nil, &out); err != nil {
			return err
		}
		fmt.Println(out.Value)
	case "set":
		if len(args) < 3 {
			return fmt.Errorf("usage: bx vault set <component> <key> [value] (reads stdin if omitted)")
		}
		val := ""
		if len(args) >= 4 {
			val = args[3]
		} else {
			b, err := io.ReadAll(os.Stdin)
			if err != nil {
				return err
			}
			val = strings.TrimRight(string(b), "\n")
		}
		if err := apiJSON("PUT", "/api/xbin/vault/"+comp+"/"+args[2],
			map[string]string{"value": val}, nil); err != nil {
			return err
		}
		fmt.Println("ok")
	case "rm":
		if len(args) < 3 {
			return fmt.Errorf("usage: bx vault rm <component> <key>")
		}
		if err := apiJSON("DELETE", "/api/xbin/vault/"+comp+"/"+args[2], nil, nil); err != nil {
			return err
		}
		fmt.Println("ok")
	default:
		return fmt.Errorf("unknown vault op %q", op)
	}
	return nil
}

func cmdCron(args []string) error {
	if len(args) < 1 || args[0] != "ls" {
		return fmt.Errorf("usage: bx cron ls")
	}
	var out struct {
		Jobs []map[string]any `json:"jobs"`
	}
	if err := apiJSON("GET", "/api/xbin/cron/jobs", nil, &out); err != nil {
		return err
	}
	for _, j := range out.Jobs {
		fmt.Printf("%-24v %-16v %v%v (role %v)\n", j["name"], j["schedule"], j["component"], j["path"], j["role"])
	}
	return nil
}

func orStatic(s string) string {
	if s == "" {
		return "static"
	}
	return s
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
