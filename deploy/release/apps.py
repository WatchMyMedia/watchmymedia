#!/usr/bin/env python3
"""Which apps a release builds: those with a change since the release before.

A release of the server alone used to build every app again under a new
number: a TestFlight upload, a bundle for Google Play and TV packages that
held nothing new. .github/workflows/release.yml's check job runs this, and
its ios, android and tv jobs build only when their app is named here. The
server's own jobs (the binaries, the Linux packages, the Mac and Windows
apps and the image) are not this script's: a tag always builds them.

An app builds when a file of its own changed between the release before
and the tagged commit (APPS). Not its tests, its guidance, or the client
generated from api/: an app built before works with the newer server as it
is, and a change the app uses changes the app's own files too.

The release before a tag is the newest earlier tag the tagged commit holds:
for a release, the last release, not a beta or a release candidate, since
an app last built for a beta still needs a build under the release's
number; for a beta or a release candidate, the last tag of any kind.
With no such tag, every app builds.

A run started by hand on the tag (EVENT=workflow_dispatch) builds the apps
its `apps` input names (APPS: "ios", "ios android tv") and nothing else,
which is how an app this left out is built after all:

    gh workflow run release.yml --ref v1.2.3 -f apps=ios

Run it here to see what a tag would build:

    python3 -I deploy/release/apps.py v1.2.3              at HEAD
    python3 -I deploy/release/apps.py v1.2.3 origin/main  at that commit

In the workflow it writes ios, android and tv, each true or false, to
GITHUB_OUTPUT, and what it found to the job's summary.
"""
import os
import re
import subprocess
import sys

# The TV app's own files, as deploy/ci/changes.py lists them (TV there);
# deploy/release/apps_test.py holds the two lists to each other.
TV = ['web/tv/', 'web/vite.tv.config.ts', 'web/vite.tizen-core.config.ts']

# For each app job of release.yml: what people call it, the files that are
# its own, and those of them that no build of the app holds.
APPS = {
    'ios': {
        'name': 'the iPhone, iPad and Apple TV apps',
        'files': ['apple/'],
        # The tests, the client generator, the Swift client generated from
        # api/, and the fakes, which only a Debug build links
        # (apple/scripts/check-release-binary.sh).
        'not': ['apple/UITests/', 'apple/TVUITests/', 'apple/Kit/Tests/', 'apple/Tools/', 'apple/Kit/Sources/WMMAPI/',
                'apple/Kit/Sources/WMMFakes/'],
    },
    'android': {
        'name': 'the Android app',
        'files': ['android/'],
        # The client generated from api/ (android/AGENTS.md).
        'not': ['android/core/api/src/main/kotlin/media/watchmy/client/core/api/apis/',
                'android/core/api/src/main/kotlin/media/watchmy/client/core/api/models/',
                'android/core/api/src/main/kotlin/media/watchmy/client/core/api/infrastructure/'],
        # Each module's tests.
        'parts': ['/src/test/', '/src/androidTest/'],
    },
    'tv': {
        'name': 'the Samsung and LG TV apps',
        'files': TV,
        'endings': ['.test.ts', '.test.tsx'],
    },
}

# Guidance and the tests of scripts: in no app, wherever they are.
NEVER = ('.md', '_test.py')

TAG = re.compile(r'v(\d+)\.(\d+)\.(\d+)(?:-(alpha|beta|rc)\.(\d+))?')


def order(tag):
    """What sorts release tags oldest first, or None for a tag that is no release's."""
    found = TAG.fullmatch(tag)
    if not found:
        return None
    major, minor, patch, kind, number = found.groups()
    # alpha, beta, rc, then the release itself.
    return (int(major), int(minor), int(patch), ('alpha', 'beta', 'rc', None).index(kind), int(number or 0))


def is_release(tag):
    return order(tag)[3] == 3


def before(tag, tags, holds):
    """The release before `tag`: the newest earlier tag that `holds` says the tagged commit has. None when there is none."""
    mine = order(tag)
    earlier = [other for other in tags if order(other) and order(other) < mine and (is_release(other) or not is_release(tag))]
    for other in sorted(earlier, key=order, reverse=True):
        if holds(other):
            return other
    return None


