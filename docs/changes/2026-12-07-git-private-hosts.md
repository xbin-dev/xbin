# The Tile Manager's "from git" reaches this server's own network only when an admin allows the host

**BREAKING for a workspace that installs tiles with `GET /git/remote-info`
and `POST /git/import` (the Tile Manager's "from git") from a repository on
the server's own network.** D295, 2026-12-07.
[imported-tiles.md §Which hosts](/docs/imported-tiles.md#which-hosts) is
the reference.

## What changed

`GET /git/remote-info` (a repository's default branch and tags) and `POST
/git/import` (a one-time clone into a new tile) used to run git on the
server's network for any address: a host that is the server itself
(`localhost`, `127.…`) or inside its network (`10.…`, `172.16–31.…`,
`192.168.…`, `169.254.…` — a cloud's metadata address —, `100.64.…`, their
IPv6 kin) was dialed like any other. They now follow the host rule of
imported tiles, before anything is dialed or made:

- a host that is this server or inside its network is refused unless a
  workspace admin allowed it: `502 {error, refusal: "unreachable", marker:
  "private-host", host}` with the sentence `git.lan (10.0.0.4) is inside
  this server's own network. Imports are fetched from public hosts: a
  workspace admin can allow imports from git.lan (the workspace setting
  imports.allowHosts).` For an ssh address only the server itself
  (loopback) is refused, as for imports.
- under `--isolate`, an https, http or git address whose host isn't allowed
  is cloned through xbind's relay, which connects to public addresses alone
  — whatever the name resolves to, and wherever the host redirects.

- the host the rule judges is read by the imports' own strict reader: an
  address it can't read whole — a `%` that isn't followed by two
  hexadecimal digits, more than one `@` before the host (or before an scp
  address's path), a host that ends in a number but isn't an IPv4 address
  written in full (`127.1`, `2130706433`), a host with a `%` or a letter
  outside a–z — is `400 {error}` with a sentence, before anything is
  dialed or made (the review of 2026-12-07: such an address was dialed
  past the rule). An address entry of the list (`10.0.0.0/8`) allows an
  address typed inside it, not a name that resolves into it; and an ssh
  address of the unspecified address (`0.0.0.0`, `::`) is the server
  itself, as loopback is. A host xbind's resolver finds no address for is
  refused where git would run on the server's own network — an ssh
  address, or any address without `--isolate` — with `xbind can't find
  <host>: …`, unless an admin allowed it by name (a `.local` or a
  container's name only the server's own name service knows).

Unchanged: they still take `http://` and `git://` addresses (imported
tiles take those only from an allowed host), ports and a credential in an
https address, they still follow a redirect as git does, and a public host
or an allowed one works as before.

## Who's affected

A workspace whose people install tiles from a git server on the same
machine or the same private network as xbind — a GitLab or Gitea on the
LAN, `git daemon` on localhost — with the Tile Manager's "from git" tab, a
tile that calls these routes, or a script. Their look-up and import now
answer the sentence above until an admin allows the host. A tile already
installed this way is untouched: it is a clone in the workspace, and xbind
doesn't fetch it again. Public hosts (GitHub, GitLab.com…) are not
affected.

## How to migrate

A workspace admin allows the host, once — the same setting imported tiles
use:

- in the admin console: workspace → settings → **Imported tiles** →
  **Private hosts imports may reach**, type the host (`git.lan`), **Add**;
  or switch on **Allow every private host** under it;
- or `bx import hosts add git.lan`;
- or the setting itself (the whole list; `[]` clears it):

```sh
curl -s -H "Authorization: Bearer $XBIN_TOKEN" -X PUT "$XBIN_URL/api/xbin/workspace-settings" \
     -d '{"imports":{"allowHosts":["git.lan"]}}'
```

An entry is a host name (`git.lan`: that name alone), `*.lan.example` (the
names under it), an address (`10.0.0.4`) or a range (`10.0.0.0/8`). A
client of the routes that wants to tell this refusal from other failures
reads `marker` (`"private-host"`) and `host` in the 502's body, not its
words.

## Why

These two routes dial an address a person chose, from where the daemon
runs, with the daemon's network and ssh key. On the server's own network
that reaches what is not meant to be reached from a browser: the cloud's
metadata address, services that trust their LAN, xbind's own listeners.
Imported tiles were held to public hosts by the security review of
2026-12-07 (D293); these older routes kept their reach because narrowing a
released route was not that change's decision. D295 made it one rule for
every route that dials a repository for a person, with individual hosts
allowable: one setting, one sentence, and an admin's one click.
