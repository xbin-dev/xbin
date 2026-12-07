// web/import-signin.js — the words of sign-ins for private repositories
// (D296; docs/imported-tiles.md "Private repositories",
// docs/protocol/imports.md "Sign-ins"): how xbind proves who it is to a git
// host for imports — a user name and a token sent over https, or an ssh key
// xbind makes, whose public half a person adds at the host. Pure functions
// from what the routes answer to what people read, and the bodies the
// dialogs send; no DOM, nothing fetched (hack/import-signin.test.mjs runs it
// under node). web/bx-import-signin.js draws them.
//
// The inputs:
//   a refusal of a look-up or an act — {error, needsSignIn?: {host, prefix,
//     kinds: ["token"] | ["ssh"]}, signin?: {id, kind, scope, host,
//     username?, keyType?} (the one sent, refused), refusal?: "host-key" |
//     "signin-unavailable", marker?, host?};
//   GET /imports/signins — {vault: "open"|"sealed"|"locked"|"plaintext",
//     signins: [{id, kind, scope, tile?, maker, host, prefix?, username?,
//     keyType?, publicKey?, fingerprint?, why?, hostKeys?, createdAt, …}]};
//   an imported tile's item — its `signin` (what its runs use, metadata),
//     and `state.check.signin` ({needs?, refused?, hostKey?, unavailable?}:
//     what its last failed check says of sign-ins).
// A secret never passes through here but in tokenBody's answer, which the
// caller sends at once and drops.

const may = (c) => c === true || c?.ok === true;
const MS = (at) => { const t = typeof at === 'number' ? at : Date.parse(at); return Number.isFinite(t) ? t : NaN; };
const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;

// ---- small facts ----

// keyTypeText(t): an ssh key's type as the key box names it
export function keyTypeText(t) {
  if (t === 'mldsa44-ed25519') return 'Post-quantum (ML-DSA-44 with Ed25519)';
  if (t === 'rsa4096') return 'RSA 4096';
  return String(t || '');
}
// keyTypeShort(t): …and as a row does, after "SSH key, "
export const keyTypeShort = (t) => (t === 'mldsa44-ed25519' ? 'post-quantum' : keyTypeText(t));
export const postQuantum = (t) => String(t || '').startsWith('mldsa');

