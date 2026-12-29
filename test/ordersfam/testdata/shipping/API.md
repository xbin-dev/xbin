# Shipping API

A parcel: `{order, label, sku, qty, state}`. `state` is `waiting`, `sent` or `cancelled`.

| | |
|---|---|
| `POST /hooks/order` (writer) | Orders calls it: `{order_id, event, sku, qty}`, `event` is `placed` or `cancelled` |
| `GET /parcels` | all of them: `{"parcels": [parcel, …]}` |
| `GET /parcels/<order>` | the parcel of an order, 404 when it has none |
| `POST /parcels/<order>/send` (writer) | hands it to the carrier, and tells Orders |

A label is `P` and six digits, as the carrier wants it.
