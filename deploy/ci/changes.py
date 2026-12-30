#!/usr/bin/env python3
"""Which CI jobs a change runs.

Each job in .github/workflows/ci.yml builds or tests one part of the
repository, and runs only when that part changed. AREAS names what each part
is made from; the workflow's changes job runs this and gives every other job
its answer (`needs.changes.outputs.<area>`). A job runs when:

  - a file its area names changed, other than guidance (GUIDANCE) and
    what the area leaves to another job (ELSEWHERE);
  - its own definition in ci.yml changed. A change to another job's does not
    run it, and neither does a comment. A change to what every job shares
    (the triggers, the permissions, the concurrency group) runs them all;
  - a job that needs its output runs (ALSO);
  - the run was started by hand, or there is no commit to compare with.

A run started by hand can name the areas to run (ONLY, the workflow's
`only` input: "windows", "apple-tv android"), to try a branch on one
platform without the rest; with none named it runs everything. A name that
is no area stops the run.

While a pull request is a draft (DRAFT), the jobs on GitHub's Macs and
Windows machines, and Android's, wait (HELD): those machines are the scarce
and slow ones, and a branch still being built or reviewed is pushed to many
times. The Linux jobs run as ever. Marking the pull request ready starts a
run with everything its change needs.

On main a run is never cancelled, and one that waits for another is
replaced by a newer one. So a push there is measured from the commit of
main's last run that finished (FINISHED, newest first), not from the commit
before the push: the merges whose own runs never started are then inside
this run's changes. Without such a run it is the commit before the push.

On main, pull requests' merges do not build the Apple apps again (ONCE):
each pull request's own run just did. Any other commit there builds them.

A pull request runs a job's short check when everything that started the
job is on the job's short list (SHORT): the generated Swift client builds
the Apple apps and runs the Kit's tests without the remote tests and the
Release builds, how the server starts installs the Linux packages on two
releases and not twelve, and an API change compiles Android and runs its
tests without lint, coverage and the release build. Each job reads
`needs.changes.outputs.<area>-short`, and runs in full unless it is 'true'.
main, a manual run and a change to the job itself always run in full.

The Windows app's jobs build, install and start the server whatever
changed in it, so on a pull request they run for the Windows files and the
parts of the server they install and start (the windows-app area); the
Windows server jobs still run for any server change, and so do the app's
jobs on main (ON_MAIN).

An area can be one step of a job: mac-updater is the Mac updater's tests in
server-macos, which the rest of that job runs without.

The scripts job is not here: it takes seconds, its tests read files across
the repository, and it runs for every change.

In the changes job the event comes from the environment:

    EVENT=pull_request DRAFT=false python3 -I deploy/ci/changes.py
    EVENT=push BEFORE=<sha> FINISHED='<sha> <sha>' python3 -I deploy/ci/changes.py
    EVENT=workflow_dispatch ONLY='windows' python3 -I deploy/ci/changes.py

Here, it prints what a pull request from this branch would run:

    python3 -I deploy/ci/changes.py            # against origin/main
    python3 -I deploy/ci/changes.py <commit>   # against another commit
"""
import os
import re
import subprocess
import sys

WORKFLOW = '.github/workflows/ci.yml'

# The TV app's own files. They are in web/, but only the TV jobs build or
# test them: the web job and the image's web build read none.
TV = ['web/tv/', 'web/vite.tv.config.ts', 'web/vite.tizen-core.config.ts']

# The cases of Search settings, the rules every app's settings search
# follows: the web's tests read them, and so do the apps' that search their
# own Settings. A change to them runs each of those.
SEARCH_CASES = 'web/src/lib/settingsSearch.cases.json'

# The cases of a page's selection, the web app's, which Android's tests read
# too. A change to them runs both.
SELECTION_CASES = 'web/src/lib/selection.cases.json'

