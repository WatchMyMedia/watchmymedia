#!/usr/bin/env python3
"""Where CI's time went, between two dates.

A change to the workflows or to how pull requests are pushed is meant to
cost fewer job-minutes, fewer cancelled runs or fewer re-runs. This prints
the same tables for any range of days, so a range before the change can be
set beside one after it:

    python3 -I deploy/ci/usage.py 2026-12-01 2026-12-24
    python3 -I deploy/ci/usage.py 2026-12-01 2026-12-24 --save december.json
    python3 -I deploy/ci/usage.py --read december.json

It asks GitHub through `gh api`, some 2,500 requests for a month here, and
changes nothing. --save keeps what it fetched; --read prints from such a
file with no request. --repo names another repository than the one `gh`
finds for this folder. Days are UTC, by when a run was created.

What it counts:

  - A job-minute is a minute a job spent on a machine, from its start to
    its end. A job that never reached one counts none, and a job GitHub gave
    up finding a machine for ("got no machine") is counted apart, with the
    minutes it waited.
  - Every attempt of a run: a re-run's earlier attempts are fetched too, and
    a job the re-run left alone is counted once. A job is "replaced" when a
    re-run ran it again; what a run or a job came to is its last attempt's.
  - Why a job ran is read from the pull request's files as they are now,
    by deploy/ci/changes.py's own lists, so a pull request that grew is
    counted by what it became, and by today's rules.

The tables: each workflow; CI by what started the run and by job; pushes to
open pull requests and what the later ones were; work in cancelled runs;
why the long jobs ran; main; re-runs, with the jobs that failed and then
passed on the same code; releases; and the cache as it is now.
"""
import argparse
import json
import statistics
import subprocess
import sys
import time
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor
from datetime import date, datetime, timedelta, timezone
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import changes  # noqa: E402

CI = 'CI'
RELEASE = 'Release'
OTHERS = "GitHub's own (Dependabot's updates and the like)"
STARTED = (('pull_request', 'A pull request'), ('push', 'A push to main'), ('workflow_dispatch', 'By hand'))
# What GitHub writes on a job it cancelled for want of a machine.
NO_MACHINE = 'was not acquired by Runner'
LONG_WAIT = 5  # minutes a job waited for a machine before it counts as waiting
GAVE_UP = 10  # minutes; GitHub cancels a job it finds no machine for after about fifteen


# Fetching.

def gh(path, **params):
    """One GET, as parsed JSON; None when GitHub has nothing there."""
    args = ['gh', 'api', '-X', 'GET', path]
    for key, value in params.items():
        args += ['-f', f'{key}={value}']
    for wait in (0, 2, 8, 30):
        time.sleep(wait)
        out = subprocess.run(args, capture_output=True, text=True)
        if out.returncode == 0:
            return json.loads(out.stdout)
        if 'HTTP 404' in out.stderr:
            return None
    raise SystemExit(f'{path}: {out.stderr.strip()}')


def pages(path, key=None, **params):
    """Every item of a list that comes a hundred at a time."""
    found, page = [], 1
    while True:
        got = gh(path, per_page=100, page=page, **params) or []
        items = got[key] if key else got
        found += items
        if len(items) < 100:
            return found
        page += 1


def system(labels):
    text = ' '.join(labels or []).lower()
    # GitHub's Macs are macos-<version>, or xcode-<version> for the image with that Xcode.
    return 'macOS' if 'macos' in text or 'xcode' in text else 'Windows' if 'windows' in text else 'Linux'


