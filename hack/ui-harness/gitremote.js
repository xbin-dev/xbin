// hack/ui-harness/gitremote.js — a real git repository host for the passes
// that import tiles from one (D290): `git http-backend` behind a small node
// HTTP server on 127.0.0.1 (an ephemeral port), serving the bare
// repositories a pass builds with plain git under its own directory. xbind
// reaches it as any smart-HTTP host — `http://127.0.0.1:<port>/acme/tiles`,
// or a folder of it, `…/acme/tiles/calendar` — once an admin allows imports
// from private hosts (127.0.0.1 is this server itself: lib.js privateHosts,
// D293) — and a pass changes what it
// publishes (a commit, a release tag) with git on the machine, between its
// steps, as a maintainer's CI would.
//
// Pushes over HTTP are off (git http-backend's own default without a
// signed-in user): the repositories change only through the pass. Partial
// fetches and fetches of a commit by id are on, as on a large host.
//
//   const remote = await gitRemote(dir)        // dir: the pass's scratch, made here
//   const repo = remote.repo('acme/tiles')     // a bare repository, HEAD main, and a work clone
//   repo.commit({'calendar/xbin.json': '{…}'}, 'Add the calendar')   → the commit id
//   repo.tag('calendar-v1.0.0')                // on the last commit, pushed
//   const back = repo.breakFetch(commit)       // its root tree out of the bare repository: refs list, a fetch of it fails
//   back()                                     // and in again
//   remote.rename('acme/tiles', 'acme/tiles-new')  // the repository renamed, as GitHub does: every request under the
//                                              // old name (with .git or without) answers 301 to the same one under the new
//   remote.take('acme/tiles')                  // someone took the old name: the redirect ends, a fresh empty repository there
//   repo.url  /  remote.url                    // http://127.0.0.1:<port>/acme/tiles  /  …:<port>
//   remote.requests                            // [method, path] of each request
//   await remote.close()                       // and its directory removed
//
// Private repositories (D296, the importSignIn pass):
//   const remote = await gitRemote(dir, { https: true })   // over TLS: a certificate made here (openssl), remote.ca its PEM file
//   repo.requireSignIn('ana', token)           // Basic auth for this repository alone: 401 without it, 401 for another
//   remote.signIns                             // [{repo, sent, ok}] of each request to such a repository — never what was sent
//   const sshd = await sshServer(dir)          // an sshd of the pass's own on a free high port (null, with sshd.why, where there is none)
//   sshd.url(repo)                             // ssh://<user>@127.0.0.1:<port>/<bare repository>
//   sshd.authorize(publicKeyLine)              // lets in that key alone; sshd.newHostKey() then sshd.restart(): another host key
//   await sshd.stop()
'use strict';
const http = require('http');
const https = require('https');
const net = require('net');
const os = require('os');
const fs = require('fs');
const path = require('path');
const { spawn, spawnSync, execFileSync } = require('child_process');

// one identity and no configuration of this machine's in the pass's git
const GIT_ENV = {
  GIT_CONFIG_NOSYSTEM: '1', GIT_CONFIG_GLOBAL: '/dev/null', GIT_TERMINAL_PROMPT: '0',
  GIT_AUTHOR_NAME: 'Calendar Maintainer', GIT_AUTHOR_EMAIL: 'maintainer@example.org',
  GIT_COMMITTER_NAME: 'Calendar Maintainer', GIT_COMMITTER_EMAIL: 'maintainer@example.org',
};
const env = () => ({ PATH: process.env.PATH, HOME: process.env.HOME || '/nonexistent', ...GIT_ENV });
const git = (cwd, ...args) => execFileSync('git', args, { cwd, env: env(), stdio: ['ignore', 'pipe', 'pipe'] }).toString().trim();

