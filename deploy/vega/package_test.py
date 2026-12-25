"""How the Fire TV app for Vega OS is numbered and put in its package."""
import importlib.util
import json
import pathlib
import re
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('vega_package', pathlib.Path(__file__).with_name('package.py'))
package = importlib.util.module_from_spec(spec)
spec.loader.exec_module(package)


class VersionTest(unittest.TestCase):
    def test_the_version_is_the_tv_apps_own_as_samsungs_and_lgs_packages_carry_it(self):
        lg = json.loads((ROOT / 'web/tv/platform/lg/public/appinfo.json').read_text())
        self.assertEqual(lg['version'], package.app_version())

    def test_a_source_without_a_version_stops_the_package(self):
        with tempfile.TemporaryDirectory() as folder:
            source = pathlib.Path(folder) / 'device.ts'
            source.write_text("export const OTHER = '3.5.0'\n")
            with self.assertRaisesRegex(RuntimeError, 'TV_APP_VERSION'):
                package.app_version(source)

    def test_a_build_is_of_the_version_the_app_carries(self):
        self.assertEqual('3.6.0', package.version_to_build(None, '3.6.0'))
        self.assertEqual('3.6.0', package.version_to_build('v3.6.0', '3.6.0'))
        self.assertEqual('3.6.0-beta.1', package.version_to_build('v3.6.0-beta.1', '3.6.0'))
        for asked in ('3.6.1', '3.5.0-beta.1', '3.6.0-nightly', '3.6'):
            with self.subTest(asked=asked), self.assertRaisesRegex(RuntimeError, 'raise TV_APP_VERSION'):
                package.version_to_build(asked, '3.6.0')

    def test_build_numbers_rise_from_a_pre_release_to_its_release_and_on(self):
        versions = ['3.5.1', '3.6.0-alpha.1', '3.6.0-beta.1', '3.6.0-beta.2', '3.6.0-rc.1', '3.6.0', '3.6.1', '3.10.0', '4.0.0']
        numbers = [package.build_number(version) for version in versions]
        self.assertEqual(sorted(set(numbers)), numbers)
        self.assertEqual([30500199, 30600031, 30600099], [numbers[0], numbers[2], numbers[5]])
        for version in ('3.6', '100.0.0', '3.6.500', '3.6.0-beta.30'):
            with self.subTest(version=version), self.assertRaises(RuntimeError):
                package.build_number(version)


class ContentsTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = pathlib.Path(folder.name)
        self.app = self.root / 'app'
        self.app.mkdir()
        (self.app / 'index.html').write_text('<!doctype html>')

    def test_the_shell_gets_the_page_its_version_and_the_icon_and_nothing_old(self):
        shell, icon = self.root / 'vega', self.root / 'some-icon.png'
        icon.write_bytes(b'icon')
        (shell / 'assets/app/assets').mkdir(parents=True)
        (shell / 'assets/app/assets/index-old.js').write_text('old')
        package.put_in_shell(self.app, icon, '3.6.0', shell)
        files = {str(path.relative_to(shell / 'assets')) for path in (shell / 'assets').rglob('*') if path.is_file()}
        self.assertEqual({'app/index.html', 'image/icon.png', 'version.json'}, files)
        self.assertEqual({'version': '3.6.0'}, json.loads((shell / 'assets/version.json').read_text()))

    def test_a_page_built_before_the_version_was_raised_is_refused(self):
        (self.app / 'assets').mkdir()
        (self.app / 'assets/index-a1.js').write_text('const v=`3.6.0`')
        package.check_built(self.app, '3.6.0')
        with self.assertRaisesRegex(RuntimeError, 'build:vega'):
            package.check_built(self.app, '3.6.1')

    def test_signing_files_and_links_are_refused(self):
        (self.app / 'author.p12').touch()
        with self.assertRaisesRegex(RuntimeError, 'signing material'):
            package.validate_app(self.app)
        (self.app / 'author.p12').unlink()
        (self.app / 'link').symlink_to(self.root)
        with self.assertRaisesRegex(RuntimeError, 'symlinks'):
            package.validate_app(self.app)

    def test_a_name_says_which_device_a_package_is_for(self):
        name = package.package_name
        self.assertEqual('media.watchmy.client_3.6.0_armv7.vpkg', name('media.watchmy.client', '3.6.0', 'armv7'))
        self.assertEqual('media.watchmy.client_3.6.0_virtual_device_aarch64_debug.vpkg', name('media.watchmy.client', '3.6.0', 'aarch64', True))

    def test_the_folders_the_packaging_fills_are_ignored_by_git(self):
        ignored = (ROOT / '.gitignore').read_text().splitlines()
        for folder in ('/vega/assets/', '/vega/build/', '/vega/node_modules/', '/web/dist-vega/'):
            self.assertIn(folder, ignored)


if __name__ == '__main__':
    unittest.main()
