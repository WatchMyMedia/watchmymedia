"""What is in the Linux packages: paths, modes, config files, scripts, versions.

The tests build real packages with the pinned nfpm from stand-in files, so
they run in seconds anywhere, and read the .deb and the .rpm themselves, so
they need neither dpkg nor rpm. With WMM_LINUX_SMOKE naming the folder
`make linux-smoke-packages` filled (build/linux-smoke), the same checks also
run on those packages, which hold the real server and ffmpeg.

  python3 -I -m unittest discover -s deploy/linux -p '*_test.py'
"""
import base64
import gzip
import hashlib
import importlib.util
import io
import os
import pathlib
import re
import shutil
import struct
import subprocess
import tarfile
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parents[1]

_spec = importlib.util.spec_from_file_location('linux_build', HERE / 'build.py')
build = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(build)



def stand_in_key(text):
    """An armored file of one key packet, version 4, holding text: not a key
    anything verifies with, but one whose fingerprint can be read."""
    body = b'\x04' + text
    packet = b'\x99' + len(body).to_bytes(2, 'big') + body
    return ('-----BEGIN PGP PUBLIC KEY BLOCK-----\n'
            'Comment: a stand-in for tests\n'
            '\n'
            + base64.b64encode(packet).decode() + '\n'
            '=AAAA\n'
            '-----END PGP PUBLIC KEY BLOCK-----\n')


STAND_IN_KEY = stand_in_key(b'stand-in public key for the package tests')

SERVER, WORKER = 'watchmymedia', 'watchmymedia-worker'
# path: (mode, owner, group), in both formats. The worker's package holds the
# program, its ffmpeg and the worker's service, and nothing that starts or
# names a server.
FILES = {
    SERVER: {
        '/usr/lib/watchmymedia/watchmymedia': (0o755, 'root', 'root'),
        '/usr/lib/watchmymedia/ffmpeg': (0o755, 'root', 'root'),
        '/usr/lib/watchmymedia/ffprobe': (0o755, 'root', 'root'),
        '/usr/lib/watchmymedia/VERSION': (0o644, 'root', 'root'),
        '/usr/bin/watchmymedia': (0o755, 'root', 'root'),
        '/usr/lib/systemd/system/watchmymedia.service': (0o644, 'root', 'root'),
        '/usr/lib/systemd/system/watchmymedia-worker.service': (0o644, 'root', 'root'),
        '/usr/lib/sysusers.d/watchmymedia.conf': (0o644, 'root', 'root'),
        # It can hold keys: root writes it, the service reads it, nobody else does.
        '/etc/watchmymedia/config.yaml': (0o640, 'root', 'watchmymedia'),
        # The worker's settings can hold a workers key, so they are read alike.
        '/etc/watchmymedia/worker.env': (0o640, 'root', 'watchmymedia'),
        '/usr/lib/firewalld/services/watchmymedia.xml': (0o644, 'root', 'root'),
        '/usr/share/doc/watchmymedia/LICENSE': (0o644, 'root', 'root'),
        '/usr/share/doc/watchmymedia/FFMPEG-LICENSE.md': (0o644, 'root', 'root'),
    },
    WORKER: {
        '/usr/lib/watchmymedia/watchmymedia': (0o755, 'root', 'root'),
        '/usr/lib/watchmymedia/ffmpeg': (0o755, 'root', 'root'),
        '/usr/lib/watchmymedia/ffprobe': (0o755, 'root', 'root'),
        '/usr/lib/watchmymedia/VERSION': (0o644, 'root', 'root'),
        '/usr/lib/systemd/system/watchmymedia-worker.service': (0o644, 'root', 'root'),
        # What keeps the worker at its server's version.
        '/usr/lib/systemd/system/watchmymedia-worker-update.path': (0o644, 'root', 'root'),
        '/usr/lib/systemd/system/watchmymedia-worker-update.service': (0o644, 'root', 'root'),
        '/usr/lib/watchmymedia/update-worker': (0o755, 'root', 'root'),
        # What has it leave its server.
        '/usr/lib/watchmymedia/leave-worker': (0o755, 'root', 'root'),
        '/usr/lib/sysusers.d/watchmymedia-worker.conf': (0o644, 'root', 'root'),
        # In a folder of its own, so the two packages share no config file.
        '/etc/watchmymedia-worker/worker.env': (0o640, 'root', 'watchmymedia-worker'),
        '/usr/share/doc/watchmymedia-worker/LICENSE': (0o644, 'root', 'root'),
        '/usr/share/doc/watchmymedia-worker/FFMPEG-LICENSE.md': (0o644, 'root', 'root'),
    },
}
ONLY = {
    (SERVER, 'deb'): {'/etc/ufw/applications.d/watchmymedia': (0o644, 'root', 'root')},
    (SERVER, 'rpm'): {},
    # What keeps the system's own upgrades off the worker: only its update
    # unit moves it. Not config files, so each version brings its own.
    (WORKER, 'deb'): {'/etc/apt/preferences.d/watchmymedia-worker.pref': (0o644, 'root', 'root')},
    (WORKER, 'rpm'): {'/etc/dnf/repos.override.d/50-watchmymedia-worker.repo': (0o644, 'root', 'root')},
}
REPOSITORY = {
    'deb': {'/etc/apt/sources.list.d/watchmymedia.sources': (0o644, 'root', 'root'),
            # A copy outside /etc, which the install puts back where dpkg won't.
            '/usr/share/watchmymedia/watchmymedia.sources': (0o644, 'root', 'root'),
            '/usr/share/keyrings/watchmymedia-archive-keyring.gpg': (0o644, 'root', 'root')},
    'rpm': {'/etc/yum.repos.d/watchmymedia.repo': (0o644, 'root', 'root'),
            '/etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia': (0o644, 'root', 'root')},
}
# Marked as config, so an update keeps a person's changes.
CONFIG = {
    (SERVER, 'deb'): {'/etc/watchmymedia/config.yaml', '/etc/watchmymedia/worker.env', '/etc/ufw/applications.d/watchmymedia'},
    (SERVER, 'rpm'): {'/etc/watchmymedia/config.yaml', '/etc/watchmymedia/worker.env'},
    (WORKER, 'deb'): {'/etc/watchmymedia-worker/worker.env'},
    (WORKER, 'rpm'): {'/etc/watchmymedia-worker/worker.env'},
}
# The folders an .rpm owns, which rpm removes with it: only its own.
FOLDERS = {
    SERVER: {'/usr/lib/watchmymedia', '/etc/watchmymedia', '/usr/share/doc/watchmymedia'},
    WORKER: {'/usr/lib/watchmymedia', '/etc/watchmymedia-worker', '/usr/share/doc/watchmymedia-worker'},
}
# What each package conflicts with: the other, so a machine has one of them.
CONFLICTS = {SERVER: [WORKER], WORKER: [SERVER]}
REPOSITORY_CONFIG = {
    'deb': {'/etc/apt/sources.list.d/watchmymedia.sources'},
    'rpm': {'/etc/yum.repos.d/watchmymedia.repo'},
}
# The apt entry the packages carried before it named the key by its
# fingerprints, as every release from v1.7.0 brought it.
OLDER_ENTRY = """# WatchMyMedia's apt repository, added by the watchmymedia package so that
# updates arrive with the system's other updates.
# To stop using it, add a line "Enabled: no" below; updates keep the change.
Types: deb
URIs: https://downloads.watchmy.media/apt
Suites: stable
Components: main
Architectures: amd64 arm64
Signed-By: /usr/share/keyrings/watchmymedia-archive-keyring.gpg
"""
SCRIPTS = {'preinstall': ('preinst', 1023), 'postinstall': ('postinst', 1024),
           'preremove': ('prerm', 1025), 'postremove': ('postrm', 1026)}
ELF_MACHINE = {'amd64': 62, 'arm64': 183}

# The repositories' public key, which the packages carry. The user made the
# key on 2026-11-18 and keeps its secret parts: the primary key only
# certifies, and each of its two subkeys signs one thing.
REPOSITORY_KEY = HERE / 'repository-key.asc'
KEY_IDENTITY = 'Eldwick Software (WatchMyMedia packages) <eldwicksoftware@gmail.com>'
KEY_FINGERPRINT = '3C3CE93DA59EBE83C4B3ED24CB959CFB56BCDBB9'
RPM_SUBKEY = '0F6C201014F06FD2CEF33155BD64FACE28C2EF71'    # signs the .rpm files
LISTS_SUBKEY = '9F8C7D9F8D7CA28E48A61C3E844C814C2E1CB935'  # signs the apt and dnf lists


def unzstd(data):
    """zstd data unpacked, with Python 3.14's module or the zstd command."""
    try:
        from compression import zstd
        return zstd.decompress(data)
    except ImportError:
        pass
    if not shutil.which('zstd'):
        raise unittest.SkipTest('reading a .deb needs Python 3.14 or the zstd command')
    return subprocess.run(['zstd', '-dc'], input=data, capture_output=True, check=True).stdout


openpgp_packets = build.openpgp_packets
openpgp_fingerprint = build.openpgp_fingerprint


def openpgp_subpackets(body):
    """A version 4 signature's subpackets, hashed and unhashed, as {type: data}."""
    if body[0] != 4:
        raise ValueError(f'a version {body[0]} signature, not 4')
    found, at = {}, 4
    for _ in range(2):
        end = at + 2 + int.from_bytes(body[at:at + 2], 'big')
        at += 2
        while at < end:
            length = body[at]
            at += 1
            if 192 <= length < 255:
                length = ((length - 192) << 8) + body[at] + 192
                at += 1
            elif length == 255:
                length = int.from_bytes(body[at:at + 4], 'big')
                at += 4
            found[body[at] & 0x7f] = body[at + 1:at + length]
            at += length
    return found


def openpgp_signer(signature):
    """The id of the key that made a signature: the last 16 hex digits of its fingerprint."""
    (tag, body), = openpgp_packets(signature)
    if tag != 2:
        raise ValueError('not a signature')
    subpackets = openpgp_subpackets(body)
    # 33 is the signer's fingerprint after a version byte, 16 its key id.
    return (subpackets[33][-8:] if 33 in subpackets else subpackets[16]).hex().upper()


