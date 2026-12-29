# Orders API

An order: `{id, customer, sku, qty, cents, status, created}`. `id` is a number (1, 2, 3 …),
`created` is in milliseconds since 1970, `status` is `placed`, `shipped` or `cancelled`.

| | |
|---|---|
| `GET /orders?limit=20&customer=` | the newest first: `{"orders": [order, …]}`, 1000 at most |
| `GET /orders/<id>` | one order, 404 when there is none |
| `POST /orders` (writer) | `{customer, sku, qty, cents}`: places it, answers the order |
| `POST /orders/<id>/status` (writer) | `{status}`: answers the order |

Shipping gets `POST /hooks/order {"order_id": <id>, "event": "placed" \| "cancelled", "sku", "qty"}`.

The page opens on one order with `?order=<id>`. People have such links in their mail.