// kindText(sg): "Token, as ana", "Token", "SSH key, RSA 4096", "SSH key, post-quantum"
export function kindText(sg) {
  if (sg?.kind === 'ssh') return sg.keyType ? `SSH key, ${keyTypeShort(sg.keyType)}` : 'SSH key';
  return sg?.username ? `Token, as ${sg.username}` : 'Token';
}
// placeText(x): where a sign-in serves, or a refusal asks for one — "github.com/acme"
export const placeText = (x) => [x?.host, x?.prefix].filter(Boolean).join('/');
// workspaceText(sg): "The workspace's for github.com/acme" — or, to someone
// who may not change the tile's import settings (the item names its kind
// and scope alone), "The workspace's sign-in"
export const workspaceText = (sg) => (placeText(sg) ? `The workspace's for ${placeText(sg)}` : 'The workspace\'s sign-in');
// lostText(sg): a sign-in whose secret is gone (the vault was set up again:
// `lost`) or whose kept entry can't be read (`broken`) — the server's
// sentence when it gives one, else ours; '' for one that is whole
export function lostText(sg) {
  if (!sg?.lost && !sg?.broken) return '';
  // (not `why`: an ssh key's says why it isn't post-quantum)
  const said = [sg.error, sg.problem].find((x) => typeof x === 'string' && x.trim());
  return said ? sentence(said) : LOST;
}
export const LOST = 'Its secret is gone: remove it and make it again.';
// ownerPlace(offer): the place a workspace sign-in made from a refusal
// covers — the host and the repository's owner ("github.com/acme" for
// github.com/acme/private): the narrowest that still serves its other
// repositories; the host alone for a repository at the host's top
export function ownerPlace(o) {
  const seg = String(o?.prefix || '').split('/').filter(Boolean);
  return seg.length > 1 ? `${o.host}/${seg[0]}` : String(o?.host || '');
}
// splitPlace(where): "github.com/acme/tiles" → {host: "github.com", prefix: "acme/tiles"};
// an address's scheme, its user and a trailing slash or .git are dropped
export function splitPlace(where) {
  let w = String(where || '').trim().replace(/^[a-z][a-z0-9+.-]*:\/\//i, '').replace(/^[^@/]+@/, '').replace(/\/+$/, '').replace(/\.git$/, '');
  if (/^[^/:]+:[^0-9]/.test(w)) w = w.replace(':', '/'); // git@host:owner/repo
  const i = w.indexOf('/');
  return i < 0 ? { host: w.toLowerCase(), prefix: '' } : { host: w.slice(0, i).toLowerCase(), prefix: w.slice(i + 1) };
}
// hostOf(source): the host a source dials, as a sign-in names it — with
// ":port" when the address names one ('' when it can't tell): the dialogs
// send a sign-in only with a look-up of its host
export function hostOf(source) {
  const s = String(source || '').trim();
  let m = /^ssh:\/\/(?:[^@/]+@)?([^/]+)/i.exec(s);
  if (m) return m[1].toLowerCase().replace(/:22$/, '');
  m = /^https?:\/\/(?:[^@/]+@)?([^/]+)/i.exec(s);
  if (m) return m[1].toLowerCase().replace(/:443$|:80$/, '');
  m = /^[^@/\s]+@([^:/\s]+):/.exec(s);
  if (m) return m[1].toLowerCase();
  m = /^([^/@\s]+)\//.exec(s);
  return m && m[1].includes('.') ? m[1].toLowerCase() : '';
}

// who(maker): "user:ana" → "ana"; "owner" → "the owner"
export const who = (by) => (!by ? '' : by === 'owner' ? 'the owner' : String(by).replace(/^(user|org|tile):/, ''));
function ago(at, now) {
  const t = MS(at);
  if (!Number.isFinite(t)) return '';
  const m = Math.floor(Math.max(0, now - t) / 60000);
  if (m < 1) return 'just now';
  if (m < 60) return `${plural(m, 'minute', 'minutes')} ago`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${plural(h, 'hour', 'hours')} ago`;
  const d = Math.floor(h / 24);
  return d < 14 ? `${plural(d, 'day', 'days')} ago` : `${plural(Math.floor(d / 7), 'week', 'weeks')} ago`;
}
// madeText(sg, now): "by ada, 3 days ago"
export function madeText(sg, now = Date.now()) {
  const by = who(sg?.maker), when = ago(sg?.createdAt, now);
  return [by ? `by ${by}` : '', when].filter(Boolean).join(', ');
}
// sentence(t): a server's clause as a sentence of its own — its first
// letter raised unless it is a host's name, a period at its end
export function sentence(t) {
  const s = String(t || '').trim().replace(/[.\s]+$/, '');
  if (!s) return '';
  return `${/^[a-z0-9-]+(\.[a-z0-9-]+)+\b/.test(s) ? s : s[0].toUpperCase() + s.slice(1)}.`;
}

// ---- the words ----

export const SIGNIN = Object.freeze({
  signInTo: (host) => `Sign in to ${host}`,
  user: 'User name',
  userHint: 'any name works with a GitHub or GitLab token',
  token: 'Token or password',
  useFor: 'Use it for',
  thisTile: 'this tile',
  every: (place) => `every import from ${place}`,
  anyone: (place) => `Anyone who may import a tile here can then import from ${place}.`,
  enough: 'A token that can read the repository is enough: xbin only fetches.',
  submit: 'Sign in and look again',
  submitTile: 'Sign in and check again',
  submitAdd: 'Add the sign-in',
  signing: 'Signing in…',
  noToken: 'Type the token or password first.',
  makeKey: 'Make a key for this tile',
  makeKeyAdd: 'Make the key',
  making: 'Making the key…',
  lookAgain: 'Look again',
  checkAgain: 'Check again',
  copy: 'Copy',
  copied: 'Copied',
  keyType: 'Key type',
  hostKey: 'Host key',
  row: 'Sign-in',
  replace: 'Replace…',
  remove: 'Remove',
  showKey: 'Show key',
  hideKey: 'Hide key',
  signInNow: 'Sign in…',
  manage: 'Manage',
  lookNewKey: 'Look at the new key',
  trustNewKey: 'Trust the new key',
  trusted: 'The sign-in trusts',
  presents: 'The host presents now',
  newKey: 'Make a new key',
  makeNewKey: 'Make the new key',
  cancel: 'Cancel',
  failedMake: (why) => `The sign-in wasn't made: ${sentence(why)}`,
});

