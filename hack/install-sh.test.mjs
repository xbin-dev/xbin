// hack/install-sh.test.mjs — unit tests for deploy/install.sh's host-editing
// helpers, run by `make js-test` (part of `make check`): node's built-in
// runner plus bash, no root, nothing outside a temp dir. The installer is
// one script that acts on the host as soon as it runs, so the functions
// under test are cut out of it by name and driven against temp files:
//   - the AppArmor block in /etc/apparmor.d/local/fusermount3 (D110):
//     written, replaced in place (the hand-written QA-box block included),
//     never duplicated, removed when the stock profile covers the workspace,
//     other lines kept, a hand-broken file left alone, paths escaped;
//   - the VM policy it writes for a never-configured workspace (D110):
//     xbind's JSON field names, never an existing file, backends and tile
//     sandboxes only on KVM;
//   - what it hands to xbind's user and relabels: the trees it wrote (bin,
//     rootfs, sdk) and the two directories themselves, never a walk of the
//     prefix or of the workspace inside it;
//   - an older Go of the server's own, which it names and leaves alone;
//   - /etc/fuse.conf: the limit of FUSE mounts as fusermount3 reads it, raised
//     where it is missing or lower, a higher one and every other line kept,
//     and an install goes on where the file can't be written.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync, writeFileSync, existsSync, mkdirSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const repo = join(dirname(fileURLToPath(import.meta.url)), '..');
const src = readFileSync(join(repo, 'deploy/install.sh'), 'utf8').split('\n');

// fn(name): the text of a top-level function — one line when it closes on
// its own line, else up to the first column-0 "}".
function fn(name) {
  const re = new RegExp(`^${name}\\(\\)\\s*\\{`);
  const i = src.findIndex((l) => re.test(l));
  assert.ok(i >= 0, `install.sh has no function ${name}`);
  if (src[i].trimEnd().endsWith('}')) return src[i];
  const j = src.findIndex((l, k) => k > i && l === '}');
  return src.slice(i, j + 1).join('\n');
}
const assign = (name) => {
  const l = src.find((x) => x.startsWith(`${name}=`));
  assert.ok(l, `install.sh sets no ${name}`);
  return l;
};

const lib = [
  'set -euo pipefail',
  ...['ok', 'warn', 'have'].map(fn),
  assign('AA_BEGIN'), assign('AA_END'),
  ...['aa_path_escape', 'aa_fuse_block', 'aa_block_of', 'aa_markers_ok', 'aa_replace_block',
    'aa_fuse_covered', 'aa_fuse_plan', 'aa_fuse_manual', 'aa_fuse_warn',
    'vm_policy_file', 'vm_have', 'vm_emulation_ok', 'vm_policy_json', 'setup_vm_policy'].map(fn),
].join('\n');

const dir = mkdtempSync(join(tmpdir(), 'xbin-install-test-'));
process.on('exit', () => rmSync(dir, { recursive: true, force: true }));

// sh(script, env): run lib + script in bash; returns {out, code}.
function sh(script, env = {}) {
  try {
    const out = execFileSync('bash', ['-c', `${lib}\n${script}`], {
      env: { PATH: process.env.PATH, B: '', R: '', G: '', Y: '', RED: '', C: '', ...env },
      encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'],
    });
    return { out, code: 0 };
  } catch (e) {
    return { out: `${e.stdout}${e.stderr}`, code: e.status };
  }
}

// The stock Ubuntu 26.04 profile's shape: the rules aa_fuse_covered reads,
// and the include the block rides on.
const profile = (include = true) => `abi <abi/5.0>,
include <tunables/global>
@{fuse_types} = {fuse,fuse.*,fuseblk,fusectl}
profile fusermount3 /usr/bin/fusermount3 {
  mount fstype=@{fuse_types} options=(nosuid,nodev) options in (ro,rw,noatime,dirsync,nodiratime,noexec,sync) -> @{HOME}/**/,
  mount fstype=@{fuse_types} options=(nosuid,nodev) options in (ro,rw,noatime,dirsync,nodiratime,noexec,sync) -> /mnt/{,**/},
  mount fstype=@{fuse_types} options=(nosuid,nodev) options in (ro,rw,noatime,dirsync,nodiratime,noexec,sync) -> /tmp/**/,
  umount @{HOME}/**/,
  umount /mnt/{,**/},
  umount /tmp/**/,
${include ? '  include if exists <local/fusermount3>\n' : ''}}
`;

