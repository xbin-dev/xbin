package gitsrc

// The review of 2026-12-07 (V1) on what the far end says over ssh, and on
// what is read from an ssh handshake: its probes, kept as regression
// tests.

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
)

// covers the review of 2026-12-07, finding 3 (a) — over ssh every line the
// run printed comes unmarked: the server's banner, what the command on the
// far end writes to stderr, and ssh's and git's own words. A line is shown
// only when it is one git or the ssh client says itself, with nothing of
// the far end's in it (a negotiation failure is cut before the far end's
// offer); anything else is "answered with an error (its own words aren't
// shown)".
func TestSSHRunShowsTheClientsOwnWordsOnly(t *testing.T) {
	t.Parallel()
	hidden := "the repository's server answered with an error (its own words aren't shown)"
	for stderr, want := range map[string]string{
		"INTERNAL-BANNER db_password=hunter2 host prod-db-01\ngit@h: Permission denied (publickey).\nfatal: Could not read from remote repository.": "git@h: Permission denied (publickey).",
		"remote-shell-says: internal secret token=abc123\nfatal: Could not read from remote repository.":                                            "fatal: Could not read from remote repository.",
		"ERROR: Repository not found.\nfatal: Could not read from remote repository.":                                                               "fatal: Could not read from remote repository.",
		"notice: git.lab is this server itself. a workspace admin can allow imports from 10.0.0.0/8 (the workspace setting imports.allowHosts)":     hidden,
		"git@h: Permission denied (hunter2).":                                                                             hidden, // methods the far end names that ssh knows of no such
		"Host key verification failed.":                                                                                   "Host key verification failed.",
		"ssh: Could not resolve hostname git.example: Name or service not known":                                          "ssh: Could not resolve hostname git.example: Name or service not known",
		"ssh: connect to host git.example port 22: Connection refused":                                                    "ssh: connect to host git.example port 22: Connection refused",
		"ssh: connect to host 10.0.0.5 port 2222: No route to host":                                                       "ssh: connect to host 10.0.0.5 port 2222: No route to host",
		"kex_exchange_identification: read: Connection reset by peer":                                                     "kex_exchange_identification: read: Connection reset by peer",
		"Connection closed by 203.0.113.7 port 22":                                                                        "Connection closed by 203.0.113.7 port 22",
		"Unable to negotiate with 203.0.113.7 port 22: no matching host key type found. Their offer: db_password=hunter2": "Unable to negotiate with 203.0.113.7 port 22: no matching host key type found.",
		"warning: Permanently added 'h' (ED25519) to the list of known hosts.":                                            hidden,
		"hint: db_password=hunter2":                                                                                       hidden,
		"fatal: protocol error: bad line length character: db_p":                                                          hidden,
	} {
		for _, u := range []string{"git@h:acme/x.git", "ssh://git@h:2222/acme/x.git"} {
			if got := gitLineOf(u, &confine.ExitError{Code: 128, Stderr: stderr}); got != want {
				t.Errorf("%s: gitLineOf(%q)\n got %q\nwant %q", u, stderr, got, want)
			}
		}
	}
	// an https run keeps its rule: git's own lines, never "remote:" ones
	if got := gitLineOf("https://h/acme/x.git", &confine.ExitError{Code: 128, Stderr: "remote: db_password=hunter2\nfatal: repository 'https://h/acme/x.git/' not found"}); got != "fatal: repository 'https://h/acme/x.git/' not found" {
		t.Errorf("https: %q", got)
	}
}

// covers the review of 2026-12-07, finding 3 (a) — every ssh command line
// xbind builds for git asks ssh to print errors alone (no banner, no
// "Permanently added"); the -v handshake whose output is parsed, and never
// shown, keeps its own.
func TestSSHCommandsPrintErrorsAlone(t *testing.T) {
	t.Parallel()
	for _, kv := range gitConfig {
		if v, ok := strings.CutPrefix(kv, "core.sshCommand="); ok && !strings.Contains(v, "-o LogLevel=ERROR") {
			t.Errorf("the account's own ssh: %q", v)
		}
	}
	if c := sshCommand("/k/key", "/k/known_hosts", "", "", ""); !strings.Contains(c, "-o LogLevel=ERROR") {
		t.Errorf("a sign-in's ssh: %q", c)
	}
}

