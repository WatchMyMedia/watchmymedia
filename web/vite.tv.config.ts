import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

// The TV app, built once for each make of TV: `--mode samsung`, `--mode lg`
// or `--mode vega`. Each build resolves tv/platform/current.ts to that make's
// folder, takes its package files from that folder's public/, and writes its
// own dist folder.
type Make = { outDir: string; target: string; icons: Record<string, string>; html?: (html: string) => string; scriptKb: number }

const MAKES: Record<string, Make> = {
  // Samsung's signing steps and CI's artifact read dist-tizen/. Chromium 85 is
  // the engine of 2022 Samsung TVs (Tizen 6.5), which never get a newer one.
  samsung: { outDir: '../dist-tizen', target: 'chrome85', icons: { 'icon.png': '../brand/export/android/play-store-icon-512.png' }, scriptKb: 900 },
  // appinfo.json names an 80 px icon and a 130 px largeIcon. LG plays through
  // the page's video element: AVPlay's <object> plane is Samsung's alone.
  lg: {
    outDir: '../dist-webos',
    // webOS 24's engine.
    target: 'chrome108',
    icons: { 'icon.png': '../brand/export/webos/icon-80.png', 'largeIcon.png': '../brand/export/webos/icon-130.png' },
    html: (html) => html.replace(/\s*<object id="av-player"[^>]*><\/object>/, ''),
    // hls.js, with alternate audio, adds about 570 kB.
    scriptKb: 1600,
  },
  // Fire TV's Vega OS: the page of the WebView in the shell (vega/ at the
  // repository root), which has the app's icon and store identity. Its engine
  // is newer than the floor (deploy/vega/bundle.py says why it is 130).
  vega: {
    outDir: '../dist-vega',
    target: 'chrome130',
    icons: {},
    html: (html) => html.replace(/\s*<object id="av-player"[^>]*><\/object>/, ''),
    scriptKb: 1600,
  },
}

const here = (path: string) => fileURLToPath(new URL(path, import.meta.url))

/** Resolves the shared code's `platform/current` import to this make's platform. */
function tvPlatform(name: string): Plugin {
  const current = here('./tv/platform/current.ts')
  const chosen = here(`./tv/platform/${name}/index.ts`)
  return {
    name: 'tv-platform',
    enforce: 'pre',
    async resolveId(source, importer, options) {
      if (!source.endsWith('platform/current')) return null
      const resolved = await this.resolve(source, importer, { ...options, skipSelf: true })
      return resolved?.id === current ? chosen : null
    },
  }
}

export default defineConfig(({ mode }) => {
  const make = MAKES[mode]
  if (!make) throw new Error(`Build the TV app with --mode and one of: ${Object.keys(MAKES).join(', ')}.`)
  return {
    root: 'tv',
    base: './',
    publicDir: `platform/${mode}/public`,
    plugins: [react(), tvPlatform(mode), {
      name: 'tv-icons',
      generateBundle() {
        for (const [fileName, source] of Object.entries(make.icons)) this.emitFile({ type: 'asset', fileName, source: readFileSync(source) })
      },
    }, {
      name: 'tv-html',
      transformIndexHtml: (html) => make.html?.(html) ?? html,
    }, {
      // The packaged app loads from file://, where module scripts and crossorigin
      // requests can be refused. Ship one classic, deferred script instead.
      name: 'classic-script',
      apply: 'build',
      transformIndexHtml: { order: 'post', handler: (html) => html.replace(/<script type="module"/g, '<script defer').replace(/ crossorigin(?=[\s>])/g, '') },
    }],
    build: {
      outDir: make.outDir, emptyOutDir: true, target: make.target, cssTarget: make.target, sourcemap: false,
      // One deliberate script (Samsung's about 900 kB, 280 kB gzipped, read from the
      // TV's own storage): warn only if it grows well past that. Launch time is measured on the TV.
      chunkSizeWarningLimit: make.scriptKb,
      modulePreload: false, cssCodeSplit: false, rolldownOptions: { output: { format: 'iife', codeSplitting: false } },
    },
    server: {
      host: '127.0.0.1', port: 5186, strictPort: true,
      // Local fixture preview only. This does not prove packaged TV networking.
      proxy: { '/api': { target: 'http://127.0.0.1:27686', changeOrigin: false } },
      fs: { allow: ['..'] },
    },
  }
})
