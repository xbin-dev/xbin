// hack/ui-harness/slowlink.js — a slow link between a pass's browser and the
// harness's xbind: a TCP proxy that delays every byte and carries so many
// thousand bits a second in each direction, all connections together, first
// come first served, as a phone's does (hack/demo/latency is the same link as
// a command). In the pass's own process, so the pass reads what has crossed
// it at any moment, and lets the shell load at full speed before it turns the
// link slow.
//
//   const link = await slowLink(to, port);   // 127.0.0.1:<port> → 127.0.0.1:<to>
//   link.slow({ kbit: 1500, delay: 60 });    // from now on ({}: at full speed again)
//   link.down, link.up                       // bytes carried each way so far
//   link.close();
//
// PORT + 3 is the port to give it: the browser's own network namespace
// relays that one beside xbind's (lib.js launch).
const net = require('net');

const PACKET = 1400, AHEAD = 64; // bytes a chunk; chunks a connection may have on their way: one download does not hold the others off, and a request given up costs no more than these

async function slowLink(to, port) {
  const set = { kbit: 0, delay: 0 };
  const way = () => ({ bytes: 0, free: 0 });
  const down = way(), up = way(), open = new Set();

  // n bytes booked on a direction → when the last of them has left it
  const book = (w, n) => {
    const now = performance.now();
    w.bytes += n;
    if (!set.kbit) return now;
    w.free = Math.max(w.free, now) + (n * 8) / set.kbit;
    return w.free;
  };

  // src → dst, each chunk when it is due; the end after what is before it
  function pipe(src, dst, w) {
    const q = [];
    let left = [], ended = false, timer = null;
    const pump = () => {
      timer = null;
      while (q.length && q[0].due <= performance.now()) dst.write(q.shift().b);
      while (left.length && q.length < AHEAD) { const b = left.shift(); q.push({ b, due: book(w, b.length) + set.delay }); }
      if (!left.length && src.isPaused() && !ended) src.resume();
      if (q.length) timer = setTimeout(pump, Math.max(0, q[0].due - performance.now()));
      else if (ended) dst.end();
    };
    src.on('data', (b) => {
      for (let i = 0; i < b.length; i += PACKET) left.push(b.subarray(i, i + PACKET));
      src.pause();
      if (!timer) pump();
    });
    src.on('end', () => { ended = true; if (!timer) pump(); });
    return () => clearTimeout(timer);
  }

  const srv = net.createServer({ allowHalfOpen: true }, (a) => {
    const b = net.connect({ port: to, host: '127.0.0.1', allowHalfOpen: true });
    a.setNoDelay(true); b.setNoDelay(true);
    const stops = [pipe(a, b, up), pipe(b, a, down)];
    const pair = { end() { for (const s of stops) s(); a.destroy(); b.destroy(); open.delete(pair); } };
    open.add(pair);
    for (const s of [a, b]) { s.on('error', pair.end); s.on('close', pair.end); }
  });
  await new Promise((ok, no) => { srv.once('error', no); srv.listen(port, '127.0.0.1', ok); });
  return {
    port, url: `http://127.0.0.1:${port}`,
    get down() { return down.bytes; }, get up() { return up.bytes; },
    slow({ kbit = 0, delay = 0 } = {}) { Object.assign(set, { kbit, delay }); },
    close() { for (const p of [...open]) p.end(); srv.close(); },
  };
}

module.exports = { slowLink };
