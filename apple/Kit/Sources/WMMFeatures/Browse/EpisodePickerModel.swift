import Foundation
import Observation
import WMMModel

/// Select episodes…: a show's episodes with a file, a season a tab, to tick
/// across seasons and act on at once (API level 52). The selection lasts
/// across the tabs; each tab says how many of it are ticked.
@MainActor
@Observable
public final class EpisodePickerModel: Identifiable {
    public let id = UUID()
    public let showID: Int
    public let showTitle: String
    /// Each season with episodes on disk, in the tabs' order (specials last).
    public private(set) var seasons: Loadable<[SeasonDetail]> = .loading
    /// The season whose tab is chosen.
    public var tab: Int
    public let selection: TitleSelection

    @ObservationIgnored private let library: any LibraryRepository
    @ObservationIgnored private let numbers: [Int]

    public init(library: any LibraryRepository, selection: TitleSelection, show: ShowDetail, season: Int?) {
        self.library = library
        self.selection = selection
        showID = show.id
        showTitle = show.title
        let numbers = show.tabSeasons.filter { $0.availableCount > 0 }.map(\.number)
        self.numbers = numbers
        tab = season.flatMap { numbers.contains($0) ? $0 : nil } ?? numbers.first ?? 1
    }

    public var tabs: [Int] { numbers }

    /// Loads every season with a file, then again whenever a mark or delete changes them, until cancelled.
    public func run() async {
        selection.start()
        await load()
        for await change in library.libraryChanges() {
            if touches(change) { await load() }
        }
    }

    private func touches(_ change: LibraryChange) -> Bool {
        switch change {
        case .markedShow(let id, _, _): id == showID
        case .watched(.episode, let ids, _): ids.contains { id in all.contains { $0.id == id } }
        case .watched(.movie, _, _), .scan, .scores: false
        case .library, .unknown: true
        }
    }

    public func load() async {
        do {
            var loaded: [SeasonDetail] = []
            for number in numbers {
                var season = try await library.season(showID: showID, number: number)
                season.episodes = season.episodes.filter(\.hasFile)
                if !season.episodes.isEmpty { loaded.append(season) }
            }
            seasons = .loaded(loaded)
            selection.keep(all.map { (Self.key($0), title($0)) })
        } catch {
            if seasons.value == nil { seasons = .failed(error.displayMessage) }
        }
    }

    static func key(_ episode: EpisodeDetail) -> String { "e\(episode.id)" }

    private func title(_ episode: EpisodeDetail) -> SelectedTitle { SelectedTitle(episode, showID: showID, showTitle: showTitle) }

    private var all: [EpisodeDetail] { (seasons.value ?? []).flatMap(\.episodes) }

    /// The chosen tab's episodes.
    public var episodes: [EpisodeDetail] {
        seasons.value?.first { $0.season.number == tab }?.episodes ?? []
    }

    public func episodes(in season: Int) -> [EpisodeDetail] {
        seasons.value?.first { $0.season.number == season }?.episodes ?? []
    }

    // MARK: Ticking

    public func isPicked(_ episode: EpisodeDetail) -> Bool { selection.isPicked(Self.key(episode)) }

    public func toggle(_ episode: EpisodeDetail) { selection.tick(Self.key(episode), title(episode)) }

    /// Shift and a click (iPad): the episodes between, in the tab's order.
    public func extend(to episode: EpisodeDetail) {
        selection.extend(to: Self.key(episode), in: episodes.map { (Self.key($0), title($0)) })
    }

    /// Select all of the tab's season, or Deselect all once it is all ticked.
    public func toggleSeason() {
        let keys = episodes.map(Self.key)
        if seasonAllPicked {
            selection.deselect(keys)
        } else {
            selection.selectAll(episodes.map { (Self.key($0), title($0)) })
        }
    }

    /// Command-A: every episode listed, across the tabs.
    public func selectAll() {
        selection.selectAll(all.map { (Self.key($0), title($0)) })
    }

    public var seasonAllPicked: Bool { selection.allSelected(episodes.map(Self.key)) }

    // MARK: What it says

    public func picked(in season: Int) -> Int { episodes(in: season).count { isPicked($0) } }

    /// "14 selected in 2 seasons", or "500 is the most at once".
    public var countLine: String {
        if selection.picked.full { return BulkWords.full }
        let seasons = tabs.count { picked(in: $0) > 0 }
        return BulkWords.selected(selection.count, seasons: seasons)
    }

    public func tabName(_ season: Int) -> String { BulkWords.seasonName(season) }

    /// "Select all of Season 2", or "Deselect all of Season 2".
    public var seasonButton: String { seasonAllPicked ? BulkWords.deselectAll(season: tab) : BulkWords.selectAll(season: tab) }

    /// "6 of 10", beside it.
    public var seasonCount: String { BulkWords.of(picked(in: tab), episodes.count) }

    /// Under an episode's title: "Oct 14 · 52 min".
    public func line(_ episode: EpisodeDetail) -> String {
        [formatMonthDay(episode.airDate), episode.runtimeMin.map { "\($0) min" }].compactMap { $0 }.joined(separator: " · ")
    }

    /// At the row's end: "Watched", "26 min left", or nothing.
    public func state(_ episode: EpisodeDetail) -> String? {
        if episode.watched { return "Watched" }
        if let watch = episode.watch, watch.resumable { return formatRemaining(ms: watch.remainingMs) }
        return nil
    }

    /// "S2 E6 · The Long Dark", for VoiceOver.
    public func name(_ episode: EpisodeDetail) -> String {
        episodeCodeAndTitle(season: episode.season, episode: episode.number, title: episode.title)
    }
}
