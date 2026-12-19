"""update-worker, which keeps the worker's package at its server's version.

The worker writes update.json in its folder when its server runs another
version, and watchmymedia-worker-update.path runs update-worker as root.
Here it runs with stand-ins for apt, dnf, dpkg-query and rpm; the smoke test
(smoke-check.sh) runs the path unit for real, down a version and back.

  python3 -I -m unittest discover -s deploy/linux -p '*_test.py'
"""
import pathlib
import re
import shutil
import subprocess
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
SCRIPT = HERE / 'update-worker.sh'

# Stand-ins for the package managers. One that installs writes the version
# it was given into STATE/installed, unless STATE/inert says it does
# nothing (and succeeds) or STATE/fails says it fails. rpm --eval is the
# real rpm's where there is one (REAL_RPM), else the answer in STATE/order.
INSTALLS = ('last=; for each; do last=$each; done; [ -e "$STATE/fails" ] && exit 1; [ -e "$STATE/inert" ] && exit 0; '
            'printf %s "${last#watchmymedia-worker[-=]}" > "$STATE/installed"')
STUBS = {
    'dpkg-query': '[ -e "$STATE/installed" ] && cat "$STATE/installed"',
    'rpm': ('if [ "$1" = --eval ]; then [ -n "$REAL_RPM" ] && exec "$REAL_RPM" "$@"; cat "$STATE/order"; exit; fi\n'
            '[ -e "$STATE/installed" ] && cat "$STATE/installed"'),
    'apt-get': f'log "apt-get $*"; cat >/dev/null; [ "$1" = update ] && exit 0; {INSTALLS}',
    'dnf': f'log "dnf $*"; cat >/dev/null; {INSTALLS}',
    # A later try: STATE/waiting is a timer waiting, STATE/run-fails a
    # name systemd hasn't let go of yet.
    'systemctl': 'log "systemctl $*"; [ "$1" = is-active ] && [ -e "$STATE/waiting" ]',
    'systemd-run': 'log "systemd-run $*"; [ ! -e "$STATE/run-fails" ]',
    'sleep': 'log "sleep $*"',
}
TOOLS = ('sh', 'head', 'tr', 'sed', 'grep', 'printf', 'env', 'cat')
SYSTEMD = ('systemctl', 'systemd-run', 'sleep')
WAITING = 'systemctl is-active --quiet watchmymedia-worker-update-retry.timer'
RETRY = ('systemd-run --quiet --unit=watchmymedia-worker-update-retry --on-active=1h '
         "--timer-property=RemainAfterElapse=no --description=Try the WatchMyMedia worker's update again "
         'systemctl --no-block start watchmymedia-worker-update.service')
APT_INSTALL = ('apt-get install -y -q --allow-downgrades -o DPkg::Lock::Timeout=600 '
               '-o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold watchmymedia-worker=')
