"""update-worker, which keeps the worker's package at its server's version.

The worker writes update.json in its folder when its server runs another
version, and watchmymedia-worker-update.path runs update-worker as root.
Here it runs with stand-ins for apt, dnf, dpkg-query and rpm; the smoke test
(smoke-check.sh) runs the path unit for real, down a version and back.

  python3 -I -m unittest discover -s deploy/linux -p '*_test.py'
"""
import pathlib
import shutil
import subprocess
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
SCRIPT = HERE / 'update-worker.sh'

STUBS = {
    'dpkg-query': '[ -e "$STATE/installed" ] && cat "$STATE/installed"',
    'rpm': '[ -e "$STATE/installed" ] && cat "$STATE/installed"',
    'apt-get': 'log "apt-get $*"; cat >/dev/null',
    'dnf': 'log "dnf $*"; cat >/dev/null',
}
TOOLS = ('sh', 'head', 'tr', 'sed', 'grep', 'printf', 'env', 'cat')


class UpdateWorkerTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        tmp = pathlib.Path(self.tmp.name)
        self.state, self.calls, self.file = tmp / 'state', tmp / 'calls', tmp / 'update.json'
        self.state.mkdir()
        self.bin = tmp / 'bin'
        self.bin.mkdir()
        for name in TOOLS:
            if shutil.which(name):
                (self.bin / name).symlink_to(shutil.which(name))

    def tearDown(self):
        self.tmp.cleanup()

    def run_update(self, update, installed='3.2.3', kind='deb'):
        """Runs update-worker with update.json holding update (None: no file)."""
        if update is None:
            self.file.unlink(missing_ok=True)
        else:
            self.file.write_text(update)
        (self.state / 'installed').write_text(installed)
        for name, body in STUBS.items():
            stub = self.bin / name
            stub.unlink(missing_ok=True)
            if name in {'deb': ('dpkg-query', 'apt-get'), 'rpm': ('rpm', 'dnf')}[kind]:
                stub.write_text(f'#!/bin/sh\nlog() {{ echo "$*" >> "{self.calls}"; }}\n{body}\n')
                stub.chmod(0o755)
        self.calls.unlink(missing_ok=True)
        result = subprocess.run(['sh', str(SCRIPT), str(self.file)], capture_output=True, text=True, timeout=30,
                                env={'PATH': str(self.bin), 'STATE': str(self.state)})
        made = self.calls.read_text().splitlines() if self.calls.exists() else []
        return result, made

    def test_it_installs_the_servers_version_with_apt(self):
        result, made = self.run_update('{"version": "v3.3.0"}\n')
        self.assertEqual(0, result.returncode, result.stderr)
        # Only WatchMyMedia's list is read again, and the others are kept.
        self.assertEqual(['apt-get update -q -o Dir::Etc::SourceList=sources.list.d/watchmymedia.sources '
                          '-o Dir::Etc::SourceParts=- -o APT::Get::List-Cleanup=0',
                          'apt-get install -y -q --allow-downgrades -o DPkg::Lock::Timeout=600 '
                          '-o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold '
                          'watchmymedia-worker=3.3.0'], made)
        self.assertIn('Installing version 3.3.0 of the worker', result.stdout)

    def test_it_follows_its_server_down_and_to_a_beta(self):
        # The system's own updates may have gone past the server.
        _, made = self.run_update('{"version":"3.3.0"}', installed='3.4.0')
        self.assertTrue(made[-1].endswith(' --allow-downgrades -o DPkg::Lock::Timeout=600 -o Dpkg::Options::=--force-confdef '
                                          '-o Dpkg::Options::=--force-confold watchmymedia-worker=3.3.0'), made)
        # A pre-release is the package's version with ~, which sorts before the release.
        _, made = self.run_update('{\n  "version": "v3.4.0-beta.2"\n}\n', installed='3.3.0')
        self.assertTrue(made[-1].endswith(' watchmymedia-worker=3.4.0~beta.2'), made)
        _, made = self.run_update('{"version":"3.3.0-rc.1"}', installed='3.3.0', kind='rpm')
        self.assertEqual(['dnf install -y -q --setopt=watchmymedia.metadata_expire=0 watchmymedia-worker-3.3.0~rc.1'], made)

    def test_the_same_version_installs_nothing(self):
        # Versions compare exactly, betas included.
        for update, installed in (('{"version":"v3.3.0"}', '3.3.0'), ('{"version":"3.4.0-beta.1"}', '3.4.0~beta.1')):
            for kind in ('deb', 'rpm'):
                with self.subTest(update=update, kind=kind):
                    result, made = self.run_update(update, installed=installed, kind=kind)
                    self.assertEqual(0, result.returncode, result.stderr)
                    self.assertEqual([], made)
                    self.assertIn("at its server's version", result.stdout)
        _, made = self.run_update('{"version":"3.4.0-beta.1"}', installed='3.4.0')
        self.assertTrue(made[-1].endswith('watchmymedia-worker=3.4.0~beta.1'), made)

    def test_no_file_asks_for_nothing(self):
        # The path unit sees the file removed, too.
        result, made = self.run_update(None)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual([], made)

    def test_anything_but_a_releases_version_is_refused(self):
        # The worker writes the file, not root: nothing in it reaches apt or
        # dnf but a release's version.
        for update in ('{"version":"3.3"}', '{"version":"3.3.0-5-gabc1234"}', '{"version":"0.0.0+dev"}',
                       '{"version":"3.3.0; rm -rf /"}', '{"version":"--allow-unauthenticated"}',
                       '{"version":"3.3.0 -o APT::Get::AllowUnauthenticated=true"}', '{"version":"3.3.0-beta"}',
                       '{"version":""}', '{}', 'not json', '', '{"version":"3.3.0\\n3.4.0"}', '{"version":"12345.0.0"}'):
            for kind in ('deb', 'rpm'):
                with self.subTest(update=update, kind=kind):
                    result, made = self.run_update(update, kind=kind)
                    self.assertEqual(1, result.returncode)
                    self.assertIn("names no release's version", result.stderr)
                    self.assertEqual([], made)

    def test_apt_and_dnf_read_nothing_from_its_input(self):
        code = SCRIPT.read_text().replace('\\\n', ' ')
        commands = [line for line in code.splitlines() if not line.lstrip().startswith('#')
                    and any(word in line for word in ('apt-get update', 'apt-get install', 'dnf install'))]
        self.assertEqual(3, len(commands), commands)
        for line in commands:
            self.assertTrue(line.rstrip().endswith('</dev/null'), line)

    def test_the_units_run_it_on_the_workers_file(self):
        path = (HERE / 'watchmymedia-worker-update.path').read_text()
        service = (HERE / 'watchmymedia-worker-update.service').read_text()
        self.assertIn('\nPathChanged=/var/lib/watchmymedia-worker/update.json\n', path)
        self.assertIn('\nWantedBy=multi-user.target\n', path)
        # A path unit starts the service of its own name, as root, once.
        self.assertIn('\nType=oneshot\n', service)
        self.assertIn('\nExecStart=/usr/lib/watchmymedia/update-worker /var/lib/watchmymedia-worker/update.json\n',
                      service)
        self.assertNotIn('User=', service)
        self.assertNotIn('[Install]', service)
        # The path unit would stop watching once the service hit a start limit.
        unit_section = service.split('[Service]')[0]
        self.assertIn('\nStartLimitIntervalSec=0\n', unit_section)
        # The folder is the one the worker's service keeps.
        worker = (HERE / 'watchmymedia-worker.service').read_text()
        self.assertIn('\nEnvironment=WATCHMYMEDIA_WORKER_DIR=/var/lib/watchmymedia-worker\n', worker)


if __name__ == '__main__':
    unittest.main()
