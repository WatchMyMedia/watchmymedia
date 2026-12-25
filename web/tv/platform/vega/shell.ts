// What the page and the shell around it say to each other. The shell
// (`vega/` at the repository root) is a small Vega app whose one screen is
// a WebView holding this page, and it does only what a page can't:
//
//  - It says what the TV is, in `window.wmmShell`, put there before the
//    page's first script runs (`ShellFacts`).
//  - It hands on the remote keys only it hears, as ordinary key presses on
//    the document (keys.ts), so nothing here listens for them.
//  - It closes the app when the page asks (`leaveApp`).
//
// In a desktop browser there is no shell: the facts are unknown and the
// app can't be left. `vega/src/bridge.ts` is the shell's side; the two
// change together.

/** What the shell says of the TV. */
export type ShellFacts = {
  /** The Fire TV's model, as Amazon numbers them: "AFTCA002". */
  model?: string
  /** Vega OS's version: "2.0". */
  os?: string
  /** Whether the display takes HDR. */
  hdr: boolean
  /**
   * False where Vega lists no HEVC decoder although it lists others. The
   * WebView can say it plays HEVC on such a TV, and then loads forever.
   */
  hevc: boolean
}

export type ShellWindow = {
  wmmShell?: unknown
  ReactNativeWebView?: { postMessage(message: string): void }
}

const text = (v: unknown): v is string => typeof v === 'string' && v.length > 0

/** What the shell put on the page, or undefined with no shell around it. */
export function shellFacts(w: ShellWindow = window as unknown as ShellWindow): ShellFacts | undefined {
  const told = w.wmmShell
  if (!told || typeof told !== 'object') return undefined
  const f = told as Record<string, unknown>
  return {
    ...(text(f.model) ? { model: f.model } : {}),
    ...(text(f.os) ? { os: f.os } : {}),
    hdr: f.hdr === true,
    hevc: f.hevc !== false,
  }
}

/** Asks the shell to close the app. False with no shell to ask. */
export function leaveApp(w: ShellWindow = window as unknown as ShellWindow): boolean {
  if (!w.ReactNativeWebView) return false
  w.ReactNativeWebView.postMessage(JSON.stringify({ type: 'exit' }))
  return true
}
