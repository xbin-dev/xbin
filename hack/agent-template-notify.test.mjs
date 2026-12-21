// hack/agent-template-notify.test.mjs — the agent template's notify_user
// card (D347): its family and glyph, its reading, and the outcome chip read
// from the backend's answer (_backend/notify.go notifyAnswer, whose words
// are pinned in notify_test.go TestNotifyUserAnswers — the strings below
// are those answers). One model module draws it in the web page and the
// native view (model/fold.js → model/tool-heads.js). Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';

installHooks();
const TPL = new URL('../builtin-templates/agent/', import.meta.url);
const T = await import(new URL('model/tool-heads.js', TPL).href);
const UI = (await import('node:fs')).readFileSync(new URL('native/ui.js', TPL), 'utf8');

const a = (o) => JSON.stringify(o);

test('notify_user is a card of its own: a bell, what it sent, and at what level', () => {
  assert.equal(T.family('notify_user'), 'notify');
  assert.equal(T.ICON.notify, 'bell', 'the web glyph');
  assert.match(UI, /notify: 'bell'/, 'the native view\'s glyph (native/ui.js FAMILY_ICON)');
  assert.equal(T.headline('notify_user', a({ title: 'ACME is below 100' })), 'Notify: ACME is below 100');
  assert.equal(T.headline('notify_user', a({ title: 'ACME is below 100', level: 'important' })), 'Notify (important): ACME is below 100');
  assert.equal(T.headline('notify_user', a({ title: 'x', summary: 'Tell Ada the price dropped' })), 'Tell Ada the price dropped', 'the summary heads it');
  assert.deepEqual(T.argsShown(a({ title: 'x', level: 'quiet', summary: 's' })), { title: 'x', level: 'quiet' }, 'the card lists what it sent');
});

test('its outcome says what was sent, to whom and at what level — the backend\'s every answer', () => {
  const cases = [
    ['Listed in alice\'s notifications as important. Opening it opens this conversation.', { text: 'important → alice', tone: 'ok' }],
    ['Listed in alice\'s notifications as normal. You asked important: their settings hold this agent\'s notifications to normal. Opening it opens this conversation.',
      { text: 'normal → alice', tone: '' }],
    ['Handed to xbin for alice: this xbind keeps no notification inbox and no levels. Opening it opens this conversation.',
      { text: 'push → alice', tone: 'ok' }],
    // a conversation kept from before D391 says "Sent to"
    ['Sent to alice as important. Opening it opens this conversation.', { text: 'important → alice', tone: 'ok' }],
    ['Sent to alice as normal. You asked important: their settings hold this agent\'s notifications to normal. Opening it opens this conversation.',
      { text: 'normal → alice', tone: '' }],
    ['Sent to alice as normal. You asked important: this conversation already sent 2 important notifications in the last hour (at most 2 an hour). Opening it opens this conversation.',
      { text: 'normal → alice', tone: '' }],
    ['Kept in alice\'s inbox as quiet: not pushed, not counted. You asked normal: you already sent 3 notifications this turn (at most 3 a turn). Opening it opens this conversation.',
      { text: 'quiet → alice', tone: '' }],
    ['Kept in alice\'s inbox as quiet: not pushed, not counted. Opening it opens this project.', { text: 'quiet → alice', tone: '' }],
    ['Sent to alice as a push to their phone: this xbind keeps no notification inbox and no levels. Opening it opens this conversation.',
      { text: 'push → alice', tone: 'ok' }],
    ['Not sent: alice has turned this agent\'s notifications off. Your answer stays in this conversation.', { text: 'not sent', tone: 'bad' }],
    ['Not sent: this xbind keeps no notification inbox, so a quiet notification has nowhere to go. Your answer stays in this conversation.',
      { text: 'not sent', tone: 'bad' }],
  ];
  for (const [answer, want] of cases) assert.deepEqual(T.outcome('notify_user', answer), want, answer);
  assert.equal(T.outcome('notify_user', '(running…)'), null, 'nothing while it goes out');
  assert.equal(T.outcome('notify_user', 'error: level is quiet, normal or important (not "urgent")'), null, 'an error is the card\'s error state');
});
