"""The report of where CI's time went counts what it says it counts."""
import importlib.util
import io
import json
import pathlib
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout

ROOT = pathlib.Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('usage', ROOT / 'deploy/ci/usage.py')
usage = importlib.util.module_from_spec(spec)
spec.loader.exec_module(usage)

WORKFLOW = (ROOT / '.github/workflows/ci.yml').read_text()


def at(minute):
    """A time on one day, so many minutes into it."""
    return f'2026-01-02T{minute // 60:02d}:{minute % 60:02d}:00Z'


def job(name, start, length, conclusion='success', system='Linux', machine=True, last=True, lost=False, failed=(),
        waited=0):
    return {'name': name, 'conclusion': conclusion, 'created': at(start - waited), 'started': at(start),
            'completed': at(start + length), 'system': system, 'machine': machine, 'last': last, 'lost': lost,
            'failed': list(failed)}


def run(jobs, event='pull_request', branch='one', sha='a', created=0, conclusion='success', attempts=1, workflow='CI'):
    return {'id': created, 'workflow': workflow, 'event': event, 'conclusion': conclusion, 'branch': branch, 'sha': sha,
            'attempts': attempts, 'created': at(created), 'title': '', 'jobs': jobs}


def pull(branch='one', files=(), commits=None, number=1):
    return {'number': number, 'branch': branch, 'base': 'main', 'created': at(0), 'merged': at(600), 'closed': at(600),
            'author': 'someone', 'files': list(files), 'commits': commits or {}}


class Counting(unittest.TestCase):
    def test_a_job_minute_is_a_minute_on_a_machine(self):
        self.assertEqual(usage.minutes(job('server', 10, 7)), 7)
        # Cancelled while it queued, or given no machine: its start and end are GitHub's, not a machine's.
        self.assertEqual(usage.minutes(job('apple', 10, 15, 'cancelled', machine=False)), 0)

    def test_a_matrix_job_is_counted_with_its_job(self):
        self.assertEqual(usage.base('apple-tv (2)'), 'apple-tv')
        self.assertEqual(usage.base('linux-packages-install (debian:13, ubuntu-24.04-arm)'), 'linux-packages-install')
        self.assertEqual(usage.base('server'), 'server')

    def test_the_system_is_read_from_the_labels_the_workflow_uses(self):
        for label, system in (('macos-26', 'macOS'), ('xcode-27', 'macOS'), ('windows-latest', 'Windows'),
                              ('ubuntu-latest', 'Linux'), ('ubuntu-24.04-arm', 'Linux')):
            self.assertEqual(usage.system([label]), system)
            self.assertIn(label, WORKFLOW, f'{label} is no longer a machine ci.yml asks for')

    def test_each_job_is_tallied_by_how_it_ended(self):
        rows = usage.by_job([run([
            job('apple-tv (1)', 0, 30, system='macOS'), job('apple-tv (2)', 0, 20, 'failure', system='macOS'),
            job('apple-tv (1)', 40, 5, 'cancelled', system='macOS'),
            job('apple-tv (2)', 40, 15, 'cancelled', system='macOS', machine=False, lost=True),
            job('apple-tv (2)', 60, 15, 'cancelled', system='macOS', machine=False)])])
        row = rows['apple-tv']
        self.assertEqual((row['ran'], row['minutes'], row['passed'], row['failed'], row['cut'], row['lost']),
                         (3, 55, [30], 1, 1, 1))


class LaterRuns(unittest.TestCase):
    def test_a_run_after_the_first_is_named_for_what_was_pushed(self):
        commits = {'b': [1, 'Fix the test'], 'c': [2, "Merge remote-tracking branch 'origin/main' into one"],
                   'd': [2, "Merge branch 'other' into one"], 'e': [2, "Merge branch 'main' into one"]}
        runs = [run([], sha=sha, created=n * 30) for n, sha in enumerate('abcdee')]
        runs.append(run([], sha='z', created=300))  # Not among the pull request's commits: pushed over since.
        branches, kinds = usage.later_runs(runs, [pull(commits=commits)])
        self.assertEqual(len(branches['one']), 7)
        self.assertEqual({kind: [found[0]['sha'] for found in mine] for kind, mine in kinds.items()}, {
            'new commits': ['b', 'z'], 'a merge of main into the branch': ['c', 'e'],
            'a merge of another branch': ['d'], 'the same commit: marked ready, or reopened': ['e']})
        # With each: the minutes since the run before, and that run.
        self.assertEqual(kinds['new commits'][0][1], 30)
        self.assertEqual(kinds['new commits'][0][2]['sha'], 'a')

    def test_a_branch_used_twice_gives_each_run_its_own_pull_request(self):
        first = pull(files=['web/a.ts'], number=1) | {'created': at(0), 'closed': at(100)}
        second = pull(files=['server/a.go'], number=2) | {'created': at(200), 'closed': None}
        self.assertEqual(usage.pull_for(run([], created=50), [first, second])['number'], 1)
        self.assertEqual(usage.pull_for(run([], created=250), [first, second])['number'], 2)
        self.assertIsNone(usage.pull_for(run([], branch='other'), [first, second]))