// the vault's words: why a sign-in can't be made now (the form's place),
// and why an import's updates can't sign in (the Source section's row)
export const VAULT = Object.freeze({
  sealed: 'The workspace vault is sealed: a workspace admin unseals it (bx vault unseal, or the admin console) before a sign-in can be made.',
  locked: 'The workspace vault isn\'t set up yet: a workspace admin sets it up (bx vault unseal) before a sign-in can be kept.',
  row: 'The vault is sealed: updates can\'t sign in until an admin unseals it.',
});
// vaultSaid(vault): '' while sign-ins can be made, else the sentence in the form's place
export const vaultSaid = (v) => (v === 'sealed' ? VAULT.sealed : v === 'locked' ? VAULT.locked : '');

// ---- a refusal: what it offers ----

// offerOf(s): the form a refusal offers — {kind: 'token'|'ssh', host,
// prefix} from its needsSignIn (the first kind the address takes); null
// when none would help. s: a look-up's state, or an answer's body.
export function offerOf(s) {
  const n = s?.needsSignIn, k = n?.kinds?.[0];
  if (k !== 'token' && k !== 'ssh') return null;
  return { kind: k, host: String(n.host || ''), prefix: String(n.prefix || '') };
}
// refusedOf(s): the sign-in a host refused (the refusal's `signin`:
// metadata), or null — the dialog keeps the form and empties its token field
export const refusedOf = (s) => (s?.signin && typeof s.signin === 'object' && s.signin.id ? s.signin : null);
// hostKeyChanged(s): the ssh host presented a key the sign-in doesn't trust
export const hostKeyChanged = (s) => s?.refusal === 'host-key';
// unavailable(s): the sign-in can't be used now (the vault sealed)
export const unavailable = (s) => s?.refusal === 'signin-unavailable' || s?.refusal === 'vault-sealed' || s?.refusal === 'vault-locked';

// scopeChoices(offer, {admin, tile}): "Use it for" — this tile (a draft
// before the tile exists, the tile's own when it does) and, for a workspace
// admin alone, every import from the owner's place
export function scopeChoices(offer, { admin = false, tile = false } = {}) {
  const out = [{ value: tile ? 'tile' : 'draft', label: SIGNIN.thisTile }];
  if (admin && offer?.host) { const place = ownerPlace(offer); out.push({ value: 'workspace', label: SIGNIN.every(place), place, says: SIGNIN.anyone(place) }); }
  return out;
}

// where a key is added: the place's name on hosts whose settings we can
// name without guessing; a link isn't built (the path may be wrong)
const KEY_PLACES = { 'github.com': 'on GitHub: Settings, Deploy keys', 'gitlab.com': 'on GitLab: Settings, Repository, Deploy keys',
  'codeberg.org': 'on Codeberg: Settings, Deploy keys', 'bitbucket.org': 'on Bitbucket: Repository settings, Access keys' };
// addKeyLine(host): the sentence above the key
export function addKeyLine(host) {
  const at = KEY_PLACES[String(host || '').toLowerCase()];
  return at ? `Add this key where the repository's access is set (${at}), then look again.`
    : 'Add this key where the repository\'s access is set (a deploy key of the repository, or a key of a user who can read it), then look again.';
}
const HOST_KEY_TYPES = { 'ssh-ed25519': 'Ed25519', 'ssh-rsa': 'RSA', 'ecdsa-sha2-nistp256': 'ECDSA P-256', 'ecdsa-sha2-nistp384': 'ECDSA P-384',
  'ecdsa-sha2-nistp521': 'ECDSA P-521', 'ssh-mldsa44-ed25519': 'Post-quantum' };
export const hostKeyType = (t) => HOST_KEY_TYPES[t] || String(t || '');

