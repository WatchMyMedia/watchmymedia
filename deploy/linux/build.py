#!/usr/bin/env python3
"""Builds the Linux packages: the server's and the worker's, as a .deb and an .rpm for amd64 and arm64.

`make linux-packages` builds the Linux binaries, fetches the pinned ffmpeg and
runs this. Both packages hold the same program and ffmpeg: watchmymedia is
the server, and watchmymedia-worker the transcoding worker alone, for a
machine that only converts plays for a server on another. They conflict, so
a machine has one. This writes nfpm.yaml out for each package and the few
files that differ between packages into a stage folder, then runs the pinned
nfpm (fetch-nfpm.sh) once for each package, format and architecture.

  python3 -I deploy/linux/build.py --version v1.7.0
      [--repository-key deploy/linux/repository-key.asc]
      [--signing-key secret.asc --signing-key-id BD64FACE28C2EF71]
      [--binaries build/linux] [--ffmpeg build/ffmpeg] [--out build/linux-packages]
      [--package watchmymedia-worker] [--arch amd64] [--format deb]

--repository-key is the armored public half of the key that signs the apt and
dnf repositories (repository-key.asc here; `make linux-packages` passes it).
With it the packages carry their repository entry and the key; without it
they carry neither, so they install and never look for updates.

--signing-key is the secret key nfpm signs the .rpm with (its passphrase in
NFPM_RPM_PASSPHRASE), and --signing-key-id names the subkey that signs: the
key has one signing subkey for the .rpm files and another for the
repositories' lists, and left to itself nfpm takes the last. A .deb is not
signed, since apt trusts the repository's signed list instead.
"""
import argparse
import base64
import hashlib
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parents[1]
# Go's name for the architecture, and rpm's.
ARCHES = {'amd64': 'x86_64', 'arm64': 'aarch64'}
FORMATS = ('deb', 'rpm')
# Each package, with the block of nfpm.yaml that is its alone and what its
# account (of the same name) is.
PACKAGES = {
    'watchmymedia': ('server', 'WatchMyMedia server'),
    'watchmymedia-worker': ('worker', 'WatchMyMedia transcoding worker'),
}
# The files build.py fills in for each package, beside nfpm.yaml.
TEMPLATES = ('watchmymedia.sh', 'watchmymedia-worker.service', 'sysusers.conf',
             'scripts/preinstall.sh', 'scripts/postinstall.sh', 'scripts/preremove.sh', 'scripts/postremove.sh')
BLOCK = r'(?ms)^ *# {0}: begin\n.*?^ *# {0}: end\n'
# A template's line that says what build.py fills in: left out of what it writes.
NOTE = re.compile(r'(?m)^# build\.py writes .*\n')
PLACEHOLDER = re.compile(r'@[A-Z]+@')
MARK = re.compile(r'(?m)^ *# (?:server|worker): (?:begin|end)\n')
CONFIG_HEADER = '''\
# WatchMyMedia's settings file. The server reads it when it starts:
#   sudo systemctl restart watchmymedia
#
# Every option is commented out, so the defaults and what you choose in
# Settings apply. To set one, remove the "# " in front of it, and in front of
# the heading it is under (the line above it that ends in a colon).
#
# The service keeps its data in /var/lib/watchmymedia and its playback cache
# in /var/cache/watchmymedia, whatever this file says. To move either, set
# WATCHMYMEDIA_DATA_DIR or WATCHMYMEDIA_TRANSCODE_DIR with
# `sudo systemctl edit watchmymedia`.
#
'''


def package_version(version):
    """The version nfpm is given, from a tag or `git describe`.

    v1.7.0 is 1.7.0 and v1.7.0-rc.1 stays a pre-release, which nfpm writes as
    1.7.0~rc.1 so it sorts before 1.7.0. A build between tags
    (v1.6.1-27-g9430ce5, with -dirty for uncommitted changes) is
    1.6.1+27.g9430ce5: newer than 1.6.1 and older than 1.6.2, where nfpm's
    own reading would call it a pre-release of 1.6.1. Anything else, such as
    the bare commit a checkout without tags gives, is 0.0.0+<that>.
    """
    match = re.fullmatch(r'v?(\d+\.\d+\.\d+)(-(?:alpha|beta|rc)\.\d+)?(?:-(\d+)-g([0-9a-f]+))?(-dirty)?', version)
    if not match:
        return '0.0.0+' + (re.sub(r'[^0-9A-Za-z]+', '.', version).strip('.') or 'dev')
    number, prerelease, commits, commit, dirty = match.groups()
    build = ([commits, 'g' + commit] if commits else []) + (['dirty'] if dirty else [])
    return number + (prerelease or '') + ('+' + '.'.join(build) if build else '')