def jobs_of(repo, run):
    """A run's jobs across its attempts, each once: a re-run of some jobs lists the others again as they were."""
    seen = {}
    attempts = run['run_attempt'] or 1
    for attempt in range(1, attempts + 1):
        for job in pages(f"repos/{repo}/actions/runs/{run['id']}/attempts/{attempt}/jobs", 'jobs'):
            if job['conclusion'] in (None, 'skipped'):
                continue
            seen.setdefault((job['name'], job['started_at']), {
                'name': job['name'], 'conclusion': job['conclusion'], 'created': job.get('created_at'),
                'started': job['started_at'], 'completed': job['completed_at'], 'system': system(job.get('labels')),
                'machine': bool(job.get('runner_name')), 'id': job['id'],
                'failed': [step['name'] for step in job.get('steps') or [] if step['conclusion'] == 'failure'],
            })['last'] = attempt == attempts
    found = list(seen.values())
    for job in found:
        # Cancelled with no machine: its run was cancelled while it queued, or GitHub found it none, which
        # it says on the job after a quarter of an hour of trying. Only a job that waited is worth asking about.
        number = job.pop('id')
        job['lost'] = (not job['machine'] and job['conclusion'] == 'cancelled'
                       and between(job['created'], job['completed']) >= GAVE_UP
                       and any(NO_MACHINE in (note.get('message') or '')
                               for note in gh(f'repos/{repo}/check-runs/{number}/annotations') or []))
    return found


def pulls_of(repo, branch):
    owner = repo.split('/')[0]
    found = []
    for pull in pages(f'repos/{repo}/pulls', state='all', head=f'{owner}:{branch}'):
        number = pull['number']
        found.append({
            'number': number, 'branch': branch, 'base': pull['base']['ref'], 'created': pull['created_at'],
            'merged': pull['merged_at'], 'closed': pull['closed_at'], 'author': pull['user']['login'],
            'files': [f['filename'] for f in pages(f'repos/{repo}/pulls/{number}/files')],
            'commits': {c['sha']: [len(c['parents']), c['commit']['message'].split('\n')[0]]
                        for c in pages(f'repos/{repo}/pulls/{number}/commits')},
        })
    return found


def named(run):
    """A run's workflow: its name, or one name for those GitHub starts itself, each of which it names anew."""
    return run['name'] if (run.get('path') or '').startswith('.github/') else OTHERS


def fetch(repo, since, until, say=lambda text: None):
    listed = []
    day = date.fromisoformat(since)
    while day <= date.fromisoformat(until):
        # A day at a time: a search gives at most a thousand runs.
        listed += pages(f'repos/{repo}/actions/runs', 'workflow_runs', created=f'{day}..{day}')
        day += timedelta(days=1)
    say(f'{len(listed)} runs; reading their jobs')
    with ThreadPoolExecutor(8) as pool:
        jobs = list(pool.map(lambda run: jobs_of(repo, run), listed))
        runs = [{'id': run['id'], 'workflow': named(run), 'event': run['event'], 'conclusion': run['conclusion'],
                 'branch': run['head_branch'], 'sha': run['head_sha'], 'attempts': run['run_attempt'] or 1,
                 'created': run['created_at'], 'title': run.get('display_title') or '', 'jobs': found}
                for run, found in zip(listed, jobs)]
        branches = sorted({run['branch'] for run in runs if run['event'] == 'pull_request' and run['branch']})
        say(f'{len(branches)} branches with a pull request; reading their files and commits')
        pulls = [pull for found in pool.map(lambda branch: pulls_of(repo, branch), branches) for pull in found]
    usage = gh(f'repos/{repo}/actions/cache/usage') or {}
    return {'repo': repo, 'since': since, 'until': until, 'runs': runs, 'pulls': pulls,
            'cache': {'bytes': usage.get('active_caches_size_in_bytes', 0), 'count': usage.get('active_caches_count', 0),
                      'on': datetime.now(timezone.utc).strftime('%Y-%m-%d')}}


# Counting.

def when(text):
    return datetime.fromisoformat(text.replace('Z', '+00:00')) if text else None


def between(start, end):
    return max(0.0, (when(end) - when(start)).total_seconds() / 60) if start and end else 0.0


def minutes(job):
    return between(job['started'], job['completed']) if job['machine'] else 0.0


def base(name):
    """A job's name without its matrix: apple-tv (1) is apple-tv."""
    return name.split(' (')[0]


