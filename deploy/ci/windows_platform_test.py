"""Keep the hosted Server exception out of ordinary desktop artifacts."""
import json
import os
import pathlib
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


if __name__ == '__main__':
    unittest.main()
