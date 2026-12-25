// What the shell and the page in its WebView say to each other: the
// shell's side. The page's is web/tv/platform/vega/shell.ts, and the two
// change together. Nothing here imports React Native, so the TV app's own
// tests (web/tv/platform/vega/) check both sides at once.

/** What the shell tells the page about the TV, before the page's first script runs. */
export type Facts = {
  /** The Fire TV's model: "AFTCA002". */
  model?: string;
  /** Vega OS's version: "2.0". */
  os?: string;
  /** Whether the display takes HDR. */
  hdr: boolean;
  /** False where Vega lists decoders, and none for HEVC. */
  hevc: boolean;
};

/** Puts the facts on the page, as `window.wmmShell`. */
export const factsScript = (facts: Facts) => `window.wmmShell=${JSON.stringify(facts)};true;`;

/** Presses or lets go of a key on the page, as the document would hear one of its own. */
export function keyScript(key: string, down: boolean, repeat: boolean) {
  const event = JSON.stringify({key, repeat, bubbles: true, cancelable: true});
  return `document.dispatchEvent(new KeyboardEvent(${down ? '"keydown"' : '"keyup"'},${event}));true;`;
}

/** Whether a message from the page asks to close the app: the one thing it asks. */
export function asksToLeave(message: unknown): boolean {
  if (typeof message !== 'string') return false;
  try {
    const asked: unknown = JSON.parse(message);
    return typeof asked === 'object' && asked !== null && (asked as {type?: unknown}).type === 'exit';
  } catch {
    return false;
  }
}

/**
 * How every request from the page names itself. A page in a WebView asks
 * with `Origin: null`, as any web page could, so a server answers one only
 * when the User-Agent has the app's own product token, which a web page
 * can't put there (`tvAppAgent` in server/internal/api/api.go).
 *
 * The rest says what the WebView is, as its own User-Agent does, at the
 * oldest engine the page is built for. It is written out here rather than
 * read from the WebView first: the string has to be there when the WebView
 * is made, since one made again with another string loses DevTools.
 */
export const userAgent = (version: string) =>
  `Mozilla/5.0 (Linux; Kepler 2.0; wv) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36 WatchMyMediaTV/${version}`;

/** Vega OS's version from what the system calls itself, "Kepler/2.0 (Linux; AFTCA002)": Kepler is Amazon's earlier name for it. */
export const osVersion = (agent: string | undefined) => /\bKepler\/(\d+(?:\.\d+)*)/.exec(agent ?? '')?.[1];
