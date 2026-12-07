// ws_imports_signin.go — sign-ins for private repositories, as the
// workspace agent reads and says them (D296; xbin's /docs/imported-tiles.md
// "Private repositories"). A sign-in is a token or an SSH key xbind sends
// to a git host for an import. The agent never makes one, never reads one
// and never takes one: xbind's routes for them refuse its credential, and a
// token pasted into the chat would stay in the chat. What it does is say
// that one is needed and where a person makes it — the import dialog for an
// import about to be made, the tile's Deploy panel for a tile already
// imported, a workspace admin's console for every import from a host or an
// owner.
//
// What xbind names of a sign-in is metadata (its kind, whose it is, its
// host, a token's user name, a key's type); even so only names of the
// shapes a host, a user name or a key type take are repeated here.
package main

import (
	"regexp"
	"strings"
)

// The places a person makes or mends a sign-in, in the words of xbin's
// screens.
const (
	wsSignInNew     = "under Create a new tile, then Import from git, where a sign-in form opens right under xbin's sentence when it can't read the repository"
	wsSignInPanel   = "the tile's Deploy panel (Source section, Sign-in row)"
	wsSignInConsole = "the admin console (workspace, settings, Imported tiles, Sign-ins for private repositories)"
	// wsSignInNoToken closes every answer that says a sign-in is needed.
	wsSignInNoToken = "You can't make a sign-in, and a token never goes in this chat: the chat is kept, so if your person pastes one, don't use it — tell them to make the sign-in there instead, and to replace that token at its host."
)

var (
	wsSignInHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,252})(:[0-9]{1,5})?$|^\[[0-9a-f:.]{2,45}\](:[0-9]{1,5})?$`)
	wsSignInUser = regexp.MustCompile(`^[A-Za-z0-9._@+-]{1,64}$`)
	wsSignInType = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
)

// wsSignInWord is a host, a user name or a key type xbind named, repeated
// only in its own shape ("" for anything else).
func wsSignInWord(re *regexp.Regexp, s string) string {
	if re.MatchString(s) {
		return s
	}
	return ""
}

// wsImpSignIn is a sign-in in words: "the tile's own token, as deploy-bot,
// for github.com", "the workspace's SSH key (rsa4096) for git.corp.example".
func wsImpSignIn(sg wsImportSignIn) string {
	var b strings.Builder
	switch sg.Scope {
	case "tile":
		b.WriteString("the tile's own ")
	case "workspace":
		b.WriteString("the workspace's ")
	default:
		b.WriteString("a ")
	}
	if sg.Kind == "ssh" {
		b.WriteString("SSH key")
		if t := wsSignInWord(wsSignInType, sg.KeyType); t != "" {
			b.WriteString(" (" + t + ")")
		}
	} else {
		b.WriteString("token")
		if u := wsSignInWord(wsSignInUser, sg.Username); u != "" {
			b.WriteString(", as " + u + ",")
		}
	}
	if h := wsSignInWord(wsSignInHost, sg.Host); h != "" {
		b.WriteString(" for " + h)
	}
	return strings.TrimSuffix(b.String(), ",")
}

// wsSignInOwner is where a workspace sign-in for every import from the
// repository's owner is made for: host/owner, else the host.
func wsSignInOwner(host, path string) string {
	host = wsSignInWord(wsSignInHost, host)
	if host == "" {
		return "its host"
	}
	if first, _, _ := strings.Cut(strings.Trim(path, "/"), "/"); first != "" && wsRefName.MatchString(first) {
		return host + "/" + first
	}
	return host
}

// wsImpSignInFact is what a check said of sign-ins, as a row's fact.
func wsImpSignInFact(said *wsImportSignInSaid) string {
	switch {
	case said.Unavailable:
		return "the vault is sealed, so its updates can't sign in"
	case said.HostKey:
		return "its repository's SSH host key isn't the one xbin trusts"
	case said.Refused != nil:
		return "the host refused its sign-in (" + wsImpSignIn(*said.Refused) + ")"
	case said.Needs != nil:
		return "its repository wants a sign-in, which it has none of"
	}
	return "its last check says something of its sign-in"
}

// wsImpSignInWords is what a check said of sign-ins, and who mends it
// where: who is "Your person" or the like, for the tile's own sign-in.
func wsImpSignInWords(said *wsImportSignInSaid, who string) string {
	var what, where string
	switch r := said.Refused; {
	case said.Unavailable:
		return "The vault is sealed: its updates can't sign in until a workspace admin unseals it. Nothing for you to do but say so."
	case said.HostKey:
		what = "The repository's SSH host key isn't the one xbin trusts (it may have changed at the host)."
		where = who + " looks at the new key in " + wsSignInPanel + ", and trusts it there if it is right."
	case r != nil && r.Scope == "workspace":
		what = "The host refused the sign-in xbin sent (" + wsImpSignIn(*r) + "): it may have expired or lost access."
		where = "A workspace admin replaces it in " + wsSignInConsole + "."
	case r != nil:
		what = "The host refused the sign-in xbin sent (" + wsImpSignIn(*r) + "): it may have expired or lost access."
		where = who + " replaces it in " + wsSignInPanel + "."
	default:
		host, path, kind := "", "", "a token"
		if n := said.Needs; n != nil {
			host, path = n.Host, n.Prefix
			if len(n.Kinds) == 1 && n.Kinds[0] == "ssh" {
				kind = "an SSH key, which xbin makes"
			}
		}
		what = "The repository wants a sign-in (" + kind + "): it is private, or xbin can't read it without one."
		where = who + " makes one in " + wsSignInPanel + "; a workspace admin can make one for every import from " + wsSignInOwner(host, path) + " in " + wsSignInConsole + "."
	}
	return what + " " + where + " " + wsSignInNoToken
}

// wsRepoPrivate is what repo_look says of a repository that may be private:
// how it can still be imported, and by whom.
func wsRepoPrivate(src wsRepoSource) string {
	path := src.Repo
	if path == "" && len(src.Segs) > 0 {
		path = src.Segs[0]
	}
	return "If it is private, xbin can still import it with a sign-in a person makes in xbin: your person imports it themselves " + wsSignInNew +
		"; or a workspace admin makes one for every import from " + wsSignInOwner(src.Host, path) + " in " + wsSignInConsole + ", and then a tile.import line works too (you still can't look at it). " + wsSignInNoToken
}
