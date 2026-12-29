# Shop API

| | |
|---|---|
| `GET /goods` | what is sold: `{"goods": [{sku, name, cents}]}` |
| `POST /checkout` (writer) | `{customer, sku, qty}`: places the order, answers `{order, link}` |
| `GET /track/<order>` | `{order, status, parcel}`: where an order is |
| `GET /mine?customer=` | a customer's orders, the newest first: `{"orders": [{order, sku, qty, status}]}` |

`link` is the page with the order open, `?track=<order>`: it is in the mail the customer gets.