// keyView(sg) → the key box: {lead, key, type, why, hostKeys: [{fingerprint, type}], compare}
// — the public key to add, its type (and why it isn't post-quantum), the
// host's keys it trusts with the line that asks to compare them
export function keyView(sg) {
  if (!sg?.publicKey) return null;
  const hk = (sg.hostKeys || []).map((k) => ({ fingerprint: String(k.fingerprint || ''), type: hostKeyType(k.type) }));
  return {
    lead: addKeyLine(sg.host), key: String(sg.publicKey), type: keyTypeText(sg.keyType),
    why: postQuantum(sg.keyType) ? '' : sentence(sg.why), fingerprint: String(sg.fingerprint || ''),
    hostKeys: hk, compare: hk.length > 1 ? 'Compare them with the ones the host publishes.' : hk.length ? 'Compare it with the one the host publishes.' : '',
  };
}
// hostKeysView(answer) → POST …/hostkey's dry answer: the keys trusted, the
// keys the host presents now, and whether there is anything to trust
export function hostKeysView(a) {
  const map = (l) => (l || []).map((k) => ({ fingerprint: String(k.fingerprint || ''), type: hostKeyType(k.type) }));
  const now = map(a?.now);
  return { trusted: map(a?.trusted), now, same: !!a?.same, fingerprints: now.map((k) => k.fingerprint),
    says: a?.same ? 'The host presents the keys this sign-in trusts: there is nothing new to trust.'
      : `Compare the new ${now.length === 1 ? 'key' : 'keys'} with what ${a?.signin?.host || 'the host'} publishes before you trust ${now.length === 1 ? 'it' : 'them'}.` };
}
// newKeyLine(host): the sentence before Make the new key (a post-quantum one became possible)
export const newKeyLine = (host) => `A new key replaces this one: updates can't sign in until it is added at ${host || 'the host'}.`;
// pqLine(host): the quiet line under an RSA key's row once its host takes post-quantum keys
export const pqLine = (host) => `${host || 'The host'} accepts post-quantum keys now.`;

// ---- the bodies (POST /imports/signins) ----

// base(scope, at): where a sign-in serves — a draft names the source it is
// for, a tile's its tile, a workspace's its host and path prefix
function base(scope, { source = '', tile = '', place = '' } = {}) {
  if (scope === 'tile') return { scope, tile };
  if (scope === 'workspace') { const p = splitPlace(place); return { scope, host: p.host, prefix: p.prefix }; }
  return { scope: 'draft', source };
}
// tokenBody(scope, at, username, secret): a token sign-in's request body,
// the secret in it and nowhere else — sent at once by the caller
export const tokenBody = (scope, at, username, secret) => ({ kind: 'token', ...base(scope, at), ...(username ? { username: String(username) } : {}), secret });
// keyBody(scope, at, type): an ssh key's (xbind makes it; no secret is sent)
export const keyBody = (scope, at, type = '') => ({ kind: 'ssh', ...base(scope, at), ...(type && type !== 'auto' ? { type } : {}) });

// ---- the found card's row (the look-up went through with a draft) ----

// foundRow(sg) → {label, text, remove}: "Sign-in   Token, as ana" and Remove
export const foundRow = (sg) => (sg ? { label: SIGNIN.row, text: kindText(sg), remove: SIGNIN.remove } : null);

// ---- the Source section's row (ui-2.md §2) ----

