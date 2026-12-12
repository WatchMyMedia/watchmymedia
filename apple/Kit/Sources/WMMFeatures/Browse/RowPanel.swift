import Foundation
import WMMModel

// Home one row a screen on Apple TV and iPad: every row
// after the first fills a screen, and the row's current card (the focused
// one on TV, the leading one on iPad) fills the top with its picture and a
// panel. The panel's words are decided here, by the row and its style, so
// both apps say the same and the wording is tested. A card's words follow its
// row, not its shape: a row of titles says the same as posters or wide cards.

/// What the panel above a row says about the row's current card, and what it does.
public struct RowPanel: Hashable, Sendable {
    /// What a panel button, or Select on TV, does.
    public enum Action: Hashable, Sendable {
        /// The card's own opening: its page, or an unmatched film's file.
        case open(BrowseItem)
        /// The show a one-episode card belongs to.
        case openShow(id: Int)
        case openEpisode(EpisodeCard)
        case playEpisode(EpisodeCard)
        case resume(ContinueItem)
        /// The show or movie a Continue watching item belongs to.
        case openPage(ContinueItem)
        case watchChannel(id: String)
        case openGuide
    }

    /// A button on the iPad's panel: the two the hero would have for the item.
    public struct Button: Hashable, Sendable {
        public var label: String
        public var action: Action

        public init(_ label: String, _ action: Action) {
            self.label = label
            self.action = action
        }

        /// The picture beside the words: play for what plays, the guide's
        /// for the guide; none for a button that opens a page.
        public var symbol: Symbol? {
            switch action {
            case .playEpisode, .resume, .watchChannel: .play
            case .openGuide: .guide
            case .open, .openShow, .openEpisode, .openPage: nil
            }
        }
    }

    /// "Recently added · S03 E07 · added today", "New episode · aired yesterday", "#1 on the list", "Released Oct 17, 2026".
    public var kicker: String
    public var title: String
    /// "2022", "27 episodes", "Drama": drawn with dots between them.
    public var facts: [String]
    /// "4K", "HDR": outlined tags after the facts.
    public var tags: [String]
    /// TMDB's score, after the tags with its star; nil when the item has none, or has a ``lead``.
    public var score: Score?
    /// "RT 92%": the title's lead review score, in ``score``'s place, the first its page's line shows.
    public var lead: ReviewScore?
    /// Two lines on screen; may be empty.
    public var overview: String
    /// The 16:9 picture's library path (backdrop or still), for `imageURL(_:size:)`.
    public var picturePath: String?
    /// A picture by absolute URL instead: a Live TV programme's.
    public var pictureURL: URL?
    /// The server the card is on when it isn't the one in use: its picture comes from there.
    public var server: String?
    /// The placeholder gradient's seed while the picture loads.
    public var seed: String
    /// What Select does, for the TV hint: "opens the episode", "resumes", "watches 7.1".
    public var opens: String
    /// The iPad's buttons, the main one first; empty for a card with nowhere to go.
    public var buttons: [Button]

    public init(kicker: String, title: String, facts: [String], tags: [String] = [], score: Score? = nil, lead: ReviewScore? = nil, overview: String = "", picturePath: String? = nil, pictureURL: URL? = nil, seed: String, opens: String, buttons: [Button]) {
        self.kicker = kicker
        self.title = title
        self.facts = facts
        self.tags = tags
        self.score = score
        self.lead = lead
        self.overview = overview
        self.picturePath = picturePath
        self.pictureURL = pictureURL
        self.seed = seed
        self.opens = opens
        self.buttons = buttons
    }

    /// The TV's hint after the Select key: "opens the episode · Left and Right
    /// for more in this row · Down for the next row". The directions are words,
    /// not typed arrows, as Apple TV's hints are. `moreInRow` is false for a
    /// row of one card. `atStart`: the panel is the row's first card's, which
    /// has nothing before it, so only Right moves along the row.
    public func hint(moreInRow: Bool = true, atStart: Bool = false) -> String {
        let along = moreInRow ? (atStart ? "Right for more in this row" : "Left and Right for more in this row") : nil
        return [opens, along, "Down for the next row"].compactMap { $0 }.joined(separator: " · ")
    }

    /// What VoiceOver says for the panel: the kicker, title, facts, tags, score and overview, in that order.
    public var accessibilityLabel: String {
        [kicker, title, (facts + tags + [lead?.spoken ?? score?.spoken].compactMap { $0 }).joined(separator: ", "), overview].filter { !$0.isEmpty }.joined(separator: ". ")
    }

    /// The main button's action: what Select does on TV and the picture does on iPad.
    public var mainAction: Action? { buttons.first?.action }
}

