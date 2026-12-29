# Orders

Every order of the shop, in one sqlite table. Five other tiles use it (API.md).

- **The table changes only by a new file in `backend/migrations/`**, numbered one up. Never edit
  or remove one that is there: every workspace has run it and won't run it again.
- An order is never deleted. One that isn't wanted any more gets the status `cancelled`.
- Shipping is told of every new order. One it wasn't told of is never sent.
- `API.md` says what the API does. Change both together.
