package main

// importsignin.go — bx import's sign-ins for private repositories (D296):
// a user name and a token, or an ssh key xbind makes, for an imported
// tile's own runs or (an admin's) for every import under a host and path
// prefix. The token is read from stdin when that isn't a terminal, else at
// a prompt that doesn't echo it — never from the command line, which every
// process on the machine can read and a shell keeps in its history — and
// nothing bx prints carries it.

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/term"
)

const importSignInUsage = `  bx import signin <tile> [--user <name>]
  bx import signin --workspace <host>[/<prefix>] [--user <name>]
                                        a user name and a token (or password) for a private
                                        repository over https: the tile's own, or (admins)
                                        every import under host/prefix. The token is read
                                        from stdin, or at a prompt that doesn't show it —
                                        never from the command line
  bx import key <tile> [--type auto|mldsa44-ed25519|rsa4096]
  bx import key --workspace <host>[/<prefix>] [--type …]
                                        an ssh key xbind makes (post-quantum where both ends
                                        take it): prints its public half to add at the host,
                                        and the host's keys it trusts
  bx import signins [<tile>]            the sign-ins you can see: a tile's, or the
                                        workspace's (admins) and your own drafts
  bx import signout <id>                remove a sign-in
  bx import hostkey <id> [--trust]      an ssh sign-in's host keys now, beside the ones it
                                        trusts; --trust trusts the ones it has now
`

// imSignInSubs are the sign-in subcommands, their usage and their flags.
var imSignInSubs = map[string]struct {
	usage string
	flags []string
}{
	"signin":  {"bx import signin <tile> | --workspace <host>[/<prefix>] [--user <name>] [--json]", []string{"--workspace", "--user", "--json"}},
	"key":     {"bx import key <tile> | --workspace <host>[/<prefix>] [--type auto|mldsa44-ed25519|rsa4096] [--json]", []string{"--workspace", "--type", "--json"}},
	"signins": {"bx import signins [<tile>] [--json]", []string{"--json"}},
	"signout": {"bx import signout <id> [--yes] [--json]", []string{"--yes", "--json"}},
	"hostkey": {"bx import hostkey <id> [--trust] [--yes] [--json]", []string{"--trust", "--yes", "--json"}},
}

// secretFlags are flags that would put a secret on the command line.
var secretFlags = map[string]bool{"--token": true, "--password": true, "--secret": true}

// imSecretFlagRefusal is bx's word on a token given as a flag: refused,
// without repeating what was given.
func imSecretFlagRefusal(args []string) error {
	for _, a := range args {
		if a == "--" {
			return nil
		}
		name, _, _ := strings.Cut(a, "=")
		if secretFlags[name] {
			return usageError("import signin", "bx takes no %s on the command line: a command line is seen by every process on this machine and kept in your shell's history. Pipe it in (… | bx import signin <tile>) or type it at the prompt, which doesn't show it; if you typed it on a command line already, replace that token at its host.", name)
		}
	}
	return nil
}

// imReadToken reads the token: from stdin when it isn't a terminal (its
// first line), else at a prompt that doesn't echo it. A var for the tests.
var imReadToken = func(prompt string) ([]byte, error) {
	if dcIsTerminal() {
		fmt.Fprint(dcErr, prompt)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(dcErr)
		return b, err
	}
	b, err := io.ReadAll(io.LimitReader(dcIn, 64<<10))
	if err != nil {
		return nil, err
	}
	line, _, _ := strings.Cut(string(b), "\n")
	clear(b)
	return []byte(strings.TrimRight(line, "\r")), nil
}

// imSignIn is a sign-in as bx prints it.
type imSignIn struct {
	ID               string `json:"id"`
	Kind             string `json:"kind"`
	Scope            string `json:"scope"`
	Tile             string `json:"tile"`
	Maker            string `json:"maker"`
	Host             string `json:"host"`
	Prefix           string `json:"prefix"`
	Username         string `json:"username"`
	KeyType          string `json:"keyType"`
	PublicKey        string `json:"publicKey"`
	Fingerprint      string `json:"fingerprint"`
	Why              string `json:"why"`
	CanBePostQuantum bool   `json:"canBePostQuantum"`
	HostKeys         []struct {
		Type        string `json:"type"`
		Fingerprint string `json:"fingerprint"`
	} `json:"hostKeys"`
	LastUsedAt int64 `json:"lastUsedAt"`
	ExpiresAt  int64 `json:"expiresAt"`
}

func (s imSignIn) where() string {
	switch s.Scope {
	case "tile":
		return s.Tile + " (" + s.Host + ")"
	case "workspace":
		return "every import under " + strings.TrimSuffix(s.Host+"/"+s.Prefix, "/")
	}
	return "your draft for " + strings.TrimSuffix(s.Host+"/"+s.Prefix, "/")
}