def commented_config(example):
    """deploy/config.example.yaml with every option commented out."""
    lines = example.splitlines()
    if not lines or not lines[0].startswith('# Copy to '):
        raise ValueError('config.example.yaml no longer starts with its "Copy to" line')
    body = [line if not line.strip() or line.lstrip().startswith('#') else '# ' + line for line in lines[1:]]
    return CONFIG_HEADER + '\n'.join(body) + '\n'


def dearmor(armored):
    """Armored OpenPGP public keys as the binary keyring apt's Signed-By reads.

    The file holds one key today and may hold more, one armored block after
    another: dnf never refreshes a key it already holds for a repository, so
    replacing the lists' signer one day means adding a brand-new key beside
    this one. The keyring is the keys in the file's order, as `gpg --dearmor`
    writes them.
    """
    begin, end = '-----BEGIN PGP PUBLIC KEY BLOCK-----', '-----END PGP PUBLIC KEY BLOCK-----'
    keys, body = [], None
    for line in (line.strip() for line in armored.splitlines()):
        if body is None:
            if line == begin:
                body = []
            elif line:
                raise ValueError('the repository key must be armored OpenPGP public keys and nothing else')
        elif line == end:
            # Armor headers (Version:, Comment:) end at the first blank line.
            if '' in body:
                body = body[body.index('') + 1:]
            # The last line may be the armor's checksum, which starts with "=".
            keys.append(base64.b64decode(''.join(part for part in body if not part.startswith('=')), validate=True))
            body = None
        else:
            body.append(line)
    if body is not None or not keys:
        raise ValueError('the repository key must be armored OpenPGP public keys and nothing else')
    return b''.join(keys)


def openpgp_packets(data):
    """(tag, body) for each packet of binary OpenPGP data: a key, or a signature."""
    at = 0
    while at < len(data):
        first = data[at]
        at += 1
        if first & 0x40:  # the newer header: the tag, then a length of one, two or five bytes
            tag, length = first & 0x3f, data[at]
            at += 1
            if 192 <= length < 224:
                length = ((length - 192) << 8) + data[at] + 192
                at += 1
            elif length == 255:
                length = int.from_bytes(data[at:at + 4], 'big')
                at += 4
            elif length >= 224:
                raise ValueError('a packet in pieces, which a key or a signature is not')
        else:
            tag, size = (first & 0x3c) >> 2, (1, 2, 4)[first & 3]
            length = int.from_bytes(data[at:at + size], 'big')
            at += size
        if at + length > len(data):
            raise ValueError('an OpenPGP packet that ends early')
        yield tag, data[at:at + length]
        at += length


def openpgp_fingerprint(body):
    """The fingerprint of a version 4 public key or subkey packet."""
    if not body or body[0] != 4:
        raise ValueError(f'a version {body[0] if body else "no"} key, not 4')
    return hashlib.sha1(b'\x99' + len(body).to_bytes(2, 'big') + body).hexdigest().upper()


def fingerprints(keyring):
    """The fingerprints of a keyring's keys, not their subkeys, in its order."""
    found = [openpgp_fingerprint(body) for tag, body in openpgp_packets(keyring) if tag == 6]
    if not found:
        raise ValueError('the repository key file holds no public key')
    return list(dict.fromkeys(found))


def apt_entry(keyring):
    """The apt repository's entry, which names the keys that sign its lists
    by their fingerprints. install-worker.sh writes the same file, for the
    real key, before the package is there to."""
    text = NOTE.sub('', (HERE / 'watchmymedia.sources').read_text())
    if text.count('@FINGERPRINTS@') != 1:
        raise ValueError('watchmymedia.sources has lost its @FINGERPRINTS@')
    return text.replace('@FINGERPRINTS@', ' '.join(fingerprints(keyring)))


def deb_version(version):
    """The version dpkg gives a package nfpm built from package_version's:
    a pre-release's - becomes ~, so 1.7.0~rc.1 sorts before 1.7.0."""
    return package_version(version).replace('-', '~', 1)


