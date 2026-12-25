#!/usr/bin/env python3
"""Check that the built Fire TV app loads on Vega OS and packages for Amazon.

The Fire TV app for Vega OS is the Samsung and LG TV app in the WebView of a
small Vega app, the shell in vega/. Its page loads from file:// in the
package, so it gets Samsung's checks (../samsung/bundle.py: one classic
script and one stylesheet, nothing newer than its engine, nothing file://
refuses). The engine is at least Chromium 130: that is the version in the
WebView's User-Agent in Amazon's own documentation of a Fire TV on Vega,
while the Virtual Device has 144. Vega updates the engine with the system,
so the oldest one seen is the floor.

Then the shell's manifest (pnpm check:vega in web/, and CI's vega job),
failing when:

  - it isn't there, isn't TOML, or lacks what Amazon requires: the id
    (media.watchmy.client, the Android app's on the same listing, which
    never changes), a title, the icon, the Vega version it is for, and the
    main category, without which the app isn't on the Fire TV's Home and
    Amazon refuses it;
  - it carries a version or a build number: package.py gives the package
    both, from the TV app's own version, and a second copy would go stale;
  - the app couldn't reach a server on a home network: Vega lets plain http
    through only to the addresses the manifest names, and a server's
    address is whatever its owner gave it;
  - it asks for a privilege: the app needs none, and Amazon asks what each
    is for;
  - the icon the packaging puts in isn't a PNG of 512 × 512 and at most 1
    MB, as Amazon asks.

    python3 -I deploy/vega/bundle.py [web/dist-vega]
"""
import importlib.util
import pathlib
import sys
import tomllib

ROOT = pathlib.Path(__file__).resolve().parents[2]
APP_ID = 'media.watchmy.client'
COMPONENT = f'{APP_ID}.main'
MANIFEST = ROOT / 'vega/manifest.toml'
# Its own: the Fire TV's Home draws the icon across a 16:9 tile and cuts off what is above
# and below, so the art sits in the middle 288 px (brand/export is generated).
ICON = ROOT / 'brand/export/vega/icon-512.png'
ICON_SIZE = 512
ICON_BYTES = 1_000_000
FLOOR = 130


def _load(path, name):
    spec = importlib.util.spec_from_file_location(name, ROOT / path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def read_manifest(path=MANIFEST):
    return tomllib.loads(path.read_text(encoding='utf-8'))


def manifest_problems(path=MANIFEST):
    if not path.is_file():
        return ['manifest.toml is missing']
    try:
        manifest = read_manifest(path)
    except ValueError:
        return ['manifest.toml is not TOML']
    found = []
    package = manifest.get('package', {})
    if package.get('id') != APP_ID:
        found.append(f'manifest.toml id is {package.get("id")!r}, not {APP_ID}: the id never changes after the first upload')
    for key in ('version', 'build-number'):
        if key in package:
            found.append(f'manifest.toml carries a {key}: leave it out, since package.py gives the package its own from the TV app\'s version')
    if not str(package.get('title', '')).strip():
        found.append('manifest.toml needs a title')
    if package.get('icon') != '@image/icon.png':
        found.append('manifest.toml icon must be @image/icon.png, where the packaging puts the icon')
    if not {'min', 'target'} <= manifest.get('os', {}).get('version', {}).keys():
        found.append('manifest.toml needs [os.version] min and target: the Vega OS the app is for')
    components = manifest.get('components', {}).get('interactive', [])
    if [component.get('id') for component in components] != [COMPONENT]:
        found.append(f'manifest.toml needs one interactive component, {COMPONENT}, the name app.json registers')
    elif 'com.amazon.category.main' not in components[0].get('categories', []):
        found.append('manifest.toml needs the category com.amazon.category.main, or the app is not on the Fire TV\'s Home')
    if manifest.get('network-traffic-policy', {}).get('cleartext', {}).get('allowed-domains') != ['*']:
        found.append('manifest.toml must let plain http through to every address: a server is wherever its owner put it')
    if manifest.get('needs', {}).get('privilege'):
        found.append('manifest.toml asks for a privilege, and the app needs none')
    return found


def icon_problems(path=ICON):
    if not path.is_file():
        return [f'{path.name} is missing']
    size = _load('deploy/lg/bundle.py', 'lg_bundle').png_size(path)
    if size != (ICON_SIZE, ICON_SIZE) or path.stat().st_size > ICON_BYTES:
        return [f'{path.name} must be a {ICON_SIZE}×{ICON_SIZE} PNG of at most 1 MB, as Amazon asks for the icon']
    return []


def problems(app, manifest=MANIFEST, icon=ICON):
    """What keeps the page in this folder from loading on a Fire TV, or the shell around it from packaging for Amazon."""
    page = _load('deploy/samsung/bundle.py', 'samsung_bundle').problems(app, package=(), floor=FLOOR)
    return page + manifest_problems(manifest) + icon_problems(icon)


def main(argv):
    app = pathlib.Path(argv[1]) if len(argv) > 1 else ROOT / 'web/dist-vega'
    if not app.is_dir():
        sys.exit(f'{app} is not there: run pnpm build:vega in web/ first.')
    found = problems(app)
    for problem in found:
        print(f'{app}: {problem}', file=sys.stderr)
    if found:
        sys.exit(f'{len(found)} problem{"s" if len(found) > 1 else ""}: the Fire TV app runs in Chromium {FLOOR} from file://, in the shell vega/manifest.toml describes.')
    files = sorted(str(path.relative_to(app)) for path in app.rglob('*') if path.is_file())
    print(f'{app} loads in Chromium {FLOOR} from file://, in a shell that packages for Vega OS: {", ".join(files)}')


if __name__ == '__main__':
    main(sys.argv)