func (s imSignIn) what() string {
	if s.Kind == "ssh" {
		return "ssh key " + s.KeyType
	}
	return "token of " + s.Username
}

// imScope reads the scope a signin or key line names: a tile, or
// --workspace host[/prefix].
func imScope(a imArgs) (map[string]any, string, error) {
	ws, isWS := a.vals["--workspace"]
	switch {
	case isWS && len(a.pos) > 0:
		return nil, "", usageError(a.cmd(), "name a tile or --workspace <host>[/<prefix>], not both")
	case isWS:
		host, prefix, _ := strings.Cut(strings.Trim(strings.TrimSpace(ws), "/"), "/")
		if host == "" || strings.Contains(host, "://") || strings.ContainsAny(host, " @") {
			return nil, "", usageError(a.cmd(), "--workspace %q: a host and an optional path prefix, as github.com/acme", ws)
		}
		return map[string]any{"scope": "workspace", "host": host, "prefix": prefix}, strings.TrimSuffix(host+"/"+prefix, "/"), nil
	case len(a.pos) > 1:
		return nil, "", usageError(a.cmd(), "too many arguments: %s", strings.Join(a.pos, " "))
	}
	tile, err := a.tile(a.pos)
	if err != nil {
		return nil, "", err
	}
	return map[string]any{"scope": "tile", "tile": tile}, tile, nil
}

// importSignInCmd runs the sign-in subcommands.
func importSignInCmd(a imArgs) error {
	switch a.sub {
	case "signin":
		return importSignInToken(a)
	case "key":
		return importSignInKey(a)
	case "signins":
		return importSignInList(a)
	case "signout":
		return importSignOut(a)
	case "hostkey":
		return importHostKey(a)
	}
	return usageError("import", "unknown command %s", a.sub)
}

const imOldSignInMsg = "this xbind keeps no sign-ins for imports; upgrade xbind"

func importSignInToken(a imArgs) error {
	body, what, err := imScope(a)
	if err != nil {
		return err
	}
	body["kind"] = "token"
	if u, ok := a.vals["--user"]; ok {
		body["username"] = u
	}
	tok, err := imReadToken("Token or password for " + what + " (not shown): ")
	defer clear(tok)
	if err != nil {
		return &dcError{code: exitFailed, msg: "couldn't read the token: " + err.Error()}
	}
	if len(strings.TrimSpace(string(tok))) == 0 {
		return usageError(a.cmd(), "no token: pipe it in, or type it at the prompt")
	}
	body["secret"] = string(tok)
	b, err := imCall("POST", "/api/xbin/imports/signins", body, imOldSignInMsg)
	delete(body, "secret")
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
	}
	var ans struct {
		SignIn imSignIn `json:"signin"`
	}
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	s := ans.SignIn
	fmt.Fprintf(a.info(), "Kept the token of %s for %s (%s): it is in the workspace vault, sent over https to %s alone.\n", s.Username, s.where(), s.ID, s.Host)
	if s.Scope == "tile" {
		fmt.Fprintf(a.info(), "bx import check %s uses it now.\n", s.Tile)
	}
	return nil
}

func importSignInKey(a imArgs) error {
	body, _, err := imScope(a)
	if err != nil {
		return err
	}
	body["kind"] = "ssh"
	if t, ok := a.vals["--type"]; ok {
		if t != "auto" && t != "mldsa44-ed25519" && t != "rsa4096" {
			return usageError(a.cmd(), "--type %q: auto, mldsa44-ed25519 or rsa4096", t)
		}
		body["type"] = t
	}
	b, err := imCall("POST", "/api/xbin/imports/signins", body, imOldSignInMsg)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
		return nil
	}
	var ans struct {
		SignIn imSignIn `json:"signin"`
	}
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	s := ans.SignIn
	w := dcOut
	fmt.Fprintf(w, "Made an ssh key (%s) for %s: %s.\n", s.KeyType, s.where(), s.ID)
	if s.Why != "" {
		fmt.Fprintf(w, "It is RSA 4096, not post-quantum: %s.\n", s.Why)
	}
	fmt.Fprintf(w, "Add this public key at %s — a deploy key of the repository, or a key of a user who can read it:\n\n  %s\n\n", s.Host, s.PublicKey)
	imRow(w, "Fingerprint", s.Fingerprint)
	imHostKeyRows(w, "Host keys", s.HostKeys)
	fmt.Fprintf(w, "Compare the host keys with the ones %s publishes; bx import hostkey %s looks again.\n", s.Host, s.ID)
	return nil
}

func imHostKeyRows(w io.Writer, label string, keys []struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
}) {
	for i, k := range keys {
		l := ""
		if i == 0 {
			l = label
		}
		imRow(w, l, k.Fingerprint+" ("+k.Type+")")
	}
}

