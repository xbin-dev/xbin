// hack/import-signin.test.mjs — unit tests for web/import-signin.js (D296),
// run by `make js-test`: every row of ui-2.md's tables — the form a refusal
// offers (token, ssh), a refused sign-in, the vault's sentences, who sees
// the workspace choice, the key box's words for each key type and host, the
// Source section's Sign-in row in every state for a tile manager, a
// workspace admin and a person who reads, the admin console's rows — and
// the request bodies: the secret in a token's alone, never in a key's.
process.env.TZ = 'UTC';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as S from '../web/import-signin.js';
import * as M from '../web/import-model.js';

const NOW = Date.parse('2026-12-07T12:00:00Z');
const H = 3600 * 1000, D = 24 * H;
const need = (kind, host = 'github.com', prefix = 'acme/private') => ({ host, prefix, kinds: [kind] });
const tokenSg = { id: 'sg_aa11bb22cc33', kind: 'token', scope: 'tile', host: 'github.com', username: 'ana' };
const rsaSg = { id: 'sg_bb22cc33dd44', kind: 'ssh', scope: 'tile', host: 'github.com', keyType: 'rsa4096', fingerprint: 'SHA256:k' };
const pqSg = { id: 'sg_cc33dd44ee55', kind: 'ssh', scope: 'tile', host: 'codeberg.org', keyType: 'mldsa44-ed25519', fingerprint: 'SHA256:p' };
const wsSg = { id: 'sg_dd44ee55ff66', kind: 'token', scope: 'workspace', host: 'github.com', username: 'deploy-bot' };
const item = (extra = {}, can = { check: true, update: true, settings: true }) => ({ tile: 'apps/cal', import: { spec: 'github.com/acme/private/cal', url: 'https://github.com/acme/private' },
  state: { check: {} }, can, ...extra });
const failed = (signin, error) => ({ state: { check: { error, signin } } });
const ids = (r) => (r?.actions || []).map((a) => a.id);

test('a refusal offers the form of the kind its address takes', () => {
  assert.deepEqual(S.offerOf({ needsSignIn: need('token') }), { kind: 'token', host: 'github.com', prefix: 'acme/private' });
  assert.deepEqual(S.offerOf({ needsSignIn: need('ssh', 'git.corp.example', 'tiles') }), { kind: 'ssh', host: 'git.corp.example', prefix: 'tiles' });
  assert.equal(S.offerOf({ error: 'not here' }), null);
  assert.equal(S.offerOf({ needsSignIn: { host: 'x', kinds: [] } }), null);
  assert.equal(S.offerOf(null), null);
  // a refusal that sent one: the one refused, by its metadata
  assert.deepEqual(S.refusedOf({ signin: tokenSg }), tokenSg);
  assert.equal(S.refusedOf({ signin: 'sg_x' }), null);
  assert.equal(S.hostKeyChanged({ refusal: 'host-key' }), true);
  assert.equal(S.unavailable({ refusal: 'signin-unavailable' }), true);
  assert.equal(S.unavailable({ refusal: 'vault-sealed' }), true);
  assert.equal(S.unavailable({ refusal: 'unreachable' }), false);
});

test('the look-up\'s answer keeps what a sign-in would mend (import-model answerOf)', () => {
  const body = { error: 'github.com/acme/private can\'t be read.', refusal: 'unreachable', needsSignIn: need('token'), signin: tokenSg, marker: 'private-host', host: '127.0.0.1' };
  const s = M.answerOf({ status: 502, body });
  assert.equal(s.state, 'error');
  assert.deepEqual(s.needsSignIn, need('token'));
  assert.deepEqual(s.signin, tokenSg);
  assert.equal(s.refusal, 'unreachable');
  assert.equal(s.marker, 'private-host'); // both on one answer (D295, D296)
  assert.equal(s.host, '127.0.0.1');
  const plain = M.answerOf({ status: 502, body: { error: 'no' } });
  assert.ok(!('needsSignIn' in plain) && !('signin' in plain) && !('refusal' in plain));
});

