// hack/release.test.mjs — deploy/publish-release.sh (and the release's
// rootfs scripts, hack/build-rootfs.sh and hack/build-rootfs-buildx.sh) run
// by `make js-test` (part of `make check`): node's built-in runner plus bash,
// git, tar, zstd, sha256sum and python3 — no docker, no network. Each test
// gets a throwaway git repo holding the real scripts beside FAKE tools on
// PATH: make (bin/ and vm assets; `rootfs` runs the real build-rootfs.sh),
// go, docker (a small image of the arch asked for, as an export stream) and
// gh (a release in a state file; every call logged). The fakes can fail a
// step or hold it until a file appears (bounded: a hold that times out
// leaves a marker the tests look for), which pins the order: arm64's rootfs
// is held until amd64's bundle is uploaded, so a script that did one arch
// after another would never get there. Covered: the draft, each bundle
// uploaded as soon as it is packed, the manifest last, the assets checked,
// then published; an already published release in the old order; a bundle
// over the limit refused before anything is created (first) and with
// nothing published (second); a failed upload publishing nothing; a failed
// build stopping the other at once, leaving no .part, no work dir, no
// process; the build cache imported, replaced whole, kept on failure; the
// plain engine's per-arch images; --build-only without a tag or gh;
// --dry-run; the bundles' tree (unprivileged unpack, hardlinks, base
// version stamped by both scripts alike).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import {
  mkdtempSync, readFileSync, writeFileSync, existsSync, mkdirSync, rmSync, copyFileSync,
  chmodSync, readdirSync, statSync,
} from 'node:fs';
import { createHash } from 'node:crypto';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const repo = join(dirname(fileURLToPath(import.meta.url)), '..');
const root = mkdtempSync(join(tmpdir(), 'xbin-release-test-'));
process.on('exit', () => rmSync(root, { recursive: true, force: true }));
const TAG = 'v9.9.9';

// A hold waits for its file at most this long, then fails and leaves a
// marker; no test waits on it in a passing run.
const HOLD_LIMIT_S = 30;

const hold = `
hold() { # step-arch: wait for $FAKE_HOLD_<step>_<arch> (a file) when set
  local v="FAKE_HOLD_$1"; v="\${v//-/_}"; local f="\${!v:-}" i=0
  [ -n "$f" ] || return 0
  echo $$ > "$FAKE_DIR/pid-$1"
  while [ ! -e "$f" ]; do
    i=$((i + 1))
    if [ "$i" -gt $((${HOLD_LIMIT_S} * 20)) ]; then touch "$FAKE_DIR/held-too-long-$1"; exit 3; fi
    sleep 0.05
  done
}
failif() { local v="FAKE_FAIL_$1"; v="\${v//-/_}"; if [ -n "\${!v:-}" ]; then echo "boom: $1 fails here"; exit 1; fi; }
hostarch() { case "$(uname -m)" in aarch64|arm64) echo arm64 ;; *) echo amd64 ;; esac; }
`;

