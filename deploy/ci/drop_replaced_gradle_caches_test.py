"""What main removes of Gradle's caches: drop-replaced-gradle-caches.sh."""
import json
import os
import pathlib
import subprocess
import tempfile
import textwrap
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
SCRIPT = ROOT / 'deploy/ci/drop-replaced-gradle-caches.sh'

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

JOB = 'gradle-home-v2|Linux-X64|android[b8a35c2f917259958c9abe8f2ff1b5ff]-'
MB = 1048576


def key(kind, digit):
    return f'gradle-{kind}-v2-{digit * 32}'


# main after three Android runs, as it was on 2026-12-24 with the digits
# changed: the first saved everything (1), the second everything again for
# a new Gradle (2), and the third only the parts that changed (3).
FIRST, SECOND, THIRD = '2026-12-24T17:48:52.520076Z', '2026-12-24T20:51:16.906865Z', '2026-12-24T22:25:08.493102Z'
PARTS = ('build-cache', 'dependencies', 'generated-gradle-jars', 'groovy-dsl', 'instrumented-jars', 'kotlin-dsl',
         'transforms', 'wrapper-zips')
CHANGED = ('build-cache', 'dependencies')
SIZES = {'build-cache': 410, 'dependencies': 691, 'generated-gradle-jars': 38, 'transforms': 473, 'wrapper-zips': 128}
HOME = JOB + 'c' * 40
MAIN = ([(f'1{n}', FIRST[:17] + '40.1Z', SIZES.get(part, 0), key(part, '1')) for n, part in enumerate(PARTS)]
        + [('19', FIRST, 9, JOB + 'a' * 40)]
        + [(f'2{n}', SECOND[:17] + '02.1Z', SIZES.get(part, 0), key(part, '2')) for n, part in enumerate(PARTS)]
        + [('29', SECOND, 9, JOB + 'b' * 40)]
        + [(f'3{n}', THIRD[:17] + '01.1Z', SIZES.get(part, 0), key(part, '3')) for n, part in enumerate(PARTS)
           if part in CHANGED]
        + [('39', THIRD, 9, HOME)])
# What the third run's home entry uses: its own two and the second run's rest.
IN_USE = [key(part, '3' if part in CHANGED else '2') for part in PARTS]
REPLACED = ([f'1{n}' for n in range(len(PARTS))] + ['19']
            + [f'2{n}' for n, part in enumerate(PARTS) if part in CHANGED] + ['29'])


