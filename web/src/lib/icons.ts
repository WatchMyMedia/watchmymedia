/**
 * The pictures the web app, the Samsung and LG TV app and the Cast receiver
 * draw, one for each idea and named for it, so the same idea looks the same
 * in all three. Each is drawn in a 24-unit box as a 2-unit line with round
 * ends and joins, in the text colour; a part can be filled, drawn without its
 * line, or drawn with a thicker one. The Android apps follow the same
 * drawings, and the Apple apps use Apple's symbols for the same ideas.
 *
 * Cast and AirPlay are drawn here only for the places that can't show
 * Google's or Apple's own button; where those exist, they are used instead.
 *
 * A picture that stands alone (play, close, the settings gear and the like)
 * still needs a name: the button that holds it carries one, and shows it on
 * hover and focus. The others sit beside their word.
 *
 * Nothing here imports React or the browser, so every build can read it.
 */

/** One part of a picture: a path, or the number on the 10-second skips. */
export type IconPart =
  | {
    d: string
    /** Filled with the text colour. */
    fill?: true
    /** Drawn without its line (a filled shape with sharp edges). */
    line?: false
    /** A line thicker or thinner than 2 units. */
    width?: number
  }
  | { text: string; x: number; y: number }

const back10Arc = 'M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8M3 3v5h5'
const fwd10Arc = 'M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8M21 3v5h-5'
const starPath = 'M12 3.5l2.6 5.4 5.9.8-4.3 4.1 1.1 5.9L12 16.9l-5.3 2.8 1.1-5.9-4.3-4.1 5.9-.8z'
const bellPath = 'M6 16.5V11a6 6 0 0 1 12 0v5.5l1.5 2h-15z'
const bookmarkPath = 'M7 4h10a1 1 0 0 1 1 1v15l-6-4-6 4V5a1 1 0 0 1 1-1z'
const turnBack = 'M9 14 4.5 9.5 9 5M4.5 9.5H15a4.5 4.5 0 0 1 0 9h-3'

