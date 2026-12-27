import { describe, expect, it } from 'vitest'

// What a page loads with it: the modules it imports, and theirs, without a
// dynamic import() between. The build puts all of them in the page's chunk,
// or the first bundle, so a static import of a module kept out of one
// brings it back. The source is read as text, as the build would see it.
const sources = import.meta.glob<string>(['/src/**/*.ts', '/src/**/*.tsx', '!/src/**/*.test.ts', '!/src/**/*.test.tsx'], { query: '?raw', import: 'default', eager: true })

// `import … from`, `export … from` and `import '…'`, but not `import type` or `export type`, which leave nothing behind.
const FROM = /^[ \t]*(?:import|export)[ \t]+(?!type[\s{])(?:[\w$*][\w$\s,*]*)?(?:\{[^}]*\})?\s*from\s*['"]([^'"]+)['"]/gm
const BARE = /^[ \t]*import[ \t]*['"]([^'"]+)['"]/gm

function resolve(from: string, spec: string): string | null {
  if (!spec.startsWith('.')) return null
  const parts = from.split('/').slice(0, -1)
  for (const p of spec.split('/')) {
    if (p === '..') parts.pop()
    else if (p !== '.') parts.push(p)
  }
  const base = parts.join('/')
  return [base, `${base}.ts`, `${base}.tsx`, `${base}/index.ts`, `${base}/index.tsx`].find((f) => f in sources) ?? null
}

/** Every module of the project that loads with `entry`. */
function loadsWith(entry: string): Set<string> {
  const seen = new Set<string>()
  const next = [entry]
  while (next.length) {
    const file = next.pop()!
    if (seen.has(file)) continue
    seen.add(file)
    const text = sources[file] ?? ''
    for (const re of [FROM, BARE]) {
      for (const m of text.matchAll(re)) {
        const to = resolve(file, m[1])
        if (to) next.push(to)
      }
    }
  }
  return seen
}

describe('what loads with what', () => {
  it('reads every import of a page, and none that is a type alone or loaded later', () => {
    const first = loadsWith('/src/main.tsx')
    // The sign-in card is in the first bundle; the passkeys' ceremony and the look-alike table are loaded when needed.
    expect(first.has('/src/pages/Login.tsx')).toBe(true)
    expect(first.has('/src/lib/approvalWords.ts')).toBe(true)
    expect(first.has('/src/lib/passkeyCeremony.ts')).toBe(false)
  })

  it('keeps the workers’ words and rules out of the first bundle: the sign-in card has its own', () => {
    expect(loadsWith('/src/main.tsx').has('/src/lib/workers.ts')).toBe(false)
  })

  it('keeps the server’s log out of the first bundle and the other Activity pages, but for its address', () => {
    const log = ['/src/pages/activity/Log.tsx', '/src/lib/logWords.ts', '/src/lib/logTail.ts', '/src/api/serverLog.ts']
    const pages = Object.keys(sources).filter((f) => f.startsWith('/src/pages/activity/') && !f.includes('/log/') && !log.includes(f))
    expect(pages).toContain('/src/pages/activity/History.tsx')
    for (const page of ['/src/main.tsx', ...pages]) expect(log.filter((f) => loadsWith(page).has(f)), page).toEqual([])
    expect([...loadsWith(log[0])]).toEqual(expect.arrayContaining(log))
  })

  it('keeps QR codes and the page of the link people are sent out of the first bundle', () => {
    const first = loadsWith('/src/main.tsx')
    expect(first.has('/src/lib/connectLink.ts')).toBe(true)
    for (const later of ['/src/lib/qr.ts', '/src/pages/Connect.tsx', '/src/pages/settings/users/ShareSignIn.tsx']) {
      expect(later in sources, later).toBe(true)
      expect(first.has(later), later).toBe(false)
    }
  })

  it('keeps the look-alike table out of the Transcoding page: it loads once a machine is listed asking', () => {
    const transcoding = loadsWith('/src/pages/settings/Transcoding.tsx')
    expect(transcoding.has('/src/pages/settings/transcoding/Workers.tsx')).toBe(true)
    expect(transcoding.has('/src/lib/lookAlike.ts')).toBe(false)
    expect(transcoding.has('/src/lib/confusables.ts')).toBe(false)
  })

  it('keeps Activity’s rows and words out of pages that only show a little of it', () => {
    const activity = (entry: string) => [...loadsWith(entry)].filter((f) => f.startsWith('/src/components/activity/') || f.startsWith('/src/pages/activity/') || f === '/src/lib/viewings.ts')
    // Live TV shows who has the tuners only once every one is busy, and a worker's page names what it converts.
    for (const page of ['/src/pages/LiveTVLayout.tsx', '/src/pages/settings/transcoding/Worker.tsx', '/src/pages/settings/Users.tsx']) {
      expect(page in sources, page).toBe(true)
      expect(activity(page), page).toEqual([])
    }
  })

  it('keeps the rows of history out of the pages that have none', () => {
    for (const page of ['People', 'Downloads', 'Stats', 'Title', 'ActivityLayout']) {
      const file = `/src/pages/activity/${page}.tsx`
      expect(file in sources, page).toBe(true)
      expect([...loadsWith(file)].filter((f) => /\/(ViewingRow\.tsx|viewings\.ts|oneViewing\.ts)$/.test(f)), page).toEqual([])
    }
  })

  it('keeps the workers’ rules out of Now playing, which only says how each one stands', () => {
    const page = loadsWith('/src/pages/activity/NowPlaying.tsx')
    expect(page.has('/src/lib/workerWords.ts')).toBe(true)
    expect(page.has('/src/lib/workers.ts')).toBe(false)
  })

  it('gives the router only what reads Activity’s addresses', () => {
    const shared = loadsWith('/src/pages/activity/shared.ts')
    expect([...shared].filter((f) => f.endsWith('.tsx'))).toEqual([])
  })
})
