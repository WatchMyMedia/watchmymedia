#!/usr/bin/env python3
"""Package the built Fire TV app for Vega OS as .vpkg files with Amazon's Vega CLI.

This checks the build and the shell (bundle.py), puts the page and the icon
in the shell (vega/assets/, which git ignores), has the shell's own build
make the packages, has Vega's packaging tool check them, and copies two to
build/vega/:

  - <id>_<version>_armv7.vpkg, the release build for Fire TV devices, which
    are all 32-bit: the one to upload to Amazon's Developer Console;
  - <id>_<version>_virtual_device_<architecture>.vpkg, the same for the Vega
    Virtual Device on this computer (aarch64 on a Mac with Apple silicon).

The Vega CLI leaves its own test signature on each; there is no key of ours
to sign with.

The version is the TV app's own, TV_APP_VERSION in web/tv/session/device.ts,
which About and the server's devices list say and Samsung's and LG's packages
carry too: raising it there raises it here. --version gives a pre-release of
it (3.6.0-beta.1). The build number comes from the version, by the Android
app's rule for its version code, so a later version's is always higher:
Amazon refuses an upload whose number isn't above the last one's, and a Fire
TV won't install one below what it has. --build-number gives another, for
uploading the same version twice.

--debug makes the debug build for the Virtual Device alone, whose page
DevTools can open (vega/README.md).

It needs the Vega SDK (vega on PATH: source ~/vega/env) and the shell's
dependencies (npm ci in vega/).

    python3 -I deploy/vega/package.py --app web/dist-vega [--version 3.6.0-beta.1]
"""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]
SHELL = ROOT / 'vega'
SIGNING_SUFFIXES = {'.p12', '.p8', '.key', '.pem', '.cer', '.pfx', '.jks', '.keystore'}
# What Amazon takes: every Fire TV on Vega OS runs 32-bit apps.
DEVICE = 'armv7'
APP_VERSION = ROOT / 'web/tv/session/device.ts'
VERSION = re.compile(r'(\d+)\.(\d+)\.(\d+)(?:-(alpha|beta|rc)\.?(\d+)?)?')


def bundle():
    spec = importlib.util.spec_from_file_location('vega_bundle', Path(__file__).resolve().parent / 'bundle.py')
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def validate_app(app):
    if not (app / 'index.html').is_file():
        raise RuntimeError(f'{app} has no index.html: run pnpm build:vega in web/ first.')
    if any(path.is_symlink() or path.suffix.lower() in SIGNING_SUFFIXES for path in app.rglob('*')):
        raise RuntimeError('The built app must not contain symlinks or signing material.')
    found = bundle().problems(app)
    if found:
        raise RuntimeError('; '.join(found))


def build_number(version):
    """versionCodeOf in android/build-logic (VersionCode.kt): 3.6.0-beta.1 is 30600031 and 3.6.0 is 30600099."""
    match = VERSION.fullmatch(version)
    if not match:
        raise RuntimeError(f'{version} is not major.minor.patch, optionally with -alpha.N, -beta.N or -rc.N.')
    major, minor, patch, last = *(int(part) for part in match.groups()[:3]), int(match[5] or 0)
    if major > 99 or minor > 99 or patch > 499 or last > 29:
        raise RuntimeError(f'{version} is out of range for a build number.')
    return major * 10_000_000 + minor * 100_000 + patch * 100 + {'alpha': last, 'beta': 30 + last, 'rc': 60 + last, None: 99}[match[4]]


def app_version(path=APP_VERSION):
    """The version the TV app's page carries, for every make of TV."""
    match = re.search(r"^export const TV_APP_VERSION = '(\d+\.\d+\.\d+)'$", path.read_text(encoding='utf-8'), re.M)
    if not match:
        raise RuntimeError(f'{path} has no TV_APP_VERSION of three numbers.')
    return match[1]


def check_built(app, carried):
    """A page built before TV_APP_VERSION was raised would say the old version under the new one's number."""
    if not any(re.search(rf'''["'`]{re.escape(carried)}["'`]''', script.read_text(encoding='utf-8')) for script in app.rglob('*.js')):
        raise RuntimeError(f'{app} was not built from version {carried}: run pnpm build:vega in web/ again.')


def version_to_build(asked, carried):
    """The version asked for, held to the one the app carries: its release, or a pre-release of it."""
    if asked is None:
        return carried
    asked = asked.removeprefix('v')
    if asked != carried and not (VERSION.fullmatch(asked) and asked.split('-')[0] == carried):
        raise RuntimeError(f'The TV app is version {carried}, so it can\'t be packaged as {asked}: raise TV_APP_VERSION first (web/tv/AGENTS.md).')
    return asked


