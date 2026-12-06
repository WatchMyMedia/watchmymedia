import Foundation
import WMMModel

/// More to watch, under the large card on Apple TV's Home: one card from
/// each row Home draws, in the person's order, so the first screen shows
/// what else is here and not only the title on the large card. Built from
/// the rows Home already has; it asks the server nothing. The Samsung, LG
/// and Android TV apps pick their cards by the same rule, and the three run
/// the same cases (`web/src/lib/moreToWatch.cases.json`).
///
/// From each row comes its first title not already on the screen: never the
/// large card's title, and a show or film an earlier card shows counts once,
/// whichever episode and on whichever server (by TMDB id), so that row
/// gives its next one. Only what can be watched gives a card: an episode
/// with a file the person hasn't watched, a show or film not finished
/// (watched, with nothing in progress; one being watched again counts),
/// never a file TMDB hasn't matched. Eight at most; the rows past that are
/// still a screen each below. Live TV gives its first channel only where
/// this TV draws its row. Each card is labelled with its row's name and
/// does what it does in its row.
public enum MoreToWatch {
    /// The strip's heading.
    public static let heading = "More to watch"
    /// No more cards than this, one a row.
    public static let most = 8

    /// The strip's cards.
    /// - Parameters:
    ///   - lead: the large card above it, whose title is never repeated.
    ///   - rows: every row Home has under the lead, in the person's order
    ///     (``HomeData/moreToWatchRows``), empty ones and Live TV's too.
    ///   - live: Live TV's card, its first channel, where this TV draws its
    ///     row; nil where it doesn't, or before the channels arrive.
    ///   - liveTitle: Live TV's row's name (``liveRowTitle(_:)``).
    ///   - before: the strip last time (``Strip``), which keeps its cards
    ///     where they are while Home's rows stay as they were.
    public static func cards(lead: HomeLead?, rows: [ScreenRow], live: LiveChannel? = nil, liveTitle: String = liveOnNowTitle,
                             before: Strip? = nil) -> [MoreToWatchCard] {
        var shown = lead?.titleKeys(in: rows) ?? []
        var cards: [MoreToWatchCard] = []
        for (row, kept) in walk(rows, before: before) {
            guard cards.count < most else { break }
            guard let title = firstTitle(in: row, live: live, keeping: kept, notIn: shown) else { continue }
            shown.formUnion(title.keys)
            cards.append(MoreToWatchCard(row: row, label: row.style == .live ? liveTitle : row.heading.title, title: title))
        }
        return cards
    }

    /// The strip as it was: every row id Home had, in order, and each card's
    /// row and title. While Home has the same rows in the same order, the
    /// strip's cards come first, in their order, each keeping its title
    /// while its row still has it and it isn't on screen already; the other
    /// rows follow in the person's order, so a row that fills in later (Live
    /// TV once its channels arrive, a row another server fills) joins at the
    /// end and nothing moves under the person's eyes. When the rows or their
    /// order changed (Edit rows moved, hid or added one; Continue watching
    /// came back), the strip starts again in the person's order, as on a
    /// fresh Home.
    public struct Strip: Hashable, Sendable {
        /// A card's row, and its title by ``MoreToWatchCard/Title/keys``.
        struct Card: Hashable, Sendable {
            var row: String
            var title: Set<String>
        }

        /// Home's rows, by id, in the person's order.
        var rows: [String]
        var cards: [Card]

        /// After drawing `cards` from `rows`.
        public init(rows: [ScreenRow], cards: [MoreToWatchCard]) {
            self.init(rowIDs: rows.map(\.id), cards: cards.map { Card(row: $0.rowID, title: $0.title.keys) })
        }

        init(rowIDs: [String], cards: [Card]) {
            rows = rowIDs
            self.cards = cards
        }
    }

