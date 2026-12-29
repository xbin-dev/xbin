# Invoices API

An invoice: `{number, order, customer, cents, issued}`. `order` is the order's id in Orders.

| | |
|---|---|
| `GET /invoices` | all of them, by number: `{"invoices": [invoice, …]}` |
| `GET /invoices/of/<order>` | the invoice of an order, 404 when it has none |
| `POST /invoices` (writer) | `{order}`: issues it, answers the invoice; 409 when the order has one |
