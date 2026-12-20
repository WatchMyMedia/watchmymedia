"""update-worker, which keeps the worker's package at its server's version.

The worker writes update.json in its folder when its server runs another
version, and watchmymedia-worker-update.path runs update-worker as root.
Here it runs with stand-ins for apt, dnf, dpkg-query and rpm; the smoke test
(smoke-check.sh) runs the path unit for real, down a version and back.

  python3 -I -m unittest discover -s deploy/linux -p '*_test.py'
"""
import os
import pathlib
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import unittest

HERE = pathlib.Path(__file__).resolve().parent
SCRIPT = HERE / 'update-worker.sh'

# Stand-ins for the package managers. One that installs writes the version
# it was given into STATE/installed, unless STATE/inert says it does
# nothing (and succeeds) or STATE/fails says it fails. As it installs, it
# writes STATE/then into update.json, as a worker would, or with
# STATE/gone takes the file away.
INSTALLS = ('last=; for each; do last=$each; done; [ -e "$STATE/fails" ] && exit 1; [ -e "$STATE/inert" ] && exit 0; '
            'printf %s "${last#watchmymedia-worker[-=]}" > "$STATE/installed"; '
            '[ -e "$STATE/then" ] && mv "$STATE/then" "$UPDATE_JSON"; [ -e "$STATE/gone" ] && rm "$UPDATE_JSON"; exit 0')
STUBS = {
    # STATE/status is dpkg's word for the package, "installed" if none.
    'dpkg-query': ('[ -e "$STATE/installed" ] && '
                   'echo "install ok $(cat "$STATE/status" 2>/dev/null || echo installed) $(cat "$STATE/installed")"'),
    # STATE/audit: what dpkg --audit finds, an install it didn't finish.
    'dpkg': ('case "$1" in --audit) cat "$STATE/audit" 2>/dev/null; exit 0 ;; esac\n'
             'log "dpkg $*"; [ -e "$STATE/configure-fails" ] && exit 1; rm -f "$STATE/audit" "$STATE/status"'),
    'rpm': '[ -e "$STATE/installed" ] && cat "$STATE/installed"',
    # STATE/update-fails: apt's lists can't be read, or their lock is held.
    'apt-get': f'log "apt-get $*"; cat >/dev/null; [ "$1" = update ] && {{ [ ! -e "$STATE/update-fails" ]; exit; }}; {INSTALLS}',
    # dnf repo list --enabled: WatchMyMedia's repository, unless STATE/repo-off.
    # STATE/needs-more: the version needs a package WatchMyMedia's
    # repository alone doesn't have, as dnf5 says it: in English where
    # LC_ALL is C, and otherwise in German, as on a German system.
    'dnf': ('case "$*" in "repo list --enabled -q watchmymedia") [ -e "$STATE/repo-off" ] '
            '|| { [ "$LC_ALL" = C ] && printf "repo id      repo name\\n" || printf "Repo-ID      Repo-Name\\n"; '
            'printf "watchmymedia WatchMyMedia\\n"; }; exit 0 ;; esac\n'
            'log "dnf $*"; cat >/dev/null; '
            'case "$*" in *--repo=*) [ -e "$STATE/needs-more" ] && { if [ "$LC_ALL" = C ]; then '
            'echo "Failed to resolve the transaction:"; echo "Problem: conflicting requests"; '
            'echo "  - nothing provides libnew.so.1()(64bit) needed by watchmymedia-worker-3.4.0-1.x86_64 from watchmymedia"; '
            'else echo "Die Transaktion konnte nicht aufgel\u00f6st werden:"; echo "Problem: widerspr\u00fcchliche Anfragen"; '
            'echo "  - nichts stellt libnew.so.1()(64bit) bereit, ben\u00f6tigt von watchmymedia-worker-3.4.0-1.x86_64 aus watchmymedia"; '
            'fi; exit 1; } >&2 ;; esac\n'
            f'{INSTALLS}'),
    # STATE/run-fails: a timer's name systemd hasn't let go of yet.
    'systemctl': 'log "systemctl $*"',
    'systemd-run': 'log "systemd-run $*"; [ ! -e "$STATE/run-fails" ]',
    'sleep': 'log "sleep $*"',
    # The time, in seconds since 1970, from STATE/now.
    'date': 'cat "$STATE/now" 2>/dev/null || echo 1000000000',
}
TOOLS = ('sh', 'head', 'tr', 'sed', 'grep', 'printf', 'env', 'cat', 'mkdir', 'mv', 'rm')

