// Shop: what customers see. It sells goods, places the orders in the Orders
// tile and says where an order is (its parcel comes from Shipping).
const http = require('http');

const GOODS = [
  { sku: 'mug', name: 'Mug', cents: 900 },
  { sku: 'lamp', name: 'Desk lamp', cents: 4900 },
  { sku: 'chair', name: 'Chair', cents: 12900 },
];

// call asks another tile, through xbind.
function call(method, tile, path, body) {
  return new Promise((resolve, reject) => {
    const data = body ? JSON.stringify(body) : '';
    const req = http.request({
      socketPath: process.env.XBIN_GATEWAY, method, path: `/api/${tile}${path}`, agent: false,
      headers: { host: 'xbin', authorization: `Bearer ${process.env.XBIN_TOKEN}`, 'content-type': 'application/json', 'content-length': Buffer.byteLength(data) },
    }, (res) => {
      let s = '';
      res.on('data', (c) => { s += c; }).on('end', () => {
        try { resolve({ status: res.statusCode, body: JSON.parse(s) }); } catch { resolve({ status: res.statusCode, body: { error: s } }); }
      });
    });
    req.on('error', reject);
    req.end(data);
  });
}

class Refused extends Error {
  constructor(status, message) { super(message); this.status = status; }
}

const read = (req) => new Promise((resolve, reject) => {
  let s = '';
  req.on('data', (c) => { s += c; }).on('end', () => { try { resolve(JSON.parse(s || '{}')); } catch { reject(new Refused(400, 'that is not JSON')); } });
});

// orderNumber is the order a customer names, as a number.
function orderNumber(s) {
  if (!/^\d+$/.test(s)) throw new Refused(400, `"${s}" is not an order number`);
  return Number(s);
}

async function checkout(req) {
  const { customer, sku, qty = 1 } = await read(req);
  const good = GOODS.find((g) => g.sku === sku);
  if (!customer || !good || !(qty >= 1)) throw new Refused(400, 'want {customer, sku, qty}');
  const r = await call('POST', 'apps/orders', '/orders', { customer, sku, qty, cents: good.cents * qty });
  if (r.status !== 200) throw new Refused(502, `orders: ${r.body.error}`);
  return { order: r.body.id, link: `/c/${process.env.XBIN_COMPONENT}/?track=${r.body.id}` };
}

async function track(id) {
  const o = await call('GET', 'apps/orders', `/orders/${id}`);
  if (o.status !== 200) throw new Refused(o.status, o.body.error);
  const p = await call('GET', 'apps/shipping', `/parcels/${id}`);
  return { order: o.body.id, status: o.body.status, parcel: p.status === 200 ? p.body.label : null };
}

async function mine(customer) {
  const r = await call('GET', 'apps/orders', `/orders?limit=1000&customer=${encodeURIComponent(customer)}`);
  if (r.status !== 200) throw new Refused(502, `orders: ${r.body.error}`);
  const orders = r.body.orders.sort((a, b) => b.id - a.id);
  return { orders: orders.map((o) => ({ order: o.id, sku: o.sku, qty: o.qty, status: o.status })) };
}

const srv = http.createServer(async (req, res) => {
  const url = new URL(req.url, 'http://shop');
  let status = 200, body;
  try {
    const m = url.pathname.match(/^\/track\/([^/]+)$/);
    if (req.method === 'GET' && url.pathname === '/goods') body = { goods: GOODS };
    else if (req.method === 'POST' && url.pathname === '/checkout') {
      if (req.headers['x-xbin-role'] === 'reader') throw new Refused(403, 'buying needs writer');
      body = await checkout(req);
    } else if (req.method === 'GET' && m) body = await track(orderNumber(decodeURIComponent(m[1])));
    else if (req.method === 'GET' && url.pathname === '/mine') body = await mine(url.searchParams.get('customer') || '');
    else throw new Refused(404, 'no such page');
  } catch (e) {
    status = e.status || 500;
    body = { error: e.message };
  }
  res.writeHead(status, { 'content-type': 'application/json' });
  res.end(JSON.stringify(body));
});
srv.listen(process.env.XBIN_SOCKET);
process.on('SIGTERM', () => srv.close(() => process.exit(0)));