class DropReplacedGradleCachesTest(unittest.TestCase):
    def run_script(self, caches=MAIN, home=HOME, names=IN_USE, remove=True, refuse=(), list_fails=False, folders=True):
        with tempfile.TemporaryDirectory() as tmp:
            stub = pathlib.Path(tmp)
            (stub / 'gh').write_text(GH)
            (stub / 'gh').chmod(0o755)
            (stub / 'list').write_text(''.join(f'{id}\t{created}\t{size * MB}\t{name}\n'
                                               for id, created, size, name in caches))
            (stub / 'refuse').write_text(''.join(f'{id}\n' for id in refuse))
            if list_fails:
                (stub / 'list-fails').touch()
            # The home entry as restored: its record of the caches it uses,
            # a file beside it and one of Gradle's own, which is not text.
            record = stub / 'gradle/.setup-gradle'
            record.mkdir(parents=True)
            (record / 'gradle-home.json').write_text(json.dumps(
                {'entries': [{'artifactType': name.split('-v2-')[0], 'cacheKey': name} for name in names]}))
            (stub / 'gradle/caches').mkdir()
            (stub / 'gradle/caches/journal.bin').write_bytes(b'\x00\xff' * 64 + b'gradle-9.9.4-bin\x00')
            env = {'PATH': f"{stub}{os.pathsep}{os.environ['PATH']}", 'STUB': str(stub),
                   'GITHUB_REPOSITORY': 'example/repository', 'GH_TOKEN': 'synthetic'}
            if remove:
                env['REMOVE'] = 'true'
            arguments = [home] if home is not None else []
            if folders:
                arguments += [str(stub / 'gradle/caches'), str(stub / 'gradle/notifications'), str(record)]
            done = subprocess.run(['bash', str(SCRIPT), *arguments], env=env, capture_output=True, text=True)
            removed = (stub / 'removed').read_text().split() if (stub / 'removed').exists() else []
            asked = (stub / 'asked').read_text() if (stub / 'asked').exists() else ''
            return done, removed, asked

    def test_it_removes_what_the_newest_set_no_longer_uses(self):
        done, removed, asked = self.run_script()
        self.assertEqual(0, done.returncode, done.stderr)
        # The first run's whole set, the second's two parts that the third
        # replaced, and both older home entries. The second run's parts
        # that the third still uses stay, though they are older.
        self.assertEqual(sorted(REPLACED), sorted(removed))
        self.assertIn(f'removed {key("dependencies", "1")} (691 MB)\n', done.stdout)
        self.assertIn("Gradle's caches on main: 9 kept, 12 removed (2859 MB)\n", done.stdout)
        # Asked of main alone, for every cache of Gradle's.
        self.assertIn('repos/example/repository/actions/caches', asked)
        self.assertIn('key=gradle-', asked)
        self.assertIn('ref=refs/heads/main', asked)
        self.assertIn('--paginate', asked)

    def test_a_pull_request_only_says_what_it_would_remove(self):
        done, removed, _ = self.run_script(remove=False)
        self.assertEqual(0, done.returncode, done.stderr)
        self.assertEqual([], removed)
        self.assertIn(f'would remove {key("transforms", "1")} (473 MB)\n', done.stdout)
        self.assertIn("Gradle's caches on main: 9 in use, 12 would be removed (2859 MB)\n", done.stdout)

    def test_a_kind_the_home_entry_does_not_name_and_anything_newer_stay(self):
        other = ('90', FIRST, 5, 'gradle-configuration-cache-v2-' + '9' * 32)
        another = ('91', FIRST, 5, 'gradle-home-v2|Linux-X64|release[0123]-' + 'a' * 40)
        # A run that started after this one has saved a part and its home entry.
        newer = [('40', '2026-12-24T23:00:00.1Z', 410, key('build-cache', '4')),
                 ('49', '2026-12-24T23:00:05.1Z', 9, JOB + 'd' * 40)]
        done, removed, _ = self.run_script(MAIN + [other, another] + newer)
        self.assertEqual(0, done.returncode, done.stderr)
        self.assertEqual(sorted(REPLACED), sorted(removed))

    def test_it_removes_nothing_when_it_cannot_tell_what_is_in_use(self):
        cases = {
            'no home entry was restored': dict(home=''),
            'no folders to read': dict(folders=False),
            'the home entry names no cache': dict(names=[]),
            'it names caches in a form this does not know': dict(names=['gradle-dependencies-v3-short']),
            'main has none of the caches it names': dict(names=[key(part, '7') for part in PARTS]),
            'main does not have the home entry': dict(home=JOB + 'e' * 40),
            'the list could not be had': dict(list_fails=True),
        }
        for why, arguments in cases.items():
            with self.subTest(why):
                done, removed, _ = self.run_script(**arguments)
                self.assertEqual(0, done.returncode, done.stderr)
                self.assertEqual([], removed)
                self.assertIn('::warning::', done.stdout)
                self.assertIn('nothing removed', done.stdout)

    def test_a_cache_it_cannot_remove_does_not_fail_the_job(self):
        done, removed, _ = self.run_script(refuse=['11'])
        self.assertEqual(0, done.returncode, done.stderr)
        self.assertEqual(sorted(set(REPLACED) - {'11'}), sorted(removed))
        self.assertIn(f'::warning::could not remove {key("dependencies", "1")}\n', done.stdout)
        self.assertIn('11 removed', done.stdout)


if __name__ == '__main__':
    unittest.main()
