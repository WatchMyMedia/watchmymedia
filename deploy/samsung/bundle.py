#!/usr/bin/env python3
"""Check that the built Samsung TV app loads on the TV.

The app is a packaged Tizen web app: one classic script and one stylesheet,
loaded from file:// by the TV's web engine. The oldest it is for is the
Chromium 85 of 2022 TVs (Tizen 6.5), which never get a newer one.
pnpm build:tizen lowers our syntax to Chrome 85, but nothing adds what the
browser lacks beyond the few methods web/tv/fills.ts adds, so a method or a
CSS feature newer than that, in our code or a library's, fails only on the
TV. This reads the build (pnpm check:tizen in web/, and CI's samsung job) and
fails when:

  - a file the package needs is missing: index.html, config.xml, icon.png,
    one script and one stylesheet;
  - index.html loads a module script or asks for crossorigin, either of
    which file:// can refuse;
  - the script uses import.meta, which a classic script can't hold, or a
    method newer than the floor (SCRIPT);
  - the stylesheet uses a property, selector, rule, unit or colour function
    newer than the floor (STYLE), or nests a rule in another (Chrome 112).

deploy/lg/bundle.py runs the same checks at LG's floor, the Chromium 108 of
webOS 24.

It reads text, not a parse: a library that checks for a method before it
calls it fails here too, and is for a person to look at.

    python3 -I deploy/samsung/bundle.py [web/dist-tizen]
"""
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]

# The oldest engine the Samsung app is for: 2022 TVs' Chromium 85.
FLOOR = 85

# What the script may not use, and the Chrome version that added it. Not at():
# web/tv/fills.ts adds it, and the app's own classes have methods of that name.
SCRIPT = [
    (r'\.replaceChildren\(', 86),
    (r'\bIntl\.Segmenter\b', 87),
    (r'\bcrypto\.randomUUID\b', 92),
    (r'\bObject\.hasOwn\b', 93),
    (r'\.findLast(?:Index)?\(', 97),
    (r'\bstructuredClone\(', 98),
    (r'\.throwIfAborted\(', 100),
    (r'\bAbortSignal\.timeout\b', 103),
    (r'\.(?:toSorted|toReversed|toSpliced)\b', 110),
    (r'\.(?:isWellFormed|toWellFormed)\b', 111),
    (r'\bAbortSignal\.any\b', 116),
    (r'\b(?:Object|Map)\.groupBy\b', 117),
    (r'\bPromise\.withResolvers\b', 119),
    (r'\bArray\.fromAsync\b', 121),
    # Set methods: their names are common words, so only calls count.
    (r'\.(?:union|intersection|difference|symmetricDifference|isSubsetOf|isSupersetOf|isDisjointFrom)\(', 122),
]

# What the stylesheet may not use, and the Chrome version that added it. A
# property counts where a declaration starts, after { or ;. The build writes
# inset: 0 as its four sides, but not an inset that holds a var().
# Not lab(): the build writes oklch() as a hex colour and then lab(), and
# an engine without lab() keeps the hex one.
DECLARATION = r'(?<=[{;])\s*'
STYLE = [
    (r':focus-visible\b', 86),
    (DECLARATION + r'inset(?:-(?:inline|block)(?:-(?:start|end))?)?(?=\s*:)', 87),
    (r'(?<!:):(?:is|where)\(', 88),
    (DECLARATION + r'aspect-ratio(?=\s*:)', 88),
    (DECLARATION + r'overflow(?:-[xy])?\s*:\s*clip\b', 90),
    (DECLARATION + r'accent-color(?=\s*:)', 93),
    (r'@layer\b', 99),
    (DECLARATION + r'(?:translate|rotate|scale)(?=\s*:)', 104),
    (r'(?<!:):has\(', 105),
    (r'@container\b', 105),
    (r'(?<=\d)[dsl]v(?:h|w|i|b|min|max)\b', 108),
    (r'(?<![\w-])color-mix\(', 111),
    (r'(?<![\w-])(?:oklch|oklab)\(', 111),
    (r'(?<![\w-])light-dark\(', 123),
]