class Why(unittest.TestCase):
    def reasons(self, files, names=('apple', 'apple-tv (1)', 'android', 'windows-app', 'linux-packages-install (debian:13, ubuntu-latest)')):
        rows = usage.why_ran([run([job(name, 0, 10) for name in names])], [pull(files=files)], WORKFLOW)
        return {name: reason for (name, reason), minutes in rows.items()}

    def test_a_job_ran_for_its_short_list_its_own_files_or_neither(self):
        client = self.reasons(['apple/Kit/Sources/WMMAPI/Client.swift', 'api/openapi.yaml', 'server/internal/api/x.go'])
        self.assertEqual(client['apple'], 'only apple/Kit/Sources/WMMAPI/')
        self.assertEqual(client['apple-tv'], 'only apple/Kit/Sources/WMMAPI/')
        self.assertEqual(client['android'], 'only api/')
        self.assertTrue(client['windows-app'].startswith('no file of its own changed'))

        own = self.reasons(['apple/Kit/Sources/WMMAPI/Client.swift', 'apple/TV/Home.swift', 'android/app/Main.kt',
                            'windows/App.cs', 'server/cmd/server/main.go', 'deploy/linux/build.sh'])
        self.assertEqual(own['apple'], 'only apple/Kit/Sources/WMMAPI/')
        for name in ('apple-tv', 'android', 'windows-app', 'linux-packages-install'):
            self.assertEqual(own[name], 'its own files changed', name)

        start = self.reasons(['server/cmd/server/main.go'])
        self.assertEqual(start['linux-packages-install'], 'only server/cmd/server/, server/internal/config/')
        self.assertTrue(start['apple'].startswith('no file of its own changed'))

    def test_a_job_counts_for_a_step_of_its_own_another_area_starts(self):
        # apple also holds the generated client to api/: that area's files are the job's own too.
        self.assertEqual(self.reasons(['apple/Tools/Package.swift'], ['apple'])['apple'], 'its own files changed')

    def test_every_gated_job_is_found_in_the_workflow(self):
        waits = usage.gates(WORKFLOW)
        self.assertEqual(waits['apple-tv'], ['apple-tv'] * len(waits['apple-tv']))
        self.assertEqual(waits['server-macos'][0], 'server')
        self.assertEqual(waits['linux-packages-install'][0], 'linux-packages')
        self.assertEqual(waits['scripts'], [])

    def test_a_run_with_no_pull_request_says_so(self):
        rows = usage.why_ran([run([job('apple', 0, 10)], branch='gone')], [], WORKFLOW)
        self.assertEqual(dict(rows), {('apple', 'no pull request found for the run'): 10})


class Main(unittest.TestCase):
    def test_a_job_cut_short_counts_when_the_next_run_does_not_run_it(self):
        cut = run([job('server', 0, 3, 'cancelled'), job('web', 0, 2)], 'push', created=0, conclusion='cancelled')
        runs = [cut, run([job('web', 5, 2)], 'push', created=5), run([job('server', 20, 3, 'cancelled')], 'push', created=20),
                run([job('server', 30, 8)], 'push', created=30)]
        self.assertEqual(usage.not_run_again(runs), [cut])

    def test_a_job_given_no_machine_counts_and_one_a_re_run_ran_again_does_not(self):
        lost = run([job('server-macos', 0, 15, 'cancelled', machine=False, lost=True)], 'push', created=0)
        again = run([job('apple', 20, 15, 'cancelled', machine=False, lost=True, last=False), job('apple', 60, 20)],
                    'push', created=20, attempts=2)
        after = run([job('scripts', 90, 1)], 'push', created=90)
        self.assertEqual(usage.not_run_again([lost, again, after]), [lost])


