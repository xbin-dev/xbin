// model/app.js — the agent tile's model in one object, and the one place its
// parts are wired together: the open conversation (Session), your
// conversation list (ConvList), the Automations page (AutoPage), who you are
// (GET /me), the class for new asks (D116), what needs you, the halt switch,
// the composer's attachments and sending, and where you are — home, a
// conversation, the Automations page — all kept current by the one live
// stream. Both views drive it: agent.js on the web (lit) and a native view;
// neither keeps model state of its own. No lit, no DOM, no dialogs.
//
//   const app = createApp({ route: (hash) => …, visible: () => … });
//   app.on('*', () => paint());   // or the finer events below
//   app.start(); app.follow(address);
//
// Events (app.on(type, fn) → unsubscribe; '*' hears every one as fn(type, …args)):
//   change    the open conversation changed (batched per frame)
//   runs      the run list changed          list    the conversation list changed
//   autos     the Automations page changed  needs   GET /needs landed
//   me        GET /me landed                halt    the halt switch changed
//   class     the classes or your class for new asks changed (toolset: its lane, too)
//   toolset   the lane of your class        attach  an attachment chip changed
//   model     the model pick or the model list changed
//   sandboxes the sandbox list, the new chat's sandbox or a conversation's binding changed (app.sbx)
//   harness   the coding agents' catalog or your picks and settings changed (app.harness)
//   sending   a send started or settled (app.sending)
//   select(id)   a conversation is being opened (before it loads)
//   selected(id) …and is open
//   home      back home (no conversation, no page)
//   page      the Automations page (or the Projects page) opened
//   projects  the Projects page or the projects' data changed (app.projects)
//   error(e)  something the person should hear about failed
import { Session } from './session.js';
import { ConvList } from './conv-list.js';
import { AutoPage } from './auto.js';
import './auto-channels.js'; // registers the Channels kind
import './auto-triggers.js'; // …and Triggers
import * as actions from './actions.js';
import * as rules from './rules.js';
import * as router from './router.js';
import { HOME } from './home.js';
import * as classes from './classes.js';
import { createSandboxStore } from './sandbox-store.js';
import { homeOf } from './homes.js';
import { movedTo, followsMove } from './moves.js';
import { createHarnessStore } from './harness-store.js';
import { resolveClass } from './harness.js';
import { wireStart } from './harness-start.js';
import { createBoard } from './harness-board.js';
import { createProjects } from './projects.js';
import { createCI } from './ci.js';

/**
 * createApp builds the model.
 * @param {object} opts
 *   base       this backend's prefix (default /api/<xbin.self>)
 *   Session    the Session class to use (a view may add its own drawing: chat-view.js)
 *   AutoPage   the AutoPage class to use (automations.js asks before deleting)
 *   route(h)   keep the address: h is 'c=<id>', 'auto…' or '' (home) — the web writes the hash
 *   visible()  is the tile on screen (an unread conversation you look at is read);
 *              app.looked() once it is again
 *   frame(fn)  the repaint batcher (default: requestAnimationFrame)
 *   deltas     stream drafts as deltas (the native view; API.md "Deltas")
 *   page       read the open conversation in pages of this many messages (Session.loadOlder)…
 *   bytes      …weighing this at most
 *   counts     ask with the conversation list what each of its filters holds
 */