def virtual_device():
    """The Virtual Device's architecture: this computer's."""
    return 'aarch64' if platform.machine().lower() in ('arm64', 'aarch64') else 'x86_64'


def package_name(app_id, version, architecture, debug=False):
    if architecture == DEVICE:
        return f'{app_id}_{version}_{architecture}.vpkg'
    return f'{app_id}_{version}_virtual_device_{architecture}{"_debug" if debug else ""}.vpkg'


def put_in_shell(app, icon, version, shell=SHELL):
    """The page, its version and the icon, as the shell and its manifest name them, in place of what an earlier build left."""
    page = shell / 'assets/app'
    shutil.rmtree(page, ignore_errors=True)
    shutil.copytree(app, page)
    (shell / 'assets/image').mkdir(parents=True, exist_ok=True)
    shutil.copyfile(icon, shell / 'assets/image/icon.png')
    (shell / 'assets/version.json').write_text(json.dumps({'version': version}) + '\n', encoding='utf-8')


def check_package(vega, package, app_id, version, number):
    """Vega's own check of a package, and its reading of what it is: the one asked for."""
    subprocess.run([vega, 'exec', 'vpt', 'validate', str(package)], check=True)
    told = subprocess.run([vega, 'exec', 'vpt', 'info', str(package), '--json'], check=True, capture_output=True, text=True).stdout
    info = json.loads(told)
    if (info.get('id'), info.get('version'), info.get('build_number')) != (app_id, version, number):
        raise RuntimeError(f'{package.name} says it is {info.get("id")} {info.get("version")} ({info.get("build_number")}), not {app_id} {version} ({number}).')


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument('--app', required=True, type=Path, help='The built Fire TV page (web/dist-vega)')
    parser.add_argument('--version', help="The package's version: the app's own, or a pre-release of it (default: the app's own)")
    parser.add_argument('--build-number', type=int, help='A build number other than the one the version gives')
    parser.add_argument('--debug', action='store_true', help='Make only the debug build for the Virtual Device')
    parser.add_argument('--out', type=Path, default=ROOT / 'build/vega', help='Where the packages go')
    args = parser.parse_args()
    vega = shutil.which('vega')
    if not vega:
        parser.error('The Vega CLI is not on PATH: install the Vega SDK, then source ~/vega/env.')
    react_native = SHELL / 'node_modules/.bin/react-native'
    if not react_native.is_file():
        parser.error('The shell\'s dependencies are not installed: run npm ci in vega/.')
    app = args.app.resolve()
    validate_app(app)
    checks = bundle()
    carried = app_version()
    check_built(app, carried)
    version = version_to_build(args.version, carried)
    number = args.build_number or build_number(version)

    put_in_shell(app, checks.ICON, carried)
    kind = 'Debug' if args.debug else 'Release'
    built = SHELL / 'build'
    shutil.rmtree(built, ignore_errors=True)
    # A CI value in the environment stops the build from asking anything.
    subprocess.run([str(react_native), 'build-vega', '--build-type', kind, '--build-version', version, '--build-number', str(number)],
                   cwd=SHELL, env={**os.environ, 'CI': '1'}, check=True)

    args.out.mkdir(parents=True, exist_ok=True)
    made = []
    for architecture in [virtual_device()] if args.debug else [DEVICE, virtual_device()]:
        packages = list((built / f'{architecture}-{kind.lower()}').glob('*.vpkg'))
        if len(packages) != 1:
            raise RuntimeError(f'The Vega build made {len(packages)} packages for {architecture}, not one.')
        check_package(vega, packages[0], checks.APP_ID, version, number)
        final = args.out / package_name(checks.APP_ID, version, architecture, args.debug)
        shutil.copyfile(packages[0], final)
        made.append(final)
    for path in made:
        print(f'Packaged: {path} ({path.stat().st_size:,} bytes), version {version}, build {number}')
    if not args.debug:
        print(f'{made[0].name} is the one for Amazon\'s Developer Console.')
    print(f'On the Virtual Device: vega device install-app -p {made[-1]} -d VirtualDevice')


if __name__ == '__main__':
    try:
        main()
    except (subprocess.CalledProcessError, RuntimeError, OSError, ValueError) as error:
        print(f'Package failed: {error}', file=sys.stderr)
        sys.exit(1)
