// hostkeys.go — a client learns the tile's other host key (OpenSSH's host key
// update, draft-ietf-sshm-hostkey-update).
//
// Whoever has been here knows the tile by its Ed25519 host key. The day that
// one is given up, every client would warn, unless it knew the post-quantum
// one by then. So a client that came by the first is told both after its
// login, as sshd tells its own: OpenSSH 10.6, by itself, has the one it
// doesn't know proved and puts it into its known_hosts. An older one, which
// doesn't know the type, ignores it. Other clients aren't told: the message is
// OpenSSH's own, and its sshd keeps it from old ones that can't take it (Tera
// Term up to TTSSH 2.72: compat.c).
package main

import (
	"bytes"
	"crypto/rand"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"
)

// The requests' names, as OpenSSH has them.
const (
	hostKeysRequest = "hostkeys-00@openssh.com"
	hostKeysProof   = "hostkeys-prove-00@openssh.com"
)

// tellHostKeys sends the host keys to a client that came by the Ed25519 one.
// One that came by the other is left alone: OpenSSH would add the Ed25519 key
// to what it knows, and ask for that from then on.
func tellHostKeys(sc *ssh.ServerConn, hostKeys []ssh.Signer) {
	if !strings.HasPrefix(string(sc.ClientVersion()), "SSH-2.0-OpenSSH_") {
		return
	}
	if a, ok := sc.Conn.(ssh.AlgorithmsConnMetadata); !ok || a.Algorithms().HostKey != ssh.KeyAlgoED25519 || len(hostKeys) < 2 {
		return
	}
	var all []byte
	for _, k := range hostKeys {
		all = append(all, ssh.Marshal(struct{ Key []byte }{k.PublicKey().Marshal()})...)
	}
	_, _, _ = sc.SendRequest(hostKeysRequest, false, all)
}

// serveRequests answers a connection's requests: that for the host keys'
// proof, and no other (tcpip-forward, …).
func serveRequests(sc *ssh.ServerConn, reqs <-chan *ssh.Request, hostKeys []ssh.Signer) {
	for r := range reqs {
		var proof []byte
		if r.Type == hostKeysProof {
			proof = proveHostKeys(sc.SessionID(), r.Payload, hostKeys)
		}
		if r.WantReply {
			_ = r.Reply(proof != nil, proof)
		}
	}
}

// proveHostKeys signs this connection's session with each host key asked
// for, in that order; nil for anything but host keys of the tile, each once.
func proveHostKeys(session, asked []byte, hostKeys []ssh.Signer) []byte {
	left := slices.Clone(hostKeys)
	var proof []byte
	for len(asked) > 0 {
		var next struct {
			Key  []byte
			Rest []byte `ssh:"rest"`
		}
		if ssh.Unmarshal(asked, &next) != nil {
			return nil
		}
		i := slices.IndexFunc(left, func(k ssh.Signer) bool { return bytes.Equal(k.PublicKey().Marshal(), next.Key) })
		if i < 0 {
			return nil
		}
		sig, err := left[i].Sign(rand.Reader, ssh.Marshal(struct {
			Name         string
			Session, Key []byte
		}{hostKeysProof, session, next.Key}))
		if err != nil {
			return nil
		}
		proof = append(proof, ssh.Marshal(struct{ Signature []byte }{ssh.Marshal(sig)})...)
		left, asked = slices.Delete(left, i, i+1), next.Rest
	}
	return proof
}