# dd as GNU's and uutils' read a file: once, with the open's flags iflag
# names. The scripts' reads of what the worker's account writes rely on
# nofollow and nonblock, which macOS's dd doesn't have.
NOFOLLOW_DD = f'''#!{sys.executable} -I
import os, sys
operands = dict(operand.split('=', 1) for operand in sys.argv[1:])
flags = os.O_RDONLY
for flag in filter(None, operands.get('iflag', '').split(',')):
    flags |= {{'nofollow': os.O_NOFOLLOW, 'nonblock': os.O_NONBLOCK}}[flag]
try:
    descriptor = os.open(operands['if'], flags)
    size, count = int(operands.get('bs', 512)), int(operands.get('count', -1))
    while count:
        data = os.read(descriptor, size)
        if not data:
            break
        sys.stdout.buffer.write(data)
        count -= 1
except OSError as error:
    sys.exit(f'dd: {{error}}')
'''


def install_dd(folder):
    """Puts a dd in FOLDER that has iflag=nofollow,nonblock: the system's
    where it has them, else NOFOLLOW_DD."""
    system = shutil.which('dd')
    probe = subprocess.run([system, 'if=/dev/null', 'iflag=nofollow,nonblock', 'count=0', 'status=none'],
                           capture_output=True) if system else None
    if probe and probe.returncode == 0:
        (folder / 'dd').symlink_to(system)
    else:
        (folder / 'dd').write_text(NOFOLLOW_DD)
        (folder / 'dd').chmod(0o755)


def swap_before_open(folder, path, target):
    """Wraps FOLDER's dd and head so that the first of them to be given PATH
    puts a link to TARGET in its place first, as the worker's account could
    between a script's check of a file and its read."""
    for name in ('dd', 'head'):
        tool = folder / name
        if not tool.exists():
            continue
        # Under its own name: Ubuntu's coreutils is one program that refuses
        # to run as a tool by any other name.
        real = folder / 'real' / name
        real.parent.mkdir(exist_ok=True)
        tool.rename(real)
        tool.write_text(f'#!/bin/sh\ncase "$*" in *{path}*)\n'
                        f'  [ -e "{path}.swapped" ] || {{ : > "{path}.swapped"; {shutil.which("ln")} -sf "{target}" '
                        f'"{path}.link"; {shutil.which("mv")} -f "{path}.link" "{path}"; }} ;;\nesac\n'
                        f'exec "{real}" "$@"\n')
        tool.chmod(0o755)
SYSTEMD = ('systemctl', 'systemd-run', 'sleep')
STOP = 'systemctl stop watchmymedia-worker-update-retry.timer'


def retry(seconds):
    """The later try update-worker sets up, in SECONDS."""
    return (f'systemd-run --quiet --collect --unit=watchmymedia-worker-update-retry --on-active={seconds}s '
            "--timer-property=RemainAfterElapse=no --description=Try the WatchMyMedia worker's update again "
            'systemctl --no-block start watchmymedia-worker-update.service')


RETRY = retry(300)
APT_UPDATE = ('apt-get update -q -o Dir::Etc::SourceList=sources.list.d/watchmymedia.sources -o Dir::Etc::SourceParts=- '
              '-o APT::Get::List-Cleanup=0 -o DPkg::Lock::Timeout=600')
APT_INSTALL = ('apt-get install -y -q --allow-downgrades --no-remove -o DPkg::Lock::Timeout=600 '
               '-o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold watchmymedia-worker=')
DNF = '-y -q --repo=watchmymedia --setopt=watchmymedia.metadata_expire=0 --setopt=watchmymedia.excludepkgs= watchmymedia-worker-'
# The oldest version any transcoding worker moves to, which the worker
# program and the apps read too.
SHARED_FLOOR = HERE.parents[1] / 'server/internal/workers/testdata/worker-floor.txt'


class UpdateWorkerTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        tmp = pathlib.Path(self.tmp.name)
        self.state, self.calls, self.file = tmp / 'state', tmp / 'calls', tmp / 'update.json'
        # What root keeps, out of the worker's reach.
        self.kept = tmp / 'kept'
        self.state.mkdir()
        # WatchMyMedia's repository entries, as the packages carry them.
        self.entries = {'deb': tmp / 'watchmymedia.sources', 'rpm': tmp / 'watchmymedia.repo'}
        self.entries['deb'].write_text('Types: deb\nURIs: https://downloads.watchmy.media/apt\n')
        self.entries['rpm'].write_text('[watchmymedia]\nenabled=1\n')
        self.bin = tmp / 'bin'
        self.bin.mkdir()
        for name in TOOLS:
            if shutil.which(name):
                (self.bin / name).symlink_to(shutil.which(name))
        install_dd(self.bin)

    def tearDown(self):
        self.tmp.cleanup()

    def run_update(self, update, installed='3.3.0', kind='deb', manager=None, systemd=True, fresh=True, **state):
        """Runs update-worker with update.json holding update (None: no
        file). manager makes the package manager 'inert' or 'fails';
        systemd False leaves systemd-run out; fresh starts with nothing
        kept from an earlier run; state names more files for STATE."""
        if update is None:
            self.file.unlink(missing_ok=True)
        elif isinstance(update, str):
            self.file.write_text(update)
        for each in self.state.iterdir():
            each.unlink()
        (self.state / 'installed').write_text(installed)
        if manager:
            (self.state / manager).touch()
        for name, text in state.items():
            (self.state / name.replace('_', '-')).write_text(text)
        if fresh:
            shutil.rmtree(self.kept, ignore_errors=True)
        for name, body in STUBS.items():
            stub = self.bin / name
            stub.unlink(missing_ok=True)
            if (name in {'deb': ('dpkg-query', 'dpkg', 'apt-get'), 'rpm': ('rpm', 'dnf')}[kind]
                    or (systemd and name in SYSTEMD) or name == 'date'):
                stub.write_text(f'#!/bin/sh\nlog() {{ echo "$*" >> "{self.calls}"; }}\n{body}\n')
                stub.chmod(0o755)
        self.calls.unlink(missing_ok=True)
        result = subprocess.run(['sh', str(SCRIPT), str(self.file)], capture_output=True, text=True, timeout=30,
                                env={'PATH': str(self.bin), 'STATE': str(self.state), 'UPDATE_JSON': str(self.file),
                                     'WMM_UPDATE_STATE': str(self.kept), 'WMM_APT_ENTRY': str(self.entries['deb']),
                                     'WMM_DNF_ENTRY': str(self.entries['rpm'])})
        made = self.calls.read_text().splitlines() if self.calls.exists() else []
        return result, made

    def installed(self):
        return (self.state / 'installed').read_text()

    def test_it_installs_the_servers_version_with_apt(self):
        result, made = self.run_update('{"version": "v3.4.0"}\n')
        self.assertEqual(0, result.returncode, result.stderr)
        # Only WatchMyMedia's list is read again, and the others are kept.
        self.assertEqual([APT_UPDATE, APT_INSTALL + '3.4.0', STOP], made)
        self.assertIn('Installing version 3.4.0 of the worker', result.stdout)
        self.assertIn("The worker is at its server's version, 3.4.0.", result.stdout)
        self.assertEqual('3.4.0', self.installed())

    def test_apt_follows_its_server_down_as_well_as_up(self):
        # A version named installs, older or newer: apt installs an older
        # one only when allowed to.
        for installed, wanted in (('3.4.0', '3.3.0'), ('3.3.0', '3.4.0'), ('3.4.0~rc.1', '3.4.0')):
            with self.subTest(installed=installed, wanted=wanted):
                result, made = self.run_update(f'{{"version":"{wanted}"}}', installed=installed)
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertEqual(APT_INSTALL + wanted, made[-2])
                self.assertEqual(wanted, self.installed())

    def test_dnf_downgrades_to_an_older_version_and_installs_a_newer(self):
        # dnf downgrade toward a newer version succeeds and does nothing, so
        # the direction is the versions' order, which sh works out from
        # their numbers. Where rpm is here, its own comparison agrees.
        rpm = shutil.which('rpm')
        for installed, wanted, verb in (('3.4.0', '3.3.0', 'downgrade'), ('3.3.0', '3.4.0', 'install'),
                                        ('3.4.0~rc.1', '3.4.0', 'install'), ('3.3.1', '3.3.0', 'downgrade'),
                                        ('10.0.0', '9.0.0', 'downgrade'), ('3.9.0', '3.10.0', 'install'),
                                        ('3.10.0', '3.9.0', 'downgrade'), ('3.4.0+27.g9430ce5.dirty', '3.4.0', 'downgrade'),
                                        ('3.3.0+27.g9430ce5', '3.4.0', 'install'), ('', '3.4.0', 'install')):
            with self.subTest(installed=installed, wanted=wanted):
                result, made = self.run_update(f'{{"version":"v{wanted}"}}', installed=installed, kind='rpm')
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertEqual(f'dnf {verb} {DNF}{wanted}', made[0])
                self.assertEqual(wanted, self.installed())
                if rpm and installed:
                    order = subprocess.run([rpm, '--eval', f"%{{lua: print(rpm.vercmp('{installed}', '{wanted}'))}}"],
                                           capture_output=True, text=True).stdout.strip()
                    self.assertEqual('downgrade' if order == '1' else 'install', verb, order)

    def test_nothing_in_the_file_is_read_as_code(self):
        # The worker's account writes update.json; the versions' order is
        # sh's arithmetic, never rpm's Lua or anything else that runs text.
        code = '\n'.join(line for line in SCRIPT.read_text().splitlines() if not line.lstrip().startswith('#'))
        for word in ('--eval', 'lua', 'eval ', 'vercmp'):
            self.assertNotIn(word, code)

    def test_a_version_that_does_not_install_fails_the_unit(self):
        # A release older than the repositories' last ten, or one not in
        # them yet: the package manager fails, or does nothing and succeeds.
        for kind in ('deb', 'rpm'):
            for manager in ('fails', 'inert'):
                with self.subTest(kind=kind, manager=manager):
                    result, made = self.run_update('{"version":"3.3.1"}', installed='3.4.0', kind=kind, manager=manager)
                    self.assertEqual(1, result.returncode)
                    self.assertIn('version 3.3.1 could not be installed, so the worker stays at 3.4.0.', result.stderr)
                    self.assertIn('last ten releases.', result.stderr)
                    self.assertIn('This is tried again in 5 minutes.', result.stderr)
                    self.assertNotIn("at its server's version", result.stdout)
                    self.assertEqual([STOP, RETRY], made[-2:])

    def test_failed_tries_come_less_and_less_often(self):
        # The worker writes update.json only when its server's version
        # changes, so a release not in the repository yet would otherwise
        # never be tried again: after 5 minutes, then twice as long each
        # time, up to 6 hours. One later try at a time.
        waits = []
        for _ in range(9):
            result, made = self.run_update('{"version":"3.4.0"}', manager='fails', fresh=False)
            self.assertEqual(1, result.returncode)
            self.assertEqual(STOP, made[-2])
            waits.append(int(re.search(r'--on-active=(\d+)s', made[-1]).group(1)))
        self.assertEqual([300, 600, 1200, 2400, 4800, 9600, 19200, 21600, 21600], waits)
        self.assertIn('This is tried again in 6 hours.', result.stderr)
        # Another version starts again from 5 minutes, and a version that
        # installs forgets the failures.
        result, made = self.run_update('{"version":"3.4.1"}', manager='fails', fresh=False)
        self.assertEqual(RETRY, made[-1])
        result, made = self.run_update('{"version":"3.4.1"}', fresh=False)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertFalse((self.kept / 'failed').exists())

    def test_a_repository_entry_missing_or_turned_off_is_said(self):
        # A removal of the other package may have set the apt entry aside,
        # and someone may have turned the repository off: it says which, and
        # tries again later, installing nothing.
        for kind, off in (('deb', 'Enabled: no'), ('deb', '  enabled: NO  '), ('deb', 'Enabled: false'),
                          ('rpm', 'enabled=0'), ('rpm', 'enabled = false'), ('rpm', 'enabled=off')):
            with self.subTest(kind=kind, off=off):
                entry = self.entries[kind]
                kept = entry.read_text()
                entry.write_text(kept + off + '\n')
                result, made = self.run_update('{"version":"3.4.0"}', kind=kind)
                entry.write_text(kept)
                self.assertNotEqual(0, result.returncode)
                self.assertIn(f"WatchMyMedia's repository is turned off in {entry}", result.stderr)
                self.assertEqual([RETRY], [call for call in made if not call.startswith('systemctl')])
                self.assertEqual('3.3.0', self.installed())
        for kind in ('deb', 'rpm'):
            with self.subTest(kind=kind, entry='missing'):
                entry = self.entries[kind]
                kept = entry.read_text()
                entry.unlink()
                result, made = self.run_update('{"version":"3.4.0"}', kind=kind)
                entry.write_text(kept)
                self.assertNotEqual(0, result.returncode)
                self.assertIn(f"WatchMyMedia's repository entry, {entry}, is missing", result.stderr)
                self.assertIn("Add a worker again puts it back", result.stderr)
                # apt reads no list beside a person's own entry for the
                # repository, so the command puts none back there.
                hint = (f"Not where another entry in /etc/apt names the repository: the worker's updates read "
                        f"{entry} alone.")
                if kind == 'deb':
                    self.assertIn(hint, result.stderr)
                else:
                    self.assertNotIn('/etc/apt', result.stderr)
                self.assertEqual([RETRY], [call for call in made if not call.startswith('systemctl')])
        # Turned off the dnf5 way, in config-manager's own file, which the
        # entry doesn't show: --repo would turn it on for the update alone.
        result, made = self.run_update('{"version":"3.4.0"}', kind='rpm', repo_off='')
        self.assertNotEqual(0, result.returncode)
        self.assertIn("WatchMyMedia's repository is turned off for dnf", result.stderr)
        self.assertIn('dnf config-manager setopt watchmymedia.enabled=1', result.stderr)
        self.assertEqual([RETRY], [call for call in made if not call.startswith('systemctl')])
        self.assertEqual('3.3.0', self.installed())
        # A line that only mentions it, or a repository on, installs.
        self.entries['deb'].write_text(self.entries['deb'].read_text() + '# Enabled: no turns it off\n')
        result, _ = self.run_update('{"version":"3.4.0"}')
        self.assertEqual(0, result.returncode, result.stderr)

    def test_a_held_lock_or_unreadable_lists_are_tried_again_soon(self):
        # The system's own updates hold apt's lists for a while: no install
        # is tried, and the next try is in 5 minutes, not an hour.
        result, made = self.run_update('{"version":"3.4.0"}', update_fails='')
        self.assertEqual(1, result.returncode)
        self.assertEqual([APT_UPDATE, STOP, RETRY], made)
        self.assertEqual('3.3.0', self.installed())

    def test_no_later_try_without_systemd_run_still_fails_and_says_so(self):
        # A timer that fired a moment ago may hold its name for a moment.
        result, made = self.run_update('{"version":"3.4.0"}', manager='fails', run_fails='')
        self.assertEqual(1, result.returncode)
        self.assertEqual(5, made.count(RETRY), made)
        self.assertIn('no later try could be set up', result.stderr)
        result, made = self.run_update('{"version":"3.4.0"}', manager='fails', systemd=False)
        self.assertEqual(1, result.returncode)
        self.assertFalse([call for call in made if 'systemd' in call or 'systemctl' in call], made)
        self.assertIn('could not be installed', result.stderr)

    def test_an_install_dpkg_did_not_finish_is_finished_first(self):
        # A package left unpacked is not done, even at the version wanted,
        # and apt does nothing until dpkg finishes what it was doing.
        result, made = self.run_update('{"version":"3.4.0"}', installed='3.4.0', status='unpacked',
                                       audit='watchmymedia-worker   (no description available)\n')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(['dpkg --configure -a --force-confdef --force-confold', APT_UPDATE, APT_INSTALL + '3.4.0', STOP],
                         made)
        self.assertIn('dpkg was interrupted', result.stdout)
        # Where dpkg can't finish, nothing more is tried until later.
        result, made = self.run_update('{"version":"3.4.0"}', audit='x\n', configure_fails='')
        self.assertEqual(1, result.returncode)
        self.assertEqual(['dpkg --configure -a --force-confdef --force-confold', STOP, RETRY], made)

    def test_never_a_version_before_the_floor(self):
        # Before the floor no worker joins by approval: the worker's account
        # can't have root install one, however it asks.
        for kind in ('deb', 'rpm'):
            for wanted in ('3.2.3', 'v3.2.9', '2.9.1', '3.2.99-rc.1'):
                with self.subTest(kind=kind, wanted=wanted):
                    result, made = self.run_update(f'{{"version":"{wanted}"}}', installed='3.4.0', kind=kind)
                    self.assertEqual(1, result.returncode)
                    self.assertIn(f"the worker's server is on {wanted}, older than any version this machine's worker "
                                  'moves to (3.3.0 and later), so nothing is installed. Update the server.',
                                  result.stderr)
                    self.assertEqual([], made)
                    self.assertEqual('3.4.0', self.installed())

    def test_the_floor_is_the_workers_own(self):
        # The same as the worker program's, which the apps' tests read too;
        # a release may raise it, never lower it.
        floor = re.search(r'(?m)^floor=(\S+)$', SCRIPT.read_text()).group(1)
        if not SHARED_FLOOR.exists():
            self.skipTest(f'{SHARED_FLOOR.relative_to(HERE.parents[1])} is not in this checkout')
        shared = SHARED_FLOOR.read_text().strip()
        self.assertGreaterEqual(tuple(map(int, floor.split('.'))), tuple(map(int, shared.split('.'))))

    def test_a_floor_once_kept_stays_however_old_a_version_is_installed(self):
        # The floor root keeps is the highest any version had here: an older
        # release, with a lower floor of its own, doesn't lower it, and the
        # worker's account can't write it.
        self.kept.mkdir()
        (self.kept / 'floor').write_text('3.5.0\n')
        result, made = self.run_update('{"version":"3.4.0"}', installed='3.5.0', fresh=False)
        self.assertEqual(1, result.returncode)
        self.assertIn('(3.5.0 and later)', result.stderr)
        self.assertEqual([], made)
        self.assertEqual('3.5.0\n', (self.kept / 'floor').read_text())
        # One lower than the script's, or not a version, is the script's.
        for kept in ('3.2.0\n', 'garbage\n', ''):
            with self.subTest(kept=kept):
                (self.kept / 'floor').write_text(kept)
                result, made = self.run_update('{"version":"3.4.0"}', fresh=False)
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertEqual('3.3.0\n', (self.kept / 'floor').read_text())
                (self.kept / 'moved').unlink()

    def test_two_moves_are_fifteen_minutes_apart(self):
        # However often the worker's account rewrites update.json.
        result, made = self.run_update('{"version":"3.4.0"}', now='1000000000')
        self.assertEqual(0, result.returncode, result.stderr)
        result, made = self.run_update('{"version":"3.3.0"}', installed='3.4.0', now='1000000060', fresh=False)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertIn('version 3.3.0 is installed in 14 minutes.', result.stdout)
        self.assertEqual([STOP, retry(840)], made)
        self.assertEqual('3.4.0', self.installed())
        result, made = self.run_update('{"version":"3.3.0"}', installed='3.4.0', now='1000000900', fresh=False)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual('3.3.0', self.installed())
        # A clock set back doesn't hold it up for good.
        result, made = self.run_update('{"version":"3.4.0"}', now='999990000', fresh=False)
        self.assertEqual('3.4.0', self.installed())

    def test_a_version_written_while_it_runs_is_followed_too(self):
        # The path unit doesn't see a write while its service runs: the
        # file is read again at the end, and the next version waits its
        # fifteen minutes.
        result, made = self.run_update('{"version":"3.4.0"}', then='{"version":"3.4.1"}')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual('3.4.0', self.installed())
        self.assertIn('version 3.4.1 is installed in 15 minutes.', result.stdout)
        self.assertEqual([STOP, retry(900)], made[-2:])
        # Taken away meanwhile, nothing more happens.
        result, made = self.run_update('{"version":"3.4.0"}', gone='')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual([APT_UPDATE, APT_INSTALL + '3.4.0', STOP], made)

    def test_a_server_on_a_pre_release_is_not_followed(self):
        # The repositories hold no pre-releases: the worker says so and
        # waits, and nothing runs that would fail.
        for kind in ('deb', 'rpm'):
            for wanted in ('v3.4.0-beta.2', '3.4.0-rc.1', '3.4.0-alpha.1'):
                with self.subTest(kind=kind, wanted=wanted):
                    result, made = self.run_update(f'{{\n  "version": "{wanted}"\n}}\n', kind=kind)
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
                    result, made = self.run_update(update, installed=installed, kind=kind)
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
                       '{"version":""}', '{}', 'not json', '', '{"version":"3.3.0\\n3.4.0"}', '{"version":"12345.0.0"}',
                       # No number of a release's has a leading zero: 03.2.9's
                       # numbers pass the floor, and 90.0.02 is in no repository.
                       '{"version":"03.2.9"}', '{"version":"3.04.0"}', '{"version":"90.0.02"}',
                       '{"version":"3.4.0-rc.01"}', '{"version":"v03.3.0"}'):
            for kind in ('deb', 'rpm'):
                with self.subTest(update=update, kind=kind):
                    result, made = self.run_update(update, kind=kind)
                    self.assertEqual(1, result.returncode)
                    self.assertIn("names no release's version", result.stderr)
                    self.assertEqual([], made)

    def test_a_file_of_several_lines_is_read_whole(self):
        # As the worker writes JSON on one line or several, the version on
        # the line after its name; root reads the file whole.
        result, made = self.run_update('{\n  "version":\n    "3.4.0"\n}\n')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual('3.4.0', self.installed())
        # A second line can't carry anything past the check: the version is
        # one line, a release's, or nothing is installed. For dnf this was
        # once handed to rpm's Lua.
        for update in ('{"version":"3.4.0"}\n{"version":"3.4.0\'); os.execute(\'touch /tmp/x\'); print(\'"}\n',
                       '{"version":"3.4.0\n3.4.1"}\n', '{"version":"3.4.0"}\n"version":"--allow-unauthenticated"\n'):
            for kind in ('deb', 'rpm'):
                with self.subTest(update=update, kind=kind):
                    result, made = self.run_update(update, kind=kind)
                    self.assertEqual(1, result.returncode, result.stdout)
                    self.assertIn("names no release's version", result.stderr)
                    self.assertEqual([], made)

    def functions(self, call, **env):
        """Runs CALL after update-worker's definitions alone, with env."""
        text = SCRIPT.read_text()
        prelude = text[:text.index('\nif command -v apt-get')]
        return subprocess.run(['sh', '-c', f'{prelude}\n{call}', 'update-worker', str(self.file)], capture_output=True,
                              text=True, timeout=30, env={'PATH': str(self.bin), **env})

    def test_an_update_stopped_before_it_is_done_is_tried_again(self):
        # systemd stops the unit after 30 minutes, or someone stops it, and
        # sends every process in it SIGTERM. Nothing else would start it
        # again: the worker writes update.json only when its server moves.
        for kind in ('deb', 'rpm'):
            with self.subTest(kind=kind):
                manager = self.bin / ('apt-get' if kind == 'deb' else 'dnf')
                self.run_update('{"version":"3.4.0"}', kind=kind)
                body = manager.read_text()
                # The package manager hangs until it is stopped.
                manager.write_text(body.replace('cat >/dev/null;', f'cat >/dev/null; : > "$STATE/started"; '
                                                f'{shutil.which("sleep")} 60;', 1))
                # Then with nothing written where root keeps its limits, as
                # on a full disk: the later try is set up all the same.
                for full in (False, True):
                    for each in self.state.iterdir():
                        each.unlink()
                    (self.state / 'installed').write_text('3.3.0')
                    self.calls.unlink(missing_ok=True)
                    shutil.rmtree(self.kept, ignore_errors=True)
                    self.kept.unlink(missing_ok=True)
                    if full:
                        self.kept.write_text('not a folder\n')
                    update = subprocess.Popen(['sh', str(SCRIPT), str(self.file)], stdout=subprocess.PIPE,
                                              stderr=subprocess.PIPE, text=True, start_new_session=True,
                                              env={'PATH': str(self.bin), 'STATE': str(self.state),
                                                   'UPDATE_JSON': str(self.file), 'WMM_UPDATE_STATE': str(self.kept),
                                                   'WMM_APT_ENTRY': str(self.entries['deb']),
                                                   'WMM_DNF_ENTRY': str(self.entries['rpm'])})
                    try:
                        for _ in range(300):
                            if (self.state / 'started').exists() or update.poll() is not None:
                                break
                            time.sleep(0.1)
                        self.assertTrue((self.state / 'started').exists(), 'the package manager never ran')
                        os.killpg(update.pid, signal.SIGTERM)
                        _, stderr = update.communicate(timeout=30)
                    finally:
                        if update.poll() is None:
                            os.killpg(update.pid, signal.SIGKILL)
                            update.wait()
                    made = self.calls.read_text().splitlines()
                    self.assertEqual(1, update.returncode, stderr)
                    self.assertIn('the update was stopped before it was done.', stderr)
                    self.assertIn('This is tried again in 5 minutes.', stderr)
                    self.assertEqual([STOP, RETRY], made[-2:])
                    if not full:
                        # It counts as a failed try, so the next waits longer.
                        self.assertEqual('1 3.4.0\n', (self.kept / 'failed').read_text())
                    self.assertEqual('3.3.0', self.installed())
                self.kept.unlink()

    def test_what_root_keeps_is_written_whole_or_not_at_all(self):
        # A write that fails, as on a full disk, leaves what was kept:
        # follow runs where set -e doesn't stop at a failed command.
        self.kept.mkdir()
        for name in ('failed', 'floor', 'moved'):
            with self.subTest(name=name):
                (self.kept / name).write_text('3 3.4.0\n')
                result = self.functions(f'printf() {{ return 1; }}\nif keep {name} "4 3.4.0"; then exit 0; else exit 1; fi',
                                        WMM_UPDATE_STATE=str(self.kept))
                self.assertEqual(1, result.returncode, result.stderr)
                self.assertEqual('3 3.4.0\n', (self.kept / name).read_text())
                self.assertFalse((self.kept / f'{name}.new').exists())
                result = self.functions(f'keep {name} "4 3.4.0"', WMM_UPDATE_STATE=str(self.kept))
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertEqual('4 3.4.0\n', (self.kept / name).read_text())

    def test_a_releases_version_is_one_line_of_its_own_characters(self):
        # grep matches each line alone, so a second line, or a character
        # grep's pattern would never see, has to be refused before it.
        for version, ok in (('3.4.0', True), ('v3.4.0-rc.1', True), ('0.10.0', True), ('3.4.0\n3.4.1', False),
                            ('3.4.0\n', False), ('\n3.4.0', False), ('3.4.0\r', False), ('03.4.0', False),
                            ('3.4.0-rc.01', False), ('', False)):
            with self.subTest(version=version):
                result = self.functions('release "$VERSION"', VERSION=version)
                self.assertEqual(0 if ok else 1, result.returncode, result.stderr)

    def test_a_link_or_a_pipe_in_its_place_is_not_read(self):
        # The worker's account owns the folder: a link could point anywhere,
        # and a pipe would hold the unit up for good.
        target = pathlib.Path(self.tmp.name) / 'elsewhere.json'
        target.write_text('{"version":"3.4.0"}')
        self.file.symlink_to(target)
        result, made = self.run_update(False)
        self.assertEqual(1, result.returncode)
        self.assertEqual([], made)
        self.file.unlink()
        os.mkfifo(self.file)
        result, made = self.run_update(False)
        self.assertEqual(1, result.returncode)
        self.assertIn("names no release's version", result.stderr)
        # A pipe something holds open, which a read would wait on for good.
        held = os.open(self.file, os.O_RDWR)
        try:
            result, made = self.run_update(False)
        finally:
            os.close(held)
        self.assertEqual(1, result.returncode)
        self.assertIn("names no release's version", result.stderr)
        self.assertEqual([], made)

    def test_a_link_put_in_its_place_after_a_check_is_not_read(self):
        # The account can swap the file for a link at any moment: a check
        # before the read proves nothing, so the read itself refuses one.
        target = pathlib.Path(self.tmp.name) / 'elsewhere.json'
        target.write_text('{"version":"3.9.0"}')
        swap_before_open(self.bin, self.file, target)
        result, made = self.run_update('{"version":"3.4.0"}')
        self.assertTrue(self.file.is_symlink(), 'the file was never read')
        self.assertEqual(1, result.returncode, result.stderr)
        self.assertIn("names no release's version", result.stderr)
        self.assertEqual([], made)
        self.assertEqual('3.3.0', self.installed())

    def test_a_version_that_needs_more_than_the_repository_has_is_tried_with_every_repository(self):
        # --repo leaves out Fedora's own repositories, where a version that
        # needs a library the machine lacks would find it.
        result, made = self.run_update('{"version":"3.4.0"}', kind='rpm', needs_more='')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual([f'dnf install {DNF}3.4.0', f'dnf install {DNF.replace("--repo=watchmymedia ", "")}3.4.0'],
                         [call for call in made if call.startswith('dnf')])
        self.assertIn('nothing provides libnew.so.1', result.stdout)
        self.assertIn("trying again with the system's own", result.stdout)
        self.assertEqual('3.4.0', self.installed())
        # Any other failure isn't tried that way.
        result, made = self.run_update('{"version":"3.4.0"}', kind='rpm', fails='')
        self.assertEqual(1, result.returncode)
        self.assertEqual([f'dnf install {DNF}3.4.0'], [call for call in made if call.startswith('dnf')])

    def test_apt_and_dnf_read_nothing_from_its_input(self):
        code = SCRIPT.read_text().replace('\\\n', ' ')
        commands = [line for line in code.splitlines() if not line.lstrip().startswith('#')
                    and any(word in line for word in ('apt-get update', 'apt-get install', 'dnf "$verb"',
                                                      'dpkg --configure'))]
        self.assertEqual(5, len(commands), commands)
        for line in commands:
            self.assertRegex(line, r'</dev/null( 2>&1\))?( \|\| status=\$\?)?$', line)

    def test_only_the_unit_moves_the_worker(self):
        # The repositories hold several releases, so the system's own
        # upgrades would take the worker past its server. dnf: the package's
        # override hides every repository's versions of it ([*]), and
        # update-worker alone clears that, for WatchMyMedia's repository,
        # the one it reads.
        repository = (HERE / 'watchmymedia.repo').read_text()
        override = (HERE / 'watchmymedia-worker-override.repo').read_text()
        (section,) = re.findall(r'(?m)^\[([^]]+)\]$', repository)
        self.assertEqual(['[*]', 'excludepkgs=watchmymedia-worker'],
                         [line for line in override.splitlines() if line and not line.startswith('#')])
        script = SCRIPT.read_text().replace('\\\n', ' ')
        self.assertIn(f' --repo={section} ', script)
        self.assertIn(f'--setopt={section}.excludepkgs= ', script)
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
        # What root keeps is root's alone, and a held lock or a slow
        # download can't hold the unit for good.
        self.assertIn('\nStateDirectory=watchmymedia-worker-update\nStateDirectoryMode=0700\n', service)
        self.assertIn('\nTimeoutStartSec=30min\n', service)
        self.assertIn('state=${WMM_UPDATE_STATE:-/var/lib/watchmymedia-worker-update}\n', SCRIPT.read_text())
        # The folder is the one the worker's service keeps.
        worker = (HERE / 'watchmymedia-worker.service').read_text()
        self.assertIn('\nEnvironment=WATCHMYMEDIA_WORKER_DIR=/var/lib/watchmymedia-worker\n', worker)


if __name__ == '__main__':
    unittest.main()