def total(runs, only=lambda job: True):
    return sum(minutes(job) for run in runs for job in run['jobs'] if only(job))


def ends(runs):
    names = {'success': 'passed', 'failure': 'failed', None: 'still going'}
    counts = Counter(names.get(run['conclusion'], run['conclusion']) for run in runs)
    return ', '.join(f'{n} {name}' for name, n in counts.most_common())


def by_job(runs):
    """For each job: its system, how often it ran, its minutes, its usual length, and how it ended."""
    rows = defaultdict(lambda: {'system': '', 'ran': 0, 'minutes': 0.0, 'passed': [], 'failed': 0, 'cut': 0, 'lost': 0})
    for run in runs:
        for job in run['jobs']:
            row = rows[base(job['name'])]
            row['system'] = job['system']
            if job['lost']:
                row['lost'] += 1
            if not job['machine']:
                continue
            row['ran'] += 1
            row['minutes'] += minutes(job)
            if job['conclusion'] == 'success':
                row['passed'].append(minutes(job))
            row['failed'] += job['conclusion'] == 'failure'
            row['cut'] += job['conclusion'] == 'cancelled'
    return dict(rows)


def pull_for(run, pulls):
    """The pull request a run was for: its branch's, the one open when the run began."""
    mine = [pull for pull in pulls if pull['branch'] == run['branch']]
    for pull in mine:
        if pull['created'] <= run['created'] and (not pull['closed'] or run['created'] <= pull['closed']):
            return pull
    return mine[-1] if mine else None


def later_runs(runs, pulls):
    """Each branch's pull request runs after its first, by what the push was."""
    branches = defaultdict(list)
    for run in sorted(runs, key=lambda run: run['created']):
        branches[run['branch']].append(run)
    kinds = defaultdict(list)
    for branch, mine in branches.items():
        for before, run in zip(mine, mine[1:]):
            parents, subject = ((pull_for(run, pulls) or {}).get('commits') or {}).get(run['sha'], [1, ''])
            if run['sha'] == before['sha']:
                kind = 'the same commit: marked ready, or reopened'
            elif parents > 1 and ("'main'" in subject or 'origin/main' in subject):
                kind = 'a merge of main into the branch'
            elif parents > 1:
                kind = 'a merge of another branch'
            else:
                kind = 'new commits'
            kinds[kind].append((run, between(before['created'], run['created']), before))
    return branches, dict(kinds)


def gates(workflow):
    """For each job of ci.yml, the areas it waits for."""
    return {name: [area for area in changes.GATE.findall(body) if area in changes.AREAS]
            for name, body in changes.JOB.findall(workflow.partition('\njobs:\n')[2])}


def why_ran(runs, pulls, workflow):
    """Pull request job-minutes by why the job had to run, from the pull request's files."""
    waits = gates(workflow)
    rows = Counter()
    for run in runs:
        pull = pull_for(run, pulls)
        changed = changes.changed_areas(pull['files']) if pull else {}
        for job in run['jobs']:
            areas = waits.get(base(job['name']))
            if not areas or not minutes(job):
                continue
            # The job's own area is the first it waits for; another starts one of its steps.
            files = changed.get(areas[0], [])
            short = changes.SHORT.get(areas[0], [])
            if not pull:
                reason = 'no pull request found for the run'
            elif files and short and all(any(changes.matches(path, name) for name in short) for path in files):
                reason = 'only ' + ', '.join(short)
            elif files or any(changed.get(area) for area in areas):
                reason = 'its own files changed'
            else:
                reason = 'no file of its own changed: its job in the workflow, or another job brought it'
            rows[(base(job['name']), reason)] += minutes(job)
    return rows


def not_run_again(runs):
    """main's runs with a job cut short, or given no machine, that the next run there did not run at all."""
    mine = sorted(runs, key=lambda run: run['created'])
    return [run for run, after in zip(mine, mine[1:])
            if {base(job['name']) for job in run['jobs'] if job['last'] and job['conclusion'] == 'cancelled'}
            - {base(job['name']) for job in after['jobs'] if job['machine']}]