// What was put on the QA box by hand before the installer knew how.
const handBlock = `# BEGIN xbin (install.sh) — encrypted resources (gocryptfs) under the workspace
mount fstype=@{fuse_types} options=(nosuid,nodev) options in (ro,rw,noatime,dirsync,nodiratime,noexec,sync) -> /opt/xbin/workspace/.xbin/resenc/**/,
umount /opt/xbin/workspace/.xbin/resenc/**/,
# END xbin
`;

const block = (d) => sh(`aa_fuse_block '${d}'`).out;
let n = 0;
const file = (text) => {
  const p = join(dir, `f${n++}`);
  if (text !== null) writeFileSync(p, text);
  return p;
};
// replace(localText|null, blockText) → the new local file text.
const replace = (local, blk) => sh(`aa_replace_block '${file(local)}' '${file(blk)}'`).out;

test('the block: quoted path, the stock rule shape, the markers', () => {
  const b = block('/opt/xbin/workspace/.xbin/resenc');
  assert.equal(b, `# BEGIN xbin (install.sh) — encrypted resources (gocryptfs) under the workspace
mount fstype=@{fuse_types} options=(nosuid,nodev) options in (ro,rw,noatime,dirsync,nodiratime,noexec,sync) -> "/opt/xbin/workspace/.xbin/resenc/**/",
umount "/opt/xbin/workspace/.xbin/resenc/**/",
# END xbin
`);
});

test('paths are escaped for AppArmor; control characters are refused', () => {
  assert.equal(sh(`aa_path_escape '/srv/my ws/a[b]{c}*d?e^f"g\\h@x'`).out,
    '/srv/my ws/a\\[b\\]\\{c\\}\\*d\\?e\\^f\\"g\\\\h\\@x');
  assert.equal(sh('aa_path_escape "/opt/xbin/workspace"').out, '/opt/xbin/workspace');
  assert.notEqual(sh(`aa_path_escape $'/srv/a\\nb'`).code, 0);
  assert.notEqual(sh(`aa_fuse_block $'/srv/a\\tb'`).code, 0);
});

test('replace: a missing or empty file gets just the block', () => {
  const b = block('/opt/xbin/workspace/.xbin/resenc');
  assert.equal(replace(null, b), b);
  assert.equal(replace('', b), b);
});

test('replace: other lines are kept, the block is appended once', () => {
  const b = block('/opt/xbin/workspace/.xbin/resenc');
  const admin = '# site rule\n/srv/fuse/** rw,\n';
  const once = replace(admin, b);
  assert.equal(once, admin + b);
  assert.equal(replace(once, b), once, 'idempotent');
  // a last line without its newline still ends before the block
  assert.equal(replace('/srv/x r,', b), `/srv/x r,\n${b}`);
});

test('replace: the hand-written QA-box block is replaced in place, not duplicated', () => {
  const b = block('/opt/xbin/workspace/.xbin/resenc');
  const out = replace(`# before\n${handBlock}# after\n`, b);
  assert.equal(out, `# before\n${b}# after\n`);
  assert.equal(out.split('# BEGIN xbin').length, 2);
});

test('replace: duplicated blocks collapse into one, at the first', () => {
  const b = block('/w/.xbin/resenc');
  assert.equal(replace(`a\n${handBlock}b\n${handBlock}c\n`, b), `a\n${b}b\nc\n`);
});

test('replace: an empty block removes it and keeps the rest', () => {
  assert.equal(replace(`a\n${handBlock}b\n`, ''), 'a\nb\n');
});

test('markers: balanced pairs pass; a lone or nested marker fails', () => {
  const ok = (t) => sh(`aa_markers_ok '${file(t)}'`).code === 0;
  assert.ok(ok(''));
  assert.ok(ok(`x\n${handBlock}${handBlock}`));
  assert.ok(sh(`aa_markers_ok '${join(dir, 'missing')}'`).code === 0);
  assert.ok(!ok('# BEGIN xbin (install.sh)\nmount -> /x/,\n'));
  assert.ok(!ok('mount -> /x/,\n# END xbin\n'));
  assert.ok(!ok('# BEGIN xbin (install.sh)\n# BEGIN xbin (install.sh)\n# END xbin\n'));
});

// plan(workspace, {profile, local, enabled}) → "STATE COVERED DIR"
function plan(ws, { prof = profile(), local = null, enabled = true } = {}) {
  const p = file(prof);
  const l = file(local);
  const r = sh(`aa_enabled() { ${enabled ? 'true' : 'false'}; }
AA_PROFILE='${p}' AA_LOCAL='${l}' WORKSPACE='${ws}'
aa_fuse_plan; echo "$AA_STATE $AA_COVERED $AA_DIR"`);
  assert.equal(r.code, 0, r.out);
  return r.out.trim();
}