const fakes = {
  // make -C <repo> build|vm-assets|rootfs ROOTFS=<dir>
  make: `#!/usr/bin/env bash
set -euo pipefail
${hold}
dir=.; targets=()
while [ $# -gt 0 ]; do case "$1" in -C) dir=$2; shift 2 ;; *=*) export "$1"; shift ;; *) targets+=("$1"); shift ;; esac; done
arch=\${GOARCH:-$(hostarch)}
echo "make \${targets[*]} arch=$arch" >> "$FAKE_LOG"
for t in "\${targets[@]}"; do case $t in
  build)
    failif "bin-$arch"
    mkdir -p "$dir/bin/sealed" "$dir/internal/apptunnel/sidecar/embedded"
    for b in xbind bx gocryptfs fuse-overlayfs xbin-vmagent xbin-iroh; do echo "$b $arch" > "$dir/bin/$b"; done
    echo "wsagent $arch" > "$dir/bin/sealed/wsagent-0123"
    echo "iroh $arch" | gzip > "$dir/internal/apptunnel/sidecar/embedded/xbin-iroh.linux-$arch.gz" ;;
  vm-assets)
    for b in firecracker vmlinux mkfs.erofs qemu-system-x86_64 qemu-bios-microvm.bin qemu-pvh.bin vhost-device-vsock; do echo "$b" > "$dir/bin/$b"; done ;;
  rootfs) # the Makefile's rule: the real script
    "$dir/hack/build-rootfs.sh" "$ROOTFS"; touch "$ROOTFS/etc/os-release" ;;
  *) echo "fake make: no target $t" >&2; exit 2 ;;
esac; done
`,
  go: `#!/usr/bin/env bash
set -euo pipefail
${hold}
echo "go $*" >> "$FAKE_LOG"
case "$1" in
  env) [ "$2" = GOARCH ] && echo "\${GOARCH:-$(hostarch)}" ;;
  build) while [ $# -gt 0 ]; do if [ "$1" = -o ]; then echo "bx \${GOARCH:-$(hostarch)}" > "$2"; fi; shift; done ;;
  run) ;; # xbind sealed-build --check
  *) exit 2 ;;
esac
`,
  // docker: run (the platform probe), build (plain engine), buildx build
  // --load, create/export/rm. The image: a little tree of the arch built.
  docker: `#!/usr/bin/env bash
set -euo pipefail
${hold}
echo "docker $*" >> "$FAKE_LOG"
platform=""; tag=""; cacheto=""
args=("$@")
for ((i = 0; i < \${#args[@]}; i++)); do case "\${args[i]}" in
  --platform) platform=\${args[i+1]} ;;
  -t) tag=\${args[i+1]} ;;
  --cache-to) cacheto=\${args[i+1]} ;;
esac; done
build() {
  local arch=\${platform#linux/}; arch=\${arch:-$(hostarch)}
  hold "rootfs-$arch"
  failif "rootfs-$arch"
  echo "$arch" > "$FAKE_DIR/image-\${tag//[:\\/]/_}"
  if [ -n "$cacheto" ]; then
    d=\${cacheto#*dest=}; d=\${d%%,*}
    mkdir -p "$d"; echo "{\\"id\\": \\"$RANDOM$RANDOM\\"}" > "$d/index.json"
  fi
  touch "$FAKE_DIR/done-rootfs-$arch"
}
case "$1" in
  run) ;;
  build) build ;;
  buildx) [ "$2" = build ] || exit 2; build ;;
  create) echo "cid-\${args[-1]//[:\\/]/_}" ;;
  rm) ;;
  export)
    arch=$(cat "$FAKE_DIR/image-\${2#cid-}")
    big=0; v="FAKE_BIG_$arch"; [ -z "\${!v:-}" ] || big=1
    python3 -I - "$arch" "$big" <<'PY'
import io, os, sys, tarfile
arch, big = sys.argv[1], sys.argv[2] == "1"
tf = tarfile.open(fileobj=sys.stdout.buffer, mode="w|")
def add(name, data=None, mode=0o644, link=None):
    ti = tarfile.TarInfo(name)
    ti.mode, ti.uid, ti.gid, ti.uname, ti.gname, ti.mtime = mode, 0, 0, "root", "root", 1700000000
    if name.endswith("/"):
        ti.type = tarfile.DIRTYPE
    elif link:
        ti.type, ti.linkname = tarfile.LNKTYPE, link
    if data is not None:
        ti.size = len(data)
        tf.addfile(ti, io.BytesIO(data))
    else:
        tf.addfile(ti)
for d in ["etc/", "usr/", "usr/bin/", "usr/lib/", "root/", "root/go/", "root/go/pkg/", "root/go/pkg/mod/"]:
    add(d, mode=0o755)
add(".dockerenv", b"", 0o755)
add("etc/os-release", b"ID=fake\\n")
add("etc/arch", arch.encode() + b"\\n")
add("usr/bin/su", b"su", 0o4755)
add("usr/lib/a", b"same bytes\\n")
add("usr/lib/b", link="usr/lib/a")
add("root/go/pkg/mod/ro/", mode=0o555)
add("root/go/pkg/mod/ro/f", b"read-only\\n", 0o444)
if big:
    add("big", os.urandom(2 << 20))
tf.close()
PY
    ;;
  *) echo "fake docker: $1?" >&2; exit 2 ;;
esac
`,
  // gh: a release in $FAKE_DIR/gh-state (absent, draft, published), its
  // assets in gh-assets ("name size" lines); every call in $FAKE_GH_LOG.
  gh: `#!/usr/bin/env bash
set -euo pipefail
st="$FAKE_DIR/gh-state"; assets="$FAKE_DIR/gh-assets"
exec 9>"$FAKE_DIR/gh.lock"; flock 9   # uploads run at once
line="gh $*"
case "$1 \${2:-}" in
  "auth status") ;;
  "release view")
    if [[ " $* " == *" --json isDraft "* ]]; then
      [ -f "$st" ] || { echo "release not found" >&2; echo "$line" >> "$FAKE_GH_LOG"; exit 1; }
      if [ "$(cat "$st")" = draft ]; then echo true; else echo false; fi
    elif [[ " $* " == *" --json assets "* ]]; then
      [ -f "$st" ] || exit 1; cat "$assets" 2>/dev/null || true
    fi ;;
  "release create")
    [ ! -f "$st" ] || { echo "release exists" >&2; exit 1; }
    if [[ " $* " == *" --draft "* ]]; then echo draft > "$st"; else echo published > "$st"; fi ;;
  "release upload")
    [ -f "$st" ] || { echo "release not found" >&2; exit 1; }
    for f in "\${@:4}"; do
      [ "$f" != --clobber ] || continue
      n=$(basename "$f")
      line+=" [packed: $(cd "$(dirname "$f")" && ls -- *.tar.zst 2>/dev/null | tr '\\n' ' ')]"
      if [ "\${FAKE_GH_FAIL:-}" = "$n" ]; then echo "$line FAILED" >> "$FAKE_GH_LOG"; echo "upload of $n: HTTP 502" >&2; exit 1; fi
      { grep -v "^$n " "$assets" 2>/dev/null || true; echo "$n $(stat -c %s "$f")"; } > "$assets.tmp"; mv "$assets.tmp" "$assets"
      touch "$FAKE_DIR/uploaded-$n"
    done ;;
  "release edit") [[ " $* " != *" --draft=false "* ]] || echo published > "$st" ;;
  *) echo "fake gh: $*?" >&2; exit 2 ;;
esac
echo "$line" >> "$FAKE_GH_LOG"
`,
};

