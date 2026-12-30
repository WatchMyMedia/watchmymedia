import Foundation
import Observation
import WMMModel

/// Several titles ticked on one page, and what can be done to all of them
/// at once (API level 52): a library grid's movies or shows, or a show's
/// episodes. The page tells it what it lists; it keeps the rules of
/// ``Selection`` and sends one call for each action.
///
/// An action keeps the selection, so another can follow; only a confirmed
/// delete ends it. Titles on another server are left out of every action
/// and counted.
@MainActor
@Observable
public final class TitleSelection {
    /// A message with Undo, shown for a few seconds after a mark, a Remove
    /// from Continue watching or an add to a watchlist.
    public struct UndoNote: Hashable, Identifiable, Sendable {
        public enum Kind: Hashable, Sendable { case mark, watchlist }
        public let id: Int
        public let text: String
        public let kind: Kind
        public let token: String?
        /// The picture beside it: a check for a mark, the watchlist's for a save.
        public var systemImage: String { kind == .watchlist ? Symbol.watchlist.name : Symbol.watched.name }
    }

    /// How long the Undo shows.
    public static let undoTime: Duration = .seconds(6)

    /// Selecting: the circles show and the actions replace the page's own.
    public private(set) var active = false
    public private(set) var picked = Selection<String>()
    public private(set) var busy = false
    public private(set) var undo: UndoNote?
    public var message: String?
    /// Add to watchlist… asks which, when the person has more than one.
    public var choosingWatchlist: [Watchlist]?
    /// The delete sheet, while it is open.
    public var deleting: BulkDeleteModel?
    /// The download sheet, while it is open.
    public var downloading: SeasonDownloadModel?

    private var titles: [String: SelectedTitle] = [:]
    @ObservationIgnored private let bulk: any BulkRepository
    @ObservationIgnored private let watchlists: (any WatchlistsRepository)?
    @ObservationIgnored private let downloads: (any DownloadRepository)?
    @ObservationIgnored private let library: (any LibraryRepository)?
    @ObservationIgnored private let admin: @MainActor () -> Bool
    @ObservationIgnored private let session: @MainActor () -> String?
    @ObservationIgnored private let device: String
    @ObservationIgnored private let sleep: @MainActor (Duration) async -> Void
    @ObservationIgnored private let runs: BulkDeleteRuns?
    @ObservationIgnored private var undoCount = 0
    /// Runs after a delete is confirmed, so the page can draw what is going.
    @ObservationIgnored public var onDeleteStarted: (@MainActor (BulkDeleteRun) -> Void)?

    /// - Parameters:
    ///   - downloads: where this device downloads; nil (Apple TV) offers no Download.
    ///   - library: fetches a movie's file for Download.
    ///   - admin: whether Delete is offered.
    ///   - session: the account and server, so a download sheet doesn't carry over a switch.
    ///   - runs: the app's delete runs, told when one starts here.
    ///   - sleep: waits out the Undo; tests pass their own.
    public init(bulk: any BulkRepository, watchlists: (any WatchlistsRepository)? = nil, downloads: (any DownloadRepository)? = nil, library: (any LibraryRepository)? = nil,
                admin: @escaping @MainActor () -> Bool = { false }, session: @escaping @MainActor () -> String? = { nil }, device: String = "iPhone",
                runs: BulkDeleteRuns? = nil, sleep: @escaping @MainActor (Duration) async -> Void = { try? await Task.sleep(for: $0) }) {
        self.bulk = bulk
        self.watchlists = watchlists
        self.downloads = downloads
        self.library = library
        self.admin = admin
        self.session = session
        self.device = device
        self.runs = runs
        self.sleep = sleep
    }

    /// The server takes several at once: Select is offered.
    public var available: Bool { bulk.available }

    // MARK: Ticking

    /// Starts selecting, with `key` ticked when it came from a title's own menu.
    public func start(with key: String? = nil, _ title: SelectedTitle? = nil) {
        active = true
        if let key, let title { tick(key, title) }
    }

    /// Cancel: the circles go and nothing stays ticked.
    public func cancel() {
        active = false
        picked.clear()
        titles = [:]
        choosingWatchlist = nil
    }

    public func isPicked(_ key: String) -> Bool { picked.contains(key) }

    /// A press on a title while selecting.
    public func tick(_ key: String, _ title: SelectedTitle) {
        titles[key] = title
        picked.tick(key)
        if !picked.contains(key) { titles[key] = nil }
    }

    /// Shift and a click: everything from the last title ticked by itself.
    public func extend(to key: String, in listed: [(key: String, title: SelectedTitle)]) {
        for entry in listed { titles[entry.key] = titles[entry.key] ?? entry.title }
        picked.extend(to: key, in: listed.map(\.key))
    }

    /// Select all: what the page lists, up to 500.
    public func selectAll(_ listed: [(key: String, title: SelectedTitle)]) {
        for entry in listed { titles[entry.key] = titles[entry.key] ?? entry.title }
        picked.selectAll(listed.map(\.key))
    }

    /// Unticks these, as a season's Deselect all does.
    public func deselect(_ keys: [String]) {
        picked.remove(keys)
    }

    public func allSelected(_ keys: [String]) -> Bool { !keys.isEmpty && picked.allSelected(keys) }

    /// The page lists these now: what it no longer lists leaves the
    /// selection, and what it lists keeps its latest state (a mark drawn).
    public func keep(_ listed: [(key: String, title: SelectedTitle)]) {
        guard active else { return }
        var fresh: [String: SelectedTitle] = [:]
        for entry in listed where picked.contains(entry.key) { fresh[entry.key] = entry.title }
        picked.keep(fresh.keys)
        titles = fresh
    }

    // MARK: What it says

