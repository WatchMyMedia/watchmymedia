import Foundation
import WMMModel

/// More to watch, under the large card on Apple TV's Home: one card from
/// each row Home draws, in the person's order, so the first screen shows
/// what else is here and not only the title on the large card. Built from
/// the rows Home already has; it asks the server nothing.
///
/// From each row comes its first card not already on the screen: never the
/// large card's title, and a show or film an earlier card shows counts once,
/// whichever episode, so that row gives its next one. A title the person
/// has finished, and an episode that isn't in the library, give nothing.
/// Eight at most; the rows past that are still a screen each below. Hidden
/// rows aren't drawn, so they give nothing, and Live TV gives its first
/// channel only where this TV draws its row. Each card is labelled with its
/// row's name and does what it does in its row.
public enum MoreToWatch {
    /// The strip's heading.
    public static let heading = "More to watch"
    /// No more cards than this, one a row.
    public static let most = 8

    /// The strip's cards.
    /// - Parameters:
    ///   - lead: the large card above it, whose title is never repeated.
    ///   - rows: the rows Home draws under the lead, in the person's order
    ///     (``HomeLead/split(_:hero:)``'s), Live TV's only where it is drawn.
    ///   - channels: Live TV's channels as its row shows them; the first is its card.
    ///   - liveTitle: Live TV's row's name: "On now" with listings, else "Live TV".
    ///   - places: where the strip's cards were last time (``Places``).
    public static func cards(lead: HomeLead?, rows: [ScreenRow], channels: [LiveChannel] = [], liveTitle: String = liveOnNowTitle,
                             after places: Places = Places()) -> [MoreToWatchCard] {
        var shown = lead?.titleKeys ?? []
        var cards: [MoreToWatchCard] = []
        for row in places.walk(rows) {
            guard cards.count < most else { break }
            guard let title = firstTitle(in: row, channels: channels, notIn: shown) else { continue }
            shown.formUnion(title.keys)
            cards.append(MoreToWatchCard(rowID: row.id, label: row.style == .live ? liveTitle : row.heading.title, title: title))
        }
        return cards
    }

    /// Where the strip's cards were, so the next look keeps them there: the
    /// rows that gave a card keep their places, and a row that gives its
    /// first card later (Live TV once its channels arrive, a row another
    /// server fills) joins at the end, so nothing moves under the person's
    /// eyes. Rows the person has put in another order since walk in that
    /// order, as on a fresh Home.
    public struct Places: Hashable, Sendable {
        /// Home's rows last time, by id, in the person's order.
        var rows: [String]
        /// The rows that gave the strip a card, in the strip's order.
        var strip: [String]

        public init() {
            rows = []
            strip = []
        }

        /// After drawing `cards` from `rows`.
        public init(rows: [ScreenRow], cards: [MoreToWatchCard]) {
            self.rows = rows.map(\.id)
            strip = cards.map(\.rowID)
        }

        /// The rows in the order the strip walks them.
        func walk(_ rows: [ScreenRow]) -> [ScreenRow] {
            let ids = rows.map(\.id)
            let before = Set(self.rows)
            // Rows that were there before and are now in another order: Edit rows moved them.
            let moved = self.rows.filter(Set(ids).contains) != ids.filter(before.contains)
            let kept = strip.filter(Set(ids).contains)
            guard !moved, !kept.isEmpty else { return rows }
            let byID = Dictionary(rows.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
            return kept.compactMap { byID[$0] } + rows.filter { !kept.contains($0.id) }
        }
    }

    /// The row's first title that can be watched and isn't on the screen yet.
    private static func firstTitle(in row: ScreenRow, channels: [LiveChannel], notIn shown: Set<String>) -> MoreToWatchCard.Title? {
        let candidates: [MoreToWatchCard.Title] = switch row.style {
        case .continue: row.continueItems.map(MoreToWatchCard.Title.continuing)
        case .episode: row.episodes.filter { $0.hasFile && !$0.watched }.map(MoreToWatchCard.Title.episode)
        case .poster, .wide: row.items.filter { !$0.watched }.map(MoreToWatchCard.Title.item)
        case .live: Array(channels.prefix(1)).map(MoreToWatchCard.Title.channel)
        }
        return candidates.first { $0.keys.isDisjoint(with: shown) }
    }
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

    /// The picture's path on its server: a still or a backdrop, never a poster
    /// (the cards are 16:9). Live TV draws its programme's picture itself.
    public var picturePath: String? {
        switch title {
        case .continuing(let item): item.stillPath ?? item.backdropPath
        case .item(let item): item.backdropPath
        case .episode(let episode): episode.stillPath ?? episode.showBackdropPath
        case .channel: nil
        }
    }

    /// The server the picture is on, when that isn't the one in use.
    public var server: String? {
        switch title {
        case .continuing(let item): item.server
        case .item(let item): item.server
        case .episode(let episode): episode.server
        case .channel: nil
        }
    }

    /// How far along, for Continue watching's bar.
    public var progress: Double? {
        if case .continuing(let item) = title { return item.progress }
        return nil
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
            let kind = item.kind == .movie ? "movie" : "show"
            let id = item.kind == .movie ? item.movieID : item.showID
            return titleIdentity(kind: kind, id: id, tmdbID: item.tmdbID, server: item.server)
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
    /// The large card's title, which More to watch never repeats.
    var titleKeys: Set<String> {
        switch self {
        case .resume(let item):
            MoreToWatchCard.Title.continuing(item).keys
        case .pick(let hero):
            hero.kind == .movie
                ? titleIdentity(kind: "movie", id: hero.movieID, tmdbID: nil, server: nil)
                : titleIdentity(kind: "show", id: hero.showID, tmdbID: nil, server: nil)
        }
    }
}

/// "show-12", "show-12@srv-cabin" and "tmdb-show-1399": a title by its id on
/// its server, and by TMDB id across servers.
private func titleIdentity(kind: String, id: Int?, tmdbID: Int?, server: String?) -> Set<String> {
    var keys: Set<String> = []
    if let id { keys.insert("\(kind)-\(id)" + (server.map { "@\($0)" } ?? "")) }
    if let tmdbID { keys.insert("tmdb-\(kind)-\(tmdbID)") }
    return keys
}