func importSignInList(a imArgs) error {
	if len(a.pos) > 1 {
		return usageError(a.cmd(), "too many arguments: %s", strings.Join(a.pos, " "))
	}
	path := "/api/xbin/imports/signins"
	if len(a.pos) == 1 {
		path += "?tile=" + url.QueryEscape(strings.Trim(a.pos[0], "/"))
	}
	b, err := imCall("GET", path, nil, imOldSignInMsg)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
		return nil
	}
	var ans struct {
		Vault   string     `json:"vault"`
		SignIns []imSignIn `json:"signins"`
	}
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	w := dcOut
	if ans.Vault == "sealed" || ans.Vault == "locked" {
		fmt.Fprintf(w, "The workspace vault is %s: no import can use these until an admin unseals it (bx vault unseal).\n", ans.Vault)
	}
	if len(ans.SignIns) == 0 {
		fmt.Fprintln(w, "No sign-ins for imports here.")
		return nil
	}
	for _, s := range ans.SignIns {
		fmt.Fprintf(w, "%s  %s  %s\n", s.ID, s.what(), s.where())
		if s.Kind == "ssh" {
			imRow(w, "Public key", s.PublicKey)
			imRow(w, "Fingerprint", s.Fingerprint)
			if s.Why != "" {
				imRow(w, "Not post-quantum", s.Why)
			}
			if s.CanBePostQuantum {
				imRow(w, "", s.Host+" accepts post-quantum keys now: this key can be replaced by one (bx import key).")
			}
			imHostKeyRows(w, "Host keys", s.HostKeys)
		}
		if s.LastUsedAt > 0 {
			imRow(w, "Last used", time.UnixMilli(s.LastUsedAt).UTC().Format(time.RFC3339))
		}
		if s.ExpiresAt > 0 {
			imRow(w, "Goes", time.UnixMilli(s.ExpiresAt).UTC().Format(time.RFC3339)+" unless an import takes it")
		}
	}
	return nil
}

func imSignInID(a imArgs) (string, error) {
	if len(a.pos) != 1 || !strings.HasPrefix(a.pos[0], "sg_") || strings.ContainsAny(a.pos[0], "/?# ") {
		return "", usageError(a.cmd(), "name one sign-in by its id (sg_…): bx import signins lists them")
	}
	return a.pos[0], nil
}

func importSignOut(a imArgs) error {
	id, err := imSignInID(a)
	if err != nil {
		return err
	}
	if err := imConfirm(a, "Remove the sign-in "+id+"? Imports that use it fetch without it from then on."); err != nil {
		return err
	}
	b, err := imCall("DELETE", "/api/xbin/imports/signins/"+id, nil, imOldSignInMsg)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
	}
	fmt.Fprintf(a.info(), "Removed the sign-in %s.\n", id)
	return nil
}

func importHostKey(a imArgs) error {
	id, err := imSignInID(a)
	if err != nil {
		return err
	}
	b, err := imCall("POST", "/api/xbin/imports/signins/"+id+"/hostkey", map[string]any{}, imOldSignInMsg)
	if err != nil {
		return err
	}
	type hk = struct {
		Type        string `json:"type"`
		Fingerprint string `json:"fingerprint"`
	}
	var ans struct {
		SignIn  imSignIn `json:"signin"`
		Trusted []hk     `json:"trusted"`
		Now     []hk     `json:"now"`
		Same    bool     `json:"same"`
	}
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	w := a.info()
	if a.json && !a.trust {
		printRaw(dcOut, b)
	}
	imHostKeyRows(w, "Trusted", ans.Trusted)
	imHostKeyRows(w, "Now", ans.Now)
	if ans.Same {
		fmt.Fprintf(w, "%s presents the keys %s trusts.\n", ans.SignIn.Host, id)
		return nil
	}
	if !a.trust {
		fmt.Fprintf(w, "%s presents other keys than the ones %s trusts. Compare them with the ones %s publishes, then: bx import hostkey %s --trust\n", ans.SignIn.Host, id, ans.SignIn.Host, id)
		return &dcError{code: exitRefused, msg: "the host's keys changed"}
	}
	if err := imConfirm(a, "Trust the keys "+ans.SignIn.Host+" presents now for "+id+"?"); err != nil {
		return err
	}
	fps := make([]string, len(ans.Now))
	for i, k := range ans.Now {
		fps[i] = k.Fingerprint
	}
	b, err = imCall("POST", "/api/xbin/imports/signins/"+id+"/hostkey", map[string]any{"fingerprints": fps}, imOldSignInMsg)
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
	}
	fmt.Fprintf(w, "%s trusts the keys %s presents now.\n", id, ans.SignIn.Host)
	return nil
}

func init() {
	for _, f := range []string{"--user", "--workspace", "--type"} {
		imValueFlags[f] = true
	}
	imBoolFlags["--trust"] = true
	for sub, u := range imSignInSubs {
		importSubUsage[sub], importFlags[sub], imSubs[sub] = u.usage, u.flags, true
		dcUsage["import "+sub] = u.usage
	}
}