test('plan: /opt needs the block; written, it is current', () => {
  assert.equal(plan('/opt/xbin/workspace'), 'write 0 /opt/xbin/workspace/.xbin/resenc');
  const b = block('/opt/xbin/workspace/.xbin/resenc');
  assert.equal(plan('/opt/xbin/workspace', { local: `x\n${b}` }), 'current 0 /opt/xbin/workspace/.xbin/resenc');
  // the hand-written block differs (unquoted) → rewritten once
  assert.equal(plan('/opt/xbin/workspace', { local: handBlock }), 'write 0 /opt/xbin/workspace/.xbin/resenc');
  // the workspace moved → the old block is replaced
  assert.equal(plan('/srv/ws', { local: b }), 'write 0 /srv/ws/.xbin/resenc');
});

test('plan: a workspace the stock profile already allows needs no block', () => {
  assert.equal(plan('/home/xbin/ws'), 'current 1 /home/xbin/ws/.xbin/resenc');
  assert.equal(plan('/tmp/ws'), 'current 1 /tmp/ws/.xbin/resenc');
  assert.equal(plan('/mnt/data/ws'), 'current 1 /mnt/data/ws/.xbin/resenc');
  // a stale block from an earlier path is dropped
  assert.equal(plan('/home/xbin/ws', { local: handBlock }), 'write 1 /home/xbin/ws/.xbin/resenc');
  // /media is allowed by the real profile, not by this one: checked, not assumed
  assert.equal(plan('/media/ws'), 'write 0 /media/ws/.xbin/resenc');
});

test('plan: skips cleanly, or says why it cannot write', () => {
  assert.equal(plan('/opt/xbin/workspace', { enabled: false }), 'skip 0');
  assert.equal(sh(`aa_enabled() { true; }
AA_PROFILE='${join(dir, 'no-profile')}' WORKSPACE=/opt/w; aa_fuse_plan; echo "$AA_STATE"`).out.trim(), 'skip');
  assert.equal(plan('/opt/xbin/workspace', { prof: profile(false) }), 'noinclude 0 /opt/xbin/workspace/.xbin/resenc');
  assert.equal(plan('/opt/xbin/workspace', { local: '# BEGIN xbin (install.sh)\nmount -> /x/,\n' }),
    'badmarks 0 /opt/xbin/workspace/.xbin/resenc');
});

test('warnings print root commands that work when pasted', () => {
  const p = file(profile());
  const local = file(null);
  const r = sh(`aa_enabled() { true; }
AA_PROFILE='${p}' AA_LOCAL='${local}' WORKSPACE=/srv/ws
aa_fuse_plan; aa_fuse_warn`);
  assert.equal(r.code, 0, r.out);
  // the commands as printed, from "sudo tee" to the reload, run without sudo
  const cmds = r.out.slice(r.out.indexOf('sudo tee'), r.out.indexOf('\n', r.out.indexOf('sudo apparmor_parser')));
  assert.match(cmds, new RegExp(`apparmor_parser -r ${p.replace(/[/.]/g, '\\$&')}$`));
  execFileSync('bash', ['-c', `apparmor_parser() { :; }\n${cmds.replace(/^sudo /gm, '')}`]);
  assert.equal(readFileSync(local, 'utf8'), block('/srv/ws/.xbin/resenc'));
});

test('all that a run wrote is on the drive before it ends, and nobody waits for it: after the start', () => {
  const run = (sync) => sh(`${['run_plan', 'to_drive'].map(fn).join('\n')}
info() { :; }; sync() { echo "sync $*"; ${sync}; }; PREFIX=/opt/xbin
install_files() { echo files; }; start_service() { echo started; }
STEPS=("install_files::swap the files" "start_service::start the unit"); run_plan`).out.split('\n').map((l) => l.trim()).filter(Boolean);
  assert.deepEqual(run('return 0'), ['files', 'started', 'sync -f /opt/xbin']);
  assert.deepEqual(run('[ $# = 0 ]'), ['files', 'started', 'sync -f /opt/xbin', 'sync'], 'a sync that knows no -f');
});

test('the VM policy: xbind\'s field names, terminals on, backends and tiles only on KVM', () => {
  const policyGo = readFileSync(join(repo, 'internal/vm/policy.go'), 'utf8');
  for (const b of ['true', 'false']) {
    const j = JSON.parse(sh(`vm_policy_json ${b} ${b}`).out);
    assert.deepEqual(j, { terminals: true, backends: b === 'true', tiles: b === 'true' });
    for (const k of Object.keys(j)) assert.match(policyGo, new RegExp(`json:"${k}"`), `policy.go has no field ${k}`);
  }
});

