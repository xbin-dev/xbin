// native-features.js — what the native view (native.js, native/) implements,
// by feature key (model/features.js), and where. The web view's is
// web-features.js; hack/coding-sandbox-ui.test.mjs holds both against the
// registry. Side-effect free: import it anywhere.
export const IMPLEMENTS = {
  'ops.list': 'native/boxes.js — listScreen, the chip All (model/boxes.js all, sections)',
  'ops.facts': 'native/boxes.js — the row (state and why, whose, memory, last use); native/box.js — boxScreen (every fact)',
  'ops.lifecycle': 'native/boxes.js — start, stop: a swipe, and boxScreen\'s foot (native/box.js)',
  'ops.delete': 'native/boxes.js — remove: a swipe, boxScreen\'s menu (native/box.js), confirmed',
  'ops.snapshots': 'native/box.js — snapsScreen (delete confirmed); native/sheets.js — snapshot',
  'ops.snapshots.restore': 'native/box.js — snapsScreen, Go back to it, confirmed',
  'ops.shares': 'native/box.js — people(): shown; no control unless it is yours',
  'ops.usage': 'native/settings.js — usageScreen (model/boxes.js usageMeters)',
  'ops.orphans': 'native/boxes.js — orphans, under All, confirmed',
  'ops.backend': 'native/settings.js — hostScreen (model/ops.js backendInfo); native/boxes.js — trouble',
  'ops.ports': 'native/box.js — portsScreen (app.portsOf, app.probePort)',

  'images.list': 'native/images.js — imagesScreen (model/ops.js imageRows)',
  'images.build': 'native/images.js — a swipe and imageScreen\'s foot (model/edit.js buildWord; the kept build)',
  'images.log': 'native/images.js — imageScreen Last build',
  'images.edit': 'native/sheets.js — image (model/edit.js imageDraft, saveImage)',
  'images.remove': 'native/images.js — remove: at once, with Undo (nothing but the setting goes)',
  'images.sudo': 'native/sheets.js — image\'s toggle; native/images.js — imageScreen Sudo and why it does nothing; native/box.js — Isolation',

  'settings.mode': 'native/settings.js — Isolation, applied at once, with Undo (model/ops.js modeInfo)',
  'settings.egress': 'native/settings.js — Networks (an unbound one\'s command is copied by a tap)',
  'settings.sizes': 'native/settings.js — Sizes; native/sheets.js — size (model/edit.js saveSize)',
  'settings.quotas': 'native/settings.js — Quotas; native/sheets.js — quota (model/edit.js saveQuota)',
  'settings.advanced': 'native/settings.js — New sandboxes, Mounts; native/sheets.js — layout, mount (model/ops.js parseMount)',

  'mine.list': 'native/boxes.js — listScreen (model/boxes.js all, sections)',
  'mine.create': 'native/sheets.js — create (model/mine.js createForm)',
  'mine.lifecycle': 'native/boxes.js — start, stop (asks only when something runs in it), remove (confirmed); native/box.js — the foot',
  'mine.shares': 'native/box.js — people(); native/sheets.js — share',
  'mine.visibility': 'native/box.js — people(): Who may use it',
  'mine.ports': 'native/box.js — portsScreen',
  'mine.now': 'native/box.js — running() (model/boxes.js execRows)',
  'mine.usage': 'native/box.js — figures() (model/boxes.js cpu, memory, disk, usageSeries); native/boxes.js — the row',

  'files.browse': 'native/files.js — filesScreen (a pushed screen per directory; model/mine.js fileRows)',
  'files.view': 'native/files.js — fileScreen; a picture, a document, a film: the app\'s viewer',
  'files.download': 'native/files.js — download (xbin.native.share with the file)',
  'files.upload': 'native/files.js — Add files (a button\'s attach: Photos, camera, scan, Files)',
  'files.mkdir': 'native/sheets.js — mkdir',
  'files.remove': 'native/files.js — a swipe, confirmed',

  'term.open': 'native/term.js — openTerminal, termScreen (the app\'s terminal, attached to a tty exec: model/mine.js attachSrc)',
  'term.end': 'native/term.js — End, and leave() when the person goes back (native.js pop)',

  'state.errors': 'native/ui.js — fail(), act(), banner(): on the screen on top; native/boxes.js — trouble',
  'state.reader': 'native.js — layout(): the sandboxes alone, no Images, no Settings, no All',
  'state.readonly': 'native/boxes.js — Read only, no New sandbox, no swipe that changes; native/box.js — Files saying why, no Terminal; native/files.js — no Add, no Remove (model/mine.js myRows)',
  'state.refresh': 'native.js — a pull, the backend\'s changed signal, and every 20 s (3 s while something is on its way) on screen',
  'state.card': 'native/card.js — the card (GET /card, _backend/card.go), its actions calling /sbx/sandboxes/{id}/start|stop and opening the addresses below',
  'state.search': 'native/boxes.js — listScreen\'s search (model/boxes.js shown)',
  'state.kept': 'native.js — app.restore from xbin.native.store; native/card.js — peekCached',
  'state.links': 'native.js — go(): #mine, #mine=<id>, #ops, #ops=<id>, #images, #settings, #new, at start and on hashchange',
};
