// The Samsung TV's own Caption setting (in its Accessibility settings), read
// through Samsung's TvInfo API: getMenuValue(CAPTION_ONOFF_KEY) answers 1
// (CAPTION_ON) or 0 (CAPTION_OFF), and addCaptionChangeListener calls back
// with the key when it changes, so the value is read again then. The app
// only reads it: TvInfo's setMenuValue, showCaption and
// registerInAppCaptionControl are never called.

type TvInfo = {
  TvInfoMenuKey?: { CAPTION_ONOFF_KEY?: number }
  TvInfoMenuValue?: { CAPTION_ON?: number; CAPTION_OFF?: number }
  getMenuValue(key: number): unknown
  addCaptionChangeListener?(key: number, listener: (key: number) => void): number
}

export type CaptionsWindow = { webapis?: { tvinfo?: TvInfo } }

/** The key and values Samsung's page gives, for a TV whose object doesn't carry them. */
const CAPTION_ONOFF_KEY = 0
const CAPTION_OFF = 0
const CAPTION_ON = 1

export class TvCaptions {
  private value?: boolean
  private started = false

  /** The window is read when it starts, so making one in a module touches nothing. */
  constructor(private w?: CaptionsWindow) {}

  /** Reads the setting and listens for its changes, once. A TV that refuses either keeps what it could read. */
  start() {
    if (this.started) return
    this.started = true
    const info = (this.w ?? window as unknown as CaptionsWindow).webapis?.tvinfo
    if (!info) return
    const key = info.TvInfoMenuKey?.CAPTION_ONOFF_KEY ?? CAPTION_ONOFF_KEY
    const on = info.TvInfoMenuValue?.CAPTION_ON ?? CAPTION_ON
    const off = info.TvInfoMenuValue?.CAPTION_OFF ?? CAPTION_OFF
    const read = () => {
      try {
        const v = info.getMenuValue(key)
        this.value = v === on ? true : v === off ? false : undefined
      } catch { this.value = undefined }
    }
    read()
    try { info.addCaptionChangeListener?.(key, read) } catch { /* Read once, then: a change shows at the next start. */ }
  }

  /** On or off as the TV says; undefined before start, in the preview, or where the TV can't say. */
  get on(): boolean | undefined { return this.value }
}
