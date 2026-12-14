// The browser preview's stand-in for the TVs' own APIs (`?tvapis`, with or
// without `?fakes`): Samsung's voice API and Caption setting, and LG's
// settings service for its Closed Captions setting and caption size (every
// other Luna call answers that its service doesn't exist, as LG's
// Simulator does). Development only: main.tsx imports it behind
// import.meta.env.DEV, before the platform starts, so the TV builds leave
// it out. It records the callbacks the app sets, and `window.__wmmTv`
// calls them as Bixby would, or changes the TV's settings (captions off
// and size standard to begin with):
//   __wmmTv.voice('onupdatestate')            what the app says it shows
//   __wmmTv.voice('onskipforward', 30)        a command, and its answer
//   __wmmTv.voice('onrequestcontentcontext')  the cards on screen, as JSON
//   __wmmTv.captions(true)                    the TV's captions on, for the next play
//   __wmmTv.captionSize('large')              LG's caption size: small, standard or large

type Callbacks = Record<string, (...args: unknown[]) => unknown>

type TvWindow = {
  webapis?: Record<string, unknown>
  PalmServiceBridge?: new () => LunaBridge
  __wmmTv?: { voice(name: string, ...args: unknown[]): unknown; captions(on: boolean): void; captionSize(size: string): void }
}

type LunaBridge = { onservicecallback?: (message: string) => void; call(uri: string, params: string): void; cancel(): void }

const SETTINGS = 'luna://com.webos.settingsservice/getSystemSettings'

/** LG's settings service for the caption category: each subscription hears its keys again when one changes. */
function lunaStandIn(caption: Record<string, string>) {
  const subscribed = new Set<{ bridge: LunaBridge; keys: string[] }>()
  const answer = (bridge: LunaBridge, keys: string[], subscribe: boolean) => {
    const settings = Object.fromEntries(keys.filter((k) => k in caption).map((k) => [k, caption[k]]))
    const reply = Object.keys(settings).length
      ? { subscribed: subscribe, category: 'caption', method: 'getSystemSettings', settings, returnValue: true }
      : { method: 'getSystemSettings', returnValue: false, errorText: 'There is no matched result from DB' }
    queueMicrotask(() => bridge.onservicecallback?.(JSON.stringify(reply)))
  }
  class Bridge implements LunaBridge {
    onservicecallback?: (message: string) => void
    call(uri: string, params: string) {
      const p = JSON.parse(params) as { category?: string; keys?: string[]; subscribe?: boolean }
      if (uri !== SETTINGS || p.category !== 'caption') {
        const service = uri.replace('luna://', '').split('/')[0]
        queueMicrotask(() => this.onservicecallback?.(JSON.stringify({ returnValue: false, errorCode: -1, errorText: `Service does not exist: ${service}.` })))
        return
      }
      const keys = p.keys ?? Object.keys(caption)
      if (p.subscribe) subscribed.add({ bridge: this, keys })
      answer(this, keys, !!p.subscribe)
    }
    cancel() { for (const s of subscribed) if (s.bridge === this) subscribed.delete(s) }
  }
  const set = (key: string, value: string) => {
    caption[key] = value
    for (const s of subscribed) if (s.keys.includes(key)) answer(s.bridge, s.keys, true)
  }
  return { Bridge, set }
}

export function installTvApis() {
  const w = window as unknown as TvWindow
  let callbacks: Callbacks | undefined
  let caption = 0
  const captionListeners: ((key: number) => void)[] = []
  w.webapis = {
    ...w.webapis,
    voiceinteraction: {
      setCallback(cb: Callbacks) { callbacks = cb },
      listen() {},
      buildVoiceInteractionContentContextItem: (positionX: number, positionY: number, title: string, alias: string[], bFocused: boolean) => ({ positionX, positionY, title, alias, bFocused }),
      buildVoiceInteractionContentContextResponse: (items: unknown[]) => JSON.stringify(items),
    },
    tvinfo: {
      TvInfoMenuKey: { CAPTION_ONOFF_KEY: 0 },
      TvInfoMenuValue: { CAPTION_OFF: 0, CAPTION_ON: 1 },
      getMenuValue: (key: number) => key === 0 ? caption : undefined,
      addCaptionChangeListener: (_key: number, listener: (key: number) => void) => captionListeners.push(listener),
    },
  }
  const luna = lunaStandIn({ captionEnable: 'off', captionSize: 'standard' })
  w.PalmServiceBridge = luna.Bridge
  w.__wmmTv = {
    voice: (name, ...args) => callbacks?.[name]?.(...args),
    captions: (on) => {
      caption = on ? 1 : 0
      captionListeners.forEach((l) => l(0))
      luna.set('captionEnable', on ? 'on' : 'off')
    },
    captionSize: (size) => luna.set('captionSize', size),
  }
}
