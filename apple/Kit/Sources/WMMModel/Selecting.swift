import Foundation

/// The titles ticked on one page, to act on all of them at once. A selection
/// belongs to the page that drew it; `Key` is whatever the page tells its
/// titles apart by (a card's key, an episode's id).
///
/// The rules are the web app's (`web/src/lib/selection.ts`) and Android's:
/// a tick by itself is where the next range starts; a range adds, never
/// unticks and leaves the anchor where it was; Select all takes what the
/// page lists; a title the page no longer lists leaves; and nothing goes past
/// ``limit``, the most the server takes in one call, which ``full`` says.
public struct Selection<Key: Hashable & Sendable>: Hashable, Sendable {
    /// The most one selection holds: what the server takes in one call.
    public static var limit: Int { 500 }

    /// In the order they were ticked: the order a range or Select all adds them in.
    public private(set) var keys: [Key] = []
    /// The last title ticked by itself, where a range starts.
    public private(set) var anchor: Key?
    /// Something more was asked for while it held ``limit``.
    public private(set) var full = false
    @usableFromInline var held: Set<Key> = []

    public init() {}

    public var count: Int { keys.count }
    public var isEmpty: Bool { keys.isEmpty }
    public func contains(_ key: Key) -> Bool { held.contains(key) }

    /// Ticks a title, or unticks it. A tick by itself is where the next range starts.
    public mutating func tick(_ key: Key) {
        if held.contains(key) {
            held.remove(key)
            keys.removeAll { $0 == key }
            full = false
            return
        }
        guard keys.count < Self.limit else {
            full = true
            return
        }
        held.insert(key)
        keys.append(key)
        anchor = key
        full = false
    }

    /// Shift and a click: everything between the anchor and `key`, in the
    /// order `listed` has them, both ends included. A range adds; it never
    /// unticks, and it leaves the anchor where it was. With no anchor listed
    /// it ticks `key`, which becomes the anchor.
    public mutating func extend(to key: Key, in listed: [Key]) {
        guard let to = listed.firstIndex(of: key) else { return }
        guard let anchor, let from = listed.firstIndex(of: anchor) else {
            if held.contains(key) { self.anchor = key } else { tick(key) }
            return
        }
        let run = Array(listed[min(from, to)...max(from, to)])
        // Taken from the anchor's side, so a range cut short by the most keeps the titles nearest it.
        add(from <= to ? run : run.reversed())
    }

    /// Select all: what the page lists, up to the most a selection holds.
    public mutating func selectAll(_ listed: [Key]) {
        add(listed)
    }

    /// Whether every title listed is ticked (or the selection is full), so
    /// Select all has nothing left to take.
    public func allSelected(_ listed: [Key]) -> Bool {
        keys.count >= Self.limit || listed.allSatisfy(held.contains)
    }

    /// Unticks these: a season's Deselect all.
    public mutating func remove(_ these: some Sequence<Key>) {
        let gone = Set(these).intersection(held)
        guard !gone.isEmpty else { return }
        held.subtract(gone)
        keys.removeAll { gone.contains($0) }
        if let anchor, gone.contains(anchor) { self.anchor = nil }
        full = false
    }

    /// What isn't listed any more isn't selected: a title that a filter, a
    /// delete or a scan took out of the list leaves the selection, and the
    /// anchor with it. Unchanged when nothing left, so a page can call it on
    /// every load.
    public mutating func keep(_ listed: some Sequence<Key>) {
        let here = Set(listed)
        let kept = keys.filter(here.contains)
        let keptAnchor = anchor.flatMap { here.contains($0) ? $0 : nil }
        guard kept.count != keys.count || keptAnchor != anchor else { return }
        keys = kept
        held = Set(kept)
        anchor = keptAnchor
        full = full && kept.count >= Self.limit
    }

    public mutating func clear() {
        self = Selection()
    }

    private mutating func add(_ these: [Key]) {
        full = false
        for key in these where !held.contains(key) {
            guard keys.count < Self.limit else {
                full = true
                return
            }
            held.insert(key)
            keys.append(key)
        }
    }
}

// MARK: Several titles on the server (API level 52)

/// What one bulk mark does (`POST /api/watch/bulk`).
public enum BulkWatchAction: String, Hashable, Sendable {
    case watched, unwatched
    /// Remove from Continue watching, which keeps the place.
    case hide
    case unhide
}

