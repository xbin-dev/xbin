# Answering in the egress approver needs write access to it

**BREAKING for people who answer in `egress-approver` and may only open it**
(read access). It comes with the tile's update (`bx builtin update`), not
with xbind: a copy that isn't updated works as before.

## What changed

- `POST /approve`, `/deny` and `/forget` of the tile answer **403** to a
  person without write access to it. So do *Allow* and *Block* on a
  notification and on the tile's card.
- Who may only open the tile sees what asks and the rules, without buttons,
  marked *View only*. `GET /state` says which one is: `mayDecide`.
- Only people who may answer can be asked on their phone (`PUT /tell`), for
  as long as they may.
- Another tile that was granted a role on this one needs `writer` to answer;
  `reader` was enough.

## Who's affected

Workspaces with `egress-approver` where people who have read access to the
tile answer in it. Admins and everybody with write access see no change.

## How to migrate

Give the people who should answer **write access to the tile**: on the tile's
access page, or for a group or an organization they are in
([auth.md](/docs/auth.md)). A tile that answers by its own code needs the role
`writer` on it. Decisions made so far stay.

## Why

What is allowed is open to every tile whose traffic goes through the approver.
Opening the tile is shared widely, so that people see why a connection waits;
that is no reason to let each of them open the way out for everybody.