class Repo {
  constructor(remote, name) {
    this.remote = remote;
    this.name = name;
    this.bare = path.join(remote.root, `${name}.git`);
    this.work = path.join(remote.dir, 'work', name);
    fs.mkdirSync(this.bare, { recursive: true });
    git(this.bare, 'init', '-q', '--bare', '-b', 'main');
    git(this.bare, 'config', 'uploadpack.allowFilter', 'true');
    git(this.bare, 'config', 'uploadpack.allowAnySHA1InWant', 'true');
    git(this.bare, 'config', 'http.receivepack', 'false');
    fs.mkdirSync(this.work, { recursive: true });
    git(this.work, 'init', '-q', '-b', 'main');
    this.n = 0;
  }
  get url() { return `${this.remote.url}/${this.name}`; }
  // commit(files, subject): write (a null content removes the file), commit, push main
  commit(files, subject) {
    for (const [f, c] of Object.entries(files)) {
      const p = path.join(this.work, f);
      if (c === null) { fs.rmSync(p, { force: true }); continue; }
      fs.mkdirSync(path.dirname(p), { recursive: true });
      fs.writeFileSync(p, c);
    }
    git(this.work, 'add', '-A');
    // a date of its own a minute apart: two commits never share one
    const at = new Date(Date.UTC(2026, 11, 1, 9, this.n++)).toISOString();
    execFileSync('git', ['commit', '-q', '--allow-empty', '-m', subject], { cwd: this.work, env: { ...env(), GIT_AUTHOR_DATE: at, GIT_COMMITTER_DATE: at } });
    git(this.work, 'push', '-q', this.bare, 'main');
    return this.head();
  }
  head() { return git(this.work, 'rev-parse', 'HEAD'); }
  // tag(name, commit?): a release tag, pushed
  tag(name, commit) {
    git(this.work, 'tag', name, commit || 'HEAD');
    git(this.work, 'push', '-q', this.bare, `refs/tags/${name}`);
  }
  // requireSignIn(user, secret): fetches of this repository need Basic auth with exactly these
  requireSignIn(user, secret) { this.remote.auth.set(this.name, { user, secret }); }
  // breakFetch(commit) → put back: the commit's root tree moved out of the
  // bare repository (a push of a few objects keeps them loose), so its refs
  // still list and a fetch of it fails — a host whose fetches fail (D293's
  // state.fetch); put back() moves it in again
  breakFetch(commit) {
    const tree = git(this.work, 'rev-parse', `${commit}^{tree}`);
    const obj = path.join(this.bare, 'objects', tree.slice(0, 2), tree.slice(2));
    if (!fs.existsSync(obj)) throw new Error(`breakFetch: ${tree} isn't a loose object of ${this.bare}`);
    fs.renameSync(obj, `${obj}.away`);
    return () => fs.renameSync(`${obj}.away`, obj);
  }
}

class GitRemote {
  constructor(dir, { https: tls = false } = {}) {
    this.dir = dir;
    this.root = path.join(dir, 'srv');
    fs.mkdirSync(this.root, { recursive: true });
    this.requests = [];
    this.repos = new Map();
    this.tls = tls;
    this.auth = new Map();   // repository → {user, secret}: Basic auth required
    this.signIns = [];       // what each request to such a repository carried: {repo, sent, ok} (never the secret)
    this.moved = new Map(); // a renamed repository's old path ("/acme/tiles", "/acme/tiles.git") → its new one
  }
  // the repository a request's path is under, when it requires a sign-in
  guarded(p) {
    for (const [name, a] of this.auth) if (p === `/${name}` || p.startsWith(`/${name}/`) || p.startsWith(`/${name}.git/`) || p === `/${name}.git`) return { name, ...a };
    return null;
  }
  // false: answered 401 (no credentials, or the wrong ones)
  signedIn(req, res, p) {
    const g = this.guarded(p);
    if (!g) return true;
    const m = /^Basic\s+(\S+)$/i.exec(req.headers.authorization || '');
    const got = m ? Buffer.from(m[1], 'base64').toString() : null;
    const i = got === null ? -1 : got.indexOf(':');
    const ok = i >= 0 && got.slice(0, i) === g.user && got.slice(i + 1) === g.secret;
    this.signIns.push({ repo: g.name, sent: got !== null, ok });
    if (ok) return true;
    res.writeHead(401, { 'WWW-Authenticate': 'Basic realm="git"', 'Content-Type': 'text/plain' });
    res.end('sign in\n');
    return false;
  }
  repo(name) {
    if (!this.repos.has(name)) this.repos.set(name, new Repo(this, name));
    return this.repos.get(name);
  }
  // rename(from, to) → the repository at its new name: its bare repository
  // and work clone moved, and every request under from's paths redirected
  // (301, an absolute Location) to the same request under to's, as GitHub
  // answers for a renamed repository while nobody takes the old name
  rename(from, to) {
    const r = this.repos.get(from);
    if (!r || this.repos.has(to)) throw new Error(`rename: ${from} isn't a repository here, or ${to} is one`);
    const bare = path.join(this.root, `${to}.git`), work = path.join(this.dir, 'work', to);
    for (const d of [bare, work]) fs.mkdirSync(path.dirname(d), { recursive: true });
    fs.renameSync(r.bare, bare);
    fs.renameSync(r.work, work);
    Object.assign(r, { name: to, bare, work });
    this.repos.delete(from);
    this.repos.set(to, r);
    this.moved.set(`/${from}`, `/${to}`).set(`/${from}.git`, `/${to}.git`);
    return r;
  }
  // take(name) → a fresh empty repository under a name a rename left: its redirect ends
  take(name) {
    this.moved.delete(`/${name}`);
    this.moved.delete(`/${name}.git`);
    return this.repo(name);
  }
  // movedTo(p): where a request for path p redirects ('' none) — under the longest old path it is under
  movedTo(p) {
    let best = '';
    for (const from of this.moved.keys()) if ((p === from || p.startsWith(`${from}/`)) && from.length > best.length) best = from;
    return best ? this.moved.get(best) + p.slice(best.length) : '';
  }