/// The movies, shows and episodes a bulk call acts on, by id on the server in use.
public struct BulkTitles: Hashable, Sendable {
    public var movies: [Int]
    public var shows: [Int]
    public var episodes: [Int]

    public init(movies: [Int] = [], shows: [Int] = [], episodes: [Int] = []) {
        self.movies = movies
        self.shows = shows
        self.episodes = episodes
    }

    public var count: Int { movies.count + shows.count + episodes.count }
    public var isEmpty: Bool { count == 0 }
}

/// What a bulk mark did, or with `preview` would do.
public struct BulkWatchResult: Hashable, Sendable {
    /// What it acted on: a show's episodes and Mark watched up to here's are in `episodes`.
    public var movies: Int
    public var shows: Int
    public var episodes: Int
    /// Of those, the ones that weren't already as it leaves them.
    public var changed: Int
    /// Ids it left out, which the server doesn't say more about.
    public var skipped: Int
    /// Sent back within a minute to put back exactly what was there; nil when nothing changed, and for a preview.
    public var undo: String?

    public init(movies: Int = 0, shows: Int = 0, episodes: Int = 0, changed: Int = 0, skipped: Int = 0, undo: String? = nil) {
        self.movies = movies
        self.shows = shows
        self.episodes = episodes
        self.changed = changed
        self.skipped = skipped
        self.undo = undo
    }
}

/// What an Undo put back.
public struct BulkUndoResult: Hashable, Sendable {
    public var restored: Int
    /// Changed again since, or gone: they stay as they are now.
    public var kept: Int

    public init(restored: Int, kept: Int = 0) {
        self.restored = restored
        self.kept = kept
    }
}

/// What adding several titles to a watchlist did.
public struct WatchlistBulkResult: Hashable, Sendable {
    public var changed: Int
    /// Already there; they keep their place.
    public var already: Int
    /// Left off because the watchlist was full.
    public var didNotFit: Int
    public var skipped: Int
    public var undo: String?
    public var watchlist: Watchlist

    public init(changed: Int, already: Int = 0, didNotFit: Int = 0, skipped: Int = 0, undo: String? = nil, watchlist: Watchlist) {
        self.changed = changed
        self.already = already
        self.didNotFit = didNotFit
        self.skipped = skipped
        self.undo = undo
        self.watchlist = watchlist
    }
}

/// What deleting several would do, from one preview (`POST /api/delete/bulk/preview`).
public struct BulkDeletePreview: Hashable, Sendable {
    /// What was ticked and found: movies, whole shows, episodes of shows not
    /// going whole, recordings. Those in ``kept`` and ``leftOut`` are among
    /// them; ``BulkWords/going(_:titles:)`` takes them away.
    public var movies: Int
    public var shows: Int
    public var episodes: Int
    public var recordings: Int
    /// Ids left out: not here, named twice, a recording not finished.
    public var skipped: Int
    /// Files that go across every app and the recordings, and their size.
    public var files: Int
    public var sizeBytes: Int64
    /// Each app that holds some of it, in the order the server found them.
    public var apps: [BulkDeleteApp]
    /// Files WatchMyMedia recorded, which the server deletes itself.
    public var recordedFiles: Int
    public var trailers: Int
    /// Episodes not selected that share a file with one that is: they go too.
    public var otherEpisodes: [BulkOtherEpisode]
    /// Files no app holds, of titles that go: they stay.
    public var keptFiles: Int
    /// Titles no Radarr or Sonarr manages: they stay.
    public var kept: [BulkKeptTitle]
    /// Titles an app that holds them couldn't say what it would do with: they
    /// stay, and the run leaves them out even if the app answers by then.
    public var leftOut: [BulkLeftOutTitle]
    /// The Seerr that is told, once a title.
    public var seerr: String?
    /// Another delete of several is running: this one can't start until it ends.
    public var running: Bool
    /// The choices' defaults: keep in the app, and don't add again.
    public var keep: Bool
    public var exclude: Bool
    /// Names this preview for the start, which deletes only what it said goes.
    /// Used once, and good for ten minutes.
    public var check: String?

