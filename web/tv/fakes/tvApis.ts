// The browser preview's stand-in for the Samsung TV's own voice API and
// Caption setting (`?tvapis`, with or without `?fakes`). Development only:
// main.tsx imports it behind import.meta.env.DEV, before the platform
// starts, so the TV build leaves it out. It records the callbacks the app
// sets, and `window.__wmmTv` calls them as Bixby would, or turns the
// TV's captions on and off (off to begin with):
//   __wmmTv.voice('onupdatestate')            what the app says it shows
//   __wmmTv.voice('onskipforward', 30)        a command, and its answer
//   __wmmTv.voice('onrequestcontentcontext')  the cards on screen, as JSON
//   __wmmTv.captions(true)                    the TV's Caption on, for the next play

type Callbacks = Record<string, (...args: unknown[]) => unknown>

type TvWindow = {
  webapis?: Record<string, unknown>
  __wmmTv?: { voice(name: string, ...args: unknown[]): unknown; captions(on: boolean): void }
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
  w.__wmmTv = {
    voice: (name, ...args) => callbacks?.[name]?.(...args),
    captions: (on) => { caption = on ? 1 : 0; captionListeners.forEach((l) => l(0)) },
  }
}
