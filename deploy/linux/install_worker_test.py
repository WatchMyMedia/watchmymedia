"""The worker's one-command install, install-worker.sh, run against stand-ins.

downloads.watchmy.media serves the script at /worker, and people pipe it into
`sudo sh`. Here it runs the same way, piped into sh, with stand-ins for apt,
dnf, systemd, the journal and curl, which serves the repositories' real key,
and the files it writes under a folder of its own. The smoke test
(smoke-check.sh) runs it for real, against a stand-in repository in a
container of each supported release.

  python3 -I -m unittest discover -s deploy/linux -p '*_test.py'
"""
import base64
import importlib.util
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
_spec = importlib.util.spec_from_file_location('linux_build', HERE / 'build.py')
build = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(build)
ARMORED = (HERE / 'repository-key.asc').read_text()
FINGERPRINT = build.fingerprints(build.dearmor(ARMORED))[0]
SERVER_ID = '0123456789abcdef0123456789abcdef'
# A server's public key as the server's lines give it: an Ed25519 key's 32
# bytes in base64url without padding.
SERVER_KEY = base64.urlsafe_b64encode(bytes(range(200, 232))).decode().rstrip('=')
# The line with the code, as the worker writes it in slog's text form, its
# JSON form, and the line once it has joined.
ASKED = ('time=2026-12-19T10:00:00Z level=INFO msg="To let this machine convert video, approve the code 7KQ2 in '
         'Settings › Transcoding on Den (http://192.0.2.10:27587) within ten minutes." code=7KQ2 name=nas-box\n')
ASKED_JSON = ('{"time":"2026-12-19T10:00:00Z","level":"INFO","msg":"To let this machine convert video, approve the '
              'code H4WZ in Settings › Transcoding on Den within ten minutes.","code":"H4WZ","name":"nas-box"}\n')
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
             [ -e "$ROOT/etc/watchmymedia-worker/worker.env" ] || cp "$WORKER_ENV" "$ROOT/etc/watchmymedia-worker/worker.env" ;;
esac''',
    'dnf': '''log "dnf $*"
cat >/dev/null
touch "$STATE/installed-watchmymedia-worker"
[ -e "$ROOT/etc/watchmymedia-worker/worker.env" ] || cp "$WORKER_ENV" "$ROOT/etc/watchmymedia-worker/worker.env"''',
    # The repositories' key, as the downloads site serves it.
    'curl': '''log "curl $*"
eval "url=\\${$#}"
case "$url" in *missing*) exit 22 ;; esac
while [ $# -gt 0 ]; do [ "$1" = -o ] && out=$2; shift; done
case "$url" in
  */apt/watchmymedia-archive-keyring.gpg) cp "$STATE/served.gpg" "$out" ;;
  */rpm/RPM-GPG-KEY-watchmymedia) cp "$STATE/served.asc" "$out" ;;
  *) echo "nothing at $url" > "$out" ;;
esac''',
    'systemctl': '''log "systemctl $*"
case "$*" in
  *InvocationID*) echo invocation-1 ;;
  *ActiveState*) cat "$STATE/active-state" 2>/dev/null || echo active ;;