# What each area is built or tested from: a name ending in / is a folder and
# everything under it, any other a file. deploy/ci/changes_test.py holds
# every job to one of these, and every name to something that is there.
AREAS = {
    # server and server-macos: every Go test, and what the Makefile's server
    # targets run.
    'server': ['server/', 'deploy/macos/fetch-ffmpeg.sh', 'Makefile'],
    # server-race.
    'race': ['server/', 'deploy/macos/fetch-ffmpeg.sh'],
    # contract: api/ and the web's copy and types against the server's code.
    'contract': ['server/', 'api/', 'web/src/api/', 'web/package.json', 'web/pnpm-lock.yaml', 'Makefile'],
    # web: the web app and the Cast receiver keep their own copies of the
    # icons, so brand/export is not theirs. Not the TV app (ELSEWHERE).
    'web': ['web/'],
    # samsung: the TV app's own files, what it imports from the web
    # app (the API types and src/lib), the web's dependencies, the configs
    # its lint, types and tests read, its packaging helpers and bundle check
    # (deploy/samsung), and the icon its build packs. Its tests also run
    # the parts of the Fire TV shell that need no Fire TV (vega/src), and
    # read the shell's manifest.
    'samsung': [*TV, 'web/src/lib/', 'web/src/api/', 'web/package.json', 'web/pnpm-lock.yaml',
                'web/eslint.config.js', 'web/tsconfig.json', 'web/vite.config.ts', 'deploy/samsung/',
                'brand/export/android/play-store-icon-512.png', 'vega/src/', 'vega/manifest.toml'],
    # lg: the same app and what it reads, built for LG: its packaging and
    # bundle check (deploy/lg, which reads deploy/samsung's), and the icons
    # its build packs.
    'lg': [*TV, 'web/src/lib/', 'web/src/api/', 'web/package.json', 'web/pnpm-lock.yaml',
           'web/eslint.config.js', 'web/tsconfig.json', 'web/vite.config.ts', 'deploy/lg/', 'deploy/samsung/bundle.py',
           'brand/export/webos/'],
    # vega: the same app and what it reads, built for Fire TV: its bundle
    # check (deploy/vega, which reads deploy/samsung's and deploy/lg's), the
    # shell's manifest and the icon the packaging puts in. Not the shell's
    # code: building it needs Amazon's Vega CLI, which no runner has.
    'vega': [*TV, 'web/src/lib/', 'web/src/api/', 'web/package.json', 'web/pnpm-lock.yaml',
             'web/eslint.config.js', 'web/tsconfig.json', 'web/vite.config.ts', 'deploy/vega/', 'deploy/samsung/bundle.py',
             'deploy/lg/bundle.py', 'vega/manifest.toml', 'brand/export/vega/'],
    'docker': ['deploy/Dockerfile', 'deploy/entrypoint.sh', '.dockerignore', 'deploy/ci/docker-smoke.sh',
               'deploy/ci/prepare-docker.py', 'server/', 'web/'],
    # linux-packages and linux-packages-install, thirteen jobs, so this list
    # is that on purpose: the packaging and its make targets (deploy/linux),
    # the files it packs from elsewhere, and the two parts of the server the
    # wrapper and the service rely on, how it starts and where it looks for
    # its folders, its config and ffmpeg. Not the root Makefile, and not the
    # rest of server/ or web/: the server, web and docker jobs cover what
    # the packages hold of those.
    'linux-packages': ['deploy/linux/', 'deploy/macos/fetch-ffmpeg.sh', 'deploy/macos/FFMPEG-LICENSE.md',
                       'deploy/config.example.yaml', 'LICENSE', 'server/cmd/server/', 'server/internal/config/'],
    # android: its client is generated from api/ when it builds, the job
    # ends with the baseline profile check, and its tests read Search
    # settings' cases and a page's selection's.
    'android': ['android/', 'api/', 'deploy/ci/baseline_profile.py', SEARCH_CASES, SELECTION_CASES],
    # apple and apple-tv: each app's own folders, the Kit and the project
    # they share, and the scripts their make targets run. Not api/: the apps
    # compile the Swift client committed in the Kit, which apple-api holds to
    # api/. Not apple/Tools, the generator apple-api builds. Not the scripts
    # only a release or a person runs (version.sh, generate.sh,
    # live-tv-fixture.py): version.sh's test is in the scripts job. The
    # Kit's tests, which apple runs, read Search settings' cases.
    'apple': ['apple/App/', 'apple/Widgets/', 'apple/UITests/', 'apple/Kit/', 'apple/project.yml', 'apple/scripts/select-xcode.sh',
              'apple/scripts/install-xcodegen.sh', 'apple/scripts/simulator.sh', 'apple/scripts/check-release-binary.sh',
              SEARCH_CASES],
    'apple-tv': ['apple/TV/', 'apple/TVUITests/', 'apple/TopShelf/', 'apple/Kit/', 'apple/project.yml',
                 'apple/scripts/select-xcode.sh', 'apple/scripts/install-xcodegen.sh', 'apple/scripts/simulator.sh',
                 'apple/scripts/check-release-binary.sh', 'apple/scripts/tv-ui-shard.py'],
    # apple-api: the committed Swift client is what api/ generates.
    'apple-api': ['api/', 'apple/Tools/', 'apple/Kit/Sources/WMMAPI/', 'apple/scripts/openapi-for-swift.py',
                  'apple/scripts/open-response-enums.py'],
    # windows-server and windows-live-tv: the server's own tests on Windows,
    # for any change to it, and what the Windows app's jobs run for.
    'windows': ['windows/', 'deploy/windows/', 'brand/export/windows/', 'Makefile', 'server/',
                'deploy/macos/fetch-ffmpeg.sh', 'deploy/release/embed-notes.sh', 'deploy/release/notes.sh',
                '.gitattributes'],
    # windows-app and windows-update: the app holds the server, the Makefile
    # builds both, and its icons are brand/export's. They build the
    # installers, install, update and remove them, start the server from the
    # tray and as a Windows service, and update a worker; none of that
    # depends on most of the server's code, which windows-server tests. So
    # of server/, only: what it is built with (go.mod, go.sum), how it starts
    # and runs as a service (cmd/server, config, tcptable), the worker and
    # how it and the server are updated and replaced (workers, updates,
    # replace), what the hardware check and the service's tests ask it
    # (hwdevice, shares, winpath), and every file built only for Windows
    # (ENDINGS). On main they run for any server change (ON_MAIN). And the
    # scripts windows/build.sh puts a release's notes in with, and the line
    # endings they are checked out with, which windows-app checks; not
    # CHANGELOG.md, which every release changes and the scripts' tests read.
    'windows-app': ['windows/', 'deploy/windows/', 'brand/export/windows/', 'Makefile', 'deploy/macos/fetch-ffmpeg.sh',
                    'deploy/release/embed-notes.sh', 'deploy/release/notes.sh', '.gitattributes',
                    'server/go.mod', 'server/go.sum', 'server/cmd/server/', 'server/internal/config/',
                    'server/internal/tcptable/', 'server/internal/workers/', 'server/internal/updates/',
                    'server/internal/replace/', 'server/internal/hwdevice/', 'server/internal/shares/',
                    'server/internal/winpath/'],
    # macos-app: the menu bar app's Swift package. Its tests stand in for
    # the server and the worker, and read the server's files of what the
    # program says (the sample statuses, the floor, Plays at once's
    # choices) and of what its service runs (the launch constraint).
    'macos-app': ['macos/', 'server/internal/workers/testdata/', 'server/internal/workers/macupdate/testdata/'],
    # server-macos's step for the Mac updater: its package and the one
    # package of the server its code is built from. Its tests attach real
    # disk images, which takes minutes of a Mac, and macOS's own services can
    # hold a disk they have only just been shown; nearly every package of the
    # server is beneath the tests' own imports, so Go's cache kept no result
    # for them and every server change ran them again. What calls the updater
    # (server/cmd/server) is not here: its tests run with the server's.
    'mac-updater': ['server/internal/workers/macupdate/', 'server/internal/workers/floor/'],
}

