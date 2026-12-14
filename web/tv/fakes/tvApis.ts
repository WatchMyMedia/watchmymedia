// The browser preview's stand-in for the Samsung TV's own voice API
// (`?tvapis`, with or without `?fakes`). Development only: main.tsx imports
// it behind import.meta.env.DEV, before the platform starts, so the TV
// build leaves it out. It records the callbacks the app sets, and
// `window.__wmmTv` calls them as Bixby would:
//   __wmmTv.voice('onupdatestate')            what the app says it shows
//   __wmmTv.voice('onskipforward', 30)        a command, and its answer
//   __wmmTv.voice('onrequestcontentcontext')  the cards on screen, as JSON

type Callbacks = Record<string, (...args: unknown[]) => unknown>

type TvWindow = {
  webapis?: Record<string, unknown>
  __wmmTv?: { voice(name: string, ...args: unknown[]): unknown }
}

export function installTvApis() {
  const w = window as unknown as TvWindow
  let callbacks: Callbacks | undefined
  w.webapis = {
    ...w.webapis,
    voiceinteraction: {
      setCallback(cb: Callbacks) { callbacks = cb },
      listen() {},
      buildVoiceInteractionContentContextItem: (positionX: number, positionY: number, title: string, alias: string[], bFocused: boolean) => ({ positionX, positionY, title, alias, bFocused }),
      buildVoiceInteractionContentContextResponse: (items: unknown[]) => JSON.stringify(items),
    },
  }
  w.__wmmTv = {
    voice: (name, ...args) => callbacks?.[name]?.(...args),
  }
}
