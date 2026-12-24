"""What main removes from the cache after it saves: drop-replaced-caches.sh."""
import os
import pathlib
import subprocess
import tempfile
import textwrap
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
SCRIPT = ROOT / 'deploy/ci/drop-replaced-caches.sh'

# A gh that answers the two calls the script makes: the list, as its --jq
# prints it, from a file, and each removal, which it writes down.
GH = textwrap.dedent('''\
    #!/usr/bin/env bash
    case " $* " in
      *" -X GET "*)
        printf '%s\\n' "$*" >> "$STUB/asked"
        [ ! -e "$STUB/list-fails" ] || exit 1
        cat "$STUB/list" ;;
      *" -X DELETE "*)
        id=${@: -1}; id=${id##*/}
        ! grep -qx "$id" "$STUB/refuse" 2>/dev/null || exit 1
        echo "$id" >> "$STUB/removed" ;;
      *) exit 2 ;;
    esac
    ''')

PREFIX = 'go-server-Linux-X64-'
OLD = PREFIX + 'go1.27.5-ffmpeg-sums-' + 'a' * 40
OLDER = PREFIX + 'go1.27.4-ffmpeg-sums-' + 'b' * 40
KEY = PREFIX + 'go1.27.5-ffmpeg-sums-' + 'c' * 40
NEWER = PREFIX + 'go1.27.5-ffmpeg-sums-' + 'd' * 40


class DropReplacedCachesTest(unittest.TestCase):
    def run_script(self, caches, key=KEY, prefix=PREFIX, refuse=(), list_fails=False):
        with tempfile.TemporaryDirectory() as tmp:
            stub = pathlib.Path(tmp)
            (stub / 'gh').write_text(GH)
            (stub / 'gh').chmod(0o755)
            (stub / 'list').write_text(''.join(f'{id}\t{created}\t{name}\n' for id, created, name in caches))
            (stub / 'refuse').write_text(''.join(f'{id}\n' for id in refuse))
            if list_fails:
                (stub / 'list-fails').touch()
            env = {'PATH': f"{stub}{os.pathsep}{os.environ['PATH']}", 'STUB': str(stub),
                   'GITHUB_REPOSITORY': 'example/repository', 'GH_TOKEN': 'synthetic'}
            done = subprocess.run(['bash', str(SCRIPT), key, prefix], env=env, capture_output=True, text=True)
            removed = (stub / 'removed').read_text().split() if (stub / 'removed').exists() else []
            asked = (stub / 'asked').read_text() if (stub / 'asked').exists() else ''
            return done, removed, asked

    def test_it_removes_the_older_caches_of_the_same_job_and_keeps_the_new_one(self):
        done, removed, asked = self.run_script([
            ('3', '2026-12-24T17:44:03.100000Z', KEY),
            ('2', '2026-12-24T16:12:40.100000Z', OLD),
            ('1', '2026-12-20T09:00:00.100000Z', OLDER),
        ])
        self.assertEqual(0, done.returncode, done.stderr)
        self.assertEqual(['2', '1'], removed)
        self.assertIn(f'removed {OLD}', done.stdout)
        # Only main's caches, and only this job's, are asked for.
        self.assertIn('repos/example/repository/actions/caches', asked)
        self.assertIn(f'key={PREFIX}', asked)
        self.assertIn('ref=refs/heads/main', asked)

    def test_a_save_that_failed_leaves_the_cache_before_it(self):
        done, removed, _ = self.run_script([('2', '2026-12-24T16:12:40.100000Z', OLD)])
        self.assertEqual(0, done.returncode, done.stderr)
        self.assertEqual([], removed)
        self.assertIn('was not saved', done.stdout)

    def test_an_old_commit_run_again_leaves_the_newer_caches(self):
        done, removed, _ = self.run_script([
            ('4', '2026-12-24T18:30:00.100000Z', NEWER),
            ('3', '2026-12-24T17:44:03.100000Z', KEY),
            ('2', '2026-12-24T16:12:40.100000Z', OLD),
        ])
        self.assertEqual(0, done.returncode, done.stderr)
        self.assertEqual(['2'], removed)

    def test_another_jobs_caches_stay_even_if_github_lists_them(self):
        # server-race's and the shared modules' keys do not start with the
        # server job's prefix; should the list ever hold them, they stay.
        done, removed, _ = self.run_script([
            ('3', '2026-12-24T17:44:03.100000Z', KEY),
            ('9', '2026-12-24T16:00:00.100000Z', 'go-server-race-Linux-X64-go1.27.5-ffmpeg-sums-' + 'a' * 40),
            ('8', '2026-12-24T16:00:00.100000Z', 'go-modules-Linux-X64-sums'),
        ])
        self.assertEqual(0, done.returncode, done.stderr)
        self.assertEqual([], removed)

    def test_a_key_outside_the_prefix_removes_nothing(self):
        done, removed, asked = self.run_script([('2', '2026-12-24T16:12:40.100000Z', OLD)],
                                               key='go-contract-Linux-X64-x-' + 'c' * 40)
        self.assertEqual(0, done.returncode, done.stderr)
        self.assertEqual([], removed)
        self.assertEqual('', asked)

    def test_a_cache_it_cannot_remove_or_list_does_not_fail_the_job(self):
        caches = [('3', '2026-12-24T17:44:03.100000Z', KEY),
                  ('2', '2026-12-24T16:12:40.100000Z', OLD),
                  ('1', '2026-12-20T09:00:00.100000Z', OLDER)]
        done, removed, _ = self.run_script(caches, refuse=['2'])
        self.assertEqual(0, done.returncode, done.stderr)
        self.assertEqual(['1'], removed)
        self.assertIn(f'::warning::could not remove {OLD}', done.stdout)
        done, removed, _ = self.run_script(caches, list_fails=True)
        self.assertEqual(0, done.returncode, done.stderr)
        self.assertEqual([], removed)
        self.assertIn("::warning::could not list main's caches", done.stdout)


if __name__ == '__main__':
    unittest.main()
