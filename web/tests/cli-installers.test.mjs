import test from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdtempSync, mkdirSync, writeFileSync, readFileSync, existsSync, chmodSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { buildCLIInstallScript, buildSDKInstallScript, parseCLIReleaseManifest } from '../src/lib/cli-install.ts';

function workspace() { return mkdtempSync(join(tmpdir(), 'canter-install-')); }

// fixtureArchive builds a real tar.gz holding only the `canter` member and
// returns the archive path plus its SHA-256 digest.
function fixtureArchive(dir, bytes = '#!/bin/sh\necho canter-fixture\n') {
  const source = join(dir, 'src');
  mkdirSync(source);
  writeFileSync(join(source, 'canter'), bytes);
  const archive = join(dir, 'fixture.tar.gz');
  execFileSync('tar', ['-czf', archive, '-C', source, 'canter']);
  const digest = createHash('sha256').update(readFileSync(archive)).digest('hex');
  return { archive, digest };
}

function stub(dir, name, body) {
  const path = join(dir, name);
  writeFileSync(path, `#!/bin/sh\n${body}\n`);
  chmodSync(path, 0o755);
  return path;
}

function runShell(script, { args = [], env = {}, fakeBin = null } = {}) {
  const dir = workspace();
  const scriptPath = join(dir, 'install.sh');
  writeFileSync(scriptPath, script);
  const PATH = fakeBin ? `${fakeBin}:${process.env.PATH}` : process.env.PATH;
  try {
    const stdout = execFileSync('sh', [scriptPath, ...args], {
      env: { ...env, PATH, HOME: join(dir, 'home'), TMPDIR: dir },
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    return { dir, code: 0, stdout, stderr: '' };
  } catch (error) {
    return { dir, code: error.status ?? 1, stdout: error.stdout?.toString() ?? '', stderr: error.stderr?.toString() ?? '' };
  }
}

function manifest(digests, stable = 'v1.2.3') {
  return JSON.stringify({
    stable,
    releases: {
      [stable]: { darwin_amd64: digests, darwin_arm64: digests, linux_amd64: digests, linux_arm64: digests },
    },
  });
}

test('the release manifest requires strict versions, platforms, and digests', () => {
  const digest = 'a'.repeat(64);
  assert.equal(parseCLIReleaseManifest(undefined), null);
  assert.equal(parseCLIReleaseManifest(''), null);
  assert.equal(parseCLIReleaseManifest('not json'), null);
  assert.equal(parseCLIReleaseManifest('{"stable":"1.2.3"}'), null);
  assert.equal(parseCLIReleaseManifest(JSON.stringify({ stable: 'v9.9.9', releases: {} })), null);
  assert.equal(parseCLIReleaseManifest(JSON.stringify({ stable: 'v1.2.3', releases: { 'v1.2.3': { darwin_amd64: digest, darwin_arm64: digest, linux_amd64: 'XYZ!', linux_arm64: digest } } })), null);
  assert.equal(parseCLIReleaseManifest(JSON.stringify({ stable: 'v1.2.3', releases: { 'v1.2.3': { darwin_amd64: digest, darwin_arm64: digest, linux_amd64: digest } } })), null);
  const good = parseCLIReleaseManifest(manifest(digest));
  assert.equal(good.stable, 'v1.2.3');
});

test('the SDK script pins the released module inside a Go module', () => {
  const dir = workspace();
  const bin = join(dir, 'bin');
  mkdirSync(bin);
  const goLog = join(dir, 'go.log');
  writeFileSync(join(dir, 'go.mod'), 'module example.com/app\n');
  stub(bin, 'go', `echo "GOTOOLCHAIN=$GOTOOLCHAIN GOWORK=$GOWORK $*" >> "${goLog}"
if [ "$1" = "env" ] && [ "$2" = "GOMOD" ]; then printf '%s\\n' "${join(dir, 'go.mod')}"; fi`);
  const result = runShell(buildSDKInstallScript(), { fakeBin: bin });
  assert.equal(result.code, 0, result.stderr);
  const log = readFileSync(goLog, 'utf8');
  assert.match(log, /GOTOOLCHAIN=local GOWORK=off env GOMOD/);
  assert.match(log, /GOTOOLCHAIN=local GOWORK=off get github\.com\/canter0\/canter-sdk-go@v0\.2\.0/);
  assert.match(result.stdout, /example\.com\/app/);
});

test('the SDK script refuses to run outside a Go module', () => {
  const dir = workspace();
  const bin = join(dir, 'bin');
  mkdirSync(bin);
  stub(bin, 'go', `if [ "$1" = "env" ] && [ "$2" = "GOMOD" ]; then printf '/dev/null\\n'; exit 0; fi
if [ "$1" = "get" ]; then echo "get-called $*" >> "${join(dir, 'go.log')}"; fi`);
  const result = runShell(buildSDKInstallScript(), { fakeBin: bin });
  assert.equal(result.code, 1);
  assert.match(result.stderr, /Go module/);
  assert.equal(existsSync(join(dir, 'go.log')), false);
});

test('the CLI script installs a digest-verified archive', () => {
  const dir = workspace();
  const { archive, digest } = fixtureArchive(dir);
  const bin = join(dir, 'bin');
  mkdirSync(bin);
  const curlLog = join(dir, 'curl.log');
  stub(bin, 'curl', `out=""; url=""
while [ "$#" -gt 0 ]; do case "$1" in -o) out="$2"; shift 2;; -*) shift;; *) url="$1"; shift;; esac; done
echo "$url" >> "${curlLog}"
cp "${archive}" "$out"`);
  const installDir = join(dir, 'install');
  const script = buildCLIInstallScript(parseCLIReleaseManifest(manifest(digest)));
  const result = runShell(script, { args: ['--install-dir', installDir], fakeBin: bin, env: { FIXTURE_ARCHIVE: archive } });
  assert.equal(result.code, 0, result.stderr);
  assert.equal(readFileSync(join(installDir, 'canter'), 'utf8'), '#!/bin/sh\necho canter-fixture\n');
  assert.match(readFileSync(curlLog, 'utf8'), /https:\/\/github\.com\/canter0\/canter-cli\/releases\/download\/v1\.2\.3\/canter_1\.2\.3_(darwin|linux)_(amd64|arm64)\.tar\.gz/);
});

test('a digest mismatch fails without touching an existing install', () => {
  const dir = workspace();
  const { archive } = fixtureArchive(dir);
  const bin = join(dir, 'bin');
  mkdirSync(bin);
  stub(bin, 'curl', `out=""; while [ "$#" -gt 0 ]; do case "$1" in -o) out="$2"; shift 2;; *) shift;; esac; done
cp "${archive}" "$out"`);
  const installDir = join(dir, 'install');
  mkdirSync(installDir);
  writeFileSync(join(installDir, 'canter'), 'EXISTING');
  const script = buildCLIInstallScript(parseCLIReleaseManifest(manifest('b'.repeat(64))));
  const result = runShell(script, { args: ['--install-dir', installDir], fakeBin: bin });
  assert.equal(result.code, 1);
  assert.match(result.stderr, /digest mismatch/);
  assert.equal(readFileSync(join(installDir, 'canter'), 'utf8'), 'EXISTING');
});

test('--version selects a pinned non-stable release', () => {
  const dir = workspace();
  const { archive, digest } = fixtureArchive(dir);
  const bin = join(dir, 'bin');
  mkdirSync(bin);
  const curlLog = join(dir, 'curl.log');
  stub(bin, 'curl', `out=""; url=""
while [ "$#" -gt 0 ]; do case "$1" in -o) out="$2"; shift 2;; -*) shift;; *) url="$1"; shift;; esac; done
echo "$url" >> "${curlLog}"
cp "${archive}" "$out"`);
  const data = { stable: 'v1.2.3', releases: { 'v1.2.3': {}, 'v9.9.9': {} } };
  for (const version of Object.keys(data.releases)) for (const platform of ['darwin_amd64', 'darwin_arm64', 'linux_amd64', 'linux_arm64']) data.releases[version][platform] = digest;
  const script = buildCLIInstallScript(parseCLIReleaseManifest(JSON.stringify(data)));
  const installDir = join(dir, 'install');
  const result = runShell(script, { args: ['--version', 'v9.9.9', '--install-dir', installDir], fakeBin: bin });
  assert.equal(result.code, 0, result.stderr);
  assert.match(readFileSync(curlLog, 'utf8'), /download\/v9\.9\.9\/canter_9\.9\.9_/);
  const missing = runShell(script, { args: ['--version', 'v8.0.0', '--install-dir', join(dir, 'other')], fakeBin: bin });
  assert.equal(missing.code, 1);
  assert.match(missing.stderr, /no release v8\.0\.0/);
});

test('the install refuses unsafe destinations', () => {
  const dir = workspace();
  const { archive, digest } = fixtureArchive(dir);
  const bin = join(dir, 'bin');
  mkdirSync(bin);
  stub(bin, 'curl', `out=""; while [ "$#" -gt 0 ]; do case "$1" in -o) out="$2"; shift 2;; *) shift;; esac; done
cp "${archive}" "$out"`);
  const script = buildCLIInstallScript(parseCLIReleaseManifest(manifest(digest)));

  const dirTarget = join(dir, 'dir-target');
  mkdirSync(dirTarget);
  mkdirSync(join(dirTarget, 'canter'));
  let result = runShell(script, { args: ['--install-dir', dirTarget], fakeBin: bin });
  assert.equal(result.code, 1);
  assert.match(result.stderr, /not a regular file/);

  const linkTarget = join(dir, 'link-target');
  mkdirSync(linkTarget);
  execFileSync('ln', ['-s', join(dir, 'elsewhere'), join(linkTarget, 'canter')]);
  result = runShell(script, { args: ['--install-dir', linkTarget], fakeBin: bin });
  assert.equal(result.code, 1);
  assert.match(result.stderr, /not a regular file/);

  const linkDir = join(dir, 'link-dir');
  execFileSync('ln', ['-s', dirTarget, linkDir]);
  result = runShell(script, { args: ['--install-dir', linkDir], fakeBin: bin });
  assert.equal(result.code, 1);
  assert.match(result.stderr, /must be a real directory owned by you/);

  result = runShell(script, { args: ['--install-dir', 'relative/bin'], fakeBin: bin });
  assert.equal(result.code, 1);
  assert.match(result.stderr, /absolute path/);
});

test('an archive without the canter member fails instead of installing an empty file', () => {
  const dir = workspace();
  const { archive, digest } = fixtureArchive(dir, '');
  const bin = join(dir, 'bin');
  mkdirSync(bin);
  stub(bin, 'curl', `out=""; while [ "$#" -gt 0 ]; do case "$1" in -o) out="$2"; shift 2;; *) shift;; esac; done
cp "${archive}" "$out"`);
  const installDir = join(dir, 'install');
  const script = buildCLIInstallScript(parseCLIReleaseManifest(manifest(digest)));
  const result = runShell(script, { args: ['--install-dir', installDir], fakeBin: bin });
  assert.equal(result.code, 1);
  assert.match(result.stderr, /did not contain the canter binary/);
  assert.equal(existsSync(join(installDir, 'canter')), false);
});

test('unsupported platforms fail before downloading', () => {
  const dir = workspace();
  const bin = join(dir, 'bin');
  mkdirSync(bin);
  const curlLog = join(dir, 'curl.log');
  stub(bin, 'uname', `if [ "$1" = "-s" ]; then echo FreeBSD; else echo amd64; fi`);
  stub(bin, 'curl', `echo called >> "${curlLog}"; exit 1`);
  const script = buildCLIInstallScript(parseCLIReleaseManifest(manifest('a'.repeat(64))));
  const result = runShell(script, { fakeBin: bin });
  assert.equal(result.code, 1);
  assert.match(result.stderr, /unsupported platform FreeBSD\/amd64/);
  assert.equal(existsSync(curlLog), false);
});
