// hack/ui-harness/fakerelay.js — a fake push relay for the passes that turn
// phone notifications on (pushDiag, devices, appPush): run.sh gives every
// harness xbind XBIN_PUSH_RELAY=http://127.0.0.1:$PORT+8 (all.js's port
// block: +8 is this relay), so an admin's Turn on reaches this and never the
// project's relay or APNs. It speaks what xbind acts on (relay/README.md
// §API): it registers the workspace, knows its key, lists background
// pushes, accepts a push to a handle that starts `okok` and refuses one to a
// handle that starts `apap` as Apple does (400 apns_refused, reason
// BadDeviceToken: D392's reason); `state.refuseAll` refuses every push so.
// One instance at a time on a harness xbind's port block: a pass starts it
// and closes it before it ends.
const http = require('http');
const crypto = require('crypto');

const RELAY_PORT = +(process.env.PORT || 8697) + 8;
const RELAY = `127.0.0.1:${RELAY_PORT}`;

function fakeRelay() {
  const calls = [], pushes = [], state = { refuseAll: false };
  const server = http.createServer((req, res) => {
    let raw = '';
    req.on('data', (c) => { raw += c; });
    req.on('end', () => {
      const p = new globalThis.URL(req.url, 'http://x').pathname;
      calls.push(`${req.method} ${p}`);
      const send = (code, body) => { res.writeHead(code, { 'Content-Type': 'application/json' }); res.end(JSON.stringify(body)); };
      const keyed = /^Bearer xbr_harness_/.test(req.headers.authorization || '');
      if (p === '/healthz') { res.end('ok'); return; }
      if (p === '/v1/workspaces/challenge') return send(200, { bits: 0 });
      if (p === '/v1/workspaces' && req.method === 'POST') return send(200, { workspaceId: 'w_harness', key: `xbr_harness_${crypto.randomBytes(12).toString('hex')}` });
      if (p === '/v1/workspace') return keyed ? send(200, { workspaceId: 'w_harness', features: ['background'] }) : send(401, { error: 'unknown workspace key', code: 'bad_key' });
      if (p === '/v1/push' && req.method === 'POST') {
        if (!keyed) return send(401, { error: 'unknown workspace key', code: 'bad_key' });
        let b = {};
        try { b = JSON.parse(raw || '{}'); } catch { return send(400, { error: 'bad json', code: 'bad_request' }); }
        pushes.push({ handle: b.handle, type: b.type || 'alert', at: Date.now() });
        if (/^okok/.test(b.handle || '') && !state.refuseAll) return send(200, { ok: true, apnsId: crypto.randomUUID() });
        if (state.refuseAll) return send(400, { error: 'APNs refused the notification', code: 'apns_refused', reason: 'BadDeviceToken', apnsStatus: 400 });
        if (/^apap/.test(b.handle || '')) return send(400, { error: 'APNs refused the notification', code: 'apns_refused', reason: 'BadDeviceToken', apnsStatus: 400 });
        return send(404, { error: 'unknown handle', code: 'handle_unknown' });
      }
      send(404, { error: 'no such route', code: 'bad_request' });
    });
  });
  return new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(RELAY_PORT, '127.0.0.1', () => resolve({ calls, pushes, state, close: () => new Promise((r) => server.close(r)) }));
  });
}

// ourRelay(request, url): make sure Turn on (PUT /push/config {}) reaches this relay — the default xbind uses,
// or (an instance from before run.sh named the fake, a kept workspace with another relay stored) ours stored,
// then push off again. → whether it does, and what GET /push/config says.
async function ourRelay(R, URL) {
  await R.delete(`${URL}/api/xbin/push/config`);
  const read = async () => { const r = await R.get(`${URL}/api/xbin/push/config`); return r.ok() ? r.json() : null; };
  let cfg = await read();
  if (!(cfg?.relay || cfg?.defaultRelay || '').includes(RELAY)) {
    await R.put(`${URL}/api/xbin/push/config`, { data: { relay: `http://${RELAY}` } });
    await R.delete(`${URL}/api/xbin/push/config`);
    cfg = await read();
  }
  return { ok: (cfg?.relay || cfg?.defaultRelay || '').includes(RELAY), cfg };
}

module.exports = { fakeRelay, ourRelay, RELAY, RELAY_PORT };