extension RowPanel {
    /// A show or movie card in a `poster` or `wide` row. `position` is the
    /// card's place in the row (0 first), for a list's "#1 on the list". The
    /// kicker follows the row in either format: "#1 on the list", "Released
    /// Oct 17, 2026" in Recently released, else the row's category and the
    /// card's line, "Recently added · S03 E07 · added today".
    public init(row: ScreenRow, item: BrowseItem, position: Int, today: Date = .now) {
        let category = row.category
        let kicker: String
        if row.isTonight {
            // Tonight's picks: who picked them, and the reason in place of the overview.
            kicker = AIWords.tonightEyebrow
        } else if row.isList {
            kicker = "#\(position + 1) on the list"
        } else if row.isRecentlyReleased, let released = formatDate(item.releaseDate) {
            kicker = "Released \(released)"
        } else if let line = item.subtitle, !line.isEmpty {
            // "Recently added · S03 E07 · added today"; a movie's "added today" reads "Recently added · today".
            kicker = "\(category) · \(item.kind == .movie && line.hasPrefix("added ") ? String(line.dropFirst(6)) : line)"
        } else {
            kicker = category
        }
        var facts: [String] = []
        switch item.kind {
        case .show:
            facts = [item.year.map(String.init), item.episodeCount.map { plural($0, "episode") }, item.genres.first].compactMap { $0 }
        case .movie:
            facts = [item.year.map(String.init), item.runtimeMin.map { formatDuration(ms: $0 * 60_000) }, item.genres.first].compactMap { $0 }
        case .unmatched:
            facts = [item.fileName ?? item.gridSubtitle].compactMap { $0 }
        }
        let opens: String
        var buttons: [Button] = []
        let opening: ItemOpening = if case .page(let route) = item.opening { .page(route.page) } else { item.opening }
        switch opening {
        case .page(.episode) where item.server != nil:
            // Another server's episode: its page, in place; its show is that server's to open from there.
            opens = "opens the episode"
            buttons = [Button("Go to episode", .open(item))]
        case .page(.episode):
            opens = "opens the episode"
            buttons = [Button("Go to episode", .open(item)), Button("Go to show", .openShow(id: item.id))]
        case .page(.movie):
            opens = "opens the movie"
            buttons = [Button("Go to movie", .open(item))]
        case .page:
            opens = "opens the show"
            buttons = [Button("Go to show", .open(item))]
        case .play:
            opens = "plays the file"
            buttons = [Button("Play", .open(item))]
        case .needsMatching:
            opens = "is not matched yet"
        }
        self.init(
            kicker: kicker, title: item.title, facts: facts,
            tags: item.kind == .unmatched ? [] : [item.quality, item.hdr ? "HDR" : nil].compactMap { $0 },
            score: Score(item.rating, reviews: [item.leadRating].compactMap { $0 }), lead: item.leadRating,
            overview: row.isTonight ? (item.reason ?? item.overview) : item.overview,
            picturePath: item.backdropPath, seed: item.title, opens: opens, buttons: buttons
        )
        server = item.server
    }

    /// An episode card in an `episode` row (Recently aired).
    public init(row: ScreenRow, episode: EpisodeCard, today: Date = .now) {
        let aired = formatDay(episode.airDate, today: today).map { "aired \($0)" }
        var buttons: [Button] = []
        if episode.playRequest != nil { buttons.append(Button("Play", .playEpisode(episode))) }
        buttons.append(Button("Go to episode", .openEpisode(episode)))
        self.init(
            kicker: [episode.isNew ? "New episode" : episode.watched ? "Watched" : "Episode", aired].compactMap { $0 }.joined(separator: " · "),
            title: episode.title.isEmpty ? "Episode \(episode.episode)" : episode.title,
            facts: [episode.showTitle, episodeCode(season: episode.season, episode: episode.episode), episode.hasFile ? nil : "Not in library"].compactMap { $0 },
            overview: episode.overview,
            picturePath: episode.stillPath ?? episode.showBackdropPath, seed: episode.showTitle,
            opens: "opens the episode", buttons: buttons
        )
        server = episode.server
    }

    /// A Continue watching item, when its row is not the first: "Continue
    /// watching · 23 min left" and Resume, or for the next episode "Continue
    /// watching · Next · 51 min" and Play.
    public init(row: ScreenRow, continuing item: ContinueItem) {
        var buttons = [Button(item.playLabel, .resume(item))]
        if item.pageRoute != nil { buttons.append(Button(item.pageLabel, .openPage(item))) }
        let how = item.nextWord.map { [$0, item.lengthLine].compactMap { $0 }.joined(separator: " · ") } ?? formatRemaining(ms: item.remainingMs)
        self.init(
            kicker: "\(row.category) · \(how)",
            title: item.title,
            facts: item.subtitle.map { $0.components(separatedBy: " · ") } ?? [],
            picturePath: item.stillPath ?? item.backdropPath, seed: item.title,
            opens: item.next ? "plays from the start" : "resumes", buttons: buttons
        )
        server = item.server
    }

    /// A channel in the Live TV row: what is on now, or the channel alone without listings.
    public init(channel: LiveChannel, now: Date, clock: LiveClock = .device) {
        let programme = channel.programme(at: now)
        var kicker = "On now · \(channel.number) \(channel.name)"
        if let programme { kicker += " · \(clock.range(programme.start, programme.end))" }
        self.init(
            kicker: kicker,
            title: programme?.title ?? channel.name,
            facts: programme.map { [liveTimeLeft($0, now: now), $0.categoryLine].compactMap { $0 } } ?? ["No listings"],
            overview: programme?.description ?? "",
            pictureURL: programme?.picture(wide: true)?.url, seed: programme?.title ?? channel.name,
            opens: "watches \(channel.number)",
            buttons: [Button(liveWatchLabel(channel, programme: programme, now: now), .watchChannel(id: channel.id)), Button("Guide", .openGuide)]
        )
    }

