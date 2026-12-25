"""The check that a built Fire TV app loads on Vega OS and packages for Amazon."""
import importlib.util
import pathlib
import subprocess
import sys
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).with_name('bundle.py')
ROOT = pathlib.Path(__file__).resolve().parents[2]


def load(path, name):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


bundle = load(SCRIPT, 'vega_bundle')
png = load(ROOT / 'deploy/lg/bundle_test.py', 'lg_bundle_test').png

PAGE = ('<!doctype html>\n<html lang="en">\n<head>\n  <script defer src="./assets/index-a1.js"></script>\n'
        '  <link rel="stylesheet" href="./assets/style-b2.css">\n</head>\n<body><div id="root"></div></body>\n</html>\n')
MANIFEST = '''schema-version = 1

[package]
title = "WatchMyMedia"
id = "media.watchmy.client"
icon = "@image/icon.png"

[os.version]
min = "2.0"
target = "2.0"

[[components.interactive]]
id = "media.watchmy.client.main"
runtime-module = "/com.amazon.kepler.runtime.react_native_kepler_4@IReactNativeKepler_0"
launch-type = "singleton"
categories = ["com.amazon.category.main"]

[network-traffic-policy.cleartext]
allowed-domains = ["*"]
'''


class AppTest(unittest.TestCase):
    def folder(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        return pathlib.Path(folder.name)

    def app(self):
        app = self.folder()
        (app / 'assets').mkdir()
        (app / 'index.html').write_text(PAGE)
        (app / 'assets/index-a1.js').write_text('(function(){})()')
        (app / 'assets/style-b2.css').write_text('a{color:red}')
        return app

    def manifest(self, text=MANIFEST):
        path = self.folder() / 'manifest.toml'
        path.write_text(text)
        return path

    def test_a_complete_build_passes(self):
        self.assertEqual([], bundle.problems(self.app(), self.manifest()))

    def test_samsungs_checks_apply_with_the_webviews_engine(self):
        app = self.app()
        # From Chrome 110: too new for a Samsung or LG TV, not for this one.
        (app / 'assets/index-a1.js').write_text('a.toSorted()')
        self.assertEqual([], bundle.problems(app, self.manifest()))
        (app / 'index.html').write_text(PAGE.replace('<script defer', '<script type="module" crossorigin'))
        self.assertNotEqual([], bundle.problems(app, self.manifest()))

    def test_the_manifest_must_be_there_and_be_toml(self):
        self.assertEqual(['manifest.toml is missing'], bundle.manifest_problems(self.folder() / 'manifest.toml'))
        self.assertEqual(['manifest.toml is not TOML'], bundle.manifest_problems(self.manifest('[package')))

    def test_what_amazon_and_a_home_server_need(self):
        for old, new, words in (
                ('id = "media.watchmy.client"\n', 'id = "com.example.other"\n', 'never changes'),
                ('title = "WatchMyMedia"', 'title = " "', 'title'),
                ('@image/icon.png', '@image/other.png', 'icon'),
                ('target = "2.0"\n', '', '[os.version]'),
                ('"media.watchmy.client.main"', '"media.watchmy.client.tv"', 'component'),
                ('["com.amazon.category.main"]', '[]', 'category'),
                ('allowed-domains = ["*"]', 'allowed-domains = ["192.168.1.20"]', 'plain http'),
                ('[os.version]', '[[needs.privilege]]\nid = "com.amazon.privilege.x"\n\n[os.version]', 'privilege'),
                ('icon = ', 'version = "3.5.0"\nicon = ', 'version'),
                ('icon = ', 'build-number = 1\nicon = ', 'build-number')):
            with self.subTest(words=words):
                self.assertIn(old, MANIFEST)
                found = bundle.manifest_problems(self.manifest(MANIFEST.replace(old, new, 1)))
                self.assertEqual(1, len(found), found)
                self.assertIn(words, found[0])

    def test_the_icon_is_amazons_size(self):
        icon = self.folder() / 'icon.png'
        self.assertEqual(['icon.png is missing'], bundle.icon_problems(icon))
        icon.write_bytes(png(512))
        self.assertEqual([], bundle.icon_problems(icon))
        icon.write_bytes(png(400))
        self.assertIn('512×512', bundle.icon_problems(icon)[0])
        icon.write_bytes(png(512) + b'\0' * 1_000_000)
        self.assertIn('1 MB', bundle.icon_problems(icon)[0])

    def test_the_command_says_what_is_wrong(self):
        app = self.app()
        (app / 'index.html').unlink()
        run = subprocess.run([sys.executable, '-I', str(SCRIPT), str(app)], capture_output=True, text=True)
        self.assertEqual(1, run.returncode)
        self.assertIn('index.html', run.stderr)
        ok = subprocess.run([sys.executable, '-I', str(SCRIPT), str(self.app())], capture_output=True, text=True)
        self.assertEqual(0, ok.returncode, ok.stderr)


class SourceTest(unittest.TestCase):
    def test_the_shells_own_manifest_and_icon_pass(self):
        self.assertEqual([], bundle.manifest_problems())
        self.assertEqual([], bundle.icon_problems())


if __name__ == '__main__':
    unittest.main()
