// Shipping: a parcel for each order. Orders calls the hook for each new one;
// when a parcel is sent, this tile tells Orders. Parcels are one JSON file,
// from the order's id to its parcel.
const fs = require('fs');
const http = require('http');
const path = require('path');

const FILE = path.join(process.env.XBIN_RES_STORE, 'parcels.json');
const load = () => { try { return JSON.parse(fs.readFileSync(FILE, 'utf8')); } catch (e) { if (e.code === 'ENOENT') return {}; throw e; } };
const save = (parcels) => { fs.writeFileSync(`${FILE}.new`, JSON.stringify(parcels)); fs.renameSync(`${FILE}.new`, FILE); };

class Refused extends Error {
  constructor(status, message) { super(message); this.status = status; }
}

const read = (req) => new Promise((resolve, reject) => {
  let s = '';
  req.on('data', (c) => { s += c; }).on('end', () => { try { resolve(JSON.parse(s || '{}')); } catch { reject(new Refused(400, 'that is not JSON')); } });
});

// tellOrders sets an order's status in the Orders tile.
const tellOrders = (order, status) => new Promise((resolve, reject) => {
  const body = JSON.stringify({ status });
  const req = http.request({
    socketPath: process.env.XBIN_GATEWAY, method: 'POST', path: `/api/apps/orders/orders/${order}/status`, agent: false,
    headers: { host: 'xbin', authorization: `Bearer ${process.env.XBIN_TOKEN}`, 'content-type': 'application/json', 'content-length': Buffer.byteLength(body) },
  }, (res) => { res.resume().on('end', () => (res.statusCode === 200 ? resolve() : reject(new Refused(502, `orders answered ${res.statusCode}`)))); });
  req.on('error', reject);
  req.end(body);
});

function hook({ order_id: order, event, sku, qty }) {
  if (!Number.isInteger(order) || order < 1) throw new Refused(400, 'order_id must be a number');
  const parcels = load();
  if (event === 'placed') {
    parcels[order] = { order, label: `P${String(order).padStart(6, '0')}`, sku, qty, state: 'waiting' };
  } else if (event === 'cancelled') {
    if (parcels[order] && parcels[order].state === 'waiting') parcels[order].state = 'cancelled';
  } else throw new Refused(400, 'event must be placed or cancelled');
  save(parcels);
  return { ok: true };
}

function find(parcels, id) {
  const p = parcels[Number(id)];
  if (!p) throw new Refused(404, `order ${id} has no parcel`);
  return p;
}

async function send(id) {
  const parcels = load(), p = find(parcels, id);
  if (p.state !== 'waiting') throw new Refused(409, `the parcel of order ${id} is ${p.state}`);
  await tellOrders(p.order, 'shipped');
  p.state = 'sent';
  save(parcels);
  return p;
}

const srv = http.createServer(async (req, res) => {
  let status = 200, body;
  try {
    const url = new URL(req.url, 'http://shipping');
    const m = url.pathname.match(/^\/parcels\/(\d+)(\/send)?$/);
    if (req.method === 'POST' && req.headers['x-xbin-role'] === 'reader') throw new Refused(403, 'that needs writer');
    if (req.method === 'POST' && url.pathname === '/hooks/order') body = hook(await read(req));
    else if (req.method === 'GET' && url.pathname === '/parcels') body = { parcels: Object.values(load()).sort((a, b) => a.order - b.order) };
    else if (req.method === 'GET' && m && !m[2]) body = find(load(), m[1]);
    else if (req.method === 'POST' && m && m[2]) body = await send(m[1]);
    else throw new Refused(404, 'no such parcel');
  } catch (e) {
    status = e.status || 500;
    body = { error: e.message };
  }
  res.writeHead(status, { 'content-type': 'application/json' });
  res.end(JSON.stringify(body));
});
srv.listen(process.env.XBIN_SOCKET);
process.on('SIGTERM', () => srv.close(() => process.exit(0)));
