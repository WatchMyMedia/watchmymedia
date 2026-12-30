import Foundation

/// One picture for each idea, on iPhone, iPad and Apple TV alike: the SF
/// Symbol each idea is drawn with. A screen asks for the idea (`.watched`),
/// never for a symbol by name, so an idea can't gain a second picture on one
/// screen and a picture can't come to mean a second thing on another. The
/// web app and Android draw their own pictures of the same ideas.
///
/// People know only a few pictures without a word beside them
/// (``standsAlone``): play, search, close and the like. Every other picture
/// sits beside its word, which stays. A picture alone still has a name: see
/// `iconOnly(_:symbol:)` in WMMUI.
///
/// AirPlay and Google Cast are not here: the system's route picker and
/// Google's button draw their own.
public enum Symbol: String, CaseIterable, Sendable {
    // Playing
    case play, pause, back10, forward10
    /// The next episode.
    case nextEpisode
    /// On to what is on now: a channel's live edge, or the end of a recording still being made.
    case goLive
    case previous
    case fromTheStart
    case volume, muted, subtitles, audio, episodes
    /// Subtitles showing: the Subtitles button filled in.
    case subtitlesShowing
    case fullScreen, leaveFullScreen, pictureInPicture
    /// A trailer: its own picture, since the film means Movies.
    case trailer

    // Getting around
    case home, movies, tvShows, liveTV, guide, search
    /// Downloads, and Download.
    case download
    case watchlist
    /// Requests, and the admin's Inbox of them.
    case requests
    case settings, account, servers
    case back, close, more
    /// A row that opens a page or a list of its own.
    case opensPage
    /// A button that goes on to the next step of a task.
    case goesOn
    /// A row or chip that opens a list of choices.
    case opensList
    case closesList
    case channelDown, channelUp
    /// Back to the channel watched before: the two swapped.
    case lastChannel
    /// A guide's earlier hours, and a programme that began before them.
    case earlier
    /// A guide's later hours.
    case later
    /// Opens somewhere outside the app: a web page, YouTube, iOS Settings.
    case opensOutside

    // Marks and states
    /// Watched, and Mark watched.
    case watched
    /// The one chosen, or done: a ticked choice, Saved, Copied.
    case chosen
    case markUnwatched
    case downloaded
    /// Recording and Record; drawn in red, the only red besides Live.
    case recording
    case stop
    case remindMe, reminderSet
    /// A favourite channel, to add.
    case favourite
    /// A favourite channel.
    case favourited
    /// A title's score from TMDB, drawn before the number in place of a typed star.
    case rating
    case locked
    /// Needs attention, and what went wrong: the one picture for a failure.
    case warning
    case info
    /// Can't reach the server.
    case offline

    // Changing things
    case add, edit
    /// Delete, Remove and Forget.
    case delete
    case reportProblem
    /// Try again, and Refresh.
    case tryAgain
    case sort, filter, grid, list, reorder, moveUp, moveDown
    case show, hide
    /// Select, which starts ticking several titles.
    case select
    case copy
    /// Replace a file: not Refresh's arrows.
    case replace
    case folder
    case signOut

    // Settings' groups
    /// Quality, and the Playback group.
    case quality
    case audioAndSubtitles, homeRows, users, security, devices
    /// Days and schedules.
    case schedules
    /// Time left, and history.
    case history

    // The TV keypad and keyboard
    case goToChannel
    case deleteLetter