  // the CGI bridge: the request as git http-backend's environment and stdin,
  // its header block back as the response's status and headers
  handle(req, res) {
    const u = new URL(req.url, 'http://x');
    this.requests.push([req.method, u.pathname]);
    const to = this.movedTo(decodeURIComponent(u.pathname));
    if (to) { req.resume(); res.writeHead(301, { Location: `${this.url}${to}${u.search}` }); res.end(); return; }
    if (!this.signedIn(req, res, decodeURIComponent(u.pathname))) { req.resume(); return; }
    const cgi = spawn('git', ['http-backend'], { env: {
      ...env(), GIT_PROJECT_ROOT: this.root, GIT_HTTP_EXPORT_ALL: '1',
      REQUEST_METHOD: req.method, PATH_INFO: decodeURIComponent(u.pathname), QUERY_STRING: u.search.slice(1),
      CONTENT_TYPE: req.headers['content-type'] || '', REMOTE_ADDR: '127.0.0.1',
      ...(req.headers['content-encoding'] ? { HTTP_CONTENT_ENCODING: req.headers['content-encoding'] } : {}),
      ...(req.headers['git-protocol'] ? { GIT_PROTOCOL: req.headers['git-protocol'] } : {}),
    } });
    req.pipe(cgi.stdin);
    let head = Buffer.alloc(0), sent = false;
    cgi.stdout.on('data', (chunk) => {
      if (sent) { res.write(chunk); return; }
      head = Buffer.concat([head, chunk]);
      const at = head.indexOf('\r\n\r\n'), alt = head.indexOf('\n\n');
      const end = at >= 0 ? at : alt;
      if (end < 0) return;
      const lines = head.slice(0, end).toString().split(/\r?\n/);
      let status = 200;
      for (const l of lines) {
        const i = l.indexOf(':');
        if (i < 0) continue;
        const k = l.slice(0, i).trim(), v = l.slice(i + 1).trim();
        if (k.toLowerCase() === 'status') status = parseInt(v, 10) || 200;
        else res.setHeader(k, v);
      }
      res.writeHead(status);
      sent = true;
      res.write(head.slice(end + (at >= 0 ? 4 : 2)));
    });
    cgi.stderr.on('data', () => { });
    cgi.on('close', () => { if (!sent) { res.writeHead(500); } res.end(); });
    cgi.on('error', () => { if (!sent) res.writeHead(500); res.end(); });
  }

  listen() {
    const h = (req, res) => this.handle(req, res);
    if (this.tls) {
      // a certificate of its own for 127.0.0.1, which the gitca xbind's git trusts (XBIN_HARNESS_GIT_CAINFO)
      const key = path.join(this.dir, 'tls-key.pem');
      this.ca = path.join(this.dir, 'tls-cert.pem');
      execFileSync('openssl', ['req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-keyout', key, '-out', this.ca, '-days', '2',
        '-subj', '/CN=127.0.0.1', '-addext', 'subjectAltName=IP:127.0.0.1,DNS:localhost'], { stdio: 'ignore' });
      this.server = https.createServer({ key: fs.readFileSync(key), cert: fs.readFileSync(this.ca) }, h);
    } else this.server = http.createServer(h);
    return new Promise((resolve, reject) => {
      this.server.once('error', reject);
      this.server.listen(0, '127.0.0.1', () => {
        this.port = this.server.address().port;
        this.url = `${this.tls ? 'https' : 'http'}://127.0.0.1:${this.port}`;
        resolve(this);
      });
    });
  }
  // close(): the server stops and the repositories go (the directory gitRemote made, checked there)
  async close() {
    await new Promise((r) => (this.server ? this.server.close(() => r()) : r()));
    fs.rmSync(this.dir, { recursive: true, force: true });
  }
}