esac''',
    'journalctl': 'log "journalctl $*"; cat "$STATE/journal" 2>/dev/null || true',
    'sleep': ':',
}
# Real tools the script uses, linked into a folder of their own so that the
# PATH holds nothing else: no apt-get, dnf or sudo but the stand-ins.
TOOLS = ('sh', 'grep', 'awk', 'sed', 'cat', 'mktemp', 'rm', 'install', 'tail', 'head', 'touch', 'cp', 'mkdir', 'tr',
         'env', 'od', 'base64', 'sha1sum', 'cut')


class InstallWorkerTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        tmp = pathlib.Path(self.tmp.name)
        self.root, self.state, self.calls = tmp / 'root', tmp / 'state', tmp / 'calls'
        for folder in ('etc/apt/sources.list.d', 'etc/yum.repos.d', 'etc/watchmymedia-worker', 'usr/share/keyrings',
                       'run/systemd/system'):
            (self.root / folder).mkdir(parents=True)
        self.state.mkdir()
        self.serve(ARMORED)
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

    def serve(self, armored):
        """The key the downloads site serves, armored for dnf and binary for apt."""
        (self.state / 'served.asc').write_text(armored)
        (self.state / 'served.gpg').write_bytes(build.dearmor(armored))

    def stubs(self, leave_out=()):
        for name, body in STUBS.items():
            stub = self.bin / name
            if name in leave_out:
                stub.unlink(missing_ok=True)
            else:
                stub.write_text(f'#!/bin/sh\nlog() {{ echo "$*" >> "{self.calls}"; }}\n{body}\n')
                stub.chmod(0o755)

    def run_script(self, *arguments, kind='deb', journal=ASKED, shell='sh', without=(), **env):
        """Pipes the script into sh, as `curl ... | sudo sh -s -- ARGUMENTS` does."""
        if journal is not None:
            (self.state / 'journal').write_text(journal)
        # Only the package manager of the kind of system it is, or neither.
        self.stubs(leave_out={'deb': ('dnf',), 'rpm': ('apt-get',)}.get(kind, ('apt-get', 'dnf')) + tuple(without))
        settings = {'PATH': str(self.bin), 'STATE': str(self.state), 'ROOT': str(self.root),
                    'WORKER_ENV': str(HERE / 'worker.env'), 'WMM_DOWNLOADS': BASE, 'WMM_INSTALL_WAIT': '4'}
        settings.update(env)
        settings = {name: value for name, value in settings.items() if value is not None}
        if self.calls.exists():
            self.calls.unlink()
        result = subprocess.run([shell, '-s', '--', *arguments], input=self.script, capture_output=True,
                                text=True, env=settings, timeout=60)
        made = self.calls.read_text().splitlines() if self.calls.exists() else []
        return result, made

    def settings(self):
        return (self.root / 'etc/watchmymedia-worker/worker.env').read_text()

    def written(self, path):
        """A file the script wrote, with the paths in it put back."""
        return (self.root / path).read_text().replace(str(self.root), '')

    def test_on_debian_it_adds_the_list_installs_the_worker_and_shows_the_code(self):
        result, made = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        # Only the key is fetched: the entry is written here.
        self.assertEqual([f'curl -fsSL -o {made[0].split()[3]} {BASE}/apt/watchmymedia-archive-keyring.gpg'],
                         [call for call in made if call.startswith('curl')])
        for path in ('etc/apt/sources.list.d/watchmymedia.sources', 'usr/share/keyrings/watchmymedia-archive-keyring.gpg'):
            self.assertEqual(0o644, stat.S_IMODE((self.root / path).stat().st_mode), path)
        self.assertEqual(build.dearmor(ARMORED),
                         (self.root / 'usr/share/keyrings/watchmymedia-archive-keyring.gpg').read_bytes())
        # apt trusts the key for this repository alone, named by its fingerprint.
        entry = self.written('etc/apt/sources.list.d/watchmymedia.sources')
        self.assertIn(f'\nURIs: {BASE}/apt\n', entry)
        self.assertIn(f'\nSigned-By: /usr/share/keyrings/watchmymedia-archive-keyring.gpg {FINGERPRINT}\n', entry)
        self.assertIn('apt-get update', made)
        # The entry it added stays: it is the package's own.
        self.assertIn('apt-get install -y -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold '
                      'watchmymedia-worker', made)
        self.assertIn('systemctl enable watchmymedia-worker.service', made)
        self.assertIn('systemctl start watchmymedia-worker.service', made)
        self.assertNotIn('systemctl restart watchmymedia-worker.service', made)
        # It reads only the worker's own lines since it last started.
        self.assertIn('journalctl -q --no-pager -o cat _SYSTEMD_INVOCATION_ID=invocation-1', made)
        self.assertIn('This machine asked to join. Its code is 7KQ2.', result.stdout)
        self.assertIn('Settings > Transcoding', result.stdout)
        # Without --server, the worker finds its server itself.
        self.assertEqual((HERE / 'worker.env').read_text(), self.settings())

    def test_on_fedora_it_adds_the_repository_and_installs_with_dnf(self):
        result, made = self.run_script(kind='rpm')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual([f'{BASE}/rpm/RPM-GPG-KEY-watchmymedia'],
                         [call.split()[-1] for call in made if call.startswith('curl')])
        self.assertEqual(ARMORED, (self.root / 'etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia').read_text())
        entry = self.written('etc/yum.repos.d/watchmymedia.repo')
        self.assertIn(f'\nbaseurl={BASE}/rpm/$basearch\n', entry)
        self.assertIn('\ngpgkey=file:///etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia\n', entry)
        self.assertIn('dnf install -y watchmymedia-worker', made)
        self.assertFalse([call for call in made if call.startswith('apt-get')])
        self.assertIn('Its code is 7KQ2.', result.stdout)

    def test_the_entries_it_writes_are_the_packages_own(self):
        # So that dpkg and rpm find the file they install already there, as
        # it is, and set nothing beside it.
        result, _ = self.run_script(WMM_DOWNLOADS=None)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(build.apt_entry(build.dearmor(ARMORED)),
                         self.written('etc/apt/sources.list.d/watchmymedia.sources'))
        (self.state / 'installed-watchmymedia-worker').unlink()
        result, _ = self.run_script(kind='rpm', WMM_DOWNLOADS=None)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual((HERE / 'watchmymedia.repo').read_text(), self.written('etc/yum.repos.d/watchmymedia.repo'))
        # And the key it expects is the one the packages carry.
        self.assertIn(f'fingerprint=${{WMM_KEY_FINGERPRINT:-{FINGERPRINT}}}\n', SCRIPT.read_text())

    def test_a_key_that_is_not_the_repositorys_is_refused_before_anything_trusts_it(self):
        other = (ARMORED.splitlines()[0] + '\n\n'
                 + __import__('base64').b64encode(b'\x98\x05\x04abcd').decode() + '\n'
                 + ARMORED.splitlines()[-1] + '\n')
        for served in (other, 'not a key\n'):
            self.serve(other) if served is other else (self.state / 'served.asc').write_text(served)
            if served is not other:
                (self.state / 'served.gpg').write_text(served)
            for kind in ('deb', 'rpm'):
                with self.subTest(kind=kind, served=served[:20]):
                    result, made = self.run_script(kind=kind)
                    self.assertNotEqual(0, result.returncode)
                    self.assertIn("is not the key that signs WatchMyMedia's repository", result.stderr)
                    self.assertFalse([call for call in made if call.startswith(('apt-get', 'dnf'))], made)
                    self.assertEqual([], [path for path in self.root.rglob('*')
                                          if path.is_file() and 'watchmymedia' in path.name.lower()])
        # A test's own repository names its own key.
        self.serve(other)
        result, _ = self.run_script(WMM_KEY_FINGERPRINT=build.fingerprints(build.dearmor(other))[0])
        self.assertEqual(0, result.returncode, result.stderr)

    def test_it_runs_as_root_and_otherwise_says_how_in_one_line(self):
        # As root without sudo, as on a Debian with a root password.
        result, _ = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        result, made = self.run_script('--server', f'{SERVER_ID},192.168.1.10:27587', STUB_UID='1000')
        self.assertNotEqual(0, result.returncode)
        self.assertEqual('install-worker: run it as root, with sudo: curl -fsSL https://downloads.watchmy.media/worker '
                         f'| sudo sh -s -- --server {SERVER_ID},http://192.168.1.10:27587\n', result.stderr)
        self.assertEqual([], made)
        result, _ = self.run_script(STUB_UID='1000')
        self.assertIn('with sudo: curl -fsSL https://downloads.watchmy.media/worker | sudo sh\n', result.stderr)
        # The server's key stays in the line it gives back.
        result, _ = self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587,{SERVER_KEY}', STUB_UID='1000')
        self.assertIn(f'| sudo sh -s -- --server {SERVER_ID},http://192.168.1.10:27587,{SERVER_KEY}\n', result.stderr)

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

    def test_the_server_it_names_goes_into_the_workers_settings(self):
        # As the server's Add a worker gives it: the server's ID and address.
        result, made = self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587/')
        self.assertEqual(0, result.returncode, result.stderr)
        lines = self.settings().splitlines()
        self.assertIn(f'WATCHMYMEDIA_WORKER_SERVER={SERVER_ID},http://192.168.1.10:27587', lines)
        self.assertIn('The worker will ask the server at http://192.168.1.10:27587.', result.stdout)
        # In place of the commented-out line, and nothing else changed.
        self.assertFalse([line for line in lines if line.startswith('# WATCHMYMEDIA_WORKER_SERVER=')], lines)
        self.assertEqual(len((HERE / 'worker.env').read_text().splitlines()), len(lines))
        self.assertIn('systemctl restart watchmymedia-worker.service', made)
        # The same server again restarts nothing; another replaces it.
        result, made = self.run_script(f'--server={SERVER_ID},http://192.168.1.10:27587')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertNotIn('systemctl restart watchmymedia-worker.service', made)
        result, made = self.run_script('--server', '192.168.1.11:27587')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(['WATCHMYMEDIA_WORKER_SERVER=http://192.168.1.11:27587'],
                         [line for line in self.settings().splitlines() if line.startswith('WATCHMYMEDIA_WORKER_SERVER=')])
        self.assertIn('systemctl restart watchmymedia-worker.service', made)
        # The file is written over, so it keeps its owner and mode.
        settings = self.root / 'etc/watchmymedia-worker/worker.env'
        settings.chmod(0o640)
        self.run_script('--server', f'{SERVER_ID},http://[fd00::10]:27587')
        self.assertEqual(0o640, stat.S_IMODE(settings.stat().st_mode))
        self.assertIn(f'WATCHMYMEDIA_WORKER_SERVER={SERVER_ID},http://[fd00::10]:27587', self.settings().splitlines())

    def test_the_servers_public_key_goes_into_the_settings_with_it(self):
        # As the server's Add a worker gives it: its ID, address and public
        # key, which the worker reads from the same line.
        result, made = self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587,{SERVER_KEY}')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(43, len(SERVER_KEY))
        self.assertEqual([f'WATCHMYMEDIA_WORKER_SERVER={SERVER_ID},http://192.168.1.10:27587,{SERVER_KEY}'],
                         [line for line in self.settings().splitlines() if line.startswith('WATCHMYMEDIA_WORKER_SERVER=')])
        self.assertIn('The worker will ask the server at http://192.168.1.10:27587.\n', result.stdout)
        self.assertIn('systemctl restart watchmymedia-worker.service', made)
        # The address is written as the others are; the key as it is.
        result, made = self.run_script(f'--server={SERVER_ID},192.168.1.10:27587/,{SERVER_KEY}')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertNotIn('systemctl restart watchmymedia-worker.service', made)
        # A line without the key, from a server that gives none, replaces it.
        result, made = self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual([f'WATCHMYMEDIA_WORKER_SERVER={SERVER_ID},http://192.168.1.10:27587'],
                         [line for line in self.settings().splitlines() if line.startswith('WATCHMYMEDIA_WORKER_SERVER=')])
        self.assertIn('systemctl restart watchmymedia-worker.service', made)

    def test_a_key_that_is_not_a_servers_public_key_is_refused(self):
        for key in ('', SERVER_KEY[:42], SERVER_KEY + 'A', SERVER_KEY[:42] + '/', SERVER_KEY[:42] + '.',
                    SERVER_KEY + ',' + SERVER_KEY, 'x' * 43 + ',', SERVER_KEY[:42] + '=', SERVER_KEY[:42] + '+',
                    SERVER_KEY[:42] + ' ', SERVER_KEY + '\nWATCHMYMEDIA_WORKER_KEY=x'):
            with self.subTest(key=key):
                result, made = self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587,{key}')
                self.assertNotEqual(0, result.returncode)
                self.assertRegex(result.stderr, r"(does not end in a server's public key|is not a server's address)")
                self.assertEqual([], made)
                self.assertFalse((self.root / 'etc/watchmymedia-worker/worker.env').exists())
        # A key needs the ID before it: two values are an ID and an address.
        result, made = self.run_script('--server', f'http://192.168.1.10:27587,{SERVER_KEY}')
        self.assertNotEqual(0, result.returncode)
        self.assertEqual([], made)

    def test_a_server_that_is_not_one_is_refused_before_anything_changes(self):
        for value in ('http://nas;reboot', 'ftp://192.168.1.10', 'http://192.168.1.10:27587/web', 'http://a b',
                      "http://x'", 'http://x|y', '', 'http://a\nWATCHMYMEDIA_WORKER_KEY=x', ',http://192.168.1.10',
                      'not an id,http://192.168.1.10', 'x' * 65 + ',http://192.168.1.10',
                      f'{SERVER_ID},http://192.168.1.10,http://192.168.1.11', f'{SERVER_ID},',
                      f',http://192.168.1.10,{SERVER_KEY}', f'{SERVER_ID},,{SERVER_KEY}', f'{SERVER_ID},ftp://x,{SERVER_KEY}'):
            with self.subTest(value=value):
                result, made = self.run_script('--server', value)
                self.assertNotEqual(0, result.returncode)
                self.assertRegex(result.stderr, r"(is not a server's (address|ID and address)|does not end in a server's public key)")
                self.assertEqual([], made)
        # Anything else is not an option it takes.
        for arguments in (('http://192.168.1.10:27587',), ('--server',), ('--key', 'x')):
            with self.subTest(arguments=arguments):
                result, made = self.run_script(*arguments)
                self.assertEqual(2, result.returncode)
                self.assertIn('usage:', result.stderr)
                self.assertEqual([], made)

    def test_it_refuses_a_machine_it_cannot_make_a_worker(self):
        cases = (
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
        # A server converts its own plays already, and the two packages
        # conflict: apt would remove the server to make way.
        (self.state / 'installed-watchmymedia').touch()
        for kind in ('deb', 'rpm'):
            with self.subTest(kind=kind):
                result, made = self.run_script(kind=kind)
                self.assertNotEqual(0, result.returncode)
                self.assertIn("this machine has WatchMyMedia's server", result.stderr)
                self.assertEqual([], made)

    def test_it_reads_the_line_with_the_code_and_the_one_that_says_it_joined(self):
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
        # The worker's log in JSON.
        result, _ = self.run_script(journal=ASKED_JSON)
        self.assertIn('Its code is H4WZ.', result.stdout)
        result, _ = self.run_script(journal=ASKED_JSON + '{"level":"INFO","msg":"worker joined","name":"nas-box"}\n')
        self.assertIn('has joined its server', result.stdout)
        # Only the code= field counts, not a code in the words of a message
        # or inside another field.
        result, _ = self.run_script(journal='level=INFO msg="approve the code 7KQ2" name="the code=7KQ2"\n')
        self.assertNotEqual(0, result.returncode)
        self.assertNotIn('Its code is', result.stdout)

    def test_a_worker_that_stops_or_says_nothing_is_reported(self):
        (self.state / 'active-state').write_text('failed\n')
        result, made = self.run_script(journal='')
        self.assertNotEqual(0, result.returncode)
        self.assertIn('the worker stopped before it asked to join', result.stderr)
        self.assertIn('systemctl status --no-pager --lines=10 watchmymedia-worker.service', made)
        # Still trying when the wait is over: it says how to see the code later.
        (self.state / 'active-state').write_text('activating\n')
        result, made = self.run_script(journal='level=WARN msg="worker can\'t find a server"\n')
        self.assertNotEqual(0, result.returncode)
        self.assertIn("can't find a server", result.stdout)
        self.assertIn('To see its code when it asks: journalctl -u watchmymedia-worker -f', result.stdout)
        self.assertIn('Add a worker gives, which names the server', result.stdout)
        result, made = self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587', journal='')
        self.assertNotEqual(0, result.returncode)
        self.assertNotIn('Add a worker gives', result.stdout)

    def test_it_waits_ten_minutes_for_the_code(self):
        self.assertIn('\n  limit=${WMM_INSTALL_WAIT:-600}\n', SCRIPT.read_text())

    def test_a_key_that_cannot_be_fetched_stops_it(self):
        result, made = self.run_script(WMM_DOWNLOADS='https://missing.example')
        self.assertNotEqual(0, result.returncode)
        self.assertIn('could not fetch https://missing.example/apt/', result.stderr)
        self.assertFalse([call for call in made if call.startswith('apt-get')], made)
        self.assertFalse((self.root / 'etc/apt/sources.list.d/watchmymedia.sources').exists())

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
        # It runs nothing by sudo: it is run as root, and names sudo only to
        # say so.
        self.assertEqual({'sudo sh', 'sudo:'}, set(re.findall(r'\bsudo(?::| \w+)', code)))
        # No key and no secret: the worker makes its own key. The key that
        # signs the repository is named by its public fingerprint alone.
        self.assertNotIn('WATCHMYMEDIA_WORKER_KEY', text)
        self.assertNotIn('/var/lib/watchmymedia-worker', text)
        self.assertNotRegex(code.replace(FINGERPRINT, ''), r'[A-Za-z0-9+/]{40,}')
        # Every command that could read standard input reads nothing: the
        # script itself may be what is on it.
        commands = [line for line in code.replace('\\\n', ' ').splitlines()
                    if re.search(r'\b(apt-get|dnf) (update|install)', line)]
        self.assertEqual(3, len(commands), commands)
        for line in commands:
            self.assertIn('</dev/null', line)

    @unittest.skipUnless(shutil.which('dash'), 'dash, which runs sh on Debian and Ubuntu, is not here')
    def test_dash_runs_it(self):
        for kind in ('deb', 'rpm'):
            with self.subTest(kind=kind):
                result, made = self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587', kind=kind,
                                               shell=shutil.which('dash'))
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertIn('Its code is 7KQ2.', result.stdout)
                self.assertIn(f'WATCHMYMEDIA_WORKER_SERVER={SERVER_ID},http://192.168.1.10:27587',
                              self.settings().splitlines())

    def test_shellcheck_finds_nothing(self):
        if not shutil.which('shellcheck'):
            self.skipTest('shellcheck is not installed')
        for script in (SCRIPT, HERE / 'update-worker.sh'):
            result = subprocess.run(['shellcheck', '-s', 'sh', str(script)], capture_output=True, text=True)
            self.assertEqual(0, result.returncode, result.stdout)


if __name__ == '__main__':
    unittest.main()