DNF = '-y -q --setopt=watchmymedia.metadata_expire=0 --setopt=watchmymedia.excludepkgs= watchmymedia-worker-'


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

    def run_update(self, update, installed='3.2.3', kind='deb', order=None, manager=None, retry=None, systemd=True):
        """Runs update-worker with update.json holding update (None: no
        file). order is what rpm's comparison of the two versions gives, for
        a stand-in rpm; manager makes the package manager 'inert' or 'fails';
        retry is 'waiting' or 'run-fails' for a later try; systemd False
        leaves systemd-run out."""
        if update is None:
            self.file.unlink(missing_ok=True)
        else:
            self.file.write_text(update)
        for name in ('installed', 'order', 'inert', 'fails', 'waiting', 'run-fails'):
            (self.state / name).unlink(missing_ok=True)
        (self.state / 'installed').write_text(installed)
        if order is not None:
            (self.state / 'order').write_text(f'{order}\n')
        for name in (manager, retry):
            if name:
                (self.state / name).touch()
        for name, body in STUBS.items():
            stub = self.bin / name
            stub.unlink(missing_ok=True)
            if name in {'deb': ('dpkg-query', 'apt-get'), 'rpm': ('rpm', 'dnf')}[kind] or (systemd and name in SYSTEMD):
                stub.write_text(f'#!/bin/sh\nlog() {{ echo "$*" >> "{self.calls}"; }}\n{body}\n')
                stub.chmod(0o755)
        self.calls.unlink(missing_ok=True)
        real = shutil.which('rpm') if order is None else None
        result = subprocess.run(['sh', str(SCRIPT), str(self.file)], capture_output=True, text=True, timeout=30,
                                env={'PATH': str(self.bin), 'STATE': str(self.state), 'REAL_RPM': real or ''})
        made = self.calls.read_text().splitlines() if self.calls.exists() else []
        return result, made

    def installed(self):
        return (self.state / 'installed').read_text()

    def test_it_installs_the_servers_version_with_apt(self):
        result, made = self.run_update('{"version": "v3.3.0"}\n')
        self.assertEqual(0, result.returncode, result.stderr)
        # Only WatchMyMedia's list is read again, and the others are kept.
        self.assertEqual(['apt-get update -q -o Dir::Etc::SourceList=sources.list.d/watchmymedia.sources '
                          '-o Dir::Etc::SourceParts=- -o APT::Get::List-Cleanup=0',
                          APT_INSTALL + '3.3.0'], made)
        self.assertIn('Installing version 3.3.0 of the worker', result.stdout)
        self.assertIn("The worker is at its server's version, 3.3.0.", result.stdout)
        self.assertEqual('3.3.0', self.installed())

    def test_apt_follows_its_server_down_as_well_as_up(self):
        # The system's own updates may have gone past the server: apt
        # installs an older version only when allowed to.
        for installed, wanted in (('3.4.0', '3.3.0'), ('3.2.3', '3.3.0'), ('3.3.0~rc.1', '3.3.0')):
            with self.subTest(installed=installed, wanted=wanted):
                result, made = self.run_update(f'{{"version":"{wanted}"}}', installed=installed)
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertEqual(APT_INSTALL + wanted, made[-1])
                self.assertEqual(wanted, self.installed())

    def test_dnf_downgrades_to_an_older_version_and_installs_a_newer(self):
        # dnf downgrade toward a newer version succeeds and does nothing, so
        # the direction is rpm's comparison: with the real rpm where there is
        # one, else the answer it would give.
        for installed, wanted, order, verb in (('3.4.0', '3.3.0', -1, 'downgrade'), ('3.2.3', '3.3.0', 1, 'install'),
                                               ('3.3.0~rc.1', '3.3.0', 1, 'install'), ('3.3.1', '3.3.0', -1, 'downgrade'),
                                               ('10.0.0', '9.0.0', -1, 'downgrade')):
            for real in ((True, False) if shutil.which('rpm') else (False,)):
                with self.subTest(installed=installed, wanted=wanted, real_rpm=real):
                    result, made = self.run_update(f'{{"version":"v{wanted}"}}', installed=installed, kind='rpm',
                                                   order=None if real else order)
                    self.assertEqual(0, result.returncode, result.stderr)
                    self.assertEqual([f'dnf {verb} {DNF}{wanted}'], made)
                    self.assertEqual(wanted, self.installed())
        # Where rpm can't compare, dnf install, which moves either way.
        result, made = self.run_update('{"version":"3.3.0"}', installed='3.4.0', kind='rpm', order='')
        self.assertEqual([f'dnf install {DNF}3.3.0'], made)

    def test_a_version_that_does_not_install_fails_the_unit(self):
        # A release older than the repositories' last ten, or one not in
        # them yet: the package manager fails, or does nothing and succeeds.
        for kind in ('deb', 'rpm'):
            for manager in ('fails', 'inert'):
                with self.subTest(kind=kind, manager=manager):
                    result, made = self.run_update('{"version":"3.0.0"}', installed='3.3.0', kind=kind, order=-1,
                                                   manager=manager)
                    self.assertEqual(1, result.returncode)
                    self.assertIn('version 3.0.0 could not be installed, so the worker stays at 3.3.0.', result.stderr)
                    self.assertIn('last ten releases. This is tried again in an hour.', result.stderr)
                    self.assertNotIn("at its server's version", result.stdout)
                    self.assertEqual([WAITING, RETRY], made[-2:])

    def test_a_failed_update_is_tried_again_in_an_hour(self):
        # The worker writes update.json only when its server's version
        # changes, so a release not in the repository yet would otherwise
        # never be tried again. One later try at a time.
        result, made = self.run_update('{"version":"3.4.0"}', installed='3.3.0', manager='fails')
        self.assertEqual(1, result.returncode)
        self.assertEqual([WAITING, RETRY], made[-2:])
        result, made = self.run_update('{"version":"3.4.0"}', installed='3.3.0', manager='fails', retry='waiting')
        self.assertEqual(1, result.returncode)
        self.assertEqual(WAITING, made[-1])
        self.assertNotIn(RETRY, made)
        # A timer that fired a moment ago may hold its name for a moment.
        result, made = self.run_update('{"version":"3.4.0"}', installed='3.3.0', manager='fails', retry='run-fails')
        self.assertEqual(1, result.returncode)
        self.assertEqual(5, made.count(RETRY), made)
        self.assertIn('no later try could be set up', result.stderr)
        # Without systemd-run, the unit still fails, and says so.
        result, made = self.run_update('{"version":"3.4.0"}', installed='3.3.0', manager='fails', systemd=False)
        self.assertEqual(1, result.returncode)
        self.assertFalse([call for call in made if 'systemd' in call or 'systemctl' in call], made)
        self.assertIn('could not be installed', result.stderr)

    def test_a_server_on_a_pre_release_is_not_followed(self):
        # The repositories hold no pre-releases: the worker says so and
        # waits, and nothing runs that would fail.
        for kind in ('deb', 'rpm'):
            for wanted in ('v3.4.0-beta.2', '3.4.0-rc.1', '3.4.0-alpha.1'):
                with self.subTest(kind=kind, wanted=wanted):
                    result, made = self.run_update(f'{{\n  "version": "{wanted}"\n}}\n', installed='3.3.0', kind=kind,
                                                   order=1)
                    self.assertEqual(0, result.returncode, result.stderr)
                    self.assertEqual([], made)
                    self.assertIn(f"The worker's server is on {wanted}, a pre-release, which isn't out for Linux",
                                  result.stdout)
                    self.assertEqual('3.3.0', self.installed())

    def test_the_same_version_installs_nothing(self):
        # Versions compare exactly, betas included.
        for update, installed in (('{"version":"v3.3.0"}', '3.3.0'), ('{"version":"3.4.0-beta.1"}', '3.4.0~beta.1')):
            for kind in ('deb', 'rpm'):
                with self.subTest(update=update, kind=kind):
                    result, made = self.run_update(update, installed=installed, kind=kind, order=0)
                    self.assertEqual(0, result.returncode, result.stderr)
                    self.assertEqual([], made)
                    self.assertIn("at its server's version", result.stdout)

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
                    and any(word in line for word in ('apt-get update', 'apt-get install', 'dnf "$verb"'))]
        self.assertEqual(3, len(commands), commands)
        for line in commands:
            self.assertRegex(line, r'</dev/null( \|\| status=\$\?)?$', line)

    def test_only_the_unit_moves_the_worker(self):
        # The repositories hold several releases, so the system's own
        # upgrades would take the worker past its server. dnf: the package's
        # override hides the repository's versions of it, and update-worker
        # alone clears that, for WatchMyMedia's repository.
        repository = (HERE / 'watchmymedia.repo').read_text()
        override = (HERE / 'watchmymedia-worker-override.repo').read_text()
        (section,) = re.findall(r'(?m)^\[([^]]+)\]$', repository)
        self.assertEqual([f'[{section}]', 'excludepkgs=watchmymedia-worker'],
                         [line for line in override.splitlines() if line and not line.startswith('#')])
        self.assertIn(f'--setopt={section}.excludepkgs= ', SCRIPT.read_text().replace('\\\n', ' '))
        # Read before dnf config-manager's own file, so a person's setting wins.
        nfpm = (HERE / 'nfpm.yaml').read_text()
        self.assertIn('  - src: watchmymedia-worker-override.repo\n'
                      '    dst: /etc/dnf/repos.override.d/50-watchmymedia-worker.repo\n'
                      '    packager: rpm\n', nfpm)
        self.assertLess('50-watchmymedia-worker.repo', '99-config_manager.repo')
        # apt: the package pins its own version, which only a version named
        # overrides (package_test.py reads the pin in each package).
        self.assertIn('    dst: /etc/apt/preferences.d/watchmymedia-worker.pref\n    packager: deb\n', nfpm)
        self.assertIn('"$package=$version"', SCRIPT.read_text())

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