    public init(movies: Int = 0, shows: Int = 0, episodes: Int = 0, recordings: Int = 0, skipped: Int = 0, files: Int = 0, sizeBytes: Int64 = 0,
                apps: [BulkDeleteApp] = [], recordedFiles: Int = 0, trailers: Int = 0, otherEpisodes: [BulkOtherEpisode] = [], keptFiles: Int = 0, kept: [BulkKeptTitle] = [],
                leftOut: [BulkLeftOutTitle] = [], seerr: String? = nil, running: Bool = false, keep: Bool = false, exclude: Bool = false, check: String? = nil) {
        self.movies = movies
        self.shows = shows
        self.episodes = episodes
        self.recordings = recordings
        self.skipped = skipped
        self.files = files
        self.sizeBytes = sizeBytes
        self.apps = apps
        self.recordedFiles = recordedFiles
        self.trailers = trailers
        self.otherEpisodes = otherEpisodes
        self.keptFiles = keptFiles
        self.kept = kept
        self.leftOut = leftOut
        self.seerr = seerr
        self.running = running
        self.keep = keep
        self.exclude = exclude
        self.check = check
    }

    /// Something would go.
    public var deletesAnything: Bool { files > 0 || movies + shows + episodes + recordings > kept.count + leftOut.count }
}

/// A title in a delete of several, as the server names it: a movie, a show,
/// a show's episodes or a recording.
public enum BulkTitleType: String, Hashable, Sendable { case movie, show, episodes, recording }

/// A title no Radarr or Sonarr manages, which a delete leaves.
public struct BulkKeptTitle: Hashable, Sendable {
    public var type: BulkTitleType
    public var title: String
    /// The movie's or show's id; nil for a recording.
    public var id: Int?

    public init(type: BulkTitleType, title: String, id: Int? = nil) {
        self.type = type
        self.title = title
        self.id = id
    }
}

/// A title a delete of several leaves out because the app that holds it
/// couldn't say what it would do with it. With no ``connection`` and
/// ``error``, the app itself failed, and its ``BulkDeleteApp/unreachable``
/// and ``BulkDeleteApp/error`` say which and why; with them, this title's
/// own call failed.
public struct BulkLeftOutTitle: Hashable, Sendable {
    public var type: BulkTitleType
    public var title: String
    /// The movie's or show's id; nil for a recording.
    public var id: Int?
    /// The app whose call for this title failed, when it alone failed.
    public var connectionID: Int?
    public var connection: String?
    /// Why, in plain words to follow the app's name: "it no longer has it".
    public var error: String?

    public init(type: BulkTitleType, title: String, id: Int? = nil, connectionID: Int? = nil, connection: String? = nil, error: String? = nil) {
        self.type = type
        self.title = title
        self.id = id
        self.connectionID = connectionID
        self.connection = connection
        self.error = error
    }
}

/// One Radarr or Sonarr in a delete of several.
public struct BulkDeleteApp: Hashable, Sendable {
    public var connection: String
    public var kind: DeleteApp.Kind
    /// Movies and shows it holds files of.
    public var titles: Int
    public var files: Int
    public var sizeBytes: Int64
    /// Files in the titles' folders the app doesn't list, which go when the titles are removed from it.
    public var extra: Int
    /// Where it moves what it deletes; nil when it deletes for good.
    public var recycleBin: String?
    /// Days its recycling bin keeps files; 0 when it is never emptied.
    public var recycleDays: Int
    /// Its titles left out because it failed itself (didn't answer, refused
    /// the API key), and why, in plain words to follow its name: "it didn’t
    /// answer". No error when only some titles failed: those carry their own.
    public var unreachable: Int
    public var error: String?

    public init(connection: String, kind: DeleteApp.Kind, titles: Int, files: Int, sizeBytes: Int64, extra: Int = 0, recycleBin: String? = nil, recycleDays: Int = 0, unreachable: Int = 0, error: String? = nil) {
        self.connection = connection
        self.kind = kind
        self.titles = titles
        self.files = files
        self.sizeBytes = sizeBytes
        self.extra = extra
        self.recycleBin = recycleBin
        self.recycleDays = recycleDays
        self.unreachable = unreachable
        self.error = error
    }
}

/// An episode not selected whose file goes with one that is.
public struct BulkOtherEpisode: Hashable, Sendable {
    public var show: String
    public var season: Int
    public var episode: Int

    public init(show: String, season: Int, episode: Int) {
        self.show = show
        self.season = season
        self.episode = episode
    }
}

