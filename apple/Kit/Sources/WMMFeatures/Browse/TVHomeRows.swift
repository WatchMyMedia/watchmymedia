import Foundation
import WMMModel

/// Apple TV's Home as rows from its first screen. Home opens on the
/// person's first row, which is Continue watching when anything is in
/// progress and else the first row there is, with focus on its first card.
/// One row has the focus at a time; under it the next row's name and the top
/// of its cards are in sight, so it is plain there is more below and what it
/// is; under the last row is the line of the end that follows. The rules for
/// which row is where, and what Menu does, are here, so they can be tested;
/// the screen draws them.
public struct TVHomeRows: Hashable, Sendable {
    /// Where focus is on Home: in a row, by its id, or on the end's buttons.
    public enum Place: Hashable, Sendable {
        case row(String)
        case end
    }

    /// Which of Home's places focus is in, as each says when focus comes and
    /// goes. Focus in the tab bar, a card's long-press menu, the player or a
    /// page over Home is in none of them.
    public struct Holding: Hashable, Sendable {
        /// In the order focus came in: moving from one row to the next, the
        /// next can say focus has come before the first says it has gone.
        public private(set) var places: [Place] = []

        public init() {}

        public mutating func entered(_ place: Place) {
            places.removeAll { $0 == place }
            places.append(place)
        }

        public mutating func left(_ place: Place) {
            places.removeAll { $0 == place }
        }

        /// Focus is in none of Home's places.
        public var isEmpty: Bool { places.isEmpty }

        /// The row focus is in: the one Home keeps drawing if it empties
        /// (``TVHomeRows/init(_:liveTV:keeping:)``). None once focus has
        /// left it, for the player, the tab bar or another row.
        public var row: String? {
            guard case .row(let id)? = places.last else { return nil }
            return id
        }
    }

    /// Whether Home is still as it opened: focus on the first card Home put
    /// it on, with no key pressed since. While it is, a row that comes or
    /// goes above (Continue watching from another server that answered late,
    /// Live TV's channels, a reload that emptied the first row) moves Home to
    /// its new first row (``reopening(from:untouched:)``). Once a key has
    /// been pressed, focus stays where it is and its row keeps its place on
    /// the screen.
    public struct Untouched: Hashable, Sendable {
        public private(set) var isUntouched = false
        /// The place Home put focus in.
        private var at: Place?

        public init() {}

        /// Home put focus on the first card of `place`: as it opened, or
        /// opening again on a new first row.
        public mutating func homeFocused(_ place: Place) {
            isUntouched = true
            at = place
        }

        /// Focus came into `place`: anywhere but where Home put it took a press.
        public mutating func entered(_ place: Place) {
            if place != at { isUntouched = false }
        }

        /// Focus left `place`: from where Home put it (for another row, the
        /// tab bar, a card's menu or the player), it took a press.
        public mutating func left(_ place: Place) {
            if place == at { isUntouched = false }
        }

        /// Focus moved along a row past its first card.
        public mutating func movedAlong() {
            isUntouched = false
        }
    }

    /// What Menu does on Home.
    public enum Back: Hashable, Sendable {
        /// Focus goes to the first row's first card, scrolled back to its start.
        case firstCard
        /// Menu is the system's: from the first row's first card, the tab
        /// bar, and from there out of the app, as it was before Home was rows.
        case system
    }

    /// The rows Home draws, in the person's order. A row with nothing in it
    /// isn't drawn, nor Live TV's where this TV doesn't draw it.
    public let rows: [ScreenRow]

    /// - Parameters:
    ///   - rows: the rows as the server sent them, in order: the arranged
    ///     rows, or a server's fixed rows below API level 22.
    ///   - liveTV: this TV draws Live TV's row (it has Live TV).
    ///   - keeping: the row focus is in (``Holding/row``), drawn even once
    ///     it has emptied (its last card taken off Continue watching), until
    ///     focus has moved to its ``replacement(forGone:before:)``: a row
    ///     taken away with focus in it leaves focus where tvOS chooses. A
    ///     row that empties while focus is elsewhere (its last title played
    ///     to the end) isn't drawn.
    ///
    /// Tonight's offer isn't drawn: on Apple TV Tonight is turned on in
    /// Settings, and its row shows once it has picks.
    public init(_ rows: [ScreenRow], liveTV: Bool, keeping: String? = nil) {
        self.rows = rows.filter { (!$0.isEmpty || $0.id == keeping) && (liveTV || $0.style != .live) && $0.style != .offer }
    }

    /// Home's rows: the person's arranged rows, or a server's fixed rows
    /// below API level 22, drawn the same way. The server's pick (the hero)
    /// is for the phones and tablets: the TV draws only rows.
    public init(home: HomeData, liveTV: Bool, keeping: String? = nil) {
        self.init(home.isArranged ? home.rows ?? [] : home.fixedRows, liveTV: liveTV, keeping: keeping)
    }