let n = 0;
function fixture() {
  const dir = join(root, `t${n++}`);
  const r = join(dir, 'repo');
  const fake = join(dir, 'fake');
  const bin = join(dir, 'bin');
  const tmp = join(dir, 'tmp');
  for (const d of [join(r, 'deploy'), join(r, 'hack'), join(r, 'docker'), join(r, 'sdk'), fake, bin, tmp]) mkdirSync(d, { recursive: true });
  for (const f of ['deploy/publish-release.sh', 'hack/build-rootfs.sh', 'hack/build-rootfs-buildx.sh', 'hack/release.sh', 'docker/rootfs.Dockerfile']) {
    copyFileSync(join(repo, f), join(r, f));
    chmodSync(join(r, f), 0o755);
  }
  writeFileSync(join(r, 'hack/check-pins.sh'), '#!/bin/sh\necho "pins: ok (fake)"\n');
  chmodSync(join(r, 'hack/check-pins.sh'), 0o755);
  writeFileSync(join(r, 'sdk/go.mod'), 'module github.com/xbin-dev/xbin/sdk\n');
  writeFileSync(join(r, '.gitignore'), 'bin/\ndist/\ninternal/\n');
  for (const [name, body] of Object.entries(fakes)) {
    writeFileSync(join(bin, name), body);
    chmodSync(join(bin, name), 0o755);
  }
  const git = (...a) => execFileSync('git', a, { cwd: r, stdio: 'pipe', env: { ...process.env, GIT_CONFIG_NOSYSTEM: '1', HOME: dir } });
  git('init', '-q', '-b', 'master');
  git('-c', 'user.name=t', '-c', 'user.email=t@t', 'add', '.');
  git('-c', 'user.name=t', '-c', 'user.email=t@t', 'commit', '-q', '-m', 'fixture');
  const out = join(dir, 'out');
  const env = {
    PATH: `${bin}:${process.env.PATH}`, HOME: dir, TMPDIR: tmp, GIT_CONFIG_NOSYSTEM: '1',
    DOCKER: join(bin, 'docker'), FAKE_DIR: fake, FAKE_LOG: join(fake, 'log'), FAKE_GH_LOG: join(fake, 'gh.log'),
  };
  const run = (args, extra = {}, script = 'deploy/publish-release.sh') => {
    const p = spawnSync('bash', [join(r, script), ...args], {
      cwd: r, env: { ...env, ...extra }, encoding: 'utf8', timeout: (HOLD_LIMIT_S + 30) * 1000,
    });
    return { code: p.status, out: p.stdout, err: p.stderr };
  };
  const read = (f) => (existsSync(f) ? readFileSync(f, 'utf8') : '');
  return {
    dir, r, out, tmp, fake, env, run,
    log: () => read(env.FAKE_LOG),
    gh: () => read(env.FAKE_GH_LOG).split('\n').filter((l) => l && l !== 'gh auth status'),
    held: () => readdirSync(fake).filter((f) => f.startsWith('held-too-long')),
    files: () => (existsSync(out) ? readdirSync(out).filter((f) => f !== 'logs').sort() : []),
  };
}