test('Use it for: this tile for everyone; every import from the owner for a workspace admin alone', () => {
  const o = S.offerOf({ needsSignIn: need('token') });
  assert.deepEqual(S.scopeChoices(o, {}).map((c) => [c.value, c.label]), [['draft', 'this tile']]);
  assert.deepEqual(S.scopeChoices(o, { tile: true }).map((c) => c.value), ['tile']);
  const a = S.scopeChoices(o, { admin: true });
  assert.deepEqual(a.map((c) => [c.value, c.label]), [['draft', 'this tile'], ['workspace', 'every import from github.com/acme']]);
  assert.equal(a[1].says, 'Anyone who may import a tile here can then import from github.com/acme.');
  // a repository at the host's top: the host alone; a subgroup's: its first part
  assert.equal(S.ownerPlace({ host: 'git.corp.example', prefix: 'tiles' }), 'git.corp.example');
  assert.equal(S.ownerPlace({ host: 'gitlab.com', prefix: 'group/sub/repo' }), 'gitlab.com/group');
  assert.equal(S.ownerPlace({ host: '127.0.0.1:8443', prefix: 'acme/private' }), '127.0.0.1:8443/acme');
});

test('the vault: its sentence in the form\'s place, and the Source section\'s', () => {
  assert.equal(S.vaultSaid('open'), '');
  assert.equal(S.vaultSaid('plaintext'), '');
  assert.equal(S.vaultSaid(''), '');
  assert.match(S.vaultSaid('sealed'), /^The workspace vault is sealed: a workspace admin unseals it \(bx vault unseal, or the admin console\) before a sign-in can be made\.$/);
  assert.match(S.vaultSaid('locked'), /^The workspace vault isn't set up yet/);
  assert.equal(S.VAULT.row, 'The vault is sealed: updates can\'t sign in until an admin unseals it.');
  assert.equal(S.addDisabled('sealed'), S.VAULT.sealed);
  assert.equal(S.addDisabled('open'), '');
});

test('key type words, and why a key isn\'t post-quantum', () => {
  assert.equal(S.keyTypeText('rsa4096'), 'RSA 4096');
  assert.equal(S.keyTypeText('mldsa44-ed25519'), 'Post-quantum (ML-DSA-44 with Ed25519)');
  assert.equal(S.kindText(rsaSg), 'SSH key, RSA 4096');
  assert.equal(S.kindText(pqSg), 'SSH key, post-quantum');
  assert.equal(S.kindText(tokenSg), 'Token, as ana');
  assert.equal(S.kindText({ kind: 'token' }), 'Token');
  const rsa = S.keyView({ ...rsaSg, publicKey: 'ssh-rsa AAAAB3Nza xbin-import', why: 'github.com does not accept post-quantum keys yet',
    hostKeys: [{ type: 'ssh-ed25519', fingerprint: 'SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU' }] });
  assert.equal(rsa.type, 'RSA 4096');
  assert.equal(rsa.why, 'github.com does not accept post-quantum keys yet.'); // a host's name keeps its case
  assert.equal(rsa.lead, 'Add this key where the repository\'s access is set (on GitHub: Settings, Deploy keys), then look again.');
  assert.deepEqual(rsa.hostKeys, [{ fingerprint: 'SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU', type: 'Ed25519' }]);
  assert.equal(rsa.compare, 'Compare it with the one the host publishes.');
  assert.equal(S.keyView({ ...rsaSg, publicKey: 'x', why: 'this server\'s ssh is older than 10.6' }).why, 'This server\'s ssh is older than 10.6.');
  const pq = S.keyView({ ...pqSg, publicKey: 'ssh-mldsa44-ed25519 AAAA xbin-import', why: 'ignored', hostKeys: [{ type: 'ssh-ed25519', fingerprint: 'a' }, { type: 'ssh-rsa', fingerprint: 'b' }] });
  assert.equal(pq.type, 'Post-quantum (ML-DSA-44 with Ed25519)');
  assert.equal(pq.why, ''); // no "why" for a post-quantum key
  assert.equal(pq.compare, 'Compare them with the ones the host publishes.');
  assert.equal(pq.lead, 'Add this key where the repository\'s access is set (on Codeberg: Settings, Deploy keys), then look again.');
  assert.equal(S.keyView({ kind: 'ssh' }), null);
});

test('where a key is added: named for the hosts we know, generic elsewhere, never a link', () => {
  assert.match(S.addKeyLine('gitlab.com'), /\(on GitLab: Settings, Repository, Deploy keys\)/);
  assert.match(S.addKeyLine('bitbucket.org'), /\(on Bitbucket: Repository settings, Access keys\)/);
  assert.match(S.addKeyLine('GitHub.com'), /\(on GitHub: Settings, Deploy keys\)/);
  assert.equal(S.addKeyLine('git.corp.example'), 'Add this key where the repository\'s access is set (a deploy key of the repository, or a key of a user who can read it), then look again.');
  for (const h of ['github.com', 'gitlab.com', 'codeberg.org', 'bitbucket.org', 'x.example']) assert.ok(!/https?:\/\//.test(S.addKeyLine(h)), h);
  assert.equal(S.hostKeyType('ecdsa-sha2-nistp256'), 'ECDSA P-256');
  assert.equal(S.hostKeyType('ssh-unknown'), 'ssh-unknown');
});

test('a host key that changed: the keys trusted, the keys now, what to compare', () => {
  const v = S.hostKeysView({ signin: { host: 'git.corp.example' }, trusted: [{ type: 'ssh-ed25519', fingerprint: 'SHA256:old' }], now: [{ type: 'ssh-ed25519', fingerprint: 'SHA256:new' }], same: false });
  assert.deepEqual(v.trusted, [{ fingerprint: 'SHA256:old', type: 'Ed25519' }]);
  assert.deepEqual(v.fingerprints, ['SHA256:new']);
  assert.equal(v.says, 'Compare the new key with what git.corp.example publishes before you trust it.');
  assert.match(S.hostKeysView({ same: true, now: [], trusted: [] }).says, /nothing new to trust/);
});

test('the bodies: a token\'s secret in its body alone; a key\'s carries none', () => {
  assert.deepEqual(S.tokenBody('draft', { source: 'github.com/acme/private/cal' }, 'ana', 'ghp_x'),
    { kind: 'token', scope: 'draft', source: 'github.com/acme/private/cal', username: 'ana', secret: 'ghp_x' });
  assert.deepEqual(S.tokenBody('tile', { tile: 'apps/cal' }, '', 'ghp_y'), { kind: 'token', scope: 'tile', tile: 'apps/cal', secret: 'ghp_y' });
  assert.deepEqual(S.tokenBody('workspace', { place: 'github.com/acme' }, 'bot', 'z'), { kind: 'token', scope: 'workspace', host: 'github.com', prefix: 'acme', username: 'bot', secret: 'z' });
  assert.deepEqual(S.keyBody('draft', { source: 'git@codeberg.org:acme/tiles.git' }), { kind: 'ssh', scope: 'draft', source: 'git@codeberg.org:acme/tiles.git' });
  assert.deepEqual(S.keyBody('workspace', { place: 'git.corp.example' }, 'rsa4096'), { kind: 'ssh', scope: 'workspace', host: 'git.corp.example', prefix: '', type: 'rsa4096' });
  assert.ok(!('secret' in S.keyBody('tile', { tile: 'apps/cal' }, 'auto')));
});

test('places and hosts as a sign-in names them', () => {
  assert.deepEqual(S.splitPlace('github.com/acme/tiles'), { host: 'github.com', prefix: 'acme/tiles' });
  assert.deepEqual(S.splitPlace(' https://GitHub.com/acme/ '), { host: 'github.com', prefix: 'acme' });
  assert.deepEqual(S.splitPlace('git@git.corp.example:tiles/cal.git'), { host: 'git.corp.example', prefix: 'tiles/cal' });
  assert.deepEqual(S.splitPlace('git.corp.example:8443/x'), { host: 'git.corp.example:8443', prefix: 'x' });
  assert.equal(S.placeText({ host: 'github.com', prefix: 'acme' }), 'github.com/acme');
  assert.equal(S.placeText({ host: 'github.com' }), 'github.com');
  assert.equal(S.hostOf('github.com/acme/private/cal'), 'github.com');
  assert.equal(S.hostOf('https://GitHub.com:443/acme/private.git'), 'github.com');
  assert.equal(S.hostOf('127.0.0.1:41234/acme/private.git'), '127.0.0.1:41234');
  assert.equal(S.hostOf('ssh://me@127.0.0.1:40022/srv/acme/tiles.git'), '127.0.0.1:40022');
  assert.equal(S.hostOf('git@codeberg.org:acme/tiles.git'), 'codeberg.org');
  assert.equal(S.hostOf('calendar'), '');
  assert.equal(S.madeText({ maker: 'user:ada', createdAt: NOW - 3 * D }, NOW), 'by ada, 3 days ago');
  assert.equal(S.madeText({ maker: 'owner', createdAt: NOW - 15 * D }, NOW), 'by the owner, 2 weeks ago');
});

test('the found card\'s row: the kind, and Remove', () => {
  assert.deepEqual(S.foundRow(tokenSg), { label: 'Sign-in', text: 'Token, as ana', remove: 'Remove' });
  assert.equal(S.foundRow(null), null);
});

test('Source section: the tile\'s own token, key, a post-quantum key possible', () => {
  let r = S.signInRow(item({ signin: tokenSg }));
  assert.equal(r.state, 'token');
  assert.equal(M.plain(r.parts), 'Token, as ana');
  assert.deepEqual(ids(r), ['signin-replace', 'signin-remove']);
  assert.deepEqual(r.actions.map((a) => a.label), ['Replace…', 'Remove']);
  r = S.signInRow(item({ signin: rsaSg }));
  assert.equal(r.state, 'key');
  assert.equal(M.plain(r.parts), 'SSH key, RSA 4096');
  assert.deepEqual(r.actions.map((a) => a.label), ['Show key', 'Remove']);
  assert.equal(r.pq, undefined);
  r = S.signInRow(item({ signin: pqSg }));
  assert.equal(M.plain(r.parts), 'SSH key, post-quantum');
  r = S.signInRow(item({ signin: { ...rsaSg, canBePostQuantum: true } }));
  assert.equal(r.pq.line, 'github.com accepts post-quantum keys now.');
  assert.equal(r.pq.action.label, 'Make a new key');
  assert.equal(S.newKeyLine('github.com'), 'A new key replaces this one: updates can\'t sign in until it is added at github.com.');
});

test('Source section: the workspace\'s — Manage for an admin, nothing to click for anyone else', () => {
  let r = S.signInRow(item({ signin: wsSg }));
  assert.equal(r.state, 'workspace');
  assert.equal(M.plain(r.parts), 'The workspace\'s for github.com');
  assert.equal(r.title, 'Token, as deploy-bot');
  assert.deepEqual(ids(r), []);
  r = S.signInRow(item({ signin: wsSg }), { admin: true, full: { ...wsSg, prefix: 'acme' } });
  assert.equal(M.plain(r.parts), 'The workspace\'s for github.com/acme');
  assert.deepEqual(r.actions.map((a) => a.label), ['Manage']);
});

test('Source section: needed and none, refused, the vault sealed, a host key changed', () => {
  const err = 'https://github.com/acme/private can\'t be read: there is no repository there, or it is private and this workspace has no access to it.';
  let r = S.signInRow(item(failed({ needs: need('token') }, err)));
  assert.equal(r.state, 'needed');
  assert.equal(M.plain(r.parts), `${err[0].toUpperCase()}${err.slice(1)}`);
  assert.deepEqual(r.actions.map((a) => a.label), ['Sign in…']);
  assert.deepEqual(r.offer, { kind: 'token', host: 'github.com', prefix: 'acme/private' });
  // refused: the server's sentence, then the acts of its kind
  const refusedErr = 'github.com refused the token sign-in of ana, or has no repository at https://github.com/acme/private it may read.';
  r = S.signInRow(item({ signin: tokenSg, ...failed({ needs: need('token'), refused: tokenSg }, refusedErr) }));
  assert.equal(r.state, 'refused');
  assert.equal(M.plain(r.parts), refusedErr);
  assert.deepEqual(r.actions.map((a) => a.label), ['Replace…', 'Remove']);
  r = S.signInRow(item({ signin: rsaSg, ...failed({ needs: need('ssh'), refused: rsaSg }, 'github.com refused the key of the ssh sign-in sg_bb22cc33dd44.') }));
  assert.deepEqual(r.actions.map((a) => a.label), ['Show key', 'Remove']);
  // the vault sealed: its sentence, no acts (and so too while GET /imports/signins says sealed)
  r = S.signInRow(item({ signin: tokenSg, ...failed({ unavailable: true }, '') }));
  assert.equal(r.state, 'sealed');
  assert.equal(M.plain(r.parts), 'The vault is sealed: updates can\'t sign in until an admin unseals it.');
  assert.deepEqual(ids(r), []);
  assert.equal(S.signInRow(item({ signin: tokenSg }), { vault: 'sealed' }).state, 'sealed');
  // a host key changed: the server's sentence and Look at the new key
  r = S.signInRow(item({ signin: rsaSg, ...failed({ hostKey: true, refused: rsaSg }, 'The ssh host key of github.com isn\'t one the ssh sign-in sg_bb22cc33dd44 trusts.') }));
  assert.equal(r.state, 'hostkey');
  assert.deepEqual(r.actions.map((a) => a.label), ['Look at the new key']);
  assert.equal(r.signin.id, rsaSg.id);
  // nothing to say: no row
  assert.equal(S.signInRow(item()), null);
  assert.equal(S.signInRow(item(failed(null, 'couldn\'t reach github.com'))), null);
  assert.equal(S.signInRow({}), null);
});

test('Source section: someone who may not change the import settings reads the row, with no acts', () => {
  const reader = { check: true, update: false, settings: false };
  for (const it of [item({ signin: tokenSg }, reader), item({ signin: rsaSg }, reader), item(failed({ needs: need('ssh') }, 'x'), reader),
    item({ signin: tokenSg, ...failed({ refused: tokenSg }, 'y') }, reader), item({ signin: rsaSg, ...failed({ hostKey: true }, 'z') }, reader),
    item({ signin: { ...rsaSg, canBePostQuantum: true } }, reader)]) {
    const r = S.signInRow(it);
    assert.ok(r, JSON.stringify(it));
    assert.deepEqual(ids(r), [], r.state);
    assert.equal(r.pq, undefined);
    assert.ok(M.plain(r.parts));
  }
  // with {ok, why} as the item may give it
  assert.deepEqual(ids(S.signInRow(item({ signin: tokenSg }, { settings: { ok: true } }))), ['signin-replace', 'signin-remove']);
});

test('the admin console: the workspace\'s sign-ins, the tiles\' own, Add while the vault is open', () => {
  const list = [
    { ...wsSg, prefix: 'acme', maker: 'user:ada', createdAt: NOW - 3 * D },
    { id: 'sg_ee55ff66aa77', kind: 'ssh', scope: 'workspace', host: 'git.corp.example', keyType: 'mldsa44-ed25519', maker: 'user:ada', createdAt: NOW - 14 * D },
    { id: 'sg_ff66aa77bb88', kind: 'ssh', scope: 'workspace', host: 'bitbucket.org', keyType: 'rsa4096', canBePostQuantum: true, maker: 'owner', createdAt: NOW - H },
    { ...tokenSg, tile: 'apps/cal', maker: 'user:ana', createdAt: NOW - 2 * H },
    { id: 'sg_draft', kind: 'token', scope: 'draft', host: 'github.com', maker: 'user:ada', createdAt: NOW },
  ];
  assert.deepEqual(S.adminRows(list, NOW).map((r) => [r.where, r.kind, r.made, r.ssh]), [
    ['bitbucket.org', 'SSH key, RSA 4096', 'by the owner, 1 hour ago', true],
    ['git.corp.example', 'SSH key, post-quantum', 'by ada, 2 weeks ago', true],
    ['github.com/acme', 'Token, as deploy-bot', 'by ada, 3 days ago', false],
  ]);
  assert.equal(S.adminRows(list, NOW)[0].pq, 'bitbucket.org accepts post-quantum keys now.');
  assert.deepEqual(S.tileRows(list, NOW).map((r) => [r.tile, r.kind, r.made]), [['apps/cal', 'Token, as ana', 'by ana, 2 hours ago']]);
  assert.equal(S.ADMIN.says, 'Imports from these places sign in with them. Anyone who may import a tile can import from what a sign-in reaches.');
});

test('no middle dot in any word of the sign-ins', () => {
  const all = JSON.stringify([S.SIGNIN, S.VAULT, S.ADMIN].map((o) => Object.fromEntries(Object.entries(o).map(([k, v]) => [k, typeof v === 'function' ? v('x') : v]))));
  assert.ok(!all.includes('·'));
});

test('Source section: a reader\'s item names the sign-in by kind and scope alone; a lost one offers Remove alone', () => {
  const reader = { check: true, update: false, settings: false };
  assert.equal(M.plain(S.signInRow(item({ signin: { kind: 'token', scope: 'tile' } }, reader)).parts), 'Token');
  assert.equal(M.plain(S.signInRow(item({ signin: { kind: 'ssh', scope: 'tile' } }, reader)).parts), 'SSH key');
  const ws = S.signInRow(item({ signin: { kind: 'token', scope: 'workspace' } }, reader));
  assert.equal(M.plain(ws.parts), 'The workspace\'s sign-in');
  assert.deepEqual(ids(ws), []);
  // its secret gone: our sentence, or the server's; Remove alone
  let r = S.signInRow(item({ signin: { ...tokenSg, lost: true } }));
  assert.equal(r.state, 'lost');
  assert.equal(r.sub, 'Its secret is gone: remove it and make it again.');
  assert.deepEqual(r.actions.map((a) => a.label), ['Remove']);
  r = S.signInRow(item({ signin: { ...rsaSg, broken: true, error: 'its kept entry can\'t be read' } }));
  assert.equal(r.sub, 'Its kept entry can\'t be read.');
  assert.deepEqual(ids(r), ['signin-remove']);
  assert.equal(S.lostText({ ...rsaSg, lost: true, why: 'github.com does not accept post-quantum keys yet' }), S.LOST); // (an ssh key's why isn't the lost sentence)
  assert.deepEqual(ids(S.signInRow(item({ signin: { ...tokenSg, lost: true } }, reader))), []);
  const rows = S.adminRows([{ ...wsSg, prefix: 'acme', lost: true }, { id: 'x', kind: 'ssh', scope: 'workspace', host: 'h.example', keyType: 'rsa4096', lost: true }], NOW);
  assert.deepEqual(rows.map((x) => [x.lost, x.ssh]), [['Its secret is gone: remove it and make it again.', false], ['Its secret is gone: remove it and make it again.', false]]);
  assert.equal(S.tileRows([{ ...tokenSg, tile: 'apps/cal', lost: true }], NOW)[0].lost, S.LOST);
});

test('a look-up whose sign-in the sealed vault holds back isn\'t asked again by itself (503 signin-unavailable)', () => {
  assert.equal(M.waitOf({ status: 503, body: { refusal: 'signin-unavailable', error: 'sealed' } }), 0);
  assert.equal(M.waitOf({ status: 503, body: { refusal: 'busy' } }), 10);
  assert.equal(M.waitOf({ status: 429, retryAfter: '3', body: {} }), 3);
});