// vm(setup): run setup_vm_policy in user mode against a temp prefix/workspace;
// kvm decides vm_kvm_ok (the host's /dev/kvm must not leak into the test).
function vm({ assets = [], kvm = false, existing = null } = {}) {
  const root = join(dir, `vm${n++}`);
  mkdirSync(join(root, 'bin'), { recursive: true });
  for (const a of assets) writeFileSync(join(root, 'bin', a), '');
  const ws = join(root, 'workspace');
  const f = join(ws, '.xbin/vm/policy.json');
  if (existing !== null) { mkdirSync(dirname(f), { recursive: true }); writeFileSync(f, existing); }
  const r = sh(`vm_kvm_ok() { ${kvm ? 'true' : 'false'}; }
MODE=user PREFIX='${root}' WORKSPACE='${ws}'; setup_vm_policy`);
  assert.equal(r.code, 0, r.out);
  return { out: r.out, policy: existsSync(f) ? readFileSync(f, 'utf8') : null };
}
const common = ['xbin-vmagent', 'vmlinux', 'mkfs.erofs'];
const emu = ['qemu-system-x86_64', 'qemu-bios-microvm.bin', 'qemu-pvh.bin', 'vhost-device-vsock'];

test('VM policy: written when never configured', () => {
  assert.deepEqual(JSON.parse(vm({ assets: [...common, 'firecracker'], kvm: true }).policy), { terminals: true, backends: true, tiles: true });
  // no usable KVM: emulated VMs — terminals only (tile sandboxes too stay
  // off: tilesEmulated is the admin's call, never the installer's)
  assert.deepEqual(JSON.parse(vm({ assets: [...common, ...emu] }).policy), { terminals: true, backends: false, tiles: false });
});

test('VM policy: an existing file is never touched, "off" included', () => {
  const off = '{\n  "terminals": false,\n  "backends": false\n}';
  const r = vm({ assets: [...common, 'firecracker'], kvm: true, existing: off });
  assert.equal(r.policy, off);
  assert.match(r.out, /already set .* never rewritten/);
});

test('VM policy: nothing without the VM pieces', () => {
  assert.equal(vm({ assets: [] }).policy, null);
  assert.equal(vm({ assets: [...common] }).policy, null, 'neither firecracker+KVM nor emulation');
  assert.equal(vm({ assets: ['firecracker', ...emu], kvm: true }).policy, null, 'no guest kernel/agent/mkfs');
});

test('KVM usability is an open of /dev/kvm, never `test -r/-w`', () => {
  // Ubuntu 26.04's /usr/bin/test (uutils) ignores supplementary groups, so
  // `runuser -u xbin -- test -r /dev/kvm` said "no" for a kvm-group member
  // and the QA box got backends off. Open it the way internal/vm does.
  const f = fn('vm_kvm_ok');
  assert.match(f, /<>\/dev\/kvm/);
  assert.doesNotMatch(f, /\btest -[rw]\b/);
});

// ---- what the installer hands to xbind's user --------------------------------
// install_files, run for real in a temp prefix. chown (root's, in system
// mode) is a function that records its arguments, and fails for a path that
// isn't there, so a tree is known to be handed over where the test names it.
const filesLib = ['info', 'die', 'own_tree', 'install_files', 'selinux_relabel'].map(fn).join('\n');
const put = (p, text = '') => { mkdirSync(dirname(p), { recursive: true }); writeFileSync(p, text); };
const lines = (p) => (existsSync(p) ? readFileSync(p, 'utf8').split('\n').filter(Boolean) : []);
let nf = 0;
function installFiles({ mode = 'system', upgrade = true, sdk = true, wsOutside = false, wsExists = upgrade } = {}) {
  const d = join(dir, `files${nf++}`);
  const prefix = join(d, 'opt'), stage = join(d, 'stage'), log = join(d, 'chown.log');
  const ws = wsOutside ? join(d, 'data/ws') : join(prefix, 'workspace');
  for (const b of ['xbind', 'bx', 'fuse-overlayfs', 'gocryptfs', 'sealed/agent-0abc']) put(join(stage, 'bin', b), b);
  put(join(stage, 'rootfs/etc/xbin-base-version'), 'v2');
  put(join(stage, 'rootfs/usr/bin/sudo'));
  put(join(stage, 'sdk/go.mod'));
  if (upgrade) {
    put(join(prefix, 'bin/xbind'), 'old');
    put(join(prefix, 'rootfs/etc/xbin-base-version'), 'v1');
    put(join(prefix, 'sdk/go.mod'), 'old');
    put(join(prefix, '.cache/go-build/x'));
  }
  if (wsExists) {
    put(join(ws, 'apps/notes/data/n.db'), 'kept');
    put(join(ws, '.xbin/term/t1/upper/var/lib/postgresql/PG_VERSION')); // a sandbox user's own
  }
  const r = sh(`${filesLib}
stop_running() { :; }
chown() { [ -e "\${@: -1}" ] || { echo "chown of a missing path: $*" >&2; return 1; }; printf '%s\\n' "$*" >>"$LOG"; }
install_files`, {
    MODE: mode, XBIN_USER: 'xbin', PREFIX: prefix, WORKSPACE: ws, LOG: log, BX_LINK: join(d, 'link/bx'),
    XBIN_PREBUILT_BIN: join(stage, 'bin'), XBIN_ROOTFS_DIR: join(stage, 'rootfs'), XBIN_SDK_SRC: sdk ? join(stage, 'sdk') : '',
  });
  assert.equal(r.code, 0, r.out);
  const calls = lines(log);
  return {
    prefix, ws,
    walked: calls.filter((c) => c.startsWith('-R ')).map((c) => c.slice(3)).sort(),
    single: calls.filter((c) => !c.startsWith('-R ')),
  };
}
const own = (...paths) => paths.map((p) => `xbin:xbin ${p}`);