const listing = (file) => execFileSync('bash', ['-c', 'zstd -dc "$1" | tar -tvf -', '_', file], { encoding: 'utf8' });
const member = (file, name) => execFileSync('bash', ['-c', 'zstd -dc "$1" | tar -xOf - "$2"', '_', file, name], { encoding: 'utf8' });
const sha256 = (f) => createHash('sha256').update(readFileSync(f)).digest('hex');
// hack/build-rootfs.sh's base version: its recipe, Dockerfile + itself
const stamp = createHash('sha256')
  .update(Buffer.concat([readFileSync(join(repo, 'docker/rootfs.Dockerfile')), readFileSync(join(repo, 'hack/build-rootfs.sh'))]))
  .digest('hex').slice(0, 12);
const bundle = (arch, tag = TAG) => `xbin-${tag}-linux-${arch}.tar.zst`;
const upload = (f, name) => `gh release upload ${TAG} ${join(f.out, name)} --clobber`;
const notes = `xbin ${TAG} — prebuilt install bundles (see release-manifest.json).`;
const builder = (f) => ({ XBIN_BUILDX_BUILDER: 'fakebk', XBIN_BUILD_CACHE: join(f.dir, 'cache') });

test('both arches at once: each bundle goes up to a draft as soon as it is packed, the manifest last, then it is published', () => {
  const f = fixture();
  const r = f.run(['--tag', TAG, '--out', f.out], {
    ...builder(f),
    // arm64's image is done only once amd64's bundle is up
    FAKE_HOLD_rootfs_arm64: join(f.fake, `uploaded-${bundle('amd64')}`),
  });
  assert.equal(r.code, 0, r.err);
  assert.deepEqual(f.held(), []);
  assert.deepEqual(f.gh(), [
    `gh release view ${TAG} --json isDraft --jq .isDraft`,
    `gh release create ${TAG} --draft --verify-tag --title ${TAG} --notes ${notes}`,
    `${upload(f, bundle('amd64'))} [packed: ${bundle('amd64')} ]`,
    `${upload(f, bundle('arm64'))} [packed: ${bundle('amd64')} ${bundle('arm64')} ]`,
    `${upload(f, 'release-manifest.json')} [packed: ${bundle('amd64')} ${bundle('arm64')} ]`,
    `gh release view ${TAG} --json assets --jq .assets[] | "\\(.name) \\(.size)"`,
    `gh release edit ${TAG} --draft=false`,
  ]);
  assert.equal(readFileSync(join(f.fake, 'gh-state'), 'utf8'), 'published\n');
  assert.deepEqual(f.files(), ['release-manifest.json', bundle('amd64'), bundle('arm64')]);
  const m = JSON.parse(readFileSync(join(f.out, 'release-manifest.json'), 'utf8'));
  assert.equal(m.version, TAG);
  assert.equal(m.baseVersion, stamp);
  assert.deepEqual(m.variants.map((v) => [v.arch, v.flavor, v.file]), [['amd64', 'full', bundle('amd64')], ['arm64', 'full', bundle('arm64')]]);
  for (const v of m.variants) {
    assert.equal(v.sha256, sha256(join(f.out, v.file)));
    assert.equal(v.size, statSync(join(f.out, v.file)).size);
    const t = listing(join(f.out, v.file));
    assert.match(t, /^-\S+ \S+ +\d+ \S+ \S+ bin\/xbind$/m);
    assert.match(t, / sdk\/go\.mod$/m);
    assert.match(t, /^h\S+ .* rootfs\/usr\/lib\/(b link to rootfs\/usr\/lib\/a|a link to rootfs\/usr\/lib\/b)$/m, 'a hardlink of the image stays one');
    if (process.getuid() !== 0) assert.match(t, /^-rwxr-xr-x .* rootfs\/usr\/bin\/su$/m, 'an unprivileged unpack drops setuid');
    assert.equal(member(join(f.out, v.file), 'rootfs/etc/arch'), `${v.arch}\n`);
    assert.equal(member(join(f.out, v.file), 'bin/xbind'), `xbind ${v.arch}\n`);
    assert.equal(member(join(f.out, v.file), 'rootfs/etc/xbin-base-version'), `${stamp}\n`);
  }
  assert.ok(listing(join(f.out, bundle('amd64'))).includes(' bin/vmlinux\n'), 'amd64 carries the VM assets');
  const host = process.arch === 'arm64' ? 'arm64' : 'amd64';
  assert.equal(readFileSync(join(f.r, 'bin/xbind'), 'utf8'), `xbind ${host}\n`, "bin/ is left with this machine's binaries (its arch built last)");
  assert.ok(!listing(join(f.out, bundle('arm64'))).includes(' bin/vmlinux\n'));
  // each arch's log: its steps' lines, prefixed
  const log = readFileSync(join(f.out, 'logs', `xbin-${TAG}-arm64.log`), 'utf8');
  for (const step of ['rootfs', 'bin', 'pack', 'upload']) assert.match(log, new RegExp(`^${step}\\| == ${step} started`, 'm'));
  assert.match(r.err, /\[amd64\] packed .*\n(.*\n)*.*\[arm64\] rootfs built/, 'amd64 packed before arm64 was built');
  assert.deepEqual(readdirSync(f.tmp), [], 'the work dir is gone');
  // the cache: one per arch, exported whole, nothing imported on a first build
  for (const a of ['amd64', 'arm64']) {
    assert.ok(existsSync(join(f.dir, 'cache', a, 'index.json')));
    assert.ok(!existsSync(join(f.dir, 'cache', `${a}.new`)));
    assert.ok(f.log().includes(`--cache-to type=local,dest=${join(f.dir, 'cache', a)}.new,mode=max,ignore-error=true`));
  }
  assert.ok(!f.log().includes('--cache-from'));
  assert.match(f.log(), /^docker buildx build --builder fakebk --platform linux\/arm64 .* --build-arg BEST_EFFORT=0 --load -t xbin-rootfs:dev-arm64 /m);
});

