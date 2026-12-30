# A sandbox no longer holds the network devices of others

Security fix of 2026-12-30. It closes a hole present in every release up to
v0.3.111. **Nothing has to be changed in a tile.**

## What changed

A backend, a terminal or an agent session that may use the network has a
network namespace of its own, with a device whose other end xbind relays
([isolation.md](/docs/isolation.md), Network egress). xbind received its handle
on that device without marking it "not for programs I start". So every sandbox
that was started while another one's network ran was started with that handle
open.

xbind marks it as it arrives now, and the first process of a sandbox closes
every handle it was started with that its own start didn't name.

## Who's affected

Workspaces that run with `--isolate` and have tiles or people that shouldn't see
each other's traffic. A program that looked for it could

- read packets another sandbox sent: names it looked up, and what went over
  plain HTTP or another protocol without encryption. What went over TLS was
  not readable;
- **take the token of a terminal or an agent session**, which calls xbind over
  this device (`$XBIN_URL`) by plain HTTP, and act with that session's rights for
  as long as it lasted;
- send packets to another sandbox, and so reach what listens there, or answer
  in the place of the server it had asked.

A backend's own calls to xbind and to other tiles don't go over this device, so
its token was not exposed. We know of no use of this.

## How to migrate

Install the version soon. Its start ends all sandboxes of the one before, and
with them every session's token, so nothing that was taken is of use after it.
If your workspace runs tiles from people you don't trust, and other sandboxes in
it sent passwords or tokens of other services over plain HTTP, change those.
