// hack/check-pins.test.mjs — hack/check-pins.sh notices each place that names a
// version of Go and was forgotten when all of them moved to another one (docs/
// maintenance.md, Moving to another Go). It runs, offline, on a copy of the tree
// made of links, in which one file says another version. And that the setup of
// the public HTTPS tile unpacks no traefik but the one that it names.
import { describe, test } from 'node:test';
import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, mkdtempSync, mkdirSync, readFileSync, readdirSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const repo = join(dirname(fileURLToPath(import.meta.url)), '..');
const read = (path) => readFileSync(join(repo, path), 'utf8');
const go = read('go.mod').match(/^go ([0-9.]+)$/m)[1];

// pins is what the script says where the file at path is text.
function pins(t, path, text) {
  const dir = mkdtempSync(join(tmpdir(), 'pins-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  let at = '';
  for (const part of path.split('/')) {
    mkdirSync(join(dir, at), { recursive: true });
    for (const name of readdirSync(join(repo, at))) if (name !== part) symlinkSync(join(repo, at, name), join(dir, at, name));
    at = join(at, part);
  }
  writeFileSync(join(dir, path), text);
  return run('bash', [join(dir, 'hack/check-pins.sh'), '--offline']);
}

const run = (cmd, args, env) => new Promise((done) => {
  execFile(cmd, args, { env: { ...process.env, ...env } }, (err, out, said) => done({ failed: Boolean(err), out: out + said }));
});

describe('the pins of Go', { concurrency: true }, () => {
  test('nothing is forgotten', async (t) => {
    const r = await pins(t, 'go.mod', read('go.mod'));
    assert.ok(!r.failed, r.out);
  });
  for (const [path, words] of [
    ['go.mod', `\ngo ${go}\n`],
    ['go.work', `\ngo ${go}\n`],
    ['relay/go.mod', `\ngo ${go}\n`],
    ['test/torn/go.mod', `\ngo ${go}\n`],
    ['test/reusefs/go.mod', `\ngo ${go}\n`],
    ['deploy/install.sh', `XBIN_GO_VERSION:-${go}}`],
    ['deploy/install.sh', `GO_MIN="${go}"`],
    ['docker/rootfs.Dockerfile', `ARG GO_VERSION=${go}\n`],
    ['docs/elements.md', `image, Go ${go} in this version`],
    ['hack/build-gocryptfs.sh', `library/golang:${go}-alpine`],
  ]) {
    test(`forgotten in ${path}: ${words.trim()}`, async (t) => {
      assert.equal(read(path).split(words).length, 2, `${path} says ${words} once`);
      const r = await pins(t, path, read(path).replace(words, words.replace(go, '1.2.3')));
      assert.ok(r.failed && r.out.includes('1.2.3'), r.out);
    });
  }
  // docker takes the image that the digest names, whatever stands beside it
  test('the digest of gocryptfs\'s builder is another image\'s', async (t) => {
    const dir = mkdtempSync(join(tmpdir(), 'pins-'));
    t.after(() => rmSync(dir, { recursive: true, force: true }));
    const script = join(repo, 'hack/build-gocryptfs.sh');
    for (const [made, ok] of [[go, true], ['1.2.3', false]]) {
      // an engine that leaves a gocryptfs, which has each of our modes: it names what the script asks for
      writeFileSync(join(dir, 'made'), `#!/bin/sh\ncase $1 in --version) echo "gocryptfs v2; go${made} linux/amd64" ;; *) cat '${script}' ;; esac\n`);
      writeFileSync(join(dir, 'docker'), `#!/bin/sh\ncp '${dir}/made' '${dir}/gocryptfs'\n`, { mode: 0o755 });
      const r = await run('sh', [script, dir], { DOCKER: join(dir, 'docker') });
      assert.equal(!r.failed, ok, `built by ${made}: ${r.out}`);
    }
  });
  // (nothing else of the online part can be reached here, which it says too)
  for (const [out, says] of [[go.replace(/\d+$/, (n) => +n + 1), /is out, the pins say/], [go, /is the newest stable release/]]) {
    test(`go.dev has ${out}`, async (t) => {
      const dir = mkdtempSync(join(tmpdir(), 'pins-'));
      t.after(() => rmSync(dir, { recursive: true, force: true }));
      const list = JSON.stringify([out, '1.26.99'].map((v) => ({ version: `go${v}`, stable: true, files: [{ version: `go${v}` }] })), null, 1);
      writeFileSync(join(dir, 'curl'), `#!/bin/sh\ncase "$*" in *go.dev/dl/?mode=json*) echo '${list}' ;; *) exit 22 ;; esac\n`, { mode: 0o755 });
      const r = await run('bash', [join(repo, 'hack/check-pins.sh')], { PATH: `${dir}:${process.env.PATH}` });
      assert.match(r.out, new RegExp(`Go ${out.replaceAll('.', '\\.')} ${says.source}`));
    });
  }
  test('a CI job names a Go of its own', async (t) => {
    const r = await pins(t, '.github/workflows/ci.yml', read('.github/workflows/ci.yml').replace('go-version-file: go.mod', 'go-version: "1.2"'));
    assert.ok(r.failed, r.out);
  });
});

describe('the traefik of the public HTTPS tile', { concurrency: true }, () => {
  const path = 'builtin-tiles/traefik/xbin.json';
  const setup = JSON.parse(`{${read(path).match(/^ {2}"setup": ".*"(?=,?$)/m)[0]}}`).setup;
  const version = setup.match(/V=([0-9.]+);/)[1];
  const sums = Object.fromEntries([...setup.matchAll(/(a[mr][dm]64)\) S=([0-9a-f]{64});;/g)].map((m) => [m[1], m[2]]));

  test('the tile says when another one runs than its setup installs', () => {
    assert.ok(read('builtin-tiles/traefik/backend/main.go').includes(`const traefikWanted = "${version}"`), `backend/main.go doesn't name ${version}`);
  });

  // tools is a directory with programs of these names, which do that.
  function tools(t, programs) {
    const dir = mkdtempSync(join(tmpdir(), 'pins-'));
    t.after(() => rmSync(dir, { recursive: true, force: true }));
    for (const [name, does] of Object.entries(programs)) writeFileSync(join(dir, name), `#!/bin/sh\n${does}\n`, { mode: 0o755 });
    return dir;
  }

  for (const [arch, sum, unpacked] of [['amd64', '', false], ['arm64', '', false], ['amd64', 'its own', true], ['arm64', 'its own', true], ['riscv64', '', false]]) {
    test(`${arch}, a file ${sum ? 'with the sum' : 'of another sum'}`, async (t) => {
      const at = tools(t, {
        dpkg: `echo ${arch}`,
        curl: `echo "$*" > asked; echo 'a file' > t.tgz`,
        tar: `echo '#!/bin/sh' > traefik; echo echo it runs >> traefik`,
      });
      const file = createHash('sha256').update('a file\n').digest('hex');
      const script = setup.replace('cd /usr/local/bin', `cd '${at}'`).replace(sums[arch], sum ? file : sums[arch]);
      assert.ok(script.includes(at), setup);
      const r = await run('sh', ['-exc', script], { PATH: `${at}:${process.env.PATH}` });
      assert.equal(!r.failed && r.out.includes('it runs'), unpacked, r.out);
      assert.equal(existsSync(join(at, 'traefik')), unpacked, r.out);
      if (sums[arch]) assert.ok(readFileSync(join(at, 'asked'), 'utf8').includes(`/v${version}/traefik_v${version}_linux_${arch}.tar.gz`));
    });
  }
  for (const [what, from, to] of [
    ['no sum for arm64', sums.arm64, ''],
    ['a sum that nothing checks', ' | sha256sum -c -', ''],
    ['no version', `V=${version};`, 'V=latest;'],
  ]) {
    test(what, async (t) => {
      assert.ok(read(path).includes(from));
      const r = await pins(t, path, read(path).replace(from, to));
      assert.ok(r.failed && /checked SHA-256/.test(r.out), r.out);
    });
  }
  // (nothing else of the online part can be reached here)
  const newer = version.replace(/\d+$/, (n) => +n + 1);
  for (const [latest, arm, says] of [
    [version, sums.arm64, [`traefik ${version} is the newest release`, '(amd64): the tile\'s SHA-256 is the release\'s own', '(arm64): the tile\'s SHA-256 is the release\'s own']],
    [newer, sums.amd64, [`traefik ${newer} is out`, `(arm64): the release says ${sums.amd64}`]],
  ]) {
    test(`its releases end with ${latest}`, async (t) => {
      const list = [['amd64', sums.amd64], ['arm64', arm]].map(([a, sum]) => `${sum}  traefik_v${version}_linux_${a}.tar.gz`).join('\n');
      const at = tools(t, { curl: `case "$*" in
        *traefik/releases/latest*) printf 'HTTP/2 302\\r\\nlocation: https://github.com/traefik/traefik/releases/tag/v${latest}\\r\\n' ;;
        *traefik_v${version}_checksums.txt*) echo '${list}' ;;
        *) exit 22 ;; esac` });
      const r = await run('bash', [join(repo, 'hack/check-pins.sh')], { PATH: `${at}:${process.env.PATH}` });
      for (const words of says) assert.ok(r.out.includes(words), `${words}: ${r.out}`);
    });
  }
});
