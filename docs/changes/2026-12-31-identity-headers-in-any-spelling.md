# `X_XBin_User` is stripped like `X-XBin-User`

Security fix of 2026-12-31. It closes a hole present in every release up to
v0.3.111. **Nothing has to be changed in a tile.**

## What changed

xbind tells a backend who calls in `X-XBin-*` headers, and takes away the ones
a caller sent ([auth.md](/docs/auth.md)). It took away the names with dashes
alone. A program that reads headers by CGI's names has one variable for
`X-XBin-User` and `X_XBin_User`: `HTTP_X_XBIN_USER`. So a caller who wrote the
name with underscores told such a backend whatever they liked. xbind strips
them however they are spelled now.

## Who's affected

Tiles whose backend is behind Python's WSGI (Flask, Django with a server that
lets underscores through, `wsgiref`), PHP, Rack or CGI, and that decide
something by one of these headers. Tried: PHP takes the caller's value instead
of xbind's, `wsgiref` puts both into one, separated by a comma, and where xbind
sends no such header (`X-XBin-User` of a public visitor, of another tile) both
take the caller's.

The caller can be anybody who reaches the tile: a visitor of its public address,
another tile with a grant, a person who may only read it.

Not affected: backends in Go and Node, and Python's `http.server`. They keep the
two names apart. None of the tiles that come with xbin is affected. We know of no
use of this.

## How to migrate

Install the version soon. If you have a tile of the kind above that is public, or
that keeps people's data apart by `X-XBin-User`, look through what it did for
names that can't have been there.

A backend that wants a header of its own whose name begins with `X_XBin_`, or
with another mark in the place of the dashes, doesn't get it any more: give it
another name.