    /// "3 selected", or "500 is the most at once" when a tick was refused.
    public var countLine: String { picked.full ? BulkWords.full : BulkWords.selected(picked.count) }
    public var count: Int { picked.count }

    /// What is ticked, in the order it was ticked.
    public var selected: [SelectedTitle] { picked.keys.compactMap { titles[$0] } }

    /// What is ticked on the server in use, which every action takes.
    private var here: [SelectedTitle] { selected.filter { $0.server == nil } }

    /// Ticked on other servers, which actions leave out.
    public var otherServers: Int { selected.count - here.count }

    public var offers: BulkOffers {
        BulkOffers(here, admin: admin(), downloads: downloads?.canDownload == true)
    }

    /// The first action marks watched: nothing is ticked yet, or not all of it is watched.
    public var marksWatched: Bool { here.isEmpty || offers.markWatched }
    /// The first action's words: Mark watched, or Mark unwatched when all are watched.
    public var markLabel: String { marksWatched ? "Mark watched" : "Mark unwatched" }
    public var canAct: Bool { !busy && !here.isEmpty }

    // MARK: Actions

    /// Mark watched, or Mark unwatched when everything ticked is.
    public func mark() async {
        await send(offers.markWatched ? .watched : .unwatched)
    }

    /// Remove from Continue watching, which keeps each place.
    public func removeFromContinue() async {
        await send(.hide)
    }

    private func send(_ action: BulkWatchAction) async {
        let titles = here
        guard !titles.isEmpty, !busy else { return }
        busy = true
        defer { busy = false }
        do {
            let result = try await bulk.mark(action, titles.bulkTitles)
            var text = BulkWords.marked(action, result, titles: titles)
            if let left = BulkWords.leftOut(otherServers) { text += ". \(left)" }
            show(text, kind: .mark, token: result.undo)
            if action != .hide { redraw(watched: action == .watched) }
        } catch {
            message = error.displayMessage
        }
    }

    /// What is ticked is drawn as the mark leaves it, until the page loads again.
    private func redraw(watched: Bool) {
        for (key, title) in titles where title.server == nil {
            var copy = title
            copy.watched = watched
            if watched { copy.partway = false }
            titles[key] = copy
        }
    }

    /// Add to watchlist…: straight to the only one, else the person chooses.
    public func addToWatchlist() async {
        guard let watchlists, !busy else { return }
        do {
            let lists = try await watchlists.watchlists(containing: nil).items
            if lists.count == 1, let only = lists.first {
                await addToWatchlist(only.id)
            } else if lists.isEmpty {
                // The first save makes Watchlist, as one title's press does.
                let made = try await watchlists.create(name: WatchlistWords.firstName)
                await addToWatchlist(made.id)
            } else {
                choosingWatchlist = lists
            }
        } catch {
            message = error.displayMessage
        }
    }

    public func addToWatchlist(_ id: Int) async {
        choosingWatchlist = nil
        let titles = here.compactMap(\.watchlistTitle)
        guard !titles.isEmpty, !busy else { return }
        busy = true
        defer { busy = false }
        do {
            let result = try await bulk.addToWatchlist(titles, listID: id)
            show(BulkWords.watchlist(result), kind: .watchlist, token: result.undo)
        } catch {
            message = error.displayMessage
        }
    }

    /// The Undo's press: puts back what the action changed.
    public func undoLast() async {
        guard let note = undo, let token = note.token else { return }
        undo = nil
        do {
            let result = note.kind == .watchlist ? try await bulk.undoWatchlist(token) : try await bulk.undoMark(token)
            if let words = BulkWords.undone(result) { message = words }
        } catch let error as APIError where error.undoExpired {
            message = BulkWords.tooLateToUndo
        } catch {
            message = error.displayMessage
        }
    }

    private func show(_ text: String, kind: UndoNote.Kind, token: String?) {
        undoCount += 1
        let note = UndoNote(id: undoCount, text: text, kind: kind, token: token)
        undo = note
        Task { [weak self, sleep] in
            await sleep(Self.undoTime)
            if self?.undo?.id == note.id { self?.undo = nil }
        }
    }

    /// Download: the ticked episodes' and movies' files, in one sheet.
    public func download() async {
        guard let downloads, downloads.canDownload else { return }
        let titles = here.filter { $0.kind != .show }
        var items: [SeasonDownloadModel.Item] = []
        busy = true
        defer { busy = false }
        for title in titles {
            if title.kind == .episode {
                items.append(.init(fileID: title.fileID, episodeID: title.id))
            } else if let fileID = title.fileID {
                items.append(.init(fileID: fileID, movieID: title.id))
            } else if let library {
                // A card doesn't carry its file: the movie's page does.
                let fileID = try? await library.movie(id: title.id).versions.first?.fileID
                items.append(.init(fileID: fileID, movieID: title.id))
            }
        }
        guard !items.isEmpty else { return }
        let shows = Set(titles.compactMap(\.showTitle))
        downloading = SeasonDownloadModel(downloads: downloads, items: items, title: shows.count == 1 ? shows.first : nil, device: device, session: session)
    }

    /// Delete…: the sheet that says what goes, and asks once for all.
    public func askDelete(away: Bool, account: String?) {
        let titles = here.filter { $0.kind != .show }
        guard !titles.isEmpty, admin() else { return }
        let model = BulkDeleteModel(bulk: bulk, titles: titles, away: away, account: account, leftOut: otherServers)
        model.onStarted = { [weak self] run in
            guard let self else { return }
            self.deleting = nil
            self.runs?.started(run)
            self.onDeleteStarted?(run)
            // On a phone a confirmed delete ends the mode; the run's line takes the bar's place.
            self.cancel()
        }
        deleting = model
    }
}
