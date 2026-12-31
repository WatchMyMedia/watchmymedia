"""Each CI job runs for what it builds or tests, and for nothing else."""
import importlib.util
import json
import os
import pathlib
import re
import subprocess
import sys
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
SCRIPT = ROOT / 'deploy/ci/changes.py'
spec = importlib.util.spec_from_file_location('changes', SCRIPT)
changes = importlib.util.module_from_spec(spec)
spec.loader.exec_module(changes)

# The areas each job waits for. scripts runs for every change, and
# windows-signing only when asked by hand.
GATES = {'server': ['server'], 'server-macos': ['server', 'mac-updater'], 'server-race': ['race'], 'contract': ['contract'],
         'web': ['web'], 'samsung': ['samsung'], 'lg': ['lg'], 'vega': ['vega'], 'docker': ['docker'], 'android': ['android'], 'gradle-caches': ['android'],
         'apple': ['apple', 'apple-api'], 'apple-tv': ['apple-tv'], 'windows-server': ['windows'],
         'windows-live-tv': ['windows'], 'windows-app': ['windows-app'], 'windows-update': ['windows-app'],
         'linux-packages': ['linux-packages'],
         'linux-packages-install': ['linux-packages'], 'macos-app': ['macos-app']}
UNGATED = {'changes', 'scripts', 'windows-signing'}


def workflow():
    return (ROOT / changes.WORKFLOW).read_text()


def jobs():
    return dict(changes.JOB.findall(workflow().partition('\njobs:\n')[2]))


def running(why):
    return {area for area, started in why.items() if started}


