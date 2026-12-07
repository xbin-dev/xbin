// web/import-canonical.js — a source field's short form (D297): what a
// Repository field shows for an address typed or pasted into it. One
// canonical form, host/path[/folder][@ref], as Go names modules: a pasted
// https:// or git:// address (with or without .git, a trailing slash,
// www. on a known host, an upper-case host) becomes the text xbind itself
// records for it — internal/gitsrc's canonical spec (parse.go specFunc),
// and the @ref as typed. Known hosts (github.com, codeberg.org,
// bitbucket.org) drop .git; elsewhere .git stays where it ends the
// repository, or // does. Everything the rule has no short form for is
// left as typed, for xbind to read or refuse with its own sentence: ssh
// and scp addresses, http:// (a transport the field doesn't change),
// browser addresses (xbind finds their branch and folder), an address
// with a query, a credential, a bracketed IPv6 host or a host without a dot
// (gitserver: the short form can't carry it), a git:// port (the git
// daemon's, not https's), an "@" that names nothing, anything Parse refuses.
//
// The rule is Parse's, line for line where it matters, and both are held
// to one table: internal/gitsrc/testdata/canonical.json, read by the Go
// test (canonical_test.go: Parse reads the short form exactly as it reads
// what was typed) and by hack/import-model-canonical.test.mjs. Pure; no
// DOM. web/import-model.js re-exports it for the dialogs.

const KNOWN = new Set(['github.com', 'codeberg.org', 'bitbucket.org']); // gitsrc's knownHosts: owner/repo, always
const MAX_TEXT = 2048, MAX_FOLDER = 1024, MAX_DEPTH = 64, MAX_REF = 255, MAX_PROBES = 4;
// a control character, an invisible one (format), or white space: Parse
// refuses each (unicode.IsControl, unicode.Cf, unicode.IsSpace)
const ODD = /[\p{Cc}\p{Cf}\p{White_Space}]/u;
const CONTROL = /[\p{Cc}\p{Cf}]/u;
const bytes = (s) => new TextEncoder().encode(s).length;

const digits = (s) => /^[0-9]+$/.test(s);
const hexRef = (s) => /^[0-9a-fA-F]{7,64}$/.test(s);
const segEndsGit = (sg) => sg.length > 4 && sg.endsWith('.git');

// hostPort(s) → the host, lower case, with its port; null when Parse refuses it
function hostPort(s) {
  if (!s || s.startsWith('[')) return null; // (a bracketed address: no short form)
  let host = s, port = '';
  const c = s.indexOf(':');
  if (c >= 0) { host = s.slice(0, c); port = s.slice(c + 1); if (!port) return null; }
  if (!host || host[0] === '-' || host[0] === '.' || host.endsWith('-') || host.length > 253 || host.includes('..')) return null;
  if (!/^[A-Za-z0-9.-]+$/.test(host)) return null;
  if (port) { const n = Number(port); if (!digits(port) || n < 1 || n > 65535) return null; return `${host.toLowerCase()}:${port}`; }
  return host.toLowerCase();
}

// cutRef(p): path@ref split as Parse splits it — at the last "@" that
// doesn't start a segment; for a tag prefix (…*), at the first
function cutRef(p) {
  if (p.endsWith('*')) for (let i = 1; i < p.length; i++) if (p[i] === '@' && p[i - 1] !== '/') return [p.slice(0, i), p.slice(i + 1)];
  for (let i = p.length - 1; i > 0; i--) {
    if (p[i] === '@' && p[i - 1] !== '/') return i === p.length - 1 ? [p.slice(0, i), ''] : [p.slice(0, i), p.slice(i + 1)];
  }
  return [p, ''];
}

