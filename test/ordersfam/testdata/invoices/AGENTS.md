# Invoices

- **An issued invoice is never written again**, whatever changes around it: the customer and the
  tax office have it on paper. What is stored under `issued` stays as it is, byte for byte; code
  that reads it has to understand what older versions of this tile wrote.
- A number is `<year>-<four digits>`, like `2026-0017`, and is given once. The accountants'
  program takes nothing else.
- One order has one invoice.
