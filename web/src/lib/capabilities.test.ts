import { afterEach, describe, expect, it, vi } from 'vitest'
import { detectNativeProfile, detectProfile } from './capabilities'

// A browser as detectProfile sees it: whether the screen is HDR, the codecs
// Media Source Extensions and <video> take, and what MediaCapabilities says
// of a transfer function.
function browser(o: { hdrScreen: boolean; takes: (type: string, width?: number) => boolean; transfers?: string[] }) {
  vi.stubGlobal('window', { matchMedia: (q: string) => ({ matches: o.hdrScreen && q.includes('dynamic-range: high') }) })
  vi.stubGlobal('document', { createElement: () => ({ canPlayType: (type: string) => (o.takes(type) ? 'probably' : '') }) })
  vi.stubGlobal('MediaSource', { isTypeSupported: o.takes })
  vi.stubGlobal('navigator', {
    mediaCapabilities: {
      decodingInfo: async (c: { video: { contentType: string; width: number; transferFunction?: string } }) => ({
        supported: o.takes(c.video.contentType, c.video.width) && (!c.video.transferFunction || (o.transfers ?? ['pq', 'hlg']).includes(c.video.transferFunction)),
      }),
    },
  })
}

const chrome = (type: string) => !/dvh1|ac-3|ec-3/.test(type)
const safari = (type: string) => !/webm|opus|vorbis/.test(type)

describe('detectProfile HDR', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('offers 10-bit HEVC on an SDR screen and says it shows no HDR', async () => {
    browser({ hdrScreen: false, takes: chrome })
    const p = await detectProfile()
    expect(p.videoCodecs).toContain('hevc10')
    expect(p.hdr).toBe(false)
    expect(p.hdrTypes).toEqual([])
  })

  it('lists HDR10 and HLG on an HDR screen, without Dolby Vision the browser does not decode', async () => {
    browser({ hdrScreen: true, takes: chrome })
    const p = await detectProfile()
    expect(p.hdrTypes).toEqual(['hdr10', 'hlg'])
    expect(p.videoCodecs?.some((c) => c.startsWith('dovi'))).toBe(false)
  })

  it('adds the Dolby Vision keys where the browser decodes them on an HDR screen', async () => {
    browser({ hdrScreen: true, takes: safari })
    const p = await detectProfile()
    expect(p.hdrTypes).toEqual(['hdr10', 'hlg', 'dovi'])
    expect(p.videoCodecs).toEqual(expect.arrayContaining(['hevc10', 'dovi5', 'dovi8']))
  })

  it('sends no Dolby Vision to an SDR screen, however it decodes', async () => {
    browser({ hdrScreen: false, takes: safari })
    const p = await detectProfile()
    expect(p.hdrTypes).toEqual([])
    expect(p.videoCodecs?.some((c) => c.startsWith('dovi'))).toBe(false)
  })

  it('leaves out a transfer function the browser cannot show on an HDR screen', async () => {
    browser({ hdrScreen: true, takes: chrome, transfers: [] })
    expect((await detectProfile()).hdrTypes).toEqual([])
    browser({ hdrScreen: true, takes: chrome, transfers: ['pq'] })
    expect((await detectProfile()).hdrTypes).toEqual(['hdr10'])
  })
})

describe('detectProfile 10-bit H.264', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('lists h264high10 where the browser decodes High 10, as Chrome does in software', async () => {
    browser({ hdrScreen: false, takes: chrome })
    const p = await detectProfile()
    expect(p.videoCodecs).toEqual(expect.arrayContaining(['h264', 'h264high10']))
    expect(p.maxHeight).toBe(2160)
  })

  it('leaves it out where the browser says no, so the server converts it', async () => {
    browser({ hdrScreen: false, takes: (type) => chrome(type) && !type.includes('avc1.6E') })
    const p = await detectProfile()
    expect(p.videoCodecs).toContain('h264')
    expect(p.videoCodecs).not.toContain('h264high10')
  })

  it('asks at the size the other codecs set, and never lowers it', async () => {
    const hdOnly = (type: string, width?: number) => chrome(type) && !(type.includes('avc1.6E') && (width ?? 0) > 1920)
    browser({ hdrScreen: false, takes: hdOnly })
    const p = await detectProfile()
    expect(p.maxHeight).toBe(2160)
    expect(p.videoCodecs).not.toContain('h264high10')
    // A browser held to 1080p anyway takes it there.
    browser({ hdrScreen: false, takes: (type, width) => hdOnly(type, width) && (width ?? 0) <= 1920 })
    const hd = await detectProfile()
    expect(hd.maxHeight).toBe(1080)
    expect(hd.videoCodecs).toContain('h264high10')
  })
})

describe('detectProfile high-color video', () => {
  afterEach(() => vi.unstubAllGlobals())
  const keys = ['h264high422', 'h264high444', 'hevcrext', 'vp9high', 'av1high']

  it('lists each key where the browser takes every profile the key covers', async () => {
    browser({ hdrScreen: false, takes: chrome })
    expect((await detectProfile()).videoCodecs).toEqual(expect.arrayContaining(keys))
  })

  it('leaves a key out when one of its profiles is refused, and keeps the plain codec', async () => {
    // 4:2:2 HEVC, VP9 profile 3 and AV1 Professional refused.
    browser({ hdrScreen: false, takes: (type) => chrome(type) && !/hvc1\.4\.10\.L\d+\.9D|vp09\.03|av01\.2|avc1\.7A/.test(type) })
    const p = await detectProfile()
    expect(p.videoCodecs).toEqual(expect.arrayContaining(['h264', 'hevc', 'hevc10', 'vp9', 'av1', 'h264high444']))
    for (const k of ['h264high422', 'hevcrext', 'vp9high', 'av1high']) expect(p.videoCodecs).not.toContain(k)
    expect(p.maxHeight).toBe(2160)
  })

  it('asks Safari’s own player too', () => {
    browser({ hdrScreen: false, takes: (type) => safari(type) && !type.includes('avc1.F4') })
    const p = detectNativeProfile()
    expect(p.videoCodecs).toContain('hevcrext')
    expect(p.videoCodecs).not.toContain('h264high444')
  })
})

describe('detectNativeProfile HDR', () => {
  afterEach(() => vi.unstubAllGlobals())

  it("follows the screen, with Dolby Vision where Safari's own player decodes it", () => {
    browser({ hdrScreen: true, takes: safari })
    const p = detectNativeProfile()
    expect(p.hdrTypes).toEqual(['hdr10', 'hlg', 'dovi'])
    expect(p.videoCodecs).toEqual(expect.arrayContaining(['dovi5', 'dovi8']))
    browser({ hdrScreen: false, takes: safari })
    expect(detectNativeProfile()).toMatchObject({ hdr: false, hdrTypes: [] })
  })
})