    /// The rows in the order the strip takes them, each with the title its
    /// card had last time, if it had one and the rows are as they were.
    private static func walk(_ rows: [ScreenRow], before: Strip?) -> [(ScreenRow, kept: Set<String>?)] {
        guard let before, before.rows == rows.map(\.id) else { return rows.map { ($0, nil) } }
        let byID = Dictionary(rows.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        var seen: Set<String> = []
        let kept: [(ScreenRow, kept: Set<String>?)] = before.cards.compactMap { card in
            guard seen.insert(card.row).inserted, let row = byID[card.row] else { return nil }
            return (row, card.title)
        }
        return kept + rows.filter { !seen.contains($0.id) }.map { ($0, nil) }
    }

    /// The row's title that can be watched and isn't on the screen yet: the
    /// one its card had (`kept`) while the row still has it, else its first.
    private static func firstTitle(in row: ScreenRow, live: LiveChannel?, keeping kept: Set<String>?, notIn shown: Set<String>) -> MoreToWatchCard.Title? {
        let candidates = watchable(row, live: live).filter { $0.keys.isDisjoint(with: shown) }
        if let kept, let same = candidates.first(where: { !$0.keys.isDisjoint(with: kept) }) { return same }
        return candidates.first
    }

    /// What the row has that can be watched from here.
    private static func watchable(_ row: ScreenRow, live: LiveChannel?) -> [MoreToWatchCard.Title] {
        switch row.style {
        case .continue: row.continueItems.map(MoreToWatchCard.Title.continuing)
        case .episode: row.episodes.filter { $0.hasFile && !$0.watched }.map(MoreToWatchCard.Title.episode)
        case .poster, .wide: row.items.filter { $0.kind != .unmatched && !$0.finished }.map(MoreToWatchCard.Title.item)
        case .live: live.map { [.channel($0)] } ?? []
        }
    }
}

extension BrowseItem {
    /// Watched, with nothing in progress: a film watched again is partway through.
    var finished: Bool { watched && (progress ?? 0) == 0 }
}

/// One card in More to watch: the row it came from, its name on the card,
/// and the title, which does on Select, Play/Pause and a long press what its
/// card does in the row.
public struct MoreToWatchCard: Hashable, Sendable, Identifiable {
    public enum Title: Hashable, Sendable {
        /// Continue watching: resumes, or plays the next episode from the start.
        case continuing(ContinueItem)
        /// A show or film: opens what its card in the row opens.
        case item(BrowseItem)
        /// Recently aired: opens the episode on its show.
        case episode(EpisodeCard)
        /// Live TV: watches the channel.
        case channel(LiveChannel)
    }

    /// The row's id: `continue`, `live`, `recentlyAddedShows`, `list:4`…
    public let rowID: String
    /// The row's name, on the card: "Continue watching", "On now", "Recently added", a list's name.
    public let label: String
    public let title: Title
    /// What the card's row is of, which says what its line says.
    private let row: RowKind

    /// A row whose cards say "added …" (Recently added, or one that sorts
    /// its library by date added), "Out …" (Recently released, or by
    /// release date), the year first (a list's), or none of these.
    private enum RowKind: Hashable, Sendable {
        case additions, releases, list, other
    }

    public init(row: ScreenRow, label: String, title: Title) {
        rowID = row.id
        self.label = label
        self.title = title
        let sort: ItemSort? = if case .library(_, let sort, _, _, _) = row.seeAll { sort } else { nil }
        self.row = if row.isList {
            .list
        } else if ["recentlyAddedShows", "recentlyAddedMovies", "recentlyAdded"].contains(row.id) || sort == .added {
            .additions
        } else if row.id == "recentlyReleased" || sort == .released {
            .releases
        } else {
            .other
        }
    }

    /// One card a row, so the row and the title name it.
    public var id: String { "\(rowID):\(title.cardKey)" }

    /// A live programme's card: its label has the red dot.
    public var live: Bool { if case .channel = title { true } else { false } }

    /// The title under the card: the show or film, or what is on the channel now.
    public func name(now: Date = .now) -> String {
        switch title {
        case .continuing(let item): item.title
        case .item(let item): item.title
        case .episode(let episode): episode.showTitle
        case .channel(let channel): channel.programme(at: now)?.title ?? channel.name
        }
    }

