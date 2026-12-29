// model/asks.js — questions to the backend that may be given up (file-view.js
// and what it shows, D442). To open a large document takes the backend's time,
// memory and a place in its line (_backend/docroom.go), so a view that is
// closed, or shows something else by now, says that it doesn't wait any more.
// Pure: no DOM, no calls.
//
//   makeAsks() → {one(about), drop(about), end()}
//     one(about)   the signal of a question about that; the one before it about
//                  the same is given up
//     drop(about)  that one isn't needed any more; end(): none of them is
//   dropped(e)     was it given up? That is no error, and nothing is said of it
export function makeAsks() {
  const of = new Map(); // what it is about → its AbortController
  const drop = (about) => { of.get(about)?.abort(); of.delete(about); };
  return {
    one(about = '') { drop(about); const c = new AbortController(); of.set(about, c); return c.signal; },
    drop,
    end() { for (const c of of.values()) c.abort(); of.clear(); },
  };
}

export const dropped = (e) => !!e && e.name === 'AbortError';