# Files an area is also built from, by how their names end, under a folder:
# Go builds a file named so for Windows alone, wherever it is.
ENDINGS = {'windows-app': ('server/', ('_windows.go', '_windows_test.go'))}

# What an area's folders hold that its job neither builds nor tests: the
# TV app, and for the Windows app's jobs the Mac updater beside the worker.
ELSEWHERE = {'web': TV, 'docker': TV, 'windows-app': ['server/internal/workers/macupdate/']}

# Guidance for people and agents: no build reads it, wherever it is. The
# scripts job checks the paths and make targets it names.
GUIDANCE = ('AGENTS.md', 'CLAUDE.md', 'README.md')

# An area that runs brings these with it: windows-app installs the web
# job's build.
ALSO = {'windows-app': ['web']}

# On main, an area that runs brings these with it: there the Windows app's
# jobs run for any change to the server they install, as before, so a
# change outside their own list that breaks an install shows after its
# merge and not on the next Windows pull request.
ON_MAIN = {'windows': ['windows-app']}

# A job's short check, on a pull request: when every file that started the
# area is on its list here, the job leaves out its longest steps, which
# such a change can't break (the workflow says which, at each job).
#   - apple, apple-tv: the Swift client generated from the API. It can
#     break the Kit and the apps compiling and the Kit's tests; the remote
#     tests run the app on its fakes.
#   - linux-packages: how the server starts and finds its config. It can
#     break the service starting, which one .deb and one .rpm show.
#   - android: the API its client is generated from when it builds.
SHORT = {
    'apple': ['apple/Kit/Sources/WMMAPI/'],
    'apple-tv': ['apple/Kit/Sources/WMMAPI/'],
    'linux-packages': ['server/cmd/server/', 'server/internal/config/'],
    'android': ['api/'],
}