// gitRemote(dir, {https}) → a started remote: its repositories under dir/srv, their work clones under dir/work
async function gitRemote(dir, opts = {}) {
  // a pass's own scratch directory, emptied: never a short or relative path
  if (!path.isAbsolute(dir) || path.resolve(dir).split('/').filter(Boolean).length < 3 || !/gitremote/.test(path.basename(dir))) throw new Error(`gitRemote: ${dir} isn't a pass's gitremote scratch directory`);
  fs.rmSync(dir, { recursive: true, force: true });
  fs.mkdirSync(dir, { recursive: true });
  return new GitRemote(dir, opts).listen();
}

// ---- an sshd of the pass's own (D296's ssh sign-ins) ----

// The ports this machine keeps for other work: never one of ours.
const RESERVED = new Set([2222, 8697, 8891, 8893, 9874]);
function freePort() {
  return new Promise((resolve, reject) => {
    const tryOne = (n) => {
      const srv = net.createServer();
      srv.once('error', reject);
      srv.listen(0, '127.0.0.1', () => {
        const p = srv.address().port;
        srv.close(() => (p >= 10000 && !RESERVED.has(p) ? resolve(p) : n > 0 ? tryOne(n - 1) : reject(new Error('no free high port'))));
      });
    };
    tryOne(50);
  });
}
const SSHD = ['/usr/bin/sshd', '/usr/sbin/sshd'].find((p) => { try { return fs.statSync(p).isFile(); } catch { return false; } }) || '';

class SSHServer {
  constructor(dir) { this.dir = dir; this.user = os.userInfo().username; this.proc = null; }
  newHostKey() {
    const hk = path.join(this.dir, 'host_key');
    fs.rmSync(hk, { force: true }); fs.rmSync(`${hk}.pub`, { force: true });
    execFileSync('ssh-keygen', ['-q', '-t', 'ed25519', '-N', '', '-f', hk], { stdio: 'ignore' });
  }
  async start() {
    const conf = path.join(this.dir, 'sshd_config');
    fs.writeFileSync(conf, [`Port ${this.port}`, 'ListenAddress 127.0.0.1', `HostKey ${path.join(this.dir, 'host_key')}`,
      `AuthorizedKeysFile ${path.join(this.dir, 'authorized_keys')}`, `PidFile ${path.join(this.dir, 'sshd.pid')}`, 'StrictModes no',
      'PasswordAuthentication no', 'KbdInteractiveAuthentication no', 'UsePAM no', 'LogLevel ERROR', ''].join('\n'), { mode: 0o600 });
    // (its words into a file: a pipe would keep this process alive after a stop, held by a session's child)
    const log = path.join(this.dir, 'sshd.log');
    const fd = fs.openSync(log, 'a');
    this.proc = spawn(SSHD, ['-D', '-e', '-f', conf], { stdio: ['ignore', 'ignore', fd] });
    fs.closeSync(fd);
    const err = () => { try { return fs.readFileSync(log, 'utf8'); } catch { return ''; } };
    for (let i = 0; i < 100; i++) {
      const up = await new Promise((r) => { const c = net.connect(this.port, '127.0.0.1', () => { c.destroy(); r(true); }); c.on('error', () => r(false)); });
      if (up) return '';
      if (this.proc.exitCode !== null) break;
      await new Promise((r) => setTimeout(r, 50));
    }
    await this.stop();
    return `sshd didn't listen: ${err().trim().split('\n').slice(-2).join(' ') || 'no word from it'}`;
  }
  async stop() {
    const p = this.proc;
    this.proc = null;
    if (!p || p.exitCode !== null) return;
    await new Promise((r) => { p.once('exit', r); p.kill('SIGKILL'); });
  }
  async restart() { await this.stop(); return this.start(); }
  authorize(line) { fs.writeFileSync(path.join(this.dir, 'authorized_keys'), `${String(line).trim()}\n`, { mode: 0o600 }); }
  url(repo) { return `ssh://${this.user}@127.0.0.1:${this.port}${repo.bare}`; }
}

// sshServer(dir) → a started sshd as this user (a non-root sshd lets in its
// own user alone), its host key and authorized_keys in dir; or {why} where
// this machine can't run one
async function sshServer(dir) {
  if (!SSHD) return { why: 'no sshd on this machine (/usr/bin/sshd, /usr/sbin/sshd)' };
  for (const tool of ['ssh-keygen', 'ssh']) if (spawnSync('sh', ['-c', `command -v ${tool}`], { stdio: 'ignore' }).status !== 0) return { why: `no ${tool} on this machine` };
  fs.mkdirSync(dir, { recursive: true });
  const s = new SSHServer(dir);
  s.newHostKey();
  fs.writeFileSync(path.join(dir, 'authorized_keys'), '', { mode: 0o600 });
  s.port = await freePort();
  const why = await s.start();
  return why ? { why } : s;
}

module.exports = { gitRemote, sshServer };
