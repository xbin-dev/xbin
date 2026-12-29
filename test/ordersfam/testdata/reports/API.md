# Reports API

| | |
|---|---|
| `GET /summary` | `{orders, cents, latest, customers: [{customer, orders, cents}]}`: `latest` is the id of the newest order |
| `GET /new?since=<order>` | the orders placed after that one, the oldest first: `{"orders": [{id, customer, cents}]}` |
| `GET /orders.csv` | `order,customer,cents,status`, the oldest first |