test('the build cache is imported by the next build and replaced whole; a failed build keeps it', () => {
  const f = fixture();
  const env = builder(f);
  const idx = join(f.dir, 'cache', 'amd64', 'index.json');
  assert.equal(f.run(['--build-only', '--arch', 'amd64', '--out', f.out], env).code, 0);
  const first = readFileSync(idx, 'utf8');
  const r = f.run(['--build-only', '--arch', 'amd64', '--out', f.out], env);
  assert.equal(r.code, 0, r.err);
  assert.ok(f.log().includes(`--cache-from type=local,src=${join(f.dir, 'cache', 'amd64')} `));
  const second = readFileSync(idx, 'utf8');
  assert.notEqual(second, first, 'the second build exported a cache of its own');
  assert.deepEqual(readdirSync(join(f.dir, 'cache')), ['amd64']);
  const bad = f.run(['--build-only', '--arch', 'amd64', '--out', f.out], { ...env, FAKE_FAIL_rootfs_amd64: '1' });
  assert.notEqual(bad.code, 0);
  assert.equal(readFileSync(idx, 'utf8'), second, 'a failed build leaves the cache as it was');
  assert.deepEqual(readdirSync(join(f.dir, 'cache')), ['amd64']);
});

test('a bundle over the limit is refused before anything is created', () => {
  const f = fixture();
  const r = f.run(['--tag', TAG, '--out', f.out], { XBIN_RELEASE_MAX_ASSET: '1' });
  assert.notEqual(r.code, 0);
  assert.match(r.err, /a GitHub release file must be under 0 MiB/);
  assert.deepEqual(f.gh(), []);
  assert.deepEqual(f.files(), []);
  assert.deepEqual(readdirSync(f.tmp), []);
});

