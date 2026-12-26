// model/project-seen.js — how far a person has read each project's feed (the
// app's: a project with news is marked in the list, what is new in its feed).
// Kept per person in xbind's prefs ({"<pid>": the newest event's id}); a
// project never looked at has no mark, and gets its place at the first look:
// what happened before that is no news. Emits `projects`. No lit, no DOM.
//
//   const s = projectSeen(app);     // one per app, made on first use
//   s.of(pid) → the event's id last seen (0: never)
//   s.look(pid, id)                 the feed was shown with event id its newest
//   s.start(list)                   projects seen for the first time (GET /projects' `last`)
const KEY = '/api/xbin/prefs/project-seen';
const WAIT = 1200; // looking through the feed writes once

class Seen {
  constructor(app) {
    this.app = app;
    this.at = new Map();
    this.loaded = false;
    this.timer = null;
    this.reading = null;
  }

  of(pid) { this.read(); return this.at.get(+pid) || 0; }

  // read: once, at the first question. What was looked at meanwhile stands.
  read() {
    this.reading ||= (async () => {
      try {
        const r = await globalThis.xbin.fetch(KEY);
        const v = r.ok ? await r.json() : null;
        if (v && typeof v === 'object') for (const [k, id] of Object.entries(v)) if (+k && +id > (this.at.get(+k) || 0)) this.at.set(+k, +id);
      } catch { /* no prefs: nothing is marked */ }
      this.loaded = true;
      if (this.pending) this.start(this.pending);
      this.app.emit('projects');
    })();
    return this.reading;
  }

  // start: a project never seen gets its place now, so that only what comes after is new
  start(list) {
    if (!this.loaded) { this.pending = list; this.read(); return; }
    this.pending = null;
    let moved = false;
    for (const p of list || []) if (p.last && p.last.id && !this.at.has(+p.id)) { this.at.set(+p.id, p.last.id); moved = true; }
    if (moved) this.save();
  }

  look(pid, id) {
    if (!id || id <= (this.at.get(+pid) || 0)) return;
    this.at.set(+pid, +id);
    this.save();
    this.app.emit('projects');
  }

  save() {
    clearTimeout(this.timer);
    this.timer = setTimeout(async () => {
      await this.read();
      const body = JSON.stringify(Object.fromEntries([...this.at].slice(-300)));
      Promise.resolve().then(() => globalThis.xbin.fetch(KEY, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body })).catch(() => {});
    }, WAIT);
  }
}

/** projectSeen(app): the app's store, made on first use. */
export function projectSeen(app) {
  if (!app.projSeen) app.projSeen = new Seen(app);
  return app.projSeen;
}