export const ICONS = {
  // Playing
  play: [{ d: 'M7.5 4.5v15l12-7.5z', fill: true }],
  pause: [{ d: 'M7 5v14M17 5v14', width: 3.4 }],
  back10: [{ d: back10Arc }, { text: '10', x: 12.3, y: 15.3 }],
  fwd10: [{ d: fwd10Arc }, { text: '10', x: 11.7, y: 15.3 }],
  /** Next episode, and Go live. */
  next: [{ d: 'M6 5.5v13l9.5-6.5z', fill: true }, { d: 'M18.5 5v14' }],
  prev: [{ d: 'M18 5.5v13L8.5 12z', fill: true }, { d: 'M5.5 5v14' }],
  /** From the start. */
  restart: [{ d: back10Arc }],
  volume: [{ d: 'M4 9.5v5h3.5l4.5 4v-13l-4.5 4zM15.5 9a4.2 4.2 0 0 1 0 6M18 6.5a8 8 0 0 1 0 11' }],
  mute: [{ d: 'M4 9.5v5h3.5l4.5 4v-13l-4.5 4zM16 9.5l5 5M21 9.5l-5 5' }],
  /** Subtitles, and Audio & subtitles in a player. */
  cc: [{ d: 'M5 5h14a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2zM7 11h4M14 11h3M7 15h2M12 15h5' }],
  audio: [{ d: 'M4 10v4M8 6.5v11M12 3.5v17M16 7.5v9M20 10.5v3' }],
  episodes: [{ d: 'M5 9h14a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1v-9a1 1 0 0 1 1-1zM6.5 6h11M8.5 3h7' }],
  full: [{ d: 'M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5' }],
  unfull: [{ d: 'M9 4v5H4M20 9h-5V4M15 20v-5h5M4 15h5v5' }],
  pip: [{ d: 'M4 5h16a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1z' }, { d: 'M12.5 12.5h5.5v3.5h-5.5z', fill: true }],
  fill: [{ d: 'M4 6h16a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1zM7 12h10M9 10l-2 2 2 2M15 10l2 2-2 2' }],
  cast: [{ d: 'M3 18.5a2.5 2.5 0 0 1 2.5 2.5M3 14.5A6.5 6.5 0 0 1 9.5 21M3 10.5A10.5 10.5 0 0 1 13.5 21M3 7V6a1 1 0 0 1 1-1h16a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1h-3.5' }],
  airplay: [{ d: 'M5 17H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1h16a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1h-1M12 14.5l5 6H7z' }],
  /** A trailer: its own picture, so the film means Movies only. */
  trailer: [{ d: 'M4 5h16a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1zM10 9v6l5-3z' }],

  // Getting around
  home: [{ d: 'M3 11 12 3l9 8M5 9.5V20h5v-6h4v6h5V9.5' }],
  /** Movies. */
  film: [{ d: 'M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zM7 4v16M17 4v16M3 9h4M3 15h4M17 9h4M17 15h4' }],
  /** TV Shows. */
  tv: [{ d: 'M4 5h16a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1zM8 21h8M12 17v4' }],
  /** Live TV. */
  live: [{ d: 'M12 13v8M8.5 21h7M12 13a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3zM8.1 15.4a5.5 5.5 0 0 1 0-7.8M15.9 7.6a5.5 5.5 0 0 1 0 7.8M5.3 18.2a9.5 9.5 0 0 1 0-13.4M18.7 4.8a9.5 9.5 0 0 1 0 13.4' }],
  guide: [{ d: 'M4 5h16a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1zM3 10h18M3 14.5h18M9 5v14' }],
  search: [{ d: 'M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM20.5 20.5 16 16' }],
  /** Downloads, and Download. */
  download: [{ d: 'M12 4v11M7.5 10.5 12 15l4.5-4.5M5 19.5h14' }],
  /** A watchlist. */
  bookmark: [{ d: bookmarkPath }],
  /** On a watchlist. */
  'bookmark-on': [{ d: bookmarkPath, fill: true }],
  /** Requests, and the Inbox. */
  inbox: [{ d: 'M3 13h5l1.5 3h5l1.5-3h5M5.5 5h13L21 13v5a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1v-5z' }],
  /** Settings. */
  gear: [
    { d: 'M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z' },
    { d: 'M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z' },
  ],
  /** An account. */
  person: [{ d: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4.5 20.5a7.5 7.5 0 0 1 15 0' }],
  /** Servers, and the library's status. */
  server: [{ d: 'M4 5h16v6H4zM4 13h16v6H4zM7.5 8h.01M7.5 16h.01' }],
  /** Back, on the web and Android. */
  'arrow-left': [{ d: 'M19 12H5M11 6l-6 6 6 6' }],
  /** Back, on Apple's platforms; Earlier, in a row or a guide. */
  'chev-left': [{ d: 'M15 5.5 8.5 12l6.5 6.5' }],
  close: [{ d: 'M6 6l12 12M18 6 6 18' }],
  more: [{ d: 'M5.5 12h.01M12 12h.01M18.5 12h.01', width: 3.2 }],
  'more-v': [{ d: 'M12 5.5h.01M12 12h.01M12 18.5h.01', width: 3.2 }],
  /** Opens a page; Later, in a row or a guide. */
  chev: [{ d: 'M9 5.5l6.5 6.5L9 18.5' }],
  /** Goes on to the next task. */
  'arrow-right': [{ d: 'M5 12h14M13 6l6 6-6 6' }],
  /** Opens a list; Channel down. */
  'chev-down': [{ d: 'M5.5 9l6.5 6.5L18.5 9' }],
  /** Closes a list; Channel up. */
  'chev-up': [{ d: 'M5.5 15l6.5-6.5 6.5 6.5' }],
  /** Opens somewhere else: another site, or a new tab. */
  external: [{ d: 'M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5' }],

  // Marks and states
  watched: [{ d: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM8 12.2l2.8 2.8L16 9.5' }],
  /** Chosen, done, saved. */
  check: [{ d: 'M5 12.5l4.5 4.5L19 7.5' }],
  /** Mark unwatched. */
  undo: [{ d: turnBack }],
  /** Select: several titles, to act on them at once. */
  select: [{ d: 'M12 3.5a8.5 8.5 0 1 0 0 17 8.5 8.5 0 0 0 0-17zM8.5 12l2.5 2.5 4.5-5' }],
  /** Takes a title off a row it was put on by itself: Remove from Continue watching. */
  'row-off': [{ d: 'M12 3.5a8.5 8.5 0 1 0 0 17 8.5 8.5 0 0 0 0-17zM8 12h8' }],
  downloaded: [{ d: 'M5 19.5h14M6.5 10l4 4.5 7-8.5' }],
  /** Recording, always red. */
  record: [{ d: 'M12 5.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13z', fill: true, line: false }],
  stop: [{ d: 'M7 7h10v10H7z', fill: true }],
  /** Remind me. */
  bell: [{ d: bellPath }, { d: 'M10 20.5a2 2 0 0 0 4 0' }],
  /** A reminder is set. */
  'bell-on': [{ d: bellPath, fill: true }, { d: 'M10 20.5a2 2 0 0 0 4 0' }],
  /** Favourite; beside a number, a score. */
  star: [{ d: starPath }],
  /** A favourite; beside a number, a score. */
  'star-on': [{ d: starPath, fill: true }],
  lock: [{ d: 'M6.5 11h11a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1h-11a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1zM8.5 11V8a3.5 3.5 0 0 1 7 0v3' }],
  /** Needs attention; something failed. */
  warning: [{ d: 'M12 4 2.8 19.5h18.4zM12 10v4.5M12 17h.01' }],
  /** More about this. */
  info: [{ d: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 11v5.5M12 7.5h.01' }],
  /** Can't reach the server. */
  offline: [{ d: 'M12 19.5h.01M8.5 16a5 5 0 0 1 7 0M5.5 12.5a9.5 9.5 0 0 1 13 0M2.5 9a14 14 0 0 1 19 0M4 4l16 16' }],

  // Changing things
  /** Add, New, Request. */
  plus: [{ d: 'M12 5v14M5 12h14' }],
  /** Takes titles off a list: Remove from a watchlist. */
  minus: [{ d: 'M5 12h14' }],
  /** Edit. */
  pencil: [{ d: 'M4 20l.9-4.2L16.2 4.5a1.5 1.5 0 0 1 2.1 0l1.2 1.2a1.5 1.5 0 0 1 0 2.1L8.2 19.1zM14 6.7l3.3 3.3' }],
  /** Delete, Remove. */
  trash: [{ d: 'M4.5 7h15M9.5 7V4.5h5V7M6.5 7l1 12.5h9l1-12.5M10 11v5M14 11v5' }],
  /** Report a problem. */
  flag: [{ d: 'M5.5 21V4M5.5 4.5h11l-2 4 2 4h-11' }],
  /** Refresh, Try again. */
  refresh: [{ d: fwd10Arc }],
  sort: [{ d: 'M7 4.5v15M3.5 16 7 19.5l3.5-3.5M17 19.5v-15M13.5 8 17 4.5 20.5 8' }],
  filter: [{ d: 'M4 6h16M7 12h10M10 18h4' }],
  /** Grid view. */
  grid: [{ d: 'M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z' }],
  /** List view, a list. */
  list: [{ d: 'M8.5 6H20M8.5 12H20M8.5 18H20M4.5 6h.01M4.5 12h.01M4.5 18h.01' }],
  /** A row of titles drawn as posters: a tall card. */
  posters: [{ d: 'M7.5 3h9A1.5 1.5 0 0 1 18 4.5v15a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 6 19.5v-15A1.5 1.5 0 0 1 7.5 3z' }],
  /** A row of titles drawn as wide cards: a 16:9 card. */
  'wide-cards': [{ d: 'M3.5 6.5h17A1.5 1.5 0 0 1 22 8v8a1.5 1.5 0 0 1-1.5 1.5h-17A1.5 1.5 0 0 1 2 16V8a1.5 1.5 0 0 1 1.5-1.5z' }],
  /** Drag to reorder. */
  grip: [{ d: 'M9 6h.01M15 6h.01M9 12h.01M15 12h.01M9 18h.01M15 18h.01', width: 2.8 }],
  /** Move up; up to the folder above. */
  'arrow-up': [{ d: 'M12 19V5M6 11l6-6 6 6' }],
  /** Move down. */
  'arrow-down': [{ d: 'M12 5v14M6 13l6 6 6-6' }],
  /** Show. */
  eye: [{ d: 'M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12zM12 9.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5z' }],
  /** Hide. */
  'eye-off': [{ d: 'M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12zM12 9.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5zM4.5 3.5l15 17' }],
  copy: [{ d: 'M9 9h10a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H9a1 1 0 0 1-1-1V10a1 1 0 0 1 1-1zM5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1' }],
  /** Replace. */
  swap: [{ d: 'M4 8h14M14.5 4.5 18 8l-3.5 3.5M20 16H6M9.5 12.5 6 16l3.5 3.5' }],
  folder: [{ d: 'M3.5 6.5a1 1 0 0 1 1-1h5l2 2.5h8a1 1 0 0 1 1 1v9.5a1 1 0 0 1-1 1h-15a1 1 0 0 1-1-1z' }],
  signout: [{ d: 'M10 4H5a1 1 0 0 0-1 1v14a1 1 0 0 0 1 1h5M15 8l4 4-4 4M19 12H9' }],

  // Settings' groups
  /** Playback, Quality. */
  sliders: [{ d: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 4.5v5M9 14.5v5' }],
  /** Audio & subtitles in Settings; languages. */
  globe: [{ d: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM3 12h18M12 3c2.5 2.5 3.5 5.5 3.5 9s-1 6.5-3.5 9c-2.5-2.5-3.5-5.5-3.5-9s1-6.5 3.5-9z' }],
  /** Home rows. */
  rows: [{ d: 'M4 6h16M4 12h16M4 18h10' }],
  users: [{ d: 'M9 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM2.5 20a6.5 6.5 0 0 1 13 0M16 4.2a3.5 3.5 0 0 1 0 6.6M18 14.3a6.5 6.5 0 0 1 3.5 5.7' }],
  shield: [{ d: 'M12 3l7.5 3v5.5c0 4.5-3 8-7.5 9.5-4.5-1.5-7.5-5-7.5-9.5V6z' }],
  /** A phone; Devices. */
  phone: [{ d: 'M8 3h8a1.5 1.5 0 0 1 1.5 1.5v15A1.5 1.5 0 0 1 16 21H8a1.5 1.5 0 0 1-1.5-1.5v-15A1.5 1.5 0 0 1 8 3zM11 17.5h2' }],
  /** Days, schedules. */
  calendar: [{ d: 'M5 5.5h14a1 1 0 0 1 1 1V19a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V6.5a1 1 0 0 1 1-1zM4 10h16M8.5 3.5v4M15.5 3.5v4' }],
  /** Time left; history; Activity. */
  clock: [{ d: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 7.5V12l3 2' }],

  // Remote keys and the TV's keyboard
  'key-back': [{ d: turnBack }],
  'key-playpause': [{ d: 'M4 6v12l8-6z', fill: true }, { d: 'M15.5 6v12M19.5 6v12', width: 2.4 }],
  'tri-up': [{ d: 'M12 7l6.5 9.5h-13z', fill: true }],
  'tri-down': [{ d: 'M12 17l6.5-9.5h-13z', fill: true }],
  'tri-left': [{ d: 'M7 12l9.5-6.5v13z', fill: true }],
  'tri-right': [{ d: 'M17 12 7.5 5.5v13z', fill: true }],
  /** Go to channel. */
  keypad: [{ d: 'M6 6h.01M12 6h.01M18 6h.01M6 12h.01M12 12h.01M18 12h.01M6 18h.01M12 18h.01M18 18h.01', width: 2.8 }],
  /** Speak. */
  mic: [{ d: 'M12 3a3 3 0 0 0-3 3v5a3 3 0 0 0 6 0V6a3 3 0 0 0-3-3zM5.5 11a6.5 6.5 0 0 0 13 0M12 17.5V21' }],
  /** Delete a letter. */
  backspace: [{ d: 'M9 5.5h11a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H9L3 12zM12 9.5l5 5M17 9.5l-5 5' }],
  space: [{ d: 'M4.5 10v4.5h15V10' }],
  /** Capitals. */
  shift: [{ d: 'M12 4l8 8.5h-4.5V20h-7v-7.5H4z' }],
  /** The TV's own keyboard. */
  keyboard: [{ d: 'M3.5 6.5h17a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1h-17a1 1 0 0 1-1-1v-9a1 1 0 0 1 1-1zM6.5 10.5h.01M10 10.5h.01M13.5 10.5h.01M17.5 10.5h.01M7.5 14.5h9' }],

  // Ideas only some of the apps have
  /** A passkey. */
  key: [{ d: 'M9 10a5 5 0 1 0 0 10 5 5 0 0 0 0-10zM12.6 11.4 21 3M17 7l3 3' }],
  /** Subtitles drawn into the picture. */
  'burned-cc': [{ d: 'M5 5h14a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2zM7 15h6M15 15h2' }],
  /** A title's poster. */
  poster: [{ d: 'M7 3h10a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2zM8 16l3-3 2 2 3-4' }],
  /** Skip segments: an intro or credits. */
  skip: [{ d: 'M5 4v16M19 4v16M9 12h6M12 9l3 3-3 3' }],
  /** Upload a file. */
  upload: [{ d: 'M12 15V4M7.5 8.5 12 4l4.5 4.5M5 19.5h14' }],
  /** A computer. */
  computer: [{ d: 'M4 5h16a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1zM2 19.5h20' }],
  /** A transcoding worker: another machine that converts video for the server. A chip, to tell it from the server's own rack. */
  worker: [{ d: 'M8.5 7h7A1.5 1.5 0 0 1 17 8.5v7a1.5 1.5 0 0 1-1.5 1.5h-7A1.5 1.5 0 0 1 7 15.5v-7A1.5 1.5 0 0 1 8.5 7zM10 3v4M14 3v4M10 17v4M14 17v4M3 10h4M3 14h4M17 10h4M17 14h4' }],
  /** Not encrypted: an open lock. */
  unlocked: [{ d: 'M6.5 11h11a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1h-11a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1zM8.5 11V8a3.5 3.5 0 0 1 6.8-1.2' }],
  /** Something on the server still to set up. */
  setup: [{ d: 'M4 5h16v11H4zM8 20h8M12 16v4M9 10l2 2 4-4' }],
  /** An antenna tuner. */
  tuner: [{ d: 'M5 6h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2zM7 12h.01M11 12h.01M15 12h2' }],
  /** No signal from the antenna. */
  'no-signal': [{ d: 'M12 12v9M8.5 8.5a5 5 0 0 1 7 0M5 5a10 10 0 0 1 14 0M3 3l18 18' }],
  /** The server can't keep up. */
  gauge: [{ d: 'M12 14l4-4M4 18a9 9 0 1 1 16 0' }],
  /** Turned off. */
  power: [{ d: 'M12 3v8M6.3 6.3a8 8 0 1 0 11.4 0' }],
  /** How well the stream is coming in. */
  signal: [{ d: 'M5 12.5a10 10 0 0 1 14 0M8.5 16a5 5 0 0 1 7 0M12 19.5h.01' }],
  /** Last channel: back to the channel watched before this one. */
  'last-channel': [{ d: 'M4 12a8 8 0 1 0 2.6-5.9M4 4v4.5h4.5' }],
  /** The channel playing now, in a guide or a list beside other channels. */
  playing: [{ d: 'M4 10h4v10H4zM10 4h4v16h-4zM16 8h4v12h-4z', fill: true, line: false }],
  /** A title that couldn't be found. */
  'not-found': [{ d: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM9.5 9.5a2.5 2.5 0 1 1 3.5 2.3c-.6.3-1 .9-1 1.6M12 17h.01' }],
  /** Made by AI: an answer, a recap, a proposal, or a button that asks for one. Gold, and always beside its words. */
  ai: [{ d: 'M12 2.5l2.2 6.1a2 2 0 0 0 1.2 1.2l6.1 2.2-6.1 2.2a2 2 0 0 0-1.2 1.2L12 21.5l-2.2-6.1a2 2 0 0 0-1.2-1.2L2.5 12l6.1-2.2a2 2 0 0 0 1.2-1.2z', fill: true, line: false }],
} as const satisfies Record<string, readonly IconPart[]>

export type IconName = keyof typeof ICONS

/** Every name, for the tests and for pages that list them. */
export const ICON_NAMES = Object.keys(ICONS) as IconName[]

const attr = (s: string) => s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c] as string)

/**
 * The picture as SVG markup, for code that writes HTML rather than
 * components. `label` names it for screen readers; without one it is hidden
 * from them, as a picture beside its word is.
 */
export function iconMarkup(name: IconName, { size, className, label }: { size?: number | string; className?: string; label?: string } = {}): string {
  const box = size === undefined ? '' : ` width="${attr(String(size))}" height="${attr(String(size))}"`
  const cls = className ? ` class="${attr(className)}"` : ''
  const named = label ? ` role="img" aria-label="${attr(label)}"` : ' aria-hidden="true"'
  const parts = (ICONS[name] as readonly IconPart[]).map((p) => {
    if ('text' in p) return `<text x="${p.x}" y="${p.y}" text-anchor="middle" font-size="7.6" font-weight="700" fill="currentColor" stroke="none" font-family="inherit">${attr(p.text)}</text>`
    const extra = `${p.fill ? ' fill="currentColor"' : ''}${p.line === false ? ' stroke="none"' : ''}${p.width ? ` stroke-width="${p.width}"` : ''}`
    return `<path d="${p.d}"${extra}/>`
  })
  return `<svg viewBox="0 0 24 24"${box} fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"${cls}${named}>${parts.join('')}</svg>`
}
