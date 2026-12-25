"""Tests for apps.py, which release.yml's check job and tag.sh ask which apps a release builds:
python3 -I -m unittest discover -s deploy/release -p '*_test.py'"""

import importlib.util
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
SCRIPT = ROOT / 'deploy/release/apps.py'


def load(path, name):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


apps = load(SCRIPT, 'apps')
changes = load(ROOT / 'deploy/ci/changes.py', 'changes')


class RulesTest(unittest.TestCase):
    def test_the_apps_are_the_release_jobs_and_their_files_exist(self):
        self.assertEqual(['ios', 'android', 'tv'], list(apps.APPS))
        # The TV app's files are the ones CI's TV jobs run for.
        self.assertEqual(changes.TV, apps.TV)
        self.assertIs(apps.TV, apps.APPS['tv']['files'])
        for app, rules in apps.APPS.items():
            self.assertLessEqual(set(rules), {'name', 'files', 'not', 'parts', 'endings'}, app)
            for path in [*rules['files'], *rules.get('not', [])]:
                with self.subTest(app=app, path=path):
                    self.assertEqual(path.endswith('/'), (ROOT / path).is_dir())
                    self.assertTrue((ROOT / path).exists())
            # What is left out of an app is inside it.
            for path in rules.get('not', []):
                self.assertTrue(any(path.startswith(mine) for mine in rules['files']), path)

    def test_an_app_changes_with_its_own_files_and_not_its_tests_guidance_or_generated_client(self):
        for path, expected in (
                ('apple/App/Home/HomeView.swift', {'ios'}),
                ('apple/TV/Player/PlayerView.swift', {'ios'}),
                ('apple/Kit/Sources/WMMPlayback/RealPlaybackController.swift', {'ios'}),
                ('apple/Kit/Package.resolved', {'ios'}),
                ('apple/project.yml', {'ios'}),
                ('apple/scripts/version.sh', {'ios'}),
                ('apple/Widgets/Widgets.swift', {'ios'}),
                # Tests, the fakes a Debug build links, the generator and
                # the client it writes, guidance, and a script's test.
                ('apple/UITests/LiveGuideTests.swift', set()),
                ('apple/TVUITests/GroupLabelTests.swift', set()),
                ('apple/Kit/Tests/WMMFeaturesTests/Browse/OneCardHomeTests.swift', set()),
                ('apple/Kit/Sources/WMMFakes/FakeLiveGuide.swift', set()),
                ('apple/Kit/Sources/WMMAPI/Generated/Types.swift', set()),
                ('apple/Tools/Package.swift', set()),
                ('apple/AGENTS.md', set()),
                ('apple/scripts/version_test.py', set()),
                ('android/app/src/main/kotlin/media/watchmy/client/MainActivity.kt', {'android'}),
                ('android/core/playback/src/main/kotlin/media/watchmy/client/core/playback/player/AudioInput.kt', {'android'}),
                ('android/gradle/libs.versions.toml', {'android'}),
                ('android/build-logic/src/main/kotlin/media/watchmy/client/buildlogic/VersionCode.kt', {'android'}),
                ('android/core/api/build.gradle.kts', {'android'}),
                ('android/core/playback/src/test/kotlin/media/watchmy/client/core/playback/ProfileTest.kt', set()),
                ('android/app/src/androidTest/kotlin/media/watchmy/client/HomeTest.kt', set()),
                ('android/core/api/src/main/kotlin/media/watchmy/client/core/api/apis/AiApi.kt', set()),
                ('android/core/api/src/main/kotlin/media/watchmy/client/core/api/models/ScenePerson.kt', set()),
                ('android/core/api/src/main/kotlin/media/watchmy/client/core/api/infrastructure/ApiClient.kt', set()),
                ('android/README.md', set()),
                ('web/tv/platform/samsung/avplay.ts', {'tv'}),
                ('web/tv/platform/samsung/public/config.xml', {'tv'}),
                ('web/tv/platform/lg/public/appinfo.json', {'tv'}),
                ('web/vite.tv.config.ts', {'tv'}),
                ('web/tv/platform/samsung/avplay.test.ts', set()),
                ('web/tv/README.md', set()),
                # A file whose name only starts like one of the TV app's.
                ('web/vite.tv.config.ts.bak', set()),
                # The server, the web app and what the TV app shares with it,
                # the API, the Mac and Windows apps, the workflows: no app's.
                ('server/internal/api/home.go', set()),
                ('web/src/lib/format.ts', set()),
                ('web/src/api/schema.d.ts', set()),
                ('web/package.json', set()),
                ('web/pnpm-lock.yaml', set()),
                ('api/openapi.json', set()),
                ('macos/Sources/WatchMyMedia/App.swift', set()),
                ('windows/tray/main.go', set()),
                ('.github/workflows/release.yml', set()),
                ('CHANGELOG.md', set()),
                ('Makefile', set())):
            with self.subTest(path=path):
                self.assertEqual(expected, {app for app in apps.APPS if apps.counts(path, app)})
        self.assertEqual({'ios': ['apple/App/A.swift'], 'android': [], 'tv': ['web/tv/a.ts', 'web/tv/b.ts']},
                         apps.changed(['apple/App/A.swift', 'server/a.go', 'web/tv/a.ts', 'web/tv/a.test.ts', 'web/tv/b.ts']))

    def test_tags_are_ordered_as_releases_are(self):
        tags = ['v1.2.3', 'v1.10.0', 'v1.2.3-rc.1', 'v1.2.3-beta.2', 'v1.2.3-beta.10', 'v1.2.3-alpha.1', 'v1.2.10', 'v2.0.0-beta.1',
                'v1.9.9']
        self.assertEqual(['v1.2.3-alpha.1', 'v1.2.3-beta.2', 'v1.2.3-beta.10', 'v1.2.3-rc.1', 'v1.2.3', 'v1.2.10', 'v1.9.9',
                          'v1.10.0', 'v2.0.0-beta.1'], sorted(tags, key=apps.order))
        for tag in ('1.2.3', 'v1.2', 'v1.2.3-beta', 'v1.2.3-gamma.1', 'v1.2.3-rc.1.2', 'vnext', 'v1.2.3 ', 'latest'):
            self.assertIsNone(apps.order(tag), tag)
        self.assertTrue(apps.is_release('v1.2.3'))
        self.assertFalse(apps.is_release('v1.2.3-rc.1'))

    def test_a_release_is_measured_from_the_last_release_and_a_beta_from_the_last_tag(self):
        tags = ['v1.0.0', 'v1.1.0-beta.1', 'v1.1.0-beta.2', 'v1.1.0', 'v1.1.1-beta.1', 'nightly', 'v9.0.0']
        everything = lambda tag: True
        for tag, expected in (
                # An app last built for a beta still needs the release's own build.
                ('v1.1.0', 'v1.0.0'),
                ('v1.1.1', 'v1.1.0'),
                ('v1.2.0', 'v1.1.0'),
                # A beta: whatever was tagged last, a release or a beta.
                ('v1.1.0-beta.2', 'v1.1.0-beta.1'),
                ('v1.1.0-beta.3', 'v1.1.0-beta.2'),
                ('v1.1.0-rc.1', 'v1.1.0-beta.2'),
                ('v1.1.1-beta.1', 'v1.1.0'),
                ('v1.1.1-beta.2', 'v1.1.1-beta.1'),
                # Nothing earlier: no release to measure from.
                ('v1.0.0', None),
                ('v0.9.0', None),
                ('v1.0.0-rc.1', None)):
            with self.subTest(tag=tag):
                self.assertEqual(expected, apps.before(tag, tags, everything))
        # Only a tag the tagged commit holds: one made on another line is passed over.
        self.assertEqual('v1.0.0', apps.before('v1.1.1', tags, lambda tag: tag != 'v1.1.0'))
        self.assertEqual('v1.1.0-beta.1', apps.before('v1.1.1-beta.1', tags, lambda tag: tag not in ('v1.1.0', 'v1.1.0-beta.2')))
        self.assertIsNone(apps.before('v1.1.1', tags, lambda tag: False))

    def test_a_manual_run_names_its_apps(self):
        for words, expected in (('ios', ['ios']), ('tv ios', ['ios', 'tv']), (' android,tv,\nandroid ', ['android', 'tv']),
                                ('ios android tv', ['ios', 'android', 'tv'])):
            self.assertEqual(expected, apps.named(words), words)
        for words in ('windows', 'ios macos', 'iOS', 'every', 'ios;id', '$(id)'):
            with self.assertRaisesRegex(ValueError, r'^apps: no app is named .+\. The apps: ios, android, tv$'):
                apps.named(words)
        for words in ('', '  ', ','):
            with self.assertRaisesRegex(ValueError, r'^apps: name the apps to build\. The apps: ios, android, tv$'):
                apps.named(words)