def failed_then_passed(runs):
    """Jobs that failed and passed in a later attempt of the same run, so on the same code: by job and step."""
    found = Counter()
    for run in runs:
        tries = defaultdict(list)
        for job in sorted(run['jobs'], key=lambda job: job['started'] or ''):
            tries[job['name']].append(job)
        for name, mine in tries.items():
            for n, job in enumerate(mine):
                if job['conclusion'] == 'failure' and any(later['conclusion'] == 'success' for later in mine[n + 1:]):
                    found[(base(name), ', '.join(job['failed']) or 'no step named')] += 1
    return found


# Printing.

def table(out, head, rows):
    rows = [[str(cell) for cell in row] for row in rows]
    if not rows:
        print('  none', file=out)
        return
    widths = [max(len(row[n]) for row in [head, *rows]) for n in range(len(head))]
    # Numbers to the right, words to the left.
    figures = [all(not cell.strip('0123456789.,%-') for cell in (row[n] for row in rows)) for n in range(len(head))]
    for row in [head, *rows]:
        cells = [cell.rjust(width) if figure else cell.ljust(width) for cell, width, figure in zip(row, widths, figures)]
        print('  ' + '  '.join(cells).rstrip(), file=out)


def title(out, text):
    print(f'\n{text}\n{"-" * len(text)}', file=out)