def apt_pin(version):
    """The worker's apt pin on its own version, so that only its update
    unit, which names a version, moves it."""
    text = NOTE.sub('', (HERE / 'watchmymedia-worker.pref').read_text())
    if text.count('@VERSION@') != 1:
        raise ValueError('watchmymedia-worker.pref has lost its @VERSION@')
    return text.replace('@VERSION@', deb_version(version))


def fill(text, package, kind=None, name='a template'):
    """A template with the package's name, its account and, for a format,
    deb or rpm in place of @PACKAGE@, @ACCOUNT@ and @INSTALL@."""
    text = NOTE.sub('', text).replace('@PACKAGE@', package).replace('@ACCOUNT@', PACKAGES[package][1])
    # Lines for one package alone, between "# server: begin" and "# server:
    # end" or the worker's: the other package's go, and the marks with them.
    for other, (block, _) in PACKAGES.items():
        if other != package:
            text = re.sub(BLOCK.format(block), '', text)
    text = MARK.sub('', text)
    if kind:
        text = text.replace('@INSTALL@', kind)
    if left := PLACEHOLDER.findall(text):
        raise ValueError(f'{name} still has {", ".join(sorted(set(left)))} for {package}')
    return text


def nfpm_config(package, with_repository, scripts):
    """nfpm.yaml for one package: its own blocks and not the other's, the
    repository's block only with a key, and its name and scripts filled in."""
    text = (HERE / 'nfpm.yaml').read_text()
    for block in [own for own, _ in PACKAGES.values()] + ['repository']:
        if not re.search(BLOCK.format(block), text):
            raise ValueError(f'nfpm.yaml has lost its "# {block}: begin" and "# {block}: end" lines')
    for other, (block, _) in PACKAGES.items():
        if other != package:
            text = re.sub(BLOCK.format(block), '', text)
    if not with_repository:
        text = re.sub(BLOCK.format('repository'), '', text)
    return fill(text.replace('@SCRIPTS@', str(scripts)), package, name='nfpm.yaml')


def source_date_epoch():
    """The commit's time, so the same commit builds the same files."""
    if os.environ.get('SOURCE_DATE_EPOCH'):
        return os.environ['SOURCE_DATE_EPOCH']
    try:
        result = subprocess.run(['git', '-C', str(ROOT), 'log', '-1', '--format=%ct'],
                                capture_output=True, text=True, check=False)
    except OSError:  # no git, as in a bare container
        return ''
    return result.stdout.strip() if result.returncode == 0 else ''


