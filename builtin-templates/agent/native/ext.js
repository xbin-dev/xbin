// native/ext.js — the native view's seams (model/ext.js): where a feature
// module draws into the conversation, its toolbar, menu and composer, the
// new-chat sheet and pushed screens without editing native/main.js or
// native/chat.js. Register from a module native/harness-all.js imports:
//
//   import { ext } from './ext.js';
//   ext.register({ block: (b, depth) => …, screen: (s) => … });
//
// Each hook answers an xb-native template (or null: not mine).
//   block(b, depth)  a transcript block (model/fold.js) drawn your way; the
//                    first answer replaces the built-in one (native/chat.js)
//   end(v, s)        after the transcript's rows (s = Session.shown()), before
//                    the built-in approval, question and activity line. A
//                    harness park (run.pendingState.harness) is left to these
//                    hooks: while any answers, the built-in approval and
//                    question are not drawn for it
//   waits(w, v)      what waits for the person, docked over the composer
//                    (native/dock.js): w is one of model/waits.js waitsOf (a
//                    coding agent's park: kind permission, question, login);
//                    the first answer is drawn. In an app that docks, `end`
//                    draws no park
//   line(b, o)       a call or a subagent among the steps of a turn, on one
//                    line (native/rows.js): the first answer replaces it
//   body(b)          what a call's line holds once it is open (after its name)
//   full(b)          what its ↗ does: a function
//   context(v)       a coding agent's figures for the details (native/
//                    details.js): {share, figures, known, open()}
//   toolbar(v)       buttons in the conversation's bar (v the open view): only
//                    what is worth one — a phone's holds two items
//   controls(v, {fold}) what the next message goes to (v null at home), in
//                    the composer's own row (native/head.js controlsTpl):
//                    pickers and menus; fold: in the ⋯ of a phone whose app
//                    has no such row — menus and native/pick.js choices only
//   gauge(v)         a button with a `gauge` at that row's end: how full the
//                    context is
//   pins(v)          lines over the transcript ({key, icon, title, tap, …}:
//                    native/head.js pinsTpl)
//   subtitle(v)      words for the conversation's subtitle (a string; after its
//                    chain, before its state)
//   menu(v, t)       items in the conversation's ⋯ menu (t = rules.topBar(v)):
//                    {open, act, end} — what opens a place of it, what is done
//                    to it, what ends something — or a template, an act
//   main(before)     items in the main ⋯ menu (the conversation list's bar);
//                    before() runs first when one is tapped. What is a place
//                    of its own (Projects, Agents: below) answers only while
//                    nav.js tabbed() is false: an app from before the places
//   composer(v, t)   {placeholder?, slash?: [{name, hint, description}],
//                    tpl?()} — the last placeholder given wins, the slash
//                    commands add up, tpl() draws buttons into the composer
//                    (v null at home)
//   newChat(f)       {tpl(), body()} — tpl() draws a section of the new-chat
//                    sheet (f its form: keep your field's value in it),
//                    body() is merged into the POST /ask it sends
//   screen(s)        a pushed screen (ui.stack entry s = {kind, …}) of a kind
//                    native/tools.js doesn't know — push({kind: 'mine', …})
//   task(s)          sections at the end of the Task screen (s = {kind: 'task', run})
//   drawer(close)    an app from before the places alone: sections at the top
//                    of your conversations — Mine, not
//                    while searching, below the scope and above Pinned (D209;
//                    a row answered alone stands in the list as it is). The
//                    list is the stack's root since D190: the name is from
//                    its drawer days
//   dock(v)          sections of the Coding agents screen after the coding
//                    agents: {key, title, badge?, tpl()} (native/harness-board.js)
//   card(task)       words on a project board's task row (task a TaskView)
//   childStatus(r)   words after a coding agent row's status (r the child run)
//   drawn()          after each draw, the stack as drawn (native/nav.js): a
//                    module notices which of its screens is on top — and when
//                    none is (popped, covered), stops what it does for it
//
// The root is four places (D424: model/places.js, native/places.js): Chats,
// Projects, Automations, Agents — a phone's bar of tabs, a wide screen's
// chips. A place's first screen is an entry like any other, with
// `first: true` ({kind: 'projects', first: true}): drawn by the module that
// draws its kind (screen(s), native/auto.js autoScreens), which puts
// `${placesTpl()}` (native/places.js) first in it, before anything else:
// nothing on a phone. What it pushes (push(entry)) covers the bar. Its badge
// is model/places.js placesOf's. nav.go(key) brings a place in front.
//
// Their call sites: drawer in native/convs.js (native/projects.js: Projects), dock in native/harness-board.js,
// card in native/projects.js (the board), childStatus in native/harness-child.js, drawn in native/main.js
// (native/project-status.js: a project's overview read again while it shows).
import { makeExt } from '../model/ext.js';

export const ext = makeExt({ block: 'first', line: 'first', body: 'first', full: 'first', waits: 'first', context: 'first', end: 'all', toolbar: 'all', controls: 'all', gauge: 'all', pins: 'all', subtitle: 'all', menu: 'all', main: 'all', composer: 'all', newChat: 'all', screen: 'first', task: 'all',
  drawer: 'all', dock: 'all', card: 'all', childStatus: 'all', drawn: 'each' });
