import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// Home: the person's rows, from the first screen. It opens on the first row
/// (Continue watching when anything is in progress, else the first row
/// there is) under the tab bar, with focus on its first card. One row has
/// the focus at a time, and every focused row ends at the same height: above
/// it, the focused card's words over its picture; under it, the next row's
/// name and the top of its cards, so there is plainly more below, and what.
/// ▼ brings that row up into the same place and ▲ the row before; from the
/// first row ▲ is the tab bar, which scrolls away below it. After the last
/// row comes the end: Edit rows, Back to the top and the totals. Menu from
/// anywhere goes to the first row's first card, and from there is the
/// system's (the tab bar, then out of the app). The rules for which row is
/// where are ``TVHomeRows``'s. Select on a Continue watching card resumes
/// it, on an On now card watches the channel, on any other card opens its
/// page; Play/Pause plays, and a long press has the card's menu. The rows
/// come in the person's order from API level 22, arranged in Settings › Home
/// rows; below it Home's fixed rows are drawn the same way. File and stream
/// detail is never on Home: it is a press away, on the title's page.
struct HomeScreen: View {
    @Environment(AppServices.self) private var services
    @Environment(Navigator.self) private var navigator

    var body: some View {
        HomeView(model: HomeModel(library: services.library, auth: services.auth, navigator: navigator, rows: services.rows, servers: services.servers, ai: services.ai,
                                  oneCard: OneCardContext(services: services, choices: CopyChoices())))
    }
}

private struct HomeView: View {
    @State var model: HomeModel
    @Environment(AppServices.self) private var services
    @Environment(Navigator.self) private var navigator

    /// Where focus is on Home, each row's focused card and the place asked
    /// to take focus. `body` reads none of it, so a focus move doesn't draw
    /// every row again.
    @State private var stage = HomeStage()
    @State private var editingRows = false
    /// The row a See all left for its library's tab, and the count of Menu's
    /// returns to Home then (``Navigator/exitsToHome``): Menu back from that
    /// grid brings focus back to the row's See all.
    @State private var seeAllLeft: (place: TVHomeRows.Place, exits: Int)?
    /// Home has put focus on its first card once: it opens there, and after
    /// that focus is where the person leaves it.
    @State private var opened = false
    /// A row kept on Home after it emptied, while focus was in it, has let
    /// focus go: Home is drawn again without it.
    @State private var released = 0

    private var liveAvailable: Bool { services.liveTV.capabilities?.available == true }

    /// Home's rows as they are, without one kept for its focus.
    private var rowsNow: TVHomeRows? {
        model.state.value.map { TVHomeRows(home: $0, liveTV: liveAvailable) }
    }

    var body: some View {
        let _ = released
        Group {
            switch model.state {
            case .loading:
                HomeLoading()
            case .failed(let message):
                HomeProblem(message: message, retry: model.retry)
            case .loaded(let home):
                // `inRow` is read without being watched: a row that empties with focus in it stays until focus moves on.
                let rows = TVHomeRows(home: home, liveTV: liveAvailable, keeping: stage.inRow)
                if home.isEmpty || rows.isEmpty {
                    HomeNothingYet(model: model, liveAvailable: liveAvailable)
                } else {
                    homeRows(home, rows: rows)
                }
            }
        }
        .task { await model.run() }
        .onAppear(perform: backFromSeeAll)
        .onChange(of: navigator.exitsToHome) { backFromSeeAll() }
        .onChange(of: model.state.value != nil, initial: true) { _, loaded in openOnFirstCard(loaded) }
        .onChange(of: rowsNow) { old, new in rowsChanged(from: old, to: new) }
        .publishesTopShelf(model.state.value)
        .messagePill($model.message)
        .noticeAlert($model.notice)
        .fullScreenCover(isPresented: $editingRows) { TVRowEditor(screen: .home, screenName: "Home") }
    }

    /// Once, when Home first has rows at launch: focus goes to the first
    /// row's first card. Not when Home is reached later, from the tab bar or
    /// by Menu from another tab (focus is then the system's, in the tab bar),
    /// and not over a page a link or a switch has opened.
    private func openOnFirstCard(_ loaded: Bool) {
        guard loaded, !opened else { return }
        opened = true
        guard navigator.tab == .home, navigator.path(for: .home).isEmpty, navigator.exitsToHome == 0, let opening = rowsNow?.opening else { return }
        Task { @MainActor in
            await Task.yield()
            stage.open(opening)
        }
    }

    /// Home shows again: after Menu from the grid a row's See all opened, its
    /// row comes back with focus, which lands on See all (the card it had).
    /// Choosing Home in the tab bar leaves focus there, as the system does;
    /// either way the row is remembered once.
    private func backFromSeeAll() {
        guard navigator.tab == .home, let left = seeAllLeft else { return }
        seeAllLeft = nil
        guard navigator.exitsToHome > left.exits else { return }
        Task { @MainActor in
            await Task.yield()
            stage.focus(left.place, firstCard: false)
        }
    }

