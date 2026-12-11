import contextlib
import importlib.util
import io
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location(
    'canter_ci_firecracker_pins', Path(__file__).with_name('canter-ci-firecracker-pins.py'))
pins = importlib.util.module_from_spec(spec)
spec.loader.exec_module(pins)


def run_lint(arguments):
    stdout = io.StringIO()
    stderr = io.StringIO()
    with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
        status = pins.main(arguments)
    return status, stdout.getvalue(), stderr.getvalue()


class FirecrackerSecurityPinTests(unittest.TestCase):
    def test_repository_pins_are_current_with_the_real_clock(self):
        status, stdout, stderr = run_lint([])
        self.assertEqual(status, 0, stderr)
        self.assertIn('security pins OK', stdout)
        self.assertIn('firecracker=1.18.0', stdout)
        self.assertIn('ubuntuSnapshot=20261206T000000Z', stdout)

    def test_snapshot_staleness_is_time_gated_deterministically(self):
        status, _, stderr = run_lint(['--now', '2027-02-01T00:00:00Z'])
        self.assertEqual(status, 1)
        self.assertIn('57 days old', stderr)
        self.assertIn('within 45 days', stderr)

    def test_security_pin_parser_rejects_non_midnight_snapshot(self):
        with self.assertRaisesRegex(ValueError, 'midnight UTC'):
            pins.parse_snapshot('20261206T010000Z')

    def test_firecracker_floor_excludes_the_cve_affected_series(self):
        self.assertLess(pins.parse_version('1.16.1'), pins.MINIMUM_FIRECRACKER)
        self.assertGreaterEqual(pins.parse_version('1.18.0'), pins.MINIMUM_FIRECRACKER)

    def test_snapshot_package_versions_are_the_measured_security_pins(self):
        self.assertEqual(pins.EXPECTED_MYSQL_SERVER_VERSION, '8.0.46-0ubuntu0.24.04.5')
        self.assertEqual(pins.EXPECTED_LINUX_IMAGE_VIRTUAL_VERSION, '6.8.0-155.155')


if __name__ == '__main__':
    unittest.main()