class RulesTest(unittest.TestCase):
    def test_a_change_runs_the_jobs_built_from_it_and_no_others(self):
        server = {'server', 'race', 'contract', 'docker', 'windows'}
        # The Windows app's jobs, and the web build they install.
        app = {'windows-app', 'web'}
        for files, expected in (
                (['server/internal/api/activity.go'], server),
                (['server/internal/playback/session.go', 'server/internal/db/queries.sql.go'], server),
                # How the server starts is also what the Linux packages and
                # the Windows app's jobs rely on.
                (['server/cmd/server/main.go'], server | app | {'linux-packages'}),
                (['server/internal/config/config.go'], server | app | {'linux-packages'}),
                # What else of the server the Windows app's jobs install
                # and start, and any file built for Windows alone.
                (['server/internal/hwdevice/inventory.go'], server | app),
                (['server/internal/updates/updates.go'], server | app),
                (['server/internal/api/folders_windows.go'], server | app),
                (['server/internal/playback/share_windows_test.go'], server | app),
                (['server/internal/playback/share_other.go'], server),
                (['windows/notes_windows.go'], {'windows', *app}),
                (['web/src/App.tsx'], {'web', 'docker'}),
                (['web/receiver/main.ts', 'web/vite.receiver.config.ts'], {'web', 'docker'}),
                # The TV app's own files are its jobs' alone, and
                # what it shares with the web app runs both.
                (['web/tv/app/App.tsx'], {'samsung', 'lg', 'vega'}),
                (['web/vite.tv.config.ts', 'web/vite.tizen-core.config.ts'], {'samsung', 'lg', 'vega'}),
                (['deploy/samsung/bundle.py'], {'samsung', 'lg', 'vega'}),
                (['deploy/samsung/package.py'], {'samsung'}),
                (['brand/export/android/play-store-icon-512.png'], {'samsung'}),
                (['brand/export/vega/icon-512.png'], {'vega'}),
                (['deploy/lg/package.py', 'brand/export/webos/icon-80.png'], {'lg'}),
                (['deploy/lg/bundle.py'], {'lg', 'vega'}),
                (['deploy/vega/package.py'], {'vega'}),
                (['vega/manifest.toml'], {'samsung', 'vega'}),
                (['vega/src/bridge.ts'], {'samsung'}),
                (['vega/index.js', 'vega/package-lock.json'], set()),
                (['web/src/lib/play/rules.ts'], {'web', 'docker', 'samsung', 'lg', 'vega'}),
                (['web/src/lib/moreToWatch.ts'], {'web', 'docker', 'samsung', 'lg', 'vega'}),
                # Search settings' cases, which Android's and the Apple Kit's
                # tests read too.
                (['web/src/lib/settingsSearch.cases.json'], {'web', 'docker', 'samsung', 'lg', 'vega', 'android', 'apple'}),
                # A page's selection's cases, which Android's tests read too.
                (['web/src/lib/selection.cases.json'], {'web', 'docker', 'samsung', 'lg', 'vega', 'android'}),
                (['web/src/api/schema.d.ts'], {'web', 'docker', 'contract', 'samsung', 'lg', 'vega'}),
                (['web/pnpm-lock.yaml'], {'web', 'docker', 'contract', 'samsung', 'lg', 'vega'}),
                (['web/tv/app/App.tsx', 'web/src/App.tsx'], {'web', 'docker', 'samsung', 'lg', 'vega'}),
                (['android/tv/src/main/kotlin/Home.kt'], {'android'}),
                (['apple/App/Screens/Home.swift', 'apple/UITests/HomeTests.swift'], {'apple'}),
                (['apple/TV/Screens/Home.swift', 'apple/TVUITests/HomeTests.swift'], {'apple-tv'}),
                (['apple/TopShelf/Provider.swift'], {'apple-tv'}),
                (['apple/Kit/Sources/WMMUI/Artwork.swift'], {'apple', 'apple-tv'}),
                (['apple/project.yml'], {'apple', 'apple-tv'}),
                # The API alone: the apps compile the committed client, so
                # only the check that it is current runs for them.
                (['api/openapi.json', 'api/openapi-3.0.json'], {'contract', 'android', 'apple-api'}),
                (['api/openapi.json', 'apple/Kit/Sources/WMMAPI/Generated/Types.swift'],
                 {'contract', 'android', 'apple-api', 'apple', 'apple-tv'}),
                (['apple/Tools/Package.resolved'], {'apple-api'}),
                # A release's version numbers: nothing CI builds reads them.
                (['CHANGELOG.md', 'apple/scripts/version.sh', 'deploy/release/tag.sh'], set()),
                (['apple/scripts/tv-ui-shard.py'], {'apple-tv'}),
                (['apple/scripts/simulator.sh'], {'apple', 'apple-tv'}),
                (['deploy/linux/nfpm.yaml'], {'linux-packages'}),
                (['macos/Sources/WatchMyMedia/WorkerController.swift', 'macos/Package.resolved'], {'macos-app'}),
                # The server's files the Mac app's tests read run them too.
                (['server/internal/workers/testdata/plays-choices.json'], server | app | {'macos-app'}),
                (['server/internal/workers/macupdate/testdata/service-constraint.json'],
                 server | {'macos-app', 'mac-updater'}),
                # The Mac updater's tests run for its own code and the one
                # package that is built from, not for what is beside it or
                # what calls it.
                (['server/internal/workers/macupdate/system_darwin.go'], server | {'mac-updater'}),
                (['server/internal/workers/macupdate/stage_darwin_test.go'], server | {'mac-updater'}),
                (['server/internal/workers/floor/floor.go'], server | app | {'mac-updater'}),
                (['server/internal/workers/claim/claim.go'], server | app),
                (['server/internal/workers/control.go', 'server/internal/playback/session.go'], server | app),
                (['server/cmd/server/update_darwin.go'], server | app | {'linux-packages'}),
                (['server/go.mod', 'server/go.sum'], server | app),
                (['deploy/ci/baseline_profile.py'], {'android'}),
                (['deploy/ci/docker-smoke.sh'], {'docker'}),
                (['brand/export/windows/tray-light.ico'], {'windows', *app}),
                # The web app keeps its own copies of the icons.
                (['brand/export/web/icon-512.png', 'brand/export/logo/logo.svg'], set()),
                (['windows/tray/main.go'], {'windows', *app}),
                (['Makefile'], {'server', 'contract', 'windows', *app}),
                (['.github/workflows/release.yml', 'deploy/ci/security_test.py'], set()),
                ([], set())):
            with self.subTest(files=files):
                self.assertEqual(expected, running(changes.plan(files, None, '')))

    def test_guidance_starts_no_build_wherever_it_is(self):
        for path in ('AGENTS.md', 'README.md', 'CHANGELOG.md', 'server/AGENTS.md', 'server/CLAUDE.md', 'web/tv/README.md',
                     'android/README.md', 'android/core/playback/README.md', 'windows/README.md', 'deploy/linux/README.md',
                     'apple/Kit/README.md'):
            with self.subTest(path=path):
                self.assertEqual(set(), running(changes.plan([path], None, '')))
        # A Markdown file a build packs or a test reads is not guidance.
        self.assertEqual({'linux-packages'}, running(changes.plan(['deploy/macos/FFMPEG-LICENSE.md'], None, '')))
        self.assertIn('server', running(changes.plan(['server/internal/playback/NOTES.md'], None, '')))

    def test_a_job_that_uses_anothers_build_runs_it(self):
        why = changes.plan(['windows/tray/main.go'], None, '')
        self.assertEqual(['windows-app needs it'], why['web'])
        # The Windows server jobs install nothing, and need no web build.
        self.assertEqual([], changes.plan(['server/internal/api/activity.go'], None, '')['web'])
        # Named once, by what changed, when it runs for its own files too.
        self.assertEqual(['web/src/App.tsx'], changes.plan(['windows/tray/main.go', 'web/src/App.tsx'], None, '')['web'])

    def test_a_pull_requests_merge_does_not_build_the_apple_apps_again(self):
        server = {'server', 'race', 'contract', 'docker', 'windows'}
        for files, expected in (
                (['apple/App/Screens/Home.swift', 'apple/UITests/HomeTests.swift'], set()),
                (['apple/Kit/Sources/WMMUI/Artwork.swift', 'apple/TV/Screens/Home.swift'], set()),
                (['apple/scripts/simulator.sh'], set()),
                # What their package caches are keyed on: main builds, and
                # saves the caches pull requests read.
                (['apple/Kit/Package.resolved', 'apple/Kit/Sources/WMMUI/Artwork.swift'], {'apple', 'apple-tv'}),
                (['apple/project.yml'], {'apple', 'apple-tv'}),
                # The client check is not the apps, and every other job runs
                # as it does for any push: main saves their caches too.
                (['api/openapi.json', 'apple/Kit/Sources/WMMAPI/Generated/Types.swift'], {'contract', 'android', 'apple-api'}),
                (['server/internal/api/activity.go', 'android/tv/Home.kt', 'apple/App/Home.swift'], server | {'android'})):
            with self.subTest(files=files):
                self.assertEqual(expected, running(changes.plan(files, None, '', merged=True)))
                self.assertLessEqual(expected, running(changes.plan(files, None, '')))
        # Named by the pin alone, not by the code that came with it.
        why = changes.plan(['apple/App/Home.swift', 'apple/Kit/Package.resolved'], None, '', merged=True)
        self.assertEqual(['apple/Kit/Package.resolved'], why['apple'])
        # The pins are what the jobs' package caches are keyed on, and each
        # is a file both jobs are built from.
        ci = jobs()
        self.assertEqual(('apple', 'apple-tv'), changes.ONCE)
        for job in changes.ONCE:
            keys = re.findall(r"key: swift-packages-\$\{\{ runner\.os \}\}-\$\{\{ hashFiles\(([^)]*)\) \}\}-\$\{\{ github\.job \}\}",
                              ci[job])
            self.assertEqual([list(changes.PINS)], [re.findall(r"'([^']+)'", key) for key in keys], job)
            for pin in changes.PINS:
                self.assertTrue(any(changes.matches(pin, name) for name in changes.AREAS[job]), pin)

    def test_a_name_is_a_folder_or_a_file_that_is_there(self):
        self.assertTrue(changes.matches('server/internal/api/activity.go', 'server/'))
        self.assertFalse(changes.matches('server-notes/x.go', 'server/'))
        self.assertFalse(changes.matches('deploy/server/x.go', 'server/'))
        self.assertTrue(changes.matches('Makefile', 'Makefile'))
        self.assertFalse(changes.matches('deploy/linux/Makefile', 'Makefile'))
        self.assertFalse(changes.matches('Makefile.old', 'Makefile'))
        for area, names in [*changes.AREAS.items(), *changes.ELSEWHERE.items()]:
            for name in names:
                with self.subTest(area=area, name=name):
                    # Written as git lists paths, with no patterns, and
                    # there: a folder that moved away would start nothing.
                    self.assertNotRegex(name, r'^(\./|/)|[*?\[]|//')
                    found = ROOT / name
                    self.assertTrue(found.is_dir() if name.endswith('/') else found.is_file(), 'is not there')

    def test_the_mac_updaters_area_names_what_its_code_is_built_from(self):
        # Its tests run only for the area's files, so a package of the
        # server that its code comes to import has to be named there too.
        folder = ROOT / 'server/internal/workers/macupdate'
        code = [path for path in sorted(folder.glob('*.go')) if not path.name.endswith('_test.go')]
        self.assertTrue(code)
        imported = {name for path in code for name in re.findall(r'"watchmymedia/(server/[\w/]+)"', path.read_text())}
        self.assertEqual({'server/internal/workers/floor'}, imported)
        names = changes.AREAS['mac-updater']
        self.assertIn('server/internal/workers/macupdate/', names)
        for package in sorted(imported):
            with self.subTest(package=package):
                self.assertIn(package + '/', names)
        # The step is one of the server's macOS job, which a change to
        # either starts: nothing the area names is outside the server's.
        for name in names:
            with self.subTest(name=name):
                self.assertTrue(any(changes.matches(name, listed) for listed in changes.AREAS['server']))

    def test_the_windows_apps_area_names_what_its_jobs_install_and_start(self):
        # windows-app and windows-update build the server into installers,
        # install them and start it; windows-server tests the server's own
        # code. So their area names, of server/, what those jobs lean on,
        # and this holds it to what can be read from the code.
        names = changes.AREAS['windows-app']
        started = lambda path: bool(changes.changed_areas([path])['windows-app'])
        # Everything the Windows server jobs run for outside server/.
        for name in changes.AREAS['windows']:
            if name != 'server/':
                with self.subTest(name=name):
                    self.assertIn(name, names)
        # Nothing the Windows server jobs don't also run for.
        for name in names:
            with self.subTest(name=name):
                self.assertTrue(any(changes.matches(name, listed) for listed in changes.AREAS['windows']))
        folder, endings = changes.ENDINGS['windows-app']
        self.assertEqual(('server/', ('_windows.go', '_windows_test.go')), (folder, endings))
        # Every file of the server that Go builds for Windows alone, by its
        # name or by a build line that asks for Windows.
        tracked = subprocess.run(['git', 'ls-files', '-z', 'server'], cwd=ROOT, capture_output=True, text=True, check=True).stdout
        only = []
        for path in filter(None, tracked.split('\0')):
            if not path.endswith('.go'):
                continue
            line = re.search(r'(?m)^//go:build (.+)$', (ROOT / path).read_text())
            if path.endswith(endings) or (line and re.search(r'(?<!!)\bwindows\b', line.group(1))):
                only.append(path)
        self.assertGreater(len(only), 20)
        for path in only:
            with self.subTest(path=path):
                self.assertTrue(started(path))
        # What the server's own start as a Windows service is built from,
        # beyond its folder: each package those files import.
        service = sorted((ROOT / 'server/cmd/server').glob('*_windows.go')) + [ROOT / 'server/cmd/server/service.go',
                                                                               ROOT / 'server/cmd/server/servicelog.go']
        imported = {name for path in service if not path.name.endswith('_test.go')
                    for name in re.findall(r'"watchmymedia/(server/[\w/]+)"', path.read_text())}
        # The database, the libraries and the settings are the server's
        # whole, which the Windows server jobs test for any change.
        whole = {'server/internal/db', 'server/internal/library', 'server/internal/settings'}
        self.assertLessEqual({'server/internal/config', 'server/internal/tcptable'}, imported)
        for package in sorted(imported - whole):
            with self.subTest(package=package):
                self.assertTrue(started(package + '/x.go'))
        # The server's commands the jobs' scripts run are its start-up
        # code's, and what the service's tests ask the server over its API.
        scripts = ''.join(path.read_text() for path in sorted((ROOT / 'windows').glob('*.ps1')))
        for word in ("@('version')", "@('gpu-adapters')", "'probe-transcoder'", '/api/settings/share-sign-ins',
                     '/api/settings/check-path', '/api/control/status'):
            self.assertIn(word, scripts)
        for path in ('server/cmd/server/probe.go', 'server/internal/hwdevice/inventory.go', 'server/internal/shares/shares.go',
                     'server/internal/winpath/path_windows.go', 'server/internal/workers/control.go', 'server/internal/updates/updates.go',
                     'server/internal/replace/replace.go', 'server/go.sum'):
            with self.subTest(path=path):
                self.assertTrue((ROOT / path).is_file())
                self.assertTrue(started(path))
        # Not the rest: a handler, the player or a query starts the Windows
        # server jobs alone, and the Mac updater is no part of a Windows app.
        for path in ('server/internal/api/activity.go', 'server/internal/playback/session.go', 'server/internal/db/queries.sql.go',
                     'server/internal/workers/macupdate/system_darwin.go'):
            with self.subTest(path=path):
                self.assertFalse(started(path))
                self.assertTrue(changes.changed_areas([path])['windows'])
        # On main they run whenever the Windows server jobs do.
        self.assertEqual({'windows': ['windows-app']}, changes.ON_MAIN)
        why = changes.plan(['server/internal/api/activity.go'], None, '', on_main=True)
        self.assertEqual(['main runs it with windows'], why['windows-app'])
        self.assertEqual(['windows-app needs it'], why['web'])
        self.assertEqual([], changes.plan(['server/internal/api/activity.go'], None, '')['windows-app'])
        self.assertEqual(['windows/tray/main.go'], changes.plan(['windows/tray/main.go'], None, '', on_main=True)['windows-app'])

    def test_a_job_runs_its_short_check_only_for_what_is_on_its_short_list(self):
        client = 'apple/Kit/Sources/WMMAPI/Generated/Types.swift'
        for files, expected in (
                # The generated Swift client alone, as an API change brings it.
                ([client], {'apple', 'apple-tv'}),
                (['server/internal/api/activity.go', 'api/openapi.json', 'api/openapi-3.0.json', 'web/src/api/schema.d.ts', client],
                 {'apple', 'apple-tv', 'android'}),
                # And its opposite: one other file of the Kit, or of an app.
                ([client, 'apple/Kit/Sources/WMMUI/Artwork.swift'], set()),
                ([client, 'apple/App/Screens/Home.swift'], {'apple-tv'}),
                ([client, 'apple/TV/Screens/Home.swift'], {'apple'}),
                ([client, 'apple/project.yml'], set()),
                # The Kit's tests read Search settings' cases; Apple TV's job doesn't.
                ([client, 'web/src/lib/settingsSearch.cases.json'], {'apple-tv'}),
                # How the server starts, with none of the packaging.
                (['server/cmd/server/main.go'], {'linux-packages'}),
                (['server/internal/config/config.go', 'server/cmd/server/service_windows.go', 'server/internal/api/activity.go'],
                 {'linux-packages'}),
                (['server/cmd/server/main.go', 'deploy/linux/nfpm.yaml'], set()),
                (['server/cmd/server/main.go', 'deploy/config.example.yaml'], set()),
                (['deploy/linux/smoke.sh'], set()),
                # The API alone, for Android; not with a file of the app,
                # the profile check or the search cases its tests read.
                (['api/openapi.json'], {'android'}),
                (['api/openapi.json', 'android/app/src/main/kotlin/Home.kt'], set()),
                (['api/openapi.json', 'deploy/ci/baseline_profile.py'], set()),
                (['api/openapi.json', 'web/src/lib/settingsSearch.cases.json'], set()),
                (['android/tv/src/main/kotlin/Home.kt'], set()),
                ([], set())):
            with self.subTest(files=files):
                why = changes.plan(files, None, '')
                self.assertEqual(expected, changes.short(why))
                # A short check is a job that runs.
                self.assertLessEqual(changes.short(why), running(why))
        # A job that changed runs in full, whatever came with the change,
        # and so does everything when there is nothing to compare with.
        text = workflow()
        after = text.replace("  android:\n    needs: changes\n", "  android:\n    timeout-minutes: 99\n    needs: changes\n")
        self.assertNotEqual(text, after)
        why = changes.plan([changes.WORKFLOW, 'api/openapi.json', client], text, after)
        self.assertEqual(['api/openapi.json', 'its job in ci.yml'], why['android'])
        self.assertEqual({'apple', 'apple-tv'}, changes.short(why))
        self.assertEqual(set(), changes.short(changes.everything('a manual run')))
        self.assertEqual(set(), changes.short(changes.plan([changes.WORKFLOW, client], None, text)))
        # Each list is part of what its area is built from, so the job runs.
        self.assertEqual({'apple', 'apple-tv', 'linux-packages', 'android'}, set(changes.SHORT))
        for area, names in changes.SHORT.items():
            for name in names:
                with self.subTest(area=area, name=name):
                    self.assertTrue((ROOT / name).is_dir())
                    self.assertTrue(changes.changed_areas([name + 'x'])[area])
                    self.assertNotEqual(changes.AREAS[area], [name])

    def test_a_drafts_macs_windows_machines_and_android_wait(self):
        # Every job on a Mac or on Windows, and Android's, waits while the
        # pull request is a draft: all of its areas are held, or it reads
        # the draft answer itself. The other Linux jobs never wait.
        ci = jobs()
        for name, areas in GATES.items():
            machine = re.search(r'(?m)^    runs-on: (.+)$', ci[name]).group(1)
            with self.subTest(job=name, machine=machine):
                linux = machine.startswith('ubuntu') or machine == '${{ matrix.runner }}'
                self.assertEqual(linux, not machine.startswith(('macos', 'xcode', 'windows')))
                held = [area in changes.HELD for area in areas]
                itself = "needs.changes.outputs.draft != 'true'" in re.search(r'(?m)^    if: (.+)$', ci[name]).group(1)
                if not linux:
                    self.assertTrue(all(held) or itself)
                elif name in ('android', 'gradle-caches'):
                    self.assertTrue(all(held))
                else:
                    self.assertFalse(any(held) or itself)
        self.assertEqual(('android', 'apple', 'apple-tv', 'apple-api', 'windows', 'windows-app', 'macos-app', 'mac-updater'),
                         changes.HELD)
        for area in changes.HELD:
            self.assertIn(area, changes.AREAS)
        client = 'apple/Kit/Sources/WMMAPI/Generated/Types.swift'
        files = ['server/cmd/server/main.go', 'api/openapi.json', 'web/src/App.tsx', client, 'windows/tray/main.go',
                 'android/app/src/main/kotlin/Home.kt', 'macos/Sources/WatchMyMedia/App.swift',
                 'server/internal/workers/macupdate/system_darwin.go', 'deploy/linux/nfpm.yaml']
        ready = changes.plan(files, None, '')
        draft = changes.plan(files, None, '', draft=True)
        self.assertEqual(set(changes.AREAS) - {'samsung', 'lg', 'vega'}, running(ready))
        self.assertEqual({'server', 'race', 'contract', 'web', 'docker', 'linux-packages'}, running(draft))
        # What is left runs for the same files, and nothing new starts: the
        # web job for its own change, not for the Windows app that waits.
        for area in running(draft):
            self.assertEqual(ready[area], draft[area], area)
        self.assertEqual([], changes.plan(['windows/tray/main.go'], None, '', draft=True)['web'])
        self.assertEqual(set(), running(changes.plan(['windows/tray/main.go', 'apple/App/Home.swift'], None, '', draft=True)))
        # A change to a held job in ci.yml waits too.
        text = workflow()
        after = text.replace("  android:\n    needs: changes\n", "  android:\n    timeout-minutes: 99\n    needs: changes\n")
        self.assertEqual({'android'}, running(changes.plan([changes.WORKFLOW], text, after)))
        self.assertEqual(set(), running(changes.plan([changes.WORKFLOW], text, after, draft=True)))
        # The short check of what still runs is unchanged.
        self.assertEqual({'linux-packages'}, changes.short(changes.plan(['server/cmd/server/main.go', 'api/openapi.json'], None, '',
                                                                       draft=True)))

    def test_a_manual_run_can_name_its_areas(self):
        for only, expected in (
                # The Windows server jobs bring the app's, as on main, and
                # those the web build they install.
                ('windows', {'windows', 'windows-app', 'web'}),
                ('windows-app', {'windows-app', 'web'}),
                ('apple-tv', {'apple-tv'}),
                ('apple-tv android', {'apple-tv', 'android'}),
                (' android,apple-tv,\nandroid ', {'apple-tv', 'android'}),
                ('server', {'server'}),
                ('mac-updater', {'mac-updater'}),
                ('linux-packages', {'linux-packages'})):
            with self.subTest(only=only):
                why = changes.chosen(only)
                self.assertEqual(expected, running(why))
                # Nothing a manual run does is a short check.
                self.assertEqual(set(), changes.short(why))
        self.assertEqual(['named in the manual run'], changes.chosen('windows')['windows'])
        self.assertEqual(['windows brings it'], changes.chosen('windows')['windows-app'])
        self.assertEqual(['windows-app brings it'], changes.chosen('windows')['web'])
        # A name that is no area stops the run, and says which names there are.
        for only in ('ios', 'windows ios', 'Windows', 'windows;rm', '$(id)', 'scripts', 'apple-short', 'draft'):
            with self.subTest(only=only):
                with self.assertRaisesRegex(ValueError, r'^only: no area is named .+\. The areas: server, race, '):
                    changes.chosen(only)

    def test_what_an_area_leaves_to_another_job_starts_that_job(self):
        # The TV app's files are in web/, and only the TV jobs build them:
        # none falls between the two.
        for area, names in changes.ELSEWHERE.items():
            for name in names:
                path = name + 'App.tsx' if name.endswith('/') else name
                with self.subTest(area=area, path=path):
                    self.assertTrue(any(changes.matches(path, listed) for listed in changes.AREAS[area]))
                    started = running(changes.plan([path], None, ''))
                    self.assertNotIn(area, started)
                    self.assertTrue(started)

    def test_every_apple_script_starts_a_job_or_is_named_as_one_ci_does_not_run(self):
        # A script the apps' make targets run starts their jobs; a new one
        # has to be put on one side or the other.
        elsewhere = {'version.sh': 'a release numbers its builds with it; deploy/release/version_test.py',
                     'generate.sh': 'make apple-gen VERSION=…, for a release',
                     'live-tv-fixture.py': 'started by hand for the opt-in Live TV tests',
                     'open_response_enums_test.py': 'the scripts job runs it'}
        apple = [name for area in ('apple', 'apple-tv', 'apple-api') for name in changes.AREAS[area]]
        scripts = sorted(path.name for path in (ROOT / 'apple/scripts').iterdir() if path.is_file())
        self.assertLessEqual(set(elsewhere), set(scripts))
        for name in scripts:
            with self.subTest(script=name):
                starts = any(changes.matches(f'apple/scripts/{name}', listed) for listed in apple)
                self.assertNotEqual(starts, name in elsewhere)
        # What the jobs and their make targets call is on the starting side.
        makefile = (ROOT / 'Makefile').read_text()
        ci = jobs()
        for job in ('apple', 'apple-tv'):
            targets = re.findall(r'make (apple[\w-]+)', ci[job])
            self.assertTrue(targets)
            called = set(re.findall(r'apple/scripts/[\w.-]+', ci[job]))
            for target in targets + ['apple-gen']:
                recipe = re.search(rf'(?m)^{target}:.*\n((?:\t.*\n)+)', makefile).group(1)
                called.update(re.findall(r'apple/scripts/[\w.-]+', recipe))
            listed = [name for area in GATES[job] for name in changes.AREAS[area]]
            # generate.sh is apple-gen's other branch, taken with VERSION=.
            for path in sorted(called - {'apple/scripts/generate.sh'}):
                with self.subTest(job=job, script=path):
                    self.assertTrue(any(changes.matches(path, name) for name in listed))