    /// The SF Symbol's name.
    public var name: String {
        switch self {
        case .play: "play.fill"
        case .pause: "pause.fill"
        case .back10: "gobackward.10"
        case .forward10: "goforward.10"
        case .nextEpisode, .goLive: "forward.end.fill"
        case .previous: "backward.end.fill"
        case .fromTheStart: "arrow.counterclockwise"
        case .volume: "speaker.wave.2.fill"
        case .muted: "speaker.slash.fill"
        case .subtitles: "captions.bubble"
        case .subtitlesShowing: "captions.bubble.fill"
        case .audio: "waveform"
        case .episodes: "rectangle.stack"
        case .fullScreen: "arrow.up.left.and.arrow.down.right"
        case .leaveFullScreen: "arrow.down.right.and.arrow.up.left"
        case .pictureInPicture: "pip.enter"
        case .trailer: "play.rectangle"

        case .home: "house"
        case .movies: "film"
        case .tvShows: "tv"
        case .liveTV: "antenna.radiowaves.left.and.right"
        case .guide: "calendar.day.timeline.left"
        case .search: "magnifyingglass"
        case .download: "arrow.down.to.line"
        case .watchlist: "bookmark"
        case .requests: "tray"
        case .settings: "gearshape"
        case .account: "person.crop.circle"
        case .servers: "server.rack"
        case .back: "chevron.backward"
        case .close: "xmark"
        case .more: "ellipsis"
        case .opensPage: "chevron.forward"
        case .goesOn: "arrow.right"
        case .opensList, .channelDown: "chevron.down"
        case .closesList, .channelUp: "chevron.up"
        case .lastChannel: "rectangle.2.swap"
        case .earlier: "chevron.left"
        case .later: "chevron.right"
        case .opensOutside: "arrow.up.right.square"

        case .watched: "checkmark.circle.fill"
        case .chosen: "checkmark"
        case .markUnwatched: "arrow.uturn.backward"
        case .downloaded: "arrow.down.circle.fill"
        case .recording: "record.circle"
        case .stop: "stop.fill"
        case .remindMe: "bell"
        case .reminderSet: "bell.fill"
        case .favourite: "star"
        case .favourited, .rating: "star.fill"
        case .locked: "lock"
        case .warning: "exclamationmark.triangle"
        case .info: "info.circle"
        case .offline: "wifi.slash"

        case .add: "plus"
        case .edit: "pencil"
        case .delete: "trash"
        case .reportProblem: "flag"
        case .tryAgain: "arrow.clockwise"
        case .sort: "arrow.up.arrow.down"
        case .filter: "line.3.horizontal.decrease"
        case .grid: "square.grid.2x2"
        case .list: "list.bullet"
        case .reorder: "line.3.horizontal"
        case .moveUp: "arrow.up"
        case .moveDown: "arrow.down"
        case .show: "eye"
        case .hide: "eye.slash"
        case .select: "checkmark.circle"
        case .copy: "doc.on.doc"
        case .replace: "arrow.left.arrow.right"
        case .folder: "folder"
        case .signOut: "rectangle.portrait.and.arrow.right"

        case .quality: "slider.horizontal.3"
        case .audioAndSubtitles: "globe"
        case .homeRows: "list.bullet.below.rectangle"
        case .users: "person.2"
        case .security: "shield"
        case .devices: "iphone"
        case .schedules: "calendar"
        case .history: "clock"

        case .goToChannel: "circle.grid.3x3"
        case .deleteLetter: "delete.left"
        }
    }

    /// Whether the picture may stand without its word: only those people
    /// already know. Every other picture sits beside its word.
    public var standsAlone: Bool {
        switch self {
        case .play, .pause, .back10, .forward10, .nextEpisode, .previous, .volume, .muted, .subtitles, .subtitlesShowing,
             .fullScreen, .leaveFullScreen, .pictureInPicture,
             .search, .settings, .back, .close, .more, .opensPage, .opensList, .closesList, .channelDown, .channelUp, .earlier, .later, .opensOutside,
             .watched, .chosen, .favourite, .favourited, .rating, .info,
             .grid, .list, .reorder, .moveUp, .moveDown, .deleteLetter:
            true
        default:
            false
        }
    }

    /// "Try again": the words beside ``tryAgain``'s arrow everywhere.
    public static let tryAgainTitle = "Try again"

    /// The ideas that share a picture because they are one idea seen two
    /// ways: on to what's next, a list's chevrons, and the star.
    public static let sharedPictures: [[Symbol]] = [
        [.nextEpisode, .goLive],
        [.opensList, .channelDown],
        [.closesList, .channelUp],
        [.favourited, .rating],
    ]
}
