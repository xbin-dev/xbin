CREATE TABLE orders (
  id       INTEGER PRIMARY KEY AUTOINCREMENT,
  customer TEXT    NOT NULL,
  sku      TEXT    NOT NULL,
  qty      INTEGER NOT NULL,
  status   TEXT    NOT NULL DEFAULT 'placed',
  created  INTEGER NOT NULL
);
CREATE INDEX orders_customer ON orders (customer);