class ReRuns(unittest.TestCase):
    def test_a_job_that_failed_and_then_passed_in_the_same_run_is_listed_by_its_step(self):
        runs = [
            run([job('apple-tv (1)', 0, 30, 'failure', last=False, failed=['Test on an Apple TV simulator']),
                 job('apple-tv (1)', 60, 30), job('apple-tv (2)', 0, 30),
                 job('server', 0, 5, 'failure', last=False, failed=['Test']), job('server', 60, 5, 'failure', failed=['Test'])],
                attempts=2),
            # Fixed by a new commit: another run, so not the same code.
            run([job('web', 0, 2, 'failure', failed=['Lint'])], sha='a', created=100),
            run([job('web', 0, 2)], sha='b', created=200),
        ]
        self.assertEqual(dict(usage.failed_then_passed(runs)), {('apple-tv', 'Test on an Apple TV simulator'): 1})


class Fetching(unittest.TestCase):
    """What is asked of GitHub, with its answers stood in for."""

    def setUp(self):
        self.asked = []
        self.answers = {}
        real = usage.gh

        def gh(path, **params):
            self.asked.append(path)
            return self.answers.get((path, params.get('page', 1)), self.answers.get(path))
        usage.gh = gh
        self.addCleanup(setattr, usage, 'gh', real)

    def listed(self, ident, name, start, length, conclusion='success', runner='GitHub Actions 7', labels=('macos-26',),
               waited=0, steps=()):
        return {'id': ident, 'name': name, 'conclusion': conclusion, 'created_at': at(start - waited),
                'started_at': at(start), 'completed_at': at(start + length), 'labels': list(labels), 'runner_name': runner,
                'steps': [{'name': step, 'conclusion': how} for step, how in steps]}

    def test_a_re_runs_attempts_are_read_and_a_job_it_left_alone_is_counted_once(self):
        kept = self.listed(1, 'apple', 0, 20)
        self.answers['repos/o/r/actions/runs/9/attempts/1/jobs'] = {'jobs': [
            kept, self.listed(2, 'apple-tv (1)', 0, 30, 'failure', steps=[('Build', 'success'), ('Test', 'failure')]),
            self.listed(3, 'macos-app', 20, 0, 'cancelled', runner='', waited=20),
            self.listed(4, 'server-macos', 5, 0, 'cancelled', runner='', waited=5),
            self.listed(5, 'windows-signing', 0, 0, 'skipped')]}
        self.answers['repos/o/r/actions/runs/9/attempts/2/jobs'] = {'jobs': [
            kept, self.listed(6, 'apple-tv (1)', 60, 30), self.listed(7, 'macos-app', 60, 2),
            self.listed(8, 'server-macos', 60, 4), self.listed(9, 'windows-signing', 0, 0, 'skipped')]}
        self.answers['repos/o/r/check-runs/3/annotations'] = [
            {'message': 'The job was not acquired by Runner of type hosted even after multiple attempts'}]
        jobs = usage.jobs_of('o/r', {'id': 9, 'run_attempt': 2})
        found = {(j['name'], j['started']): j for j in jobs}
        self.assertEqual(len(jobs), 7, 'the job the re-run left alone is there once, and the skipped one not at all')
        self.assertTrue(found[('apple', at(0))]['last'])
        failed = found[('apple-tv (1)', at(0))]
        self.assertEqual((failed['last'], failed['failed'], failed['system']), (False, ['Test'], 'macOS'))
        self.assertTrue(found[('apple-tv (1)', at(60))]['last'])
        self.assertTrue(found[('macos-app', at(20))]['lost'])
        # Cancelled after five minutes in the queue: with its run, so GitHub is not asked why.
        self.assertFalse(found[('server-macos', at(5))]['lost'])
        self.assertEqual([path for path in self.asked if 'check-runs' in path], ['repos/o/r/check-runs/3/annotations'])
        self.assertNotIn('id', failed)

    def test_the_runs_github_starts_itself_share_one_name(self):
        self.assertEqual(usage.named({'name': 'CI', 'path': '.github/workflows/ci.yml'}), 'CI')
        for name, path in (('gradle in /android - Update #1753095164', 'dynamic/dependabot/dependabot-updates'),
                           ('Graph Update: go_modules in /server #1780554433', 'dynamic/dependency-graph/auto-submission')):
            self.assertEqual(usage.named({'name': name, 'path': path}), usage.OTHERS)

    def test_a_long_list_is_read_to_its_end(self):
        self.answers[('repos/o/r/pulls/1/files', 1)] = [{'filename': f'a{n}'} for n in range(100)]
        self.answers[('repos/o/r/pulls/1/files', 2)] = [{'filename': 'b'}]
        self.assertEqual(len(usage.pages('repos/o/r/pulls/1/files')), 101)