test('an upgrade hands over the trees it wrote and never walks the prefix or the workspace', () => {
  const r = installFiles();
  // each new tree under its staging name: handed over before it is in place
  assert.deepEqual(r.walked, own(`${r.prefix}/bin`, `${r.prefix}/rootfs.new`, `${r.prefix}/sdk.new`));
  assert.deepEqual(r.single, own(r.prefix, r.ws), 'the two directories themselves');
  assert.equal(readFileSync(join(r.prefix, 'rootfs/etc/xbin-base-version'), 'utf8'), 'v2');
  assert.equal(readFileSync(join(r.prefix, 'rootfs-v1/etc/xbin-base-version'), 'utf8'), 'v1', 'the old base is preserved');
  assert.equal(readFileSync(join(r.prefix, 'bin/sealed/agent-0abc'), 'utf8'), 'sealed/agent-0abc');
  assert.equal(readFileSync(join(r.ws, 'apps/notes/data/n.db'), 'utf8'), 'kept');
});

test('a fresh install hands over the same trees and the workspace directory it made', () => {
  const r = installFiles({ upgrade: false });
  assert.deepEqual(r.walked, own(`${r.prefix}/bin`, `${r.prefix}/rootfs.new`, `${r.prefix}/sdk.new`));
  assert.deepEqual(r.single, own(r.prefix, r.ws));
  assert.ok(existsSync(r.ws));
});

test('a kept SDK is not walked again', () => {
  const r = installFiles({ sdk: false });
  assert.deepEqual(r.walked, own(`${r.prefix}/bin`, `${r.prefix}/rootfs.new`));
  assert.equal(readFileSync(join(r.prefix, 'sdk/go.mod'), 'utf8'), 'old');
});

test('a workspace outside the prefix: its directory is handed over only when this run made it', () => {
  const kept = installFiles({ wsOutside: true });
  assert.deepEqual(kept.single, own(kept.prefix), 'an admin\'s own directory keeps its owner, as before');
  const made = installFiles({ wsOutside: true, wsExists: false });
  assert.deepEqual(made.single, own(made.prefix, made.ws));
  for (const r of [kept, made]) assert.deepEqual(r.walked, own(`${r.prefix}/bin`, `${r.prefix}/rootfs.new`, `${r.prefix}/sdk.new`));
});

test('user mode changes no owner', () => {
  const r = installFiles({ mode: 'user' });
  assert.deepEqual([r.walked, r.single], [[], []]);
  assert.equal(readFileSync(join(r.prefix, 'rootfs/etc/xbin-base-version'), 'utf8'), 'v2');
});