    /// Home's rows changed. Before any key has been pressed, a row that
    /// came or went above (Continue watching from another server answering
    /// late, Live TV's channels, a reload that emptied the first row) makes
    /// Home open again on its new first row's first card, at once.
    /// After one, focus stays where it is and its row keeps its place on
    /// the screen (`HomeScroller`), unless the row focus is in has gone (its
    /// last card taken off Continue watching, or hidden): the next row comes
    /// up into its place, focus on its first card, while Home still draws
    /// the row focus leaves. A row that goes while focus is elsewhere (under
    /// the player) moves nothing.
    private func rowsChanged(from old: TVHomeRows?, to new: TVHomeRows?) {
        guard let old, let new else { return }
        if stage.untouched.isUntouched {
            if let opening = new.reopening(from: old, untouched: true) { stage.open(opening) }
        } else if let place = new.focus(afterChangeFrom: old, holding: stage.holding) {
            stage.focus(place, firstCard: true)
        }
    }

    // MARK: The rows

    /// The focused card's picture behind everything, its words at the top,
    /// and the rows scrolling under them.
    private func homeRows(_ home: HomeData, rows: TVHomeRows) -> some View {
        let layout = HomeRowsLayout(rows)
        return ZStack(alignment: .topLeading) {
            HomeBackdrop(rows: rows, stage: stage)
            HomeWords(rows: rows, model: model, stage: stage)
            HomeScroller(stage: stage, rows: rows, layout: layout) {
                VStack(alignment: .leading, spacing: 0) {
                    // The room above the first row, with the lockup beside the tab bar; both scroll away.
                    TabBarAccessories()
                        .frame(height: layout.firstTop, alignment: .top)
                    // Each row by its id, not its place: a row appearing above
                    // another (Live TV once its capabilities arrive, Continue
                    // watching after a first play) leaves the others' cards as they were.
                    ForEach(rows.rows, id: \.id) { row in
                        HomeRowBlock(row: row, spokenPlace: rows.spokenPlace(of: row.id), model: model, stage: stage,
                                     leaving: { seeAllLeft = (.row(row.id), navigator.exitsToHome) },
                                     released: { released += 1 })
                            .padding(.bottom, HomeRowsLayout.gap)
                    }
                    HomeEnd(home: home, model: model, stage: stage, opening: rows.opening) { editingRows = true }
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .ignoresSafeArea()
    }
}

/// Where Home's rows go on the 1920 × 1080 screen. A focused row's name is
/// higher for posters, which are taller, and On now's 400 pt cards, than
/// for 16:9 cards, so that every focused row ends at the same height and
/// the next row's name and the top of its cards are always in one place,
/// 32 pt under it. Each row is drawn that tall, so ▼ moves the rows up by
/// the focused one's height and the next comes into its place.
struct HomeRowsLayout: Equatable {
    /// A focused row's foot.
    static let rowFoot: CGFloat = 908
    /// Between a row's foot and the next row's name.
    static let gap: CGFloat = 32
    /// The end's title when it has focus. Under the last row its line is in
    /// the next row's place, `endLine` above the title.
    static let endTitle: CGFloat = 300
    static let endLine: CGFloat = 160

    /// The words above the row: under the tab bar on the first row, higher on the others.
    static func wordsTop(first: Bool) -> CGFloat { first ? 160 : 96 }

    /// A focused row's name.
    static func top(_ style: RowStyle) -> CGFloat {
        switch style {
        case .poster: 427
        case .live: 526
        // An offer is never drawn on Apple TV; it takes a 16:9 row's place if one is.
        case .wide, .episode, .continue, .offer: 573
        }
    }

    /// A row's name, its cards and their words: all a row takes.
    static func height(_ style: RowStyle) -> CGFloat { rowFoot - top(style) }

    /// The room above the first row.
    let firstTop: CGFloat
    /// The scroll to each row with focus, by id, and to the end.
    private let stops: [String: CGFloat]
    private let tops: [String: CGFloat]
    private let firstID: String?
    private let endStop: CGFloat

    init(_ rows: TVHomeRows) {
        firstTop = rows.first.map { Self.top($0.style) } ?? 0
        firstID = rows.first?.id
        var y = firstTop
        var stops: [String: CGFloat] = [:]
        var tops: [String: CGFloat] = [:]
        for row in rows.rows {
            let top = Self.top(row.style)
            stops[row.id] = y - top
            tops[row.id] = top
            y += Self.height(row.style) + Self.gap
        }
        self.stops = stops
        self.tops = tops
        endStop = y - (Self.endTitle - Self.endLine)
    }

    func stop(_ place: TVHomeRows.Place) -> CGFloat {
        switch place {
        case .row(let id): stops[id] ?? 0
        case .end: endStop
        }
    }

    /// Above this the rows are hidden, under the words. Nothing is on the
    /// first row, which has only the tab bar above it.
    func hidden(above place: TVHomeRows.Place) -> CGFloat {
        switch place {
        case .row(let id): id == firstID ? 0 : (tops[id] ?? 0) - 24
        case .end: Self.endTitle - 40
        }
    }

    /// The end's height: enough below its title for the scroll to reach it.
    static var endHeight: CGFloat { 1080 - (endTitle - endLine) }
}

/// Where focus is on Home, each row's focused card, and the place asked to
/// take focus. It is kept apart from `HomeView`, whose body builds every
/// row: only the small views that draw them read these, so a focus move
/// draws those again and not all of Home.
///
/// While `HomeView` held the focus of Home's screens, its body ran again
/// when focus first came in from the tab bar, and the first such run after
/// Home loads updates every screen at once: that Down kept the main thread
/// 225 ms, any later move 30 (tvOS 27.2 simulator, 2026-11-18). On CI's
/// slower runner it passed the half second after which the focus engine
/// repeats an arrow still held, and the remote's release waits behind the
/// work, so one press went on from Play to the row below
/// (`TVUITests/SeeAllTests.swift`).
@MainActor @Observable
private final class HomeStage {
    /// A place asked to take focus; `serial` makes asking for the same place again a new value.
    struct FocusRequest: Equatable {
        var place: TVHomeRows.Place
        /// Onto its row's first card, the row scrolled back to its start.
        var firstCard: Bool
        var serial: Int
    }

    /// Where focus is, or was last: the row on view, its words and picture.
    private(set) var place: TVHomeRows.Place?
    /// Each row's focused card (``BrowseItem/cardID``, ``EpisodeCard/cardKey``,
    /// ``ContinueItem/cardKey``), or on Live TV's row its channel's id or
    /// ``TVLiveHomeRow/guideKey``. None yet is the first.
    private(set) var cards: [String: String] = [:]
    /// The rows whose focused card is a later one than the first: Menu from there goes to the first.
    private(set) var along: Set<String> = []
    private(set) var focusWanted: FocusRequest?
    /// Counts the times focus asked for has arrived, for the scroll to put
    /// its row in place then: tvOS scrolls the card focus lands on just into
    /// view, which left a row asked for from far off (Menu back from a See
    /// all's grid) low on the screen.
    private(set) var arrivals = 0
    /// The request still to arrive.
    @ObservationIgnored private var awaited: Int?
    /// The place focus is in, if any: none while it is in the tab bar, a
    /// card's long-press menu (``menuClosed()``), the player or a page over
    /// Home. Not watched: reading it must not draw Home again at each move.
    @ObservationIgnored private(set) var holding = TVHomeRows.Holding()
    /// The row focus is in, which `HomeView` keeps drawing if it empties.
    var inRow: String? { holding.row }
    /// Home is as it opened, with no key pressed since: a row that comes or
    /// goes above moves it to its new first row, and its own moves aren't
    /// animated. Not watched, as `holding`.
    @ObservationIgnored private(set) var untouched = TVHomeRows.Untouched()

    /// Focus came into a row, or the end.
    func entered(_ place: TVHomeRows.Place) {
        untouched.entered(place)
        holding.entered(place)
        if self.place != place { self.place = place }
        if let awaited, focusWanted?.serial == awaited, focusWanted?.place == place {
            self.awaited = nil
            arrivals += 1
        }
    }

    /// Focus left a place.
    func left(_ place: TVHomeRows.Place) {
        untouched.left(place)
        holding.left(place)
    }

    /// Returns once a card's long-press menu has closed and focus is back
    /// on the card, or after a second and a half. What the menu chose that
    /// takes the card away (Remove from Continue watching, Mark watched)
    /// waits for it, so the card goes with focus on it, and the row moves
    /// focus to the card in its place, or Home to the next row: taken away
    /// under the menu, the card left focus on nothing to be seen once the
    /// menu had closed (tvOS 27.2 simulator).
    func menuClosed() async {
        for _ in 0..<30 where holding.isEmpty {
            try? await Task.sleep(for: .milliseconds(50))
        }
    }

    /// The card focused in a row.
    func card(_ key: String?, first: Bool, in row: String) {
        if !first { untouched.movedAlong() }
        if cards[row] != key { cards[row] = key }
        if first == along.contains(row) {
            if first { along.remove(row) } else { along.insert(row) }
        }
    }

    /// Moves focus into a place: Menu, Back to the top, a row that went,
    /// Menu back from a See all. The place is entered once focus is there,
    /// as for a move with the remote: a row that went is drawn until then.
    func focus(_ place: TVHomeRows.Place, firstCard: Bool) {
        if firstCard, case .row(let id) = place { along.remove(id) }
        let serial = (focusWanted?.serial ?? 0) + 1
        awaited = serial
        focusWanted = FocusRequest(place: place, firstCard: firstCard, serial: serial)
    }

    /// Home puts focus on the first card of its first row: as it opens, and
    /// again when a row that comes or goes above makes another row the first
    /// before any key has been pressed.
    func open(_ place: TVHomeRows.Place) {
        untouched.homeFocused(place)
        focus(place, firstCard: true)
    }

    /// Home was scrolled to its top by the system: focus went to the tab
    /// bar (or another tab), and the first row is on view.
    func scrolledToTop(_ opening: TVHomeRows.Place) {
        if place != nil, place != opening { place = opening }
    }
}

/// The vertical scroll view around Home's rows. It scrolls to the place focus
/// is in and hides the rows above it under the words. The rows are built by
/// `HomeView` and handed over as a value, so a move between rows runs this
/// body and leaves them as they were.
private struct HomeScroller<Content: View>: View {
    let stage: HomeStage
    let rows: TVHomeRows
    let layout: HomeRowsLayout
    let content: Content
    @State private var position = ScrollPosition(y: 0)
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(stage: HomeStage, rows: TVHomeRows, layout: HomeRowsLayout, @ViewBuilder content: () -> Content) {
        self.stage = stage
        self.rows = rows
        self.layout = layout
        self.content = content()
    }

    var body: some View {
        let place = stage.place ?? rows.opening ?? .end
        ScrollView(.vertical) {
            content
        }
        .scrollPosition($position)
        .scrollIndicators(.hidden)
        .scrollClipDisabled()
        .mask(alignment: .top) {
            HiddenAbove(top: layout.hidden(above: place))
                .animation(reduceMotion || stage.untouched.isUntouched ? nil : .easeInOut(duration: 0.3), value: layout.hidden(above: place))
        }
        // Home's own moves before any press (opening, and again on a new first row) are at once.
        .onChange(of: place) { _, place in scroll(to: place, animated: !stage.untouched.isUntouched) }
        .onChange(of: stage.arrivals) { scroll(to: stage.place ?? rows.opening ?? .end, animated: !stage.untouched.isUntouched) }
        // A row came or went above: the focused one stays where it is, or
        // before any press Home shows its new first row, where focus is going.
        .onChange(of: layout) { scroll(to: stage.untouched.isUntouched ? rows.opening ?? place : place, animated: false) }
        .onScrollGeometryChange(for: Bool.self, of: { geometry in geometry.contentOffset.y + geometry.contentInsets.top < 1 }, action: { _, atTop in
            if atTop, let opening = rows.opening { stage.scrolledToTop(opening) }
        })
        // Menu goes to the first row's first card; from there it is the system's.
        .onExitCommand(perform: menuIsTheSystems(place) ? nil : { backToFirstCard() })
    }

    private func scroll(to place: TVHomeRows.Place, animated: Bool) {
        let y = layout.stop(place)
        if animated, !reduceMotion {
            withAnimation(.easeInOut(duration: 0.3)) { position.scrollTo(y: y) }
        } else {
            position.scrollTo(y: y)
        }
    }

    private func menuIsTheSystems(_ place: TVHomeRows.Place) -> Bool {
        var atFirstCard = false
        if case .row(let id) = place { atFirstCard = !stage.along.contains(id) }
        return rows.back(from: place, atFirstCard: atFirstCard) == .system
    }

    private func backToFirstCard() {
        guard let opening = rows.opening else { return }
        stage.focus(opening, firstCard: true)
    }
}

/// What hides the rows above the focused one: nothing above `top`, fading in over 24 pt.
private struct HiddenAbove: View {
    let top: CGFloat

    var body: some View {
        VStack(spacing: 0) {
            Color.clear.frame(height: max(0, top - 24))
            LinearGradient(colors: [.clear, .black], startPoint: .top, endPoint: .bottom)
                .frame(height: top > 0 ? 24 : 0)
            Color.black
        }
    }
}

/// A row, or the end, with a focus state of its own: it says when focus
/// comes in or leaves, and moves focus in when asked, first to the row's
/// first card where asked.
private struct PlaceFocus: ViewModifier {
    let place: TVHomeRows.Place
    let stage: HomeStage
    var restart: Binding<Int>?
    var left: () -> Void = {}
    @FocusState private var holdsFocus: Bool

    func body(content: Content) -> some View {
        content
            .focused($holdsFocus)
            .onChange(of: holdsFocus) { _, holds in
                if holds {
                    stage.entered(place)
                } else {
                    stage.left(place)
                    left()
                }
            }
            .onChange(of: stage.focusWanted) { _, wanted in
                guard let wanted, wanted.place == place else { return }
                if wanted.firstCard { restart?.wrappedValue += 1 }
                holdsFocus = true
            }
    }
}

private extension TVRowActions {
    /// Home's card actions. A row's See all opens a list's page, or the
    /// library's tab at its grid sorted the row's way,
    /// for a link Home can open; `leaving` hears of the second first. What
    /// a card's long-press menu chose that can take the card away waits for
    /// the menu to close (``HomeStage/menuClosed()``).
    @MainActor init(_ model: HomeModel, stage: HomeStage, leaving: @escaping () -> Void = {}) {
        self.init(
            open: { model.open($0) },
            openEpisode: { model.open($0) },
            playEpisode: { model.play($0) },
            resume: { model.resume($0) },
            openPage: { model.openPage(of: $0) },
            // Chosen from a card's long-press menu: the card may go.
            setWatched: { target, watched in
                await stage.menuClosed()
                await model.setWatched(target, watched)
            },
            removeFromContinue: model.canRemoveFromContinueWatching ? { item in
                await stage.menuClosed()
                await model.removeFromContinueWatching(item)
            } : nil,
            otherServers: { row in
                // Home draws every row whole, so each row filled from the servers ends this way.
                guard model.isMerged(row) else { return TVRowServers() }
                let failed: [(server: CardServer, line: String, retry: () -> Void)] = model.unanswered.map { failed in
                    let server = failed.server
                    let retry: () -> Void = { Task { @MainActor in await model.retry(server) } }
                    return (server, failed.line, retry)
                }
                return TVRowServers(asking: model.others.stillAsking, failed: failed)
            },
            seeAll: { row in
                guard let link = row.seeAll, let words = model.seeAll(row) else { return nil }
                return TVRowSeeAll(words: words) {
                    if case .library = link { leaving() }
                    model.open(link)
                }
            }
        )
    }
}

/// One of Home's rows, a view of its own: it holds its focused card, so
/// moving along the row redraws this row alone, and says which it is to the
/// words and the picture. The card actions are made here, from the model,
/// for the same reason. It is as tall as the layout gives its kind of row.
private struct HomeRowBlock: View {
    let row: ScreenRow
    /// "Row 2 of 7", said with the row's name.
    let spokenPlace: String?
    let model: HomeModel
    let stage: HomeStage
    /// The row's See all is leaving Home for its library's tab.
    let leaving: () -> Void
    /// Focus has left this row after it emptied: Home can let it go.
    let released: () -> Void
    @State private var focusedCard: String?
    /// The Live TV row's focused channel, or ``TVLiveHomeRow/guideKey``.
    @State private var focusedChannel: String?
    /// Bumped to send focus back to the first card.
    @State private var restart = 0
    @Environment(AppServices.self) private var services
    @Environment(\.imageLoader) private var imageLoader

    var body: some View {
        TVArrangedRow(row: row, actions: TVRowActions(model, stage: stage, leaving: leaving), home: true, place: spokenPlace,
                      focusedCard: $focusedCard, focusedChannel: $focusedChannel, restart: restart)
            // Its own height: a horizontal scroll view would take all the height there is.
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
            .frame(height: HomeRowsLayout.height(row.style), alignment: .top)
            // Across the screen, so ▲ and ▼ reach the row from any card of the row above or below.
            .focusSection()
            .modifier(PlaceFocus(place: .row(row.id), stage: stage, restart: $restart, left: leftFocus))
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("homeRow-\(row.id)")
            .onChange(of: focusedCard) { report() }
            .onChange(of: focusedChannel) { report() }
            // The cards either side are fetched ahead, so ◀ ▶ does not flash the placeholder.
            .task(id: focusedCard) {
                for neighbour in RowPanel.neighbours(for: row, card: focusedCard) {
                    await Artwork.prefetch(neighbour.pictureURL ?? services.library.imageURL(neighbour.picturePath, size: .w1280, on: neighbour.server),
                                           maxPixel: 1920, loader: imageLoader)
                }
            }
    }

    private func report() {
        guard row.style == .live else {
            stage.card(focusedCard, first: row.isFirstCard(focusedCard), in: row.id)
            return
        }
        let first = focusedChannel == nil || focusedChannel == services.liveTV.channels.first(where: \.available)?.id
        stage.card(focusedChannel, first: first, in: row.id)
    }

    /// A row Home kept after it emptied, while focus was in it, goes once focus has moved on.
    private func leftFocus() {
        guard row.isEmpty else { return }
        released()
    }
}

/// The focused card's words, over the rows at the top left: under the tab
/// bar on the first row, higher on the others, and cut to the room above
/// the focused row.
private struct HomeWords: View {
    let rows: TVHomeRows
    let model: HomeModel
    let stage: HomeStage
    @Environment(AppServices.self) private var services

    var body: some View {
        if case .row(let id) = stage.place ?? rows.opening ?? .end, let row = rows.row(id), let words = words(for: row) {
            let top = HomeRowsLayout.wordsTop(first: rows.isFirst(id))
            HomeWordsPanel(words: words, about: rows.wordsHaveAbout(id))
                .frame(maxHeight: HomeRowsLayout.top(row.style) - 24 - top, alignment: .topLeading)
                .padding(.leading, TVLayout.gutter)
                .padding(.top, top)
                .accessibilityIdentifier("homeWords")
        }
    }

    /// The focused card's words; on the Live TV row, the focused channel's programme.
    private func words(for row: ScreenRow) -> TVFocusWords? {
        let key = stage.cards[row.id]
        guard row.style == .live else {
            // A card from another server says so in its facts: "On Cabin", "from Cabin".
            var words = TVFocusWords.words(for: row, card: key)
            if let line = model.whereLine(row: row, card: key) { words?.facts.append(line) }
            return words
        }
        if key == TVLiveHomeRow.guideKey { return .fullGuide }
        return services.homeChannel(key).map { TVFocusWords(channel: $0, now: .now) }
    }
}

/// The focused card's words: its kicker, the title, the episode, its facts
/// (time left in gold, when it ends, the rating), two lines about it and
/// what is next on a channel. A title too long for its line takes two a
/// size smaller, with one line about it. They change at once with the
/// focus. VoiceOver reads them as one element. No key legend: Select,
/// Play/Pause and the long press are the system's, and the card shows where
/// Select goes.
private struct HomeWordsPanel: View {
    let words: TVFocusWords
    /// A line about the title: not over a row of posters first under the tab bar.
    let about: Bool
    private static let width: CGFloat = 1100

    var body: some View {
        ViewThatFits(in: .horizontal) {
            panel(aboutLines: 2) {
                Text(words.title).font(.tv(.title1)).tracking(-1.5).lineLimit(1)
            }
            panel(aboutLines: 1) {
                Text(words.title).font(.tv(.title2)).lineLimit(2).frame(maxWidth: 1000, alignment: .leading)
            }
        }
        .frame(maxWidth: Self.width, alignment: .topLeading)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(shown.accessibilityLabel)
    }

    /// The words as drawn: without the line about the title where it isn't shown.
    private var shown: TVFocusWords {
        var shown = words
        if !about { shown.overview = "" }
        return shown
    }

    private func panel(aboutLines: Int, @ViewBuilder title: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 16) {
            if let kicker = words.kicker {
                TVKicker(text: kicker, color: words.live ? Palette.text : Palette.gold, live: words.live)
                    .frame(maxWidth: Self.width, alignment: .leading)
            }
            title().foregroundStyle(Palette.text)
            if let subtitle = words.subtitle {
                Text(subtitle).font(.tv(.headline)).foregroundStyle(Palette.textSecondary).lineLimit(1)
                    .frame(maxWidth: Self.width, alignment: .leading)
            }
            if words.lead != nil || !words.facts.isEmpty || words.rating != nil || !words.after.isEmpty {
                FactsLine(lead: words.lead, parts: words.facts, rating: words.rating, after: words.after)
                    .frame(maxWidth: Self.width, alignment: .leading)
                    .padding(.top, 8)
            }
            if about, !words.overview.isEmpty {
                Text(words.overview)
                    .font(.tv(.body))
                    .foregroundStyle(Palette.textSecondary)
                    .lineLimit(aboutLines)
                    .frame(maxWidth: 860, alignment: .leading)
                    .padding(.top, 6)
                    // The first to give way when the row below needs the room.
                    .layoutPriority(-1)
            }
            if let next = words.next {
                Text(next).font(.tv(.caption1)).foregroundStyle(Palette.muted).lineLimit(1)
                    .frame(maxWidth: Self.width, alignment: .leading)
            }
        }
    }
}

/// The focused card's picture behind the whole screen, or its programme's
/// on the Live TV row; nothing behind the end.
private struct HomeBackdrop: View {
    let rows: TVHomeRows
    let stage: HomeStage
    @Environment(AppServices.self) private var services

    var body: some View {
        if case .row(let id) = stage.place ?? rows.opening ?? .end, let row = rows.row(id), let picture = picture(for: row) {
            ScreenBackdrop(url: picture.pictureURL ?? services.library.imageURL(picture.picturePath, size: .w1280, on: picture.server), seed: picture.seed)
        }
    }

    private func picture(for row: ScreenRow) -> RowPanel? {
        let key = stage.cards[row.id]
        guard row.style == .live else { return RowPanel.panel(for: row, card: key) }
        if key == TVLiveHomeRow.guideKey { return nil }
        return services.homeChannel(key).map { RowPanel(channel: $0, now: .now) }
    }
}

private extension AppServices {
    /// The Live TV row's focused channel, the first with nothing focused yet; nil on Guide.
    @MainActor func homeChannel(_ key: String?) -> LiveChannel? {
        guard key != TVLiveHomeRow.guideKey else { return nil }
        let channels = liveTV.channels.filter(\.available)
        return channels.first { $0.id == key } ?? channels.first
    }
}

/// After the last row: its line, "That's everything on Home" and the
/// buttons that follow, in the next row's place; with focus, the end: the
/// title, Edit rows and Back to the top, and the totals. The buttons are
/// below the screen until then, in the scroll, where ▼ from the last row
/// finds them.
private struct HomeEnd: View {
    let home: HomeData
    let model: HomeModel
    let stage: HomeStage
    let opening: TVHomeRows.Place?
    let editRows: () -> Void
    @FocusState private var button: EndButton?

    private enum EndButton { case editRows, backToTop }

    /// Where ▼ into the end lands: Edit rows, the first button, wherever on
    /// the row above focus was.
    private var firstButton: EndButton { model.canEditRows ? .editRows : .backToTop }

    var body: some View {
        let focused = stage.place == .end
        ZStack(alignment: .topLeading) {
            RowHeading(title: HomeEndScreen.title, detail: HomeEndScreen.buttonsLine(canEditRows: model.canEditRows))
                .opacity(focused ? 0 : 1)
                .accessibilityHidden(focused)
            VStack(alignment: .leading, spacing: 24) {
                Text(HomeEndScreen.title)
                    .font(.tv(.title2))
                    .foregroundStyle(Palette.text)
                    .accessibilityAddTraits(.isHeader)
                Text(HomeEndScreen.message)
                    .font(.tv(.body))
                    .foregroundStyle(Palette.textSecondary)
                    .frame(maxWidth: 860, alignment: .leading)
                HStack(spacing: 24) {
                    if model.canEditRows {
                        TVEditRowsButton(action: editRows)
                            .focused($button, equals: .editRows)
                    }
                    Button(HomeEndScreen.backToTop) {
                        if let opening { stage.focus(opening, firstCard: true) }
                    }
                    .buttonStyle(TVButtonStyle())
                    .focused($button, equals: .backToTop)
                    .accessibilityIdentifier("homeBackToTop")
                }
                .padding(.top, 16)
                .defaultFocus($button, firstButton, priority: .userInitiated)
                // Focus coming in lands on the button nearest the card it
                // came from, whatever `defaultFocus` says: move it to the first.
                .onChange(of: button) { old, new in
                    if old == nil, new != nil, new != firstButton { button = firstButton }
                }
                // Across the width, so Up and Down reach the buttons from anywhere on the row above.
                .frame(maxWidth: .infinity, alignment: .leading)
                .focusSection()
                Text(home.totalsLine())
                    .font(.tv(.caption2))
                    .foregroundStyle(Palette.muted)
                    .padding(.top, 16)
            }
            .padding(.top, HomeRowsLayout.endLine)
        }
        .padding(.horizontal, TVLayout.gutter)
        .frame(maxWidth: .infinity, minHeight: HomeRowsLayout.endHeight, alignment: .topLeading)
        .focusSection()
        .modifier(PlaceFocus(place: .end, stage: stage))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("homeEnd")
    }
}

/// The focused card's picture behind the whole screen, darkened at the left
/// for the words and at the foot for the rows.
private struct ScreenBackdrop: View {
    let url: URL?
    let seed: String

    var body: some View {
        CrossfadeArtwork(url: url, seed: seed, maxPixel: 1920)
            .frame(width: 1920, height: 1080)
            .overlay(BackdropGlow(width: 1920, height: 1080))
            .overlay(LinearGradient(stops: [.init(color: Palette.ground.opacity(0.96), location: 0), .init(color: Palette.ground.opacity(0.82), location: 0.34), .init(color: Palette.ground.opacity(0.2), location: 0.66), .init(color: Palette.ground.opacity(0), location: 1)], startPoint: .leading, endPoint: .trailing))
            .overlay(LinearGradient(stops: [.init(color: Palette.ground.opacity(0), location: 0.3), .init(color: Palette.ground.opacity(0.86), location: 0.62), .init(color: Palette.ground, location: 0.86)], startPoint: .top, endPoint: .bottom))
            .clipped()
            .accessibilityHidden(true)
    }
}

/// The warm light over a backdrop's top right: gold fading out over 900 pt.
/// SwiftUI draws a radial gradient on the main thread, a pixel at a time,
/// at the size of its view: at 1400 × 660 pt on every screen of Home, this
/// one was 110 of the 240 ms that the first page turn kept the main thread
/// (tvOS 27.2 simulator, 2026-11-18). So it is drawn a tenth of the size
/// and scaled up, which a light this soft doesn't show: under Home's first
/// screen no pixel changed by more than 2 in 255.
private struct BackdropGlow: View {
    let width: CGFloat
    let height: CGFloat
    private static let shrink: CGFloat = 10

    var body: some View {
        RadialGradient(colors: [Palette.gold.opacity(0.10), .clear], center: UnitPoint(x: 0.74, y: 0.3), startRadius: 0, endRadius: 900 / Self.shrink)
            .frame(width: width / Self.shrink, height: height / Self.shrink)
            .scaleEffect(Self.shrink)
            .frame(width: width, height: height)
    }
}

/// Home while it loads: shapes where the words, the first row's name and
/// its cards will be, so nothing jumps when they arrive, and which server it
/// is asking, where the next row's name will be. Nothing here takes focus,
/// so focus stays on the Home tab and Back still works.
private struct HomeLoading: View {
    @Environment(AppServices.self) private var services

    var body: some View {
        ZStack(alignment: .topLeading) {
            VStack(alignment: .leading, spacing: 0) {
                Skeleton(width: 640, height: 76)
                Skeleton(width: 420, height: 38).padding(.top, 20)
                Skeleton(width: 520, height: 30).padding(.top, 22)
                Skeleton(width: 820, height: 28).padding(.top, 28)
                Skeleton(width: 600, height: 28).padding(.top, 12)
            }
            .padding(.top, HomeRowsLayout.wordsTop(first: true))
            VStack(alignment: .leading, spacing: 0) {
                Skeleton(width: 300, height: 34)
                // Five and the next cut by the screen's edge, as the row will be.
                HStack(spacing: TVLayout.cardSpacing) {
                    ForEach(0..<6, id: \.self) { _ in Skeleton(width: TVCardWidth.wide, height: 180) }
                }
                .padding(.top, 33)
                .frame(width: 1920 - TVLayout.gutter, alignment: .leading)
                .clipped()
            }
            .padding(.top, HomeRowsLayout.top(.continue))
            Text(TVHomeWords.loading(serverName: services.servers.current?.server.name))
                .font(.tv(.caption1))
                .foregroundStyle(Palette.muted)
                .padding(.top, HomeRowsLayout.rowFoot + HomeRowsLayout.gap + 4)
        }
        .padding(.leading, TVLayout.gutter)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .overlay(alignment: .topLeading) { TabBarAccessories() }
        .ignoresSafeArea()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Loading Home")
        .accessibilityIdentifier("homeLoading")
    }

    private struct Skeleton: View {
        let width: CGFloat
        let height: CGFloat

        var body: some View {
            RoundedRectangle(cornerRadius: 14)
                .fill(LinearGradient(colors: [Palette.surfaceRaised, Color(hex: 0x232327), Palette.surfaceRaised], startPoint: .leading, endPoint: .trailing))
                .frame(width: width, height: height)
        }
    }
}


/// A Home state with words and buttons at the left of the screen, under the
/// tab bar: the server didn't answer, or it has nothing yet. It opens with
/// focus on its first button, the thing to try.
private struct HomeStatePage<Buttons: View>: View {
    let systemImage: String
    let title: String
    let message: String
    var note: String?
    @ViewBuilder let buttons: () -> Buttons
    @Environment(Navigator.self) private var navigator
    @FocusState private var holdsFocus: Bool

    var body: some View {
        ZStack(alignment: .topLeading) {
            VStack(alignment: .leading, spacing: 24) {
                Image(systemName: systemImage)
                    .font(.system(size: 64, weight: .regular))
                    .foregroundStyle(Palette.muted)
                    .accessibilityHidden(true)
                Text(title).font(.tv(.title2)).foregroundStyle(Palette.text).accessibilityAddTraits(.isHeader)
                Text(message).font(.tv(.body)).foregroundStyle(Palette.textSecondary).frame(maxWidth: 860, alignment: .leading)
                HStack(spacing: 24) { buttons() }
                    .padding(.top, 16)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .focusSection()
                    .focused($holdsFocus)
                if let note {
                    Text(note).font(.tv(.caption1)).foregroundStyle(Palette.muted).frame(maxWidth: 1000, alignment: .leading).padding(.top, 8)
                }
            }
            .padding(.leading, TVLayout.gutter)
            .padding(.top, 300)
            TabBarAccessories()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .ignoresSafeArea()
        .task {
            guard navigator.tab == .home else { return }
            await Task.yield()
            holdsFocus = true
        }
    }
}

/// Home when the server didn't answer: which server, why in words, Try again
/// and Switch server. On an Apple TV with profiles and other accounts to
/// choose, it says whose account is on the server and offers Choose another
/// account, which opens Settings' Account on this profile.
private struct HomeProblem: View {
    let message: String
    let retry: () async -> Void
    @Environment(ServersModel.self) private var servers
    @Environment(AppServices.self) private var services
    @Environment(AppFlow.self) private var flow
    @Environment(Navigator.self) private var navigator

    /// The profile's words, when there are other accounts to choose and the server doesn't answer.
    private var profileDown: (title: String, message: String)? {
        guard let profiles = services.profiles, TVHomeWords.unreachable(message), profiles.accounts().count > 1,
              let user = services.auth.user, let server = services.servers.current?.server else { return nil }
        return (ProfileWords.downTitle(server.name), ProfileWords.downBody(name: user.name, server: server.name))
    }

    var body: some View {
        let profile = profileDown
        HomeStatePage(
            systemImage: Symbol.offline.name,
            title: profile?.title ?? TVHomeWords.failedTitle(serverName: services.servers.current?.server.name, message: message),
            message: profile?.message ?? TVHomeWords.failedMessage(message),
            note: profile == nil ? nil : ProfileWords.choosingChanges
        ) {
            Button(TVHomeWords.tryAgain) { Task { await retry() } }
                .buttonStyle(TVButtonStyle(kind: .primary))
                .accessibilityIdentifier("homeTryAgain")
            if profile != nil {
                Button(ProfileWords.chooseAnother) {
                    flow.opensProfileAccount = true
                    navigator.select(.settings)
                }
                .buttonStyle(TVButtonStyle())
                .accessibilityIdentifier("homeChooseAccount")
            } else {
                Button(TVHomeWords.switchServer) { servers.presented = true }
                    .buttonStyle(TVButtonStyle())
                    .accessibilityIdentifier("homeSwitchServer")
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("homeProblem")
    }
}

/// Home on a server with nothing to watch yet: what the library says, Check
/// again, Watch live TV when it has Live TV, and the address for whoever
/// runs the server.
private struct HomeNothingYet: View {
    let model: HomeModel
    let liveAvailable: Bool
    @Environment(AppServices.self) private var services
    @Environment(Navigator.self) private var navigator

    var body: some View {
        let empty = model.emptyState ?? .unavailable
        HomeStatePage(
            systemImage: "film.stack",
            title: empty.title,
            message: empty.message(isAdmin: model.isAdmin),
            note: model.offersSetup ? services.servers.current.map { TVHomeWords.setupLine(address: $0.server.displayAddress) } : nil
        ) {
            Button(TVHomeWords.checkAgain) { Task { await model.refresh() } }
                .buttonStyle(TVButtonStyle(kind: .primary))
                .accessibilityIdentifier("homeCheckAgain")
            if liveAvailable {
                Button(TVHomeWords.watchLiveTV) { navigator.select(.liveTV) }
                    .buttonStyle(TVButtonStyle())
                    .accessibilityIdentifier("homeWatchLive")
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("homeFirstRun")
    }
}