test('a bundle over the limit after another is up: the draft keeps what is up and nothing is published', () => {
  const f = fixture();
  const r = f.run(['--tag', TAG, '--out', f.out], {
    XBIN_RELEASE_MAX_ASSET: String(1 << 20), FAKE_BIG_arm64: '1',
    FAKE_HOLD_rootfs_arm64: join(f.fake, `uploaded-${bundle('amd64')}`),
  });
  assert.notEqual(r.code, 0);
  assert.match(r.err, /\[arm64\] pack failed/);
  assert.match(r.err, /nothing is published: the draft release v9\.9\.9 holds what was uploaded/);
  const gh = f.gh();
  assert.equal(gh.length, 3, gh.join('\n'));
  assert.ok(gh[1].startsWith(`gh release create ${TAG} --draft`));
  assert.ok(gh[2].startsWith(upload(f, bundle('amd64'))));
  assert.equal(readFileSync(join(f.fake, 'gh-state'), 'utf8'), 'draft\n');
  assert.deepEqual(f.files(), [bundle('amd64')], 'no arm64 bundle, no .part, no manifest');
});

test('a failed upload publishes nothing', () => {
  const f = fixture();
  const r = f.run(['--tag', TAG, '--out', f.out], { FAKE_GH_FAIL: bundle('arm64') });
  assert.notEqual(r.code, 0);
  assert.match(r.err, /\[arm64\] upload failed/);
  assert.match(r.err, /HTTP 502/);
  assert.ok(f.gh().every((l) => !l.startsWith(upload(f, 'release-manifest.json')) && !l.includes('release edit')), f.gh().join('\n'));
  assert.equal(readFileSync(join(f.fake, 'gh-state'), 'utf8'), 'draft\n');
});

test('a failed build stops the other at once and leaves nothing behind', () => {
  const f = fixture();
  const never = join(f.fake, 'never');
  // arm64 fails once amd64's build is under way (held, never let go)
  const r = f.run(['--tag', TAG, '--out', f.out], {
    ...builder(f), FAKE_HOLD_rootfs_amd64: never, FAKE_HOLD_rootfs_arm64: join(f.fake, 'pid-rootfs-amd64'), FAKE_FAIL_rootfs_arm64: '1',
  });
  assert.notEqual(r.code, 0);
  assert.match(r.err, /error: \[arm64\] rootfs failed after/);
  assert.match(r.err, /rootfs\| boom: rootfs-arm64 fails here/);
  assert.deepEqual(f.held(), [], 'the held amd64 build was stopped, not waited for');
  assert.ok(!existsSync(join(f.fake, 'done-rootfs-amd64')));
  const pid = Number(readFileSync(join(f.fake, 'pid-rootfs-amd64'), 'utf8'));
  assert.throws(() => process.kill(pid, 0), /ESRCH/, 'no process of the stopped build is left');
  assert.deepEqual(f.gh(), []);
  assert.deepEqual(f.files(), []);
  assert.deepEqual(readdirSync(f.tmp), []);
  for (const a of ['amd64', 'arm64']) assert.ok(!existsSync(join(f.dir, 'cache', `${a}.new`)));
});