test('SELinux: the installed trees are relabelled, never the whole prefix', () => {
  const d = join(dir, 'selinux'), prefix = join(d, 'opt'), log = join(d, 'restorecon.log');
  for (const p of ['bin/xbind', 'rootfs/etc/hosts', 'workspace/apps/notes/data/n.db', 'rootfs-v1/etc/hosts']) put(join(prefix, p));
  const run = (state) => {
    rmSync(log, { force: true });
    const r = sh(`${filesLib}
getenforce() { echo "$SE"; }
restorecon() { printf '%s\\n' "$*" >>"$LOG"; }
selinux_relabel`, { SE: state, PREFIX: prefix, WORKSPACE: join(prefix, 'workspace'), UNIT_PATH: join(d, 'xbin.service'), LOG: log });
    assert.equal(r.code, 0, r.out);
    return lines(log);
  };
  // (no sdk in this prefix: a tree that isn't there is skipped)
  assert.deepEqual(run('Enforcing'), [join(d, 'xbin.service'), prefix, `-R ${prefix}/bin`, `-R ${prefix}/rootfs`]);
  assert.deepEqual(run('Permissive'), []);
});

test("the folder of the modules to load is made: openSUSE's systemd brings none", () => {
  for (const name of ['setup_kernel', 'setup_kvm']) {
    const text = fn(name).replaceAll('/etc/', `${mkdtempSync(join(dir, 'etc-'))}/`);
    const r = sh(`set -euo pipefail\nXBIN_USER=nobody\nmodprobe() { :; }; sysctl() { :; }; kvm_modprobe() { :; }; getent() { return 1; }\n${text}\n${name}`);
    assert.equal(r.code, 0, `${name}: ${r.out}`);
  }
});