def report(data, workflow, out=None):
    out = out or sys.stdout
    runs, pulls = data['runs'], data['pulls']
    ci = [run for run in runs if run['workflow'] == CI]
    print(f"{data['repo']}, {data['since']} to {data['until']}: {len(runs)} runs, {total(runs):,.0f} job-minutes, "
          f"{total(runs, lambda job: not job['last']):,.0f} of them in jobs a re-run ran again", file=out)

    title(out, 'Workflows')
    names = Counter(run['workflow'] for run in runs)
    table(out, ['Workflow', 'Runs', 'Attempts', 'Job-minutes'],
          [[name, n, sum(run['attempts'] for run in runs if run['workflow'] == name),
            f"{total([run for run in runs if run['workflow'] == name]):,.0f}"] for name, n in names.most_common()])

    title(out, 'CI, by what started the run')
    rows = []
    for event, name in STARTED:
        mine = [run for run in ci if run['event'] == event]
        if mine:
            rows.append([name, len(mine), f'{total(mine):,.0f}', f"{total(mine, lambda job: job['system'] == 'macOS'):,.0f}",
                         ends(mine)])
    table(out, ['Started by', 'Runs', 'Job-minutes', 'On Macs', 'Ended'], rows)

    title(out, 'CI, by job')
    jobs = by_job(ci)
    everything = sum(row['minutes'] for row in jobs.values()) or 1
    table(out, ['Job', 'System', 'Ran', 'Job-minutes', 'Share', 'Median', 'Failed', 'Cut short', 'Got no machine'],
          [[name, row['system'], row['ran'], f"{row['minutes']:,.0f}", f"{100 * row['minutes'] / everything:.1f}%",
            f"{statistics.median(row['passed']):.1f}" if row['passed'] else '-', row['failed'], row['cut'], row['lost']]
           for name, row in sorted(jobs.items(), key=lambda item: -item[1]['minutes']) if row['ran'] or row['lost']])
    systems = Counter()
    for row in jobs.values():
        systems[row['system']] += row['minutes']
    print('  ' + ', '.join(f'{name} {n:,.0f}' for name, n in systems.most_common()) + ' job-minutes', file=out)
    macs = [job for run in ci for job in run['jobs'] if job['system'] == 'macOS']
    waited = [job for job in macs if job['machine'] and between(job['created'], job['started']) > LONG_WAIT]
    lost = [job for job in macs if job['lost']]
    print(f'  {len(waited)} of {len(macs)} macOS jobs waited more than {LONG_WAIT} minutes for a machine; '
          f"{len(lost)} got none, after {sum(between(job['created'], job['completed']) for job in lost):,.0f} minutes of waiting",
          file=out)
    days = Counter(run['created'][:10] for run in ci)
    print('  Busiest days: ' + '; '.join(
        f"{day} ({n} runs, {total([run for run in ci if run['created'][:10] == day]):,.0f} job-minutes)"
        for day, n in days.most_common(3)), file=out)

    title(out, 'Pull requests')
    opened = [pull for pull in pulls if data['since'] <= pull['created'][:10] <= data['until']]
    merged = sorted(between(pull['created'], pull['merged']) for pull in opened if pull['merged'])
    print(f'  {len(opened)} opened in these days, {len(merged)} of them merged'
          + (f', half within {statistics.median(merged):.0f} minutes of opening' if merged else ''), file=out)
    asked = [run for run in ci if run['event'] == 'pull_request']
    branches, kinds = later_runs(asked, pulls)
    counts = [len(mine) for mine in branches.values()]
    costs = sorted((total(mine) for mine in branches.values()), reverse=True)
    print(f'  {len(branches)} branches had a pull request run: {sum(n == 1 for n in counts)} had one, '
          f'{sum(2 <= n <= 3 for n in counts)} two or three, {sum(4 <= n <= 6 for n in counts)} four to six, '
          f'{sum(n >= 7 for n in counts)} seven or more', file=out)
    if costs:
        print(f'  The ten costliest branches used {100 * sum(costs[:10]) / (sum(costs) or 1):.0f}% of the pull request '
              f'job-minutes; first runs used {total([mine[0] for mine in branches.values()]):,.0f}', file=out)
    print('\n  Runs after a branch\'s first:', file=out)
    table(out, ['The push was', 'Runs', 'Job-minutes', 'Within 20 minutes of the run before', 'Of those, cancelled it'],
          [[kind, len(found), f'{total([run for run, _, _ in found]):,.0f}', sum(gap < 20 for _, gap, _ in found),
            sum(gap < 20 and before['conclusion'] == 'cancelled' for _, gap, before in found)]
           for kind, found in sorted(kinds.items(), key=lambda item: -len(item[1]))])
    print('\n  The costliest branches:', file=out)
    table(out, ['Branch', 'Runs', 'Job-minutes', 'On Macs', 'Jobs that failed'],
          [[branch[:44], len(mine), f'{total(mine):,.0f}', f"{total(mine, lambda job: job['system'] == 'macOS'):,.0f}",
            ', '.join(f'{name} {n}' for name, n in Counter(
                base(job['name']) for run in mine for job in run['jobs'] if job['conclusion'] == 'failure').most_common(4))]
           for branch, mine in sorted(branches.items(), key=lambda item: -total(item[1]))[:8]])

    title(out, 'Pull request work that gave no result')
    cancelled = [run for run in asked if run['conclusion'] == 'cancelled']
    cut = Counter()
    for run in asked:
        for job in run['jobs']:
            if job['conclusion'] == 'cancelled':
                cut[base(job['name'])] += minutes(job)
    print(f'  {len(cancelled)} runs were cancelled, with {total(cancelled):,.0f} job-minutes in them '
          f"({total(cancelled, lambda job: job['system'] == 'macOS'):,.0f} on Macs); {sum(cut.values()):,.0f} "
          'job-minutes were in jobs cut short', file=out)
    table(out, ['Job cut short', 'Job-minutes'], [[name, f'{n:,.0f}'] for name, n in cut.most_common(8) if n >= 1])

    title(out, 'Why the long jobs ran, on pull requests')
    reasons = why_ran(asked, pulls, workflow)
    longest = Counter()
    for (name, _), n in reasons.items():
        longest[name] += n
    table(out, ['Job', 'Why it ran', 'Job-minutes'],
          [[name, reason, f'{n:,.0f}'] for long, _ in longest.most_common(10)
           for (name, reason), n in sorted(reasons.items(), key=lambda item: -item[1]) if name == long and n >= 1])

    title(out, 'main')
    pushed = sorted((run for run in ci if run['event'] == 'push'), key=lambda run: run['created'])
    gaps = [between(before['created'], run['created']) for before, run in zip(pushed, pushed[1:])]
    cancelled = [run for run in pushed if run['conclusion'] == 'cancelled']
    print(f'  {len(pushed)} runs: {ends(pushed)}. {sum(gap < 10 for gap in gaps)} began within ten minutes of the one '
          f'before ({sum(gap < 2 for gap in gaps)} within two)', file=out)
    print(f'  {len(cancelled)} were cancelled, with {total(cancelled):,.0f} job-minutes in them; in '
          f'{len(not_run_again(pushed))} runs a job was cut short, or got no machine, that the next run did not run',
          file=out)
    table(out, ['Job on main', 'Ran', 'Job-minutes', 'Cut short'],
          [[name, row['ran'], f"{row['minutes']:,.0f}", row['cut']]
           for name, row in sorted(by_job(pushed).items(), key=lambda item: -item[1]['minutes'])[:10] if row['ran']])

    title(out, 'Re-runs')
    again = [run for run in ci if run['attempts'] > 1]
    print(f"  {len(again)} runs were re-run, {sum(run['attempts'] - 1 for run in again)} times in all; "
          f"{sum(run['conclusion'] == 'success' for run in again)} of them then passed. The jobs they ran again "
          f"had used {total(again, lambda job: not job['last']):,.0f} job-minutes", file=out)
    replaced = Counter(base(job['name']) for run in again for job in run['jobs'] if not job['last'])
    print('  Run again most: ' + ', '.join(f'{name} {n}' for name, n in replaced.most_common(8)), file=out)
    print('\n  Failed, then passed on the same code:', file=out)
    table(out, ['Job', 'Step that failed', 'Times'],
          [[name, step[:70], n] for (name, step), n in failed_then_passed(ci).most_common(20)])

    title(out, 'Releases')
    table(out, ['Tag', 'Created', 'Attempts', 'Job-minutes', 'Ended', 'Jobs that ran'],
          [[run['branch'], run['created'][:16].replace('T', ' '), run['attempts'], f'{total([run]):,.0f}',
            ends([run]).split(' ', 1)[1], ' '.join(sorted({base(job['name']) for job in run['jobs'] if job['machine']}))]
           for run in sorted((run for run in runs if run['workflow'] == RELEASE), key=lambda run: run['created'])])

    cache = data.get('cache') or {}
    if cache.get('count'):
        title(out, 'The cache')
        print(f"  {cache['bytes'] / 2 ** 30:.2f} GB in {cache['count']} entries on {cache['on']}, of the 10 GB "
              'a repository is allowed', file=out)