# What a pull request's merge does not build again on main: the pull
# request's run just built it, on GitHub's scarce Macs, and the push after it
# repeated that (673 of 3,012 job-minutes in the runs of 17 to 19 November
# 2026, and two of that week's three failures were tests that fail now and
# then). They still run there for what only main does, which is save their
# caches: when the Swift package pins those are keyed on changed (PINS), and
# when the job itself did, whose saving steps no pull request runs.
ONCE = ('apple', 'apple-tv')
PINS = ('apple/project.yml', 'apple/Kit/Package.swift', 'apple/Kit/Package.resolved')

# What waits while a pull request is a draft: every area whose jobs run on
# a Mac or on Windows, and Android's, the longest of the Linux ones.
# server-macos shares the server area with a Linux job, so that job reads
# the draft answer itself. deploy/ci/changes_test.py holds this to the
# machine each job runs on.
HELD = ('android', 'apple', 'apple-tv', 'apple-api', 'windows', 'windows-app', 'macos-app', 'mac-updater')

JOB = re.compile(r'(?ms)^  ([\w-]+):\n(.*?)(?=^  [\w-]+:\n|\Z)')
GATE = re.compile(r"needs\.changes\.outputs\.([\w-]+) == 'true'")


def matches(path, name):
    return path.startswith(name) if name.endswith('/') else path == name


def ends(path, area):
    folder, endings = ENDINGS.get(area, ('', ()))
    return bool(endings) and path.startswith(folder) and path.endswith(endings)


def changed_areas(files):
    """For each area, the changed files it is built from."""
    built = [path for path in files if path.rsplit('/', 1)[-1] not in GUIDANCE]
    return {area: [path for path in built if (any(matches(path, name) for name in names) or ends(path, area))
                   and not any(matches(path, name) for name in ELSEWHERE.get(area, []))]
            for area, names in AREAS.items()}


def short(why):
    """The areas a pull request runs the short check of: each runs, and for nothing off its short list."""
    return {area for area, names in SHORT.items()
            if why[area] and all(any(matches(reason, name) for name in names) for reason in why[area])}