export function createApp(opts = {}) {
  const base = opts.base || `/api/${globalThis.xbin?.self ?? ''}`;
  const route = opts.route || (() => {});
  const visible = opts.visible || (() => true);
  const listeners = new Map();
  const emit = (type, ...args) => {
    for (const fn of [...(listeners.get(type) || [])]) fn(...args);
    for (const fn of [...(listeners.get('*') || [])]) fn(type, ...args);
  };
  let needsT = null, autosT = null, askedT = false;
  // the brake asked again (loadHalt, askHalt below): while it is pending, every haltAgain ms, haltTries times;
  // while it reads on and a run moves, at most once in haltGap ms
  const haltAgain = opts.haltAgain ?? 2000, haltMax = opts.haltTries ?? 15, haltGap = opts.haltGap ?? 1000;
  let haltT = null, haltTries = 0, haltAsked = 0, haltSoonT = null;

  const app = {
    base, actions, rules, router, HOME,
    me: { manager: true }, // an older backend has no /me: everything, as before
    classes: null,         // GET /classes ({classes, default}, model/classes.js listOf): what you may start a chat in
    classId: '',           // the class for NEW asks: your last pick, else the tile's default; a run keeps its own
    model: '',             // the model for NEW asks ('' = the agent's default): your last pick
    effort: '',            // the reasoning effort for the NEXT new ask ('' = the agent's default; D249): never remembered
    catalog: null,         // GET /models: the bound providers' models (the pickers)
    needs: [],
    asked: null,           // GET /asks/recent: what you asked last, as the new chat offers it again (null: not read)
    next: null,            // what the next new chat is asked with beside its words: {part() → an ask's fields, sent()}
    halted: false,
    haltPending: false,    // the brake reads on only until this partition has read the shared settings (loadHalt)
    draft: actions.draftKey(), // where the app uploads what is picked at home (API.md "Attachments")
    sel: null,             // the open conversation (a run id), null = home
    page: null,            // what the main pane shows with no conversation: null (home) | 'automations' | 'projects'
    sending: false,

    on(type, fn) {
      if (!listeners.has(type)) listeners.set(type, new Set());
      listeners.get(type).add(fn);
      return () => listeners.get(type).delete(fn);
    },
    emit,
    fail(e) { emit('error', e); },

    // root: the conversation the open run belongs to (a subagent's is its root's).
    get root() { const c = app.session.current(); return c ? (c.run.rootId || c.run.id) : null; },
    // place: where the composer is — the open run, or 'home' (a new ask).
    get place() { return app.sel == null ? 'home' : app.sel; },
    // toolset: the lane of your class for new asks ('private' | 'web') — what
    // the tool mode was before classes, and what older code reads.
    get toolset() { return classes.laneOf(classes.find(app.classes, app.classId)); },
    // newClassId: the class a new ask starts in — yours, or while a coding
    // agent answers new chats (app.harness), the class it resolves to: yours
    // if it allows it, else the first you may use that does (D147 §4.2.3).
    newClassId() { const h = app.harness.picked(); return (h && resolveClass(h, app.classId)) || app.classId; },

    // uploadTarget is where an app that uploads a picked file itself puts it
    // ({method, path}, {name} its name): into the open run, or at home into
    // the new ask's draft, which Send then sends (a held ask). A shared
    // conversation in a person's partition is the global instance's
    // (model/homes.js): its path asks xbind for it.
    uploadTarget() {
      const at = homeOf(app.sel) === 'global' ? '&xbin-partition=global' : '';
      return { method: 'PUT', path: app.sel == null ? `${base}/ask/upload?draft=${app.draft}&name={name}` : `${base}/runs/${app.sel}/upload?name={name}${at}` };
    },

    // --- start ------------------------------------------------------------

    // start loads what the tile shows first and opens the stream.
    start() {
      app.loadClasses();
      app.loadModelPref();
      app.loadModels();
      app.session.start().catch(() => {});
      app.loadMe().then(() => app.convs.load()).catch(() => {});
      app.loadHalt();
      app.loadNeeds();
      app.autos.loadSummary();
      app.projects.load().catch(() => {});
    },

    async loadMe() {
      try { app.me = await actions.me(); } catch { /* an older backend: everything, as before */ }
      emit('me');
    },
    async loadNeeds() {
      try { app.needs = await actions.needs(); } catch { app.needs = []; }
      emit('needs');
    },
    // loadAsked reads what you asked last (once; a new ask is put before them).
    async loadAsked() {
      if (askedT) return;
      askedT = true;
      try { app.asked = await actions.askedLately(); } catch { app.asked = []; } // (an older backend: none)
      emit('asked');
    },
    // loadHalt reads the brake. A person's partition that hasn't read the
    // shared settings yet answers on with `pending` (it fails closed: nothing
    // runs until they are read) — nobody halted the agent, so the switch
    // isn't HALTED for it, and the brake is asked again shortly, a bounded
    // number of times; after that it is shown as the backend says it.
    async loadHalt() {
      let r;
      try { r = await actions.getHalt(); } catch { return; }
      clearTimeout(haltT);
      const pending = !!(r.on && r.pending);
      if (!pending) haltTries = 0;
      app.haltPending = pending && haltTries < haltMax;
      app.halted = !!r.on && !app.haltPending;
      if (app.haltPending) {
        haltTries++;
        haltT = setTimeout(() => app.loadHalt(), haltAgain);
        haltT.unref?.();
      }
      emit('halt');
    },
    // askHalt: the brake is read again because it may have moved without
    // this page's doing — a run moved while the switch reads HALTED (nothing
    // runs under the brake: a message of the person's took it off at the
    // backend, or another manager did). At most one read in haltGap, and the
    // last ask of a burst is still answered.
    askHalt() {
      const wait = haltGap - (Date.now() - haltAsked);
      clearTimeout(haltSoonT);
      if (wait > 0) { haltSoonT = setTimeout(() => app.askHalt(), wait); haltSoonT.unref?.(); return; }
      haltAsked = Date.now();
      app.loadHalt();
    },
    // setHalt: one call, no confirm — during a runaway every dialog is another
    // second of spend. The undo is the same switch. Throws on failure.
    async setHalt(on) {
      await actions.setHalt(on);
      clearTimeout(haltT);
      haltTries = 0;
      app.halted = on;
      app.haltPending = false;
      emit('halt');
    },
    // loadClasses reads the classes you may start a chat in and your pick for
    // new ones (model/classes.js resolvePick: your pick, the lane you picked
    // before classes, the tile's default). Again after a manager saves them.
    async loadClasses() {
      const [list, pref] = await Promise.all([actions.classes().catch(() => null), actions.loadClassPref().catch(() => '')]);
      const legacy = pref ? '' : await actions.loadToolset().catch(() => '');
      app.setClasses(list, pref || app.classId, legacy);
    },
    // setClasses takes GET (or PUT) /classes' answer; your pick stays while
    // you may use it. When the classes changed, the open conversation's class
    // is read again (its badge and warning, what its sandboxes may be).
    setClasses(list, pref = app.classId, legacy = '') {
      const before = app.classes;
      app.classes = classes.listOf(list);
      app.classId = classes.resolvePick(app.classes, pref, legacy);
      emit('class');
      emit('toolset');
      if (before && JSON.stringify(before.classes) !== JSON.stringify(app.classes.classes)) app.sbx.classesChanged();
    },
    // pickClass: the class for your next new chats — remembered as your default.
    pickClass(id) {
      if (!classes.find(app.classes, id)) return;
      app.classId = id;
      actions.saveClassPref(id).catch(() => {});
      emit('class');
      emit('toolset');
    },
    // saveClasses: a manager's PUT /classes (model/classes.js savePlan); the
    // picker follows. Throws as actions.saveClasses does (e.status, e.mixed).
    async saveClasses(body) {
      const r = await actions.saveClasses(body);
      app.setClasses(r);
      return app.classes;
    },
    // toggleToolset: the old 🔒/🌐 toggle, kept for instances that call it —
    // it picks the internal or the web class.
    toggleToolset() { app.pickClass(app.toolset === 'web' ? 'internal' : 'web'); },
    async loadModelPref() {
      try { app.model = await actions.loadModelPref(); emit('model'); } catch { /* keep the default */ }
    },
    async loadModels() {
      try { app.catalog = await actions.modelCatalog(); } catch { app.catalog = { data: [], providers: [] }; }
      emit('model');
    },
    // pickModel: in an open conversation you may talk in, its model from the
    // next turn; at home, the next new chat's. Either way it becomes your
    // default for new chats. Throws when the conversation refuses it.
    async pickModel(ref) {
      const v = app.session.current();
      if (v && rules.access(v).talk) {
        await actions.setRunModel(v.run.rootId || v.run.id, ref);
        const stored = app.session.views.get(v.run.id); // current() is a merged copy
        if (stored) stored.config = { ...(stored.config || {}), pick: ref };
      }
      app.model = ref;
      actions.saveModelPref(ref).catch(() => {});
      emit('model');
    },
    // pickEffort: the reasoning effort (D249: a ladder word, 'default' for
    // the model's own) — in an open conversation you may talk in, from its
    // next turn; at home, the next new chat's only: a last choice is not
    // carried into new chats. Throws when the conversation refuses it.
    async pickEffort(level) {
      const v = app.session.current();
      if (v && rules.access(v).talk) {
        await actions.setRunEffort(v.run.rootId || v.run.id, level);
        const stored = app.session.views.get(v.run.id);
        if (stored) stored.config = { ...(stored.config || {}), effort: level };
      } else if (!v) {
        app.effort = level;
      }
      emit('model');
    },

    // --- where you are -------------------------------------------------------------

    // A select another one took over while it read (a move followed
    // meanwhile: an un-shared hosted conversation moves on at once) ends
    // there — its failure doesn't send the page home from the newer one.
    async select(id) {
      if (id == null) return app.home();
      const n = +id;
      app.sel = n;
      app.page = null;
      emit('select', n);
      try { await app.session.select(n); } catch (e) {
        if (app.sel !== n) return;
        const to = await movedTo(n); // a shared one that moved to your own space since (model/moves.js)
        if (app.sel !== n) return;
        if (to) return app.select(to);
        app.fail(e);
        return app.home();
      }
      if (app.sel !== n) return;
      route(router.convHash(app.sel));
      const root = app.root;
      if (root != null) app.convs.read(root);
      emit('selected', app.sel);
    },

    home() {
      app.page = null;
      app.sel = null;
      app.session.select(null);
      route('');
      app.loadNeeds();
      emit('home');
    },

    // openAutomations shows the Automations page (one automation's, with kind/id).
    async openAutomations(kind, id) {
      app.home();
      app.page = 'automations';
      route(router.autoHash(kind, id));
      // what is open is so now, before the read — the page is drawn already, and what a person does on it meanwhile
      // (Back, a new schedule's form) is theirs to keep (the reset used to close it when the read landed)
      app.autos.enter(kind, +id);
      await app.autos.load();
      if (kind && app.autos.item() && app.autos.open.kind === kind && app.autos.open.id === +id) app.autos.seen(kind, +id);
      emit('page');
    },

    // openProjects shows the Projects page (one project's, with pid).
    async openProjects(pid) {
      app.home();
      app.page = 'projects';
      route(router.projHash(pid ?? null));
      emit('page');
      await Promise.all([app.projects.load(), app.projects.open(pid ?? null)]);
    },

    // follow goes where an address says (a hash, a deep link's fragment).
    follow(address) {
      const to = router.parse(address);
      if (to.conv != null && to.conv !== app.sel) return app.select(to.conv);
      if (to.join) return app.join(to.join);
      if (to.auto && app.page !== 'automations') return app.openAutomations(to.auto.kind, to.auto.id);
      if (to.proj && (app.page !== 'projects' || app.projects.opened !== to.proj.id)) return app.openProjects(to.proj.id);
      return Promise.resolve();
    },

    // join redeems an invite link (#join=… — an address, or pasted text).
    async join(text) {
      try {
        const r = await actions.joinFrom(text);
        if (r) { await app.convs.load(); app.select(r.runId); }
      } catch (e) { app.fail(e); }
    },

    // --- talking ----------------------------------------------------------------------

    // ask starts a conversation from the "new chat with options" form
    // ({text, title, system, class}) and opens it — a legacy {toolset} alone
    // still names its lane. Throws on failure.
    async ask(body) {
      const cls = body.class != null || body.toolset == null ? classOf(body.class || undefined) : {};
      const run = await asking({ ...cls, ...picked(cls.class || ''), ...body });
      app.session.runs.set(run.id, run);
      await app.select(run.id);
      return run;
    },

    // send is the composer's Send. At home it starts a conversation (with
    // attachments: created held, uploaded into, then sent — or, when the app
    // already uploaded them into the draft, the draft is sent); in a
    // conversation it is a message — queued while the run works, delivered
    // at its next step. clear() empties the view's text box once the text is
    // on its way — a refused ask keeps it. Only the chips of where you are go
    // (Attachments.here). opts.interrupt: a coding harness's running turn is
    // interrupted first (ignored elsewhere, D147 §4.2.10).
    async send(text, clear = () => {}, opts = {}) {
      if (app.sending) return;
      const t = String(text ?? '').trim();
      const att = app.attach;
      const place = app.place;
      const items = att.here(place);
      if (!t && !items.length) return;
      if (att.tooBig(place)) return app.fail(new Error('Remove the files that are too large first.'));
      app.sending = true;
      emit('sending');
      try {
        if (app.sel == null && items.some((a) => a.at === 'home')) {
          // the app uploaded them into the draft already: send it
          let run;
          try {
            run = await asking({ text: t, ...newAsk(), draft: app.draft, files: items.map((a) => a.path) });
          } catch (e) {
            // the draft is gone (sent from elsewhere, or expired): those chips can't go
            if (/attach them again/.test(e.message)) { att.clear('home'); app.draft = actions.draftKey(); emit('attach'); }
            throw e;
          }
          clear(); att.clear('home');
          app.draft = actions.draftKey();
          app.session.runs.set(run.id, run);
          await app.select(run.id);
          return;
        }
        if (app.sel == null) {
          if (!items.length) {
            const run = await asking({ text: t, ...newAsk() });
            clear();
            app.session.runs.set(run.id, run);
            await app.select(run.id);
            return;
          }
          // With attachments there is no run to upload into yet: create it held
          // (no message, no drive), upload, then send the message into it.
          const title = t || items.map((a) => a.name).join(', ');
          const run = await asking({ text: title, ...newAsk(), hold: true });
          try {
            const files = await att.upload(base, run.id, place);
            await actions.message(run.id, { text: t, files });
          } catch (e) {
            // Don't leave an empty run behind; its uploads go with it, so the
            // chips must upload again next time.
            await actions.deleteRun(run.id).catch(() => {});
            att.unupload();
            throw e;
          }
          clear(); att.clear(place);
          app.session.runs.set(run.id, run);
          await app.select(run.id);
          return;
        }
        const files = items.length ? await att.upload(base, app.sel, place) : undefined;
        await app.session.send(t, files, opts);
        clear(); att.clear(place);
      } catch (e) {
        app.fail(e);
      } finally {
        app.sending = false;
        emit('sending');
      }
    },

    // stop interrupts the open run; what was still queued comes back as text
    // for the composer. Throws on failure.
    async stop() { return actions.returnedText(await app.session.stop()); },

    // --- the stream ----------------------------------------------------------------------

    // looked: what is open is in front of you: read, when it isn't (what came
    // while the tile was out of sight waits for this).
    looked() {
      const r = app.root != null && visible() ? app.convs.find(app.root) : null;
      if (r && r.unread) app.convs.read(app.root);
    },

    // event sees every stream event: the list keeps itself current, and the
    // conversation you are looking at stays read.
    event(ev) {
      app.convs.apply(ev);
      if (app.halted && (ev.type === 'run' || ev.type === 'message' || ev.type === 'step')) app.askHalt();
      if (ev.type === 'run') app.sbx.fromEvent(ev);
      app.board.take(ev); // the Coding agents board (model/harness-board.js)
      app.projects.take(ev); // Projects: a `project` event (model/projects.js)
      app.ci.take(ev); // CI in the conversation: a `ci` event (model/ci.js)
      if (ev.type === 'revoked' && ev.run === app.root) {
        app.home();
        globalThis.xbin?.notify?.('info', 'That conversation is no longer shared with you.');
      }
      if (ev.type === 'run' && ev.run === ev.root) {
        const r = app.convs.find(ev.run);
        if (r && r.unread && ev.run === app.root) app.looked();
        if (app.sel == null) { clearTimeout(needsT); needsT = setTimeout(() => app.loadNeeds(), 300); }
      }
      // a CI result or a task's change: a pull request that passed CI joins Needs you (reason review)
      if ((ev.type === 'ci' || ev.type === 'project') && app.sel == null) { clearTimeout(needsT); needsT = setTimeout(() => app.loadNeeds(), 300); }
      if (ev.type === 'automation' || (ev.type === 'run' && ev.run === ev.root && ['schedule', 'watcher', 'channel', 'trigger'].includes((ev.data || {}).origin))) {
        clearTimeout(autosT);
        autosT = setTimeout(() => (app.page ? app.autos.load() : app.autos.loadSummary()), 300);
      }
    },
  };

  const S = opts.Session || Session;
  const A = opts.AutoPage || AutoPage;
  const followed = new Set(); // the conversations this page followed a move into (gone, below)
  const lostOnce = new Set(); // the conversations read again because their stream said they were no more (lost, below)
  app.session = new S(base, {
    change: () => emit('change'),
    runs: () => emit('runs'),
    // yours, moved to your own space: followed there (model/moves.js). A
    // conversation this page followed a move into is yours whatever the
    // page has read of it: an un-shared hosted one comes back to the shared
    // instance and moves on into your own space at once — often before its
    // summary there reached the page, which then went home instead
    gone: (id, to, row) => {
      const mine = row || (followed.has(Number(id)) ? { owner: app.me?.user } : null);
      if (!followsMove(id, to, mine, app.me?.user)) return app.home();
      followed.add(Number(to));
      return app.select(to);
    },
    // lost: the open conversation's stream says it is no more — it was
    // deleted or moved on before the stream was listening, so no `run` event
    // said where (an un-shared hosted one is back at the shared instance and
    // moves on into its owner's own space at once). Reading it again finds
    // out: select() follows a move, or goes home. Once per conversation: a
    // view that reads while its stream doesn't is not asked in a loop.
    lost: (id) => {
      const n = Number(id);
      if (app.sel !== n || lostOnce.has(n)) return;
      lostOnce.add(n);
      app.select(n);
    },
    event: (ev) => app.event(ev),
    reset: () => { app.convs.load().catch(() => {}); app.loadNeeds(); app.board.reset(); },
    frame: opts.frame,
  }, { deltas: opts.deltas, page: opts.page, bytes: opts.bytes });
  // picked: a new ask's model — only when you picked one (none = the agent's
  // default) — and its sandbox, while the ask's class has the sandbox toolset
  // (D115; app.sbx.pick). No class read yet: no sandbox. A coding agent
  // picked to answer (app.harness) goes with it, and the model is its option.
  const picked = (cls = app.newClassId()) => {
    const h = app.harness.askPart();
    return { ...(app.model && !h.harness ? { model: app.model } : {}), ...(app.effort && !h.harness ? { effort: app.effort } : {}),
      ...(cls ? app.sbx.askPart(cls) : {}), ...h };
  };
  // asking: POST /ask — one refused for the sandbox it named drops that pick
  // and says so (app.sbx.refused), so the next ask isn't refused the same way.
  const asking = async (body) => {
    let run;
    try { run = await actions.ask(body); } catch (e) { if (body.sandbox) app.sbx.refused(e); throw e; }
    app.next?.sent?.();
    if (app.asked && body.text) app.asked = [{ text: body.text }, ...app.asked.filter((a) => a.text !== body.text)].slice(0, 3);
    if (body.effort) { app.effort = ''; emit('model'); } // the next new chat starts at the default again (D249)
    return run;
  };
  // classOf: a new ask's class (yours, unless the form named one) and, beside
  // it, its lane as the legacy toolset; nothing before the classes are read
  // (the backend then gives the caller's default).
  const classOf = (id = app.newClassId()) => {
    const c = classes.find(app.classes, id);
    return c ? { class: c.id, toolset: classes.laneOf(c) } : {};
  };
  // newAsk: what a message sent at home starts a conversation with: your picks, and what the view was told beside its
  // words (app.next). Taken once: the next one is plain again.
  const newAsk = () => {
    const o = (app.next && app.next.part && app.next.part()) || {};
    const cls = classOf(o.class || undefined);
    return { ...cls, ...picked(cls.class), ...o };
  };
  app.convs = new ConvList({ change: () => { app.session.homes?.(); emit('list'); }, epoch: () => app.me.epochMs || 0, counts: !!opts.counts });
  app.session.wantGlobalList = () => app.convs.wantsGlobal(); // model/homes.js: the shared space's stream, while the list shows its rows
  // The Automations page; its route() keeps the address of what is open there.
  app.autos = new A({
    change: () => emit('autos'),
    select: (id) => app.select(id),
    me: () => app.me,
    route: (kind, id) => { if (app.page === 'automations') route(router.autoHash(kind, id)); },
    classes: () => app.classes, // what an automation's form offers (D116)
  });
  app.attach = new actions.Attachments({ change: () => emit('attach') });
  // the coding sandboxes (D115): the list, the new chat's pick, binding (model/sandbox-store.js)
  app.sbx = createSandboxStore(app);
  // coding harnesses (D147): the catalog, your picks and settings, a harness run's calls
  app.harness = createHarnessStore(app);
  wireStart(app); // …and the sandbox a new chat with one starts in (model/harness-start.js)
  // the Coding agents board: the coding agents in the open tree, or at home yours at work (model/harness-board.js)
  app.board = createBoard(app);
  // Projects: the page, a project's board and settings, the new-project form (model/projects.js)
  app.projects = createProjects(app, { route: (pid) => { if (app.page === 'projects') route(router.projHash(pid)); } });
  app.ci = createCI(app); // CI in the conversation: watches, the chip, the dock's runs and jobs, logs (model/ci.js)
  app.session.ui.act.select = (id) => app.select(id);
  app.session.ui.me = () => app.me.user;
  app.session.ui.who = () => app.me;
  return app;
}
