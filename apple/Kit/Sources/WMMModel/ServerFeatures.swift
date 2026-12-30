import Foundation

/// What a server at an API level offers, by name, so a check says what it
/// gates rather than a number (Android's
/// `ServerFeatures`, named alike). The levels are the server's (`APILevel` in
/// server/internal/api/system.go, whose comment says what each one brought):
/// a feature is offered from its level and hidden below it. A feature that
/// also needs a capability the server reports (Live TV listings, recording)
/// checks that beside this.
///
/// ```swift
/// guard server.features.rows else { return .unavailable }
/// ```
public struct ServerFeatures: Hashable, Sendable {
    /// The level each feature starts at: the one table of levels.
    public enum Level {
        /// The lowest level this app works with; servers below it are refused (GET /api/server).
        public static let required = 1
        /// Cast tokens and castAppId.
        public static let castTokens = 2
        /// Automatic quality: the server picks the step.
        public static let automaticQuality = 3
        /// Requests, problem reports and missing episodes' state.
        public static let requests = 5
        /// Deleting from the apps.
        public static let delete = 6
        /// Profile.hdrTypes and the dovi keys; HDR copied only to a screen that shows it.
        public static let hdrProfile = 8
        /// Seek thumbnails.
        public static let trickplay = 9
        /// Offline downloads.
        public static let offline = 10
        /// Live TV.
        public static let liveTV = 11
        /// Live TV listings.
        public static let liveGuide = 13
        /// Casting Live TV.
        public static let liveCast = 14
        /// Live TV favourites, listings search and reminders (the Live TV extras).
        public static let livePersonal = 15
        /// Per-person subtitle preferences and the automatic subtitle download.
        public static let subtitlePreferences = 18
        /// Recordings (DVR) and growing playback.
        public static let liveRecordings = 19
        /// Movie trailers.
        public static let trailers = 20
        /// Audio languages, the foreign-audio subtitle choice and Profile.selectsAudioTrack.
        public static let audioLanguages = 21
        /// Rows people arrange, and lists.
        public static let rows = 22
        /// Opt-in Automatic recovery, the transfer's age and acknowledged quality switches.
        public static let autoRecovery = 24
        /// Live TV device profiles.
        public static let liveProfile = 25
        /// Opt-in Live TV Automatic.
        public static let liveAutomatic = 26
        /// A play's decision carries its media token (`Decision.mediaToken`), and the
        /// Live TV status call waits while a channel tunes.
        public static let tokenWithDecision = 28
        /// Following shows and their new episodes.
        public static let follows = 29
        /// Related titles at the end of movie and show pages.
        public static let related = 30
        /// Watchlists: titles a person saves to watch later.
        public static let watchlists = 33
        /// What the redesigned pages show (the people behind the cast, a
        /// card's counts, a library's totals and rating filter, hiding from
        /// Continue watching, a recording's facts), and finding a title on
        /// several servers by its TMDB id.
        public static let redesign = 34
        /// Boost dialogue and Reduce loud sounds, Subtitle size, and subtitle timing per track.
        public static let dialogueAndSubtitles = 35
        /// Passkeys, which work in a browser: the server says whether the address it was reached at has some.
        public static let passkeys = 36
        /// Viewing limits: an admin limits what a person can watch, and the
        /// person's highest quality comes with their account
        /// (``User/maxQuality``), so the quality pickers stop there.
        public static let viewingLimits = 38
        /// Continue watching offers the next episode of each show (`nextUp=true`), one card a show.
        public static let nextUp = 40
        /// Each row of titles drawn as posters or wide cards, as each person
        /// chooses; Home's built-in titles lead with what the row holds.
        public static let rowFormats = 41
        /// A Live TV channel change is one start naming the session being
        /// left; the old channel can play on while the new one tunes.
        public static let liveChange = 42
        /// AI features, on a key an admin or each person enters: getAI says which this person has.
        public static let ai = 44
        /// Several titles at once: bulk marks with Undo, watchlists and deletes.
        public static let selectSeveral = 52
    }

    /// The server's API level; 0 when it isn't known.
    public let apiLevel: Int

    /// - Parameter apiLevel: the server's level; nil (no server, or not known yet) offers nothing.
    public init(apiLevel: Int?) {
        self.apiLevel = apiLevel ?? 0
    }