def code(text):
    """A piece of the workflow as what runs: no comment lines, no blank ones."""
    return [line.rstrip() for line in text.splitlines() if line.strip() and not line.lstrip().startswith('#')]


def parts(workflow):
    """What every job shares (the text above jobs:), and each job's own."""
    shared, _, jobs = workflow.partition('\njobs:\n')
    return code(shared), {name: code(body) for name, body in JOB.findall(jobs)}


def edited_areas(before, after):
    """The areas whose jobs differ between two versions of the workflow."""
    shared_before, jobs_before = parts(before)
    shared_after, jobs_after = parts(after)
    if shared_before != shared_after:
        return set(AREAS)
    areas = set()
    for name, body in jobs_after.items():
        if jobs_before.get(name) != body:
            areas.update(GATE.findall('\n'.join(body)))
    return areas & set(AREAS)


def plan(files, workflow_before, workflow_after, merged=False, on_main=False, draft=False):
    """For each area, why it runs: empty when it doesn't.

    merged: the change is a pull request's merge on main. on_main: the run is main's.
    draft: the pull request is a draft, and what waits for it to be ready does not run.
    """
    why = changed_areas(files)
    if merged:
        for area in ONCE:
            why[area] = [path for path in why[area] if path in PINS]
    if WORKFLOW in files:
        if workflow_before is None:
            return everything('there is no earlier ci.yml to compare with')
        for area in sorted(edited_areas(workflow_before, workflow_after)):
            why[area].append('its job in ci.yml')
    for area, others in (ON_MAIN if on_main else {}).items():
        for other in others:
            if why[area] and not why[other]:
                why[other].append(f'main runs it with {area}')
    if draft:
        for area in HELD:
            why[area] = []
    for area, others in ALSO.items():
        for other in others:
            if why[area] and not why[other]:
                why[other].append(f'{area} needs it')
    return why


def everything(reason):
    return {area: [reason] for area in AREAS}


def chosen(only):
    """For a run started by hand that names its areas: why each runs. Raises ValueError for a name that is no area."""
    names = only.replace(',', ' ').split()
    unknown = [name for name in names if name not in AREAS]
    if unknown:
        raise ValueError(f"only: no area is named {', '.join(unknown)}. The areas: {', '.join(AREAS)}")
    why = {area: ['named in the manual run'] if area in names else [] for area in AREAS}
    # As on main: the Windows app's jobs with the Windows server's, and what a job needs.
    for more in (ON_MAIN, ALSO):
        for area, others in more.items():
            for other in others:
                if why[area] and not why[other]:
                    why[other].append(f'{area} brings it')
    return why


def git(*args):
    return subprocess.run(['git', *args], check=True, capture_output=True, text=True).stdout


def have(commit):
    return subprocess.run(['git', 'cat-file', '-e', commit + '^{commit}'], capture_output=True).returncode == 0


def finished_before(commits):
    """The first of the commits main's runs finished on that this one follows, or None."""
    head = git('rev-parse', 'HEAD').strip()
    for commit in commits:
        if (re.fullmatch(r'[0-9a-f]{40}', commit) and commit != head and have(commit)
                and subprocess.run(['git', 'merge-base', '--is-ancestor', commit, 'HEAD'],
                                   capture_output=True).returncode == 0):
            return commit
    return None


def base_of(event, before, finished=()):
    """The commit a run's changes are measured from, or None without one."""
    if event == 'pull_request':
        # The commit checked out merges the pull request into its base
        # branch, and its first parent is that branch (fetch-depth: 2).
        parents = git('rev-list', '--parents', '-n', '1', 'HEAD').split()[1:]
        return parents[0] if len(parents) == 2 else None
    if event == 'push':
        last = finished_before(finished)
        if last:
            return last
    if event == 'push' and before.strip('0'):
        if not have(before):
            subprocess.run(['git', 'fetch', '--quiet', '--no-tags', '--depth=1', 'origin', before], capture_output=True)
        return before if have(before) else None
    return None