class WorkflowEditsTest(unittest.TestCase):
    BEFORE = ('name: CI\n\non:\n  pull_request:\n\n# Why.\npermissions:\n  contents: read\n\njobs:\n'
              '  changes:\n    runs-on: ubuntu-latest\n    steps:\n      - run: python3 -I deploy/ci/changes.py\n\n'
              '  # The server.\n  server:\n    needs: changes\n    if: needs.changes.outputs.server == \'true\'\n'
              '    steps:\n      - run: go test ./...\n\n'
              '  apple:\n    needs: changes\n'
              '    if: needs.changes.outputs.apple == \'true\' || needs.changes.outputs.apple-api == \'true\'\n'
              '    steps:\n      # Builds.\n      - run: make apple-test-sim\n\n'
              '  scripts:\n    steps:\n      - run: python3 -I -m unittest\n')

    def edited(self, old, new):
        self.assertIn(old, self.BEFORE)
        return changes.edited_areas(self.BEFORE, self.BEFORE.replace(old, new))

    def test_a_change_to_a_job_runs_that_job_alone(self):
        self.assertEqual({'server'}, self.edited('go test ./...', 'go test -race ./...'))
        self.assertEqual({'apple', 'apple-api'}, self.edited('make apple-test-sim', 'make apple-test-sim SIM=x'))

    def test_comments_and_blank_lines_run_nothing(self):
        self.assertEqual(set(), self.edited('  # The server.\n', '  # The server, on Linux.\n\n'))
        self.assertEqual(set(), self.edited('      # Builds.\n', ''))
        self.assertEqual(set(), self.edited('# Why.\n', '# Why not.\n'))

    def test_jobs_that_wait_for_no_area_run_nothing_else(self):
        self.assertEqual(set(), self.edited('python3 -I deploy/ci/changes.py', 'python3 -I deploy/ci/changes.py -v'))
        self.assertEqual(set(), self.edited('python3 -I -m unittest', 'python3 -I -m unittest -v'))

    def test_what_every_job_shares_runs_them_all(self):
        self.assertEqual(set(changes.AREAS), self.edited('  contents: read\n', '  contents: read\n  actions: read\n'))
        self.assertEqual(set(changes.AREAS), self.edited('  pull_request:\n', '  pull_request:\n  push:\n'))

    def test_a_new_job_runs_and_a_removed_one_runs_nothing(self):
        new = "  android:\n    needs: changes\n    if: needs.changes.outputs.android == 'true'\n    steps:\n      - run: ./gradlew\n\n"
        self.assertEqual({'android'}, self.edited('  scripts:\n', new + '  scripts:\n'))
        without = self.BEFORE[:self.BEFORE.index('  # The server.')] + self.BEFORE[self.BEFORE.index('  apple:'):]
        self.assertEqual(set(), changes.edited_areas(self.BEFORE, without))

    def test_each_job_here_runs_for_a_change_to_itself(self):
        # The real workflow: a line added to any one job starts that job's
        # areas and no others.
        text = workflow()
        shared, _, body = text.partition('\njobs:\n')
        for match in changes.JOB.finditer(body):
            name = match.group(1)
            with self.subTest(job=name):
                after = shared + '\njobs:\n' + body[:match.end(1)] + ':\n    timeout-minutes: 99' + body[match.end(1) + 1:]
                self.assertEqual(text.count('\n') + 1, after.count('\n'))
                self.assertEqual(set(GATES.get(name, [])), changes.edited_areas(text, after))
                self.assertEqual(set(GATES.get(name, [])) | ({'web'} if 'windows-app' in GATES.get(name, []) else set()),
                                 running(changes.plan([changes.WORKFLOW], text, after)))
                # On main too: a job's cache-saving steps run nowhere else.
                self.assertEqual(running(changes.plan([changes.WORKFLOW, 'apple/App/Home.swift'], text, after)) - {'apple'}
                                 | set(GATES.get(name, [])),
                                 running(changes.plan([changes.WORKFLOW, 'apple/App/Home.swift'], text, after, merged=True)))
        self.assertEqual(set(changes.AREAS), running(changes.plan([changes.WORKFLOW], None, text)))
        self.assertEqual(set(changes.AREAS), running(changes.plan([changes.WORKFLOW], None, text, merged=True)))

    def test_every_job_waits_for_its_area(self):
        ci = jobs()
        self.assertEqual(set(GATES) | UNGATED, set(ci))
        for name, areas in GATES.items():
            with self.subTest(job=name):
                self.assertRegex(ci[name], r'(?m)^    needs: (changes|\[changes[^\]]*\])$')
                condition = re.search(r'(?m)^    if: (.+)$', ci[name]).group(1)
                self.assertEqual(areas, changes.GATE.findall(condition))
                # No other answer of the changes job decides, but for the
                # one job that waits for a draft by itself.
                written = ' || '.join(f"needs.changes.outputs.{area} == 'true'" for area in areas)
                self.assertIn(written, condition)
                others = re.sub(r"needs\.changes\.outputs\.[\w-]+ == 'true'", '', condition)
                self.assertEqual(name == 'server-macos', 'needs.changes.outputs' in others)
                if name == 'server-macos':
                    self.assertEqual(f"({written}) && needs.changes.outputs.draft != 'true'", condition)
        # Every area starts a job, and the changes job hands each one on.
        self.assertEqual(set(changes.AREAS), {area for areas in GATES.values() for area in areas})
        outputs = re.findall(r'(?m)^      ([\w-]+): \$\{\{ steps\.areas\.outputs\.([\w-]+) \}\}$', ci['changes'])
        # And whether each job with a short check runs it.
        # And whether the pull request is a draft.
        self.assertEqual(sorted([*changes.AREAS, *(area + '-short' for area in changes.SHORT), 'draft']),
                         sorted(area for area, _ in outputs))
        for area, output in outputs:
            self.assertEqual(area, output)
        # The scripts job waits for nothing and runs for every change.
        self.assertNotRegex(ci['scripts'], r'(?m)^    (needs|if):')

    def test_the_changes_job_reads_the_change_from_git_and_mains_runs(self):
        job = jobs()['changes']
        # A pull request's clone is two commits deep; a push to main gets
        # every commit, to read the merges since the last run that finished.
        self.assertIn("        with:\n          fetch-depth: ${{ github.event_name != 'push' && 2 || 0 }}\n", job)
        step = job.split('      - name: Find what changed\n', 1)[1]
        self.assertEqual(['        id: areas', '        env:', '          EVENT: ${{ github.event_name }}',
                          '          BEFORE: ${{ github.event.before }}',
                          '          FINISHED: ${{ steps.finished.outputs.commits }}',
                          '          DRAFT: ${{ steps.draft.outputs.now }}', '          ONLY: ${{ inputs.only }}',
                          '        run: python3 -I deploy/ci/changes.py'], changes.code(step))
        # No action decides what runs, and nothing a pull request's author
        # writes (a title, a branch name) reaches the shell: of the pull
        # request, only whether it is a draft is read, and that and a manual
        # run's words come by the environment, never inside a command.
        self.assertEqual(1, job.count('uses: '))
        self.assertEqual(['.draft'], re.findall(r'github\.event\.pull_request(.*)', job))
        # A run told "draft" asks what the pull request is now: the event's
        # answer is as old as the event, and a push's run can outlive the
        # run that marking the pull request ready started. Only "true"
        # holds anything back; a failed call or any other answer is ready.
        asks = job.split('      - name: Ask whether the pull request is still a draft\n', 1)[1].split('      - name: ', 1)[0]
        self.assertEqual(['        id: draft', "        if: github.event_name == 'pull_request' && github.event.pull_request.draft",
                          '        env:', '          GH_TOKEN: ${{ github.token }}', '          PULL: ${{ github.event.number }}',
                          '        run: |', '          now=$(gh api "repos/$GITHUB_REPOSITORY/pulls/$PULL" --jq .draft) || now=',
                          '          echo "The pull request is a draft now: ${now:-no answer}"',
                          '          [ "$now" = true ] || now=false', '          echo "now=$now" >> "$GITHUB_OUTPUT"'],
                         changes.code(asks))
        self.assertLess(job.index('Ask whether the pull request is still a draft'), job.index('- name: Find what changed'))
        self.assertEqual(1, workflow().count('github.event.pull_request'))
        self.assertEqual(1, workflow().count('inputs.only'))
        for word in ('pull-requests', 'github.head_ref', 'paths-filter'):
            self.assertNotIn(word, workflow() if word == 'paths-filter' else job)
        for run in re.findall(r'(?m)^        run: (.*(?:\n          .*)*)', job):
            self.assertNotIn('${{', run)
        # The token is read-only and is given to two steps, each one call
        # of gh and no file of the checkout: a pull request's own script
        # never gets it. One, which only a push to main runs, lists the
        # commits main's runs finished on, and a run that was cancelled or
        # replaced while it waited is not one; if the list can't be had,
        # the script measures from the commit before the push. The other
        # asks whether a pull request is still a draft (above).
        self.assertIn('    permissions:\n      contents: read\n      actions: read\n    outputs:\n', job)
        self.assertEqual(2, job.count('github.token'))
        for name in ("List the commits main's runs finished on", 'Ask whether the pull request is still a draft'):
            given = job.split(f'      - name: {name}\n', 1)[1].split('\n      - ', 1)[0]
            self.assertIn('          GH_TOKEN: ${{ github.token }}\n', given)
            self.assertNotIn('deploy/', given)
            self.assertNotIn('python', given)
            self.assertNotIn('-X POST', given)
        step = job.split('      - name: List the commits main\'s runs finished on\n', 1)[1].split('\n      - ', 1)[0]
        self.assertIn("        id: finished\n        if: github.event_name == 'push' && github.ref == 'refs/heads/main'\n"
                      '        continue-on-error: true\n        env:\n          GH_TOKEN: ${{ github.token }}\n', step)
        self.assertIn('gh api -X GET "repos/$GITHUB_REPOSITORY/actions/workflows/ci.yml/runs"', step)
        self.assertIn('-f branch=main -f event=push -f status=completed', step)
        self.assertIn('select(.conclusion == "success" or .conclusion == "failure") | .head_sha', step)
        self.assertNotIn('-X POST', step)

    def test_each_job_with_a_short_check_runs_in_full_unless_told(self):
        # A job reads its answer as "not 'true'": with no answer, or one it
        # doesn't know, every step runs. Nothing but these lines reads one.
        ci = jobs()
        text = workflow()
        reads = re.findall(r'needs\.changes\.outputs\.([\w-]+-short)\b', text)
        self.assertEqual({'apple-short': 1, 'apple-tv-short': 2, 'linux-packages-short': 2, 'android-short': 1},
                         {name: reads.count(name) for name in set(reads)})
        # apple: no Release build.
        self.assertIn("      - name: Build for release\n"
                      "        if: needs.changes.outputs.apple == 'true' && needs.changes.outputs.apple-short != 'true'\n"
                      '        run: make apple-build-release PATH="$PATH"\n', ci['apple'])
        self.assertEqual(1, ci['apple'].count('apple-short'))
        # apple-tv: share 1 alone, which builds, and the Kit's tests with
        # no remote tests; share 2, which is not there, has the Release build.
        tv = ci['apple-tv']
        self.assertIn("        share: ${{ fromJSON(needs.changes.outputs.apple-tv-short == 'true' && '[1]' || '[1, 2]') }}\n", tv)
        self.assertIn("      - name: Build for release\n        if: matrix.share == 2\n", tv)
        self.assertIn("TV_KIT_TESTS=${{ matrix.share == 1 && 'yes' || 'no' }} "
                      "TV_UI_TESTS=${{ needs.changes.outputs.apple-tv-short == 'true' && 'no' || 'yes' }} ", tv)
        self.assertNotRegex(tv, r"(?m)^      - name: Build for testing\n        id: build\n        if:")
        makefile = (ROOT / 'Makefile').read_text()
        self.assertIn('TV_UI_TESTS ?= yes\n', makefile)
        recipe = re.search(r'(?m)^apple-tv-test-without-building:.*\n((?:\t.*\n)+)', makefile).group(1)
        self.assertIn("$(if $(filter yes,$(TV_UI_TESTS)),xcodebuild ", recipe)
        self.assertIn('$(error TV_KIT_TESTS=no and TV_UI_TESTS=no leave no test to run)', recipe)
        # linux-packages-install: the newest Debian and Fedora on amd64, of
        # the six releases on two architectures.
        install = ci['linux-packages-install']
        self.assertIn("        image: ${{ fromJSON(needs.changes.outputs.linux-packages-short == 'true' && "
                      "'[\"debian:13\", \"fedora:45\"]' || "
                      "'[\"debian:12\", \"debian:13\", \"ubuntu:24.04\", \"ubuntu:26.04\", \"fedora:44\", \"fedora:45\"]') }}\n", install)
        self.assertIn("        runner: ${{ fromJSON(needs.changes.outputs.linux-packages-short == 'true' && "
                      "'[\"ubuntu-latest\"]' || '[\"ubuntu-latest\", \"ubuntu-24.04-arm\"]') }}\n", install)
        # The packages are built in full either way.
        self.assertNotIn('-short', ci['linux-packages'])
        # Each list a matrix is read from is JSON, and the short one is
        # part of the full one.
        lists = re.findall(r"fromJSON\(needs\.changes\.outputs\.[\w-]+-short == 'true' && '([^']+)' \|\| '([^']+)'\)", text)
        self.assertEqual(3, len(lists))
        for few, every in lists:
            with self.subTest(short=few):
                few, every = json.loads(few), json.loads(every)
                self.assertTrue(few)
                self.assertLess(len(few), len(every))
                self.assertLessEqual(set(few), set(every))
        # android: the tests and the debug build.
        self.assertIn("      - name: Test, lint and build\n        env:\n"
                      "          TASKS: ${{ needs.changes.outputs.android-short == 'true' && 'testDebugUnitTest assembleDebug' || "
                      "'testDebugUnitTest coverageReport lintDebug assembleDebug :app:assembleRelease :baselineprofile:checkBenchmarkReleaseDuplicateClasses -x lintVitalRelease' }}\n"
                      "        run: ./gradlew $TASKS --continue --console=plain\n", ci['android'])
        # No job starts or is skipped by a short answer: its first condition
        # names its areas alone (test_every_job_waits_for_its_area).
        for name, job in ci.items():
            with self.subTest(job=name):
                self.assertNotIn('-short', re.search(r'(?m)^    if: (.+)$', job).group(1) if name in GATES else '')

    def test_marking_a_pull_request_ready_starts_a_run(self):
        # A draft's run leaves out the Macs, Windows and Android; the run
        # that marking it ready starts is the one that has them. Nothing
        # else about a pull request starts a run: not an edit to its title
        # or a label, and not turning it back into a draft.
        shared = workflow().split('\njobs:\n', 1)[0]
        self.assertIn('\n  pull_request:\n    types: [opened, synchronize, reopened, ready_for_review]\n', shared)
        self.assertNotIn('pull_request_target', workflow())
        # A manual run names its areas in words the script reads.
        self.assertRegex(shared, r'(?m)^  workflow_dispatch:\n    inputs:\n      only:\n        description: .+\n'
                                 r"        type: string\n        default: ''\n")

    def test_main_finishes_the_runs_it_starts(self):
        # A pull request's newer push cancels its older run. On main none is
        # cancelled: a second push waits and a third replaces the one
        # waiting, which the changes job makes up for. A manual run is in a
        # group of its own, so a push neither replaces it nor waits for it.
        shared = workflow().split('\njobs:\n', 1)[0]
        self.assertIn("concurrency:\n"
                      "  group: ci-${{ github.ref }}${{ github.event_name == 'workflow_dispatch' && '-manual' || '' }}\n"
                      "  cancel-in-progress: ${{ github.ref != 'refs/heads/main' }}\n", shared)
        self.assertEqual(1, workflow().count('cancel-in-progress:'))