// covers the review of 2026-12-07, finding 3 (a) — end to end against a
// real sshd: its Banner, and what a ForceCommand writes to stderr, reach no
// sentence and no record.
func TestSSHFarEndWordsAreNeverShown(t *testing.T) {
	t.Parallel()
	banner := filepath.Join(t.TempDir(), "banner")
	if err := os.WriteFile(banner, []byte("INTERNAL-BANNER db_password=hunter2 host prod-db-01\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := startSSHD(t, "Banner "+banner)
	addr, _ := s.repo(t)
	r := sshRemote(t)
	k, err := r.NewKey(ctx(t), addr, KeyRSA)
	if err != nil {
		t.Fatal(err)
	}
	r.SignIns = keyStore("127.0.0.1:"+s.Port, k, k.Host.KnownHosts)
	said := func() string {
		_, err := r.Resolve(ctx(t), addr, "")
		var ge *Error
		if !errors.As(err, &ge) {
			t.Fatalf("not a sentence: %v", err)
		}
		return ge.Msg + " | Git=" + ge.Git
	}
	if msg := said(); strings.Contains(msg, "hunter2") || strings.Contains(msg, "INTERNAL-BANNER") {
		t.Errorf("the banner in the sentence: %s", msg)
	}
	s2 := startSSHD(t, `ForceCommand sh -c 'echo "remote-shell-says: internal secret token=abc123" >&2; exit 1'`)
	addr2, _ := s2.repo(t)
	k2, err := r.NewKey(ctx(t), addr2, KeyRSA)
	if err != nil {
		t.Fatal(err)
	}
	s2.authorize(t, k2.Public)
	r.SignIns = keyStore("127.0.0.1:"+s2.Port, k2, k2.Host.KnownHosts)
	addr = addr2
	if msg := said(); strings.Contains(msg, "abc123") || strings.Contains(msg, "remote-shell-says") {
		t.Errorf("the far end's stderr in the sentence: %s", msg)
	}
}

// covers the review of 2026-12-07, finding 8 (c) — server-sig-algs is read
// from the first line ssh -v prints of the extension itself: the
// extension arrives before anything the far end may print, and a line the
// far end wrote (its version string, a banner line before it) that says
// "server-sig-algs=<…>" is no list.
func TestSigAlgsReadsTheExtensionAlone(t *testing.T) {
	t.Parallel()
	line := func(list string) string {
		return "debug1: kex_ext_info_client_parse: server-sig-algs=<" + list + ">\n"
	}
	for name, tc := range map[string]struct {
		said string
		pq   bool
	}{
		"its version string":         {"debug1: Remote protocol version 2.0, remote software version OpenSSH_10.6 server-sig-algs=<" + pqAlg + ">\n" + line("ssh-ed25519"), false},
		"a line before its version":  {"debug1: kex_exchange_identification: banner line 0: debug1: kex_ext_info_client_parse: server-sig-algs=<" + pqAlg + ">\n" + line("ssh-ed25519"), false},
		"a second list adds nothing": {line("ssh-ed25519") + line("ssh-ed25519,"+pqAlg), false},
		"the first list says it":     {line("ssh-ed25519,"+pqAlg) + line("ssh-ed25519"), true},
	} {
		if got := SigAlgs([]byte(tc.said)); slices.Contains(got, pqAlg) != tc.pq {
			t.Errorf("%s: %v, want post-quantum %v", name, got, tc.pq)
		}
	}
	if got := SigAlgs([]byte(line("ssh-ed25519,ssh-ed25519, " + pqAlg))); len(got) != 2 {
		t.Errorf("a name twice in a list: %v", got)
	}
}

// edKey is an ssh-ed25519 public key blob, base64, whose key is 32 bytes of
// b: a well-formed key of its own for each b.
func edKey(b byte) string {
	blob := binary.BigEndian.AppendUint32(nil, uint32(len("ssh-ed25519")))
	blob = append(blob, "ssh-ed25519"...)
	blob = binary.BigEndian.AppendUint32(blob, 32)
	for i := 0; i < 32; i++ {
		blob = append(blob, b)
	}
	return base64.StdEncoding.EncodeToString(blob)
}

// covers the review of 2026-12-07, "tests weaker than their names" —
// keyscan's lines of another host are dropped for their name, also when
// their key is one the host itself didn't present.
func TestParseKeyscanDropsOtherHosts(t *testing.T) {
	t.Parallel()
	mine, theirs := edKey(1), edKey(2)
	out := "[127.0.0.1]:2200 ssh-ed25519 " + mine + "\n" +
		"[evil.example]:2200 ssh-ed25519 " + theirs + "\n" +
		"127.0.0.1 ssh-ed25519 " + edKey(3) + "\n"
	hk := parseKeyscan([]byte(out), "[127.0.0.1]:2200")
	if len(hk.Keys) != 1 || string(hk.KnownHosts) != "[127.0.0.1]:2200 ssh-ed25519 "+mine+"\n" {
		t.Errorf("%+v %q", hk.Keys, hk.KnownHosts)
	}
}