def merges_pull_requests(base):
    """Whether everything on this branch since base is pull requests' merges, as GitHub makes them."""
    commits = [line.split('\t', 1) for line in
               git('log', '--first-parent', '--format=%P%x09%s', f'{base}..HEAD').splitlines()]
    # Each one a merge, and the oldest made onto base: a clone that stops
    # short of base, or a base this branch only reaches sideways, is not it.
    return (bool(commits) and commits[-1][0].split()[:1] == [base]
            and all(len(parents.split()) == 2 and subject.startswith('Merge pull request #')
                    for parents, subject in commits))


def plan_from(base, merged=False, on_main=False, draft=False):
    files = [path for path in git('diff', '--name-only', '--no-renames', '-z', base, 'HEAD').split('\0') if path]
    shown = subprocess.run(['git', 'show', f'{base}:{WORKFLOW}'], capture_output=True, text=True)
    with open(WORKFLOW) as workflow:
        return plan(files, shown.stdout if shown.returncode == 0 else None, workflow.read(), merged, on_main, draft)


def reason(started):
    return started[0] + (f' and {len(started) - 1} more' if len(started) > 1 else '')


def main(argv):
    event = os.environ.get('EVENT', '')
    built = set()
    # A draft pull request: what waits for it to be ready, and would run.
    draft = event == 'pull_request' and os.environ.get('DRAFT', '') == 'true'
    waits = set()
    if event == 'workflow_dispatch':
        only = os.environ.get('ONLY', '')
        try:
            why = chosen(only) if only.strip() else everything('a manual run')
        except ValueError as problem:
            sys.exit(str(problem))
    elif event:
        before = os.environ.get('BEFORE', '')
        base = base_of(event, before, os.environ.get('FINISHED', '').split())
        on_main = event == 'push'
        why = plan_from(base, on_main=on_main) if base else everything('there is no earlier commit to compare with')
        if draft:
            ready = why
            why = plan_from(base, draft=True) if base else {area: [] if area in HELD else started for area, started in why.items()}
            waits = {area for area in HELD if ready[area]}
        if base and on_main:
            print(f"since {base[:8]}, {'the commit before this push' if base == before else 'where the last run finished'}\n")
            if merges_pull_requests(base):
                merged = plan_from(base, merged=True, on_main=True)
                built = {area for area in why if why[area] and not merged[area]}
                why = merged
    else:
        why = plan_from(git('merge-base', argv[1] if len(argv) > 1 else 'origin/main', 'HEAD').strip())
    # Only a pull request runs a short check, and what this prints for a
    # branch is what its pull request would run.
    shortened = short(why) if event in ('', 'pull_request') else set()
    answers = {area: (f"runs{' its short check' if area in shortened else ''}"
                      f"{', once the pull request is ready' if not event and area in HELD else ''}: {reason(started)}") if started else
               'waits for the pull request to be ready' if area in waits else
               "skipped: the pull requests' runs built it" if area in built else 'skipped'
               for area, started in why.items()}
    width = max(map(len, answers))
    for area, answer in answers.items():
        print(f'{area:<{width}}  {answer}')
    if os.environ.get('GITHUB_OUTPUT'):
        with open(os.environ['GITHUB_OUTPUT'], 'a') as output:
            for area, started in why.items():
                output.write(f"{area}={'true' if started else 'false'}\n")
            for area in SHORT:
                output.write(f"{area}-short={'true' if area in shortened else 'false'}\n")
            output.write(f"draft={'true' if draft else 'false'}\n")
    if os.environ.get('GITHUB_STEP_SUMMARY'):
        with open(os.environ['GITHUB_STEP_SUMMARY'], 'a') as summary:
            summary.write('| Area | This run |\n|---|---|\n')
            for area, answer in answers.items():
                summary.write(f'| `{area}` | {answer} |\n')


if __name__ == '__main__':
    main(sys.argv)