    /// The Live TV row's guide card.
    public static let fullGuide = RowPanel(
        kicker: "Live TV", title: "Guide", facts: ["Every channel and what’s next"], seed: "Guide",
        opens: "opens the guide", buttons: [Button("Guide", .openGuide)]
    )

    /// The panel for the card with `key` in `row` (``BrowseItem/cardID``,
    /// ``EpisodeCard/cardKey``, ``ContinueItem/cardKey``), or for the row's
    /// first card when `key` is nil or not in the row; nil for an empty or
    /// Live TV row, whose channels the app supplies.
    public static func panel(for row: ScreenRow, card key: String?, today: Date = .now) -> RowPanel? {
        switch row.style {
        case .poster, .wide:
            guard !row.items.isEmpty else { return nil }
            let index = row.items.firstIndex { $0.cardID == key } ?? 0
            return RowPanel(row: row, item: row.items[index], position: index, today: today)
        case .episode:
            guard let episode = row.episodes.first(where: { $0.cardKey == key }) ?? row.episodes.first else { return nil }
            return RowPanel(row: row, episode: episode, today: today)
        case .continue:
            guard let item = row.continueItems.first(where: { $0.cardKey == key }) ?? row.continueItems.first else { return nil }
            return RowPanel(row: row, continuing: item)
        case .live, .offer:
            return nil
        }
    }
}

extension RowPanel {
    /// The panels of the cards either side of the one with `key`, whose
    /// pictures a screen fetches ahead so moving along the row does not flash
    /// the placeholder. Empty for a Live TV row.
    public static func neighbours(for row: ScreenRow, card key: String?, today: Date = .now) -> [RowPanel] {
        let keys: [String]
        switch row.style {
        case .poster, .wide: keys = row.items.map(\.cardID)
        case .episode: keys = row.episodes.map(\.cardKey)
        case .continue: keys = row.continueItems.map(\.cardKey)
        case .live, .offer: return []
        }
        let index = keys.firstIndex { $0 == key } ?? 0
        return [index - 1, index + 1].filter { keys.indices.contains($0) }.compactMap { panel(for: row, card: keys[$0], today: today) }
    }
}

extension EpisodeCard {
    /// Its identity among a screen's cards, beside ``BrowseItem/cardID``.
    public var cardKey: String { "episode-\(episodeID)" + (server.map { "@\($0)" } ?? "") }
}

extension ContinueItem {
    /// Its identity among a screen's cards, beside ``BrowseItem/cardID``.
    public var cardKey: String { "continue-\(fileID)" + (server.map { "@\($0)" } ?? "") }
}

extension ScreenRow {
    /// The row's name along the bottom of the screen before it, and in Row N
    /// of M's neighbour: "TV Shows · Recently added", a list's "Top rated this
    /// year · 18 of 50", "Live TV".
    public var screenName: String {
        guard isList, let subtitle else { return title }
        let count = subtitle.components(separatedBy: " · ").first { $0.contains(" of ") }
        return count.map { "\(title) · \($0)" } ?? title
    }

    /// The card with `key` is the row's first (no key yet is the first too,
    /// as ``RowPanel/panel(for:card:today:)`` takes it). False for a Live TV
    /// row, whose channels the screen holds.
    public func isFirstCard(_ key: String?) -> Bool {
        let first: String?
        switch style {
        case .poster, .wide: first = items.first?.cardID
        case .episode: first = episodes.first?.cardKey
        case .continue: first = continueItems.first?.cardKey
        case .live: return false
        case .offer: return true
        }
        return key == nil || key == first
    }

    /// The row's cards have a card after the first, so ◀ ▶ moves along it.
    public var hasSeveralCards: Bool {
        switch style {
        case .poster, .wide: items.count > 1
        case .episode: episodes.count > 1
        case .continue: continueItems.count > 1
        case .live: true
        case .offer: false
        }
    }
}

/// "Row 2 of 7", beside a row's heading: `index` counts the drawn rows from 0.
public func rowCounter(index: Int, of total: Int) -> String { "Row \(index + 1) of \(total)" }

/// The last screen of Home (TvHomeRow and Pad2HomeRow's `end`).
public enum HomeEndScreen {
    public static let title = "That's everything on Home"
    public static let message = "Move, hide and add rows. Your order follows you to every device."
    public static let editRows = "Edit rows"
    public static let backToTop = "Back to the top"
    /// The next-row line on the last row screen.
    public static let name = "End of Home"

    /// Apple TV: what is under the last row, after the title: the buttons
    /// that follow, "Edit rows · Back to the top".
    public static func buttonsLine(canEditRows: Bool) -> String {
        canEditRows ? "\(editRows) · \(backToTop)" : backToTop
    }
}