/// The choices a delete of several asks once for all.
public struct BulkDeleteChoices: Hashable, Sendable {
    /// Keep movies and shows in Radarr and Sonarr, unmonitored, and delete only their files.
    public var keep: Bool
    /// Movies and shows removed from the app: don't add them again from import lists.
    public var exclude: Bool

    public init(keep: Bool = false, exclude: Bool = false) {
        self.keep = keep
        self.exclude = exclude
    }
}

/// A delete of several running in the background, or the last one (`GET /api/delete/bulk`).
public struct BulkDeleteRun: Hashable, Sendable, Identifiable {
    public enum State: String, Hashable, Sendable { case running, stopping, finished, stopped }

    public var id: String
    public var state: State
    /// Movies, shows and recordings the run deletes (a show once): what
    /// `done` counts to. Titles no app manages aren't among them.
    public var titles: Int
    public var done: Int
    public var movies: Int
    public var shows: Int
    public var episodes: Int
    public var recordings: Int
    /// Files deleted so far, and their size.
    public var files: Int
    public var sizeBytes: Int64
    /// Titles at least one app couldn't delete.
    public var failed: Int
    /// Titles no app manages, which stayed.
    public var kept: Int
    /// Each title, in the order the run takes them, with those no app
    /// manages among them, kept from the start. Titles the preview left out
    /// aren't here.
    public var items: [Item]

    /// A title of the run and how far it got.
    public struct Item: Hashable, Sendable {
        public enum State: String, Hashable, Sendable { case waiting, deleting, deleted, failed, kept, stopped }
        public var type: BulkTitleType
        public var title: String
        /// The movie's or show's id.
        public var id: Int?
        /// A show's episodes in the run.
        public var episodes: Int?
        public var state: State
        /// Why it couldn't be deleted: each app's word, or the server's.
        public var errors: [(connection: String, error: String)]
        public var error: String?

        public init(type: BulkTitleType, title: String, id: Int? = nil, episodes: Int? = nil, state: State, errors: [(connection: String, error: String)] = [], error: String? = nil) {
            self.type = type
            self.title = title
            self.id = id
            self.episodes = episodes
            self.state = state
            self.errors = errors
            self.error = error
        }

        public static func == (a: Item, b: Item) -> Bool {
            a.type == b.type && a.title == b.title && a.id == b.id && a.episodes == b.episodes && a.state == b.state && a.error == b.error
                && a.errors.map(\.connection) == b.errors.map(\.connection) && a.errors.map(\.error) == b.errors.map(\.error)
        }

        public func hash(into hasher: inout Hasher) {
            hasher.combine(type)
            hasher.combine(title)
            hasher.combine(id)
            hasher.combine(state)
        }
    }

    public init(id: String, state: State, titles: Int, done: Int = 0, movies: Int = 0, shows: Int = 0, episodes: Int = 0, recordings: Int = 0,
                files: Int = 0, sizeBytes: Int64 = 0, failed: Int = 0, kept: Int = 0, items: [Item] = []) {
        self.id = id
        self.state = state
        self.titles = titles
        self.done = done
        self.movies = movies
        self.shows = shows
        self.episodes = episodes
        self.recordings = recordings
        self.files = files
        self.sizeBytes = sizeBytes
        self.failed = failed
        self.kept = kept
        self.items = items
    }

    public var isOver: Bool { state == .finished || state == .stopped }
}

/// Several titles at once on the server in use (API level 52). Methods throw
/// ``APIError``: `selection-too-large` (422) past 500, `undo-expired` (410)
/// for an Undo after its minute, `delete-running` (409) while another delete
/// runs, and `confirm-password` (403) for a delete away from home before the
/// password was entered again (``confirmPassword(_:)``).
@MainActor
public protocol BulkRepository: AnyObject {
    /// The server in use takes several titles at once.
    var available: Bool { get }

    /// One mark, hide or unhide for all of them, in one change on the server.
    func mark(_ action: BulkWatchAction, _ titles: BulkTitles) async throws -> BulkWatchResult

    /// Mark watched up to here: `episodeID` and every aired one before it in
    /// the show's numbered seasons. With `preview`, only the count. `showID`
    /// and `season` say which screens it touches.
    func markThrough(episodeID: Int, showID: Int, season: Int, preview: Bool) async throws -> BulkWatchResult

    /// Puts back what a mark changed, within its minute.
    func undoMark(_ token: String) async throws -> BulkUndoResult