def counts(path, app):
    """Whether a change to `path` is a change to the app."""
    rules = APPS[app]
    return (any(path == mine or (mine.endswith('/') and path.startswith(mine)) for mine in rules['files'])
            and not path.endswith(NEVER)
            and not any(path.startswith(other) for other in rules.get('not', []))
            and not any(part in path for part in rules.get('parts', []))
            and not path.endswith(tuple(rules.get('endings', []))))


def changed(files):
    """For each app, the files of `files` that are a change to it."""
    return {app: [path for path in files if counts(path, app)] for app in APPS}


def named(words):
    """The apps a manual run names. Raises ValueError for a name that is no app, and for none."""
    names = words.replace(',', ' ').split()
    unknown = [name for name in names if name not in APPS]
    if unknown:
        raise ValueError(f"apps: no app is named {', '.join(unknown)}. The apps: {', '.join(APPS)}")
    if not names:
        raise ValueError(f"apps: name the apps to build. The apps: {', '.join(APPS)}")
    return [app for app in APPS if app in names]


def git(*args):
    return subprocess.run(['git', *args], check=True, capture_output=True, text=True).stdout


def decide(tag, commit):
    """Why each app builds (a non-empty string) or doesn't (''), and the release measured from."""
    tags = [other for other in git('tag', '--list', 'v*').split() if other != tag]
    base = before(tag, tags, lambda other: subprocess.run(['git', 'merge-base', '--is-ancestor', f'refs/tags/{other}^{{commit}}',
                                                           commit], capture_output=True).returncode == 0)
    if not base:
        return {app: 'there is no release before this one to compare with' for app in APPS}, None
    files = [path for path in git('diff', '--name-only', '--no-renames', '-z', f'refs/tags/{base}^{{commit}}', commit).split('\0')
             if path]
    return {app: (f"{mine[0]}{f' and {len(mine) - 1} more' if len(mine) > 1 else ''}" if mine else '')
            for app, mine in changed(files).items()}, base


def main():
    if len(sys.argv) not in (2, 3) or not order(sys.argv[1]):
        sys.exit('usage: apps.py vMAJOR.MINOR.PATCH[-alpha.N|-beta.N|-rc.N] [commit]')
    tag, commit = sys.argv[1], sys.argv[2] if len(sys.argv) == 3 else 'HEAD'
    event = os.environ.get('EVENT', '')
    if event == 'workflow_dispatch':
        try:
            names = named(os.environ.get('APPS', ''))
        except ValueError as problem:
            sys.exit(str(problem))
        why, base = {app: 'named in the manual run' if app in names else '' for app in APPS}, None
        lines = [f'{tag}, started by hand: the apps it names and nothing else.']
    else:
        try:
            why, base = decide(tag, commit)
        except Exception as problem:  # noqa: BLE001
            # Whatever went wrong, git's or this script's: better every app
            # than a release that stops, or that leaves one out unsaid.
            said = (getattr(problem, 'stderr', '') or str(problem)).strip().splitlines()[-1:]
            why, base = {app: f"what changed could not be read ({said[0] if said else type(problem).__name__})" for app in APPS}, None
        lines = [f'{tag}, measured from {base}, the {"release" if is_release(base) else "tag"} before it.' if base else
                 f'{tag}: nothing to measure from.']
    width = max(map(len, APPS))
    for app, reason in why.items():
        lines.append(f"{app.ljust(width)}  builds: {reason}" if reason else
                     f"{app.ljust(width)}  not built: the run does not name it" if event == 'workflow_dispatch' else
                     f"{app.ljust(width)}  not built: nothing of {APPS[app]['name']} changed since {base}")
    left = [app for app, reason in why.items() if not reason]
    if left and event != 'workflow_dispatch':
        lines.append(f"To build one of those after all: gh workflow run release.yml --ref {tag} -f apps={left[0]}")
    print('\n'.join(lines))
    if os.environ.get('GITHUB_OUTPUT'):
        with open(os.environ['GITHUB_OUTPUT'], 'a') as output:
            for app, reason in why.items():
                output.write(f"{app}={'true' if reason else 'false'}\n")
    if os.environ.get('GITHUB_STEP_SUMMARY'):
        with open(os.environ['GITHUB_STEP_SUMMARY'], 'a') as summary:
            summary.write('### The apps this run builds\n\n```\n' + '\n'.join(lines) + '\n```\n')


if __name__ == '__main__':
    main()