class Package:
    """What both formats can say about themselves, read from the file."""

    def __init__(self, path):
        self.path = pathlib.Path(path)
        self.kind = self.path.suffix[1:]
        self.files = {}     # path: (mode, owner, group)
        self.sizes = {}     # path: bytes
        self.folders = set()
        self.config = set()
        self.scripts = {}   # preinstall, ...: text
        self.heads = {}     # path: its first 8 KiB (.deb only)
        (self._read_deb if self.kind == 'deb' else self._read_rpm)()

    # A .deb is an ar archive of debian-binary, control.tar.gz and data.tar.zst.
    def _read_deb(self):
        members = {}
        with self.path.open('rb') as archive:
            if archive.read(8) != b'!<arch>\n':
                raise ValueError(f'{self.path.name} is not an ar archive')
            while len(header := archive.read(60)) == 60:
                size = int(header[48:58])
                members[header[:16].decode().strip().rstrip('/')] = archive.read(size)
                archive.seek(size % 2, 1)
        self.members = list(members)
        control = {}
        with tarfile.open(fileobj=io.BytesIO(gzip.decompress(members['control.tar.gz']))) as tar:
            for member in tar:
                if member.isfile():
                    control[member.name.removeprefix('./')] = tar.extractfile(member).read().decode()
        self.fields = dict(re.findall(r'(?m)^([A-Z][\w-]*): (.*)$', control['control']))
        self.name, self.version, self.arch = (self.fields[key] for key in ('Package', 'Version', 'Architecture'))
        self.release = ''
        self.config = set(control.get('conffiles', '').split())
        self.scripts = {name: control[deb] for name, (deb, _) in SCRIPTS.items() if deb in control}
        self.recommends = [item.strip() for item in self.fields.get('Recommends', '').split(',') if item.strip()]
        self.depends = [item.strip() for item in self.fields.get('Depends', '').split(',') if item.strip()]
        self.conflicts = [item.strip() for item in self.fields.get('Conflicts', '').split(',') if item.strip()]
        self.signed = any(name.startswith('_gpg') for name in members)
        with tarfile.open(fileobj=io.BytesIO(unzstd(members['data.tar.zst']))) as tar:
            for member in tar:
                path = '/' + member.name.removeprefix('./').strip('/')
                if member.isdir():
                    self.folders.add(path)
                elif member.isfile():
                    self.files[path] = (member.mode, member.uname, member.gname)
                    self.sizes[path] = member.size
                    # Whole for the scripts, the start of the programs.
                    self.heads[path] = tar.extractfile(member).read(32768)
                else:
                    raise ValueError(f'{path} is neither a file nor a folder')

    # An .rpm is a lead, a signature header and a header that lists every
    # file with its mode, owner and flags; the payload is not needed.
    def _read_rpm(self):
        data = self.path.read_bytes()
        if data[:4] != b'\xed\xab\xee\xdb':
            raise ValueError(f'{self.path.name} is not an rpm')
        signature, end = self._header(data, 96)
        header, _ = self._header(data, end + (-end) % 8)
        self.signature_tags = set(signature)
        # A signature over the header (RSA 268, DSA 267) or over header and payload (1002, 1005).
        self.signed = bool(self.signature_tags & {267, 268, 1002, 1005})
        self.signer = openpgp_signer(signature[268]) if 268 in signature else None
        self.name, self.version, self.release, self.arch = (header[tag] for tag in (1000, 1001, 1002, 1022))
        self.fields = {'Vendor': header.get(1011, ''), 'License': header.get(1014, ''),
                       'Packager': header.get(1015, ''), 'Homepage': header.get(1020, ''),
                       'Summary': header.get(1004, ''), 'Compressor': header.get(1125, '')}
        self.recommends = list(header.get(5046, []))
        self.conflicts = list(header.get(1054, []))
        self.depends = [f'{name} {version}'.strip() for name, version in
                        zip(header.get(1049, []), header.get(1050, []))]
        self.scripts = {name: header[tag] for name, (_, tag) in SCRIPTS.items() if tag in header}
        folders = header[1118]
        for index, base in enumerate(header[1117]):
            path = folders[header[1116][index]] + base
            mode, flags = header[1030][index] & 0xffff, header[1037][index]
            if mode & 0o170000 == 0o040000:
                self.folders.add(path)
                continue
            self.files[path] = (mode & 0o7777, header[1039][index], header[1040][index])
            self.sizes[path] = header[1028][index]
            if flags & 1:  # RPMFILE_CONFIG; 16 is RPMFILE_NOREPLACE
                self.config.add(path)
                if not flags & 16:
                    raise ValueError(f'{path} is config without noreplace: an update would overwrite it')

    @staticmethod
    def _header(data, start):
        if data[start:start + 3] != b'\x8e\xad\xe8':
            raise ValueError('no rpm header where one should be')
        count, size = struct.unpack('>II', data[start + 8:start + 16])
        store = start + 16 + 16 * count
        tags = {}
        for index in range(count):
            tag, kind, offset, number = struct.unpack('>IIII', data[start + 16 + 16 * index:start + 32 + 16 * index])
            at = store + offset
            if kind == 3:
                tags[tag] = struct.unpack(f'>{number}H', data[at:at + 2 * number])
            elif kind == 4:
                tags[tag] = struct.unpack(f'>{number}I', data[at:at + 4 * number])
            elif kind in (6, 9):
                tags[tag] = data[at:data.index(b'\0', at)].decode()
            elif kind == 8:
                strings = []
                for _ in range(number):
                    end = data.index(b'\0', at)
                    strings.append(data[at:end].decode())
                    at = end + 1
                tags[tag] = strings
            elif kind == 7:
                tags[tag] = data[at:at + number]
        return tags, store + size


def stand_ins(folder):
    """Small files where the server and ffmpeg go, for both architectures."""
    folder = pathlib.Path(folder)
    for arch in build.ARCHES:
        (folder / 'binaries' / arch).mkdir(parents=True)
        (folder / 'binaries' / arch / 'watchmymedia').write_text(f'stand-in server for {arch}\n')
        tools = folder / 'ffmpeg' / f'linux-{arch}'
        tools.mkdir(parents=True)
        for name in ('ffmpeg', 'ffprobe'):
            (tools / name).write_text(f'stand-in {name} for {arch}\n')
        (tools / 'VERSION').write_text(f'jellyfin-ffmpeg stand-in (linux-{arch})\n')
    return folder / 'binaries', folder / 'ffmpeg'


def read_packages(paths):
    """Packages by (name, kind, arch), read from their files."""
    found = {}
    for path in paths:
        package = Package(path)
        arch = next(arch for arch, rpm in build.ARCHES.items() if package.arch in (arch, rpm))
        found[package.name, package.kind, arch] = package
    return found


def filled(name, package, kind=None):
    """A file build.py fills in, as it is in the package."""
    return build.fill((HERE / name).read_text(), package, kind, name)


class Checks:
    """Checks shared by the stand-in packages and the ones built for the smoke test."""

    def check_package(self, package, name, kind, arch, repository, armored=None):
        with self.subTest(package=package.path.name):
            self.assertEqual(name, package.name)
            self.assertEqual(arch if kind == 'deb' else build.ARCHES[arch], package.arch)
            # Each conflicts with the other, both ways and in both formats.
            self.assertEqual(CONFLICTS[name], package.conflicts)

            expected = dict(FILES[name], **ONLY[name, kind], **(REPOSITORY[kind] if repository else {}))
            self.assertEqual(expected, package.files)
            # The package owns neither the data nor the cache, so removing it leaves them.
            for path in list(package.files) + list(package.folders):
                self.assertFalse(path.startswith('/var'), path)
            if kind == 'rpm':
                # Only folders of its own: rpm removes the folders a package owns.
                self.assertEqual(FOLDERS[name], package.folders)
            self.assertEqual(CONFIG[name, kind] | (REPOSITORY_CONFIG[kind] if repository else set()), package.config)

            for script in SCRIPTS:
                self.assertEqual(filled(f'scripts/{script}.sh', name).strip(), package.scripts[script].strip(), script)
            if kind == 'deb':
                self.assertEqual(['libva2', 'libva-drm2', 'libdrm2', 'acl'], package.recommends)
                self.assertEqual(['libc6 (>= 2.28)'], package.depends)
                self.assertEqual('Eldwick Software <eldwicksoftware@gmail.com>', package.fields['Maintainer'])
                self.assertEqual('https://watchmy.media', package.fields['Homepage'])
                self.assertEqual(['debian-binary', 'control.tar.gz', 'data.tar.zst'], package.members)
                # apt trusts the repository's signed list, not a signature in the file.
                self.assertFalse(package.signed)
                self.check_deb_files(package, name, kind, repository, armored)
            else:
                self.assertEqual(['libva', 'libdrm', 'acl'], package.recommends)
                self.assertIn('glibc 2.28', package.depends)
                if name == WORKER:
                    # update-worker installs a version from WatchMyMedia's
                    # repository alone, and reads Fedora's too only once dnf
                    # says nothing there provides what it requires: a new
                    # requirement is a choice, made here.
                    self.assertEqual(['glibc 2.28'], [item for item in package.depends
                                                      if not item.startswith('rpmlib(')])
                self.assertEqual('Eldwick Software', package.fields['Vendor'])
                self.assertEqual('AGPL-3.0-only', package.fields['License'])
                self.assertEqual('zstd', package.fields['Compressor'])
                self.assertEqual('1', package.release)
                summary = {SERVER: 'Media server for your movies, TV shows, live TV and recordings',
                           WORKER: 'Transcoding worker for a WatchMyMedia server on another machine'}
                self.assertEqual(summary[name], package.fields['Summary'])

    def check_deb_files(self, package, name, kind, repository, armored):
        text = {path: head.decode(errors='replace') for path, head in package.heads.items()}
        if name == SERVER:
            wrapper = text['/usr/bin/watchmymedia']
            self.assertTrue(wrapper.startswith('#!/bin/sh\n'))
            self.assertIn(f': "${{WATCHMYMEDIA_INSTALL:={kind}}}"', wrapper)
            self.assertNotIn('@INSTALL@', wrapper)
            self.assertNotIn('build.py', wrapper)
            self.assertTrue(text['/etc/watchmymedia/config.yaml'].startswith(build.CONFIG_HEADER[:200]))
            self.assertEqual((HERE / 'watchmymedia.service').read_text(),
                             text['/usr/lib/systemd/system/watchmymedia.service'])
        unit = text['/usr/lib/systemd/system/watchmymedia-worker.service']
        self.assertEqual(filled('watchmymedia-worker.service', name, kind), unit)
        # The worker's own account in both packages, and how it was installed.
        self.assertIn('\nUser=watchmymedia-worker\nGroup=watchmymedia-worker\n', unit)
        self.assertIn(f'\nEnvironment=WATCHMYMEDIA_INSTALL={kind}\n', unit)
        self.assertNotIn('build.py', unit)
        account = text[f'/usr/lib/sysusers.d/{name}.conf']
        self.assertEqual(filled('sysusers.conf', name), account)
        self.assertEqual([SERVER, WORKER] if name == SERVER else [WORKER], re.findall(r'(?m)^u (\S+) ', account))
        self.assertEqual((HERE / 'worker.env').read_text(), text[f'/etc/{name}/worker.env'])
        if name == WORKER:
            for unit in ('watchmymedia-worker-update.path', 'watchmymedia-worker-update.service'):
                self.assertEqual((HERE / unit).read_text(), text[f'/usr/lib/systemd/system/{unit}'])
            self.assertEqual((HERE / 'update-worker.sh').read_text(), text['/usr/lib/watchmymedia/update-worker'])
            self.assertEqual((HERE / 'leave-worker.sh').read_text(), text['/usr/lib/watchmymedia/leave-worker'])
            # apt keeps it on the version it is: the one dpkg has for the package.
            pin = text['/etc/apt/preferences.d/watchmymedia-worker.pref']
            # Its own version first, then every other, so that an admin's
            # pin on the whole repository never reaches the worker.
            records = [[line for line in record.splitlines() if not line.startswith('Explanation: ')]
                       for record in pin.strip().split('\n\n')]
            self.assertEqual([['Package: watchmymedia-worker', f'Pin: version {package.version}', 'Pin-Priority: 1001'],
                              ['Package: watchmymedia-worker', 'Pin: version *', 'Pin-Priority: 100']], records)
            # Nothing but pin records, one blank line between two.
            self.assertFalse([line for line in pin.splitlines() if line and not line.startswith(
                ('Explanation: ', 'Package: ', 'Pin: ', 'Pin-Priority: '))], pin)
            self.assertNotIn('\n\n\n', pin)
        if repository and armored:
            keyring = build.dearmor(armored)
            self.assertEqual(keyring, package.heads['/usr/share/keyrings/watchmymedia-archive-keyring.gpg'])
            # apt trusts the keys for this repository alone, named by their fingerprints.
            entry = text['/etc/apt/sources.list.d/watchmymedia.sources']
            self.assertEqual(build.apt_entry(keyring), entry)
            self.assertEqual(entry, text['/usr/share/watchmymedia/watchmymedia.sources'])
            self.assertIn('\nSigned-By: /usr/share/keyrings/watchmymedia-archive-keyring.gpg '
                          + ' '.join(build.fingerprints(keyring)) + '\n', entry)

    def check_same_files(self, deb, rpm):
        """The .rpm's payload is not read here, so its files have to be the size of the .deb's.

        (The wrapper and the worker's service differ in one word, deb or rpm,
        of the same length.)
        """
        self.assertEqual(deb.name, rpm.name)
        for path in FILES[deb.name]:
            self.assertEqual(deb.sizes[path], rpm.sizes[path], path)