def main(argv):
    parser = argparse.ArgumentParser(description="Where CI's time went, between two dates.")
    parser.add_argument('since', nargs='?', help='the first day, as 2026-12-01')
    parser.add_argument('until', nargs='?', help='the last day')
    parser.add_argument('--repo', help='owner/name; this folder\'s repository when left out')
    parser.add_argument('--save', help='keep what was fetched in this file')
    parser.add_argument('--read', help='print from a file --save made, with no request')
    args = parser.parse_args(argv)
    if args.read:
        data = json.loads(Path(args.read).read_text())
    else:
        if not (args.since and args.until):
            parser.error('give the first and the last day, or --read a saved file')
        for day in (args.since, args.until):
            date.fromisoformat(day)
        repo = args.repo or subprocess.run(['gh', 'repo', 'view', '--json', 'nameWithOwner', '--jq', '.nameWithOwner'],
                                           capture_output=True, text=True, check=True).stdout.strip()
        data = fetch(repo, args.since, args.until, lambda text: print(text, file=sys.stderr, flush=True))
        if args.save:
            Path(args.save).write_text(json.dumps(data))
    workflow = (Path(__file__).resolve().parents[2] / changes.WORKFLOW).read_text()
    report(data, workflow)


if __name__ == '__main__':
    main(sys.argv[1:])
