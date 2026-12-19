"""The worker's one-command install, install-worker.sh, run against stand-ins.

downloads.watchmy.media serves the script at /worker, and people pipe it into
`sudo sh`. Here it runs the same way, piped into sh, with stand-ins for apt,
dnf, systemd, the journal and curl, and the files it writes under a folder
of its own. The smoke test (smoke-check.sh) runs it for real, against a
stand-in repository in a container of each supported release.

  python3 -I -m unittest discover -s deploy/linux -p '*_test.py'
"""
import os
import pathlib
import re
import shutil
import stat
import subprocess
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
SCRIPT = HERE / 'install-worker.sh'
BASE = 'https://downloads.example'
# A code line as the worker writes it, and one from after it joined.
ASKED = 'time=2026-12-19T10:00:00Z level=INFO msg="worker asking to join" name=nas-box code=7KQ2\n'
JOINED = 'time=2026-12-19T10:01:00Z level=INFO msg="worker joined" server=http://192.0.2.10:27587 name=nas-box\n'

# The stand-ins log each call to calls, one line each, and read how the
# machine is from the files in state/.
STUBS = {
    'id': 'echo "${STUB_UID:-0}"',
    'uname': 'case "$1" in -s) echo "${STUB_SYSTEM:-Linux}" ;; -m) echo "${STUB_MACHINE:-x86_64}" ;; esac',
    'dpkg': 'echo "${STUB_ARCH:-amd64}"',
    'dpkg-query': 'eval "package=\\${$#}"; [ -e "$STATE/installed-$package" ] && echo "install ok installed"',
    'rpm': 'eval "package=\\${$#}"; [ -e "$STATE/installed-$package" ]',
    'apt-get': '''log "apt-get $*"
# Whatever it reads would be the rest of a piped script.
cat >/dev/null
case "$*" in
  *install*) touch "$STATE/installed-watchmymedia-worker"
             [ -e "$ROOT/etc/watchmymedia/worker.env" ] || cp "$WORKER_ENV" "$ROOT/etc/watchmymedia/worker.env" ;;
esac''',
    'dnf': '''log "dnf $*"
cat >/dev/null
touch "$STATE/installed-watchmymedia-worker"
[ -e "$ROOT/etc/watchmymedia/worker.env" ] || cp "$WORKER_ENV" "$ROOT/etc/watchmymedia/worker.env"''',
    'curl': '''log "curl $*"
eval "url=\\${$#}"
case "$url" in *missing*) exit 22 ;; esac
while [ $# -gt 0 ]; do [ "$1" = -o ] && out=$2; shift; done
echo "fetched from $url" > "$out"''',
    'systemctl': '''log "systemctl $*"
case "$*" in
  *InvocationID*) echo invocation-1 ;;
  *ActiveState*) cat "$STATE/active-state" 2>/dev/null || echo active ;;
esac''',
    'journalctl': 'log "journalctl $*"; cat "$STATE/journal" 2>/dev/null || true',
    'sleep': ':',
    # As root, for another user who may: what it runs is logged too.
    'sudo': 'log "sudo $*"; exec "$@"',
}
# Real tools the script uses, linked into a folder of their own so that the
# PATH holds nothing else: no apt-get or dnf but the stand-ins.
TOOLS = ('sh', 'grep', 'awk', 'sed', 'cat', 'mktemp', 'rm', 'install', 'tail', 'head', 'touch', 'cp', 'mkdir', 'tr',
         'env', 'tee', 'true')


class InstallWorkerTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        tmp = pathlib.Path(self.tmp.name)
        self.root, self.state, self.calls = tmp / 'root', tmp / 'state', tmp / 'calls'
        for folder in ('etc/apt/sources.list.d', 'etc/yum.repos.d', 'etc/watchmymedia', 'usr/share/keyrings',
                       'run/systemd/system'):
            (self.root / folder).mkdir(parents=True)
        self.state.mkdir()
        self.bin = tmp / 'bin'
        self.bin.mkdir()
        self.stubs()
        for name in TOOLS:
            (self.bin / name).symlink_to(shutil.which(name))
        # The script with every path it writes moved under root.
        text = SCRIPT.read_text()
        for path in ('/etc/', '/usr/share/keyrings/', '/run/systemd/'):
            text = text.replace(path, f'{self.root}{path}')
        self.script = text

    def tearDown(self):
        self.tmp.cleanup()

    def stubs(self, leave_out=()):
        for name, body in STUBS.items():
            stub = self.bin / name
            if name in leave_out:
                stub.unlink(missing_ok=True)
            else:
                stub.write_text(f'#!/bin/sh\nlog() {{ echo "$*" >> "{self.calls}"; }}\n{body}\n')
                stub.chmod(0o755)

    def run_script(self, *arguments, kind='deb', journal=ASKED, shell='sh', without=(), **env):
        """Pipes the script into sh, as `curl ... | sh -s -- ARGUMENTS` does."""
        if journal is not None:
            (self.state / 'journal').write_text(journal)
        # Only the package manager of the kind of system it is, or neither.
        self.stubs(leave_out={'deb': ('dnf',), 'rpm': ('apt-get',)}.get(kind, ('apt-get', 'dnf')) + tuple(without))
        settings = {'PATH': str(self.bin), 'STATE': str(self.state), 'ROOT': str(self.root),
                    'WORKER_ENV': str(HERE / 'worker.env'), 'WMM_DOWNLOADS': BASE, 'WMM_INSTALL_WAIT': '4'}
        settings.update(env)
        if self.calls.exists():
            self.calls.unlink()
        result = subprocess.run([shell, '-s', '--', *arguments], input=self.script, capture_output=True,
                                text=True, env=settings, timeout=60)
        made = self.calls.read_text().splitlines() if self.calls.exists() else []
        return result, made

    def settings(self):
        return (self.root / 'etc/watchmymedia/worker.env').read_text()

    def test_on_debian_it_adds_the_list_installs_the_worker_and_shows_the_code(self):
        result, made = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual([f'curl -fsSL -o {made[0].split()[3]} {BASE}/apt/watchmymedia-archive-keyring.gpg',
                          f'curl -fsSL -o {made[1].split()[3]} {BASE}/apt/watchmymedia.sources'], made[:2])
        for path in ('etc/apt/sources.list.d/watchmymedia.sources', 'usr/share/keyrings/watchmymedia-archive-keyring.gpg'):
            self.assertEqual(0o644, stat.S_IMODE((self.root / path).stat().st_mode), path)
        self.assertEqual(f'fetched from {BASE}/apt/watchmymedia.sources\n',
                         (self.root / 'etc/apt/sources.list.d/watchmymedia.sources').read_text())
        self.assertIn('apt-get update', made)
        # The entry it added stays: it is the published copy of the package's own.
        self.assertIn('apt-get install -y -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold '
                      'watchmymedia-worker', made)
        self.assertIn('systemctl enable watchmymedia-worker.service', made)
        self.assertIn('systemctl start watchmymedia-worker.service', made)
        self.assertNotIn('systemctl restart watchmymedia-worker.service', made)
        # It reads only the worker's own lines since it last started.
        self.assertIn('journalctl -q --no-pager -o cat _SYSTEMD_INVOCATION_ID=invocation-1', made)
        self.assertIn("This machine asked to join. Its code is 7KQ2.", result.stdout)
        self.assertIn('Settings > Transcoding', result.stdout)
        self.assertEqual((HERE / 'worker.env').read_text(), self.settings())
        self.assertFalse([call for call in made if call.startswith('sudo ')], made)

    def test_another_user_has_sudo_do_what_needs_root(self):
        # The server's Add a worker gives `curl ... | sh`, which a person runs
        # as themselves.
        result, made = self.run_script('http://192.168.1.10:27587', STUB_UID='1000')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertIn('sudo may ask for your password', result.stdout)
        # Asked once, before anything changes.
        self.assertEqual('sudo true', made[0])
        for call in ('sudo apt-get update',
                     'sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y -o Dpkg::Options::=--force-confdef '
                     '-o Dpkg::Options::=--force-confold watchmymedia-worker',
                     'sudo systemctl enable watchmymedia-worker.service',
                     'sudo systemctl restart watchmymedia-worker.service',
                     'sudo journalctl -q --no-pager -o cat _SYSTEMD_INVOCATION_ID=invocation-1'):
            self.assertIn(call, made)
        self.assertEqual(2, len([call for call in made if call.startswith('sudo install -m 0644 ')]), made)
        # worker.env is read and written as root: only root and the worker read it.
        self.assertTrue([call for call in made if call.startswith('sudo tee ')], made)
        self.assertIn('WATCHMYMEDIA_WORKER_SERVER=http://192.168.1.10:27587', self.settings().splitlines())
        # Each command that needs root ran by sudo.
        for index, call in enumerate(made):
            if re.match(r'(apt-get|journalctl|systemctl (enable|start|restart)) ', call):
                self.assertTrue(made[index - 1].startswith('sudo ') and made[index - 1].endswith(call), (call, made))
        self.assertIn('Its code is 7KQ2.', result.stdout)

    def test_on_fedora_it_adds_the_repository_and_installs_with_dnf(self):
        result, made = self.run_script(kind='rpm')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual([f'{BASE}/rpm/watchmymedia.repo'], [call.split()[-1] for call in made if call.startswith('curl')])
        self.assertEqual(f'fetched from {BASE}/rpm/watchmymedia.repo\n',
                         (self.root / 'etc/yum.repos.d/watchmymedia.repo').read_text())
        self.assertIn('dnf install -y watchmymedia-worker', made)
        self.assertFalse([call for call in made if call.startswith('apt-get')])
        self.assertIn('Its code is 7KQ2.', result.stdout)

    def test_run_again_it_changes_nothing_and_shows_the_code_again(self):
        self.assertEqual(0, self.run_script()[0].returncode)
        entry = (self.root / 'etc/apt/sources.list.d/watchmymedia.sources').read_text()
        result, made = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertFalse([call for call in made if call.startswith(('curl', 'apt-get'))], made)
        self.assertIn('installed already', result.stdout)
        self.assertNotIn('systemctl restart watchmymedia-worker.service', made)
        self.assertIn('Its code is 7KQ2.', result.stdout)
        self.assertEqual(entry, (self.root / 'etc/apt/sources.list.d/watchmymedia.sources').read_text())

    def test_a_list_already_in_place_is_kept(self):
        # As the server's package leaves it, or a person who added it by hand.
        entry = self.root / 'etc/apt/sources.list.d/watchmymedia.sources'
        entry.write_text('Enabled: yes\n')
        (self.root / 'usr/share/keyrings/watchmymedia-archive-keyring.gpg').write_text('key\n')
        result, made = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertFalse([call for call in made if call.startswith('curl')], made)
        self.assertEqual('Enabled: yes\n', entry.read_text())

    def test_the_servers_address_goes_into_its_settings(self):
        result, made = self.run_script('http://192.168.1.10:27587/')
        self.assertEqual(0, result.returncode, result.stderr)
        lines = self.settings().splitlines()
        self.assertIn('WATCHMYMEDIA_WORKER_SERVER=http://192.168.1.10:27587', lines)
        # In place of the commented-out line, and nothing else changed.
        self.assertNotIn('# WATCHMYMEDIA_WORKER_SERVER=http://192.168.1.10:27587', lines)
        self.assertEqual(len((HERE / 'worker.env').read_text().splitlines()), len(lines))
        self.assertIn('systemctl restart watchmymedia-worker.service', made)
        # The same address again restarts nothing; another replaces it.
        result, made = self.run_script('http://192.168.1.10:27587')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertNotIn('systemctl restart watchmymedia-worker.service', made)
        result, made = self.run_script('192.168.1.11:27587')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(['WATCHMYMEDIA_WORKER_SERVER=http://192.168.1.11:27587'],
                         [line for line in self.settings().splitlines() if line.startswith('WATCHMYMEDIA_WORKER_SERVER=')])
        self.assertIn('systemctl restart watchmymedia-worker.service', made)
        # The file is written over, so it keeps its owner and mode.
        settings = self.root / 'etc/watchmymedia/worker.env'
        settings.chmod(0o640)
        self.run_script('http://[fd00::10]:27587')
        self.assertEqual(0o640, stat.S_IMODE(settings.stat().st_mode))
        self.assertIn('WATCHMYMEDIA_WORKER_SERVER=http://[fd00::10]:27587', self.settings().splitlines())

    def test_an_address_that_is_not_one_is_refused_before_anything_changes(self):
        for address in ('http://nas;reboot', 'ftp://192.168.1.10', 'http://192.168.1.10:27587/web', 'http://a b',
                        "http://x'", 'http://x|y', ''):
            with self.subTest(address=address):
                result, made = self.run_script(address)
                self.assertNotEqual(0, result.returncode)
                self.assertIn("is not a server's address", result.stderr)
                self.assertEqual([], made)

    def test_it_refuses_a_machine_it_cannot_make_a_worker(self):
        cases = (
            ({'STUB_UID': '1000', 'without': ('sudo',)}, 'run it as root'),
            ({'STUB_SYSTEM': 'Darwin', 'STUB_UID': '501'}, 'this is for Linux'),
            ({'STUB_ARCH': 'armhf'}, 'there is no worker package for armhf'),
        )
        for env, message in cases:
            with self.subTest(message=message):
                result, made = self.run_script(**env)
                self.assertNotEqual(0, result.returncode)
                self.assertIn(message, result.stderr)
                self.assertFalse([call for call in made if call.startswith(('curl', 'apt-get', 'systemctl'))], made)
        result, made = self.run_script(kind=None)
        self.assertNotEqual(0, result.returncode)
        self.assertIn('this needs apt (Debian, Ubuntu) or dnf (Fedora)', result.stderr)
        (self.root / 'run/systemd/system').rmdir()
        result, made = self.run_script()
        self.assertNotEqual(0, result.returncode)
        self.assertIn("systemd isn't running here", result.stderr)
        self.assertEqual([], made)

    def test_it_refuses_a_machine_with_the_server(self):
        # A server converts its own plays already, and the two packages conflict.
        (self.state / 'installed-watchmymedia').touch()
        for kind in ('deb', 'rpm'):
            with self.subTest(kind=kind):
                result, made = self.run_script(kind=kind)
                self.assertNotEqual(0, result.returncode)
                self.assertIn("this machine has WatchMyMedia's server", result.stderr)
                self.assertEqual([], made)

    def test_a_worker_that_has_joined_says_so(self):
        result, _ = self.run_script(journal=ASKED + JOINED)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertIn('has joined its server', result.stdout)
        self.assertNotIn('7KQ2', result.stdout)
        # A code after it joined: it was removed on the server, and asks again.
        result, _ = self.run_script(journal=ASKED + JOINED + ASKED.replace('7KQ2', 'M3XP'))
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertIn('Its code is M3XP.', result.stdout)
        # The newest code is the one that counts.
        result, _ = self.run_script(journal=ASKED + ASKED.replace('7KQ2', 'M3XP'))
        self.assertIn('Its code is M3XP.', result.stdout)
        # A plain line with the code, as the worker may also print it.
        result, _ = self.run_script(journal='Asking to join as nas-box. Code: H4WZ\n')
        self.assertIn('Its code is H4WZ.', result.stdout)

    def test_a_worker_that_stops_or_says_nothing_is_reported(self):
        (self.state / 'active-state').write_text('failed\n')
        result, made = self.run_script(journal='')
        self.assertNotEqual(0, result.returncode)
        self.assertIn('the worker stopped before it asked to join', result.stderr)
        self.assertIn('systemctl status --no-pager --lines=10 watchmymedia-worker.service', made)
        (self.state / 'active-state').write_text('activating\n')
        result, made = self.run_script(journal='level=WARN msg="worker can\'t find a server"\n')
        self.assertNotEqual(0, result.returncode)
        self.assertIn("can't find a server", result.stdout)
        self.assertIn('| sh -s -- http://SERVER:27587', result.stdout)

    def test_a_repository_that_cannot_be_fetched_stops_it(self):
        result, made = self.run_script(WMM_DOWNLOADS='https://missing.example')
        self.assertNotEqual(0, result.returncode)
        self.assertIn('could not fetch https://missing.example/apt/', result.stderr)
        self.assertFalse([call for call in made if call.startswith('apt-get')], made)

    def test_the_script_is_posix_sh_and_carries_no_key(self):
        text = SCRIPT.read_text()
        self.assertTrue(text.startswith('#!/bin/sh\n'))
        self.assertIn('\nset -eu\n', text)
        # Everything runs from the last line, once sh has read the whole script.
        self.assertTrue(text.endswith('\nmain "$@"\n'))
        code = '\n'.join(line for line in text.splitlines() if not line.lstrip().startswith('#'))
        for bashism in (r'\[\[ ', r'\bfunction ', r'\blocal ', r'\$\(<', '<<<', r'\bsource ', r'\$\{!', 'pipefail', ' == ',
                        r'echo -e', r'\$RANDOM', r'\bdeclare\b'):
            self.assertNotRegex(code, bashism)
        # Neither a key nor where the key is kept: the server makes the key
        # when the machine is approved, and the worker keeps it.
        self.assertNotIn('WATCHMYMEDIA_WORKER_KEY', text)
        self.assertNotIn('/var/lib/watchmymedia-worker', text)
        self.assertNotRegex(code, r'[A-Za-z0-9+/]{40,}')
        # Every command that could read standard input reads nothing: the
        # script itself may be what is on it.
        commands = [line for line in code.replace('\\\n', ' ').splitlines()
                    if re.search(r'\b(apt-get|dnf) (update|install)', line)]
        self.assertEqual(3, len(commands), commands)
        for line in commands:
            self.assertIn('</dev/null', line)

    @unittest.skipUnless(shutil.which('dash'), 'dash, which runs sh on Debian and Ubuntu, is not here')
    def test_dash_runs_it(self):
        result, made = self.run_script('http://192.168.1.10:27587', shell=shutil.which('dash'))
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertIn('Its code is 7KQ2.', result.stdout)
        self.assertIn('WATCHMYMEDIA_WORKER_SERVER=http://192.168.1.10:27587', self.settings().splitlines())

    def test_shellcheck_finds_nothing(self):
        if not shutil.which('shellcheck'):
            self.skipTest('shellcheck is not installed')
        result = subprocess.run(['shellcheck', '-s', 'sh', str(SCRIPT)], capture_output=True, text=True)
        self.assertEqual(0, result.returncode, result.stdout)


if __name__ == '__main__':
    unittest.main()