def build(version, binaries, ffmpeg, out, repository_key=None, signing_key=None, signing_key_id=None,
          arches=tuple(ARCHES), formats=FORMATS, nfpm=None, packages=tuple(PACKAGES)):
    """Builds the packages into out and returns their paths."""
    if bool(signing_key) != bool(signing_key_id):
        raise ValueError('a signing key needs the id of the subkey to sign with, and the id needs the key')
    if signing_key_id and not re.fullmatch(r'[0-9A-Fa-f]{16}', signing_key_id):
        raise ValueError('the signing subkey id is 16 hex digits, the last 16 of its fingerprint')
    out = pathlib.Path(out).resolve()
    nfpm = nfpm or subprocess.run([str(HERE / 'fetch-nfpm.sh')], check=True, capture_output=True,
                                  text=True).stdout.strip()
    armored = pathlib.Path(repository_key).read_text() if repository_key else None
    keyring = dearmor(armored) if armored else None
    entry = apt_entry(keyring) if keyring else None
    config = commented_config((ROOT / 'deploy/config.example.yaml').read_text())
    templates = {name: (HERE / name).read_text() for name in TEMPLATES}
    for name in packages:
        if name not in PACKAGES:
            raise ValueError(f'{name} is not one of the packages: {", ".join(PACKAGES)}')
    epoch = source_date_epoch()
    out.mkdir(parents=True, exist_ok=True)
    built_packages = []
    with tempfile.TemporaryDirectory(prefix='watchmymedia-packages-') as tmp:
        tmp = pathlib.Path(tmp)
        for arch in arches:
            server = pathlib.Path(binaries).resolve() / arch / 'watchmymedia'
            tools = pathlib.Path(ffmpeg).resolve() / ('linux-' + arch)
            for path in (server, tools / 'ffmpeg', tools / 'ffprobe', tools / 'VERSION'):
                if not path.is_file():
                    raise FileNotFoundError(f'{path} is missing: `make linux-packages` builds and fetches it')
        for package in packages:
            # One set of scripts for both formats, which tell dpkg's words from rpm's.
            scripts = tmp / package / 'scripts'
            scripts.mkdir(parents=True)
            for name in TEMPLATES:
                if name.startswith('scripts/'):
                    (scripts / name.removeprefix('scripts/')).write_text(fill(templates[name], package, name=name))
            (tmp / package / 'nfpm.yaml').write_text(nfpm_config(package, armored is not None, scripts))
            for arch, kind in ((arch, kind) for arch in arches for kind in formats):
                server = pathlib.Path(binaries).resolve() / arch / 'watchmymedia'
                tools = pathlib.Path(ffmpeg).resolve() / ('linux-' + arch)
                stage = tmp / package / f'{kind}-{arch}'
                stage.mkdir()
                # deb or rpm in each, so an installed file names only its own kind.
                for name in ('watchmymedia.sh', 'watchmymedia-worker.service', 'sysusers.conf'):
                    (stage / name.removesuffix('.sh')).write_text(fill(templates[name], package, kind, name))
                (stage / 'config.yaml').write_text(config)
                if package == 'watchmymedia-worker':
                    (stage / 'watchmymedia-worker.pref').write_text(apt_pin(version))
                if armored:
                    (stage / 'watchmymedia-archive-keyring.gpg').write_bytes(keyring)
                    (stage / 'watchmymedia.sources').write_text(entry)
                    (stage / 'RPM-GPG-KEY-watchmymedia').write_text(armored)
                target = tmp / 'out' / package / f'{kind}-{arch}'
                target.mkdir(parents=True)
                env = dict(os.environ, WMM_VERSION=package_version(version), WMM_ARCH=arch,
                           WMM_SERVER=str(server), WMM_FFMPEG=str(tools), WMM_STAGE=str(stage),
                           WMM_SIGNING_KEY=str(pathlib.Path(signing_key).resolve()) if signing_key else '',
                           WMM_SIGNING_KEY_ID=(signing_key_id or '').lower())
                if epoch:
                    env['SOURCE_DATE_EPOCH'] = epoch
                # nfpm reads the files nfpm.yaml names from the folder it runs in.
                subprocess.run([nfpm, 'package', '--config', str(tmp / package / 'nfpm.yaml'), '--packager', kind,
                                '--target', str(target)], cwd=HERE, env=env, check=True,
                               stdout=subprocess.DEVNULL)
                (built,) = target.iterdir()
                # One version in the folder: an earlier build's file would otherwise sit beside this one.
                # A version starts with a digit, so watchmymedia-* never takes the worker's .rpm.
                for earlier in out.glob(f'{package}_*_{arch}.deb' if kind == 'deb'
                                        else f'{package}-[0-9]*.{ARCHES[arch]}.rpm'):
                    earlier.unlink()
                shutil.move(str(built), str(out / built.name))
                built_packages.append(out / built.name)
    return built_packages


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument('--version', required=True, help='the release tag, or what `git describe` printed')
    parser.add_argument('--binaries', default=ROOT / 'build/linux',
                        help='the folder with <arch>/watchmymedia (default: build/linux)')
    parser.add_argument('--ffmpeg', default=ROOT / 'build/ffmpeg',
                        help='the folder with linux-<arch>/ffmpeg, ffprobe and VERSION (default: build/ffmpeg)')
    parser.add_argument('--out', default=ROOT / 'build/linux-packages',
                        help='where the packages go (default: build/linux-packages)')
    parser.add_argument('--repository-key', help="the repositories' armored public key")
    parser.add_argument('--signing-key', help='the OpenPGP secret key that signs the .rpm')
    parser.add_argument('--signing-key-id', help='the id of the subkey to sign with: 16 hex digits')
    parser.add_argument('--package', action='append', choices=sorted(PACKAGES), help='default: both')
    parser.add_argument('--arch', action='append', choices=sorted(ARCHES), help='default: both')
    parser.add_argument('--format', action='append', choices=FORMATS, help='default: both')
    args = parser.parse_args()
    try:
        packages = build(args.version, args.binaries, args.ffmpeg, args.out, args.repository_key,
                         args.signing_key, args.signing_key_id, args.arch or tuple(ARCHES),
                         args.format or FORMATS, packages=args.package or tuple(PACKAGES))
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        sys.exit(f'linux packages: {error}')
    for package in packages:
        print(f'{package.stat().st_size / 1e6:6.1f} MB  {package}')


if __name__ == '__main__':
    main()
