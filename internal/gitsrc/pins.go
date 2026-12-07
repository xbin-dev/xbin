package gitsrc

// pins.go — a run dials what its rule judged (the review of 2026-12-07,
// finding 4). place (net.go) resolves a host once and judges every
// address it has; git, curl and ssh would resolve the name again, and a
// name can answer otherwise a moment later — a public address to the
// check, 127.0.0.1 or a cloud's metadata address to the run. So a run on
// the host's network dials the addresses that were judged:
//
//   - https and http: curl is told the host's addresses for this run
//     (http.curloptResolve, which libcurl consults before any resolver),
//     unless a workspace admin named the host itself in
//     imports.allowHosts (then it is trusted whatever it resolves to) or
//     the host is an address already. Under isolation a run that isn't
//     allowed goes through the relay, which resolves and judges itself.
//   - ssh with a key xbind manages: ssh connects to the judged address
//     (HostName) and checks the sign-in's host keys under the host's
//     name (HostKeyAlias), never adding the address (CheckHostIP=no). A
//     run with the account's own ~/.ssh is left alone: its configuration
//     may name the host otherwise (an alias, a jump host), and that is
//     the admin's provisioning.
//   - git:// is not pinned: its protocol names the host in its request,
//     and an address in the URL would name another one. It runs on the
//     host's network only for a host an admin allowed.

import (
	"strings"

	"github.com/xbin-dev/xbin/internal/confine"
)

// httpPins are the -c pairs that pin an https or http run of p to the
// addresses judged for its host; nil when nothing is pinned. Each address
// as curl reads one in CURLOPT_RESOLVE (an IPv6 one in brackets); a host
// written with a trailing dot is pinned as written and without it.
func (p dialPlan) httpPins() []string {
	if p.net != confine.NetHost || p.byName || len(p.addrs) == 0 || (p.host.Scheme != "https" && p.host.Scheme != "http") {
		return nil
	}
	if _, ip := p.host.IP(); ip {
		return nil
	}
	port := p.host.Port
	if port == "" {
		port = defaultPorts[p.host.Scheme]
	}
	as := make([]string, 0, len(p.addrs))
	for _, a := range p.addrs {
		if a = a.Unmap(); a.Is6() {
			as = append(as, "["+a.String()+"]")
		} else {
			as = append(as, a.String())
		}
	}
	list := strings.Join(as, ",")
	names := []string{p.host.Name}
	if n := strings.TrimSuffix(p.host.Name, "."); n != p.host.Name {
		names = append(names, n)
	}
	var out []string
	for _, n := range names {
		out = append(out, "-c", "http.curloptResolve="+n+":"+port+":"+list)
	}
	return out
}

// sshPin is where an ssh run of p with a key xbind manages connects — the
// first address judged for its host — and the name its host keys are
// checked under (known_hosts' own: the name on port 22, [name]:port on
// another); ok false for a host that is an address already, or one an
// admin named that xbind's resolver finds no address for.
func (p dialPlan) sshPin(rawURL string) (addr, alias string, ok bool) {
	if p.net != confine.NetHost || !p.host.SSH() || len(p.addrs) == 0 {
		return "", "", false
	}
	if _, ip := p.host.IP(); ip {
		return "", "", false
	}
	d, dok := Dialed(rawURL)
	if !dok {
		return "", "", false
	}
	return p.addrs[0].Unmap().String(), d.knownHostsName(), true
}