function checkRef(r) {
  if (r === 'latest' || hexRef(r)) return true;
  if (!r || bytes(r) > MAX_REF || r === 'HEAD' || r.startsWith('refs/')) return false;
  if (r === '@' || r.startsWith('-') || r.startsWith('/') || r.endsWith('/') || r.endsWith('.')) return false;
  if (r.includes('..') || r.includes('//') || r.includes('@{') || /[ ~^:?*[\\\u007f]/.test(r) || CONTROL.test(r)) return false;
  return r.split('/').every((sg) => !sg.startsWith('.') && !sg.endsWith('.lock'));
}
// refOK(r): a ref Parse takes after "@" (normRef): a tag prefix (<prefix>*), or a branch, tag or commit
function refOK(r) {
  if (!r.endsWith('*')) return checkRef(r);
  let p = r.slice(0, -1);
  if (p.endsWith('v')) p = p.slice(0, -1);
  return !p.includes('*') && (p === '' || checkRef(`${p}v1`));
}

const encoded = (s) => { const l = s.toLowerCase(); return l.includes('%2e') || l.includes('%2f') || l.includes('%5c'); };
// repoOK(p): checkRepoPath's rule
function repoOK(p) {
  if (!p) return false;
  return p.split('/').every((sg) => sg !== '' && sg !== '.' && sg !== '..' && !encoded(sg) && !sg.includes('\\') && !sg.startsWith('-') && sg.toLowerCase() !== '.git');
}
// folderOK(f): cleanFolder's rule ('' is the root); f has no trailing "/"
function folderOK(f) {
  if (!f) return true;
  if (bytes(f) > MAX_FOLDER) return false;
  const segs = f.split('/');
  if (segs.length > MAX_DEPTH) return false;
  return segs.every((sg) => {
    const trimmed = sg.replace(/[. ]+$/, '').toLowerCase();
    return sg !== '' && sg !== '..' && sg !== '.' && trimmed !== '.git' && sg.toLowerCase() !== 'git~1' && !sg.includes('\\') && !CONTROL.test(sg) && !encoded(sg);
  });
}

// readsAsPage(host, folder): gitsrc's readsAsPage — a folder that, after a
// repository on host ('' for a host that isn't a known one), would read as a
// page of it
function readsAsPage(host, folder) {
  const segs = folder.split('/');
  if (segs.some((sg, i) => sg === '-' && i + 1 < segs.length)) return true;
  if (host === 'github.com') return ['tree', 'blob', 'commit'].includes(segs[0]);
  if (host === 'codeberg.org') return segs[0] === 'src' && segs.length > 1 && ['branch', 'tag', 'commit'].includes(segs[1]);
  if (host === 'bitbucket.org') return segs[0] === 'src';
  return false;
}
const gitSegment = (p) => p.split('/').findIndex(segEndsGit);

// spec(host, p, folder): the canonical spec of an https repository at path p
// and a folder in it (gitsrc's address.specFunc)
function spec(hostPortText, p, folder) {
  const bare = hostPortText.replace(/^www\./, '');
  let h = hostPortText;
  if (KNOWN.has(bare)) {
    h = bare;
    const repo = p.endsWith('.git') && repoOK(p.slice(0, -4)) ? p.slice(0, -4) : p; // ("...git" keeps its .git: ".." is no repository)
    if (repo.split('/').length === 2 && gitSegment(repo) < 0) {
      if (!folder) return `${bare}/${repo}`;
      return gitSegment(folder) < 0 && !readsAsPage(bare, folder) ? `${bare}/${repo}/${folder}` : `${bare}/${repo}//${folder}`;
    }
  }
  if (!folder) return `${h}/${p}`;
  // (a known host's deeper path whose third segment is a page word keeps the
  // // too: github.com/a/b/tree/c.git/cal would read as a/b's tree)
  if (gitSegment(p) === p.split('/').length - 1 && !readsAsPage('', folder) && !browserLike(bare, `${p}/${folder}`.split('/'))) return `${h}/${p}/${folder}`;
  return `${h}/${p}//${folder}`;
}

// browserLike(host, segs): a browser address Parse reads as one (address.browser)
function browserLike(host, segs) {
  const i = segs.indexOf('-');
  if (i > 0 && i + 1 < segs.length) return true;
  if (!KNOWN.has(host) || segs.length < 3) return false;
  if (host === 'github.com') return ['tree', 'blob', 'commit'].includes(segs[2]);
  if (host === 'codeberg.org') return segs[2] === 'src' && segs.length >= 4 && ['branch', 'tag', 'commit'].includes(segs[3]);
  return host === 'bitbucket.org' && segs[2] === 'src';
}

// canonicalSource(text) → the text a source field shows: the short form
// when the rule has one, else text itself, unchanged
export function canonicalSource(text) {
  const raw = String(text ?? ''), s = raw.trim();
  if (!s || bytes(s) > MAX_TEXT || ODD.test(s) || s.startsWith('-')) return raw;
  if (/^[A-Za-z][A-Za-z0-9+.-]*::/.test(s)) return raw; // a remote helper (ext::, fd::)
  let host, rest;
  const m = /^([A-Za-z][A-Za-z0-9+.-]*):\/\/(.*)$/.exec(s);
  if (m) {
    const scheme = m[1].toLowerCase();
    if (scheme !== 'https' && scheme !== 'git') return raw; // http, ssh, file, …: as typed
    const slash = m[2].indexOf('/');
    const auth = slash < 0 ? m[2] : m[2].slice(0, slash);
    rest = slash < 0 ? '' : m[2].slice(slash + 1);
    if (auth.includes('@')) return raw; // a credential (Parse refuses it)
    host = hostPort(auth);
    if (!host || (scheme === 'git' && host.includes(':'))) return raw; // a git:// port is the daemon's
    if (!host.split(':')[0].includes('.') && !host.includes(':')) return raw; // a host without a dot or a port: the short form can't carry it (gitserver/team/tiles names no host)
  } else {
    if (/^[/.~\\]/.test(s) || /^[A-Za-z]:([\\/]|$)/.test(s)) return raw; // a local path
    const at = s.indexOf('@'), slash = s.indexOf('/');
    if (at > 0 && (slash < 0 || at < slash)) return raw; // user@host:path, or a credential: Parse's to read
    const first = slash < 0 ? s : s.slice(0, slash);
    rest = slash < 0 ? '' : s.slice(slash + 1);
    const [name, port] = first.split(':');
    if (first.includes(':') && !digits(port || '')) return raw;
    if (!name.includes('.') && !first.includes(':')) return raw;
    host = hostPort(first);
    if (!host) return raw;
  }
  const [path0, ref] = cutRef(rest);
  if (!ref && path0.length < rest.length) return raw; // an "@" that names nothing: xbind refuses it, in its own words
  if (ref && !refOK(ref)) return raw;
  if (/[?#]/.test(path0)) return raw; // a page's query or fragment: xbind reads it, or refuses it
  const p = path0.replace(/\/+$/, '');
  if (!p) return raw;
  const at = ref ? `@${ref}` : '';
  const bare = host.replace(/^www\./, '');
  const done = (repo, folder) => (repoOK(repo) && folderOK(folder) ? spec(host, repo, folder) + at : raw);
  const cut = p.indexOf('//');
  if (cut >= 0) return done(p.slice(0, cut), p.slice(cut + 2).replace(/\/+$/, ''));
  const segs = p.split('/');
  if (browserLike(bare, segs)) return raw; // xbind finds its branch and folder
  const g = segs.findIndex(segEndsGit);
  if (g >= 0) return done(segs.slice(0, g + 1).join('/'), segs.slice(g + 1).join('/'));
  if (KNOWN.has(bare)) return segs.length < 2 ? raw : done(segs.slice(0, 2).join('/'), segs.slice(2).join('/'));
  // where the repository ends is the server's to find (it asks the host, then
  // probes): the text keeps every segment; only what Parse reads the same
  // way goes (the scheme, a trailing slash, the host's case)
  if (segs.length === 1) return repoOK(p) ? `${host}/${p}${at}` : raw;
  for (let k = 2; k <= segs.length && k < 2 + MAX_PROBES; k++) {
    if (!repoOK(segs.slice(0, k).join('/')) || !folderOK(segs.slice(k).join('/'))) return raw;
  }
  return `${host}/${p}${at}`;
}

// shortLine(from, to) → what the field says under itself once it showed the
// short way: {text, parts, keep?} — keep, a button that puts back what was
// typed, only for a git:// address (whose short form fetches over https
// instead); null when nothing changed
export function shortLine(from, to) {
  const f = String(from ?? '').trim(), t = String(to ?? '').trim();
  if (!t || f === t) return null;
  const lead = /^git:\/\//i.test(f) ? 'Shown the short way, fetched over https: ' : 'Shown the short way: ';
  return { text: lead + t, parts: [lead, { mono: t }], ...(lead.includes('https') ? { keep: 'Keep git://' } : {}) };
}

// caretAfter(before, after, caret): where the caret goes once the field's
// text changed from before to after — at the end when it was there (a paste,
// typing at the end), else as far from the start as it was, less what went
// from in front of it (a scheme), never past the end
export function caretAfter(before, after, caret) {
  const b = String(before ?? ''), a = String(after ?? '');
  const c = Number.isFinite(caret) ? caret : b.length;
  if (c >= b.length) return a.length;
  const lead = b.length - b.trimStart().length + ((/^[a-z]+:\/\//i.exec(b.trimStart()) || [''])[0].length);
  return Math.max(0, Math.min(a.length, c - lead));
}