    /// The level this app needs: below it the server is refused.
    public var supported: Bool { apiLevel >= Level.required }
    /// 2: cast tokens.
    public var castTokens: Bool { apiLevel >= Level.castTokens }
    /// 3: Automatic quality.
    public var automaticQuality: Bool { apiLevel >= Level.automaticQuality }
    /// 5: requests, problem reports and missing episodes' state.
    public var requests: Bool { apiLevel >= Level.requests }
    /// 6: deleting from the apps.
    public var delete: Bool { apiLevel >= Level.delete }
    /// 8: Profile.hdrTypes and the dovi keys.
    public var hdrProfile: Bool { apiLevel >= Level.hdrProfile }
    /// 9: seek thumbnails.
    public var trickplay: Bool { apiLevel >= Level.trickplay }
    /// 10: offline downloads.
    public var offline: Bool { apiLevel >= Level.offline }
    /// 11: Live TV.
    public var liveTV: Bool { apiLevel >= Level.liveTV }
    /// 13: Live TV listings (with `capabilities.guide`).
    public var liveGuide: Bool { apiLevel >= Level.liveGuide }
    /// 14: casting Live TV.
    public var liveCast: Bool { apiLevel >= Level.liveCast }
    /// 15: Live TV favourites, listings search and reminders.
    public var livePersonal: Bool { apiLevel >= Level.livePersonal }
    /// 18: per-person subtitle preferences.
    public var subtitlePreferences: Bool { apiLevel >= Level.subtitlePreferences }
    /// 19: recordings (DVR) and growing playback.
    public var liveRecordings: Bool { apiLevel >= Level.liveRecordings }
    /// 20: movie trailers.
    public var trailers: Bool { apiLevel >= Level.trailers }
    /// 21: audio languages.
    public var audioLanguages: Bool { apiLevel >= Level.audioLanguages }
    /// 22: rows people arrange, and lists.
    public var rows: Bool { apiLevel >= Level.rows }
    /// 24: opt-in Automatic recovery and acknowledged quality switches.
    public var autoRecovery: Bool { apiLevel >= Level.autoRecovery }
    /// 25: Live TV device profiles.
    public var liveProfile: Bool { apiLevel >= Level.liveProfile }
    /// 26: opt-in Live TV Automatic.
    public var liveAutomatic: Bool { apiLevel >= Level.liveAutomatic }
    /// 28: a play's decision carries its media token, so the player needn't ask for one.
    public var tokenWithDecision: Bool { apiLevel >= Level.tokenWithDecision }
    /// 28: the Live TV status call waits while the channel tunes, so the player needn't poll.
    public var liveStatusWaits: Bool { apiLevel >= Level.tokenWithDecision }
    /// 29: following shows (Notify me), the new-episode feed and Home's row for them.
    public var follows: Bool { apiLevel >= Level.follows }
    /// 30: related titles, the rows at the end of a movie's or a show's page.
    public var related: Bool { apiLevel >= Level.related }
    /// 33: watchlists, the Watchlist button and the menus' Add to Watchlist.
    public var watchlists: Bool { apiLevel >= Level.watchlists }
    /// 34: the cast as people (`Credit.personId`), each opening their titles in the library (getPerson).
    public var people: Bool { apiLevel >= Level.redesign }
    /// 34: a card's counts and facts: a show's episodes left and new, its seasons.
    public var cardFacts: Bool { apiLevel >= Level.redesign }
    /// 34: a library's totals beyond its size (unwatched, in progress, added this month).
    public var libraryTotals: Bool { apiLevel >= Level.redesign }
    /// 34: a library filtered by content rating, with the ratings it has and how many of each.
    public var ratingFilter: Bool { apiLevel >= Level.redesign }
    /// 34: Remove from Continue watching, which keeps the place.
    public var hideFromContinueWatching: Bool { apiLevel >= Level.redesign }
    /// 34: a recording's kind, watched mark, progress, new and repeat, and when a repeat airs again.
    public var recordingFacts: Bool { apiLevel >= Level.redesign }
    /// 34: a title found by TMDB id (findMoviesByTMDB, findShowsByTMDB) and the TMDB ids on
    /// Continue watching and episode cards, so a title on several servers is one card.
    public var titlesByTMDB: Bool { apiLevel >= Level.redesign }
    /// 35: Boost dialogue and Reduce loud sounds, which the server applies to
    /// the sound it sends; Subtitle size; and subtitle timing per track, the
    /// person's own and an admin's for everyone.
    public var dialogueAndSubtitles: Bool { apiLevel >= Level.dialogueAndSubtitles }
    /// 36: passkeys. They work only in a browser, so the apps sign in with one
    /// through the server's own page (``Server/passkeys`` says this address has
    /// some), and add or remove them on its web page.
    public var passkeys: Bool { apiLevel >= Level.passkeys }
    /// 38: the person's highest quality (``User/maxQuality``), which the
    /// quality pickers offer nothing above.
    public var qualityCap: Bool { apiLevel >= Level.viewingLimits }
    /// 40: Continue watching offers the next episode of each show the person
    /// is watching, asked for with `nextUp=true` (``ContinueItem/next``), one
    /// card a show; Remove from Continue watching on one takes its show off
    /// the row until one of its episodes is played.
    public var nextUp: Bool { apiLevel >= Level.nextUp }
    /// 41: each row of titles (Recently added, Recently released, lists and
    /// watchlists) is drawn as posters or wide cards as the person, else the
    /// household, chose, and the editor can change it (``RowPlacement/style``,
    /// ``RowLayoutEntry/styles``). Home's built-in titles lead with what the
    /// row holds: "Movies · Recently added" (``ScreenRow/typeFirst``).
    public var rowFormats: Bool { apiLevel >= Level.rowFormats }
    /// 42: a Live TV channel change is one start that names the session
    /// being left (`replaces`). With a tuner and a conversion free the old
    /// session plays on until the player reads the new one, and the reply
    /// names it (``LiveSession/replacing``); otherwise it ends first. Below
    /// it a change stops the old session, then starts the new one.
    public var liveChange: Bool { apiLevel >= Level.liveChange }
    /// 44: the AI features (``AIRepository``): questions while watching, a
    /// show's recap, Ask the library and Tonight. Off until an admin turns
    /// them on; which this person has is getAI's to say
    /// (``AIStatus/has(_:)``), never this level alone.
    public var ai: Bool { apiLevel >= Level.ai }
    /// 52: several titles at once. Library grids and a season's episodes
    /// offer Select, which marks, hides, saves to a watchlist or (for
    /// admins) deletes them in one call; an episode offers Mark watched up
    /// to here. Below it none of this is offered.
    public var selectSeveral: Bool { apiLevel >= Level.selectSeveral }
}

