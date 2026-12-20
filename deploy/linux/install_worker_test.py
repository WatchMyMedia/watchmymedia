"""The worker's one-command install, install-worker.sh, run against stand-ins.

downloads.watchmy.media serves the script at /worker, and people pipe it into
`sudo sh`. Here it runs the same way, piped into sh, with stand-ins for apt,
dnf, systemd, the journal and curl, which serves the repositories' real key
and the worker's status on its control address, and the files it writes
under a folder of its own. The smoke test
(smoke-check.sh) runs it for real, against a stand-in repository in a
container of each supported release.

  python3 -I -m unittest discover -s deploy/linux -p '*_test.py'
"""
import base64
import importlib.util
import json
import os
import pathlib
import re
import shutil
import stat
import subprocess
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
# control.json as a pipe something holds open, which a read would wait on.
PIPE = object()
SCRIPT = HERE / 'install-worker.sh'
BASE = 'https://downloads.example'
_spec = importlib.util.spec_from_file_location('linux_build', HERE / 'build.py')
build = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(build)
# The dd that reads as Linux's does, and the swap of a file for a link.
_spec = importlib.util.spec_from_file_location('linux_update_worker_test', HERE / 'update_worker_test.py')
update_worker_test = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(update_worker_test)
ARMORED = (HERE / 'repository-key.asc').read_text()
FINGERPRINT = build.fingerprints(build.dearmor(ARMORED))[0]
SERVER_ID = '0123456789abcdef0123456789abcdef'
# A server's public key as the server's lines give it: an Ed25519 key's 32
# bytes in base64url without padding.
SERVER_KEY = base64.urlsafe_b64encode(bytes(range(200, 232))).decode().rstrip('=')
# Where the worker's control address is, as the worker writes it in its
# folder, and the token it takes.
TOKEN = '5f' * 32
CONTROL = json.dumps({'address': 'http://127.0.0.1:41234', 'token': TOKEN})


def status(state='waiting', code='7KQ2', name='nas-box', server='Den', address='http://192.0.2.10:27587', **more):
    """The worker's status, as GET /api/control/status gives it."""
    st = {'rev': 4, 'state': state, 'server': {'id': 's1', 'name': server, 'address': address, 'version': '3.3.1'},
          'plays': 0, 'maxPlays': 0, 'measuredPlays': 3, 'paused': False, 'name': name}
    if code:
        st['code'] = code
    if 'update' in more:
        st['update'] = {'version': more.pop('update')}
    st.update(more)
    return json.dumps(st, separators=(',', ':'))


WAITING = status()
JOINED = status('joined', code=None)
# What anyone answering at the server's address can have the worker log.
FORGED = ('time=2026-12-19T10:00:00Z level=WARN msg="worker can\'t reach the server" err="500 x code=EVLL y"\n'
          'time=2026-12-19T10:00:01Z level=INFO msg="worker joined" server=http://192.0.2.10:27587 name=x\n'
          '{"level":"INFO","msg":"worker joined","code":"EVLL"}\n')

# The stand-ins log each call to calls, one line each, and read how the
# machine is from the files in state/.
STUBS = {
    'id': 'echo "${STUB_UID:-0}"',
    'uname': 'case "$1" in -s) echo "${STUB_SYSTEM:-Linux}" ;; -m) echo "${STUB_MACHINE:-x86_64}" ;; esac',
    'dpkg': 'echo "${STUB_ARCH:-amd64}"',
    # STATE/status-PACKAGE: dpkg's status for a package it has unpacked.
    'dpkg-query': ('eval "package=\\${$#}"; [ -e "$STATE/status-$package" ] && exec cat "$STATE/status-$package"; '
                   '[ -e "$STATE/installed-$package" ] && echo "install ok installed"'),
    'rpm': 'eval "package=\\${$#}"; [ -e "$STATE/installed-$package" ]',
    'apt-get': '''log "apt-get $*"
# Whatever it reads would be the rest of a piped script.
cat >/dev/null
case "$*" in
  *install*) [ -e "$STATE/install-fails" ] && exit 100
             touch "$STATE/installed-watchmymedia-worker"
             [ -e "$ROOT/etc/watchmymedia-worker/worker.env" ] || cp "$WORKER_ENV" "$ROOT/etc/watchmymedia-worker/worker.env" ;;
esac''',
    # STATE/scriptlet-fails: dnf fails once rpm has the package, as when
    # one of its scriptlets fails.
    'dnf': '''log "dnf $*"
cat >/dev/null
[ -e "$STATE/install-fails" ] && exit 1
touch "$STATE/installed-watchmymedia-worker"
[ -e "$ROOT/etc/watchmymedia-worker/worker.env" ] || cp "$WORKER_ENV" "$ROOT/etc/watchmymedia-worker/worker.env"
[ ! -e "$STATE/scriptlet-fails" ]''',
    # The repositories' key, as the downloads site serves it.
    'curl': '''log "curl $*"
eval "url=\\${$#}"
case "$url" in *missing*) exit 22 ;; esac
# The worker's status: STATE/statuses, one a line, the last one for good.
case "$url" in http://127.0.0.1:41234/api/control/status) [ -e "$STATE/statuses" ] && next statuses; exit ;; esac
while [ $# -gt 0 ]; do [ "$1" = -o ] && out=$2; shift; done
case "$url" in
  */apt/watchmymedia-archive-keyring.gpg) cp "$STATE/served.gpg" "$out" ;;
  */rpm/RPM-GPG-KEY-watchmymedia) cp "$STATE/served.asc" "$out" ;;
  *) echo "nothing at $url" > "$out" ;;
esac''',
    # curl's stand-in again, for a machine with wget alone: -O and the
    # address, as wget takes them.
    'wget': '''log "wget $*"
eval "url=\\${$#}"
case "$url" in http://127.0.0.1:41234/api/control/status) [ -e "$STATE/statuses" ] && next statuses; exit ;; esac
while [ $# -gt 0 ]; do [ "$1" = -O ] && out=$2; shift; done
case "$url" in
  */apt/watchmymedia-archive-keyring.gpg) cp "$STATE/served.gpg" "$out" ;;
  */rpm/RPM-GPG-KEY-watchmymedia) cp "$STATE/served.asc" "$out" ;;
  *) echo "nothing at $url" > "$out" ;;
esac''',
    # The update service's states one call at a time, from STATE/updating.
    'systemctl': '''log "systemctl $*"
case "$*" in
  *"ActiveState --value watchmymedia-worker-update.service") next updating 2>/dev/null || echo inactive ;;
  *ActiveState*) cat "$STATE/active-state" 2>/dev/null || echo active ;;
  "is-active --quiet watchmymedia-worker-update-retry.timer") [ -e "$STATE/retry-waiting" ] ;;
esac''',
    'journalctl': 'log "journalctl $*"; cat "$STATE/journal" 2>/dev/null || true',
    'sleep': ':',
}
# next NAME: the first line of STATE/NAME, which goes once another follows.
NEXT = '''next() {
  [ -e "$STATE/$1" ] || return 1
  head -n 1 "$STATE/$1"
  if [ "$(wc -l < "$STATE/$1")" -gt 1 ]; then tail -n +2 "$STATE/$1" > "$STATE/$1.next"; mv "$STATE/$1.next" "$STATE/$1"; fi
}'''
# Real tools the script uses, linked into a folder of their own so that the
# PATH holds nothing else: no apt-get, dnf or sudo but the stand-ins.
TOOLS = ('sh', 'grep', 'awk', 'sed', 'cat', 'mktemp', 'rm', 'install', 'tail', 'head', 'touch', 'cp', 'mkdir', 'tr',
         'env', 'od', 'base64', 'sha1sum', 'cut', 'wc', 'mv')


class InstallWorkerTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        tmp = pathlib.Path(self.tmp.name)
        self.root, self.state, self.calls = tmp / 'root', tmp / 'state', tmp / 'calls'
        for folder in ('etc/apt/sources.list.d', 'etc/yum.repos.d', 'etc/watchmymedia-worker', 'usr/share/keyrings',
                       'run/systemd/system', 'var/lib/watchmymedia-worker', 'usr/lib/watchmymedia'):
            (self.root / folder).mkdir(parents=True)
        self.state.mkdir()
        self.serve(ARMORED)
        self.bin = tmp / 'bin'
        self.bin.mkdir()
        self.stubs()
        for name in TOOLS:
            (self.bin / name).symlink_to(shutil.which(name))
        update_worker_test.install_dd(self.bin)
        # The script with every path it writes moved under root.
        text = SCRIPT.read_text()
        for path in ('/etc/', '/usr/share/keyrings/', '/run/systemd/', '/var/lib/watchmymedia-worker',
                     '/usr/lib/watchmymedia/', '/usr/lib/os-release'):
            text = text.replace(path, f'{self.root}{path}')
        self.script = text
        # The package's leave-worker, which logs the server worker.env
        # names as it runs.
        leave = self.root / 'usr/lib/watchmymedia/leave-worker'
        leave.write_text('#!/bin/sh\necho "leave-worker $(grep ^WATCHMYMEDIA_WORKER_SERVER= '
                         f'{self.root}/etc/watchmymedia-worker/worker.env)" >> "{self.calls}"\necho "This machine left Den."\n')
        leave.chmod(0o755)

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
                stub.write_text(f'#!/bin/sh\nlog() {{ echo "$*" >> "{self.calls}"; }}\n{NEXT}\n{body}\n')
                stub.chmod(0o755)

    def run_script(self, *arguments, kind='deb', status=WAITING, updating=(), control=CONTROL, journal=FORGED,
                   release=None, shell='sh', without=(), **env):
        """Pipes the script into sh, as `curl ... | sudo sh -s -- ARGUMENTS`
        does. status is the worker's status, or a list of them one request
        at a time, None for none; updating the update service's states;
        control what control.json holds, None for no file, a path for a
        link to that, PIPE for a pipe held open."""
        (self.state / 'journal').write_text(journal)
        # The release, as os-release names it: Fedora's for dnf, else Debian's.
        if release is None:
            release = 'NAME="Fedora Linux"\nID=fedora\nVERSION_ID=44\n' if kind == 'rpm' else \
                'PRETTY_NAME="Debian GNU/Linux 13 (trixie)"\nID=debian\nVERSION_ID="13"\n'
        if release is False:
            (self.root / 'etc/os-release').unlink(missing_ok=True)
        else:
            (self.root / 'etc/os-release').write_text(release)
        for name, lines in (('statuses', [status] if isinstance(status, str) else status), ('updating', updating)):
            if lines:
                (self.state / name).write_text(''.join(line + '\n' for line in lines))
            else:
                (self.state / name).unlink(missing_ok=True)
        (self.root / 'var/lib/watchmymedia-worker/control.json').unlink(missing_ok=True)
        held = None
        if control is PIPE:
            os.mkfifo(self.root / 'var/lib/watchmymedia-worker/control.json')
            held = os.open(self.root / 'var/lib/watchmymedia-worker/control.json', os.O_RDWR)
        elif isinstance(control, pathlib.Path):
            (self.root / 'var/lib/watchmymedia-worker/control.json').symlink_to(control)
        elif control is not None:
            (self.root / 'var/lib/watchmymedia-worker/control.json').write_text(control + '\n')
        # Only the package manager of the kind of system it is, or neither.
        self.stubs(leave_out={'deb': ('dnf',), 'rpm': ('apt-get',)}.get(kind, ('apt-get', 'dnf')) + tuple(without))
        settings = {'PATH': str(self.bin), 'STATE': str(self.state), 'ROOT': str(self.root),
                    'WORKER_ENV': str(HERE / 'worker.env'), 'WMM_DOWNLOADS': BASE, 'WMM_INSTALL_WAIT': '4'}
        settings.update(env)
        settings = {name: value for name, value in settings.items() if value is not None}
        if self.calls.exists():
            self.calls.unlink()
        try:
            result = subprocess.run([shell, '-s', '--', *arguments], input=self.script, capture_output=True,
                                    text=True, env=settings, timeout=60)
        finally:
            if held is not None:
                os.close(held)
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
        self.assertEqual([f'curl --proto =https -fsSL -o {made[0].split()[5]} {BASE}/apt/watchmymedia-archive-keyring.gpg'],
                         [call for call in made if call.startswith('curl') and 'api/control' not in call])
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
        # Removing nothing to make way.
        self.assertIn('apt-get install -y --no-remove -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold '
                      'watchmymedia-worker', made)
        self.assertIn('systemctl enable watchmymedia-worker.service', made)
        self.assertIn('systemctl start watchmymedia-worker.service', made)
        self.assertNotIn('systemctl restart watchmymedia-worker.service', made)
        # It asks the worker, with its token, which no other user sees: never
        # by a proxy, and nothing from its log.
        asked = [call for call in made if 'api/control' in call]
        self.assertTrue(asked)
        for call in asked:
            self.assertRegex(call, r"^curl -fsS --noproxy \* --proto =http -m 5 --max-filesize 65536 -H @/\S+/header "
                                   r"http://127\.0\.0\.1:41234/api/control/status$")
        self.assertFalse([call for call in made if TOKEN in call or call.startswith('journalctl')], made)
        self.assertIn('\nFound Den at http://192.0.2.10:27587.\n'
                      'Asking to join as nas-box. Code: 7KQ2\n'
                      'Approve it on Den, in Settings > Transcoding.\n', result.stdout)
        # Without --server, the worker finds its server itself.
        self.assertEqual((HERE / 'worker.env').read_text(), self.settings())

    def test_on_fedora_it_adds_the_repository_and_installs_with_dnf(self):
        result, made = self.run_script(kind='rpm')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual([f'{BASE}/rpm/RPM-GPG-KEY-watchmymedia'],
                         [call.split()[-1] for call in made if call.startswith('curl') and 'api/control' not in call])
        self.assertEqual(ARMORED, (self.root / 'etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia').read_text())
        entry = self.written('etc/yum.repos.d/watchmymedia.repo')
        self.assertIn(f'\nbaseurl={BASE}/rpm/$basearch\n', entry)
        self.assertIn('\ngpgkey=file:///etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia\n', entry)
        self.assertIn('dnf install -y watchmymedia-worker', made)
        self.assertFalse([call for call in made if call.startswith('apt-get')])
        self.assertIn('Code: 7KQ2\n', result.stdout)

    def test_an_install_that_fails_takes_away_the_repository_it_added(self):
        # apt and dnf would otherwise go on reading a repository, and
        # trusting its key, for a package that isn't there.
        (self.state / 'install-fails').touch()
        for kind, entry, key in (('deb', 'etc/apt/sources.list.d/watchmymedia.sources',
                                  'usr/share/keyrings/watchmymedia-archive-keyring.gpg'),
                                 ('rpm', 'etc/yum.repos.d/watchmymedia.repo', 'etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia')):
            with self.subTest(kind=kind):
                result, made = self.run_script(kind=kind)
                self.assertNotEqual(0, result.returncode)
                self.assertIn('watchmymedia-worker did not install', result.stderr)
                self.assertFalse((self.root / entry).exists())
                self.assertFalse((self.root / key).exists())
                self.assertIn(f'Took away what this added for the install: {self.root}/{key} {self.root}/{entry}\n',
                              result.stdout)
                # What was there before this run stays: a person's, or the
                # package's from before.
                (self.root / entry).write_text('a person\'s\n')
                (self.root / key).write_text('a key\n')
                result, _ = self.run_script(kind=kind)
                self.assertNotEqual(0, result.returncode)
                self.assertEqual('a person\'s\n', (self.root / entry).read_text())
                self.assertEqual('a key\n', (self.root / key).read_text())
                self.assertNotIn('Took away', result.stdout)
                (self.root / entry).unlink()
                (self.root / key).unlink()
        # Once dpkg has unpacked the package, they are its own files.
        (self.state / 'status-watchmymedia-worker').write_text('install ok half-configured')
        result, _ = self.run_script()
        self.assertNotEqual(0, result.returncode)
        self.assertTrue((self.root / 'etc/apt/sources.list.d/watchmymedia.sources').exists())
        self.assertNotIn('Took away', result.stdout)

    def test_a_failed_dnf_install_keeps_the_repository_once_rpm_has_the_package(self):
        # As when one of the package's scriptlets fails: the entry and key
        # are the package's own files then, which rpm removes with it.
        (self.state / 'scriptlet-fails').touch()
        result, _ = self.run_script(kind='rpm')
        self.assertNotEqual(0, result.returncode)
        self.assertIn('watchmymedia-worker did not install', result.stderr)
        self.assertTrue((self.root / 'etc/yum.repos.d/watchmymedia.repo').exists())
        self.assertTrue((self.root / 'etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia').exists())
        self.assertNotIn('Took away', result.stdout)

    def test_with_wget_alone_it_fetches_the_key_over_https_alone(self):
        # wget2, Fedora's wget, then follows no redirect away from HTTPS.
        for kind in ('deb', 'rpm'):
            with self.subTest(kind=kind):
                result, made = self.run_script(kind=kind, without=('curl',))
                self.assertEqual(0, result.returncode, result.stderr)
                fetched = [call for call in made if call.startswith('wget') and BASE in call]
                self.assertEqual(1, len(fetched), made)
                self.assertIn('wget -q --https-only -O ', fetched[0])
                self.assertIn('Code: 7KQ2\n', result.stdout)
                for path in ('usr/share/keyrings/watchmymedia-archive-keyring.gpg', 'etc/apt/sources.list.d/watchmymedia.sources',
                             'etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia', 'etc/yum.repos.d/watchmymedia.repo'):
                    (self.root / path).unlink(missing_ok=True)
                (self.state / 'installed-watchmymedia-worker').unlink()
        # A test's own site over http: not refused, as curl's --proto allows it.
        result, made = self.run_script(without=('curl',), WMM_DOWNLOADS='http://127.0.0.1:27599')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertIn('wget -q -O ', [call for call in made if call.startswith('wget') and '27599' in call][0])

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

    def test_only_the_key_it_checked_is_installed(self):
        # Another key after the repository's in what the site serves is
        # never trusted with it: apt gets the first key alone, dnf the first
        # block alone.
        other = b'\x98\x05\x04abcd'
        other_armored = (ARMORED.splitlines()[0] + '\n\n' + base64.b64encode(other).decode() + '\n'
                         + ARMORED.splitlines()[-1] + '\n')
        (self.state / 'served.gpg').write_bytes(build.dearmor(ARMORED) + other)
        result, _ = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(build.dearmor(ARMORED),
                         (self.root / 'usr/share/keyrings/watchmymedia-archive-keyring.gpg').read_bytes())
        (self.state / 'installed-watchmymedia-worker').unlink()
        (self.state / 'served.asc').write_text(ARMORED + other_armored)
        result, _ = self.run_script(kind='rpm')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(ARMORED, (self.root / 'etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia').read_text())
        # One block holding the key and another is refused: rpm would
        # import both.
        (self.state / 'installed-watchmymedia-worker').unlink()
        (self.root / 'etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia').unlink()
        both = build.dearmor(ARMORED) + other
        (self.state / 'served.asc').write_text(ARMORED.splitlines()[0] + '\n\n' + base64.b64encode(both).decode() + '\n'
                                               + ARMORED.splitlines()[-1] + '\n')
        result, made = self.run_script(kind='rpm')
        self.assertNotEqual(0, result.returncode)
        self.assertIn("is not the key that signs WatchMyMedia's repository", result.stderr)
        self.assertFalse((self.root / 'etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia').exists())
        self.assertFalse([call for call in made if call.startswith('dnf')], made)
        # A packet cut short is no key.
        (self.state / 'served.gpg').write_bytes(build.dearmor(ARMORED)[:-3])
        (self.root / 'usr/share/keyrings/watchmymedia-archive-keyring.gpg').unlink()
        result, made = self.run_script()
        self.assertNotEqual(0, result.returncode)
        self.assertFalse([call for call in made if call.startswith('apt-get')], made)

    def test_it_runs_as_root_and_otherwise_says_how_in_one_line(self):
        # As root without sudo, as on a Debian with a root password.
        result, _ = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        result, made = self.run_script('--server', f'{SERVER_ID},192.168.1.10:27587', STUB_UID='1000')
        self.assertNotEqual(0, result.returncode)
        self.assertEqual("install-worker: run it as root, with sudo: curl --proto '=https' -fsSL https://downloads.watchmy.media/worker "
                         f'| sudo sh -s -- --server {SERVER_ID},http://192.168.1.10:27587\n', result.stderr)
        self.assertEqual([], made)
        result, _ = self.run_script(STUB_UID='1000')
        self.assertIn("with sudo: curl --proto '=https' -fsSL https://downloads.watchmy.media/worker | sudo sh\n", result.stderr)
        # The server's key stays in the line it gives back.
        result, _ = self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587,{SERVER_KEY}', STUB_UID='1000')
        self.assertIn(f'| sudo sh -s -- --server {SERVER_ID},http://192.168.1.10:27587,{SERVER_KEY}\n', result.stderr)

    def test_run_again_it_changes_nothing_and_shows_the_code_again(self):
        self.assertEqual(0, self.run_script()[0].returncode)
        entry = (self.root / 'etc/apt/sources.list.d/watchmymedia.sources').read_text()
        result, made = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertFalse([call for call in made if call.startswith(('curl', 'apt-get')) and 'api/control' not in call], made)
        self.assertIn('installed already', result.stdout)
        self.assertNotIn('systemctl restart watchmymedia-worker.service', made)
        self.assertIn('Code: 7KQ2\n', result.stdout)
        self.assertEqual(entry, (self.root / 'etc/apt/sources.list.d/watchmymedia.sources').read_text())

    def test_run_again_it_puts_back_a_missing_entry_or_key(self):
        # The worker's updates read the repository's entry alone, and its
        # removal or a person may have taken it or the key away since; the
        # update unit tells them to run this again.
        for kind, entry, key in (('deb', 'etc/apt/sources.list.d/watchmymedia.sources',
                                  'usr/share/keyrings/watchmymedia-archive-keyring.gpg'),
                                 ('rpm', 'etc/yum.repos.d/watchmymedia.repo', 'etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia')):
            with self.subTest(kind=kind):
                self.assertEqual(0, self.run_script(kind=kind)[0].returncode)
                written, trusted = (self.root / entry).read_text(), (self.root / key).read_bytes()
                for gone in (entry, key):
                    (self.root / gone).unlink()
                    result, made = self.run_script(kind=kind)
                    self.assertEqual(0, result.returncode, result.stderr)
                    self.assertIn('installed already', result.stdout)
                    self.assertFalse([call for call in made if call.startswith(('apt-get', 'dnf'))], made)
                    self.assertEqual(written, (self.root / entry).read_text())
                    self.assertEqual(trusted, (self.root / key).read_bytes())
                    # The package's own files now: a failure later takes nothing.
                    self.assertNotIn('Took away', result.stdout)
                (self.root / entry).unlink()
                (self.root / key).unlink()
                (self.state / 'installed-watchmymedia-worker').unlink()

    def test_a_persons_own_apt_entry_for_the_repository_is_left_alone(self):
        # apt refuses two entries for one repository whose Signed-By differ,
        # and then reads no list at all.
        self.assertEqual(0, self.run_script()[0].returncode)
        entry = self.root / 'etc/apt/sources.list.d/watchmymedia.sources'
        entry.unlink()
        theirs = self.root / 'etc/apt/sources.list.d/theirs.list'
        theirs.write_text('deb [signed-by=/etc/apt/keyrings/theirs.gpg] https://downloads.example/apt stable main\n')
        result, _ = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertFalse(entry.exists())
        self.assertIn(f"WatchMyMedia's apt repository is in {theirs}, so {entry} isn't added.", result.stdout)
        # Commented out, it names nothing.
        theirs.write_text('# deb https://downloads.example/apt stable main\n')
        result, _ = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertTrue(entry.exists())
        # Nor does a stanza turned off, though another in the file is on.
        theirs.unlink()
        entry.unlink()
        theirs = self.root / 'etc/apt/sources.list.d/theirs.sources'
        for off in ('no', 'False', 'off'):
            with self.subTest(off=off):
                theirs.write_text('Types: deb\nURIs: https://deb.debian.org/debian\nSuites: trixie\nComponents: main\n\n'
                                  f'Types: deb\nURIs: https://downloads.example/apt\nSuites: stable\n'
                                  f'Components: main\nEnabled: {off}\n')
                result, _ = self.run_script()
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertTrue(entry.exists(), result.stdout)
                entry.unlink()
        # Turned on, or in the stanza before, it still names it.
        for text in ('Types: deb\nURIs: https://downloads.example/apt\nEnabled: yes\n',
                     'Types: deb\nURIs: https://downloads.example/apt\n\nTypes: deb\nURIs: https://x.example\nEnabled: no\n'):
            with self.subTest(text=text):
                theirs.write_text(text)
                result, _ = self.run_script()
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertFalse(entry.exists())

    def test_a_list_already_in_place_is_kept(self):
        # As the server's package leaves it, or a person who added it by hand.
        entry = self.root / 'etc/apt/sources.list.d/watchmymedia.sources'
        entry.write_text('Enabled: yes\n')
        (self.root / 'usr/share/keyrings/watchmymedia-archive-keyring.gpg').write_text('key\n')
        result, made = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertFalse([call for call in made if call.startswith('curl') and 'api/control' not in call], made)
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

    def test_run_again_with_the_same_server_it_changes_nothing(self):
        # An IPv6 address's brackets are text, not a pattern: the line it
        # wrote is found as it is, and nothing restarts.
        for value in (f'{SERVER_ID},http://[fd00::10]:27587,{SERVER_KEY}', 'http://[fd00::10]:27587',
                      f'{SERVER_ID},http://192.168.1.10:27587'):
            with self.subTest(value=value):
                result, made = self.run_script('--server', value)
                self.assertEqual(0, result.returncode, result.stderr)
                settings = self.root / 'etc/watchmymedia-worker/worker.env'
                before = settings.stat()
                result, made = self.run_script('--server', value)
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertNotIn('The worker will ask', result.stdout)
                self.assertFalse([call for call in made if call.split()[:2] in (['systemctl', 'restart'], ['systemctl', 'stop'])
                                  or call.startswith(('leave-worker', 'curl --proto', 'apt-get'))], made)
                after = settings.stat()
                self.assertEqual((before.st_ino, before.st_mtime_ns), (after.st_ino, after.st_mtime_ns))

    def test_the_settings_are_replaced_whole_with_their_owner_and_mode(self):
        settings = self.root / 'etc/watchmymedia-worker/worker.env'
        self.run_script()
        settings.chmod(0o640)
        before = settings.stat()
        result, _ = self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587')
        self.assertEqual(0, result.returncode, result.stderr)
        after = settings.stat()
        # A new file moved into its place: a run cut off midway leaves the
        # old one or the new, whole.
        self.assertNotEqual(before.st_ino, after.st_ino)
        self.assertEqual((0o640, before.st_uid, before.st_gid), (stat.S_IMODE(after.st_mode), after.st_uid, after.st_gid))
        self.assertEqual([], [path.name for path in settings.parent.iterdir() if path.name != 'worker.env'])

    def test_naming_another_server_leaves_the_one_it_follows_first(self):
        folder = self.root / 'var/lib/watchmymedia-worker'
        old = f'WATCHMYMEDIA_WORKER_SERVER={SERVER_ID},http://192.168.1.10:27587'
        self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587')
        (folder / 'key').write_text('stand-in\n')
        (folder / 'server.json').write_text(json.dumps({'id': SERVER_ID, 'name': 'Den', 'address': 'http://192.168.1.10:27587',
                                                        'approved': True}))
        result, made = self.run_script('--server', 'other-server,http://192.168.1.11:27587')
        self.assertEqual(0, result.returncode, result.stderr)
        # Stopped, it leaves with the settings that name the old server,
        # then starts with the new.
        at = made.index(f'leave-worker {old}')
        self.assertEqual('systemctl stop watchmymedia-worker.service', made[at - 1])
        self.assertIn('systemctl restart watchmymedia-worker.service', made[at:])
        self.assertIn("This machine's worker follows another server, and leaves it first.\nThis machine left Den.\n"
                      'The worker will ask the server at http://192.168.1.11:27587.', result.stdout)
        # The same server, by its ID at another address, or at the same
        # address without its ID: it stays.
        for value in (f'{SERVER_ID},http://192.168.1.12:27587', 'http://192.168.1.10:27587',
                      f'{SERVER_ID},http://192.168.1.10:27587,{SERVER_KEY}'):
            with self.subTest(value=value):
                result, made = self.run_script('--server', value)
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertIn('systemctl restart watchmymedia-worker.service', made)
                self.assertFalse([call for call in made if call.startswith('leave-worker')], made)
        # Without the server it keeps, the one its settings name counts; a
        # link in its place is no server, though it names the one given.
        elsewhere = pathlib.Path(self.tmp.name) / 'elsewhere.json'
        elsewhere.write_text('{"id":"x","address":"http://192.168.1.13:27587"}')
        (folder / 'server.json').unlink()
        (folder / 'server.json').symlink_to(elsewhere)
        self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587')
        result, made = self.run_script('--server', 'http://192.168.1.13:27587')
        self.assertTrue((folder / 'server.json').is_symlink())
        self.assertIn(f'leave-worker {old}', made)
        # Nor one put in its place between a check and the read.
        (folder / 'server.json').unlink()
        (folder / 'server.json').write_text('{"id":"y","address":"http://192.168.1.20:27587"}')
        self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587')
        update_worker_test.swap_before_open(self.bin, folder / 'server.json', elsewhere)
        result, made = self.run_script('--server', 'http://192.168.1.13:27587')
        self.assertTrue((folder / 'server.json').is_symlink(), 'never read')
        self.assertIn(f'leave-worker {old}', made)
        # Without a key of its own it has nothing to leave.
        (folder / 'key').unlink()
        result, made = self.run_script('--server', 'http://192.168.1.14:27587')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertFalse([call for call in made if call.startswith('leave-worker')], made)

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

    def test_it_takes_only_the_releases_the_packages_are_for(self):
        for release in ('ID=debian\nVERSION_ID="12"\n', 'ID=ubuntu\nVERSION_ID="24.04"\n',
                        "ID='ubuntu'\nVERSION_ID='26.04'\nID_LIKE=debian\n", 'ID=fedora\nVERSION_ID=45\n'):
            with self.subTest(release=release):
                result, _ = self.run_script(release=release, kind='rpm' if 'fedora' in release else 'deb')
                self.assertEqual(0, result.returncode, result.stderr)
        # Another release, a derivative, Debian's testing (no VERSION_ID),
        # or none named: refused before anything is fetched or changed.
        (self.root / 'etc/apt/sources.list.d/watchmymedia.sources').unlink()
        (self.state / 'installed-watchmymedia-worker').unlink()
        for release in ('ID=debian\nVERSION_ID="11"\n', 'ID=ubuntu\nVERSION_ID="22.04"\n', 'ID=fedora\nVERSION_ID=43\n',
                        'ID=linuxmint\nID_LIKE="ubuntu debian"\nVERSION_ID="22.1"\n', 'ID=debian\n',
                        'ID=rocky\nID_LIKE="rhel centos fedora"\nVERSION_ID="10.1"\n',
                        'ID=debian\nVERSION_ID="13 debian:13"\n', False):
            with self.subTest(release=release):
                result, made = self.run_script(release=release)
                self.assertNotEqual(0, result.returncode)
                self.assertIn('this is for Debian 12 or 13, Ubuntu 24.04 or 26.04, or Fedora 44 or 45', result.stderr)
                self.assertIn('run the worker in Docker', result.stderr)
                self.assertEqual([], made)
                self.assertFalse((self.root / 'etc/apt/sources.list.d/watchmymedia.sources').exists())
        result, _ = self.run_script(release='ID=ubuntu\nVERSION_ID="22.04"\n')
        self.assertIn('and this machine runs ubuntu:22.04.', result.stderr)
        # Without /etc/os-release, the one in /usr/lib counts.
        (self.root / 'usr/lib/os-release').write_text('ID=fedora\nVERSION_ID=45\n')
        result, _ = self.run_script(release=False, kind='rpm')
        self.assertEqual(0, result.returncode, result.stderr)
        (self.root / 'usr/lib/os-release').write_text('ID=fedora\nVERSION_ID=43\n')
        result, _ = self.run_script(release=False, kind='rpm')
        self.assertIn('and this machine runs fedora:43.', result.stderr)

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

    def test_it_shows_the_code_from_the_workers_status_and_never_from_its_log(self):
        # The worker logs what answers at the server's address, which
        # anyone on the network could: a code or a "worker joined" there
        # shows nothing. Only the status says what the worker was given.
        result, made = self.run_script(status=status('asking', code=None))
        self.assertNotEqual(0, result.returncode)
        self.assertNotIn('EVLL', result.stdout)
        self.assertNotIn('joined', result.stdout)
        self.assertNotIn('Code:', result.stdout)
        self.assertFalse([call for call in made if call.startswith('journalctl')], made)
        # Joined, it says so, with the server's name and its own.
        result, _ = self.run_script(status=JOINED)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertIn('This machine is a WatchMyMedia worker, and has joined Den as nas-box.', result.stdout)
        self.assertNotIn('Code:', result.stdout)
        for state in ('paused', 'testing'):
            result, _ = self.run_script(status=status(state, code=None))
            self.assertIn('has joined Den', result.stdout)
        # The newest status counts: one asking, then one waiting with a code.
        result, _ = self.run_script(status=[status('finding', code=None), status('asking', code=None),
                                            status(code='M3XP')], WMM_INSTALL_WAIT='10')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertIn('Code: M3XP\n', result.stdout)
        # A code that isn't one is no code.
        for code in ('EVL1', '7KQ2X', 'k7px', '7KQ 2'):
            with self.subTest(code=code):
                result, _ = self.run_script(status=status(code=code))
                self.assertNotEqual(0, result.returncode)
                self.assertNotIn('Code:', result.stdout)

    def test_what_a_server_said_reaches_the_terminal_without_control_characters(self):
        # The server's name is a server's to choose, and may be anyone's at
        # its address: no escape sequence of its gets through.
        result, _ = self.run_script(status=status(server='Den\x1b]0;owned\x07\x1b[2J \u009b31m', name='nas\nbox'))
        self.assertEqual(0, result.returncode, result.stderr)
        for character in ('\x1b', '\x07', '\u009b', '\x9b'):
            self.assertNotIn(character, result.stdout)
        self.assertIn('Found Den]0;owned[2J 31m at http://192.0.2.10:27587.', result.stdout)
        self.assertIn('Asking to join as nasbox. Code: 7KQ2', result.stdout)
        # Raw, not escaped as above: Go's encoder escapes only the bytes
        # below 0x20, so DEL and C1's characters (U+009B, CSI; U+0085)
        # come as they are, and flatten has to drop them itself.
        raw = WAITING.replace('"name":"Den"', '"name":"Den\x01a\x7fb\u009b31mc\u0085d"', 1)
        self.assertNotEqual(WAITING, raw)
        result, _ = self.run_script(status=raw)
        self.assertEqual(0, result.returncode, result.stderr)
        for character in ('\x01', '\x7f', '\u009b', '\u0085'):
            self.assertNotIn(character, result.stdout)
        self.assertIn('Found Denab31mcd at http://192.0.2.10:27587.', result.stdout)
        # Nor the marks and overrides that turn the direction of text, which
        # can make a line read as something else; other characters stay.
        turns = '\u061c\u200e\u200f\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069'
        raw = WAITING.replace('"name":"Den"', f'"name":"D{turns}en\u061b\u2010\u2030\u206a"', 1)
        result, _ = self.run_script(status=raw)
        self.assertEqual(0, result.returncode, result.stderr)
        for character in turns:
            self.assertNotIn(character, result.stdout)
        self.assertIn('Found Den\u061b\u2010\u2030\u206a at http://192.0.2.10:27587.', result.stdout)
        # A status that isn't JSON, or holds more than words where a
        # string should be, is none.
        for text in ('{"state":"waiting","code":7KQ2$(reboot)}', '{"state":"waiting","code":"7KQ2"', 'Code: 7KQ2',
                     '[' * 20 + ']' * 20):
            with self.subTest(text=text):
                result, _ = self.run_script(status=text)
                self.assertNotEqual(0, result.returncode)
                self.assertNotIn('Code:', result.stdout)
        # An address it doesn't take is shown as the one it was given.
        result, _ = self.run_script('--server', '192.168.1.10:27587',
                                    status=status(address='http://192.0.2.10:27587/x y'))
        self.assertIn('Found Den at http://192.168.1.10:27587.', result.stdout)

    def test_it_asks_the_worker_only_at_its_own_address_on_this_machine(self):
        # control.json is the worker's to write: an address elsewhere, a
        # token that would add a line to the request, or a link in its
        # place, and nothing is asked.
        for control in (json.dumps({'address': 'http://192.0.2.1:80', 'token': TOKEN}),
                        json.dumps({'address': 'file:///etc/shadow', 'token': TOKEN}),
                        json.dumps({'address': 'http://127.0.0.1:41234@192.0.2.1', 'token': TOKEN}),
                        json.dumps({'address': 'http://127.0.0.1:41234', 'token': TOKEN + '\nX-Other: y'}),
                        json.dumps({'address': 'http://127.0.0.1:41234', 'token': 'short'}),
                        'not json', None):
            with self.subTest(control=control):
                result, made = self.run_script(control=control)
                self.assertNotEqual(0, result.returncode)
                self.assertFalse([call for call in made if call.startswith('curl') and 'api/control' in call], made)
                self.assertNotIn('Code:', result.stdout)
        # A link in its place, to a file that would do, is not read.
        target = pathlib.Path(self.tmp.name) / 'elsewhere.json'
        target.write_text(CONTROL)
        result, made = self.run_script(control=target)
        self.assertTrue((self.root / 'var/lib/watchmymedia-worker/control.json').is_symlink())
        self.assertNotEqual(0, result.returncode)
        self.assertFalse([call for call in made if 'api/control' in call], made)
        # A pipe isn't waited on.
        result, made = self.run_script(control=PIPE)
        self.assertNotEqual(0, result.returncode)
        self.assertFalse([call for call in made if 'api/control' in call], made)
        self.assertIn("hasn't asked a server to join yet", result.stdout)
        # Nor is a link put in its place between a check and the read.
        update_worker_test.swap_before_open(self.bin, self.root / 'var/lib/watchmymedia-worker/control.json', target)
        result, made = self.run_script(control=json.dumps({'address': 'http://192.0.2.1:80', 'token': TOKEN}))
        self.assertTrue((self.root / 'var/lib/watchmymedia-worker/control.json').is_symlink(), 'never read')
        self.assertNotEqual(0, result.returncode)
        self.assertFalse([call for call in made if 'api/control' in call], made)

    def test_it_shows_only_the_code_of_the_worker_that_stays(self):
        # On another version than its server's, the worker first moves to
        # the server's, which restarts it, and it asks again with a new
        # code: the code before that is never shown.
        result, made = self.run_script(
            status=[status('asking', code=None, error='version', update='3.3.1'), status(code='AAAA', update='3.3.1'),
                    status(code='AAAA', update='3.3.1'), '', status('asking', code=None), status(code='BBBB')],
            updating=('inactive', 'activating', 'activating', 'inactive'), WMM_INSTALL_WAIT='30')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertIn('The worker is moving to 3.3.1...', result.stdout)
        self.assertNotIn('AAAA', result.stdout)
        self.assertIn('Code: BBBB\n', result.stdout)
        # Where the update unit has had its try and the worker still names
        # the version, it says so, and whether a later try is waiting.
        result, _ = self.run_script(status=status('asking', code=None, update='3.3.1'), WMM_INSTALL_WAIT='60')
        self.assertNotEqual(0, result.returncode)
        self.assertIn("The worker has to move to 3.3.1, the version Den runs, and can't.", result.stdout)
        self.assertIn('Why: journalctl -u watchmymedia-worker-update', result.stdout)
        (self.state / 'retry-waiting').touch()
        result, _ = self.run_script(status=status('asking', code=None, update='3.3.1'), WMM_INSTALL_WAIT='60')
        self.assertIn("and couldn't yet.\nIt tries again by itself", result.stdout)
        # With updates turned off, nothing moves it: the code is the one.
        result, _ = self.run_script(status=status(code='CCCC', update='3.3.1', autoUpdate=False))
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertIn('Code: CCCC\n', result.stdout)
        result, _ = self.run_script(status=status('needs_update', code=None, update='3.3.1', autoUpdate=False))
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertIn('It takes no plays until it runs 3.3.1', result.stdout)

    def test_a_worker_turned_away_or_removed_says_so(self):
        result, _ = self.run_script(status=status('turned_away', code=None))
        self.assertEqual(1, result.returncode)
        self.assertIn('An admin on Den turned this machine away.', result.stdout)
        result, _ = self.run_script(status=status('removed', code=None, error='server_changed'))
        self.assertEqual(1, result.returncode)
        self.assertIn('Den no longer knows this machine', result.stdout)
        self.assertIn('Den removed this worker.', result.stdout)

    def test_a_worker_that_stops_or_says_nothing_is_reported(self):
        (self.state / 'active-state').write_text('failed\n')
        result, made = self.run_script(status=None)
        self.assertNotEqual(0, result.returncode)
        self.assertIn('the worker stopped before it asked to join', result.stderr)
        self.assertIn('systemctl status --no-pager --lines=10 watchmymedia-worker.service', made)
        # Still trying when the wait is over: it says why, and how to see
        # the code later.
        (self.state / 'active-state').write_text('activating\n')
        result, made = self.run_script(status=status('asking', code=None, error='no_answer'))
        self.assertNotEqual(0, result.returncode)
        self.assertIn('No server answered at http://192.0.2.10:27587.', result.stdout)
        self.assertIn('To see its code, run this again.', result.stdout)
        self.assertIn('Add a worker gives, which names the server', result.stdout)
        for error, words in (('not_local', "this machine isn't on it"), ('busy', 'Five machines are asking Den'),
                             ('version', 'Den runs a version'), ('proxied', 'through a proxy'),
                             ('duplicate', "with this machine's key")):
            with self.subTest(error=error):
                result, _ = self.run_script(status=status('asking', code=None, error=error))
                self.assertIn(words, result.stdout)
        result, made = self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587', status=None)
        self.assertNotEqual(0, result.returncode)
        self.assertNotIn('Add a worker gives', result.stdout)

    def test_it_waits_ten_minutes_for_the_code(self):
        self.assertIn('\n  limit=${WMM_INSTALL_WAIT:-600}\n', SCRIPT.read_text())

    def test_a_download_cut_short_runs_nothing(self):
        # sh runs what curl gives it as it comes: cut anywhere in the last
        # line, as in "main" without its arguments, nothing runs at all.
        whole = self.script
        last = whole.rstrip('\n').rsplit('\n', 1)[1]
        for cut in range(len(last)):
            with self.subTest(cut=last[:cut]):
                self.script = whole[:len(whole) - len(last) - 1] + last[:cut]
                result, made = self.run_script('--server', f'{SERVER_ID},http://192.168.1.10:27587')
                self.assertEqual([], made)
                self.assertNotIn('Waiting for the worker', result.stdout)
        self.script = whole
        # And nothing after it runs.
        self.script = whole + 'touch "$STATE/after"\n'
        result, _ = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertFalse((self.state / 'after').exists())

    def test_it_fetches_the_key_over_https_alone(self):
        result, made = self.run_script(WMM_DOWNLOADS='https://downloads.example')
        self.assertIn('curl --proto =https -fsSL -o', ' '.join(made))
        # A test's own site over plain HTTP is that scheme alone.
        (self.root / 'usr/share/keyrings/watchmymedia-archive-keyring.gpg').unlink()
        (self.state / 'installed-watchmymedia-worker').unlink()
        result, made = self.run_script(WMM_DOWNLOADS='http://127.0.0.1:27599')
        self.assertIn('curl --proto =http -fsSL -o', ' '.join(made))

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
        self.assertTrue(text.endswith('\n{ main "$@"; exit; }\n'))
        code = '\n'.join(line for line in text.splitlines() if not line.lstrip().startswith('#'))
        # An awk program is awk, not sh: its functions and == are its own.
        sh_code = re.sub(r"\bawk([^'\n]*)'[^']*'", r"awk\1''", code)
        self.assertNotIn('function text(', sh_code)
        for bashism in (r'\[\[ ', r'\bfunction ', r'\blocal ', r'\$\(<', '<<<', r'\bsource ', r'\$\{!', 'pipefail', ' == ',
                        r'echo -e', r'\$RANDOM', r'\bdeclare\b'):
            self.assertNotRegex(sh_code, bashism)
        # It runs nothing by sudo: it is run as root, and names sudo only to
        # say so.
        self.assertEqual({'sudo sh', 'sudo:'}, set(re.findall(r'\bsudo(?::| \w+)', code)))
        # No key and no secret: the worker makes its own key. The key that
        # signs the repository is named by its public fingerprint alone.
        self.assertNotIn('WATCHMYMEDIA_WORKER_KEY', text)
        self.assertNotIn('/var/lib/watchmymedia-worker/key', text)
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
                self.assertIn('Code: 7KQ2\n', result.stdout)
                self.assertIn(f'WATCHMYMEDIA_WORKER_SERVER={SERVER_ID},http://192.168.1.10:27587',
                              self.settings().splitlines())

    def test_shellcheck_finds_nothing(self):
        # In every shell script of the packages, at shellcheck's own severity:
        # a note left for one line goes beside that line, with its reason.
        if not shutil.which('shellcheck'):
            if os.environ.get('WMM_LINUX_RELEASE'):
                self.fail('WMM_LINUX_RELEASE is set and shellcheck is missing')
            self.skipTest('shellcheck is not installed')
        scripts = sorted(HERE.glob('*.sh')) + sorted((HERE / 'scripts').glob('*.sh'))
        self.assertIn(SCRIPT, scripts)
        self.assertIn(HERE / 'scripts/postinstall.sh', scripts)
        for script in scripts:
            with self.subTest(script=script.name):
                result = subprocess.run(['shellcheck', '-s', 'sh', str(script)], capture_output=True, text=True)
                self.assertEqual(0, result.returncode, result.stdout)


if __name__ == '__main__':
    unittest.main()