    /// What it is, in a line under the title, as the other TV apps word it:
    /// "S02 E04 · 12 min left · ends 8:24 PM", "Next · S02 E05 · 51 min",
    /// "S04 E01 · aired yesterday ·
    /// 48 min", "2 new episodes · added today", "S03 E07 · added Nov 12",
    /// "1 h 58 min · added Tuesday", "Out Nov 21 · 1 h 48 min", "2024 · 1 h
    /// 41 min" and "2019 · 3 seasons" from a list, "7.1 KBAY · 18 min left".
    /// A title on another server says so after it (``HomeModel/line(of:now:)``).
    public func line(now: Date = .now, clock: LiveClock = .device) -> String {
        let parts: [String?]
        switch title {
        case .continuing(let item) where item.next:
            // "Next · S02 E05 · 51 min", as its card in the row says it.
            parts = [item.remainingLine]
        case .continuing(let item):
            let code = item.kind == .episode ? item.season.flatMap { season in item.episode.map { episodeCode(season: season, episode: $0) } } : nil
            parts = [code, leftAndEndsLine(remainingMs: item.remainingMs, now: now, clock: clock)]
        case .episode(let episode):
            parts = [episodeCode(season: episode.season, episode: episode.episode),
                     formatDay(episode.airDate, today: now, calendar: clock.calendar).map { "aired \($0)" }, runtime(episode.runtimeMin)]
        case .item(let item):
            parts = itemLine(item, now: now, clock: clock)
        case .channel(let channel):
            let place = "\(channel.number) \(channel.name)"
            parts = [place, channel.programme(at: now).map { liveTimeLeft($0, now: now) }]
        }
        return parts.compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func itemLine(_ item: BrowseItem, now: Date, clock: LiveClock) -> [String?] {
        let added = row == .additions ? item.addedAt.map { "added \(formatAddedDay($0, today: now, calendar: clock.calendar, locale: clock.locale))" } : nil
        switch item.kind {
        case .show:
            if row == .list { return [item.year.map(String.init), item.seasonCount.map { plural($0, "season") }] }
            // New episodes, else the card's own line ("S03E07", "Season 1", "6 episodes"), the code spaced.
            let what = item.newEpisodeCount.flatMap { $0 > 0 ? plural($0, "new episode") : nil }
                ?? item.subtitle.flatMap { $0.isEmpty ? nil : Self.spacedCode($0) }
            if what == nil && added == nil { return [item.year.map(String.init), item.episodeCount.map { plural($0, "episode") }] }
            return [what, added]
        case .movie:
            if row == .list { return [item.year.map(String.init), runtime(item.runtimeMin)] }
            if row == .releases, let day = formatMonthDay(item.releaseDate, calendar: clock.calendar, locale: clock.locale) {
                return ["Out \(day)", runtime(item.runtimeMin)]
            }
            return [runtime(item.runtimeMin), added ?? item.year.map(String.init)]
        case .unmatched:
            return [item.fileName ?? item.gridSubtitle]
        }
    }

    /// "S03E07" as the apps write a code, "S03 E07"; any other line as it is.
    private static func spacedCode(_ line: String) -> String {
        line.replacingOccurrences(of: #"^(S\d+)(E\d+)$"#, with: "$1 $2", options: .regularExpression)
    }

    private func runtime(_ minutes: Int?) -> String? {
        minutes.flatMap { $0 > 0 ? formatDuration(ms: $0 * 60_000) : nil }
    }

    /// Spoken, with its whole line: "On now: The Evening Report, 7.1 KBAY · 18 min left".
    public func accessibilityLabel(line: String, now: Date = .now) -> String {
        "\(label): \(name(now: now)), \(line)"
    }
}

extension HomeModel {
    /// A More to watch card's line, ending for a title on another server
    /// with the words its card in the row has (``whereLine(row:card:)``):
    /// "S02 E04 · 12 min left · ends 8:24 PM · from Cabin", "1 h 58 min ·
    /// added today · On Cabin".
    public func line(of card: MoreToWatchCard, now: Date = .now) -> String {
        [card.line(now: now), whereLine(of: card)].compactMap { $0 }.joined(separator: " · ")
    }

    private func whereLine(of card: MoreToWatchCard) -> String? {
        switch card.title {
        case .continuing(let item): whereLine(item)
        case .item(let item): whereLine(item)
        case .episode(let episode): whereLine(episode)
        case .channel: nil
        }
    }
}

extension MoreToWatchCard.Title {
    /// Its card's key in its row (``ContinueItem/cardKey``, ``BrowseItem/cardID``, ``EpisodeCard/cardKey``).
    var cardKey: String {
        switch self {
        case .continuing(let item): item.cardKey
        case .item(let item): item.cardID
        case .episode(let episode): episode.cardKey
        case .channel(let channel): "channel-\(channel.id)"
        }
    }

    /// The show or film it is, by id on its server and by TMDB id, so the
    /// same title in two rows (or on two servers) counts once. A channel is no title.
    var keys: Set<String> {
        switch self {
        case .continuing(let item):
            return titleIdentity(kind: item.kind == .movie ? "movie" : "show", id: item.kind == .movie ? item.movieID : item.showID,
                                 tmdbID: item.tmdbID, server: item.server)
        case .item(let item):
            return titleIdentity(kind: item.kind.rawValue, id: item.id, tmdbID: item.kind == .unmatched ? nil : item.tmdbID, server: item.server)
        case .episode(let episode):
            return titleIdentity(kind: "show", id: episode.showID, tmdbID: episode.showTMDBID, server: episode.server)
        case .channel:
            return []
        }
    }
}

extension HomeLead {
    /// The large card's title, which More to watch never repeats. The
    /// server's pick carries no TMDB id: it takes its title's, from a card
    /// of it on this server in `rows`, so the same title from another
    /// server isn't repeated either.
    func titleKeys(in rows: [ScreenRow]) -> Set<String> {
        switch self {
        case .resume(let item):
            return MoreToWatchCard.Title.continuing(item).keys
        case .pick(let hero):
            let kind = hero.kind == .movie ? "movie" : "show"
            let id = hero.kind == .movie ? hero.movieID : hero.showID
            return titleIdentity(kind: kind, id: id, tmdbID: id.flatMap { Self.tmdbID(kind: kind, id: $0, in: rows) }, server: nil)
        }
    }

    /// The TMDB id of the title `kind` `id` on this server, from the first card of it in `rows`.
    private static func tmdbID(kind: String, id: Int, in rows: [ScreenRow]) -> Int? {
        for row in rows {
            let found: Int?? = switch row.style {
            case .continue:
                row.continueItems.first { $0.server == nil && ($0.kind == .movie ? "movie" : "show") == kind && ($0.kind == .movie ? $0.movieID : $0.showID) == id }.map(\.tmdbID)
            case .episode:
                kind == "show" ? row.episodes.first { $0.server == nil && $0.showID == id }.map(\.showTMDBID) : nil
            case .poster, .wide:
                row.items.first { $0.server == nil && $0.kind.rawValue == kind && $0.id == id }.map(\.tmdbID)
            case .live:
                nil
            }
            if let found, let tmdbID = found { return tmdbID }
        }
        return nil
    }
}

/// "show-12", "show-12@srv-cabin" and "tmdb-show-1399": a title by its id on
/// its server, and by TMDB id across servers.
func titleIdentity(kind: String, id: Int?, tmdbID: Int?, server: String?) -> Set<String> {
    var keys: Set<String> = []
    if let id { keys.insert("\(kind)-\(id)" + (server.map { "@\($0)" } ?? "")) }
    if let tmdbID { keys.insert("tmdb-\(kind)-\(tmdbID)") }
    return keys
}