test('the plain engine: an image per arch, no cache, and --build-only needs no tag and no gh', () => {
  const f = fixture();
  const r = f.run(['--build-only', '--out', f.out]);
  assert.equal(r.code, 0, r.err);
  const name = execFileSync('git', ['describe', '--tags', '--always', '--dirty'], { cwd: f.r, encoding: 'utf8' }).trim();
  assert.deepEqual(f.files(), ['release-manifest.json', bundle('amd64', name), bundle('arm64', name)]);
  assert.equal(readFileSync(f.env.FAKE_GH_LOG, { flag: 'a+' }).toString(), '', 'gh is never run');
  const log = f.log();
  assert.ok(!log.includes('buildx') && !log.includes('--cache'));
  assert.match(log, /^docker build --build-arg BEST_EFFORT=0 -t xbin-rootfs:dev-amd64 /m);
  assert.match(log, /^docker build --platform linux\/arm64 --build-arg BEST_EFFORT=0 -t xbin-rootfs:dev-arm64 /m);
  assert.ok(!existsSync(join(f.dir, '.cache')));
  for (const a of ['amd64', 'arm64']) {
    assert.equal(member(join(f.out, bundle(a, name)), 'rootfs/etc/xbin-base-version'), `${stamp}\n`, 'build-rootfs.sh stamps as the buildx script does');
  }
  assert.match(r.err, /nothing uploaded/);
});

test('an already published release is never made a draft: every bundle, then the manifest', () => {
  const f = fixture();
  writeFileSync(join(f.fake, 'gh-state'), 'published\n');
  const r = f.run(['--tag', TAG, '--out', f.out]);
  assert.equal(r.code, 0, r.err);
  const gh = f.gh();
  assert.equal(gh[0], `gh release view ${TAG} --json isDraft --jq .isDraft`);
  assert.ok(gh.every((l) => !l.includes('release create') && !l.includes('release edit')), gh.join('\n'));
  const ups = gh.filter((l) => l.includes('release upload'));
  assert.equal(ups.length, 3);
  for (const u of ups) assert.ok(u.endsWith(`[packed: ${bundle('amd64')} ${bundle('arm64')} ]`), `uploaded only once all were packed: ${u}`);
  assert.ok(ups[2].startsWith(upload(f, 'release-manifest.json')));
});

test('--dry-run prints the sequence and runs nothing; so does hack/release.sh --dry-run', () => {
  const f = fixture();
  const r = f.run(['--dry-run', '--tag', TAG, '--out', f.out], { XBIN_BUILDX_BUILDER: 'fakebk', XBIN_BUILDX_ARCHES: 'arm64' });
  assert.equal(r.code, 0, r.err);
  assert.equal(f.log(), '');
  assert.equal(f.gh().length, 0);
  const order = ['hack/check-pins.sh', 'amd64: $ XBIN_ROOTFS_TAG=xbin-rootfs:dev-amd64 make rootfs', 'arm64: $ XBIN_BUILDX_BUILDER=fakebk',
    `gh release create ${TAG} --draft --verify-tag`, `gh release upload ${TAG} xbin-${TAG}-linux-<arch>.tar.zst`,
    `gh release upload ${TAG} release-manifest.json`, `gh release view ${TAG} --json assets`, `gh release edit ${TAG} --draft=false`];
  let at = -1;
  for (const s of order) {
    const i = r.out.indexOf(s);
    assert.ok(i > at, `"${s}" after the line before it in:\n${r.out}`);
    at = i;
  }
  const rel = f.run([TAG, '--dry-run', '--no-watch'], {}, 'hack/release.sh');
  assert.equal(rel.code, 0, rel.err);
  assert.match(rel.out, /\$ git push origin master v9\.9\.9/);
  assert.match(rel.out, /gh release create v9\.9\.9 --draft --verify-tag/);
  assert.match(rel.out, /gh release edit v9\.9\.9 --draft=false/);
  assert.equal(f.log(), '', 'nothing built');
  assert.deepEqual(f.gh(), [], 'gh asked only whether it is signed in');
});

test('both rootfs scripts stamp the base version from the same recipe', () => {
  const plain = readFileSync(join(repo, 'hack/build-rootfs.sh'), 'utf8');
  const buildx = readFileSync(join(repo, 'hack/build-rootfs-buildx.sh'), 'utf8');
  assert.ok(plain.includes('ver=$(cat "$repo/docker/rootfs.Dockerfile" "$0" | sha256sum | cut -c1-12)'));
  assert.ok(buildx.includes('ver=$(cat "$repo/docker/rootfs.Dockerfile" "$repo/hack/build-rootfs.sh" | sha256sum | cut -c1-12)'));
});