# At-rules whose blocks hold rules. Any other block holds declarations, and
# a block inside one of those is a nested rule.
GROUPS = {'media', 'supports', 'layer', 'container', 'scope', 'starting-style', 'document', 'keyframes',
          '-webkit-keyframes'}


def page_problems(html):
    found = []
    if re.search(r'<script\b[^>]*\stype\s*=\s*["\']?module\b', html, re.I):
        found.append('loads a module script: build it as one classic deferred script')
    if re.search(r'<[^>]*\scrossorigin(?=[\s=/>])', html, re.I):
        found.append('asks for crossorigin, which file:// can refuse')
    return found


def script_problems(script, floor=FLOOR):
    found = [f'uses {match.group()}, from Chrome {version}'
             for pattern, version in SCRIPT if version > floor for match in re.finditer(pattern, script)]
    if re.search(r'\bimport\.meta\b', script):
        found.append('uses import.meta, which a classic script cannot hold')
    return sorted(set(found))


def without_comments_and_strings(css):
    return re.sub(r'/\*.*?\*/|"(?:\\.|[^"\\])*"|\'(?:\\.|[^\'\\])*\'',
                  lambda match: '' if match.group().startswith('/*') else '""', css, flags=re.S)


def nested_rules(css):
    """The preludes of rules written inside another rule."""
    found, blocks, start = [], [], 0
    for at, char in enumerate(css):
        if char == '{':
            prelude = css[start:at].strip()
            name = re.match(r'@([\w-]+)', prelude)
            if blocks and blocks[-1] == 'rule':
                found.append(prelude)
            blocks.append('group' if name and name.group(1).lower() in GROUPS
                          else 'rule' if not name and (not blocks or blocks[-1] == 'group') else 'other')
        elif char == '}' and blocks:
            blocks.pop()
        if char in '{};':
            start = at + 1
    return found


def style_problems(style, floor=FLOOR):
    css = without_comments_and_strings(style)
    found = [f'uses {match.group().strip()}, from Chrome {version}'
             for pattern, version in STYLE if version > floor for match in re.finditer(pattern, css, re.I)]
    found += [f'nests {prelude}{{ in another rule, from Chrome 112' for prelude in nested_rules(css)]
    return sorted(set(found))


def problems(app, package=('config.xml', 'icon.png'), floor=FLOOR):
    """What keeps the app in this folder from loading on the TV; `package` is the make's own files and `floor` its oldest Chrome (LG's are in deploy/lg/bundle.py)."""
    found = [f'{name} is missing' for name in ('index.html', *package) if not (app / name).is_file()]
    scripts, styles = sorted(app.rglob('*.js')), sorted(app.rglob('*.css'))
    for kind, files in (('script', scripts), ('stylesheet', styles)):
        if len(files) != 1:
            names = ', '.join(str(path.relative_to(app)) for path in files)
            found.append(f'should hold one {kind} and holds {len(files)}' + (f': {names}' if files else ''))
    if (app / 'index.html').is_file():
        found += [f'index.html {problem}' for problem in page_problems((app / 'index.html').read_text(encoding='utf-8'))]
    for files, check in ((scripts, script_problems), (styles, style_problems)):
        for path in files:
            found += [f'{path.relative_to(app)} {problem}' for problem in check(path.read_text(encoding='utf-8'), floor)]
    return found


def main(argv):
    app = pathlib.Path(argv[1]) if len(argv) > 1 else ROOT / 'web/dist-tizen'
    if not app.is_dir():
        sys.exit(f'{app} is not there: run pnpm build:tizen in web/ first.')
    found = problems(app)
    for problem in found:
        print(f'{app}: {problem}', file=sys.stderr)
    if found:
        sys.exit(f'{len(found)} problem{"s" if len(found) > 1 else ""}: the oldest TVs it is for run Chromium {FLOOR} from file://.')
    files = sorted(str(path.relative_to(app)) for path in app.rglob('*') if path.is_file())
    print(f'{app} loads in Chromium {FLOOR} from file://: {", ".join(files)}')


if __name__ == '__main__':
    main(sys.argv)