    /// Adds several titles to a watchlist, in this order.
    func addToWatchlist(_ titles: [WatchlistTitle], listID: Int) async throws -> WatchlistBulkResult

    /// Puts a watchlist back as it was before the change.
    func undoWatchlist(_ token: String) async throws -> BulkUndoResult

    /// What deleting these would do (admins).
    func previewDelete(_ titles: BulkTitles) async throws -> BulkDeletePreview

    /// Starts deleting them in the background; the run as it starts. `check`
    /// is the preview's that the sheet showed, which the run keeps to:
    /// without a good one the server refuses (`delete-unchecked`, 428), and
    /// when that preview let nothing go it starts nothing (`delete-nothing`, 422).
    func startDelete(_ titles: BulkTitles, choices: BulkDeleteChoices, check: String?) async throws -> BulkDeleteRun

    /// The run going on, or the last one since the server started; nil when there is none.
    func deleteRun() async throws -> BulkDeleteRun?

    /// Stops the run after the title in hand.
    func stopDelete() async throws -> BulkDeleteRun?

    /// The password again, for an admin action away from home: good for ten minutes.
    func confirmPassword(_ password: String) async throws

    /// Yields when a delete of several moved on or ended (`delete.progress`,
    /// `delete.finished`), or when the event stream came back. Each call is a
    /// new listener; it ends when the task is cancelled.
    func deleteChanges() -> AsyncStream<Void>
}

/// Where the server takes no several at once (below API level 52, another
/// server's services, Apple TV's previews): nothing is offered.
@MainActor
public final class UnavailableBulk: BulkRepository {
    public init() {}
    static let refused = APIError(status: 404, message: "This server can’t act on several titles at once.")
    public var available: Bool { false }
    public func mark(_ action: BulkWatchAction, _ titles: BulkTitles) async throws -> BulkWatchResult { throw Self.refused }
    public func markThrough(episodeID: Int, showID: Int, season: Int, preview: Bool) async throws -> BulkWatchResult { throw Self.refused }
    public func undoMark(_ token: String) async throws -> BulkUndoResult { throw Self.refused }
    public func addToWatchlist(_ titles: [WatchlistTitle], listID: Int) async throws -> WatchlistBulkResult { throw Self.refused }
    public func undoWatchlist(_ token: String) async throws -> BulkUndoResult { throw Self.refused }
    public func previewDelete(_ titles: BulkTitles) async throws -> BulkDeletePreview { throw Self.refused }
    public func startDelete(_ titles: BulkTitles, choices: BulkDeleteChoices, check: String?) async throws -> BulkDeleteRun { throw Self.refused }
    public func deleteRun() async throws -> BulkDeleteRun? { nil }
    public func stopDelete() async throws -> BulkDeleteRun? { nil }
    public func confirmPassword(_ password: String) async throws { throw Self.refused }
    public func deleteChanges() -> AsyncStream<Void> { AsyncStream { _ in } }
}

/// The problem types the bulk routes answer with.
public enum BulkProblem {
    public static let tooLarge = "https://watchmy.media/problems/selection-too-large"
    public static let undoExpired = "https://watchmy.media/problems/undo-expired"
    public static let deleteRunning = "https://watchmy.media/problems/delete-running"
    /// 428: the server has no good check of what the delete keeps to (it
    /// restarted, or the check is used or old): check again first.
    public static let deleteUnchecked = "https://watchmy.media/problems/delete-unchecked"
    /// 422: the check the delete keeps to let nothing go. Nothing started.
    public static let deleteNothing = "https://watchmy.media/problems/delete-nothing"
    public static let confirmPassword = "https://watchmy.media/problems/confirm-password"
}

extension APIError {
    /// The server wants the password again before this admin action, away from home.
    public var wantsPassword: Bool { status == 403 && problemType == BulkProblem.confirmPassword }
    /// An Undo sent after its minute, or after a restart.
    public var undoExpired: Bool { status == 410 || problemType == BulkProblem.undoExpired }
    /// A delete of several the server has no good check for: check again.
    public var deleteUnchecked: Bool { problemType == BulkProblem.deleteUnchecked || (status == 428 && problemType == nil) }
    /// A delete of several whose check let nothing go.
    public var deleteNothing: Bool { problemType == BulkProblem.deleteNothing }
}
