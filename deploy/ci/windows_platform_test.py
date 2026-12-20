"""Keep the hosted Server exception out of ordinary desktop artifacts."""
import json
import os
import pathlib
import re
import subprocess
import sys
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]


class WindowsPlatformBuildTest(unittest.TestCase):
    def test_ci_builds_refuse_missing_host_signals_and_release_versions(self):
        hosted = dict(GITHUB_ACTIONS='true', RUNNER_ENVIRONMENT='github-hosted', RUNNER_OS='Windows', VERSION='development')
        cases = [dict(hosted, **{key: ''}) for key in ('GITHUB_ACTIONS', 'RUNNER_ENVIRONMENT', 'RUNNER_OS')]
        cases += [dict(hosted, VERSION='v1.2.3'), dict(hosted, VERSION='v1.2.3-rc.1')]
        for script in ('build.sh', 'installer.sh'):
            for values in cases:
                with self.subTest(script=script, values=values):
                    result = subprocess.run(['bash', str(ROOT / 'windows' / script), '--ci-server-host'],
                                            env=dict(os.environ, **values), capture_output=True, text=True, timeout=10)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertIn('require development on disposable hosted Windows CI', result.stderr)

    def test_only_a_ci_build_takes_the_runs_own_signer(self):
        # The update test signs its installers with a certificate made for
        # the run; a normal build must never trust it.
        result = subprocess.run(['bash', str(ROOT / 'windows' / 'build.sh')],
                                env=dict(os.environ, WINDOWS_CI_SIGNER='e30=', VERSION='development'),
                                capture_output=True, text=True, timeout=10)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Only a CI-only build takes the run's own signer", result.stderr)
        # The update test's exception is for hosted CI only.
        for script in ('build.sh', 'installer.sh'):
            with self.subTest(script=script):
                result = subprocess.run(['bash', str(ROOT / 'windows' / script), '--ci-server-host'],
                                        env=dict(os.environ, WINDOWS_UPDATE_TEST='true', VERSION='v3.3.1', GITHUB_ACTIONS=''),
                                        capture_output=True, text=True, timeout=10)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn('require development on disposable hosted Windows CI', result.stderr)

    def test_generated_tray_metadata_distinguishes_ci_builds(self):
        with tempfile.TemporaryDirectory() as tmp:
            descriptions = []
            for ci in ('false', 'true'):
                out = pathlib.Path(tmp) / ci
                subprocess.run([sys.executable, '-I', str(ROOT / 'windows/resources.py'), str(out), 'development', ci], check=True)
                tray = json.loads((out / 'tray.json').read_text())
                descriptions.append(tray['RT_VERSION']['#1']['0000']['info']['0409']['FileDescription'])
                self.assertEqual(tray['RT_MANIFEST']['#1']['0409']['minimum-os'], 'win10')
                server = json.loads((out / 'server.json').read_text())
                self.assertNotIn('minimum-os', server['RT_MANIFEST']['#1']['0409'])
            self.assertEqual(descriptions, ['WatchMyMedia', 'WatchMyMedia (CI host validation only)'])

    def test_the_apps_version_is_bare_whichever_form_the_tag_has(self):
        with tempfile.TemporaryDirectory() as tmp:
            for given in ('v3.3.0', '3.3.0'):
                out = pathlib.Path(tmp) / given
                subprocess.run([sys.executable, '-I', str(ROOT / 'windows/resources.py'), str(out), given, 'false'], check=True)
                for name in ('tray', 'server'):
                    with self.subTest(given=given, name=name):
                        v = json.loads((out / (name + '.json')).read_text())['RT_VERSION']['#1']['0000']
                        self.assertEqual(v['info']['0409']['ProductVersion'], '3.3.0')
                        self.assertEqual(v['info']['0409']['FileVersion'], '3.3.0')
                        self.assertEqual(v['fixed']['product_version'], '3.3.0.99')

    def test_the_installer_says_its_version_bare_whichever_form_the_tag_has(self):
        # A copy of installer.sh in a folder of its own, with a makensis
        # that only writes down what it was given.
        with tempfile.TemporaryDirectory() as tmp:
            root = pathlib.Path(tmp)
            (root / 'windows').mkdir()
            (root / 'bin').mkdir()
            (root / 'windows' / 'installer.sh').write_text((ROOT / 'windows' / 'installer.sh').read_text())
            stub = root / 'bin' / 'makensis'
            stub.write_text('#!/bin/sh\nprintf "%s\\n" "$@" > "$MAKENSIS_ARGS"\n')
            stub.chmod(0o755)
            for given in ('v3.3.0', '3.3.0'):
                with self.subTest(given=given):
                    args = root / ('args-' + given)
                    env = dict(os.environ, VERSION=given, MAKENSIS_ARGS=str(args), PATH=str(root / 'bin') + os.pathsep + os.environ['PATH'])
                    for key in ('GITHUB_ACTIONS', 'WINDOWS_UPDATE_TEST'):
                        env.pop(key, None)
                    subprocess.run(['bash', str(root / 'windows' / 'installer.sh')], env=env, check=True, capture_output=True, timeout=10)
                    got = args.read_text().splitlines()
                    self.assertIn('-DVERSION=3.3.0', got)
                    self.assertIn('-DVERSION_NUMERIC=3.3.0.0', got)
                    self.assertTrue(any(a.startswith('-DOUTPUT=') and a.endswith('/WatchMyMedia-3.3.0-x64-setup-unsigned.exe') for a in got), got)


    def test_no_smoke_reads_a_registry_value_that_may_be_missing_with_a_throw(self):
        # Get-ItemPropertyValue throws for a value that isn't there whatever
        # -ErrorAction says: the update smoke stopped reading a record the
        # task hadn't written yet (run 50504446451). Read the key whole.
        for script in sorted((ROOT / 'windows').glob('*.ps1')):
            for n, line in enumerate(script.read_text().splitlines(), 1):
                code = line.split('#', 1)[0]
                self.assertNotIn('Get-ItemPropertyValue', code, f'{script.name}:{n}')

    def test_a_smoke_tests_pipe_holds_what_the_trays_does(self):
        # A step says where it is before it reads what to do; with no buffer
        # (.NET's default), its first line and the request each waited for
        # the other to be read, and the service smoke hung (run 50465899389).
        go = (ROOT / 'windows/internal/service/pipe_windows.go').read_text()
        sizes = re.search(r'CreateNamedPipe\(.*?, 1, (\d+)<<(\d+), (\d+)<<(\d+), 0, &sa\)', go, re.S)
        self.assertIsNotNone(sizes, 'service.Listen makes its pipe another way')
        want = f', {int(sizes[1]) << int(sizes[2])}, {int(sizes[3]) << int(sizes[4])})'
        pipes = 0
        for script in sorted((ROOT / 'windows').glob('*.ps1')):
            text = script.read_text()
            for start in (m.end() for m in re.finditer(r'NamedPipeServerStream\]::new\(', text)):
                depth, end = 1, start
                while depth:
                    depth += {'(': 1, ')': -1}.get(text[end], 0)
                    end += 1
                pipes += 1
                self.assertTrue(text[start - 1:end].endswith(want), f'{script.name}: {text[start:end]}')
        self.assertGreater(pipes, 0)

    def test_an_install_folder_holds_only_what_the_installer_puts_there(self):
        # The installer has -secure-install-dir close its folder, which takes
        # one that has files already only when each is one it installs
        # (installFiles). The service smoke filled its folder from the app
        # folder, CI-ONLY.txt and all, and its /SERVICE install stopped with
        # exit 1 (run 50612520307). And a file the installer puts there that
        # installFiles doesn't name would stop the next update.
        nsi = (ROOT / 'windows/installer.nsi').read_text()
        installed = set(re.findall(r'^\s*File "\$\{APPDIR\}\\([^"]+)"', nsi, re.M)) | {'uninstall.exe'}
        go = (ROOT / 'windows/internal/service/installdir_windows.go').read_text()
        known = re.search(r'installFiles = \[\]string\{(.*?)\}', go, re.S)
        self.assertIsNotNone(known, 'installdir_windows.go names its files another way')
        self.assertLessEqual(installed, set(re.findall(r'"([^"]+)"', known[1])))
        build = (ROOT / 'windows/build.sh').read_text()
        app = set(re.findall(r'"\$out/([^"/]+)"', build))
        for sources in re.findall(r'^\s*cp (\S+) "\$out/"', build, re.M):
            group = re.fullmatch(r'(.*/)\{(.*)\}', sources)
            app |= set(group[2].split(',')) if group else {sources.rsplit('/', 1)[-1]}
        extra = app - installed
        self.assertIn('CI-ONLY.txt', extra)
        smoke = (ROOT / 'windows/service-smoke.ps1').read_text()
        copy = re.search(r"Copy-Item \(Join-Path \$appDir '\*'\) \$install(.*)", smoke)
        self.assertIsNotNone(copy, 'the service smoke fills its install folder another way')
        excluded = set(re.findall(r"'([^']+)'", copy[1].split('-Exclude', 1)[1])) if '-Exclude' in copy[1] else set()
        self.assertEqual(extra, excluded)
        self.assertNotIn('-Recurse', copy[1])

    def test_the_installer_writes_its_reason_only_where_the_update_task_reads_it(self):
        # It runs as SYSTEM or an administrator and empties the /REASON=
        # file it writes: the tray checks the path (-check-reason) before
        # anything could write there, and the installer drops it when the
        # check fails.
        nsi = (ROOT / 'windows/installer.nsi').read_text()
        read = nsi.index('${GetOptions} $0 "/REASON=" $ReasonFile')
        check = nsi.index('-check-reason "$ReasonFile"', read)
        failed = nsi.index('${If} $0 != 0', check)
        self.assertEqual(nsi[failed:nsi.index('${EndIf}', failed)].split('\n')[1].strip(), 'StrCpy $ReasonFile ""')
        on_init = nsi.index('Function .onInit')
        self.assertNotIn('!insertmacro Stop', nsi[on_init:check], 'a Stop in .onInit before the check writes an unchecked path')
        self.assertEqual(nsi.count('"$ReasonFile" w'), 1, 'only Said writes the reason')
        tray = (ROOT / 'windows/cmd/tray/main_windows.go').read_text()
        self.assertIn('flag.String("check-reason"', tray)
        self.assertIn('service.CheckReasonFile(*checkReason)', tray)

    def test_uninstalling_removes_the_workers_folder_with_or_without_its_service(self):
        # A switch back from the service, or one that failed, keeps the
        # worker's logs in its folder; the uninstall removes that too, and
        # gives up only when there is a service it couldn't remove.
        nsi = (ROOT / 'windows/installer.nsi').read_text()
        section = nsi[nsi.index('Section "Uninstall"'):]
        call = section.index("-service worker-remove -remove-data")
        line_start = section.rindex('\n', 0, call) + 1
        self.assertTrue(section[line_start:call].lstrip().startswith('ExecWait'))
        before = section[:line_start]
        self.assertEqual(before.count('${If}'), before.count('${EndIf}'), 'worker-remove runs only inside an ${If}')
        after = section[call:section.index('${EndIf}', call)]
        self.assertIn('${If} $WorkerInstalled == 1', after)
        self.assertIn('${AndIf} $1 != 0', after)


if __name__ == '__main__':
    unittest.main()
