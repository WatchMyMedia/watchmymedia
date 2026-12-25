import type { Action } from '../app/keys'
import type { IconName } from '../../src/lib/icons'
import type { DeviceProfiles, Player } from '../player'
import type { KeptStorage } from './storage'

/**
 * What one make of TV gives the app, as one object. Shared code reads it
 * from `./current` and never names a make: a difference between TVs goes
 * here, not into an `if` in a screen. Each build resolves `./current` to its
 * own make's folder (`vite.tv.config.ts`), so a bundle carries no other
 * make's code.
 */
export type TvPlatform = {
  /** What sign-in and plays report as this TV's platform. */
  id: 'tizen' | 'webos' | 'vega'
  words: TvWords
  /**
   * The picture printed on the remote's key that goes back, as hints draw
   * it: Samsung's Return and LG's Back both print the turned-back arrow.
   */
  backKey: IconName
  /**
   * The names this app keeps in the TV's storage. Samsung's never change:
   * they hold every Samsung TV's servers and sign-ins.
   */
  storage: StorageNames
  /**
   * Where the servers, their sign-ins and this TV's identity are kept,
   * asked for once `start` is done. The page's own storage on Samsung's and
   * LG's TVs; somewhere else on a TV whose page storage reaches its disk
   * too late to survive the plug being pulled. Undefined where storage is
   * refused: they are then kept for this run only.
   */
  kept(): KeptStorage | undefined
  /** What the app needs of a server on this make of TV. */
  server: ServerNeeds
  /**
   * Whether a server takes a name and password from this TV's app. Where
   * it doesn't, signing in is by a code only, and neither the form nor the
   * way to it is shown.
   */
  passwords: boolean
  /** The remote's key codes, beside the browser's own key names. */
  keyCodes: Readonly<Record<number, Action>>
  /**
   * Key codes that end typing in a field, as Enter and Escape do: the TV keyboard's Done and Cancel, and the remote's back key.
   * `focusOnPress`: whether a field starts typing as OK goes down rather than once it is let go, for a TV whose
   * keyboard opens only for an OK let go inside a field, not for a field the app focuses.
   */
  typing: { done: readonly number[]; cancel: readonly number[]; focusOnPress: boolean }
  /**
   * The shortest time between two repeats of a held key that the app acts
   * on, in ms; 0 takes every one. A TV that repeats much faster than the
   * remote was tuned for would race through rows and seeks.
   */
  repeatMs: number
  /** Whether the remote sends number keys to apps. Without them, Go to channel is a button and its pad. */
  numberKeys: boolean
  /** Whether the remote points (LG's Magic Remote): pointing focuses, a click presses, the wheel moves. */
  pointer: boolean
  /** Loads the TV's own APIs and asks for the remote's keys. Resolves in the preview too, and never rejects. */
  start(): Promise<void>
  /** Leaves the app. False where there is nowhere to go, as in the preview. */
  exit(): boolean
  /**
   * Back with nothing left to go back to, on Home or the first start
   * screen: true when the TV took it (LG hands it to webOS, which asks and
   * leaves), false for the app to ask "Leave WatchMyMedia?" itself, as
   * Samsung's certification asks.
   */
  backAtHome(): boolean
  /** Keeps the TV's screensaver away while something plays; call the returned function when it stops. */
  holdScreenSaver(): () => void
  /** Applies the screensaver state again, as the app comes and goes. */
  refreshScreenSaver(): void
  /** The TV's model, for the signed-in devices list; undefined in the preview. */
  model(): string | undefined
  /** The TV in Settings › About: "Samsung QN65QN90D · Tizen 8.0". */
  describe(): string
  /** Whether the TV shows HDR10, so the profile may claim it. */
  takesHdr10(): boolean
  /** The TV's own player, made once; undefined where there is none (the preview). */
  createPlayer(): Player | undefined
  /** What this TV plays, for the server's playback requests. */
  profiles: DeviceProfiles
  /**
   * Whether the TV's own captions are switched on, as the TV says: read
   * when the app starts and kept current as they change. Undefined where
   * the TV can't say (the preview, a TV that refuses or lacks the call).
   * The app only reads it, never writes it.
   */
  captionsOn(): boolean | undefined
  /**
   * The TV's own caption size against the app's Normal, kept current: 1
   * where the TV doesn't say (Samsung's TvInfo gives only on and off, the
   * preview). The app's Normal subtitles are drawn at this size and its
   * other sizes scale from it; the person's own size still picks the step.
   */
  captionScale(): number
  /** Calls `listener` when captionScale changes; returns the call that stops it. */
  onCaptionScaleChange(listener: () => void): () => void
  /** Whether Normal follows the TV's caption size, so Settings says so beside it (LG's). */
  followsCaptionSize: boolean
  /**
   * Answers the TV's voice commands (Samsung's Bixby) through `commands`,
   * from now on. A no-op on a TV without them and in the preview.
   */
  listenForVoice(commands: VoiceCommands): void
}

/** What the app is showing, as a TV's voice assistant asks before each command. */
export type VoiceState = 'home' | 'list' | 'player' | 'search' | 'settings' | 'unknown'

/** A card on screen that can be chosen by voice: its title, its place (column and row among the cards shown, from 0) and whether it has focus. */
export type VoiceCard = { title: string; x: number; y: number; focused: boolean }

/**
 * The app's answers to voice commands. Each returns whether the app took
 * it: false leaves the TV to do its own (Samsung's sends the remote's key).
 * Seconds are the assistant's own unit.
 */
export type VoiceCommands = {
  state(): VoiceState
  play(): boolean
  pause(): boolean
  fastForward(): boolean
  rewind(): boolean
  /** Forward by `seconds`, or back when negative. */
  skip(seconds: number): boolean
  /** To `seconds` from the start. */
  seekTo(seconds: number): boolean
  restart(): boolean
  next(): boolean
  previous(): boolean
  subtitles(on: boolean): boolean
  /** The cards on screen, for the assistant to match a spoken title against. */
  cards(): VoiceCard[]
  /** A card by place in the row or grid that has focus: 1 the first, -1 the last, 0 the focused one. */
  select(position: number): boolean
  /** A card on screen by its title. */
  selectTitle(title: string): boolean
}

export type TvWords = {
  /** The TV as sign-in names it and people say it: "Samsung TV". */
  tv: string
  /** With its article, after "on": "a Samsung TV". */
  aTv: string
  /** The product, in the signed-in devices list and About: "WatchMyMedia for Samsung TV". */
  product: string
  /** The remote's key that goes back, as a screen reader names its picture: "Return". */
  back: string
  /** The TV's own player, where a desktop browser lacks it: "Samsung player". */
  player: string
  /** How to open the browser preview of this build: "pnpm dev:tizen". */
  preview: string
}

export type ServerNeeds = {
  /** The API level at which a server answers this make's app: pairing and signed-in requests from a packaged page. */
  apiLevel: number
  /** The release that has it, as the screens word it: "1.8". */
  version: string
  /**
   * Whether an older server turns this app away without an answer it can
   * read, so that it looks like an address where nothing is. The app then
   * asks whether anything is there at all before it says which it was.
   */
  refusesUnread: boolean
}

export type StorageNames = {
  servers: string
  device: string
  copies: string
  recentSearches: string
  remindersSeen: string
  /** Live TV's Last channel, for each server and account. */
  lastChannels: string
}