class PackageContentsTest(Checks, unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.tmp = tempfile.TemporaryDirectory()
        cls.dir = pathlib.Path(cls.tmp.name)
        cls.binaries, cls.ffmpeg = stand_ins(cls.dir)

    @classmethod
    def tearDownClass(cls):
        cls.tmp.cleanup()

    def build(self, version, out, **options):
        paths = build.build(version, self.binaries, self.ffmpeg, self.dir / out, **options)
        return read_packages(paths)

    def test_a_release_build_has_everything_in_its_place(self):
        # With the repositories' key, as `make linux-packages` builds.
        armored = REPOSITORY_KEY.read_text()
        packages = self.build('v1.7.0', 'release', repository_key=REPOSITORY_KEY)
        self.assertEqual({'watchmymedia_1.7.0_amd64.deb', 'watchmymedia_1.7.0_arm64.deb',
                          'watchmymedia-1.7.0-1.x86_64.rpm', 'watchmymedia-1.7.0-1.aarch64.rpm',
                          'watchmymedia-worker_1.7.0_amd64.deb', 'watchmymedia-worker_1.7.0_arm64.deb',
                          'watchmymedia-worker-1.7.0-1.x86_64.rpm', 'watchmymedia-worker-1.7.0-1.aarch64.rpm'},
                         {package.path.name for package in packages.values()})
        for (name, kind, arch), package in packages.items():
            self.assertEqual('1.7.0', package.version)
            self.check_package(package, name, kind, arch, repository=True, armored=armored)
        for name, arch in ((name, arch) for name in FILES for arch in build.ARCHES):
            self.check_same_files(packages[name, 'deb', arch], packages[name, 'rpm', arch])
            # Each package holds its own architecture's files, the same program in both.
            self.assertEqual(f'stand-in server for {arch}\n'.encode(),
                             packages[name, 'deb', arch].heads['/usr/lib/watchmymedia/watchmymedia'])
            self.assertEqual(f'jellyfin-ffmpeg stand-in (linux-{arch})\n'.encode(),
                             packages[name, 'deb', arch].heads['/usr/lib/watchmymedia/VERSION'])

    def test_a_build_without_the_key_has_no_repository_entry(self):
        packages = self.build('v1.7.0', 'plain')
        self.assertEqual(8, len(packages))
        for (name, kind, arch), package in packages.items():
            self.check_package(package, name, kind, arch, repository=False)
            for path in REPOSITORY[kind]:
                self.assertNotIn(path, package.files)
            self.assertFalse(package.signed)

    def test_the_worker_package_starts_no_server(self):
        # The program, its ffmpeg and the worker's service: nothing that
        # starts the server, holds its settings or opens its port.
        packages = self.build('v1.7.0', 'worker', packages=(WORKER,), arches=('amd64',),
                              repository_key=REPOSITORY_KEY)
        self.assertEqual({(WORKER, 'deb', 'amd64'), (WORKER, 'rpm', 'amd64')}, set(packages))
        for package in packages.values():
            for path in ('/usr/bin/watchmymedia', '/usr/lib/systemd/system/watchmymedia.service',
                         '/etc/watchmymedia/config.yaml', '/usr/lib/firewalld/services/watchmymedia.xml',
                         '/etc/ufw/applications.d/watchmymedia', '/usr/lib/sysusers.d/watchmymedia.conf'):
                self.assertNotIn(path, package.files)
            self.assertEqual([SERVER], package.conflicts)
        deb = packages[WORKER, 'deb', 'amd64']
        self.assertFalse([path for path in deb.files if path.startswith('/etc/watchmymedia/')])
        unit = deb.heads['/usr/lib/systemd/system/watchmymedia-worker.service'].decode()
        self.assertIn('\nEnvironmentFile=/etc/watchmymedia-worker/worker.env\n', unit)
        self.assertIn('\nExecStart=/usr/lib/watchmymedia/watchmymedia worker\n', unit)
        self.assertIn('\nUser=watchmymedia-worker\n', unit)
        # The key is its own, kept where only its account reads it.
        self.assertIn('\nEnvironment=WATCHMYMEDIA_WORKER_DIR=/var/lib/watchmymedia-worker\n', unit)
        self.assertIn('\nStateDirectory=watchmymedia-worker\nStateDirectoryMode=0700\n', unit)
        # Its scripts are the shared ones, for the worker's package: what they
        # do for it is in test_the_workers_package_turns_the_worker_on_and_touches_no_server.
        for script in ('postinstall', 'preremove', 'postremove'):
            self.assertIn('\npackage=watchmymedia-worker\n', deb.scripts[script])

    def test_one_package_can_be_built_alone_and_leaves_the_others_in_the_folder(self):
        both = self.build('v1.7.0', 'alone', arches=('amd64',))
        again = self.build('v1.7.1', 'alone', arches=('amd64',), packages=(WORKER,))
        self.assertEqual({(WORKER, 'deb', 'amd64'), (WORKER, 'rpm', 'amd64')}, set(again))
        left = {path.name for path in (self.dir / 'alone').iterdir()}
        # The server's 1.7.0 stays; the worker's 1.7.0 gave way to 1.7.1.
        self.assertEqual({both[SERVER, 'deb', 'amd64'].path.name, both[SERVER, 'rpm', 'amd64'].path.name,
                          'watchmymedia-worker_1.7.1_amd64.deb', 'watchmymedia-worker-1.7.1-1.x86_64.rpm'}, left)
        with self.assertRaises(ValueError):
            self.build('v1.7.0', 'unknown', arches=('amd64',), packages=('watchmymedia-server',))

    def test_versions_sort_as_releases_do(self):
        # What nfpm is given, and what it writes in each format.
        cases = (
            ('v1.7.0', '1.7.0', '1.7.0'),
            # A pre-release sorts before its release in both formats.
            ('v1.7.0-rc.1', '1.7.0-rc.1', '1.7.0~rc.1'),
            ('v1.7.0-beta.2', '1.7.0-beta.2', '1.7.0~beta.2'),
            # A build between tags is newer than the tag it follows.
            ('v1.6.1-27-g9430ce5', '1.6.1+27.g9430ce5', '1.6.1+27.g9430ce5'),
            ('v1.6.1-27-g9430ce5-dirty', '1.6.1+27.g9430ce5.dirty', '1.6.1+27.g9430ce5.dirty'),
            ('v1.7.0-rc.1-3-gabcdef0', '1.7.0-rc.1+3.gabcdef0', '1.7.0~rc.1+3.gabcdef0'),
            ('v1.7.0-dirty', '1.7.0+dirty', '1.7.0+dirty'),
            # A checkout without tags, as CI's is.
            ('9430ce5', '0.0.0+9430ce5', '0.0.0+9430ce5'),
            ('dev', '0.0.0+dev', '0.0.0+dev'),
        )
        for tag, given, written in cases:
            with self.subTest(tag=tag):
                self.assertEqual(given, build.package_version(tag))
                packages = self.build(tag, 'versions-' + tag, arches=('amd64',))
                self.assertEqual(written, build.deb_version(tag))
                for name in FILES:
                    deb, rpm = packages[name, 'deb', 'amd64'], packages[name, 'rpm', 'amd64']
                    self.assertEqual(written, deb.version)
                    if name == WORKER:
                        self.assertIn(f'\nPin: version {written}\n',
                                      deb.heads['/etc/apt/preferences.d/watchmymedia-worker.pref'].decode())
                    self.assertEqual(f'{name}_{written}_amd64.deb', deb.path.name)
                    self.assertEqual((written, '1'), (rpm.version, rpm.release))
                    self.assertEqual(f'{name}-{written}-1.x86_64.rpm', rpm.path.name)

    def test_the_rpm_is_signed_by_the_subkey_that_is_named(self):
        if not shutil.which('gpg'):
            self.skipTest('making a throwaway key needs gpg')
        key = self.dir / 'key'
        subprocess.run([str(HERE / 'throwaway-key.sh'), str(key)], check=True, capture_output=True)
        armored = (key / 'public.asc').read_text()
        # The throwaway key is shaped like the real one: a primary key and two signing subkeys.
        (_, primary), (_, first), (_, second) = [(tag, openpgp_fingerprint(body)) for tag, body in
                                                 openpgp_packets(build.dearmor(armored)) if tag in (6, 14)]
        self.assertEqual(first[-16:], (key / 'signing-key-id').read_text().strip())
        # What a release is given holds the first subkey's secret part and no other.
        secret = (key / 'secret.asc').read_text()
        listing = subprocess.run(['gpg', '--batch', '--list-packets'], input=secret, capture_output=True, text=True)
        self.assertIn('gnu-dummy', listing.stdout)
        self.assertEqual(1, listing.stdout.count(':secret sub key packet:'))
        self.assertIn('keyid: ' + first[-16:], listing.stdout)
        self.assertNotIn('keyid: ' + second[-16:], listing.stdout)

        packages = self.build('v1.7.0', 'signed', arches=('amd64',), repository_key=REPOSITORY_KEY,
                              signing_key=key / 'secret.asc', signing_key_id=first[-16:])
        for name in FILES:
            rpm, deb = packages[name, 'rpm', 'amd64'], packages[name, 'deb', 'amd64']
            self.assertTrue(rpm.signed)
            # nfpm takes the key's last signing subkey unless it is told which.
            self.assertEqual(first[-16:], rpm.signer)
            self.assertNotIn(rpm.signer, (second[-16:], primary[-16:]))
            self.assertFalse(deb.signed)
            self.check_package(deb, name, 'deb', 'amd64', repository=True, armored=REPOSITORY_KEY.read_text())
        # A key without the subkey's id, or an id without a key, is refused before anything is built.
        for options in ({'signing_key': key / 'secret.asc'}, {'signing_key_id': first[-16:]},
                        {'signing_key': key / 'secret.asc', 'signing_key_id': first}):
            with self.subTest(options=sorted(options)):
                with self.assertRaises(ValueError):
                    self.build('v1.7.0', 'refused', arches=('amd64',), **options)
        # The keyring apt reads is gpg's own binary form of the same key.
        dearmored = subprocess.run(['gpg', '--dearmor'], input=armored.encode(), capture_output=True, check=True)
        self.assertEqual(dearmored.stdout, build.dearmor(armored))

    def test_a_key_file_that_is_not_armored_public_keys_is_refused(self):
        unfinished = STAND_IN_KEY.replace('-----END PGP PUBLIC KEY BLOCK-----\n', '')
        for text in ('', 'not a key', STAND_IN_KEY.replace('PUBLIC', 'PRIVATE'), unfinished,
                     STAND_IN_KEY + 'something else\n', 'something else\n' + STAND_IN_KEY):
            with self.subTest(text=text[:30]):
                with self.assertRaises(ValueError):
                    build.dearmor(text)
        self.assertEqual(b'\x99\x00\x2a\x04stand-in public key for the package tests', build.dearmor(STAND_IN_KEY))
        # A key packet with nothing after its header, or no key at all, has no
        # fingerprint to name in the apt entry.
        for keyring in (b'\x99\x00\x10\x04short', b'\xb4\x00\x02ab'):
            with self.subTest(keyring=keyring):
                with self.assertRaises(ValueError):
                    build.fingerprints(keyring)

    def test_the_key_file_can_hold_more_than_one_key(self):
        # dnf never refreshes a key it already holds for a repository, so a
        # replacement for the lists' signer is a second key in the file. Both
        # packages then carry both: the apt keyring is one key after the other.
        second = stand_in_key(b'a second stand-in key')
        both = STAND_IN_KEY + '\n' + second
        self.assertEqual(build.dearmor(STAND_IN_KEY) + build.dearmor(second), build.dearmor(both))
        # apt's entry names both, so either may sign the lists.
        self.assertEqual(2, len(set(build.fingerprints(build.dearmor(both)))))
        key = self.dir / 'two-keys.asc'
        key.write_text(both)
        packages = self.build('v1.7.0', 'two-keys', arches=('amd64',), repository_key=key)
        for (name, kind, arch), package in packages.items():
            self.check_package(package, name, kind, arch, repository=True, armored=both)
        if shutil.which('gpg'):
            # gpg reads two real keys from one file the same way.
            for name in ('one', 'two'):
                subprocess.run([str(HERE / 'throwaway-key.sh'), str(self.dir / name)], check=True, capture_output=True)
            armored = (self.dir / 'one/public.asc').read_text() + (self.dir / 'two/public.asc').read_text()
            dearmored = subprocess.run(['gpg', '--dearmor'], input=armored.encode(), capture_output=True, check=True)
            self.assertEqual(dearmored.stdout, build.dearmor(armored))
            primaries = [openpgp_fingerprint(body) for tag, body in openpgp_packets(build.dearmor(armored)) if tag == 6]
            self.assertEqual(2, len(set(primaries)))


class SourceFilesTest(unittest.TestCase):
    def test_the_committed_key_is_the_one_the_user_made(self):
        # Every package trusts updates signed by this key, so a change to the
        # file has to be a change someone meant.
        armored = REPOSITORY_KEY.read_text()
        self.assertEqual(1, armored.count('-----BEGIN PGP PUBLIC KEY BLOCK-----'))
        self.assertNotIn('PRIVATE KEY', armored)
        packets = list(openpgp_packets(build.dearmor(armored)))
        # 5 and 7 are a secret key and a secret subkey: only the public half is ever here.
        self.assertFalse([tag for tag, _ in packets if tag in (5, 7)])
        self.assertEqual([KEY_FINGERPRINT], [openpgp_fingerprint(body) for tag, body in packets if tag == 6])
        self.assertEqual([RPM_SUBKEY, LISTS_SUBKEY],
                         [openpgp_fingerprint(body) for tag, body in packets if tag == 14])
        self.assertEqual([KEY_IDENTITY], [body.decode() for tag, body in packets if tag == 13])
        # RSA (algorithm 1) of 4096 bits, each of the three.
        for tag, body in packets:
            if tag in (6, 14):
                self.assertEqual((1, 4096), (body[5], int.from_bytes(body[6:8], 'big')))
        # What each may do, from the signature that follows it: the primary
        # key certifies (1) and the subkeys sign (2), and none expires (9).
        flags, owner = {}, None
        for tag, body in packets:
            if tag in (6, 14):
                owner = openpgp_fingerprint(body)
            elif tag == 2:
                subpackets = openpgp_subpackets(body)
                if 27 in subpackets:
                    flags[owner] = subpackets[27][0]
                self.assertFalse(int.from_bytes(subpackets.get(9, b''), 'big'), 'the key has an expiry date')
        self.assertEqual({KEY_FINGERPRINT: 1, RPM_SUBKEY: 2, LISTS_SUBKEY: 2}, flags)
        # The packaging signs with the first subkey by its id wherever it signs.
        self.assertIn('BD64FACE28C2EF71', RPM_SUBKEY)
        self.assertIn('LINUX_REPOSITORY_KEY ?= deploy/linux/repository-key.asc\n', (HERE / 'packages.mk').read_text())

    def test_every_option_in_the_packaged_config_is_commented_out(self):
        example = (ROOT / 'deploy/config.example.yaml').read_text()
        config = build.commented_config(example)
        self.assertTrue(config.startswith(build.CONFIG_HEADER))
        body = config[len(build.CONFIG_HEADER):].splitlines()
        options = 0
        # The example's own lines, each either as it was (a comment or blank) or with "# " put before it.
        for source, line in zip(example.splitlines()[1:], body, strict=True):
            if line.strip():
                self.assertTrue(line.lstrip().startswith('#'), line)
            self.assertIn(line, (source, '# ' + source))
            options += line != source
        self.assertGreater(options, 40)
        self.assertIn('# port: 27587', body)
        with self.assertRaises(ValueError):
            build.commented_config('port: 27587\n')

    def test_the_accounts_are_the_same_before_and_after_unpacking(self):
        # preinstall.sh makes the accounts before the package's sysusers file
        # exists. The worker's is the same in both packages: in the server's
        # it keeps the worker from the server's files, which as the server's
        # account it could read through /proc. It is in render alone: its
        # service opens the GPU's render nodes and nothing else.
        worker = ['u watchmymedia-worker - "WatchMyMedia transcoding worker" /var/lib/watchmymedia-worker',
                  'm watchmymedia-worker render']
        accounts = {SERVER: ['u watchmymedia - "WatchMyMedia server" /var/lib/watchmymedia',
                             'm watchmymedia render', 'm watchmymedia video', *worker],
                    WORKER: worker}
        by_hand = {SERVER: ['account watchmymedia "WatchMyMedia server" render video',
                            'account watchmymedia-worker "WatchMyMedia transcoding worker" render'],
                   WORKER: ['account watchmymedia-worker "WatchMyMedia transcoding worker" render']}
        for package, expected in accounts.items():
            with self.subTest(package=package):
                lines = [line for line in filled('sysusers.conf', package).splitlines() if line and not line.startswith('#')]
                self.assertEqual(expected, lines)
                script = filled('scripts/preinstall.sh', package)
                self.assertIn(f"/usr/lib/sysusers.d/{package}.conf - <<'EOF'\n" + '\n'.join(lines) + '\nEOF\n', script)
                self.assertEqual(by_hand[package], re.findall(r'(?m)^  (account .+)$', script))

    def test_the_guide_says_what_the_worker_service_sets_and_runs_as(self):
        guide = (HERE.parents[1] / 'docs/workers.md').read_text()
        said = re.search(r"The Linux package's service sets (.+?);", guide.replace('\n', ' ')).group(1)
        settings = re.findall(r'`(WATCHMYMEDIA_[A-Z_]+=[^`]+)`', said)
        self.assertTrue(settings, said)
        for package in build.PACKAGES:
            unit = filled('watchmymedia-worker.service', package, 'deb')
            for setting in settings:
                self.assertIn(f'\nEnvironment={setting}\n', unit)
            # The worker reads the library as its own account, in both packages.
            user = re.search(r'(?m)^User=(.+)$', unit).group(1)
            self.assertIn(f'`{user}` with either Linux package', guide.replace('\n', ' '))
            self.assertIn(f'setfacl -R -m u:{user}:rX', guide)
            # And the server package's section says which account that is.
            self.assertIn(f'It runs as the `{user}` user, as in the worker\'s own package, never as the '
                          "server's `watchmymedia`", guide.replace('\n', ' '))

    def test_the_guide_names_the_encoders_the_server_tries_on_linux(self):
        # The worker's sandbox opens what those encoders need, and nothing
        # for others: the guide says which they are.
        probe = (HERE.parents[1] / 'server/internal/playback/hardware_probe.go').read_text()
        order = re.search(r'order := \[\]string\{([^}]*)\}', probe).group(1)
        names = {'nvenc': 'NVENC', 'qsv': 'Quick Sync', 'vaapi': 'VA-API', 'rkmpp': "Rockchip's encoder"}
        tried = [names[each] for each in re.findall(r'"([a-z]+)"', order)]
        guide = (HERE.parents[1] / 'docs/workers.md').read_text().replace('\n', ' ')
        said = re.search(r'On Linux the server converts with (.+?), not with', guide).group(1)
        self.assertEqual(tried, [name for name in names.values() if name in said])
        self.assertEqual(sorted(tried, key=said.index), tried)
        # AMF is in Windows' order alone, as the guide says.
        self.assertIn('"amf"', re.search(r'case "windows":\s*order = \[\]string\{([^}]*)\}', probe).group(1))
        self.assertNotIn('"amf"', order)
        self.assertIn("VA-API (which AMD's GPUs use there: AMF is for Windows)", guide)
        # nvidia-modprobe -u -c=0 makes the unified-memory module's device.
        self.assertRegex(guide, r'`-u` names the unified-memory module.*`-c=0`.*`/dev/nvidia-uvm`')
        self.assertNotIn('makes `/dev/nvidia0`', guide)
        # The worker isn't in video, which NVIDIA's devices may be given to.
        self.assertRegex(guide, r'`NVreg_DeviceFileGID`.*the worker, in `render` alone, needs it too: '
                                r'add `SupplementaryGroups=video`')

    def test_an_account_made_by_hand_has_the_same_groups(self):
        # Where systemd-sysusers is missing or fails, as in a minimal
        # container, useradd makes the accounts, in the same groups: the
        # worker's in render alone, in the server's package too.
        groups = {SERVER: {SERVER: ['render', 'video'], WORKER: ['render']}, WORKER: {WORKER: ['render']}}
        comments = {SERVER: 'WatchMyMedia server', WORKER: 'WatchMyMedia transcoding worker'}
        for package, expected in groups.items():
            with self.subTest(package=package), tempfile.TemporaryDirectory() as tmp:
                stubs, log = pathlib.Path(tmp) / 'bin', pathlib.Path(tmp) / 'calls'
                stubs.mkdir()
                for name, status in (('systemd-sysusers', 1), ('getent', 2), ('groupadd', 0), ('useradd', 0),
                                     ('usermod', 0)):
                    (stubs / name).write_text(f'#!/bin/sh\ncat >/dev/null 2>&1\necho "{name} $*" >> "{log}"\n'
                                              f'exit {status}\n')
                    (stubs / name).chmod(0o755)
                copy = pathlib.Path(tmp) / 'preinstall.sh'
                copy.write_text(filled('scripts/preinstall.sh', package).replace(f'/run/{package}.install',
                                                                                 f'{tmp}/note'))
                # The stand-ins read their input, as systemd-sysusers reads its
                # lines: given none, they don't wait on the test's own.
                result = subprocess.run(['sh', str(copy), 'install'], capture_output=True, text=True,
                                        stdin=subprocess.DEVNULL,
                                        env={'PATH': f'{stubs}{os.pathsep}{os.environ["PATH"]}'})
                self.assertEqual(0, result.returncode, result.stderr)
                made = log.read_text().splitlines()
                self.assertEqual([f'useradd --system --gid {user} --home-dir /var/lib/{user} --no-create-home '
                                  f'--shell /usr/sbin/nologin --comment {comments[user]} {user}' for user in expected],
                                 [call for call in made if call.startswith('useradd')])
                self.assertEqual([f'usermod --append --groups {group} {user}'
                                  for user, groups in expected.items() for group in groups],
                                 [call for call in made if call.startswith('usermod')])

    def test_every_template_is_filled_in_for_each_package(self):
        for name in build.TEMPLATES:
            for package in build.PACKAGES:
                with self.subTest(template=name, package=package):
                    text = filled(name, package, 'deb')
                    self.assertNotRegex(text, r'@[A-Z]+@')
                    # The line that says what build.py fills in stays behind.
                    self.assertNotIn('build.py writes', text)
        for package in build.PACKAGES:
            config = build.nfpm_config(package, True, '/stage/scripts')
            self.assertNotRegex(config, r'@[A-Z]+@')
            self.assertIn(f'\nname: {package}\n', config)
            self.assertIn('preinstall: /stage/scripts/preinstall.sh\n', config)
            # Each keeps its own blocks' lines and drops the other's, and the
            # marks go.
            own, other = ('/usr/bin/watchmymedia', '/usr/lib/watchmymedia/update-worker')
            if package == WORKER:
                own, other = other, own
            self.assertIn(f'dst: {own}\n', config)
            self.assertNotIn(f'dst: {other}\n', config)
            self.assertNotRegex(config, r'(?m)^ *# (server|worker): (begin|end)$')
            # Only the notes in templates go: nfpm.yaml's own comments stay whole.
            self.assertIn('# For each package, build.py fills this file in', config)
        self.assertNotRegex(build.nfpm_config(SERVER, False, '/stage/scripts'), r'(?m)^ *# repository: begin$')
        # A template that names something build.py doesn't fill in is refused.
        with self.assertRaises(ValueError):
            build.fill('User=@USER@\n', SERVER)

    def test_the_scripts_survive_a_system_they_cannot_write_to(self):
        # dpkg runs them with dash, which stops a script at a failed
        # redirection on a builtin, whatever follows it: `: > file || true`
        # ended the install where /run could not be written (a chroot).
        for script in sorted((HERE / 'scripts').glob('*.sh')):
            with self.subTest(script=script.name):
                text = script.read_text()
                self.assertTrue(text.startswith('#!/bin/sh\n'))
                self.assertIn('\nset -e\n', text)
                code = '\n'.join(line for line in text.splitlines() if not line.lstrip().startswith('#'))
                self.assertNotRegex(code, r'(?m)(^|[;&|]\s*|\)\s*):\s*>')
        # Before unpacking, with nowhere to leave its note: the script still succeeds.
        for package in build.PACKAGES:
            script = filled('scripts/preinstall.sh', package)
            with tempfile.TemporaryDirectory() as tmp:
                stubs = pathlib.Path(tmp) / 'bin'
                stubs.mkdir()
                for name in ('systemd-sysusers', 'getent', 'groupadd', 'useradd', 'usermod'):
                    (stubs / name).write_text('#!/bin/sh\ncat >/dev/null 2>&1 </dev/null; exit 0\n')
                    (stubs / name).chmod(0o755)
                copy = pathlib.Path(tmp) / 'preinstall.sh'
                self.assertIn(f'/run/{package}.install', script)
                copy.write_text(script.replace(f'/run/{package}.install', f'{tmp}/no-such-folder/note'))
                for argument in ('install', 'upgrade', '1', '2'):
                    with self.subTest(package=package, argument=argument):
                        result = subprocess.run(['sh', str(copy), argument], capture_output=True, text=True,
                                                env={'PATH': f'{stubs}{os.pathsep}{os.environ["PATH"]}'})
                        self.assertEqual(0, result.returncode, result.stderr)

    def test_the_service_is_the_one_the_plan_gives(self):
        unit = (HERE / 'watchmymedia.service').read_text()
        for line in ('User=watchmymedia', 'Group=watchmymedia', 'ExecStart=/usr/bin/watchmymedia',
                     'StateDirectory=watchmymedia', 'CacheDirectory=watchmymedia', 'Restart=on-failure',
                     # The database holds password hashes and the cache what people are
                     # watching: only the service's user and group read either.
                     'StateDirectoryMode=0750', 'CacheDirectoryMode=0750',
                     'NoNewPrivileges=yes', 'PrivateTmp=yes', 'ProtectSystem=full',
                     'After=network-online.target remote-fs.target', 'WantedBy=multi-user.target'):
            self.assertIn(line + '\n', unit)
        # Libraries live in /home, /mnt and /media and the server writes to
        # them, and the GPU's device nodes have to stay reachable.
        for setting in ('ProtectHome', 'ProtectSystem=strict', 'PrivateDevices', 'DeviceAllow', 'ReadOnlyPaths'):
            self.assertNotIn(setting, unit)
        # No UMask: recordings, subtitles and trailers the server writes into
        # library folders stay readable by whoever shares those folders.
        self.assertNotIn('UMask', unit)

    def test_the_worker_service_does_not_restart_a_refused_worker(self):
        main = (HERE.parent.parent / 'server' / 'cmd' / 'server' / 'main.go').read_text()
        self.assertIn('const exitRefused = 78\n', main)
        self.assertIn('RestartPreventExitStatus=78\n', (HERE / 'watchmymedia-worker.service').read_text())

    def test_the_worker_service_runs_in_a_sandbox(self):
        server = (HERE / 'watchmymedia.service').read_text()
        for package in build.PACKAGES:
            unit = filled('watchmymedia-worker.service', package, 'rpm')
            settings = [line for line in unit.splitlines() if line and not line.startswith('#')]
            for line in ('User=watchmymedia-worker', 'Group=watchmymedia-worker',
                         'ExecStart=/usr/lib/watchmymedia/watchmymedia worker',
                         f'EnvironmentFile=/etc/{package}/worker.env',
                         'Environment=WATCHMYMEDIA_INSTALL=rpm',
                         # Its folder holds the key the server makes for the
                         # machine, by default: its account's alone.
                         'Environment=WATCHMYMEDIA_WORKER_DIR=/var/lib/watchmymedia-worker',
                         'StateDirectory=watchmymedia-worker', 'StateDirectoryMode=0700',
                         # A stop drains it: SIGTERM to the worker alone, then a minute.
                         'KillMode=mixed', 'TimeoutStopSec=60', 'Restart=on-failure',
                         # A refused key exits 78 (cmd/server's exitRefused): no restart loop.
                         'RestartPreventExitStatus=78',
                         'After=network-online.target remote-fs.target', 'WantedBy=multi-user.target'):
                self.assertIn(line, settings)
            # At least as hardened as the server's service.
            for setting in ('NoNewPrivileges', 'PrivateTmp', 'ProtectKernelTunables', 'ProtectControlGroups',
                            'RestrictSUIDSGID', 'LockPersonality'):
                line = next(line for line in server.splitlines() if line.startswith(setting + '='))
                self.assertIn(line, settings)
            # It runs what a server sends it: it writes only its own folder,
            # holds no capability, and opens the GPU's devices alone, by
            # their kind in /proc/devices.
            for line in ('ProtectSystem=strict', 'ProtectHome=yes', 'CapabilityBoundingSet=', 'UMask=0077',
                         'RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK', 'SystemCallFilter=@system-service',
                         'SystemCallErrorNumber=EPERM', 'SystemCallArchitectures=native', 'RestrictNamespaces=yes',
                         'ProtectKernelModules=yes', 'ProtectKernelLogs=yes', 'ProtectClock=yes', 'ProtectHostname=yes',
                         'ProtectProc=invisible', 'RestrictRealtime=yes', 'RemoveIPC=yes',
                         'DevicePolicy=closed', 'DeviceAllow=char-drm rw', 'DeviceAllow=char-nvidia* rw',
                         'SupplementaryGroups=render'):
                self.assertIn(line, settings)
            self.assertEqual(['char-drm rw', 'char-nvidia* rw'],
                             [line.split('=', 1)[1] for line in settings if line.startswith('DeviceAllow=')])
            # In the server's package it runs as the server's account, which
            # owns the server's database, keys, settings and cache: hidden
            # from what a server elsewhere sends it. The worker's own
            # account owns none of them.
            hidden = [line for line in settings if line.startswith('InaccessiblePaths=')]
            self.assertEqual(['InaccessiblePaths=-/var/lib/watchmymedia -/var/cache/watchmymedia -/etc/watchmymedia']
                             if package == 'watchmymedia' else [], hidden)
            # Nothing writable beside its folder, and no second key setting.
            for setting in ('ReadWritePaths', 'PrivateDevices', 'video', 'AmbientCapabilities',
                            # A key in /var/cache could be cleared. The key file is
                            # the folder's own, so a workers key in worker.env
                            # never meets a second key setting.
                            'KEY_FILE', 'CacheDirectory', '/var/cache'):
                self.assertNotIn(setting, '\n'.join(line for line in settings if line not in hidden))
        # The update unit, as root, takes what installing a package allows.
        update = [line for line in (HERE / 'watchmymedia-worker-update.service').read_text().splitlines()
                  if line and not line.startswith('#')]
        for line in ('TimeoutStartSec=30min', 'PrivateTmp=yes', 'ProtectHome=read-only', 'ProtectKernelModules=yes',
                     'ProtectKernelTunables=yes', 'ProtectControlGroups=yes',
                     'ProtectKernelLogs=yes', 'ProtectClock=yes', 'ProtectHostname=yes', 'RestrictRealtime=yes',
                     'LockPersonality=yes', 'RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK',
                     'SystemCallArchitectures=native'):
            self.assertIn(line, update)
        # Not NoNewPrivileges: rpm's scriptlets change SELinux domains.
        self.assertFalse([line for line in update if line.startswith(('NoNewPrivileges', 'ProtectSystem'))], update)
        # Every setting in its file is commented out: it does nothing until filled in.
        settings = [line for line in (HERE / 'worker.env').read_text().splitlines() if line.strip()]
        self.assertTrue(all(line.startswith('#') for line in settings), settings)
        for name in ('SERVER', 'KEY', 'PATHS'):
            self.assertIn(f'# WATCHMYMEDIA_WORKER_{name}=', '\n'.join(settings))

    def calls(self, script, package, *arguments, systemd=True, files=(), failing=(), contents=None, statuses=None,
              look=()):
        """What a package's script runs, with systemd running and nothing
        outside a temporary folder touched: the systemctl and systemd-run
        calls, what it printed, and which of the paths in files are left,
        whose text is then in self.texts, with those of look that the
        script made. contents gives some of files a
        text of their own; statuses dpkg's word for a package
        (config-files, installed). The stand-ins named in failing fail."""
        with tempfile.TemporaryDirectory() as tmp:
            tmp = pathlib.Path(tmp)
            stubs = tmp / 'bin'
            stubs.mkdir()
            log = tmp / 'calls'
            for name in ('systemctl', 'systemd-run', 'hostname', 'chgrp'):
                (stubs / name).write_text(f'#!/bin/sh\necho "{name} $*" >> "{log}"\nexit {int(name in failing)}\n')
                (stubs / name).chmod(0o755)
            # dpkg-query -W -f=... PACKAGE: the status statuses names, or none.
            (stubs / 'dpkg-query').write_text('#!/bin/sh\neval "package=\\${$#}"\ncase $package in\n'
                                              + ''.join(f'  {name}) printf %s {word} ;;\n'
                                                        for name, word in (statuses or {}).items())
                                              + '  *) echo "dpkg-query: no packages found matching $package" >&2; exit 1 ;;\nesac\n')
            (stubs / 'dpkg-query').chmod(0o755)
            # The worker's package's leave-worker, as the removal finds it.
            helper = tmp / 'usr/lib/watchmymedia/leave-worker'
            helper.parent.mkdir(parents=True)
            helper.write_text(f'#!/bin/sh\necho leave-worker >> "{log}"\nexit {int("leave-worker" in failing)}\n')
            helper.chmod(0o755)
            text = filled(f'scripts/{script}', package)
            text = text.replace('[ -d /run/systemd/system ]', 'true' if systemd else 'false')
            text = text.replace('[ ! -d /run/systemd/system ]', 'false' if systemd else 'true')
            text = re.sub(r'/(etc|var|usr)/', str(tmp) + r'/\1/', text)
            # After the folders, whose pattern a temporary folder in /var
            # matches. preinstall.sh names it with the package's name filled
            # in, postinstall.sh by its variable.
            for note in (f'/run/{package}.install', '/run/$package.install'):
                text = text.replace(note, str(tmp / 'note'))
            for path in look:
                (tmp / path.lstrip('/')).parent.mkdir(parents=True, exist_ok=True)
            for path in files:
                (tmp / path.lstrip('/')).parent.mkdir(parents=True, exist_ok=True)
                (tmp / path.lstrip('/')).write_text((contents or {}).get(path, 'stand-in\n'))
            copy = tmp / script
            copy.write_text(text)
            result = subprocess.run(['sh', str(copy), *arguments], capture_output=True, text=True,
                                    env={'PATH': f'{stubs}{os.pathsep}{os.environ["PATH"]}'})
            self.assertEqual(0, result.returncode, result.stderr)
            made = log.read_text().replace(str(tmp), '').splitlines() if log.exists() else []
            left = {path for path in tuple(files) + tuple(look) if (tmp / path.lstrip('/')).exists()}
            self.texts = {path: (tmp / path.lstrip('/')).read_text() for path in left}
            return made, result.stdout.replace(str(tmp), ''), left

    def test_the_servers_removal_leaves_the_worker_installed_in_its_place_running(self):
        # dnf swap installs the worker's package, which starts the worker,
        # before it removes the server's: the server's removal then stops
        # the server alone. update-worker is the worker's package's file.
        update_worker = '/usr/lib/watchmymedia/update-worker'
        for removal in ('0', 'remove'):
            with self.subTest(removal=removal):
                made, _, _ = self.calls('preremove.sh', SERVER, removal, files=(update_worker,))
                self.assertEqual(['systemctl stop watchmymedia.service', 'systemctl disable watchmymedia.service'], made)
                made, _, _ = self.calls('preremove.sh', SERVER, removal)
                self.assertIn('systemctl stop watchmymedia-worker.service', made)
                self.assertIn('systemctl disable watchmymedia-worker.service', made)

    def test_the_servers_package_never_turns_the_worker_on(self):
        # Its worker is off until someone turns it on: an install enables and
        # starts the server alone, an update restarts the worker only if it
        # runs, and a removal stops and disables both.
        for arguments in (('configure', ''), ('1',)):
            with self.subTest(install=arguments):
                made, said, _ = self.calls('postinstall.sh', SERVER, *arguments)
                self.assertIn('systemctl enable watchmymedia.service', made)
                self.assertIn('systemctl start watchmymedia.service', made)
                self.assertFalse([call for call in made if 'worker' in call], made)
                self.assertIn('To set it up, open http://localhost:27587', said)
        for arguments in (('configure', '1.6.0'), ('2',)):
            with self.subTest(update=arguments):
                made, _, _ = self.calls('postinstall.sh', SERVER, *arguments)
                self.assertIn('systemctl try-restart watchmymedia.service', made)
                self.assertIn('systemctl try-restart watchmymedia-worker.service', made)
                self.assertFalse([call for call in made if 'worker' in call and 'try-restart' not in call], made)
        for arguments in (('remove',), ('0',)):
            with self.subTest(removal=arguments):
                made, _, _ = self.calls('preremove.sh', SERVER, *arguments)
                for unit in ('watchmymedia.service', 'watchmymedia-worker.service'):
                    for action in ('stop', 'disable'):
                        self.assertIn(f'systemctl {action} {unit}', made)

    def test_the_workers_package_turns_the_worker_on_and_touches_no_server(self):
        # The worker, and the path unit that keeps it at its server's version.
        for arguments in (('configure', ''), ('1',)):
            with self.subTest(install=arguments):
                made, said, _ = self.calls('postinstall.sh', WORKER, *arguments)
                for unit in ('watchmymedia-worker.service', 'watchmymedia-worker-update.path'):
                    for action in ('enable', 'start'):
                        self.assertIn(f'systemctl {action} {unit}', made)
                self.assertFalse([call for call in made if 'watchmymedia.service' in call], made)
                self.assertIn('journalctl -u watchmymedia-worker', said)
                self.assertNotIn('localhost', said)
        with self.subTest('without systemd'):
            made, said, _ = self.calls('postinstall.sh', WORKER, '1', systemd=False)
            self.assertEqual(['systemctl enable watchmymedia-worker.service',
                              'systemctl enable watchmymedia-worker-update.path'], made)
            self.assertIn('systemd is not running here, so the worker was not started', said)
        # An update keeps a path unit someone turned off, off.
        for arguments in (('configure', '1.6.0'), ('2',)):
            with self.subTest(update=arguments):
                made, _, _ = self.calls('postinstall.sh', WORKER, *arguments)
                self.assertEqual(['systemctl daemon-reload', 'systemctl try-restart watchmymedia-worker.service'], made)
        # A removal stops a later try at an update, the path unit and an
        # update waiting for the removal's lock first, so no update starts
        # while the package goes, or installs it again after; and the later
        # try once more, which the update it stopped sets up.
        stopped = ['systemctl stop watchmymedia-worker-update-retry.timer',
                   'systemctl stop watchmymedia-worker-update.path', 'systemctl disable watchmymedia-worker-update.path',
                   'systemctl stop watchmymedia-worker-update.service',
                   'systemctl disable watchmymedia-worker-update.service',
                   'systemctl stop watchmymedia-worker.service', 'systemctl disable watchmymedia-worker.service',
                   'systemctl stop watchmymedia-worker-update-retry.timer']
        for arguments in (('remove',), ('0',)):
            with self.subTest(removal=arguments):
                made, _, _ = self.calls('preremove.sh', WORKER, *arguments)
                self.assertEqual(stopped, made)
        for arguments in (('upgrade', '1.7.0'), ('1',)):
            with self.subTest(update=arguments):
                made, _, _ = self.calls('preremove.sh', WORKER, *arguments,
                                        files=('/var/lib/watchmymedia-worker/key',))
                self.assertEqual([], made)

    def test_a_removed_worker_leaves_its_server(self):
        # Once stopped, the worker leaves its server, which revokes this
        # machine's key, by leave-worker; the removal goes on if it can't.
        key = '/var/lib/watchmymedia-worker/key'
        for arguments in (('remove',), ('0',)):
            with self.subTest(removal=arguments):
                made, said, left = self.calls('preremove.sh', WORKER, *arguments, files=(key,))
                # After the worker is disabled, and the later try of an
                # update it stopped is stopped once more.
                self.assertEqual(['systemctl disable watchmymedia-worker.service',
                                  'systemctl stop watchmymedia-worker-update-retry.timer', 'leave-worker'], made[-3:])
                made, said, _ = self.calls('preremove.sh', WORKER, *arguments, files=(key,), failing=('leave-worker',))
                self.assertEqual('leave-worker', made[-1])
        # Nothing to leave without a key of its own, or where systemd can't
        # run it; and the server's package has no worker of its own to leave.
        for package, systemd, files in ((WORKER, True, ()), (WORKER, False, (key,)), (SERVER, True, (key,))):
            with self.subTest(package=package, systemd=systemd, files=files):
                made, _, _ = self.calls('preremove.sh', package, 'remove', systemd=systemd, files=files)
                self.assertFalse([call for call in made if call.startswith(('systemd-run', 'leave-worker'))], made)

    def test_leave_worker_runs_leave_as_the_worker_and_says_how_it_went(self):
        # As the worker, with its settings, for half a minute at most.
        leave = ('systemd-run --quiet --wait --pipe --collect -p User=watchmymedia-worker -p Group=watchmymedia-worker '
                 '-p EnvironmentFile=-/etc/watchmymedia-worker/worker.env '
                 '-p Environment=WATCHMYMEDIA_WORKER_DIR=/var/lib/watchmymedia-worker -p RuntimeMaxSec=30 '
                 '/usr/lib/watchmymedia/watchmymedia worker leave')
        with tempfile.TemporaryDirectory() as tmp:
            tmp = pathlib.Path(tmp)
            log = tmp / 'calls'
            stub = tmp / 'systemd-run'
            for failing in (False, True):
                with self.subTest(failing=failing):
                    # The program's word on standard output, and its sentence,
                    # naming the server as the server named itself, on
                    # standard error.
                    stub.write_text(f'#!/bin/sh\necho "systemd-run $*" > "{log}"\necho left\n'
                                    "printf 'This machine left Den\\033]0;x\\007 \\302\\233"
                                    # U+061C, U+202E, U+200F, U+2066 and U+2069, which turn the
                                    # direction of text, and U+061B and U+2010, which stay.
                                    "\\330\\234\\342\\200\\256\\342\\200\\217\\342\\201\\246\\342\\201\\251"
                                    "\\330\\233\\342\\200\\220.\\n' >&2\n"
                                    f'exit {int(failing)}\n')
                    stub.chmod(0o755)
                    result = subprocess.run(['sh', str(HERE / 'leave-worker.sh')], capture_output=True, text=True,
                                            env={'PATH': f'{tmp}{os.pathsep}{os.environ["PATH"]}'})
                    self.assertEqual(0, result.returncode, result.stderr)
                    self.assertEqual(leave, log.read_text().strip())
                    lines = result.stdout.splitlines()
                    self.assertEqual('This machine left Den]0;x \u061b\u2010.', lines[0])
                    self.assertEqual(['The worker could not tell its server it is leaving. Remove it on the server, '
                                      'in Settings > Transcoding.'] if failing else [], lines[1:])
                    self.assertEqual('', result.stderr)

    def test_a_removal_keeps_what_the_other_package_uses(self):
        key, cache = '/var/lib/watchmymedia-worker/key', '/var/lib/watchmymedia-worker/jobs/run/0.ts'
        earlier = '/var/cache/watchmymedia-worker/jobs/run/0.ts'
        server_cache, data = '/var/cache/watchmymedia/run', '/var/lib/watchmymedia/watchmymedia.db'
        unit = '/usr/lib/systemd/system/watchmymedia-worker.service'
        files = (key, cache, earlier, server_cache, data)
        # Alone, a purge takes the worker's key and folder, and the server's cache.
        _, said, left = self.calls('postremove.sh', WORKER, 'purge', files=files)
        self.assertEqual({server_cache, data}, left)
        self.assertIn('Remove the worker on its server too', said)
        _, said, left = self.calls('postremove.sh', SERVER, 'purge', files=files)
        self.assertEqual({data}, left)
        self.assertIn("Your library's database, artwork and backups are still in", said)
        # With the other package installed in its place, which has the
        # worker's service, the worker's files stay.
        _, said, left = self.calls('postremove.sh', SERVER, 'purge', files=files + (unit,))
        self.assertEqual({key, cache, earlier, data, unit}, left)
        self.assertNotIn('Remove the worker', said)
        _, _, left = self.calls('postremove.sh', WORKER, 'purge', files=files + (unit,))
        self.assertEqual(set(files) | {unit}, left)
        # A removal takes the worker's folder on both families alike, rpm
        # having no purge: its key, the server it followed and its plays'
        # files, and the update unit's own folder, and says so where the
        # key was still there.
        server_json, updates = '/var/lib/watchmymedia-worker/server.json', '/var/lib/watchmymedia-worker-update/moved'
        for removal in ('0', 'remove'):
            with self.subTest(removal=removal):
                _, said, left = self.calls('postremove.sh', WORKER, removal, files=files + (server_json, updates))
                self.assertEqual({server_cache, data}, left)
                self.assertIn('Remove the worker on its server too', said)
                _, said, left = self.calls('postremove.sh', WORKER, removal, files=(server_json, updates))
                self.assertEqual(set(), left)
                self.assertEqual('', said)
                # The server's package in its place keeps the worker's.
                _, _, left = self.calls('postremove.sh', WORKER, removal, files=(key, server_json, updates, unit))
                self.assertEqual({key, server_json, unit}, left)
        # The server's removal keeps its cache on Debian, as before.
        _, _, left = self.calls('postremove.sh', SERVER, 'remove', files=(server_cache, data))
        self.assertEqual({server_cache, data}, left)
        _, _, left = self.calls('postremove.sh', SERVER, '0', files=(server_cache, data, updates))
        self.assertEqual({data, updates}, left)

    def test_settings_rpm_kept_come_back_to_their_own_package_alone(self):
        # dnf saved changed settings as .rpmsave when a package went. Each
        # package's are in its own folder, so the server's never become the
        # worker's, nor the worker's the server's; the repository's entry is
        # the one file both have.
        entry = '/etc/yum.repos.d/watchmymedia.repo'
        for package in build.PACKAGES:
            other = WORKER if package == SERVER else SERVER
            own, others = f'/etc/{package}/worker.env', f'/etc/{other}/worker.env'
            with self.subTest(package=package):
                files = (own, own + '.rpmsave', others + '.rpmsave', entry, entry + '.rpmsave')
                made, said, left = self.calls('postinstall.sh', package, '1', files=files)
                self.assertEqual({own, others + '.rpmsave', entry}, left)
                self.assertIn('Kept your earlier ', said)
                self.assertIn(f'{own}.\n', said)
                self.assertFalse([call for call in made if call.startswith('chgrp ')], made)

    def test_a_removal_sets_the_apt_entry_aside_and_a_purge_keeps_it_for_the_other_package(self):
        # dpkg keeps config files on a removal, and the entry would go on
        # asking for updates with the key gone: it is set aside.
        entry = '/etc/apt/sources.list.d/watchmymedia.sources'
        for package in build.PACKAGES:
            other = WORKER if package == SERVER else SERVER
            with self.subTest(package=package):
                _, _, left = self.calls('postremove.sh', package, 'remove', files=(entry,))
                self.assertEqual(set(), left)
                _, _, left = self.calls('postremove.sh', package, 'remove', files=(entry, entry + '.dpkg-remove'))
                self.assertEqual({entry + '.dpkg-remove'}, left)
                self.assertEqual('stand-in\n', self.texts[entry + '.dpkg-remove'])
                # Purged, it goes, unless the other package was removed with
                # its settings kept: dpkg doesn't bring back a config file it
                # finds gone, so that one takes this back when it returns.
                for status, kept in (('config-files', True), ('not-installed', False), (None, False)):
                    _, _, left = self.calls('postremove.sh', package, 'purge', files=(entry + '.dpkg-remove',),
                                            statuses={other: status} if status else {})
                    self.assertEqual({entry + '.dpkg-remove'} if kept else set(), left, status)

    def test_an_install_puts_the_apt_entry_back_from_its_own_copy(self):
        # Where dpkg finds the entry it installed once gone, as after the
        # other package's leftovers were purged, it doesn't bring it back:
        # the package's copy outside /etc does, on an install.
        entry, stock = '/etc/apt/sources.list.d/watchmymedia.sources', '/usr/share/watchmymedia/watchmymedia.sources'
        keyring = '/usr/share/keyrings/watchmymedia-archive-keyring.gpg'
        for package in build.PACKAGES:
            # A first install, and one after a removal, which preinstall.sh's
            # note marks.
            for arguments, note in ((('configure', ''), ()), (('configure', '3.3.0'), ('/note',))):
                with self.subTest(package=package, arguments=arguments):
                    _, said, left = self.calls('postinstall.sh', package, *arguments, files=(stock, keyring, *note),
                                               contents={stock: 'the package\'s entry\n'}, look=(entry,))
                    self.assertEqual({entry, stock, keyring}, left)
                    self.assertEqual("the package's entry\n", self.texts[entry])
                    self.assertIn(f"Added WatchMyMedia's apt repository again: {entry}\n", said)
                    # One in place stays as it is.
                    _, said, left = self.calls('postinstall.sh', package, *arguments, files=(entry, stock, keyring, *note),
                                               contents={entry: 'Enabled: no\n'})
                    self.assertEqual('Enabled: no\n', self.texts[entry])
                    self.assertNotIn('Added', said)

    def test_an_update_leaves_a_deleted_apt_entry_deleted(self):
        # Someone who deleted it meant it, as Debian's policy has it for a
        # config file; dpkg doesn't put it back on an update either.
        entry, stock = '/etc/apt/sources.list.d/watchmymedia.sources', '/usr/share/watchmymedia/watchmymedia.sources'
        keyring = '/usr/share/keyrings/watchmymedia-archive-keyring.gpg'
        for package in build.PACKAGES:
            with self.subTest(package=package):
                _, said, left = self.calls('postinstall.sh', package, 'configure', '3.3.0', files=(stock, keyring),
                                           look=(entry,))
                self.assertEqual({stock, keyring}, left)
                self.assertNotIn('Added', said)

    def test_no_entry_comes_back_where_another_apt_source_names_the_repository(self):
        # apt refuses two entries for one repository whose Signed-By differ,
        # and then reads no list at all: a person's own entry stays alone.
        entry, stock = '/etc/apt/sources.list.d/watchmymedia.sources', '/usr/share/watchmymedia/watchmymedia.sources'
        keyring = '/usr/share/keyrings/watchmymedia-archive-keyring.gpg'
        packaged = (HERE / 'watchmymedia.sources').read_text()
        theirs = {'/etc/apt/sources.list.d/mine.list':
                  'deb [signed-by=/etc/apt/keyrings/wmm.gpg] https://downloads.watchmy.media/apt stable main\n',
                  '/etc/apt/sources.list.d/mine.sources':
                  'Types: deb\nURIs: http://downloads.watchmy.media/apt/\nSuites: stable\nComponents: main\n',
                  '/etc/apt/sources.list': 'deb http://deb.debian.org/debian trixie main\n'
                                           'deb https://downloads.watchmy.media/apt stable main\n'}
        for package in build.PACKAGES:
            for other, text in theirs.items():
                with self.subTest(package=package, other=other):
                    _, said, left = self.calls('postinstall.sh', package, 'configure', '',
                                               files=(stock, keyring, other), contents={stock: packaged, other: text},
                                               look=(entry,))
                    self.assertEqual({stock, keyring, other}, left)
                    self.assertIn(f"WatchMyMedia's apt repository is in {other}, so {entry} is not put back.\n", said)
                    # Nor what a removal set aside, which stays aside.
                    _, said, left = self.calls('postinstall.sh', package, 'configure', '',
                                               files=(stock, keyring, other, entry + '.dpkg-remove'),
                                               contents={stock: packaged, other: text}, look=(entry,))
                    self.assertEqual({stock, keyring, other, entry + '.dpkg-remove'}, left)
            # A line commented out, or another repository, names nothing.
            for text in ('# deb https://downloads.watchmy.media/apt stable main\n',
                         'deb http://deb.debian.org/debian trixie main\n'):
                with self.subTest(package=package, text=text):
                    other = '/etc/apt/sources.list.d/mine.list'
                    _, said, left = self.calls('postinstall.sh', package, 'configure', '',
                                               files=(stock, keyring, other), contents={stock: packaged, other: text},
                                               look=(entry,))
                    self.assertEqual({entry, stock, keyring, other}, left)
                    self.assertIn('Added', said)
            # Without the key, nor on Fedora, where the package has no copy.
            _, said, left = self.calls('postinstall.sh', package, 'configure', '', files=(stock,), look=(entry,))
            self.assertEqual({stock}, left)
            _, said, left = self.calls('postinstall.sh', package, '1', files=(keyring,), look=(entry,))
            self.assertEqual({keyring}, left)
            self.assertNotIn('Added', said)

    def test_the_entry_dpkg_unpacked_or_updated_goes_aside_beside_a_persons_own(self):
        # dpkg unpacks the entry, a config file, on any first install, and
        # after a purge, and updates it where it is unchanged, as from one
        # naming the key by its path alone: beside a person's own entry for
        # the repository apt would read no list, so the package's own,
        # unchanged, goes aside, on an install or an update.
        entry, stock = '/etc/apt/sources.list.d/watchmymedia.sources', '/usr/share/watchmymedia/watchmymedia.sources'
        keyring = '/usr/share/keyrings/watchmymedia-archive-keyring.gpg'
        packaged = (HERE / 'watchmymedia.sources').read_text()
        other = '/etc/apt/sources.list.d/theirs.list'
        theirs = 'deb [signed-by=/etc/apt/keyrings/theirs.gpg] https://downloads.watchmy.media/apt stable main\n'
        aside = entry + '.dpkg-remove'
        for package in build.PACKAGES:
            files = (entry, stock, keyring, other)
            contents = {entry: packaged, stock: packaged, other: theirs}
            for arguments in (('configure', ''), ('configure', '3.3.0')):
                with self.subTest(package=package, arguments=arguments):
                    _, said, left = self.calls('postinstall.sh', package, *arguments, files=files,
                                               contents=contents, look=(aside,))
                    self.assertEqual({stock, keyring, other, aside}, left)
                    self.assertEqual(packaged, self.texts[aside])
                    self.assertIn(f"WatchMyMedia's apt repository is in {other}, so {entry} is set aside as {aside}.\n",
                                  said)
            with self.subTest(package=package):
                # One a removal of the other package set aside, which may say
                # Enabled: no, stays as it was.
                _, _, left = self.calls('postinstall.sh', package, 'configure', '', files=files + (aside,),
                                        contents={**contents, aside: packaged + 'Enabled: no\n'})
                self.assertEqual({stock, keyring, other, aside}, left)
                self.assertEqual(packaged + 'Enabled: no\n', self.texts[aside])
                # With no other source naming the repository, it stays.
                _, said, left = self.calls('postinstall.sh', package, 'configure', '', files=(entry, stock, keyring),
                                           contents=contents, look=(aside,))
                self.assertEqual({entry, stock, keyring}, left)
                self.assertNotIn('set aside', said)
                # Changed, it is someone's own, and stays.
                for arguments in (('configure', ''), ('configure', '3.3.0')):
                    _, said, left = self.calls('postinstall.sh', package, *arguments, files=files,
                                               contents={**contents, entry: packaged + 'Enabled: no\n'},
                                               look=(aside,))
                    self.assertEqual({entry, stock, keyring, other}, left, arguments)
                    self.assertEqual(packaged + 'Enabled: no\n', self.texts[entry])
                    self.assertNotIn('set aside', said)
                # A stanza of theirs turned off names nothing; one on does.
                mine = '/etc/apt/sources.list.d/mine.sources'
                for text, named in (('Types: deb\nURIs: https://downloads.watchmy.media/apt\nEnabled: no\n', False),
                                    ('Types: deb\nURIs: https://downloads.watchmy.media/apt\nenabled: False\n', False),
                                    ('Types: deb\nURIs: https://deb.debian.org/debian\n\n'
                                     'Types: deb\nURIs: https://downloads.watchmy.media/apt\nEnabled: off\n', False),
                                    ('Types: deb\nURIs: https://downloads.watchmy.media/apt\nEnabled: yes\n', True),
                                    ('Types: deb\nURIs: https://downloads.watchmy.media/apt\n\n'
                                     'Types: deb\nURIs: https://deb.debian.org/debian\nEnabled: no\n', True)):
                    _, said, left = self.calls('postinstall.sh', package, 'configure', '',
                                               files=(entry, stock, keyring, mine),
                                               contents={entry: packaged, stock: packaged, mine: text}, look=(aside,))
                    self.assertEqual(not named, entry in left, text)
                    self.assertEqual(named, 'set aside' in said, text)

    def test_an_older_packages_entry_as_it_came_does_not_replace_this_ones(self):
        # The packages before this one named the key by its path alone. Set
        # aside as it came, it is dropped for the package's own; changed, as
        # with Enabled: no, it is someone's, and comes back.
        entry, stock = '/etc/apt/sources.list.d/watchmymedia.sources', '/usr/share/watchmymedia/watchmymedia.sources'
        keyring = '/usr/share/keyrings/watchmymedia-archive-keyring.gpg'
        files = (entry, entry + '.dpkg-remove', stock, keyring)
        for package in build.PACKAGES:
            with self.subTest(package=package):
                _, _, left = self.calls('postinstall.sh', package, 'configure', '', files=files,
                                        contents={entry: 'new\n', entry + '.dpkg-remove': OLDER_ENTRY})
                self.assertEqual({entry, stock, keyring}, left)
                self.assertEqual('new\n', self.texts[entry])
                changed = OLDER_ENTRY + 'Enabled: no\n'
                _, _, left = self.calls('postinstall.sh', package, 'configure', '', files=files,
                                        contents={entry: 'new\n', entry + '.dpkg-remove': changed})
                self.assertEqual({entry, stock, keyring}, left)
                self.assertEqual(changed, self.texts[entry])

    def test_a_package_installed_in_the_others_place_takes_back_the_set_aside_entry(self):
        # apt removes one package to install the other, and the removal sets
        # the repository entry aside; the new package's own entry is then in
        # place too. The set-aside one, which may say Enabled: no, wins.
        entry = '/etc/apt/sources.list.d/watchmymedia.sources'
        keyring = '/usr/share/keyrings/watchmymedia-archive-keyring.gpg'
        for package in build.PACKAGES:
            with self.subTest(package=package):
                _, _, left = self.calls('postinstall.sh', package, 'configure', '',
                                        files=(entry, entry + '.dpkg-remove', keyring))
                self.assertEqual({entry, keyring}, left)
                # Without the key there is no entry to put back.
                _, _, left = self.calls('postinstall.sh', package, 'configure', '', files=(entry + '.dpkg-remove',))
                self.assertEqual({entry + '.dpkg-remove'}, left)

    def test_the_wrapper_fills_in_only_what_is_unset(self):
        wrapper = (HERE / 'watchmymedia.sh').read_text().replace('@INSTALL@', 'deb')
        with tempfile.TemporaryDirectory() as tmp:
            script = pathlib.Path(tmp) / 'watchmymedia'
            # Print the environment instead of starting a server.
            script.write_text(wrapper.replace('exec /usr/lib/watchmymedia/watchmymedia "$@"',
                                              'env | grep ^WATCHMYMEDIA_ | sort; echo "args: $*"'))
            def run(**env):
                return subprocess.run(['sh', str(script), 'backup'], env={'PATH': os.environ['PATH'], **env},
                                      capture_output=True, text=True, check=True).stdout.splitlines()
            self.assertEqual(['WATCHMYMEDIA_CONFIG=/etc/watchmymedia/config.yaml',
                              'WATCHMYMEDIA_DATA_DIR=/var/lib/watchmymedia',
                              'WATCHMYMEDIA_INSTALL=deb',
                              'WATCHMYMEDIA_TRANSCODE_DIR=/var/cache/watchmymedia',
                              'args: backup'], run())
            self.assertEqual(['WATCHMYMEDIA_CONFIG=/etc/watchmymedia/config.yaml',
                              'WATCHMYMEDIA_DATA_DIR=/srv/media/data',
                              'WATCHMYMEDIA_INSTALL=binary',
                              'WATCHMYMEDIA_TRANSCODE_DIR=/var/cache/watchmymedia',
                              'args: backup'],
                             run(WATCHMYMEDIA_DATA_DIR='/srv/media/data', WATCHMYMEDIA_INSTALL='binary'))
        self.assertIn('exec /usr/lib/watchmymedia/watchmymedia "$@"\n', wrapper)

    def test_the_repository_entries_point_at_the_signed_repositories(self):
        # apt trusts the repository's key for this repository alone, named by
        # its fingerprint, which build.py writes from the key it is given.
        entry = build.apt_entry(build.dearmor(REPOSITORY_KEY.read_text()))
        sources = dict(re.findall(r'(?m)^([\w-]+): (.*)$', entry))
        self.assertEqual({'Types': 'deb', 'URIs': 'https://downloads.watchmy.media/apt', 'Suites': 'stable',
                          'Components': 'main', 'Architectures': 'amd64 arm64',
                          'Signed-By': f'/usr/share/keyrings/watchmymedia-archive-keyring.gpg {KEY_FINGERPRINT}'}, sources)
        self.assertIn(sources['Signed-By'].split()[0], REPOSITORY['deb'])
        self.assertNotIn('build.py', entry)
        repo = (HERE / 'watchmymedia.repo').read_text()
        self.assertIn('[watchmymedia]\n', repo)
        settings = dict(re.findall(r'(?m)^(\w+)=(.*)$', repo))
        self.assertEqual({'name': 'WatchMyMedia', 'baseurl': 'https://downloads.watchmy.media/rpm/$basearch',
                          'enabled': '1', 'gpgcheck': '1', 'repo_gpgcheck': '1',
                          'gpgkey': 'file:///etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia',
                          'skip_if_unavailable': '1'}, settings)
        self.assertIn(settings['gpgkey'].removeprefix('file://'), REPOSITORY['rpm'])

    def test_the_firewall_files_only_name_the_port(self):
        self.assertIn('<port protocol="tcp" port="27587"/>', (HERE / 'firewalld.xml').read_text())
        self.assertIn('[WatchMyMedia]\n', (HERE / 'ufw.profile').read_text())
        self.assertIn('ports=27587/tcp\n', (HERE / 'ufw.profile').read_text())
        # Nothing the package runs opens a firewall or changes SELinux.
        for script in sorted((HERE / 'scripts').glob('*.sh')):
            for command in ('firewall-cmd', 'ufw ', 'setenforce', 'semanage', 'setsebool', 'chcon'):
                self.assertNotIn(command, script.read_text(), script.name)

    def test_nfpm_is_pinned_by_version_and_checksum(self):
        script = (HERE / 'fetch-nfpm.sh').read_text()
        self.assertRegex(script, r'(?m)^VERSION=\d+\.\d+\.\d+$')
        sums = re.findall(r'(?m)^SHA256_(\w+)=([0-9a-f]{64})$', script)
        self.assertEqual(['DARWIN_ARM64', 'DARWIN_X86_64', 'LINUX_ARM64', 'LINUX_X86_64'], [name for name, _ in sums])
        self.assertEqual(4, len({digest for _, digest in sums}))

    def test_the_targets_run_from_the_repository_root_and_live_here(self):
        # CI's Linux package jobs run for a change to these targets, so they
        # are in this folder, and the root Makefile only includes the file.
        makefile = (ROOT / 'Makefile').read_text()
        fragment = (HERE / 'packages.mk').read_text()
        for target in ('ffmpeg-linux', 'linux-packages', 'linux-smoke-packages', 'linux-packages-smoke'):
            with self.subTest(target=target):
                self.assertRegex(fragment, rf'(?m)^{target}:.* ## ')
                self.assertNotRegex(makefile, rf'(?m)^{target}:')
        self.assertIn('include $(dir $(abspath $(firstword $(MAKEFILE_LIST))))deploy/linux/packages.mk\n', makefile)
        # From any folder, as the workflow tests run make, and listed by make help.
        with tempfile.TemporaryDirectory() as elsewhere:
            listed = subprocess.run(['make', '-f', str(ROOT / 'Makefile'), 'help'], cwd=elsewhere,
                                    capture_output=True, text=True, check=True).stdout
        for target in ('ffmpeg-linux', 'linux-packages', 'linux-smoke-packages', 'linux-packages-smoke'):
            self.assertRegex(listed, rf'(?m)^  {target} ')

    def test_the_release_archives_pack_ffmpeg_for_linux_too(self):
        makefile = (ROOT / 'Makefile').read_text()
        recipe = re.search(r'(?m)^release:(.*)\n((?:\t.*\n)+)', makefile)
        self.assertIn('ffmpeg-linux', recipe.group(1))
        # One branch packs every platform but Windows, from build/ffmpeg/<os>-<arch>.
        self.assertIn('-C ../build/ffmpeg/$$os-$$arch ffmpeg ffprobe VERSION '
                      '-C ../../../deploy/macos FFMPEG-LICENSE.md', recipe.group(2))
        self.assertEqual(1, recipe.group(2).count('tar '))


@unittest.skipUnless(os.environ.get('WMM_LINUX_SMOKE'), 'set WMM_LINUX_SMOKE to the folder make linux-smoke-packages filled')
class BuiltPackagesTest(Checks, unittest.TestCase):
    """The packages the smoke test installs: the real server and ffmpeg."""

    def packages(self, name):
        found = read_packages(sorted((pathlib.Path(os.environ['WMM_LINUX_SMOKE']) / name).iterdir()))
        self.assertEqual({(package, kind, arch) for package in FILES for kind in build.FORMATS for arch in build.ARCHES},
                         set(found))
        return found

    def test_both_builds_are_made_as_a_release_is_but_for_the_signing_key(self):
        folder = pathlib.Path(os.environ['WMM_LINUX_SMOKE'])
        # The repositories' real key is in the packages; the signature is a throwaway subkey's.
        armored = REPOSITORY_KEY.read_text()
        signer = (folder / 'key/signing-key-id').read_text().strip()
        older, current = self.packages('older'), self.packages('current')
        for packages in (older, current):
            for (name, kind, arch), package in packages.items():
                self.check_package(package, name, kind, arch, repository=True, armored=armored)
                self.assertEqual(kind == 'rpm', package.signed, package.path.name)
                if kind == 'rpm':
                    self.assertEqual(signer, package.signer, package.path.name)
        for key, package in current.items():
            self.assertNotEqual(older[key].version, package.version)
        for name, (arch, machine) in ((name, item) for name in FILES for item in ELF_MACHINE.items()):
            deb = current[name, 'deb', arch]
            self.check_same_files(deb, current[name, 'rpm', arch])
            for tool in ('watchmymedia', 'ffmpeg', 'ffprobe'):
                with self.subTest(package=name, arch=arch, file=tool):
                    head = deb.heads[f'/usr/lib/watchmymedia/{tool}']
                    self.assertEqual(b'\x7fELF', head[:4])
                    self.assertEqual(machine, struct.unpack('<H', head[18:20])[0])
                    # The worker's package holds the server's own program and ffmpeg.
                    self.assertEqual(current[SERVER, 'deb', arch].sizes[f'/usr/lib/watchmymedia/{tool}'],
                                     deb.sizes[f'/usr/lib/watchmymedia/{tool}'])
            # The pinned ffmpeg, not a stand-in: tens of megabytes each.
            self.assertGreater(deb.sizes['/usr/lib/watchmymedia/ffmpeg'], 50_000_000)
            pinned = re.search(r'(?m)^VERSION=(\S+)$', (ROOT / 'deploy/macos/fetch-ffmpeg.sh').read_text()).group(1)
            self.assertEqual(f'jellyfin-ffmpeg {pinned} (linux-{arch})\n'.encode(),
                             deb.heads['/usr/lib/watchmymedia/VERSION'])


if __name__ == '__main__':
    unittest.main()
