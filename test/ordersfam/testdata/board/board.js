// The orders of the shop on a board, a column for each status. It has no
// backend: it asks the Orders tile. ?order=17 opens the board on one order.
const COLUMNS = { placed: 'To send', shipped: 'Sent', cancelled: 'Cancelled' };
const board = document.getElementById('board');
const asked = Number(new URLSearchParams(location.search).get('order'));
let orders = [];
let open = Number.isInteger(asked) && asked > 0 ? asked : null;

const api = async (path, opts) => {
  const r = await xbin.fetch(`/api/apps/orders${path}`, opts), d = await r.json();
  if (!r.ok) throw new Error(d.error);
  return d;
};

const tag = (id) => `#${String(id).padStart(4, '0')}`;

function card(o) {
  const cancel = o.status === 'placed' ? `<button data-cancel="${o.id}">Cancel</button>` : '';
  return `<div class="card${o.id === open ? ' open' : ''}" data-order="${o.id}"><b>${tag(o.id)}</b> ${o.customer}, ${o.qty} × ${o.sku} ${cancel}</div>`;
}

function draw() {
  board.innerHTML = Object.entries(COLUMNS).map(([status, title]) =>
    `<section><h3>${title}</h3>${orders.filter((o) => o.status === status).sort((a, b) => b.id - a.id).map(card).join('')}</section>`).join('');
}

async function load() {
  orders = (await api('/orders?limit=100')).orders;
  if (open && !orders.some((o) => o.id === open)) orders.push(await api(`/orders/${open}`));
  draw();
}

board.onclick = async (ev) => {
  const cancel = ev.target.dataset.cancel;
  if (cancel) {
    const o = await api(`/orders/${cancel}/status`, { method: 'POST', body: JSON.stringify({ status: 'cancelled' }) });
    orders = orders.map((x) => (x.id === Number(cancel) ? o : x));
    draw();
    return;
  }
  const c = ev.target.closest('.card');
  if (!c) return;
  open = Number(c.dataset.order);
  draw();
};

await load();
document.body.dataset.ready = '1';