// signInRow(item, opts) → null | {id: 'signin', state, label, parts, title?,
// tone?, actions: [{id, label}], pq?: {line, action}, offer?, signin?}.
// state: 'token' | 'key' | 'workspace' | 'needed' | 'refused' | 'sealed' | 'hostkey' | 'lost'.
// An item read by someone who may not change the tile's import settings
// names its sign-in by {kind, scope} alone: the row says "Token", "SSH key"
// or "The workspace's sign-in", and nothing else is assumed of it.
// opts: {admin (the viewer is a workspace admin), vault (GET
// /imports/signins?tile='s vault, when the viewer may read it), full (the
// sign-in's whole metadata from that list: its prefix)}. The row is there
// when the tile's runs use a sign-in or its last check needed one; only
// those who may change the tile's import settings get acts (a workspace
// admin also Manage, for the workspace's).
export function signInRow(item, opts = {}) {
  if (!item?.import) return null;
  const sg = item.signin && typeof item.signin === 'object' ? item.signin : null;
  const c = item.state?.check?.signin || null, err = String(item.state?.check?.error || '');
  const set = may(item.can?.settings), admin = !!opts.admin;
  const row = (state, parts, actions, more = {}) => ({ id: 'signin', state, label: SIGNIN.row, parts, actions: actions.filter(Boolean), ...more });
  // the acts a sign-in of this kind and scope has
  const acts = (s) => {
    if (!s) return [];
    if (s.scope === 'workspace') return admin ? [{ id: 'signin-manage', label: SIGNIN.manage }] : [];
    if (!set) return [];
    return s.kind === 'ssh' ? [{ id: 'signin-show', label: SIGNIN.showKey }, { id: 'signin-remove', label: SIGNIN.remove }]
      : [{ id: 'signin-replace', label: SIGNIN.replace }, { id: 'signin-remove', label: SIGNIN.remove }];
  };
  if ((c?.unavailable || (opts.vault === 'sealed' && sg))) return row('sealed', [VAULT.row], [], { tone: 'warn', signin: sg });
  // its secret gone, or its entry unreadable: Remove alone (made again after)
  if (sg && (sg.lost || sg.broken)) {
    const rm = sg.scope === 'workspace' ? (admin ? [{ id: 'signin-manage', label: SIGNIN.manage }] : []) : set && sg.id ? [{ id: 'signin-remove', label: SIGNIN.remove }] : [];
    return row('lost', [sg.scope === 'workspace' ? workspaceText(sg) : kindText(sg)], rm, { tone: 'warn', signin: sg, sub: lostText(sg) });
  }
  if (c?.hostKey) {
    const s = c.refused || sg;
    return row('hostkey', [sentence(err) || 'The ssh host key changed since the sign-in was made.'], [set && s?.id ? { id: 'signin-hostkey', label: SIGNIN.lookNewKey } : null], { tone: 'warn', signin: s });
  }
  if (c?.refused) {
    const s = sg && sg.id === c.refused.id ? { ...c.refused, ...sg } : c.refused;
    return row('refused', [sentence(err) || `${s.host} refused ${kindText(s).toLowerCase()}.`], acts(s), { tone: 'warn', signin: s, offer: offerOf({ needsSignIn: c.needs }) || { kind: s.kind, host: s.host, prefix: '' } });
  }
  if (sg) {
    if (sg.scope === 'workspace') {
      const full = opts.full?.id === sg.id ? opts.full : null;
      return row('workspace', [workspaceText(full || sg)], acts(sg), { title: kindText(sg), signin: sg });
    }
    const pq = sg.kind === 'ssh' && sg.canBePostQuantum && !postQuantum(sg.keyType) && set ? { line: pqLine(sg.host), action: { id: 'signin-newkey', label: SIGNIN.newKey } } : null;
    return row(sg.kind === 'ssh' ? 'key' : 'token', [kindText(sg)], acts(sg), { signin: sg, ...(pq ? { pq } : {}) });
  }
  if (c?.needs) {
    const offer = offerOf({ needsSignIn: c.needs });
    return row('needed', [sentence(err) || `${c.needs.host} needs a sign-in.`], [set && offer ? { id: 'signin-new', label: SIGNIN.signInNow } : null], { tone: 'warn', offer });
  }
  return null;
}

// ---- the admin console's section (ui-2.md §3) ----

export const ADMIN = Object.freeze({
  title: 'Sign-ins for private repositories',
  says: 'Imports from these places sign in with them. Anyone who may import a tile can import from what a sign-in reaches.',
  cols: ['Where', 'Kind', 'Made'],
  empty: 'None yet. Imports from private repositories sign in with what each tile has, or with the ssh key of the account xbind runs as.',
  add: 'Add a sign-in',
  where: 'Where',
  wherePlaceholder: 'github.com/acme, or git.corp.example',
  kind: 'Kind',
  kinds: [['token', 'Token'], ['ssh', 'SSH key']],
  tiles: 'Tiles\' own sign-ins',
  tilesEmpty: 'No tile has a sign-in of its own.',
  tileCols: ['Tile', 'Kind', 'Made'],
  removed: (place) => `the sign-in for ${place} is removed`,
  added: (place) => `imports from ${place} sign in with it now`,
  noPlace: 'Name the place first: a host, or a host and a path (github.com/acme).',
});
// adminRows(list, now) → the workspace's sign-ins as the table shows them
export function adminRows(list, now = Date.now()) {
  return (list || []).filter((s) => s.scope === 'workspace').map((s) => ({ id: s.id, where: placeText(s), kind: kindText(s), made: madeText(s, now),
    ssh: s.kind === 'ssh' && !s.lost && !s.broken, lost: lostText(s), pq: s.kind === 'ssh' && s.canBePostQuantum && !postQuantum(s.keyType) ? pqLine(s.host) : '' }))
    .sort((a, b) => a.where.localeCompare(b.where));
}
// tileRows(list, now) → the tiles' own, for the collapsed list
export const tileRows = (list, now = Date.now()) => (list || []).filter((s) => s.scope === 'tile')
  .map((s) => ({ id: s.id, tile: String(s.tile || ''), kind: kindText(s), made: madeText(s, now), ssh: s.kind === 'ssh', lost: lostText(s) }))
  .sort((a, b) => a.tile.localeCompare(b.tile));
// addDisabled(vault): why Add is off (its title), '' when it is on
export const addDisabled = (vault) => vaultSaid(vault);