class RunTest(unittest.TestCase):
    """The script against a repository, cloned as a job checks it out."""

    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = pathlib.Path(folder.name)
        self.env = {'PATH': os.environ['PATH'], 'HOME': str(self.root), 'GIT_CONFIG_GLOBAL': os.devnull,
                    'GIT_CONFIG_NOSYSTEM': '1', 'GIT_AUTHOR_NAME': 'Test', 'GIT_AUTHOR_EMAIL': 'test@example.com',
                    'GIT_COMMITTER_NAME': 'Test', 'GIT_COMMITTER_EMAIL': 'test@example.com'}
        self.origin = self.root / 'origin'
        self.origin.mkdir()
        self.git('init', '--quiet', '--initial-branch=main')
        # As GitHub serves a commit that a branch reaches.
        self.git('config', 'uploadpack.allowReachableSHA1InWant', 'true')
        self.write({changes.WORKFLOW: workflow(), 'server/main.go': 'package main\n', 'android/app.kt': '\n'})
        self.first = self.commit('First')

    def git(self, *args, cwd=None):
        return subprocess.run(['git', *args], cwd=cwd or self.origin, env=self.env, check=True,
                              capture_output=True, text=True).stdout.strip()

    def write(self, files):
        for path, text in files.items():
            (self.origin / path).parent.mkdir(parents=True, exist_ok=True)
            (self.origin / path).write_text(text)

    def commit(self, message):
        self.git('add', '--all')
        self.git('commit', '--quiet', '--message', message)
        return self.git('rev-parse', 'HEAD')

    def checkout(self, ref, depth=2):
        """A clone at ref as actions/checkout makes it: two commits deep, or with depth 0 all of them."""
        clone = self.root / f'clone-{len(list(self.root.iterdir()))}'
        clone.mkdir()
        self.git('init', '--quiet', cwd=clone)
        self.git('remote', 'add', 'origin', self.origin.as_uri(), cwd=clone)
        self.git('fetch', '--quiet', '--no-tags', *([f'--depth={depth}'] if depth else []), 'origin', ref, cwd=clone)
        self.git('checkout', '--quiet', '--detach', 'FETCH_HEAD', cwd=clone)
        return clone

    def run_script(self, clone, **env):
        output = self.root / 'output'
        output.write_text('')
        result = subprocess.run([sys.executable, '-I', str(SCRIPT)], cwd=clone, capture_output=True, text=True,
                                env=dict(self.env, GITHUB_OUTPUT=str(output), **env))
        self.assertEqual(0, result.returncode, result.stderr)
        answers = dict(line.split('=') for line in output.read_text().splitlines())
        self.assertEqual(set(changes.AREAS) | {area + '-short' for area in changes.SHORT} | {'draft'}, set(answers))
        self.assertLessEqual(set(answers.values()), {'true', 'false'})
        self.assertEqual(env.get('EVENT') == 'pull_request' and env.get('DRAFT') == 'true', answers['draft'] == 'true')
        # The areas whose jobs run their short check, for the tests of those.
        self.short = {area for area in changes.SHORT if answers[area + '-short'] == 'true'}
        return {area for area in changes.AREAS if answers[area] == 'true'}, result.stdout

    def pull_request(self, files, message='Merge pull request #7 from WatchMyMedia/topic'):
        """A branch with a change, merged into main as GitHub merges one; main moves on first."""
        self.git('checkout', '--quiet', '-b', 'topic')
        self.write(files)
        self.commit('Change')
        self.git('checkout', '--quiet', 'main')
        self.write({'web/src/App.tsx': '\n'})
        self.commit('Something else lands on main')
        self.git('merge', '--quiet', '--no-ff', '--message', message, 'topic')
        return self.git('rev-parse', 'HEAD')

    def merge(self, number, files):
        """A pull request with a change, merged into main as GitHub merges one."""
        self.git('checkout', '--quiet', '-b', f'topic-{number}')
        self.write(files)
        self.commit('Change')
        self.git('checkout', '--quiet', 'main')
        self.git('merge', '--quiet', '--no-ff', '--message', f'Merge pull request #{number} from WatchMyMedia/topic', f'topic-{number}')
        return self.git('rev-parse', 'HEAD')

    def test_a_pull_request_runs_for_its_own_changes_not_mains(self):
        merge = self.pull_request({'android/app.kt': 'class App\n', 'android/README.md': 'Notes\n'})
        ran, printed = self.run_script(self.checkout(merge), EVENT='pull_request')
        self.assertEqual({'android'}, ran)
        self.assertRegex(printed, r'(?m)^android +runs: android/app\.kt$')
        self.assertRegex(printed, r'(?m)^web +skipped$')

    def test_only_a_pull_request_runs_a_short_check(self):
        client = 'apple/Kit/Sources/WMMAPI/Generated/Types.swift'
        change = {'server/internal/api/activity.go': 'package api\n', 'server/cmd/server/main.go': 'package main\n',
                  'api/openapi.json': '{}\n', client: '\n'}
        merge = self.pull_request(change)
        ran, printed = self.run_script(self.checkout(merge), EVENT='pull_request')
        self.assertEqual({'server', 'race', 'contract', 'docker', 'windows', 'windows-app', 'web', 'linux-packages', 'android',
                          'apple', 'apple-tv', 'apple-api'}, ran)
        self.assertEqual({'apple', 'apple-tv', 'linux-packages', 'android'}, self.short)
        self.assertRegex(printed, r'(?m)^android +runs its short check: api/openapi\.json$')
        self.assertRegex(printed, r'(?m)^apple-tv +runs its short check: apple/Kit/Sources/WMMAPI/Generated/Types\.swift$')
        self.assertRegex(printed, r'(?m)^linux-packages +runs its short check: server/cmd/server/main\.go$')
        self.assertRegex(printed, r'(?m)^server +runs: server/cmd/server/main\.go and 1 more$')
        # The same change on main: every job that runs, runs in full. The
        # Apple apps are left to the pull request's run.
        clone = self.checkout(merge, depth=0)
        ran, printed = self.run_script(clone, EVENT='push', BEFORE=self.git('rev-parse', merge + '^1'))
        self.assertEqual({'server', 'race', 'contract', 'docker', 'windows', 'windows-app', 'web', 'linux-packages', 'android',
                          'apple-api'}, ran)
        self.assertEqual(set(), self.short)
        self.assertNotIn('short check', printed)
        # By hand, and with nothing to compare with.
        for env in ({'EVENT': 'workflow_dispatch'}, {'EVENT': 'pull_request'}):
            with self.subTest(env=env):
                ran, _ = self.run_script(self.checkout(merge, depth=1) if env['EVENT'] == 'pull_request' else clone, **env)
                self.assertEqual(set(changes.AREAS), ran)
                self.assertEqual(set(), self.short)
        # A server change that touches nothing the Windows app's jobs
        # install or start: not those jobs, nor the web build they need.
        self.git('checkout', '--quiet', 'main')
        merge = self.merge(8, {'server/internal/api/activity.go': 'package api\n\nfunc Activity() {}\n'})
        ran, printed = self.run_script(self.checkout(merge), EVENT='pull_request')
        self.assertEqual({'server', 'race', 'contract', 'docker', 'windows'}, ran)
        self.assertRegex(printed, r'(?m)^windows-app +skipped$')
        ran, printed = self.run_script(self.checkout(merge, depth=0), EVENT='push', BEFORE=self.git('rev-parse', merge + '^1'))
        self.assertEqual({'server', 'race', 'contract', 'docker', 'windows', 'windows-app', 'web'}, ran)
        self.assertRegex(printed, r'(?m)^windows-app +runs: main runs it with windows$')

    def test_a_draft_runs_the_linux_jobs_and_ready_runs_the_rest(self):
        change = {'server/internal/api/activity.go': 'package api\n', 'server/cmd/server/main.go': 'package main\n',
                  'android/app.kt': 'class App\n', 'apple/App/Home.swift': '\n', 'windows/tray/main.go': 'package main\n'}
        merge = self.pull_request(change)
        clone = self.checkout(merge)
        ran, printed = self.run_script(clone, EVENT='pull_request', DRAFT='true')
        self.assertEqual({'server', 'race', 'contract', 'docker', 'linux-packages'}, ran)
        self.assertEqual({'linux-packages'}, self.short)
        for area in ('android', 'apple', 'windows', 'windows-app'):
            self.assertRegex(printed, rf'(?m)^{area} +waits for the pull request to be ready$')
        # Nothing waits that the change would not run, and the web job is
        # not started for a Windows app that waits.
        self.assertRegex(printed, r'(?m)^apple-tv +skipped$')
        self.assertRegex(printed, r'(?m)^web +skipped$')
        # Marked ready: the same commit, and everything it needs.
        for draft in ('false', ''):
            with self.subTest(draft=draft):
                ran, printed = self.run_script(clone, EVENT='pull_request', DRAFT=draft)
                self.assertEqual({'server', 'race', 'contract', 'docker', 'linux-packages', 'android', 'apple', 'windows',
                                  'windows-app', 'web'}, ran)
                self.assertNotIn('waits', printed)
        # Only a pull request is a draft: main and a manual run are not,
        # whatever the environment says.
        ran, _ = self.run_script(self.checkout(merge, depth=0), EVENT='push', BEFORE=self.git('rev-parse', merge + '^1'), DRAFT='true')
        self.assertLessEqual({'android', 'windows', 'windows-app'}, ran)
        ran, _ = self.run_script(clone, EVENT='workflow_dispatch', DRAFT='true')
        self.assertEqual(set(changes.AREAS), ran)
        # A draft with nothing to compare with: every Linux job.
        ran, printed = self.run_script(self.checkout(merge, depth=1), EVENT='pull_request', DRAFT='true')
        self.assertEqual(set(changes.AREAS) - set(changes.HELD), ran)
        self.assertRegex(printed, r'(?m)^apple-tv +waits for the pull request to be ready$')

    def test_a_manual_run_runs_what_it_names(self):
        clone = self.checkout(self.first)
        ran, printed = self.run_script(clone, EVENT='workflow_dispatch', ONLY='windows')
        self.assertEqual({'windows', 'windows-app', 'web'}, ran)
        self.assertRegex(printed, r'(?m)^windows +runs: named in the manual run$')
        self.assertRegex(printed, r'(?m)^server +skipped$')
        self.assertEqual(set(), self.short)
        # Nothing named: everything, as before.
        for only in ('', '  '):
            self.assertEqual(set(changes.AREAS), self.run_script(clone, EVENT='workflow_dispatch', ONLY=only)[0])
        # The words are a manual run's alone.
        merge = self.pull_request({'android/app.kt': 'class App\n'})
        self.assertEqual({'android'}, self.run_script(self.checkout(merge), EVENT='pull_request', ONLY='windows')[0])
        # A name that is no area fails the job, with nothing answered.
        output = self.root / 'output'
        output.write_text('')
        result = subprocess.run([sys.executable, '-I', str(SCRIPT)], cwd=clone, capture_output=True, text=True,
                                env=dict(self.env, GITHUB_OUTPUT=str(output), EVENT='workflow_dispatch', ONLY='windows ios'))
        self.assertEqual(1, result.returncode)
        self.assertIn('only: no area is named ios. The areas: server, race, ', result.stderr)
        self.assertEqual('', output.read_text())

    def test_a_pull_request_that_changes_one_job_runs_that_job(self):
        text = workflow()
        server_macos = ("    if: (needs.changes.outputs.server == 'true' || needs.changes.outputs.mac-updater == 'true')"
                        " && needs.changes.outputs.draft != 'true'\n"
                        "    runs-on: macos-26\n")
        self.assertEqual(1, text.count(server_macos))
        merge = self.pull_request({changes.WORKFLOW: text.replace(server_macos, server_macos.replace('macos-26', 'macos-27'))})
        ran, printed = self.run_script(self.checkout(merge), EVENT='pull_request')
        # The job, with its step for the Mac updater.
        self.assertEqual({'server', 'mac-updater'}, ran)
        self.assertRegex(printed, r'(?m)^server +runs: its job in ci\.yml$')

    def test_the_mac_updaters_tests_run_for_its_code_and_not_the_servers(self):
        merge = self.pull_request({'server/main.go': 'package main\n\nfunc main() {}\n',
                                   'server/internal/workers/control.go': 'package workers\n'})
        ran, printed = self.run_script(self.checkout(merge), EVENT='pull_request')
        self.assertEqual({'server', 'race', 'contract', 'docker', 'windows', 'windows-app', 'web'}, ran)
        self.assertRegex(printed, r'(?m)^mac-updater +skipped$')
        # Its own code, pushed to main: the server's jobs, and its tests.
        self.write({'server/internal/workers/macupdate/system_darwin.go': 'package macupdate\n'})
        after = self.commit('Change the updater')
        ran, printed = self.run_script(self.checkout(after), EVENT='push', BEFORE=merge)
        self.assertEqual({'server', 'race', 'contract', 'docker', 'windows', 'windows-app', 'web', 'mac-updater'}, ran)
        self.assertRegex(printed, r'(?m)^mac-updater +runs: server/internal/workers/macupdate/system_darwin\.go$')
        # The updater is no part of the Windows app; main runs its jobs
        # with the Windows server's all the same.
        self.assertRegex(printed, r'(?m)^windows-app +runs: main runs it with windows$')

    def test_a_push_runs_for_everything_since_the_commit_before_it(self):
        self.write({'server/main.go': 'package main\n\nfunc main() {}\n'})
        self.commit('Second')
        self.write({'CHANGELOG.md': 'Notes\n'})
        self.commit('Third')
        self.write({'deploy/linux/nfpm.yaml': 'name: watchmymedia\n'})
        third = self.commit('Fourth')
        # Three commits pushed at once: the first is further back than the
        # clone goes, and the script fetches it.
        clone = self.checkout(third)
        self.assertNotEqual(0, subprocess.run(['git', 'cat-file', '-e', self.first], cwd=clone, env=self.env,
                                              capture_output=True).returncode)
        ran, _ = self.run_script(clone, EVENT='push', BEFORE=self.first)
        self.assertEqual({'server', 'race', 'contract', 'docker', 'windows', 'windows-app', 'web', 'linux-packages'}, ran)

    def test_a_merge_on_main_leaves_the_apple_apps_to_its_pull_request(self):
        merge = self.pull_request({'apple/App/Home.swift': '\n', 'apple/TV/Home.swift': '\n', 'android/app.kt': 'class App\n'})
        clone = self.checkout(merge)
        before = self.git('rev-parse', merge + '^1')
        # The pull request's run builds them, whatever its commit looks like.
        self.assertEqual({'apple', 'apple-tv', 'android'}, self.run_script(clone, EVENT='pull_request')[0])
        self.assertEqual({'apple', 'apple-tv', 'android'}, self.run_script(clone, EVENT='pull_request', BEFORE=before)[0])
        # The push that merges it builds the rest again, whose caches main saves.
        ran, printed = self.run_script(clone, EVENT='push', BEFORE=before)
        self.assertEqual({'android'}, ran)
        self.assertRegex(printed, r"(?m)^apple +skipped: the pull requests' runs built it$")
        self.assertRegex(printed, r"(?m)^apple-tv +skipped: the pull requests' runs built it$")
        self.assertRegex(printed, r'(?m)^server +skipped$')

    def test_a_push_to_main_runs_for_everything_since_the_last_run_that_finished(self):
        # Three merges, quickly. The first one's run was cancelled by the
        # second, as it used to be, or replaced while it waited; the
        # second's too. The third's run is the first to finish since.
        first = self.merge(1, {'server/main.go': 'package main\n\nfunc main() {}\n', 'apple/App/Home.swift': '\n'})
        second = self.merge(2, {'android/app.kt': 'class App\n'})
        third = self.merge(3, {'CHANGELOG.md': 'Notes\n'})
        clone = self.checkout(third, depth=0)
        # From the commit before the push alone: nothing, and the server and
        # Android changes are never run on main.
        self.assertEqual(set(), self.run_script(clone, EVENT='push', BEFORE=second)[0])
        ran, printed = self.run_script(clone, EVENT='push', BEFORE=second, FINISHED=self.first)
        self.assertEqual({'server', 'race', 'contract', 'docker', 'windows', 'windows-app', 'web', 'android'}, ran)
        self.assertIn(f'since {self.first[:8]}, where the last run finished\n', printed)
        # Each of the three is a pull request's merge, whose run built the Apple apps.
        self.assertRegex(printed, r"(?m)^apple +skipped: the pull requests' runs built it$")
        # The newest finished run that this commit follows: not its own from
        # an earlier attempt, not one on a commit main no longer has, and
        # nothing that is not a commit.
        self.git('checkout', '--quiet', '-b', 'elsewhere', self.first)
        self.write({'web/src/App.tsx': '\n'})
        elsewhere = self.commit('Not on main')
        self.git('checkout', '--quiet', 'main')
        clone = self.checkout(third, depth=0)
        self.git('fetch', '--quiet', '--no-tags', 'origin', elsewhere, cwd=clone)
        finished = ' '.join([third, elsewhere, 'f' * 40, '--output=x', first, self.first])
        ran, printed = self.run_script(clone, EVENT='push', BEFORE=second, FINISHED=finished)
        self.assertEqual({'android'}, ran)
        self.assertIn(f'since {first[:8]}, where the last run finished\n', printed)
        # None of them usable: the commit before the push, as without a list.
        ran, printed = self.run_script(clone, EVENT='push', BEFORE=second, FINISHED=f'{third} {elsewhere} {"f" * 40}')
        self.assertEqual(set(), ran)
        self.assertIn(f'since {second[:8]}, the commit before this push\n', printed)

    def test_main_builds_the_apple_apps_when_a_commit_since_was_not_a_pull_requests_merge(self):
        self.merge(1, {'apple/App/Home.swift': '\n'})
        self.write({'apple/TV/Home.swift': '\n'})
        self.commit('Straight to main')
        third = self.merge(3, {'android/app.kt': 'class App\n'})
        clone = self.checkout(third, depth=0)
        ran, printed = self.run_script(clone, EVENT='push', BEFORE=self.git('rev-parse', third + '^1'), FINISHED=self.first)
        self.assertEqual({'apple', 'apple-tv', 'android'}, ran)
        # Three merges in a clone that stops short of the commit they are
        # measured from: they can't all be read, so the apps are built.
        self.git('reset', '--quiet', '--hard', self.first)
        for number in (4, 5):
            self.merge(number, {f'apple/App/Page{number}.swift': '\n'})
        third = self.merge(6, {'apple/App/Page6.swift': '\n'})
        self.assertEqual(set(), self.run_script(self.checkout(third, depth=0), EVENT='push', FINISHED=self.first)[0])
        self.assertEqual({'apple'}, self.run_script(self.checkout(third), EVENT='push', BEFORE=self.first,
                                                    FINISHED=self.first)[0])

    def test_a_merge_on_main_builds_the_apple_apps_for_new_package_pins(self):
        merge = self.pull_request({'apple/App/Home.swift': '\n', 'apple/Kit/Package.resolved': '{}\n'})
        ran, printed = self.run_script(self.checkout(merge), EVENT='push', BEFORE=self.git('rev-parse', merge + '^1'))
        self.assertEqual({'apple', 'apple-tv'}, ran)
        self.assertRegex(printed, r'(?m)^apple +runs: apple/Kit/Package\.resolved$')

    def test_a_push_no_pull_request_ran_builds_the_apple_apps(self):
        # Straight to main: nothing has built it.
        self.write({'apple/App/Home.swift': '\n'})
        direct = self.commit('Change')
        self.assertEqual({'apple'}, self.run_script(self.checkout(direct), EVENT='push', BEFORE=self.first)[0])
        # A merge made by hand, not by GitHub for a pull request.
        self.git('reset', '--quiet', '--hard', self.first)
        by_hand = self.pull_request({'apple/App/Home.swift': '\n'}, message="Merge branch 'topic'")
        self.assertEqual({'apple'}, self.run_script(self.checkout(by_hand), EVENT='push',
                                                    BEFORE=self.git('rev-parse', by_hand + '^1'))[0])
        # A pull request's merge pushed with a commit before it that no run saw.
        self.git('checkout', '--quiet', '-B', 'main', self.first)
        self.git('branch', '--quiet', '-D', 'topic')
        merge = self.pull_request({'apple/App/Home.swift': '\n'})
        self.assertEqual({'apple', 'web', 'docker'}, self.run_script(self.checkout(merge), EVENT='push', BEFORE=self.first)[0])

    def test_everything_runs_by_hand_and_without_a_commit_to_compare_with(self):
        clone = self.checkout(self.first)
        everything = set(changes.AREAS)
        for env in ({'EVENT': 'workflow_dispatch'}, {'EVENT': 'push', 'BEFORE': '0' * 40},
                    {'EVENT': 'push', 'BEFORE': 'f' * 40}, {'EVENT': 'push'}, {'EVENT': 'schedule'},
                    # Not a merge: a pull request's commit always is one.
                    {'EVENT': 'pull_request'}):
            with self.subTest(env=env):
                self.assertEqual(everything, self.run_script(clone, **env)[0])

    def test_here_it_prints_what_a_branch_would_run(self):
        self.git('checkout', '--quiet', '-b', 'topic')
        self.write({'apple/App/Home.swift': '\n'})
        self.commit('Change')
        result = subprocess.run([sys.executable, '-I', str(SCRIPT), 'main'], cwd=self.origin, env=self.env,
                                capture_output=True, text=True)
        self.assertEqual(0, result.returncode, result.stderr)
        # What its pull request would run once it is ready: a draft's Macs wait.
        self.assertRegex(result.stdout, r'(?m)^apple +runs, once the pull request is ready: apple/App/Home\.swift$')
        self.assertRegex(result.stdout, r'(?m)^apple-tv +skipped$')


if __name__ == '__main__':
    unittest.main()
