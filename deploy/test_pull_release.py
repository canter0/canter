import gzip
import grp
import hashlib
import importlib.util
import io
import json
import os
import pwd
from pathlib import Path
import subprocess
import tempfile
import tarfile
import unittest
from unittest.mock import call, patch

spec = importlib.util.spec_from_file_location('release', Path(__file__).with_name('pull-release.py'))
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


class R2BackupTests(unittest.TestCase):
    def test_round_trip_and_failures_preserve_the_supplied_archive(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            binary = root / 'bin'
            binary.mkdir()
            aws = binary / 'aws'
            aws.write_text('''#!/usr/bin/env python3
import os, pathlib, sys
source, target = sys.argv[5:7]
stored = pathlib.Path(os.environ['BACKUP_TEST_OBJECT'])
if source.startswith('s3://'):
    pathlib.Path(target).write_bytes(b'corrupt' if os.environ['BACKUP_TEST_MODE'] == 'corrupt' else stored.read_bytes())
else:
    if os.environ['BACKUP_TEST_MODE'] == 'upload-failure': sys.exit(1)
    stored.write_bytes(pathlib.Path(source).read_bytes())
''')
            restore = binary / 'pg_restore'
            restore.write_text('#!/bin/sh\ntest "$1" = --list && test -s "$2"\n')
            for executable in (aws, restore):
                executable.chmod(0o755)
            archive = root / 'database.dump'
            content = b'original database archive'
            environment = dict(os.environ, PATH=str(binary) + os.pathsep + os.environ['PATH'],
                               CANTER_M1_ACCESS_KEY='test', CANTER_M1_SECRET_KEY='test',
                               CANTER_M1_REGION='auto', CANTER_M1_BUCKET='private-backups',
                               CANTER_M1_ENDPOINT='https://example.invalid',
                               BACKUP_TEST_OBJECT=str(root / 'object'))
            for mode in ('success', 'upload-failure', 'corrupt'):
                with self.subTest(mode=mode):
                    archive.write_bytes(content)
                    result = subprocess.run(['sh', str(Path(__file__).with_name('postgres-backup.sh')),
                                             str(archive), 'deployments/test.dump'],
                                            env=dict(environment, BACKUP_TEST_MODE=mode), capture_output=True)
                    self.assertEqual(result.returncode == 0, mode == 'success', result.stderr.decode())
                    self.assertEqual(archive.read_bytes(), content)
                    self.assertFalse(list(root.glob('*.verify.*')))
                    if mode == 'success':
                        self.assertEqual(result.stdout.decode().strip(),
                                         's3://private-backups/ops/control-plane/postgres/deployments/test.dump')


class RetentionTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        base = Path(temporary.name)
        self.root, self.state, self.harness = base / 'root', base / 'state', base / 'harness'
        self.releases, self.runtimes = self.root / 'releases', self.harness / 'releases'
        for path in (self.releases, self.runtimes, self.state):
            path.mkdir(parents=True)
        self.shas = [f'{number:040x}' for number in range(6)]
        self.paths = [self.releases / ('actions-' + sha) for sha in self.shas]
        for number, (sha, path) in enumerate(zip(self.shas, self.paths)):
            public = path / 'previous-web/public'
            public.mkdir(parents=True)
            previous = self.shas[number - 1] if number else '9' * 40
            (public / 'release.json').write_text(json.dumps({'commit': previous}))
            (path / 'canter-controlplane').write_bytes(b'executable')
            (path / 'canter-ci-enforcer').write_bytes(b'executable')
            (path / 'previous-ci-enforcer').write_bytes(b'executable')
            (path / 'database.dump').write_bytes(('database-' + sha).encode())
            (self.runtimes / sha).mkdir()
        (self.state / 'current').write_text(self.shas[4])
        (self.state / 'failed').write_text(self.shas[5])
        (self.paths[5] / 'failed-web').mkdir()
        (self.harness / 'current').symlink_to(self.runtimes / self.shas[4])
        self.enterContext(patch.multiple(release, ROOT=self.root, STATE=self.state, HARNESS=self.harness))

    def test_prunes_artifacts_without_losing_backups_rollback_or_failed_releases(self):
        backups = {path / 'database.dump': (path / 'database.dump').read_bytes() for path in self.paths}
        outside = self.root / 'operator-file'
        outside.write_bytes(b'keep')
        (self.paths[0] / 'web').symlink_to(outside)
        (self.paths[0] / 'operator-note').write_bytes(b'keep')
        linked_release = self.releases / ('actions-' + '7' * 40)
        linked_release.symlink_to(self.paths[5])

        release.prune_releases(self.shas[4])
        release.prune_releases(self.shas[4])

        for path, content in backups.items():
            self.assertEqual(path.read_bytes(), content)
        for path in self.paths[2:]:
            self.assertTrue((path / 'previous-web').is_dir())
            self.assertTrue((path / 'canter-controlplane').is_file())
            self.assertTrue((path / 'canter-ci-enforcer').is_file())
            self.assertTrue((path / 'previous-ci-enforcer').is_file())
        for path in self.paths[:2]:
            self.assertFalse((path / 'previous-web').exists())
            self.assertFalse((path / 'canter-controlplane').exists())
            self.assertFalse((path / 'canter-ci-enforcer').exists())
            self.assertFalse((path / 'previous-ci-enforcer').exists())
        self.assertFalse((self.runtimes / self.shas[0]).exists())
        for sha in self.shas[1:]:
            self.assertTrue((self.runtimes / sha).is_dir())
        self.assertEqual(outside.read_bytes(), b'keep')
        self.assertEqual((self.paths[0] / 'operator-note').read_bytes(), b'keep')
        self.assertTrue(linked_release.is_symlink())

    def test_invalid_rollback_metadata_leaves_all_artifacts_untouched(self):
        manifest = self.paths[4] / 'previous-web/public/release.json'
        original = manifest.read_bytes()
        for content in (b'broken JSON', b'null', b'{}', json.dumps({'commit': self.shas[4]}).encode(),
                        json.dumps({'commit': '../outside'}).encode()):
            with self.subTest(content=content):
                manifest.write_bytes(content)
                release.prune_releases(self.shas[4])
                self.assertTrue((self.paths[0] / 'canter-controlplane').is_file())
                self.assertTrue((self.runtimes / self.shas[0]).is_dir())
        manifest.write_bytes(original)
        (self.harness / 'current').unlink()
        (self.harness / 'current').symlink_to(self.runtimes / self.shas[0])
        release.prune_releases(self.shas[4])
        self.assertTrue((self.paths[0] / 'canter-controlplane').is_file())
        self.assertTrue((self.runtimes / self.shas[0]).is_dir())

    def test_web_only_chain_keeps_older_active_runtime(self):
        for path in self.paths[1:5]:
            (path / 'retained-runtime').write_text(self.shas[0])
        (self.harness / 'current').unlink()
        (self.harness / 'current').symlink_to(self.runtimes / self.shas[0])
        release.prune_releases(self.shas[4])
        self.assertTrue((self.runtimes / self.shas[0]).is_dir())
        self.assertFalse((self.paths[0] / 'previous-web').exists())


class QuickPollTests(unittest.TestCase):
    def test_redirect_is_only_a_hint_between_authoritative_sweeps(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(release, 'STATE', Path(tmp)):
            sha = 'a' * 40
            (Path(tmp) / 'current').write_text(sha)
            with patch.object(release, 'run') as head:
                self.assertFalse(release.latest_unchanged())
                head.assert_not_called()
                head.return_value.stdout = f'https://github.com/{release.REPO}/releases/tag/production-{sha}'.encode()
                self.assertTrue(release.latest_unchanged())
                head.return_value.stdout = b'https://example.test/untrusted'
                self.assertFalse(release.latest_unchanged())
                os.utime(Path(tmp) / 'last-sweep', (0, 0))
                self.assertFalse(release.latest_unchanged())


class DownloadTests(unittest.TestCase):
    def test_download_streams_bounded_chunks_and_hashes_content(self):
        content = b'x' * (release.DOWNLOAD_CHUNK_SIZE * 2 + 7)

        class Response:
            def __init__(self):
                self.position = 0
                self.read_sizes = []

            def __enter__(self):
                return self

            def __exit__(self, *args):
                return False

            def read(self, size):
                self.read_sizes.append(size)
                chunk = content[self.position:self.position + size]
                self.position += len(chunk)
                return chunk

        response = Response()
        with tempfile.TemporaryFile() as output, patch.object(release.urllib.request, 'urlopen', return_value=response):
            digest = release.download('https://example.invalid/release.tar.gz', output)
            output.seek(0)
            self.assertEqual(output.read(), content)

        self.assertEqual(digest, hashlib.sha256(content).hexdigest())
        self.assertEqual(response.read_sizes, [release.DOWNLOAD_CHUNK_SIZE] * 4)

    def test_download_rejects_oversized_archive(self):
        class Response:
            def __enter__(self):
                return self

            def __exit__(self, *args):
                return False

            def read(self, size):
                return b'abcd'

        with tempfile.TemporaryFile() as output, \
                patch.object(release, 'MAX_ARCHIVE_BYTES', 3), \
                patch.object(release.urllib.request, 'urlopen', return_value=Response()):
            with self.assertRaisesRegex(RuntimeError, 'compressed size limit'):
                release.download('https://example.invalid/release.tar.gz', output)
            self.assertEqual(output.tell(), 0)


class ArchiveLimitTests(unittest.TestCase):
    def test_rejects_too_many_members(self):
        class Archive:
            def __iter__(self):
                for _ in range(3):
                    yield type('Member', (), {'size': 0})()

        with patch.object(release, 'MAX_ARCHIVE_MEMBERS', 2):
            with self.assertRaisesRegex(RuntimeError, 'too many entries'):
                release.validate_archive(Archive())

    def test_rejects_excessive_expanded_size(self):
        class Archive:
            def __iter__(self):
                yield type('Member', (), {'size': 4})()
                yield type('Member', (), {'size': 1})()

        with patch.object(release, 'MAX_EXPANDED_BYTES', 4):
            with self.assertRaisesRegex(RuntimeError, 'expanded size limit'):
                release.validate_archive(Archive())

    @staticmethod
    def header(name, size, kind):
        header = bytearray(512)
        header[:len(name)] = name
        header[100:108] = b'0000644\0'
        header[108:116] = b'0000000\0'
        header[116:124] = b'0000000\0'
        header[124:136] = f'{size:011o}\0'.encode()
        header[136:148] = b'00000000000\0'
        header[148:156] = b'        '
        header[156:157] = kind
        header[257:263] = b'ustar\0'
        header[263:265] = b'00'
        checksum = sum(header)
        header[148:156] = f'{checksum:06o}\0 '.encode()
        return bytes(header)

    def test_rejects_oversized_pax_and_gnu_longname_before_body_read(self):
        # These tiny gzip fixtures advertise a large metadata body but contain
        # only an end marker. The parser must reject from the header itself.
        for kind in (b'x', b'L'):
            with self.subTest(kind=kind):
                archive = io.BytesIO(gzip.compress(
                    self.header(b'metadata', 4096, kind) + bytes(1024)))
                with patch.object(release, 'MAX_TAR_METADATA_BYTES', 32):
                    with self.assertRaisesRegex(RuntimeError, 'metadata record'):
                        with release.BoundedTar(archive) as tar:
                            release.validate_archive(tar)

    def test_raw_expanded_limit_counts_tar_padding_and_headers(self):
        raw = self.header(b'file', 1, b'0') + b'x' + bytes(511) + bytes(1024)
        archive = io.BytesIO(gzip.compress(raw))
        # The file payload is one byte, but its padded tar stream plus headers
        # exceeds this limit.
        with patch.object(release, 'MAX_EXPANDED_BYTES', 1024):
            with self.assertRaisesRegex(RuntimeError, 'expanded size limit'):
                with release.BoundedTar(archive) as tar:
                    release.validate_archive(tar)

    def test_valid_gnu_and_pax_archives_remain_readable(self):
        long_name = 'nested/' + ('n' * 120)
        for archive_format in (tarfile.GNU_FORMAT, tarfile.PAX_FORMAT):
            with self.subTest(format=archive_format):
                raw = io.BytesIO()
                with tarfile.open(fileobj=raw, mode='w', format=archive_format) as tar:
                    info = tarfile.TarInfo(long_name)
                    info.size = 1
                    tar.addfile(info, io.BytesIO(b'x'))
                compressed = io.BytesIO(gzip.compress(raw.getvalue()))
                with release.BoundedTar(compressed) as tar:
                    release.validate_archive(tar)
                with tempfile.TemporaryDirectory() as directory:
                    with release.BoundedTar(compressed) as tar:
                        for member in tar:
                            tar.extract(member, directory, filter='data')
                    self.assertEqual((Path(directory) / long_name).read_bytes(), b'x')

    def test_rejects_unverified_or_concatenated_gzip_data(self):
        raw = io.BytesIO()
        with tarfile.open(fileobj=raw, mode='w') as tar:
            info = tarfile.TarInfo('file')
            info.size = 1
            tar.addfile(info, io.BytesIO(b'x'))
        valid = gzip.compress(raw.getvalue())
        bad_crc = valid[:-8] + bytes([valid[-8] ^ 1]) + valid[-7:]
        fixtures = {
            'bad CRC': bad_crc,
            'trailing byte': valid + b'x',
            'second gzip member': valid + gzip.compress(b'extra'),
            'truncated trailer': valid[:-4],
        }
        for label, data in fixtures.items():
            with self.subTest(label=label):
                with self.assertRaises((RuntimeError, EOFError, release.zlib.error)):
                    with release.BoundedTar(io.BytesIO(data)) as tar:
                        release.validate_archive(tar)


class ActivationTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        root = Path(self.tmp.name)
        self.root = root / 'opt'
        self.state = root / 'state'
        self.state.mkdir()
        (self.root / 'bin').mkdir(parents=True)
        self.root.chmod(0o750)
        (self.root / 'bin/canter-controlplane').write_text('old-binary')
        (self.root / 'web').mkdir()
        (self.root / 'web').chmod(0o750)
        (self.root / 'web/page').write_text('old-web')
        (self.root / 'web/.next/cache').mkdir(parents=True)
        self.next = root / 'release'
        (self.next / 'web').mkdir(parents=True)
        (self.next / 'web/page').write_text('new-web')
        (self.next / 'web/.next').mkdir()
        (self.next / 'canter-controlplane').write_text('new-binary')
        self.sha = 'a' * 40
        self.harness = root / 'harness'
        self.systemd = root / 'systemd'
        self.systemd.mkdir()
        (self.systemd / 'canter-web.service').write_text('User=canter\nGroup=canter\n')
        (self.next / 'harness/node_modules/just-bash').mkdir(parents=True)
        (self.next / 'harness/runner.mjs').write_text('new-runner')
        (self.next / 'harness/node_modules/just-bash/package.json').write_text('{}')
        (self.next / 'deploy').mkdir()
        for name in release.RUNTIME_UNITS:
            content = 'User=canter-web\nGroup=canter-web\n' if name == 'canter-web.service' else 'new-unit'
            (self.next / 'deploy' / name).write_text(content)
        (self.next / 'canter-static-linux').write_text('new-static')
        (self.next / 'canter-ci-enforcer').write_text('new-enforcer')
        (self.next / 'deploy' / release.ENFORCER_UNIT).write_text('new-enforcer-unit')
        p = patch.object(release, 'unit_state', return_value=False)
        p.start()
        self.addCleanup(p.stop)
        for name, value in [('ROOT', self.root), ('STATE', self.state), ('HARNESS', self.harness), ('SYSTEMD', self.systemd)]:
            p = patch.object(release, name, value)
            p.start()
            self.addCleanup(p.stop)
        p = patch.object(release, 'ensure_web_account')
        self.ensure_web_account = p.start()
        self.addCleanup(p.stop)

    def web_base(self):
        base = 'b' * 40
        (self.state / 'current').write_text(base)
        (self.next / 'web-only-base').write_text(base)
        (self.harness / 'releases' / base).mkdir(parents=True)
        (self.harness / 'current').symlink_to(self.harness / 'releases' / base)
        return base

    @patch.object(release, 'run')
    def test_web_only_keeps_backend_and_records_runtime(self, run):
        base = self.web_base()
        with patch.object(release, 'healthy', return_value=True):
            release.activate(self.next, self.sha)
        self.assertEqual((self.root / 'web/page').read_text(), 'new-web')
        self.assertEqual((self.next / 'retained-runtime').read_text(), base)
        self.assertEqual((self.state / 'current').read_text(), self.sha)
        self.assertEqual((self.root / 'bin/canter-controlplane').read_text(), 'old-binary')
        self.assertEqual([c.args for c in run.call_args_list if c.args[0] == 'systemctl'],
                         [('systemctl', 'stop', 'canter-web'), ('systemctl', 'start', 'canter-web')])

    @patch.object(release.time, 'sleep')
    @patch.object(release, 'run')
    def test_web_only_failed_candidate_restores_previous_tree(self, run, sleep):
        base = self.web_base()
        with patch.object(release, 'healthy', side_effect=lambda sha: sha == base):
            with self.assertRaisesRegex(RuntimeError, 'readiness'):
                release.activate(self.next, self.sha)
        self.assertEqual((self.state / 'current').read_text(), base)
        self.assertEqual((self.state / 'failed').read_text(), self.sha)
        self.assertEqual((self.root / 'web/page').read_text(), 'old-web')

    @patch.object(release.subprocess, 'run')
    @patch.object(release, 'run')
    @patch.object(release, 'healthy', return_value=True)
    def test_skipped_parent_uses_full_release(self, health, run, subprocess):
        self.web_base()
        (self.state / 'current').write_text('c' * 40)
        release.activate(self.next, self.sha)
        self.assertEqual((self.root / 'bin/canter-controlplane').read_text(), 'new-binary')
        self.assertFalse((self.next / 'retained-runtime').exists())

    @patch.object(release.subprocess, 'run')
    @patch.object(release, 'run')
    @patch.object(release, 'healthy', return_value=True)
    def test_repository_traced_web_cache_matches_packaged_layout(self, health, run, subprocess):
        for tree in (self.root / 'web', self.next / 'web'):
            (tree / 'web').mkdir()
            (tree / 'web/server.js').write_text('next-server')
            (tree / '.next').rename(tree / 'web/.next')
        release.activate(self.next, self.sha)
        self.assertTrue((self.root / 'web/web/.next/cache').is_dir())
        self.assertFalse((self.root / 'web/.next').exists())
        self.assertEqual((self.systemd / 'canter-web.service').read_text(), 'User=canter-web\nGroup=canter-web\n')

    @patch.object(release.subprocess, 'run')
    @patch.object(release, 'run')
    @patch.object(release, 'healthy', return_value=True)
    def test_success_retains_r2_backup_receipt_and_records_commit(self, health, run, subprocess):
        self.assertEqual((self.systemd / 'canter-web.service').read_text(), 'User=canter\nGroup=canter\n')
        self.assertEqual(self.root.stat().st_mode & 0o777, 0o750)
        release.activate(self.next, self.sha)
        self.assertEqual((self.root / 'bin/canter-controlplane').read_text(), 'new-binary')
        self.assertEqual((self.root / 'web/page').read_text(), 'new-web')
        self.assertEqual((self.next / 'previous-web/page').read_text(), 'old-web')
        self.assertEqual((self.state / 'current').read_text(), self.sha)
        self.assertEqual((self.root / 'bin/canter-static-linux').read_text(), 'new-static')
        self.assertEqual((self.harness / 'current/runner.mjs').read_text(), 'new-runner')
        self.assertTrue((self.harness / 'current').is_symlink())
        run.assert_any_call('systemctl', 'enable', '--now', 'canter-harness.socket')
        self.assertNotIn(('systemctl', 'stop', 'canter-harness.socket'), [c.args for c in run.call_args_list])
        self.assertTrue(any('pg_restore' in call.args[0] for call in subprocess.call_args_list))
        self.assertFalse((self.next / 'database.dump').exists())
        key = f'deployments/{self.sha}/{hashlib.sha256(b"").hexdigest()}.dump'
        self.assertEqual((self.next / 'database.r2-key').read_text(), 'ops/control-plane/postgres/' + key + '\n')
        run.assert_any_call(str(self.root / 'deploy/postgres-backup.sh'), str(self.next / 'database.dump'), key)
        self.ensure_web_account.assert_called_once_with()
        self.assertEqual((self.root / 'web/.next/cache').stat().st_mode & 0o700, 0o700)
        self.assertEqual(sum(c.args[:3] == ('chown', '-R', 'canter-web:canter-web') for c in run.call_args_list), 2)
        self.assertEqual((self.systemd / 'canter-web.service').read_text(), 'User=canter-web\nGroup=canter-web\n')
        self.assertFalse((self.systemd / 'canter-web.pending').exists())
        self.assertEqual(self.root.stat().st_mode & 0o751, 0o751)
        calls = [item.args for item in run.call_args_list]
        self.assertLess(calls.index(('systemctl', 'daemon-reload')),
                        calls.index(('systemctl', 'restart', 'canter-controlplane', 'canter-web')))
        self.assertLess(calls.index((str(self.root / 'deploy/postgres-backup.sh'), str(self.next / 'database.dump'), key)),
                        calls.index(('sudo', '-u', 'postgres', 'createdb', 'canter_deploy_verify_' + self.sha[:12])))

    def test_r2_or_restore_failure_keeps_local_backup_and_live_application(self):
        for stage in ('r2', 'restore'):
            with self.subTest(stage=stage):
                def command(*args):
                    if stage == 'r2' and args[0].endswith('postgres-backup.sh'):
                        raise RuntimeError('R2 failed')

                def database_command(args, **kwargs):
                    if stage == 'restore' and 'pg_restore' in args:
                        raise RuntimeError('restore failed')

                with patch.object(release, 'run', side_effect=command) as commands, \
                        patch.object(release.subprocess, 'run', side_effect=database_command):
                    with self.assertRaisesRegex(RuntimeError, 'failed'):
                        release.activate(self.next, self.sha)
                self.assertTrue((self.next / 'database.dump').exists())
                self.assertFalse((self.next / 'database.r2-key').exists())
                self.assertEqual((self.root / 'web/page').read_text(), 'old-web')
                self.assertFalse((self.state / 'current').exists())
                self.assertFalse(any(item.args[:2] == ('systemctl', 'stop') for item in commands.call_args_list))

    @patch.object(release.time, 'sleep')
    @patch.object(release.subprocess, 'run')
    @patch.object(release, 'run')
    @patch.object(release, 'healthy', return_value=False)
    def test_failed_health_restores_previous_release(self, health, run, subprocess, sleep):
        self.assertEqual((self.systemd / 'canter-web.service').read_text(), 'User=canter\nGroup=canter\n')
        self.assertEqual(self.root.stat().st_mode & 0o777, 0o750)
        with self.assertRaisesRegex(RuntimeError, 'readiness'):
            release.activate(self.next, self.sha)
        self.assertEqual((self.root / 'bin/canter-controlplane').read_text(), 'old-binary')
        self.assertEqual((self.root / 'web/page').read_text(), 'old-web')
        self.assertEqual((self.state / 'failed').read_text(), self.sha)
        self.assertEqual((self.systemd / 'canter-web.service').read_text(), 'User=canter-web\nGroup=canter-web\n')
        self.assertEqual(self.root.stat().st_mode & 0o751, 0o751)
        self.assertGreaterEqual(sum(c.args[:3] == ('chown', '-R', 'canter-web:canter-web') for c in run.call_args_list), 3)
        self.assertFalse((self.state / 'current').exists())
        self.assertFalse((self.root / 'bin/canter-static-linux').exists())
        self.assertFalse((self.harness / 'current').is_symlink())
        for name in release.HARNESS_UNITS:
            self.assertFalse((self.systemd / name).exists())

    @patch.object(release.subprocess, 'run')
    @patch.object(release, 'run')
    @patch.object(release, 'healthy', return_value=True)
    def test_success_installs_enforcer_and_restarts_only_an_active_unit(self, health, run, subprocess):
        release.activate(self.next, self.sha)
        self.assertEqual((self.root / 'bin/canter-ci-enforcer').read_text(), 'new-enforcer')
        self.assertEqual((self.systemd / release.ENFORCER_UNIT).read_text(), 'new-enforcer-unit')
        self.assertNotIn(('systemctl', 'restart', release.ENFORCER_UNIT), [c.args for c in run.call_args_list])

    @patch.object(release.subprocess, 'run')
    @patch.object(release, 'run')
    @patch.object(release, 'healthy', return_value=True)
    def test_success_restarts_an_active_enforcer(self, health, run, subprocess):
        with patch.object(release, 'unit_state', return_value=True):
            release.activate(self.next, self.sha)
        run.assert_any_call('systemctl', 'restart', release.ENFORCER_UNIT)

    @patch.object(release.time, 'sleep')
    @patch.object(release.subprocess, 'run')
    @patch.object(release, 'run')
    @patch.object(release, 'healthy', return_value=False)
    def test_failed_health_restores_previous_enforcer(self, health, run, subprocess, sleep):
        (self.root / 'bin/canter-ci-enforcer').write_text('old-enforcer')
        (self.systemd / release.ENFORCER_UNIT).write_text('old-enforcer-unit')
        with self.assertRaisesRegex(RuntimeError, 'readiness'):
            release.activate(self.next, self.sha)
        self.assertEqual((self.root / 'bin/canter-ci-enforcer').read_text(), 'old-enforcer')
        self.assertEqual((self.systemd / release.ENFORCER_UNIT).read_text(), 'old-enforcer-unit')

    @patch.object(release.subprocess, 'run')
    @patch.object(release, 'run')
    @patch.object(release, 'healthy', return_value=True)
    def test_failed_enforcer_restart_restores_and_restarts_active_original(self, health, run, subprocess):
        (self.root / 'bin/canter-ci-enforcer').write_text('old-enforcer')
        (self.systemd / release.ENFORCER_UNIT).write_text('old-enforcer-unit')
        # Active at snapshot and installation, inactive after the failed restart.
        active = [True]
        release.unit_state.side_effect = \
            lambda unit, state: active[0] if unit == release.ENFORCER_UNIT else False
        restarts = []

        def command(*args):
            if args == ('systemctl', 'restart', release.ENFORCER_UNIT):
                restarts.append(args)
                if len(restarts) == 1:
                    active[0] = False
                    raise RuntimeError('enforcer restart failed')

        run.side_effect = command
        with self.assertRaisesRegex(RuntimeError, 'enforcer restart failed'):
            release.activate(self.next, self.sha)
        self.assertEqual((self.root / 'bin/canter-ci-enforcer').read_text(), 'old-enforcer')
        self.assertEqual((self.systemd / release.ENFORCER_UNIT).read_text(), 'old-enforcer-unit')
        self.assertEqual(len(restarts), 2)

    @patch.object(release.time, 'sleep')
    @patch.object(release.subprocess, 'run')
    @patch.object(release, 'run')
    @patch.object(release, 'healthy', return_value=False)
    def test_failed_health_does_not_restart_inactive_original_enforcer(self, health, run, subprocess, sleep):
        (self.root / 'bin/canter-ci-enforcer').write_text('old-enforcer')
        (self.systemd / release.ENFORCER_UNIT).write_text('old-enforcer-unit')
        # Inactive at snapshot and installation; the new unit is live-active once
        # activation fails (the rollback-path stop call marks that boundary).
        active = [False]
        release.unit_state.side_effect = \
            lambda unit, state: active[0] if unit == release.ENFORCER_UNIT else False
        stops = []

        def command(*args):
            if args == ('systemctl', 'stop', 'canter-web', 'canter-controlplane'):
                stops.append(args)
                if len(stops) == 2:
                    active[0] = True

        run.side_effect = command
        with self.assertRaisesRegex(RuntimeError, 'readiness'):
            release.activate(self.next, self.sha)
        self.assertEqual((self.root / 'bin/canter-ci-enforcer').read_text(), 'old-enforcer')
        self.assertEqual((self.systemd / release.ENFORCER_UNIT).read_text(), 'old-enforcer-unit')
        self.assertNotIn(('systemctl', 'restart', release.ENFORCER_UNIT),
                         [call.args for call in run.call_args_list])

    @patch.object(release.subprocess, 'run', side_effect=RuntimeError('backup failed'))
    @patch.object(release, 'run')
    def test_backup_failure_does_not_stop_production(self, run, subprocess):
        with self.assertRaisesRegex(RuntimeError, 'backup failed'):
            release.activate(self.next, self.sha)
        run.assert_not_called()
        self.assertEqual((self.root / 'web/page').read_text(), 'old-web')

    @patch.object(release.subprocess, 'run')
    @patch.object(release, 'run')
    @patch.object(release, 'ensure_web_account', side_effect=RuntimeError('conflicting web account'))
    def test_conflicting_web_account_stops_before_backup_or_activation(self, ensure_account, run, subprocess):
        with self.assertRaisesRegex(RuntimeError, 'conflicting web account'):
            release.activate(self.next, self.sha)
        ensure_account.assert_called_once_with()
        run.assert_not_called()
        subprocess.assert_not_called()
        self.assertEqual((self.root / 'web/page').read_text(), 'old-web')

    @patch.object(release.time, 'sleep')
    @patch.object(release.subprocess, 'run')
    @patch.object(release, 'run')
    @patch.object(release, 'healthy', return_value=False)
    def test_failed_upgrade_restores_existing_runtime(self, health, run, subprocess, sleep):
        old = self.harness / 'releases/old'
        old.mkdir(parents=True)
        (old / 'runner.mjs').write_text('old-runner')
        (self.harness / 'current').symlink_to(old)
        (self.root / 'bin/canter-static-linux').write_text('old-static')
        for name in release.HARNESS_UNITS:
            (self.systemd / name).write_text('old-' + name)
        with patch.object(release, 'unit_state', return_value=True):
            with self.assertRaisesRegex(RuntimeError, 'readiness'):
                release.activate(self.next, self.sha)
        self.assertEqual((self.harness / 'current').resolve(), old.resolve())
        self.assertEqual((self.root / 'bin/canter-static-linux').read_text(), 'old-static')
        for name in release.HARNESS_UNITS:
            self.assertEqual((self.systemd / name).read_text(), 'old-' + name)
        run.assert_any_call('systemctl', 'start', 'canter-harness.socket')

    @patch.object(release.subprocess, 'run')
    @patch.object(release, 'run')
    def test_missing_runtime_artifact_restores_application(self, run, subprocess):
        (self.next / 'canter-static-linux').unlink()
        with self.assertRaisesRegex(RuntimeError, 'required runtime artifact'):
            release.activate(self.next, self.sha)
        self.assertEqual((self.root / 'web/page').read_text(), 'old-web')
        self.assertEqual((self.root / 'bin/canter-controlplane').read_text(), 'old-binary')
        self.assertEqual((self.systemd / 'canter-web.service').read_text(), 'User=canter\nGroup=canter\n')
        run.assert_any_call('systemctl', 'start', 'canter-controlplane', 'canter-web')


class RestoreUnitTests(unittest.TestCase):
    def test_failed_replace_keeps_original_and_removes_staging(self):
        with tempfile.TemporaryDirectory() as temporary:
            target = Path(temporary) / 'canter-harness.socket'
            target.write_bytes(b'original-unit')
            target.chmod(0o600)
            staged = []

            def failing_replace(self, destination):
                staged.append((self.read_bytes(), self.stat().st_mode & 0o777,
                               self.parent == target.parent))
                raise OSError('replace failed')

            with patch.object(Path, 'replace', failing_replace):
                with self.assertRaisesRegex(OSError, 'replace failed'):
                    release.restore_unit(target, b'new-unit')
            self.assertEqual(target.read_bytes(), b'original-unit')
            self.assertEqual(target.stat().st_mode & 0o777, 0o600)
            self.assertEqual(staged, [(b'new-unit', 0o644, True)])
            self.assertEqual([path.name for path in Path(temporary).iterdir()],
                             ['canter-harness.socket'])

            release.restore_unit(target, b'new-unit')
            self.assertEqual(target.read_bytes(), b'new-unit')
            self.assertEqual(target.stat().st_mode & 0o777, 0o644)
            release.restore_unit(target, None)
            self.assertFalse(target.exists())


class WebAccountTests(unittest.TestCase):
    def test_creates_missing_group_and_user_with_mocked_account_tools(self):
        web_group = grp.struct_group(('canter-web', 'x', 321, []))
        canter_group = grp.struct_group(('canter', 'x', 320, []))
        web_user = pwd.struct_passwd(('canter-web', 'x', 654, 321, '', '/nonexistent', '/usr/sbin/nologin'))
        canter_user = pwd.struct_passwd(('canter', 'x', 653, 320, '', '/var/lib/canter', '/usr/sbin/nologin'))

        def get_group(name):
            if name == 'canter-web':
                if get_group.web_missing:
                    get_group.web_missing = False
                    raise KeyError(name)
                return web_group
            return canter_group
        get_group.web_missing = True

        def get_user(name):
            if name == 'canter-web':
                if get_user.web_missing:
                    get_user.web_missing = False
                    raise KeyError(name)
                return web_user
            return canter_user
        get_user.web_missing = True

        with patch.object(release.grp, 'getgrnam', side_effect=get_group), \
             patch.object(release.pwd, 'getpwnam', side_effect=get_user), \
             patch.object(release.os, 'getgrouplist', return_value=[321]), \
             patch.object(release, 'run') as run:
            release.ensure_web_account()

        self.assertEqual(run.call_args_list, [
            call('groupadd', '--system', 'canter-web'),
            call('useradd', '--system', '--no-create-home', '--home-dir', '/nonexistent',
                 '--shell', '/usr/sbin/nologin', '--gid', 'canter-web', 'canter-web'),
        ])

    def test_rejects_existing_account_with_secret_reading_group(self):
        web_group = grp.struct_group(('canter-web', 'x', 321, []))
        canter_group = grp.struct_group(('canter', 'x', 320, []))
        web_user = pwd.struct_passwd(('canter-web', 'x', 654, 321, '', '/nonexistent', '/usr/sbin/nologin'))
        canter_user = pwd.struct_passwd(('canter', 'x', 653, 320, '', '/var/lib/canter', '/usr/sbin/nologin'))

        def get_group(name):
            return web_group if name == 'canter-web' else canter_group

        def get_user(name):
            return web_user if name == 'canter-web' else canter_user

        with patch.object(release.grp, 'getgrnam', side_effect=get_group), \
             patch.object(release.pwd, 'getpwnam', side_effect=get_user), \
             patch.object(release.os, 'getgrouplist', return_value=[321, 320]):
            with self.assertRaisesRegex(RuntimeError, 'dedicated nologin account'):
                release.ensure_web_account()

if __name__ == '__main__':
    unittest.main()
