package gitsrc

import (
	"errors"
	"strings"
)

// named.go — a host a far end named (the review of 2026-12-07). A
// go-import page names a repository, a redirect names the next address:
// either may name a host imports may not reach, and that host is the far
// end's choice, not the person's. A workspace admin is offered the one
// click that allows a host (D295) only for a host the person typed; a host
// a far end named is refused with a marker of its own, and its sentence
// says who named it — never with the words a recorded sentence is read for
// to offer that click.

// MarkerNamedHost is the word a route answers a refusal of a host a far
// end named with: no client offers to allow it in one click.
const MarkerNamedHost = "named-host"

// namedBy is err — reach's refusal of a host a far end named — as that
// refusal: the same host and cause, MarkerNamedHost, and a sentence that
// begins with who named it ("The page at X names its repository at Y", "X
// redirects to Y"). Any other error is itself.
func namedBy(err error, who string) error {
	var hr *HostRefusal
	if !errors.As(err, &hr) {
		return err
	}
	where := "a host imports may not reach"
	switch msg := err.Error(); {
	case strings.Contains(msg, "is this server itself"):
		where = "this server itself"
	case strings.Contains(msg, "inside this server's own network"):
		where = "inside this server's network"
	}
	return &Error{Kind: ErrUnreachable, err: &HostRefusal{Marker: MarkerNamedHost, Host: hr.Host, is: hr.is},
		Msg: who + ", which is " + where + ": xbind doesn't go there. A workspace admin who trusts " + hr.Host +
			" can add it to the hosts imports may reach, in the admin console, and look again."}
}
