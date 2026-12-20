"""What a release attaches for Debian, Ubuntu and Fedora.

Drives release.sh as release.yml's packages job does, from stand-in archives
and a throwaway key shaped like the real one, and reads what comes out: the
eight packages (the server's and the worker's), who signed the .rpm files,
the apt and dnf repositories' lists (repository.sh), down to every hash they
name, the apt entry beside them, and the worker's install script.

The script is for Linux: it needs rpmkeys (the rpm package), apt-ftparchive
(apt-utils), createrepo_c, dpkg-deb and gpg. Without them these tests are skipped,
unless WMM_LINUX_RELEASE is set, as CI's job sets it after installing them:
then a missing tool fails.

  python3 -I -m unittest discover -s deploy/linux -p '*_test.py'
"""
import gzip
import hashlib
import io
import os
import pathlib
import re
import shutil
import stat
import subprocess
import tarfile
import tempfile
import unittest
import xml.etree.ElementTree as ET

import package_test
import signer

HERE = pathlib.Path(__file__).resolve().parent
TOOLS = ('rpmkeys', 'apt-ftparchive', 'createrepo_c', 'dpkg-deb', 'gpg')
ARCHES = {'amd64': 'x86_64', 'arm64': 'aarch64'}
PACKAGES = ('watchmymedia', 'watchmymedia-worker')
ENTRY = '/etc/apt/sources.list.d/watchmymedia.sources'
REPO = '{http://linux.duke.edu/metadata/repo}'
COMMON = '{http://linux.duke.edu/metadata/common}'


def sha256(data):
    return hashlib.sha256(data).hexdigest()


class ReleaseTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        missing = [tool for tool in TOOLS if not shutil.which(tool)]
        if missing and os.environ.get('WMM_LINUX_RELEASE'):
            raise RuntimeError('WMM_LINUX_RELEASE is set and these are missing: ' + ', '.join(missing))
        if missing:
            raise unittest.SkipTest('release.sh needs ' + ', '.join(missing))
        cls.tmp = tempfile.TemporaryDirectory()
        cls.dir = pathlib.Path(cls.tmp.name)
        binaries, ffmpeg = cls.binaries, cls.ffmpeg = package_test.stand_ins(cls.dir)
        # The archives as `make release` packs them: the server under the
        # archive's own name, then ffmpeg, ffprobe, VERSION and the licence.
        cls.archives = cls.dir / 'archives'
        cls.archives.mkdir()
        for tag in ('v1.7.0', 'v1.7.0-rc.1'):
            for arch in ARCHES:
                name = f'watchmymedia-{tag}-linux-{arch}'
                with tarfile.open(cls.archives / f'{name}.tar.gz', 'w:gz') as tar:
                    tar.add(binaries / arch / 'watchmymedia', name)
                    for tool in ('ffmpeg', 'ffprobe', 'VERSION'):
                        tar.add(ffmpeg / f'linux-{arch}' / tool, tool)
                    tar.add(HERE.parent / 'macos/FFMPEG-LICENSE.md', 'FFMPEG-LICENSE.md')
        cls.key = cls.dir / 'key'
        subprocess.run([str(HERE / 'throwaway-key.sh'), str(cls.key)], check=True, capture_output=True)
        cls.signer = (cls.key / 'signing-key-id').read_text().strip()
        cls.debs = None

    @classmethod
    def tearDownClass(cls):
        cls.tmp.cleanup()

    def release(self, tag, out, **env):
        """Runs release.sh with the throwaway key, as the job runs it with the real one."""
        settings = dict(os.environ, LINUX_SIGNING_KEY=str(self.key / 'secret.asc'), LINUX_SIGNING_KEY_ID=self.signer,
                        LINUX_REPOSITORY_KEY=str(self.key / 'public.asc'))
        settings.update(env)
        settings = {name: value for name, value in settings.items() if value is not None}
        return subprocess.run([str(HERE / 'release.sh'), tag, str(self.archives), str(self.dir / out)],
                              env=settings, capture_output=True, text=True)

    def test_a_release_attaches_eight_packages_their_lists_and_the_install_script(self):
        result = self.release('v1.7.0', 'release')
        self.assertEqual(0, result.returncode, result.stderr)
        out = self.dir / 'release'
        names = {}
        for package in PACKAGES:
            for arch, rpm_arch in ARCHES.items():
                names[package, f'deb-{arch}'] = f'{package}_1.7.0_{arch}.deb'
                names[package, f'rpm-{arch}'] = f'{package}-1.7.0-1.{rpm_arch}.rpm'
        lists = 'watchmymedia-linux-repositories-1.7.0.tar.gz'
        self.assertEqual(set(names.values()) | {lists, 'install-worker.sh'}, {path.name for path in out.iterdir()})
        # The script downloads.watchmy.media serves at /worker, as it is here.
        self.assertEqual((HERE / 'install-worker.sh').read_bytes(), (out / 'install-worker.sh').read_bytes())
        # The server in each package is the one in that architecture's archive.
        for (package, asset), name in names.items():
            built = package_test.Package(out / name)
            self.assertEqual(package, built.name)
            self.assertEqual('1.7.0', built.version)
        for package, (arch, rpm_arch) in ((package, item) for package in PACKAGES for item in ARCHES.items()):
            deb = package_test.Package(out / names[package, f'deb-{arch}'])
            rpm = package_test.Package(out / names[package, f'rpm-{arch}'])
            self.assertEqual(f'stand-in server for {arch}\n'.encode(), deb.heads['/usr/lib/watchmymedia/watchmymedia'])
            self.assertEqual(f'stand-in ffmpeg for {arch}\n'.encode(), deb.heads['/usr/lib/watchmymedia/ffmpeg'])
            self.assertEqual(('1.7.0', '1.7.0', rpm_arch), (deb.version, rpm.version, rpm.arch))
            # Signed by the subkey that was named, and carrying the key it was checked against.
            self.assertEqual(self.signer, rpm.signer)
            # What release.sh reads the signer with agrees with the package test's own reader.
            self.assertEqual(self.signer, signer.signer(out / names[package, f'rpm-{arch}']))
            self.assertFalse(deb.signed)
            self.assertEqual(package_test.build.dearmor((self.key / 'public.asc').read_text()),
                             deb.heads['/usr/share/keyrings/watchmymedia-archive-keyring.gpg'])
            self.assertIn(f'{names[package, f"rpm-{arch}"]}: signed by {self.signer}', result.stdout)
        self.check_lists(out / lists, {key: (out / name).read_bytes() for key, name in names.items()}, names)

    def check_lists(self, archive, packages, names):
        with tarfile.open(archive) as tar:
            members = tar.getmembers()
            self.assertTrue(all(member.isfile() or member.isdir() for member in members))
            files = {member.name: tar.extractfile(member).read() for member in members if member.isfile()}
        self.check_entry(members, files, names)
        # Laid out as downloads.watchmy.media serves them, with nothing signed
        # and no package: the maintainers sign Release and repomd.xml.
        shapes = [r'watchmymedia\.sources', r'apt/dists/stable/Release',
                  r'apt/dists/stable/main/binary-(amd64|arm64)/(Packages|Packages\.gz|by-hash/SHA256/[0-9a-f]{64})',
                  r'rpm/(x86_64|aarch64)/repodata/(repomd\.xml|[0-9a-f]{64}-(primary|filelists|other)\.xml\.gz)']
        for name in files:
            self.assertTrue(any(re.fullmatch(shape, name) for shape in shapes), name)
        self.assertEqual(1 + 1 + 2 * 4 + 2 * 4, len(files))

        release = files['apt/dists/stable/Release'].decode()
        fields = dict(re.findall(r'(?m)^([A-Z][\w-]*): (.*)$', release))
        self.assertEqual({'Origin': 'WatchMyMedia', 'Label': 'WatchMyMedia', 'Suite': 'stable', 'Codename': 'stable',
                          'Architectures': 'amd64 arm64', 'Components': 'main', 'Acquire-By-Hash': 'yes',
                          'Description': 'The WatchMyMedia server for Debian and Ubuntu'},
                         {name: value for name, value in fields.items() if name != 'Date'})
        self.assertRegex(fields['Date'], r'^\w{3}, \d{2} \w{3} \d{4} \d{2}:\d{2}:\d{2} (\+0000|UTC)$')
        # One hash, so apt asks for by-hash/SHA256/ and nothing else.
        self.assertEqual(['SHA256:'], re.findall(r'(?m)^[A-Z][\w-]*:$', release))
        listed = re.findall(r'(?m)^ ([0-9a-f]{64}) +(\d+) (\S+)$', release)
        self.assertEqual({f'main/binary-{arch}/{name}' for arch in ARCHES for name in ('Packages', 'Packages.gz')},
                         {path for _, _, path in listed})
        for digest, size, path in listed:
            data = files[f'apt/dists/stable/{path}']
            self.assertEqual((digest, int(size)), (sha256(data), len(data)), path)
            self.assertEqual(data, files[f'apt/dists/stable/{path.rsplit("/", 1)[0]}/by-hash/SHA256/{digest}'], path)

        for arch, rpm_arch in ARCHES.items():
            with self.subTest(arch=arch):
                index = files[f'apt/dists/stable/main/binary-{arch}/Packages']
                self.assertEqual(index, gzip.decompress(files[f'apt/dists/stable/main/binary-{arch}/Packages.gz']))
                # Both packages of the architecture, each at the address it is published at.
                stanzas = {}
                for text in index.decode().strip().split('\n\n'):
                    stanza = dict(re.findall(r'(?m)^([A-Z][\w-]*): (.*)$', text))
                    stanzas[stanza['Package']] = stanza
                self.assertEqual(set(PACKAGES), set(stanzas))
                for package, stanza in stanzas.items():
                    deb = packages[package, f'deb-{arch}']
                    self.assertEqual({'Package': package, 'Version': '1.7.0', 'Architecture': arch,
                                      'Filename': f'pool/{names[package, f"deb-{arch}"]}', 'Size': str(len(deb)),
                                      'SHA256': sha256(deb)},
                                     {name: stanza[name] for name in ('Package', 'Version', 'Architecture', 'Filename', 'Size', 'SHA256')})
                    self.assertFalse({'MD5sum', 'SHA1', 'SHA512'} & set(stanza))
                    self.assertEqual({'watchmymedia': 'watchmymedia-worker', 'watchmymedia-worker': 'watchmymedia'}[package],
                                     stanza['Conflicts'])

                repomd = ET.fromstring(files[f'rpm/{rpm_arch}/repodata/repomd.xml'])
                data = {item.get('type'): item for item in repomd.findall(f'{REPO}data')}
                self.assertEqual({'primary', 'filelists', 'other'}, set(data))
                for kind, item in data.items():
                    href = item.find(f'{REPO}location').get('href')
                    packed = files[f'rpm/{rpm_arch}/{href}']
                    checksum = item.find(f'{REPO}checksum')
                    self.assertEqual(('sha256', sha256(packed)), (checksum.get('type'), checksum.text), href)
                    self.assertEqual(f'repodata/{sha256(packed)}-{kind}.xml.gz', href)
                    self.assertEqual(sha256(gzip.decompress(packed)), item.find(f'{REPO}open-checksum').text, href)
                    self.assertEqual(str(len(packed)), item.find(f'{REPO}size').text, href)
                primary = ET.fromstring(gzip.decompress(
                    files[f'rpm/{rpm_arch}/' + data['primary'].find(f'{REPO}location').get('href')]))
                listed = {item.find(f'{COMMON}name').text: item for item in primary.findall(f'{COMMON}package')}
                self.assertEqual(set(PACKAGES), set(listed))
                for name, item in listed.items():
                    rpm = packages[name, f'rpm-{arch}']
                    version = item.find(f'{COMMON}version')
                    self.assertEqual((rpm_arch, '1.7.0', '1'),
                                     (item.find(f'{COMMON}arch').text, version.get('ver'), version.get('rel')))
                    # Beside the lists, where the package is published.
                    self.assertEqual(names[name, f'rpm-{arch}'], item.find(f'{COMMON}location').get('href'))
                    self.assertEqual(sha256(rpm), item.find(f'{COMMON}checksum').text)
                    self.assertEqual(str(len(rpm)), item.find(f'{COMMON}size').get('package'))

    def check_entry(self, members, files, names):
        """The apt entry downloads.watchmy.media hosts for the newest release
        it holds: at the top, beside apt/ and rpm/, one regular file, and the
        bytes inside the release's packages. A hosted entry that differs from
        the packages' makes dpkg ask about its config file, and an install
        with no terminal to answer then fails."""
        found = [member for member in members if member.name in ('watchmymedia.sources', './watchmymedia.sources')]
        self.assertEqual(1, len(found), [member.name for member in found])
        member = found[0]
        self.assertTrue(member.isreg() and not member.issym() and not member.islnk(), member.type)
        self.assertEqual(0o644, member.mode)
        self.assertLess(member.size, 16 << 20)
        entry = files[member.name]
        # The bytes build.py writes into every .deb, the server's and the
        # worker's alike. install_worker_test holds install-worker.sh to the
        # same build.apt_entry, for the real key.
        keyring = package_test.build.dearmor((self.key / 'public.asc').read_text())
        self.assertEqual(package_test.build.apt_entry(keyring).encode(), entry)
        for package in PACKAGES:
            for arch in ARCHES:
                built = package_test.Package(self.dir / 'release' / names[package, f'deb-{arch}'])
                self.assertEqual(entry, built.heads[ENTRY], (package, arch))
        # What publishing asks of it: the downloads site, and the key that
        # signs the lists, named by its fingerprints.
        text = entry.decode()
        self.assertIn('\nURIs: https://downloads.watchmy.media/apt\n', text)
        self.assertIn('\nSigned-By: /usr/share/keyrings/watchmymedia-archive-keyring.gpg '
                      + ' '.join(package_test.build.fingerprints(keyring)) + '\n', text)

    def built_packages(self):
        """The eight packages, built once with the throwaway key's public half
        and not signed, which the lists don't look at."""
        if ReleaseTest.debs is None:
            ReleaseTest.debs = [pathlib.Path(path) for path in package_test.build.build(
                'v1.7.0', self.binaries, self.ffmpeg, self.dir / 'unsigned', repository_key=self.key / 'public.asc')]
        return ReleaseTest.debs

    def lists_from(self, out, change, which, umask=0o022):
        """repository.sh's run over the packages, with change(entry) made to
        the entry in the .deb files which() picks, each unpacked and built
        again, under umask. change returns the new entry, or None to leave
        it out."""
        folder = self.dir / out / 'packages'
        folder.mkdir(parents=True)
        for deb in self.built_packages():
            if deb.suffix != '.deb' or not which(deb.name):
                shutil.copy(deb, folder)
                continue
            unpacked = self.dir / out / 'unpacked' / deb.name
            unpacked.parent.mkdir(parents=True, exist_ok=True)
            subprocess.run(['dpkg-deb', '-R', str(deb), str(unpacked)], check=True)
            path = unpacked / ENTRY.lstrip('/')
            entry = change(path.read_text())
            if entry is None:
                path.unlink()
                conffiles = unpacked / 'DEBIAN/conffiles'
                kept = [line for line in conffiles.read_text().splitlines() if line != ENTRY]
                if kept:
                    conffiles.write_text(''.join(line + '\n' for line in kept))
                else:
                    conffiles.unlink()
            else:
                path.write_text(entry)
            subprocess.run(['dpkg-deb', '--root-owner-group', '-b', str(unpacked), str(folder / deb.name)],
                           check=True, capture_output=True)
        lists = self.dir / out / 'lists'
        result = subprocess.run([str(HERE / 'repository.sh'), str(folder), str(lists)], capture_output=True, text=True,
                                preexec_fn=lambda: os.umask(umask))
        return result, lists

    def test_the_lists_take_the_entry_only_when_every_package_carries_the_same_one(self):
        worker_arm64 = lambda name: name.startswith('watchmymedia-worker_') and 'arm64' in name
        cases = {
            # One package of the four built from another entry.
            'another': (lambda entry: entry + 'Enabled: no\n', worker_arm64, 'carries another apt entry'),
            # One built with none.
            'none': (lambda entry: None, worker_arm64, 'carries no apt entry'),
            # All four naming another place, or the key by its path alone.
            'elsewhere': (lambda entry: entry.replace('https://downloads.watchmy.media/apt', 'https://downloads.example/apt'),
                          lambda name: True, "doesn't name downloads.watchmy.media"),
            'no fingerprint': (lambda entry: re.sub(r'(?m)^(Signed-By: \S+) .*$', r'\1', entry),
                               lambda name: True, "doesn't name downloads.watchmy.media"),
        }
        for case, (change, which, said) in cases.items():
            with self.subTest(case):
                result, lists = self.lists_from(f'entries-{case.replace(" ", "-")}', change, which)
                self.assertNotEqual(0, result.returncode)
                self.assertIn(said, result.stderr)
                self.assertFalse((lists / 'watchmymedia.sources').exists())
        # The same packages built again with the entry as it was: taken,
        # readable by all (the downloads site serves it) whatever the umask.
        result, lists = self.lists_from('entries-same', lambda entry: entry, lambda name: True, umask=0o077)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(0o644, stat.S_IMODE((lists / 'watchmymedia.sources').stat().st_mode))
        debs = [path for path in self.built_packages() if path.suffix == '.deb']
        self.assertEqual(4, len(debs))
        self.assertEqual(package_test.Package(debs[0]).heads[ENTRY],
                         (lists / 'watchmymedia.sources').read_bytes())

    def test_a_pre_release_attaches_packages_under_names_github_keeps_and_no_lists(self):
        result = self.release('v1.7.0-rc.1', 'pre-release')
        self.assertEqual(0, result.returncode, result.stderr)
        out = self.dir / 'pre-release'
        # nfpm names them 1.7.0~rc.1, and GitHub would turn the "~" into ".".
        # No install script either: it installs from the repositories.
        self.assertEqual({f'{package}_1.7.0.rc.1_{arch}.deb' for package in PACKAGES for arch in ARCHES}
                         | {f'{package}-1.7.0.rc.1-1.{rpm_arch}.rpm' for package in PACKAGES for rpm_arch in ARCHES.values()},
                         {path.name for path in out.iterdir()})
        for path in out.iterdir():
            package = package_test.Package(path)
            # Inside, the version still sorts before 1.7.0.
            self.assertEqual('1.7.0~rc.1', package.version)
            if package.kind == 'rpm':
                self.assertEqual(self.signer, package.signer)
        self.assertIn('no repository lists are written', result.stdout)

    def test_a_package_signed_by_a_key_the_repositories_do_not_hold_is_not_attached(self):
        # The throwaway subkey signs, and the check is against the real key.
        result = self.release('v1.7.0', 'other-key', LINUX_REPOSITORY_KEY=None)
        self.assertNotEqual(0, result.returncode)
        self.assertIn('is not signed by a key in', result.stderr)
        self.assertIn('NOKEY', result.stderr)
        self.assertEqual([], list((self.dir / 'other-key').iterdir()))

    def test_the_signer_is_read_from_the_package_whatever_rpm_calls_the_key(self):
        # rpm 4 prints the signing subkey's id and rpm 6 the key's own
        # fingerprint, so which subkey signed is read from the package.
        built = self.dir / 'signers'
        build = package_test.build.build
        binaries, ffmpeg = self.dir / 'binaries', self.dir / 'ffmpeg'
        one = {'arches': ('amd64',), 'packages': ('watchmymedia',)}
        (signed,) = build('v1.7.0', binaries, ffmpeg, built / 'signed', formats=('rpm',),
                          signing_key=self.key / 'secret.asc', signing_key_id=self.signer, **one)
        (unsigned,) = build('v1.7.0', binaries, ffmpeg, built / 'unsigned', formats=('rpm',), **one)
        (deb,) = build('v1.7.0', binaries, ffmpeg, built / 'deb', formats=('deb',), **one)
        self.assertEqual(self.signer, signer.signer(signed))
        self.assertIsNone(signer.signer(unsigned))
        run = lambda path: subprocess.run(['python3', '-I', str(HERE / 'signer.py'), str(path)], capture_output=True, text=True)
        self.assertEqual((0, self.signer + '\n'), (run(signed).returncode, run(signed).stdout))
        self.assertEqual((0, '\n'), (run(unsigned).returncode, run(unsigned).stdout))
        for other in (deb, self.dir / 'no-such.rpm'):
            self.assertNotEqual(0, run(other).returncode)
        # The key rpm names is the primary key on rpm 6 and the subkey on rpm 4: never relied on.
        primary = [package_test.openpgp_fingerprint(body) for tag, body in package_test.openpgp_packets(
            package_test.build.dearmor((self.key / 'public.asc').read_text())) if tag == 6][0]
        self.assertNotEqual(primary[-16:], self.signer)

    def test_an_unsigned_package_is_not_attached(self):
        # rpmkeys exits 0 for a package with no signature, so release.sh asks
        # for a signature rpm found good. nfpm leaves a package unsigned when
        # the key file it is given is empty of keys, which the script refuses.
        script = (HERE / 'release.sh').read_text()
        self.assertIn("grep -Eiq '^ *Header .*signature, key .*: OK$'", script)
        reads = 'python3 -I "$here/signer.py" "$rpm"'
        self.assertLess(script.index("grep -Eiq '^ *Header"), script.index(reads))
        self.assertLess(script.index(reads), script.index('"$out/'))

    def test_what_is_missing_stops_it_before_anything_is_built(self):
        cases = (
            ('v1.7.0', {'LINUX_SIGNING_KEY': None}, "LINUX_SIGNING_KEY should name the file"),
            ('v1.7.0', {'LINUX_SIGNING_KEY': str(self.dir / 'no-such.key')}, "LINUX_SIGNING_KEY should name the file"),
            ('v1.7.0', {'LINUX_SIGNING_KEY_ID': None}, 'LINUX_SIGNING_KEY_ID should be'),
            ('v1.7.0', {'LINUX_SIGNING_KEY_ID': self.signer[:8]}, 'LINUX_SIGNING_KEY_ID should be'),
            ('v1.7.0', {'LINUX_REPOSITORY_KEY': str(self.dir / 'no-such.asc')}, 'is missing'),
            ('v1.7.1', {}, 'watchmymedia-v1.7.1-linux-amd64.tar.gz is missing'),
            ('1.7.0', {}, 'is not a release tag'),
            ('v1.7.0-3-gabc1234', {}, 'is not a release tag'),
        )
        for index, (tag, env, message) in enumerate(cases):
            with self.subTest(tag=tag, env=sorted(env)):
                result = self.release(tag, f'missing-{index}', **env)
                self.assertNotEqual(0, result.returncode)
                self.assertIn(message, result.stderr)
                out = self.dir / f'missing-{index}'
                self.assertEqual([], list(out.iterdir()) if out.exists() else [])
        # A key whose id is not the one named signs nothing.
        result = self.release('v1.7.0', 'other-id', LINUX_SIGNING_KEY_ID='0123456789ABCDEF')
        self.assertNotEqual(0, result.returncode)
        self.assertEqual([], list((self.dir / 'other-id').iterdir()))
        # A folder that already holds something is left alone.
        (self.dir / 'taken').mkdir()
        (self.dir / 'taken/earlier.txt').write_text('x')
        result = self.release('v1.7.0', 'taken')
        self.assertNotEqual(0, result.returncode)
        self.assertIn('is not empty', result.stderr)

    def test_the_lists_need_one_package_of_each_kind(self):
        empty = self.dir / 'no-packages'
        empty.mkdir()
        result = subprocess.run([str(HERE / 'repository.sh'), str(empty), str(self.dir / 'no-lists')],
                                capture_output=True, text=True)
        self.assertNotEqual(0, result.returncode)
        self.assertIn('expected one', result.stderr)


class ScriptsTest(unittest.TestCase):
    def test_the_scripts_never_print_a_key_and_never_sign_the_lists(self):
        for name in ('release.sh', 'repository.sh'):
            script = (HERE / name).read_text()
            self.assertIn('set -eu\n', script, name)
            self.assertNotIn('set -x', script, name)
            self.assertNotRegex(script, r'(cat|echo|printf)[^\n|]*\$\{?LINUX_SIGNING_KEY\}?"? *$', name)
            # The lists' key is the maintainers', and is never in this repository.
            for marker in ('gpg ', 'InRelease', 'Release.gpg', 'repomd.xml.asc', 'LINUX_REPO_SIGNING_KEY'):
                self.assertNotIn(marker, script, f'{name}: {marker}')


if __name__ == '__main__':
    unittest.main()