class Report(unittest.TestCase):
    def data(self):
        runs = [
            run([job('server', 0, 8), job('apple-tv (1)', 0, 30, 'failure', system='macOS', last=False, failed=['Test']),
                 job('apple-tv (1)', 60, 31, system='macOS', waited=9)], sha='a', created=0, attempts=2),
            run([job('server', 100, 3, 'cancelled')], sha='b', created=100, conclusion='cancelled'),
            run([job('server', 110, 8)], sha='c', created=110),
            run([job('server', 300, 9), job('macos-app', 300, 15, 'cancelled', 'macOS', machine=False, lost=True)],
                'push', 'main', 'm', 300, 'failure'),
            run([job('binaries', 400, 12), job('android', 400, 20)], 'push', 'v1.2.3', 't', 400, workflow='Release'),
        ]
        commits = {'b': [1, 'More'], 'c': [2, "Merge branch 'main' into one"]}
        return {'repo': 'o/r', 'since': '2026-01-02', 'until': '2026-01-02', 'runs': runs,
                'pulls': [pull(files=['server/internal/api/x.go'], commits=commits)],
                'cache': {'bytes': 3 * 2 ** 30, 'count': 12, 'on': '2026-01-03'}}

    def printed(self, data):
        out = io.StringIO()
        usage.report(data, WORKFLOW, out)
        return out.getvalue()

    def test_the_report_has_every_table_and_its_figures_add_up(self):
        text = self.printed(self.data())
        for heading in ('Workflows', 'CI, by what started the run', 'CI, by job', 'Pull requests',
                        'Pull request work that gave no result', 'Why the long jobs ran, on pull requests', 'main',
                        'Re-runs', 'Releases', 'The cache'):
            self.assertIn(f'\n{heading}\n{"-" * len(heading)}\n', text)
        lines = [' '.join(line.split()) for line in text.splitlines()]
        self.assertIn('o/r, 2026-01-02 to 2026-01-02: 5 runs, 121 job-minutes, 30 of them in jobs a re-run ran again', lines)
        self.assertIn('CI 4 5 89', lines)
        self.assertIn('Release 1 1 32', lines)
        self.assertIn('A pull request 3 80 61 2 passed, 1 cancelled', lines)
        self.assertIn('A push to main 1 9 0 1 failed', lines)
        self.assertIn('apple-tv macOS 2 61 68.5% 31.0 1 0 0', lines)
        self.assertIn('macos-app macOS 0 0 0.0% - 0 0 1', lines)
        self.assertIn('1 of 3 macOS jobs waited more than 5 minutes for a machine; 1 got none, after 15 minutes of waiting', lines)
        self.assertIn('new commits 1 3 0 0', lines)
        self.assertIn('a merge of main into the branch 1 8 1 1', lines)
        self.assertIn('1 runs were cancelled, with 3 job-minutes in them (0 on Macs); 3 job-minutes were in jobs cut short', lines)
        self.assertIn('server its own files changed 19', lines)
        self.assertIn('1 runs were re-run, 1 times in all; 1 of them then passed. The jobs they ran again had used 30 job-minutes',
                      lines)
        self.assertIn('apple-tv Test 1', lines)
        self.assertIn('v1.2.3 2026-01-02 06:40 1 32 passed android binaries', lines)
        self.assertIn('3.00 GB in 12 entries on 2026-01-03, of the 10 GB a repository is allowed', lines)

    def test_days_with_no_run_print_without_a_fault(self):
        text = self.printed({'repo': 'o/r', 'since': '2026-01-02', 'until': '2026-01-02', 'runs': [], 'pulls': []})
        self.assertIn('0 runs, 0 job-minutes', text)
        self.assertNotIn('The cache', text)

    def test_a_saved_file_prints_with_no_request(self):
        real = usage.gh
        usage.gh = lambda *a, **k: self.fail('a saved file needs nothing from GitHub')
        self.addCleanup(setattr, usage, 'gh', real)
        with tempfile.TemporaryDirectory() as folder:
            saved = pathlib.Path(folder) / 'saved.json'
            saved.write_text(json.dumps(self.data()))
            out = io.StringIO()
            with redirect_stdout(out):
                usage.main(['--read', str(saved)])
        self.assertEqual(out.getvalue(), self.printed(self.data()))

    def test_days_are_asked_for_when_no_file_is_read(self):
        with self.assertRaises(SystemExit), redirect_stderr(io.StringIO()) as err:
            usage.main([])
        self.assertIn('give the first and the last day', err.getvalue())
        with self.assertRaises(ValueError), redirect_stderr(io.StringIO()):
            usage.main(['December', '2026-12-24'])


if __name__ == '__main__':
    unittest.main()