class RunTest(unittest.TestCase):
    """The script, and tag.sh with it, in a repository made for the test."""

    def setUp(self):
        self.root = pathlib.Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.origin = self.root / 'origin'
        self.origin.mkdir()
        self.env = {'PATH': os.environ['PATH'], 'HOME': str(self.root), 'GIT_CONFIG_GLOBAL': os.devnull,
                    'GIT_CONFIG_NOSYSTEM': '1', 'GIT_AUTHOR_NAME': 'Test', 'GIT_AUTHOR_EMAIL': 'test@example.com',
                    'GIT_COMMITTER_NAME': 'Test', 'GIT_COMMITTER_EMAIL': 'test@example.com'}
        self.git('init', '--quiet', '--initial-branch=main')
        self.commit({'server/main.go': 'package main\n', 'apple/App/Home.swift': '\n', 'android/app/src/main/App.kt': '\n',
                     'web/tv/app.ts': '\n'}, 'v1.0.0')

    def git(self, *args, cwd=None):
        return subprocess.run(['git', *args], cwd=cwd or self.origin, env=self.env, check=True, capture_output=True,
                              text=True).stdout.strip()

    def commit(self, files, tag=None):
        for path, text in files.items():
            (self.origin / path).parent.mkdir(parents=True, exist_ok=True)
            (self.origin / path).write_text(text)
        self.git('add', '--all')
        self.git('commit', '--quiet', '--message', 'Change')
        if tag:
            self.git('tag', '--annotate', '--message', tag, tag)
        return self.git('rev-parse', 'HEAD')

    def run_script(self, *args, cwd=None, **env):
        output, summary = self.root / 'output', self.root / 'summary'
        output.write_text('')
        summary.write_text('')
        result = subprocess.run([sys.executable, '-I', str(SCRIPT), *args], cwd=cwd or self.origin, capture_output=True, text=True,
                                env=dict(self.env, GITHUB_OUTPUT=str(output), GITHUB_STEP_SUMMARY=str(summary), **env))
        answers = dict(line.split('=', 1) for line in output.read_text().splitlines())
        return result, {app for app, answer in answers.items() if answer == 'true'}, answers, summary.read_text()

    def built(self, tag, **env):
        result, built, answers, summary = self.run_script(tag, **env)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(set(apps.APPS), set(answers))
        self.assertLessEqual(set(answers.values()), {'true', 'false'})
        self.assertIn(result.stdout.strip(), summary)
        return built, result.stdout

    def test_a_tag_builds_the_apps_that_changed_since_the_release_before(self):
        # The server alone: no app.
        self.commit({'server/main.go': 'package main\n\n', 'api/openapi.json': '{}\n', 'web/src/lib/format.ts': '\n',
                     'apple/Kit/Sources/WMMAPI/Types.swift': '\n', 'android/README.md': '\n', 'web/tv/app.test.ts': '\n'}, 'v1.0.1')
        built, printed = self.built('v1.0.1')
        self.assertEqual(set(), built)
        self.assertEqual('v1.0.1, measured from v1.0.0, the release before it.\n'
                         'ios      not built: nothing of the iPhone, iPad and Apple TV apps changed since v1.0.0\n'
                         'android  not built: nothing of the Android app changed since v1.0.0\n'
                         'tv       not built: nothing of the Samsung and LG TV apps changed since v1.0.0\n'
                         'To build one of those after all: gh workflow run release.yml --ref v1.0.1 -f apps=ios\n', printed)
        # Android, in a beta: Android.
        self.commit({'android/app/src/main/App.kt': '\n\n', 'android/app/src/main/Home.kt': '\n'}, 'v1.1.0-beta.1')
        built, printed = self.built('v1.1.0-beta.1')
        self.assertEqual({'android'}, built)
        self.assertIn('v1.1.0-beta.1, measured from v1.0.1, the release before it.\n', printed)
        self.assertIn('\nandroid  builds: android/app/src/main/App.kt and 1 more\n', printed)
        self.assertIn('-f apps=ios\n', printed)
        # The TV app, in the next beta: the TV app alone, measured from the first beta.
        self.commit({'web/tv/app.ts': '\n\n'}, 'v1.1.0-beta.2')
        built, printed = self.built('v1.1.0-beta.2')
        self.assertEqual({'tv'}, built)
        self.assertIn('v1.1.0-beta.2, measured from v1.1.0-beta.1, the tag before it.\n', printed)
        self.assertIn('\ntv       builds: web/tv/app.ts\n', printed)
        # The release: both, since each was last built for a beta, and not
        # the iPhone app, which has not changed since the last release.
        self.commit({'CHANGELOG.md': '\n'}, 'v1.1.0')
        built, printed = self.built('v1.1.0')
        self.assertEqual({'android', 'tv'}, built)
        self.assertIn('v1.1.0, measured from v1.0.1, the release before it.\n', printed)
        # Every app: no line about building one after all.
        self.commit({'apple/App/Home.swift': '\n\n', 'android/app/src/main/App.kt': '\n', 'web/tv/app.ts': '\n'}, 'v1.2.0')
        built, printed = self.built('v1.2.0')
        self.assertEqual({'ios', 'android', 'tv'}, built)
        self.assertNotIn('gh workflow run', printed)
        # An earlier tag's answer is the same whatever was tagged since.
        result, built, _, _ = self.run_script('v1.0.1', 'v1.0.1')
        self.assertEqual((0, set()), (result.returncode, built))
        result, built, _, _ = self.run_script('v1.1.0-beta.2', 'v1.1.0-beta.2')
        self.assertEqual((0, {'tv'}), (result.returncode, built))

    def test_it_measures_at_a_commit_before_the_tag_exists(self):
        # As tag.sh asks: the tag is not made yet, and HEAD is elsewhere.
        commit = self.commit({'apple/TV/Player.swift': '\n'})
        self.commit({'android/app/src/main/App.kt': '\n\n'})
        result, built, _, _ = self.run_script('v1.0.1', commit)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual({'ios'}, built)
        self.assertEqual({'ios', 'android'}, self.built('v1.0.1')[0])
        # A tag on another line is not what this one is measured from.
        self.git('checkout', '--quiet', '-b', 'side', 'v1.0.0')
        self.commit({'web/tv/app.ts': '\n\n'}, 'v1.0.5')
        self.git('checkout', '--quiet', 'main')
        built, printed = self.built('v1.1.0')
        self.assertEqual({'ios', 'android'}, built)
        self.assertIn('measured from v1.0.0,', printed)

    def test_with_nothing_to_measure_from_every_app_builds(self):
        built, printed = self.built('v1.0.0')
        self.assertEqual(set(apps.APPS), built)
        self.assertIn('v1.0.0: nothing to measure from.\n', printed)
        self.assertIn('ios      builds: there is no release before this one to compare with\n', printed)
        # A clone without the history between the tags: every app, and it says why.
        shallow = self.root / 'shallow'
        self.commit({'server/main.go': 'package main\n\n'}, 'v1.0.1')
        self.git('clone', '--quiet', '--depth=1', '--branch=v1.0.1', f'file://{self.origin}', str(shallow), cwd=self.root)
        self.git('fetch', '--quiet', '--depth=1', 'origin', 'refs/tags/v1.0.0:refs/tags/v1.0.0', cwd=shallow)
        result, built, _, _ = self.run_script('v1.0.1', cwd=shallow)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(set(apps.APPS), built)
        # Whatever stops it from reading the change (here, no repository): every app, and it says why.
        result, built, _, _ = self.run_script('v1.0.1', cwd=self.root)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(set(apps.APPS), built)
        self.assertRegex(result.stdout, r'(?m)^android  builds: what changed could not be read \(.+\)$')
        self.assertIn('v1.0.1: nothing to measure from.\n', result.stdout)

    def test_a_manual_run_builds_what_it_names_and_nothing_else(self):
        self.commit({'android/app/src/main/App.kt': '\n\n'}, 'v1.0.1')
        built, printed = self.built('v1.0.1', EVENT='workflow_dispatch', APPS='ios tv')
        self.assertEqual({'ios', 'tv'}, built)
        self.assertEqual('v1.0.1, started by hand: the apps it names and nothing else.\n'
                         'ios      builds: named in the manual run\n'
                         'android  not built: the run does not name it\n'
                         'tv       builds: named in the manual run\n', printed)
        # The words are a manual run's alone.
        self.assertEqual({'android'}, self.built('v1.0.1', EVENT='push', APPS='ios tv')[0])
        # A name that is no app, or none: the job fails with nothing answered.
        for words in ('ios windows', ''):
            result, _, answers, summary = self.run_script('v1.0.1', EVENT='workflow_dispatch', APPS=words)
            self.assertEqual(1, result.returncode)
            self.assertIn('The apps: ios, android, tv', result.stderr)
            self.assertEqual(({}, ''), (answers, summary))

    def test_a_tag_that_is_no_release_is_refused(self):
        for args in ([], ['main'], ['v1.2'], ['v1.0.1', 'HEAD', 'more']):
            result, _, answers, _ = self.run_script(*args)
            self.assertEqual(1, result.returncode)
            self.assertIn('usage: apps.py vMAJOR.MINOR.PATCH', result.stderr)
            self.assertEqual({}, answers)

    def tagging(self, tag):
        """Runs tag.sh in a clone, with nothing to answer its question: what it showed before it stopped."""
        clone = self.root / 'clone'
        if clone.exists():
            shutil.rmtree(clone)
        self.git('clone', '--quiet', f'file://{self.origin}', str(clone), cwd=self.root)
        result = subprocess.run(['bash', 'deploy/release/tag.sh', tag], cwd=clone, env=self.env, capture_output=True, text=True,
                                stdin=subprocess.DEVNULL)
        self.assertEqual(1, result.returncode, result.stdout + result.stderr)
        self.assertIn('not a terminal, so cannot ask', result.stderr)
        self.assertEqual('', self.git('tag', '--list', tag, cwd=clone))
        self.assertEqual('', self.git('tag', '--list', tag))
        return result.stdout

    def test_tagging_shows_which_apps_the_release_builds(self):
        # The scripts tag.sh runs, as they are here, each still a program.
        for path in ('deploy/release/tag.sh', 'deploy/release/apps.py', 'deploy/release/notes.sh', 'deploy/release/floor.sh',
                     'apple/scripts/version.sh', 'server/internal/workers/testdata/worker-floor.txt'):
            (self.origin / path).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(ROOT / path, self.origin / path)
        files = {'CHANGELOG.md': '# Changelog\n\n## 9.0.1\n\nFixes.\n\n## 9.0.0\n\nA release.\n'}
        files['web/tv/platform/samsung/public/config.xml'] = '<widget xmlns="http://www.w3.org/ns/widgets" version="9.0.0"/>\n'
        files['web/tv/platform/lg/public/appinfo.json'] = '{"version": "9.0.0"}\n'
        self.commit(files, 'v9.0.0')
        # The server alone.
        self.commit({'server/main.go': 'package main\n\n'})
        shown = self.tagging('v9.0.1')
        self.assertIn('builds the server, the Linux packages, the Mac and\nWindows apps and the image, and of the other apps those '
                      'that changed:\n\n    v9.0.1, measured from v9.0.0, the release before it.\n', shown)
        self.assertIn('    tv       not built: nothing of the Samsung and LG TV apps changed since v9.0.0\n', shown)
        self.assertNotIn('are numbered', shown)
        self.assertNotIn('every app', shown)
        # The TV app changed and still carries the last release's number.
        self.commit({'web/tv/app.ts': '\n\n\n'})
        shown = self.tagging('v9.0.1')
        self.assertIn('    tv       builds: web/tv/app.ts\n', shown)
        self.assertIn('\n    The TV apps are numbered 9.0.0 (Samsung) and 9.0.0 (LG), not 9.0.1: the tv job will stop\n', shown)
        # Numbered for the release, a beta of it too.
        self.commit({'web/tv/platform/samsung/public/config.xml': '<widget xmlns="http://www.w3.org/ns/widgets" version="9.0.1"/>\n',
                     'web/tv/platform/lg/public/appinfo.json': '{"version": "9.0.1"}\n',
                     'CHANGELOG.md': '# Changelog\n\n## 9.0.1\n\nFixes.\n\n## 9.0.0\n\nA release.\n\n'})
        for tag in ('v9.0.1', 'v9.0.1-beta.1'):
            shown = self.tagging(tag)
            self.assertIn('    tv       builds: web/tv/', shown)
            self.assertNotIn('are numbered', shown)


if __name__ == '__main__':
    unittest.main()