    /// No row to draw: Home says it has nothing yet.
    public var isEmpty: Bool { rows.isEmpty }

    /// The first screen's row, where Home opens.
    public var first: ScreenRow? { rows.first }

    /// Where Home opens: the first row (on its first card).
    public var opening: Place? { first.map { .row($0.id) } }

    /// The row with `id`, if Home draws it.
    public func row(_ id: String) -> ScreenRow? { rows.first { $0.id == id } }

    /// The row whose name and the top of whose cards show under `place`: the
    /// next one. Nil under the last row, which has the end's line there
    /// instead, and under the end.
    public func slice(under place: Place) -> ScreenRow? {
        guard case .row(let id) = place, let index = rows.firstIndex(where: { $0.id == id }), rows.indices.contains(index + 1) else { return nil }
        return rows[index + 1]
    }

    /// The row with `id` is the last: what shows under it is the end's line.
    public func isLast(_ id: String) -> Bool { rows.last?.id == id }

    /// The row with `id` is the first, under the tab bar.
    public func isFirst(_ id: String) -> Bool { rows.first?.id == id }

    /// The place before `place`, where ▲ goes: the row above, or for the
    /// end the last row. Nil above the first row, where ▲ reaches the tab bar.
    public func above(_ place: Place) -> Place? {
        switch place {
        case .end:
            return rows.last.map { .row($0.id) }
        case .row(let id):
            guard let index = rows.firstIndex(where: { $0.id == id }), index > 0 else { return nil }
            return .row(rows[index - 1].id)
        }
    }

    /// The place after `place`, where ▼ goes: the next row, or after the last the end.
    public func below(_ place: Place) -> Place? {
        switch place {
        case .end:
            return nil
        case .row(let id):
            guard let index = rows.firstIndex(where: { $0.id == id }) else { return nil }
            return rows.indices.contains(index + 1) ? .row(rows[index + 1].id) : .end
        }
    }

    /// "Row 2 of 7": the row's place, which VoiceOver says with its name.
    /// It isn't drawn: the next row in sight says there is more.
    public func spokenPlace(of id: String) -> String? {
        rows.firstIndex { $0.id == id }.map { rowCounter(index: $0, of: rows.count) }
    }

    /// The words above the row have a line about the title. Not on a row of
    /// posters first under the tab bar: the bar takes the room it would
    /// need, and the posters keep their size.
    public func wordsHaveAbout(_ id: String) -> Bool {
        !(isFirst(id) && row(id)?.style == .poster)
    }

    /// What Menu does from `place`. From a later row, or the end, focus goes
    /// to the first row's first card; from the first row's later cards, to
    /// its first; from its first card, Menu is the system's.
    /// - Parameter atFirstCard: focus is on its row's first card.
    public func back(from place: Place, atFirstCard: Bool) -> Back {
        guard case .row(let id) = place, isFirst(id), atFirstCard else { return .firstCard }
        return .system
    }

    /// Where focus goes when Home's rows change from `before` to these (as
    /// the server sends them, none kept): to the ``replacement(forGone:before:)``
    /// of the row focus is in, when that row has gone. Nil when it is still
    /// there, and when focus is in no row: nothing is moved under the
    /// player, the tab bar or a page over Home.
    public func focus(afterChangeFrom before: TVHomeRows, holding: Holding) -> Place? {
        guard let id = holding.row, before.row(id) != nil, row(id) == nil else { return nil }
        return replacement(forGone: id, before: before)
    }

    /// Where Home moves focus when its rows change from `before` to these
    /// while it is ``Untouched``: its new first row, on its first card, when
    /// that is another row. Nil when the first row is the same, and once a
    /// key has been pressed.
    public func reopening(from before: TVHomeRows, untouched: Bool) -> Place? {
        guard untouched, let opening, opening != before.opening else { return nil }
        return opening
    }

    /// Where focus goes when the row it was in has gone (its last card was
    /// removed from Continue watching, or hidden): the next row comes up into
    /// its place, on its first card. With no row after it, the row before;
    /// nil when no row is left. `before` is Home as it was, `self` as it is.
    public func replacement(forGone id: String, before: TVHomeRows) -> Place? {
        guard row(id) == nil else { return .row(id) }
        let index = before.rows.firstIndex { $0.id == id } ?? before.rows.count
        let after = before.rows.dropFirst(index + 1).first { row($0.id) != nil }
        let earlier = before.rows.prefix(index).last { row($0.id) != nil }
        return (after ?? earlier ?? rows.first).map { .row($0.id) }
    }
}
