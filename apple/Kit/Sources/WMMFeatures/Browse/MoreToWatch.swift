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
            cards.append(MoreToWatchCard(rowID: row.id, label: row.style == .live ? liveTitle : row.heading.title, title: title))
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
        /// Continue watching: resumes.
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

    public init(rowID: String, label: String, title: Title) {
        self.rowID = rowID
        self.label = label
        self.title = title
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

    /// What it is, in a line under the title: "S02 E04 · 23 min left",
    /// "S04 E01 · aired yesterday", "1 h 58 min · added today", "Released
    /// Nov 21, 2026 · 1 h 48 min", "7.1 KBAY · 18 min left".
    public func line(now: Date = .now) -> String {
        switch title {
        case .continuing(let item):
            return item.remainingLine
        case .episode(let episode):
            return [episodeCode(season: episode.season, episode: episode.episode), formatDay(episode.airDate, today: now).map { "aired \($0)" }]
                .compactMap { $0 }.joined(separator: " · ")
        case .item(let item):
            return Self.line(item, released: rowID == "recentlyReleased").joined(separator: " · ")
        case .channel(let channel):
            let place = "\(channel.number) \(channel.name)"
            guard let programme = channel.programme(at: now) else { return place }
            return "\(place) · \(liveTimeLeft(programme, now: now))"
        }
    }

    private static func line(_ item: BrowseItem, released: Bool) -> [String] {
        let rowLine = item.subtitle.flatMap { $0.isEmpty ? nil : $0 }
        switch item.kind {
        case .show:
            if let rowLine { return [rowLine] }
            if let new = item.newEpisodeCount, new > 0 { return [plural(new, "new episode")] }
            return [item.year.map(String.init), item.episodeCount.map { plural($0, "episode") }].compactMap { $0 }
        case .movie:
            let runtime = item.runtimeMin.map { formatDuration(ms: $0 * 60_000) }
            if released, let date = formatDate(item.releaseDate) { return ["Released \(date)", runtime].compactMap { $0 } }
            return [runtime, rowLine ?? item.year.map(String.init)].compactMap { $0 }
        case .unmatched:
            return [item.fileName ?? item.gridSubtitle].compactMap { $0 }
        }
    }

    /// "On now: The Evening Report, 7.1 KBAY · 18 min left".
    public func accessibilityLabel(now: Date = .now) -> String {
        "\(label): \(name(now: now)), \(line(now: now))"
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