test('no step of the installer walks the prefix or the workspace', () => {
  // `chown -R "$PREFIX"` re-owned a workspace of millions of files on every
  // upgrade, sandbox users' files included; `restorecon -R "$PREFIX"` walked
  // the same. Trees are named: "$PREFIX/bin", never the prefix itself.
  const walks = src.filter((l) => !/^\s*#/.test(l) && /\b(chown|chgrp|chmod|restorecon|chcon|setfacl)\b.*\s-[A-Za-z]*R\b/.test(l));
  assert.ok(walks.length > 0, 'the installer still hands its trees over');
  for (const l of walks) assert.doesNotMatch(l, /"\$(PREFIX|WORKSPACE)"/, l.trim());
});

// ---- /etc/fuse.conf ----------------------------------------------------------
// hack/dev-setup.sh takes the same functions out of install.sh by their markers,
// so they are cut out here the same way.
const fuseLib = (() => {
  const a = src.findIndex((l) => l.startsWith('# BEGIN fuse.conf')), b = src.findIndex((l) => l.startsWith('# END fuse.conf'));
  assert.ok(a >= 0 && b > a, 'install.sh has its fuse.conf functions between two markers');
  return src.slice(a, b + 1).join('\n');
})();
const fuse = (conf, script) => sh(`${fuseLib}\nFUSE_CONF='${conf}'\n${script}`);
const maxOf = (text) => Number(fuse(file(text), 'fuse_mount_max').out);
const HIGH = Number(fuse('/none', 'printf %s "$FUSE_MOUNT_MAX"').out);

// What Debian and Arch ship: every setting there is, commented out.
const stockConf = `# The file /etc/fuse.conf allows for the following parameters:
#
#user_allow_other

# mount_max = n - this option sets the maximum number of mounts.

#mount_max = 1000
`;

test('fuse.conf: the limit is what fusermount3 reads', () => {
  assert.equal(maxOf(null), 1000, 'no file: its default');
  assert.equal(maxOf(''), 1000);
  assert.equal(maxOf(stockConf), 1000, 'a comment sets nothing');
  assert.equal(maxOf('mount_max = 5000\n'), 5000);
  assert.equal(maxOf('  mount_max=5000   # ours\n'), 5000, 'its scanf takes any blanks, or none, and a comment after');
  assert.equal(maxOf('mount_max = 5000\r\nuser_allow_other\r\n'), 5000, 'the ends of lines of another system');
  assert.equal(maxOf('mount_max = 5000\nmount_max = 200\n'), 200, 'the last one counts');
  assert.equal(maxOf('mount_max = -1\n'), -1, 'no limit');
  assert.equal(maxOf('mount_max = many\nmount_maximum = 7\n'), 1000, 'not a number, not the setting');
});

// conf(text) → what the installer's step leaves of it: always the old text, and
// what it lacked after it.
function conf(text) {
  const p = file(text);
  const r = fuse(p, 'setup_fuse_conf; printf "left: %s\\n" "$(fuse_conf_lacks)"');
  assert.equal(r.code, 0, r.out);
  assert.match(r.out, /^left: $/m, 'nothing is left to do');
  const now = readFileSync(p, 'utf8');
  assert.ok(now.startsWith(text ?? ''), 'every line there was stays');
  return now.slice((text ?? '').length);
}

test('fuse.conf: a missing or a lower limit is raised, every line stays', () => {
  assert.ok(HIGH >= 10000, `a high one: ${HIGH}`);
  const go = readFileSync(join(repo, 'internal/resenc/mountlimit.go'), 'utf8').match(/^\tWantMountMax = (\d+)$/m);
  assert.equal(Number(go?.[1]), HIGH, 'what xbind and bx doctor tell people to set is what the installer sets');
  const line = `mount_max = ${HIGH}\n`;
  assert.equal(conf(null), `${line}user_allow_other\n`);
  assert.equal(conf(stockConf), `${line}user_allow_other\n`);
  assert.equal(conf(`${stockConf}user_allow_other\n`), line, 'what an installer from before leaves');
  assert.equal(conf('mount_max = 200 # for the backup job\nuser_allow_other\n'), line, 'the last one counts');
  assert.equal(conf(`${stockConf}${line}user_allow_other\n`), '', 'a second run changes nothing');
});

test('fuse.conf: a higher limit, and none, are kept', () => {
  for (const n of [HIGH, HIGH + 1, 1000000, -1]) assert.equal(conf(`user_allow_other\nmount_max = ${n}\n`), '', `mount_max = ${n}`);
  assert.equal(conf('mount_max = 1000000\n'), 'user_allow_other\n', 'the other setting alone is still added');
});

test("fuse.conf: a last line that doesn't end is ended, not glued to ours", () => {
  // fusermount3 reads no line without its end
  assert.equal(conf('user_allow_other'), `\nmount_max = ${HIGH}\n`);
  assert.equal(conf('user_allow_other\nmount_max = 1000000'), '\n', "the admin's own number counts from now on");
  assert.equal(conf('mount_max = 1000000\nuser_allow_other'), '\n');
});

test('fuse.conf: a new one is readable by everybody, a link stays a link', () => {
  const made = join(dir, 'made.conf');
  fuse(made, 'umask 077; setup_fuse_conf');
  assert.equal(sh(`stat -c %a '${made}' 2>/dev/null || stat -f %Lp '${made}'`).out.trim(), '644', 'fusermount3 opens it as the user who mounts');
  const target = file(stockConf), link = join(dir, 'link.conf');
  sh(`ln -s '${target}' '${link}'`);
  fuse(link, 'setup_fuse_conf');
  assert.equal(sh(`readlink '${link}'`).out.trim(), target);
  assert.match(readFileSync(target, 'utf8'), new RegExp(`^mount_max = ${HIGH}$`, 'm'));
});

test("fuse.conf: where it can't be written the install goes on, and root is told a command that works", { skip: process.getuid?.() === 0 && 'root writes everywhere' }, () => {
  const p = file('# site\nuser_allow_other'); // and its last line doesn't end
  sh(`chmod 444 '${p}'`);
  const r = fuse(p, 'setup_fuse_conf; echo went on');
  assert.equal(r.code, 0, r.out);
  assert.match(r.out, /went on/);
  assert.equal(readFileSync(p, 'utf8'), '# site\nuser_allow_other');
  assert.equal(r.out.replace('went on\n', ''), fuse(p, 'fuse_conf_warn').out, 'as a user install is');
  assert.match(r.out, /mount_max/i);
  const cmd = r.out.match(/printf .*$/m)[0];
  assert.match(cmd, /\| sudo tee -a /);
  sh(`chmod 644 '${p}'`);
  execFileSync('bash', ['-c', cmd.replace('sudo ', '')], { stdio: 'ignore' });
  assert.equal(readFileSync(p, 'utf8'), `# site\nuser_allow_other\nmount_max = ${HIGH}\n`);
  assert.equal(fuse(p, 'fuse_conf_warn').out, '', 'then there is nothing to say');
  // a system install plans the step, a user install only says it
  assert.match(fn('preflight_user'), /fuse_conf_warn/);
  assert.match(fn('build_plan'), /plan setup_fuse_conf/);
});

test("fuse.conf: openSUSE's fusermount3 reads /etc/fuse3.conf", () => {
  const where = (pkg) => sh(`PKG=${pkg}\n${fuseLib}\nprintf %s "$FUSE_CONF"`).out;
  assert.equal(where('zypper'), '/etc/fuse3.conf');
  for (const pkg of ['apt', 'dnf', 'pacman', '']) assert.equal(where(pkg), '/etc/fuse.conf', pkg);
  const at = (l) => src.findIndex((x) => x.startsWith(l));
  assert.ok(at('PKG=') >= 0 && at('PKG=') < at('# BEGIN fuse.conf'), 'the installer knows its package manager by then');
});

test('fuse.conf: the development setup takes the same functions', () => {
  const dev = readFileSync(join(repo, 'hack/dev-setup.sh'), 'utf8');
  const cut = dev.match(/^eval "\$\(sed -n '([^']+)' "\$repo\/deploy\/install\.sh"\)"$/m);
  assert.ok(cut, 'hack/dev-setup.sh cuts them out of deploy/install.sh');
  assert.equal(execFileSync('sed', ['-n', cut[1], join(repo, 'deploy/install.sh')], { encoding: 'utf8' }).trimEnd(), fuseLib);
  assert.match(dev, /fuse_conf_lacks/);
  assert.match(dev, /setup_fuse_conf/);
});

// A server whose own Go is older than the release's goes on with it, and the
// installer says so in one line. (The unit's PATH: that one comes first.)
test("Go: an older one of the server's own is kept and named", () => {
  const go = join(dir, 'go-prefix');
  mkdirSync(join(go, 'go'), { recursive: true });
  const older = (version) => {
    if (version !== null) writeFileSync(join(go, 'go/VERSION'), version);
    return sh(`${assign('GO_MIN')}\n${fn('older_go')}\nGO_PREFIX='${go}'\nold=$(older_go); echo "[$old]"`).out;
  };
  const min = assign('GO_MIN').match(/"([0-9.]+)"/)[1];
  assert.equal(older(null), '[]\n', 'none');
  assert.equal(older('go1.26.3\ntime 2026-05-04T20:36:18Z\n'), '[1.26.3]\n');
  assert.equal(older(`go${min}\ntime 2026-12-01T00:00:00Z\n`), '[]\n', 'the release\'s');
  assert.equal(older('go1.999.0\n'), '[]\n', 'a newer one');
  assert.equal(older('devel go1.28-abc\n'), '[]\n', 'one that names no release');
  assert.equal((fn('install_unit').match(/older_go/g) || []).length, 1, 'install_unit says it');
});

// The go command fetches the one that a checkout's go.mod asks for, and says that
// one's version: a server's own would pass for new, and stay.
test("Go: what is on PATH is judged by itself, in a checkout too", () => {
  const at = join(dir, 'go-path');
  mkdirSync(at, { recursive: true });
  const ok = (own) => {
    writeFileSync(join(at, 'go'), `#!/bin/sh\n[ "$GOTOOLCHAIN" = local ] && echo go${own} || echo go999.0.0\n`, { mode: 0o755 });
    return sh(`${assign('GO_MIN')}\n${fn('path_go')}\n${fn('go_ok')}\ngo_ok && echo ok || echo older`, { PATH: `${at}:${process.env.PATH}` }).out;
  };
  assert.equal(ok('1.26.3'), 'older\n');
  assert.equal(ok('998.0.0-X:nodwarf5'), 'ok\n');
});

// A build from source replaces an older Go, while xbind still builds tiles with
// it: at one go, and only once the new one is there whole.
test('Go: a download that breaks off leaves the one that is there', () => {
  const at = join(dir, 'go-install'), tgz = join(at, 'go.tgz');
  mkdirSync(join(at, 'bin'), { recursive: true });
  const tree = (root, version) => sh(`mkdir -p '${root}/go/bin' && echo ${version} > '${root}/go/VERSION' && printf '#!/bin/sh\\necho go version ${version}\\n' > '${root}/go/bin/go' && chmod +x '${root}/go/bin/go'`);
  tree(join(at, 'new'), 'go9.9.9');
  sh(`tar -C '${at}/new' -czf '${tgz}' go`);
  const install = (curl) => {
    writeFileSync(join(at, 'bin/curl'), `#!/bin/sh\n${curl}\n`, { mode: 0o755 });
    return sh(`${['info', 'die', 'go_arch', 'install_go'].map(fn).join('\n')}\ngo_ok() { false; }\nGO_VERSION=9.9.9 GO_MIN=9.9.9 GO_PREFIX='${at}/prefix'\ninstall_go`,
      { PATH: `${at}/bin:${process.env.PATH}` });
  };
  const there = () => sh(`cd '${at}/prefix' && echo * && cat go/VERSION`).out;
  tree(join(at, 'prefix'), 'go1.1.1');
  const cut = install(`head -c 150 '${tgz}'; exit 18`);
  assert.notEqual(cut.code, 0);
  assert.match(cut.out, /is as it was/);
  assert.equal(there(), 'go\ngo1.1.1\n');
  const whole = install(`cat '${tgz}'`);
  assert.equal(whole.code, 0, whole.out);
  assert.equal(there(), 'go\ngo9.9.9\n');
});
