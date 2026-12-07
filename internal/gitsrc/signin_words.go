package gitsrc

// signin_words.go — what a person reads when a host refuses a run (D296):
// whether a sign-in of the workspace's could open the repository
// (NeedsSignIn), or which one the host refused (named by its kind and its
// user name or id, never by its secret), and a host key that changed.

import "strings"

// signInOffer is the sentence that says a sign-in could open the
// repository.
func signInOffer(n *NeedsSignIn) string {
	if n == nil {
		return ""
	}
	if n.Kinds[0] == KindSSH {
		return " If it is private, an ssh sign-in for " + n.Host + " made in this workspace opens it: xbind makes a key, and you add its public half at the host."
	}
	return " If it is private, a sign-in for " + n.Host + " made in this workspace opens it: a user name and a token (or password)."
}

// hostKeyWords: ssh refused the host's key.
func hostKeyWords(e *Error, url string, err error, said string) {
	host := sshHost(url)
	if ref, ok := usedSignIn(err); ok && ref.Kind == KindSSH {
		e.SignIn, e.HostKey = &ref, true
		e.Msg = "The ssh host key of " + host + " isn't one " + ref.words() + " trusts: the host changed its key since the sign-in was made, or this isn't the host it was made for. Compare the keys the host has now with the ones " + host + " publishes, then trust them (bx import hostkey " + ref.ID + ")." + said
		return
	}
	e.NeedsSignIn = needsSignIn(url)
	e.Msg = "The ssh host key of " + host + " isn't one this server knows: make an ssh sign-in for " + host + " in this workspace (xbind shows the host's keys to compare and trusts them), or add the key to the known_hosts of the account xbind runs as (ssh-keyscan " + host + ")." + said
}

// keyRefusedWords: the ssh host refused the key offered.
func keyRefusedWords(e *Error, url string, err error, said string) {
	host := sshHost(url)
	if ref, ok := usedSignIn(err); ok && ref.Kind == KindSSH {
		e.SignIn = &ref
		e.NeedsSignIn = needsSignIn(url)
		e.Msg = host + " refused the key of " + ref.words() + ": add its public key at the host — a deploy key of the repository, or a key of a user that can read it (bx import signins shows it) — then try again." + said
		return
	}
	e.NeedsSignIn = needsSignIn(url)
	e.Msg = host + " refused the ssh key of the account xbind runs as: make an ssh sign-in for " + host + " in this workspace and add its public key at the host, or give that account's key access to the repository. A public repository imports by its https address." + said
}

// signInRefused words a refusal of a run that sent a sign-in: the token
// was refused (expired, revoked, no access), or the host found nothing it
// would show that sign-in. false: it wasn't such a refusal.
func signInRefused(e *Error, url string, err error, low, said string) bool {
	ref, ok := usedSignIn(err)
	if !ok {
		return false
	}
	refused := false
	for _, mark := range []string{"authentication failed", "error: 401", "error: 403", "not found", "could not read username",
		"could not read password", "unable to get password", "unable to get username", "does not appear to be a git repository", "access denied", "repository not exported", "no such repository"} {
		if strings.Contains(low, mark) {
			refused = true
			break
		}
	}
	if !refused {
		return false
	}
	e.SignIn, e.NeedsSignIn = &ref, needsSignIn(url)
	host := ref.Host
	if ref.Kind == KindToken {
		e.Msg = host + " refused " + ref.words() + ", or has no repository at " + url + " it may read: the token may have expired or been revoked, or have no access to that repository. Replace the token, or use one that can read it." + said
	} else {
		e.Msg = host + " has no repository at " + url + " that the key of " + ref.words() + " may read: check the address, and that its public key is added at the host for that repository." + said
	}
	return true
}
