# A blob is never a volume a backend wrote

A security fix: it closes a hole present in every release with blob
resources, up to v0.3.85.

## What changed

A file-backed resource's data — its encrypted volume — is keyed by its
scope and its name, not by its type, so re-declaring a resource in
`scope.json` hands the same files to another plane. A `filesystem` or
`sqlite` resource is bound read-write into its scope's backends; a `blob`
one is written by xbind alone, through `/api/xbin/blob/…`, on the host and
with xbind's own rights. A backend could leave a symbolic link to a file
outside its volume (the owner token, the accounts, another tile's data)
in its filesystem resource, the tile's `scope.json` could then re-declare
the resource a blob, and the blob API read or overwrote what the link
named.

Two changes, both on the blob plane:

- **No blob operation follows a link or opens anything but a regular
  file or a directory.** A read with a symbolic link anywhere on its path,
  or of a FIFO, socket or device, answers `404`; a listing names a link to
  a directory without the trailing `/`. A `PUT` writes the new bytes beside
  the name and renames them over it: a link, FIFO or file at the name is
  replaced, never written through, and a failed upload leaves the old
  file. A `PUT` with a link (or a file) on the way to its path answers
  `409` and writes nothing. A `DELETE` of a link removes the link, never
  what it names; through one it answers `404`.
- **A volume that was ever mounted as a `filesystem` or `sqlite` resource
  is not served as a blob.** Every blob route on it answers `409` "res:… is
  declared a blob, but its volume was mounted as a filesystem resource: …",
  and a tile deployment's seed of it as a blob fails with the same reason.
  xbind records what each volume is mounted and handed to a backend as —
  before any backend gets a bind on it — in its own state,
  `data/resource-types/<directory key>/<name>.json` — laid out as the
  ciphertext under `data/resources-enc/` is: main's under its scope key, a
  deployment's under `.deployments/`, a person's partition's under
  `.partitions/` — never in the volume. The record goes where its volume
  goes (a deployment's reset or removal, a partition dropped or wiped, a
  restore that replaces the volume), and it names the volume by its
  `gocryptfs.diriv`, so a record of a removed volume could never apply to
  one made again at the same keys.

`blob` → `filesystem` or `sqlite` keeps working (the backend gets the files
the API wrote; from then on the volume is a backend's), and so does
`filesystem` ↔ `sqlite`.

## Who's affected

- **Nobody on upgrade.** No volume has a record before this release; each
  takes the type it is declared with when it is next mounted (at unseal,
  at a rescan, at its first use), so a resource that is a blob today stays
  one — including one re-declared from a filesystem resource before the
  upgrade.
- **A tile that re-declares a filesystem or sqlite resource as a blob
  after the upgrade** gets `409` on every blob call for it.
- **A blob volume holding links or FIFOs** — possible only for a volume
  that was a filesystem or sqlite resource's before, since the API makes
  neither — answers `404` for them, where a read used to follow an in-volume
  link.
- A blob named `index.html` is now served; its URL used to answer a
  redirect to the directory's listing.

## How to migrate

To turn a filesystem (or sqlite) resource's files into blobs: declare a
new blob resource under another name (`"uploads"` beside `"store"`), and
copy what it needs into it from the backend, which reaches its own
scope's blob with its credential
(`PUT /api/xbin/blob/res:<scope>/uploads/<path>`). Or keep the resource a
filesystem one. Declaring the old name a blob again is refused for as long
as that volume exists.

## Why

The blob plane is xbind serving files on the host; what a backend wrote
is not xbind's to serve. Not following links is the first line; refusing
a backend's volume is the second, so a mistake in the first is not enough
(the sweep of 2026-11-27, C2).