extension Server {
    /// What this server offers at its API level as last refreshed.
    public var features: ServerFeatures { ServerFeatures(apiLevel: apiLevel) }
}

// The levels under the names the code outside WMMData and WMMModel still
// compares (the apps' fake launch arguments, WMMCast, WMMDownloads and their
// tests). New checks use ``ServerFeatures``; these read the table above.

/// ``ServerFeatures/Level/required``.
public let requiredAPILevel = ServerFeatures.Level.required
/// ``ServerFeatures/Level/castTokens``.
public let castAPILevel = ServerFeatures.Level.castTokens
/// ``ServerFeatures/Level/automaticQuality``.
public let autoQualityAPILevel = ServerFeatures.Level.automaticQuality
/// ``ServerFeatures/Level/requests``.
public let requestsAPILevel = ServerFeatures.Level.requests
/// ``ServerFeatures/Level/delete``.
public let deleteAPILevel = ServerFeatures.Level.delete
/// ``ServerFeatures/Level/hdrProfile``.
public let hdrProfileAPILevel = ServerFeatures.Level.hdrProfile
/// ``ServerFeatures/Level/trickplay``.
public let trickplayAPILevel = ServerFeatures.Level.trickplay
/// ``ServerFeatures/Level/offline``.
public let offlineAPILevel = ServerFeatures.Level.offline
/// ``ServerFeatures/Level/liveTV``.
public let liveTVAPILevel = ServerFeatures.Level.liveTV
/// ``ServerFeatures/Level/liveGuide``.
public let liveGuideAPILevel = ServerFeatures.Level.liveGuide
/// ``ServerFeatures/Level/liveCast``.
public let liveCastAPILevel = ServerFeatures.Level.liveCast
/// ``ServerFeatures/Level/livePersonal``.
public let liveExtrasAPILevel = ServerFeatures.Level.livePersonal
/// ``ServerFeatures/Level/subtitlePreferences``.
public let subtitlePreferencesAPILevel = ServerFeatures.Level.subtitlePreferences
/// ``ServerFeatures/Level/liveRecordings``.
public let liveRecordingAPILevel = ServerFeatures.Level.liveRecordings
/// ``ServerFeatures/Level/audioLanguages``.
public let audioPreferencesAPILevel = ServerFeatures.Level.audioLanguages
/// ``ServerFeatures/Level/rows``.
public let rowsAPILevel = ServerFeatures.Level.rows
/// ``ServerFeatures/Level/liveProfile``.
public let liveProfileAPILevel = ServerFeatures.Level.liveProfile
/// ``ServerFeatures/Level/liveAutomatic``.
public let liveAutomaticAPILevel = ServerFeatures.Level.liveAutomatic
/// ``ServerFeatures/Level/tokenWithDecision``.
public let decisionTokenAPILevel = ServerFeatures.Level.tokenWithDecision
/// ``ServerFeatures/Level/follows``.
public let followsAPILevel = ServerFeatures.Level.follows
/// ``ServerFeatures/Level/related``.
public let relatedAPILevel = ServerFeatures.Level.related
public let watchlistsAPILevel = ServerFeatures.Level.watchlists
