// The remote's keys that Vega gives to the shell and not to the page: the
// number keys, channel up and down and the rest of what bigger Fire TV
// remotes have. Each is handed on under the name the TV app knows it by
// (KEYS in web/tv/app/keys.ts).
//
// The shell also hears the arrows, OK, Back, Play/Pause, Rewind and Fast
// forward, which the page hears by itself. They are left out, or the page
// would act on each twice.

const KEYS = new Map<string, string>([
  ...Array.from({length: 10}, (_, n): [string, string] => [`num_${n}`, String(n)]),
  ['minus', '-'],
  ['channel_up', 'ChannelUp'],
  ['channel_down', 'ChannelDown'],
  ['info', 'Info'],
  ['nextsong', 'MediaTrackNext'],
  ['previoussong', 'MediaTrackPrevious'],
]);

/** A key on the remote, as React Native for Vega tells the shell: 0 going down, again and again while held, and 1 coming up. */
export type RemoteEvent = {eventType?: string; eventKeyAction?: number};

/** A key press to hand on to the page. */
export type HandedKey = {key: string; down: boolean; repeat: boolean};

/** Turns what the shell hears into the presses the page should get, telling a held key's repeats from new presses. */
export class KeyHandOn {
  private held?: string;

  take({eventType, eventKeyAction}: RemoteEvent): HandedKey | undefined {
    const key = KEYS.get(eventType ?? '');
    if (!key) return undefined;
    if (eventKeyAction === 1) {
      this.held = undefined;
      return {key, down: false, repeat: false};
    }
    const repeat = this.held === key;
    this.held = key;
    return {key, down: true, repeat};
  }
}
