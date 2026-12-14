import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// Home: the hero, Continue watching,
/// Recently added shows, Recently aired, Recently added and Recently
/// released movies, and the totals. Pull to refresh; long-press a card for
/// Mark watched. From API level 22 the rows come in the person's order,
/// drawn by style, with Edit Home after them.
/// On iPad the arranged rows are screens, one a
/// row: the hero beside the first row, then each row under the leading card's
/// picture and panel, then Edit rows and the totals; a vertical swipe pages.
struct HomeScreen: View {
    @Environment(AppServices.self) private var services
    @Environment(Navigator.self) private var navigator

    var body: some View {
        HomeView(model: HomeModel(library: services.library, auth: services.auth, navigator: navigator, rows: services.rows, servers: services.servers, ai: services.ai,
                                  requests: services.requests, oneCard: OneCardContext(services: services, choices: CopyChoices()), undoesRemoval: true))
    }
}

private struct HomeView: View {
    @State var model: HomeModel
    @Environment(AppServices.self) private var services
    @Environment(Navigator.self) private var navigator
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.imageLoader) private var imageLoader
    @Environment(AIStore.self) private var ai

    @State private var width: CGFloat = 0
    @State private var showAllContinue = false
    @State private var setupPage: URL?
    @State private var editingRows = rowEditorLaunch
    /// The iPad's screen on view, by index: 0 the hero's, then one per row after the first
    /// (and Tonight's titles worth asking for after Tonight's), then the end screen.
    @State private var page: Int?
    /// Each row's leading card, by row id, for the panel above it.
    @State private var leadingCards: [String: String] = [:]
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    /// The iPad's screens fade out and back in for a move with Reduce Motion on.
    @State private var screensFaded = false
    /// The safe area under the screens, which run to the bottom edge.
    @State private var bottomInset: CGFloat = 0

    private var sideBySide: Bool { wide && width >= PadLayout.sideBySide }
    private var wide: Bool { sizeClass.isWide }
    private var margin: CGFloat { wide ? PadLayout.margin : 16 }
    /// A 16:9 card's width: four Continue watching cards across the iPad.
    private var wideCardWidth: CGFloat { wide ? 248 : 220 }
    /// Continue watching beside the hero: 362 pt on the iPad held wide (from
    /// `PadLayout.landscape`), about a third of the page below that, as on
    /// the iPhone Duo's inner screen (DuoOpenHome).
    private var continueWidth: CGFloat {
        width >= PadLayout.landscape ? 362 : min(362, ((width - 2 * margin) * 0.36).rounded())
    }
    private var liveAvailable: Bool { services.liveTV.capabilities?.available == true }
    /// A tab bar along the bottom (the iPhone Duo upright, DuoTallHome), which
    /// each screen keeps clear of; on iPad only the home indicator is there,
    /// and the next row's line sits 16 pt above the edge, as the boards draw it.
    private var bottomBar: CGFloat { bottomInset > 24 ? bottomInset : 0 }

    /// No server, but downloads to watch: as soon as the
    /// server check fails, not only when Home's own request times out.
    private var offline: Bool {
        model.showsOffline(reachable: services.servers.reachable, downloads: services.downloads.enabled)
    }

    /// The iPad draws an arranged Home as screens.
    private var screensShown: Bool {
        guard wide, let home = model.state.value else { return false }
        return home.isArranged && !home.isEmpty
    }

    var body: some View {
        Group {
            if offline {
                HomeOfflineView(downloads: DownloadsModel(downloads: services.downloads, navigator: navigator, device: downloadsDevice(services.client)), retry: model.retry)
            } else {
                content
            }
        }
        .groundBackground()
        .navigationTitle("Home")
        // The screens take the whole height; the large title would take a screen's top.
        .navigationBarTitleDisplayMode(screensShown ? .inline : .large)
        .toolbar { avatar }
        .task { await model.run() }
        // Continue watching and Recently added, for the system's search.
        .indexesInSpotlight(model.state.value.map(SpotlightSource.home))
        // Continue watching, for the widgets and the Resume control.
        .publishesWidgets(model.state.value)
        // "Removed from Continue watching" with Undo.
        .overlay {
            UndoBanner(shown: model.removal.map { UndoBanner.Shown(id: $0.id, text: $0.text, systemImage: "minus.circle") },
                       identifier: "continue") { await model.undoRemoval() }
        }
        .messageToast($model.message)
        .noticeAlert($model.notice)
        .inAppSafari(url: $setupPage)
        .onChange(of: setupPage) { old, new in
            if old != nil && new == nil { Task { await model.refresh() } }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active && model.state.value?.isEmpty == true { Task { await model.refresh() } }
        }
        .sheet(isPresented: $editingRows) { RowEditorSheet(screen: .home, screenName: "Home") }
        // Request, from Tonight's titles worth asking for.
        .sheet(item: RequestSheet.presenting($model.requestSheet, centred: wide)) { sheet in
            RequestSheet(model: sheet, centred: wide) {
                model.requestSheetClosed(sheet)
                model.requestSheet = nil
            }
        }
    }

    private var content: some View {
        VStack(spacing: 0) {
            if model.state.value == nil { LiveHomeRow(); LiveOnNowRow() }
            LoadableView(model.state, retry: model.retry) { home in
                if wide && home.isArranged && !home.isEmpty {
                    screens(home)
                        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
                        // A rotation changes the screens' height, and the scroll view keeps its
                        // offset rather than its page: put the screen on view back at its top.
                        .onChange(of: width) { old, _ in
                            guard old > 0, let current = page, current > 0 else { return }
                            page = nil
                            Task { @MainActor in page = current }
                        }
                } else {
                    ScrollView {
                        // With several servers, the one in use, under the title.
                        HomeServerName()
                        // Arranged, Live TV is a row in its place.
                        if !home.isArranged || home.isEmpty { LiveHomeRow() }
                        if home.isEmpty {
                            LiveOnNowRow()
                            firstRun
                        } else if home.isArranged {
                            arrangedRows(home)
                        } else {
                            rows(home)
                        }
                    }
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
                    .refreshable { await model.refresh() }
                }
            }
        }
    }

    private var firstRun: some View {
        let empty = model.emptyState ?? .unavailable
        return VStack(spacing: 16) {
            EmptyState(systemImage: "film.stack", title: empty.title, message: empty.message(isAdmin: model.isAdmin))
            if empty == .scanning { ProgressView().tint(Palette.gold).accessibilityLabel("Scanning the library") }
            if model.offersSetup, let url = services.servers.current?.server.baseURL {
                Button("Open the web page") { setupPage = url }
                    .buttonStyle(PrimaryButtonStyle())
                    .accessibilityIdentifier("homeOpenWeb")
            }
            Button { Task { await model.refresh() } } label: { Label(checkAgainTitle, symbol: .tryAgain) }
                .buttonStyle(GoldTextButtonStyle())
                .frame(minHeight: 44)
                .accessibilityIdentifier("homeCheckAgain")
        }
        .frame(maxWidth: 520)
        .padding(.horizontal, margin)
        .padding(.top, wide ? 80 : 48)
        .frame(maxWidth: .infinity)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("homeFirstRun")
    }

    /// The account button: the person's initial, which opens Servers.
    @ToolbarContentBuilder private var avatar: some ToolbarContent {
        if model.initial != nil {
            if #available(iOS 26.0, *) {
                ToolbarItem(placement: .topBarTrailing) { AccountButton(tab: .home) }
                    .sharedBackgroundVisibility(.hidden)
            } else {
                ToolbarItem(placement: .topBarTrailing) { AccountButton(tab: .home) }
            }
        }
    }

    private func url(_ path: String?, _ size: ImageSize) -> URL? {
        services.library.imageURL(path, size: size)
    }

    // MARK: The iPad's screens

    /// One of the iPad's screens.
    private enum PadScreen {
        /// The hero and the first row, or the first row's own screen without a hero.
        case start
        /// A further row's screen, by its place among the rows.
        case row(Int)
        /// Tonight's titles worth asking for, after Tonight's screen: the
        /// row's screen has no room for them under its panel.
        case worthAsking(Int)
        case end
    }

    /// A screen with the key the ForEach knows it by.
    private struct KeyedScreen {
        let screen: PadScreen
        let key: String
    }

    /// The screens in order, each after the row it follows.
    private func padScreens(_ rows: [ScreenRow]) -> [KeyedScreen] {
        var screens = [KeyedScreen(screen: .start, key: "start")]
        for index in rows.indices {
            if index > 0 { screens.append(KeyedScreen(screen: .row(index), key: "row-\(rows[index].id)")) }
            if !model.worthAsking(rows[index]).isEmpty {
                screens.append(KeyedScreen(screen: .worthAsking(index), key: "worth-\(rows[index].id)"))
            }
        }
        return screens + [KeyedScreen(screen: .end, key: "end")]
    }

    /// What the line at a screen's foot names, and the screen it pages to.
    private func nextScreen(after page: Int, _ screens: [KeyedScreen], rows: [ScreenRow]) -> (name: String, page: Int) {
        let name = switch screens.indices.contains(page + 1) ? screens[page + 1].screen : .end {
        case .row(let index): rows[index].screenName
        case .worthAsking: AIWords.worthAskingTitle
        case .start, .end: HomeEndScreen.name
        }
        return (name, page + 1)
    }

    /// The paging screens: the hero and the first row, a screen per further row, the end screen.
    private func screens(_ home: HomeData) -> some View {
        let rows = home.drawnRows(liveTV: liveAvailable, offers: !model.tonightAnswered)
        let pads = padScreens(rows)
        let endPage = pads.count - 1
        return ScrollView(.vertical) {
            VStack(spacing: 0) {
                // By the row's id, as the screens were before: a row coming or going keeps the others'.
                ForEach(Array(pads.enumerated()), id: \.element.key) { page, screen in
                    let next = nextScreen(after: page, pads, rows: rows)
                    Group {
                        switch screen.screen {
                        case .start:
                            // Without a hero (nothing added lately), the first row has a screen of its own like the others.
                            if home.hero == nil, let first = rows.first {
                                rowScreen(first, index: 0, rows: rows, next: next)
                            } else {
                                startScreen(home, rows: rows, next: next)
                            }
                        case .row(let index):
                            rowScreen(rows[index], index: index, rows: rows, next: next)
                        case .worthAsking(let index):
                            worthAskingScreen(rows[index], next: next)
                        case .end:
                            endScreen(home, rows: rows)
                        }
                    }
                    .id(page)
                }
            }
            .scrollTargetLayout()
            .opacity(screensFaded ? 0 : 1)
        }
        .scrollTargetBehavior(.paging)
        .scrollPosition(id: $page)
        .scrollIndicators(.hidden)
        // The screens run to the bottom edge: paging steps by the scroll view's bounds, and a
        // bottom inset would leave each screen that much taller than a page, so the next
        // screen's top would show under the next-row line.
        .ignoresSafeArea(edges: .bottom)
        // Read outside: inside, the scroll view that ignores it sees none.
        .onGeometryChange(for: CGFloat.self) { $0.safeAreaInsets.bottom } action: { bottomInset = $0 }
        .refreshable { await model.refresh() }
        .overlay(alignment: .trailing) { screenDots(count: endPage + 1) }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("homeScreens")
    }

    /// Screen 1: the hero beside the first row's panel at the hero's height
    /// (Pad2HomeStart), or, when the first row is not Continue watching or
    /// the width is portrait's, the hero over the first row (Pad2HomeStartPortrait).
    private func startScreen(_ home: HomeData, rows: [ScreenRow], next: (name: String, page: Int)) -> some View {
        let beside = sideBySide ? home.continueBesideHero(liveTV: liveAvailable) : nil
        return VStack(alignment: .leading, spacing: 16) {
            if let hero = home.hero, let beside {
                HStack(alignment: .top, spacing: 24) {
                    heroCard(hero, home: home, fillsHeight: true)
                    continuePanel(beside, counter: rowCounter(index: 0, of: rows.count), limit: 6)
                        .frame(width: continueWidth)
                }
                .frame(maxHeight: .infinity)
                .padding(.horizontal, margin)
                .padding(.top, 8)
            } else {
                if let hero = home.hero {
                    heroCard(hero, home: home, fillsHeight: true)
                        .frame(maxHeight: .infinity)
                        .padding(.horizontal, margin)
                        .padding(.top, 8)
                }
                if let first = rows.first {
                    arrangedRow(first, index: 0, rows: rows)
                }
            }
            nextRowLine(next.name, to: next.page)
        }
        .screen()
    }

    /// A row's screen: the leading card's picture and panel above the row (Pad2HomeRow, Pad2HomeRowPortrait).
    private func rowScreen(_ row: ScreenRow, index: Int, rows: [ScreenRow], next: (name: String, page: Int)) -> some View {
        let key = leadingCards[row.id]
        let panel = panel(for: row, card: key)
        return VStack(alignment: .leading, spacing: 16) {
            if let panel {
                LeadPanel(panel: panel, imageURL: panel.pictureURL ?? url(panel.picturePath, .w1280), compact: !sideBySide, perform: perform)
                    .frame(maxHeight: .infinity)
                    .padding(.horizontal, margin)
                    .padding(.top, 8)
                    .accessibilityIdentifier("homeLeadPanel-\(row.id)")
            } else {
                Spacer(minLength: 0)
            }
            arrangedRow(row, index: index, rows: rows)
            nextRowLine(next.name, to: next.page)
        }
        .screen()
        // The cards either side are fetched ahead, so a swipe does not flash the placeholder.
        .task(id: key) {
            for neighbour in RowPanel.neighbours(for: row, card: key) {
                await Artwork.prefetch(neighbour.pictureURL ?? url(neighbour.picturePath, .w1280), maxPixel: 1600, loader: imageLoader)
            }
        }
    }

    /// Tonight's titles worth asking for, a screen of their own after Tonight's.
    private func worthAskingScreen(_ row: ScreenRow, next: (name: String, page: Int)) -> some View {
        VStack(alignment: .leading, spacing: 16) {
            if let actions = rowActions.worthAsking {
                TonightWorthAsking(asks: model.worthAsking(row), actions: actions)
                    .padding(.horizontal, margin)
                    .padding(.top, 24)
            }
            Spacer(minLength: 0)
            nextRowLine(next.name, to: next.page)
        }
        .screen()
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("homeWorthAsking")
    }

    /// The last screen: Edit rows, Back to the top and the totals.
    private func endScreen(_ home: HomeData, rows: [ScreenRow]) -> some View {
        VStack(alignment: .leading, spacing: 16) {
            Text(HomeEndScreen.title)
                .scaledFont(30, weight: .bold)
                .foregroundStyle(Palette.text)
                .accessibilityAddTraits(.isHeader)
            Text(HomeEndScreen.message)
                .scaledFont(15)
                .lineSpacing(4)
                .foregroundStyle(Palette.textSecondary)
            HStack(spacing: 10) {
                if model.canEditRows {
                    EditRowsButton(title: HomeEndScreen.editRows) { editingRows = true }
                }
                Button(HomeEndScreen.backToTop) { goToPage(0) }
                    .buttonStyle(GhostButtonStyle(height: 44, fullWidth: false))
                    .accessibilityIdentifier("homeBackToTop")
            }
            .padding(.top, 4)
            Text(home.totalsLine())
                .scaledFont(13)
                .foregroundStyle(Palette.faint)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, 12)
        }
        .frame(maxWidth: 720, alignment: .leading)
        .padding(.horizontal, margin)
        .padding(.bottom, bottomBar)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
        .screen()
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("homeEnd")
    }

    private func arrangedRow(_ row: ScreenRow, index: Int, rows: [ScreenRow]) -> some View {
        // Tonight's titles worth asking for have a screen of their own here.
        var actions = rowActions
        actions.worthAsking = nil
        return ArrangedRow(
            row: row, actions: actions, counter: rowCounter(index: index, of: rows.count),
            leading: Binding(get: { leadingCards[row.id] }, set: { leadingCards[row.id] = $0 })
        )
        // Its own height: a horizontal scroll view would take all the screen left over the panel.
        .fixedSize(horizontal: false, vertical: true)
    }

    /// The panel for a row's leading card; the Live TV row's is the leading channel's programme.
    private func panel(for row: ScreenRow, card key: String?) -> RowPanel? {
        guard row.style == .live else { return RowPanel.panel(for: row, card: key) }
        let channels = services.liveTV.channels.filter(\.available)
        guard let channel = channels.first(where: { $0.id == key }) ?? channels.first else { return nil }
        return RowPanel(channel: channel, now: .now)
    }

    /// What a panel's button, or its picture, does.
    private func perform(_ action: RowPanel.Action) {
        switch action {
        case .open(let item): model.open(item)
        case .openShow(let id): navigator.open(.show(id: id))
        case .openEpisode(let episode): model.open(episode)
        case .playEpisode(let episode): model.play(episode)
        case .resume(let item): model.resume(item)
        case .openPage(let item): model.openPage(of: item)
        case .watchChannel(let id):
            if let channel = services.liveTV.channels.first(where: { $0.id == id }) { navigator.playLive(.init(channel: channel)) }
        case .openGuide: navigator.select(.liveTV)
        }
    }

    /// Pages to the screen at `index` for a button: a slide, or with Reduce
    /// Motion a fade out, the jump, and a fade back in.
    private func goToPage(_ index: Int) {
        guard reduceMotion else {
            withAnimation(.easeInOut(duration: 0.35)) { page = index }
            return
        }
        withAnimation(.easeOut(duration: 0.15)) { screensFaded = true } completion: {
            page = index
            withAnimation(.easeIn(duration: 0.15)) { screensFaded = false }
        }
    }

    /// The next row's name along the bottom edge, with a chevron; tapping it pages there (Pad2HomeRow's `.peek`).
    private func nextRowLine(_ name: String, to index: Int) -> some View {
        Button {
            goToPage(index)
        } label: {
            HStack(spacing: 8) {
                Image(systemName: "chevron.down").font(.system(size: 13, weight: .semibold))
                Text(name).lineLimit(1)
                Spacer(minLength: 0)
            }
            .scaledFont(13, weight: .semibold)
            .foregroundStyle(Palette.muted)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .overlay(alignment: .top) { Rectangle().fill(Palette.separator).frame(height: 1) }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.leading, margin)
        .padding(.trailing, 40)
        // Above the home indicator, or the tab bar, since the screens run under them.
        .padding(.bottom, 16 + bottomBar)
        .accessibilityLabel(nextRowLabel(name))
        .accessibilityHint("Shows that row")
        .accessibilityIdentifier("homeNextRow-\(index - 1)")
    }

    /// The screen dots along the right edge: the one on view is a gold bar.
    private func screenDots(count: Int) -> some View {
        let current = page ?? 0
        return VStack(spacing: 10) {
            ForEach(0..<count, id: \.self) { index in
                Capsule()
                    .fill(index == current ? Palette.gold : .white.opacity(0.28))
                    .frame(width: 6, height: index == current ? 22 : 6)
            }
        }
        .padding(.trailing, 14)
        .animation(.easeOut(duration: 0.2), value: current)
        .accessibilityElement()
        .accessibilityLabel("Screen \(current + 1) of \(count)")
        .accessibilityIdentifier("homeScreenDots")
    }

    // MARK: Fixed rows (older servers) and the iPhone's arranged rows

    private func rows(_ home: HomeData) -> some View {
        LazyVStack(alignment: .leading, spacing: 22) {
            if sideBySide, let hero = home.hero, !home.continueWatching.isEmpty {
                HStack(alignment: .top, spacing: 24) {
                    heroCard(hero, home: home)
                    continuePanel(home.continueWatching)
                        .frame(width: continueWidth)
                }
                .padding(.horizontal, margin)
            } else if let hero = home.hero {
                heroCard(hero, home: home).padding(.horizontal, margin)
            }
            if !home.continueWatching.isEmpty && (!sideBySide || home.hero == nil || showAllContinue) {
                CardRow(continueWatchingTitle, spacing: wide ? 18 : 12) {
                    ForEach(home.continueWatching) { item in ContinueCard(item: item, actions: rowActions, width: wideCardWidth) }
                }
            }
            // With listings, On now follows Continue watching; without, the channel row stays at the top.
            LiveOnNowRow()
            if !home.recentlyAddedShows.isEmpty {
                posterRow(recentlyAddedTitle, detail: tvShowsDetail, items: home.recentlyAddedShows, library: .tvShows)
            }
            if !home.recentlyAired.isEmpty {
                CardRow(recentlyAiredTitle, detail: episodesDetail, spacing: wide ? 18 : 12) {
                    ForEach(home.recentlyAired) { episode in EpisodeRowCard(episode: episode, actions: rowActions, width: wideCardWidth) }
                }
            }
            if !home.recentlyAddedMovies.isEmpty {
                posterRow(recentlyAddedTitle, detail: moviesDetail, items: home.recentlyAddedMovies, library: .movies)
            }
            if !home.recentlyReleased.isEmpty {
                CardRow(recentlyReleasedTitle, detail: moviesDetail, spacing: wide ? 18 : 12, seeAll: seeAll(.movies)) {
                    ForEach(home.recentlyReleased) { item in WideItemCard(item: item, actions: rowActions, width: wideCardWidth, date: formatDate(item.releaseDate)) }
                }
            }
            VStack(alignment: .leading, spacing: 12) {
                RowSeparator()
                Text(home.totalsLine())
                    .scaledFont(12)
                    .foregroundStyle(Palette.faint)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(.horizontal, margin)
            .padding(.top, 4)
        }
        .padding(.top, 8)
        .padding(.bottom, 24)
        .frame(maxWidth: wide ? PadLayout.homeMaximum : .infinity)
        .frame(maxWidth: .infinity)
    }

    /// From API level 22 on iPhone: the hero, the rows in the person's order,
    /// Edit Home, and the totals. (The iPad draws them as screens, above.)
    private func arrangedRows(_ home: HomeData) -> some View {
        let drawn = home.drawnRows(liveTV: liveAvailable, offers: !model.tonightAnswered)
        // A VStack: rows a LazyVStack makes ahead of the scroll lose their cards (iOS 27).
        return VStack(alignment: .leading, spacing: 22) {
            if let hero = home.hero {
                heroCard(hero, home: home).padding(.horizontal, margin)
            }
            ForEach(drawn) { row in
                ArrangedRow(row: row, actions: rowActions)
            }
            if model.canEditRows {
                EditRowsButton(title: "Edit Home") { editingRows = true }
                    .padding(.horizontal, margin)
            }
            VStack(alignment: .leading, spacing: 12) {
                RowSeparator()
                Text(home.totalsLine())
                    .scaledFont(12)
                    .foregroundStyle(Palette.faint)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(.horizontal, margin)
            .padding(.top, 4)
        }
        .padding(.top, 8)
        .padding(.bottom, 24)
        .frame(maxWidth: .infinity)
    }

    /// What the arranged rows' cards do. Every row with a link Home can open
    /// has See all, on iPhone as on iPad: a
    /// list's page, or the library's tab at its grid, sorted the row's way.
    private var rowActions: RowActions {
        RowActions(
            open: { model.open($0) },
            openEpisode: { model.open($0) },
            playEpisode: { model.play($0) },
            resume: { model.resume($0) },
            openPage: { model.openPage(of: $0) },
            removeFromContinue: model.canRemoveFromContinueWatching ? { await model.removeFromContinueWatching($0) } : nil,
            setWatched: { await model.setWatched($0, $1) },
            seeAll: { row in
                guard let link = row.seeAll, let words = model.seeAll(row) else { return nil }
                return RowSeeAll(words: words) { model.open(link) }
            },
            serverLine: { item, server in
                if let item { return model.whereLine(item) }
                return server.flatMap { model.serverShortName($0) }.map(OneCardWords.on)
            },
            otherServers: { row in
                // The phones and tablets end the first row filled from the servers this way.
                guard model.isMerged(row), row.id == model.firstMergedRowID else { return RowServers() }
                return RowServers(asking: model.others.stillAsking, failed: model.unanswered.map { failed in
                    let server = failed.server
                    return (failed.line, { Task { @MainActor in await model.retry(server) } })
                })
            },
            tonight: TonightOfferActions(answer: { on in Task { await model.answerTonight(on) } },
                                         answering: model.tonightAnswering, error: model.tonightError, status: ai.status),
            worthAsking: TonightAskActions(asks: { model.worthAsking($0) }, canRequest: { model.canRequest($0) },
                                           request: { model.openRequest($0) })
        )
    }

    /// `fillsHeight` is the screens': the card grows to the height its screen gives it.
    private func heroCard(_ hero: Hero, home: HomeData, fillsHeight: Bool = false) -> some View {
        HomeHero(hero: hero, badges: home.heroBadges, imageURL: url(hero.backdropPath, .w1280),
                 canPlay: hero.fileID != nil, wide: wide, fillsHeight: fillsHeight, onPlay: model.playHero, onOpen: model.openHero)
    }

    /// Continue watching beside the hero: `limit` items (three on the
    /// scrolling Home, six on the first screen, where `counter` is "Row 1 of 7").
    private func continuePanel(_ items: [ContinueItem], counter: String? = nil, limit: Int = 3) -> some View {
        // The smaller stills of DuoOpenHome where the panel is narrower than the iPad's.
        let narrow = continueWidth < 340
        return VStack(alignment: .leading, spacing: narrow ? 8 : 12) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(continueWatchingTitle).scaledFont(20, weight: .semibold).foregroundStyle(Palette.text)
                if let counter { Text(counter).scaledFont(13).foregroundStyle(Palette.muted).lineLimit(1) }
                Spacer(minLength: 4)
                if counter == nil {
                    Button(showAllContinue ? "Show less" : "See all") { showAllContinue.toggle() }
                        .buttonStyle(GoldTextButtonStyle(font: .subheadline.weight(.semibold)))
                }
            }
            ForEach(items.prefix(limit), id: \.cardKey) { item in
                Button { model.resume(item) } label: {
                    HStack(spacing: narrow ? 12 : 14) {
                        Artwork(url: services.library.imageURL(item.stillPath ?? item.backdropPath, size: .w300, on: item.server), seed: item.title)
                            .frame(width: narrow ? 112 : 128, height: narrow ? 63 : 72)
                            .overlay(alignment: .bottom) { if let progress = item.shownProgress { ProgressStrip(progress: progress) } }
                            .clipShape(RoundedRectangle(cornerRadius: 8))
                        VStack(alignment: .leading, spacing: 4) {
                            Text(item.title).scaledFont(15, weight: .semibold).foregroundStyle(Palette.text).lineLimit(1)
                            Text([item.remainingLine, model.whereLine(item)].compactMap { $0 }.joined(separator: " · ")).scaledFont(13).foregroundStyle(Palette.muted).lineLimit(2)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .buttonStyle(CardButtonStyle())
                .accessibilityHint(item.playHint)
                .contextMenu { ContinueWatchingMenu(item: item, actions: rowActions) }
            }
            Spacer(minLength: 0)
        }
        .padding(narrow ? 14 : 18)
        .frame(minHeight: 360)
        .background(Palette.surface, in: RoundedRectangle(cornerRadius: 20))
        .overlay(RoundedRectangle(cornerRadius: 20).strokeBorder(Palette.separator))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("row-continue")
    }

    /// See all on older servers' fixed rows, on iPad only, as before:
    /// the row's library, which lists by date added.
    private func seeAll(_ tab: AppTab) -> (() -> Void)? {
        wide ? { navigator.select(tab) } : nil
    }

    private func posterRow(_ title: String, detail: String, items: [BrowseItem], library: AppTab) -> some View {
        CardRow(title, detail: detail, spacing: wide ? 16 : 10, seeAll: seeAll(library)) {
            ForEach(items, id: \.cardID) { item in PosterItemCard(item: item, actions: rowActions, width: wide ? 150 : 110) }
        }
    }
}

private extension View {
    /// One of the iPad Home's screens: the height of the scroll view, the full width.
    func screen() -> some View {
        frame(maxWidth: .infinity, alignment: .topLeading)
            .containerRelativeFrame(.vertical)
            .clipped()
    }
}

/// The leading card's panel above a row screen (Pad2HomeRow's "Leading title"):
/// its picture with the kicker, title, facts, two lines of overview and the
/// two buttons the hero would have for it, over a fade at the left and
/// bottom. Tapping the picture does what the first button does. `compact` is
/// portrait's: the copy runs the panel's width. VoiceOver reads it as one
/// element, then the buttons, before the row.
private struct LeadPanel: View {
    let panel: RowPanel
    let imageURL: URL?
    let compact: Bool
    let perform: (RowPanel.Action) -> Void

    var body: some View {
        ZStack(alignment: .bottomLeading) {
            CrossfadeArtwork(url: imageURL, seed: panel.seed, maxPixel: 1600)
            RadialGradient(colors: [Palette.gold.opacity(0.13), .clear], center: UnitPoint(x: 0.72, y: 0.18), startRadius: 0, endRadius: 420)
            LinearGradient(
                stops: compact
                    ? [.init(color: Palette.ground.opacity(0.6), location: 0), .init(color: Palette.ground.opacity(0), location: 0.6)]
                    : [.init(color: Palette.ground.opacity(0.92), location: 0), .init(color: Palette.ground.opacity(0.55), location: 0.5), .init(color: Palette.ground.opacity(0), location: 0.8)],
                startPoint: .leading, endPoint: .trailing
            )
            LinearGradient(stops: [.init(color: Palette.ground.opacity(0), location: compact ? 0.3 : 0.4), .init(color: Palette.ground.opacity(0.9), location: compact ? 0.82 : 1)], startPoint: .top, endPoint: .bottom)
            VStack(alignment: .leading, spacing: 8) {
                Text(panel.kicker.uppercased())
                    .scaledFont(11, weight: .bold)
                    .tracking(1.3)
                    .foregroundStyle(Palette.gold)
                    .lineLimit(1)
                Text(panel.title)
                    .scaledFont(compact ? 40 : 38, weight: .heavy)
                    .tracking(-1)
                    .foregroundStyle(Palette.text)
                    .lineLimit(2)
                    .accessibilityAddTraits(.isHeader)
                facts
                if !panel.overview.isEmpty {
                    Text(panel.overview)
                        .scaledFont(14)
                        .lineSpacing(3)
                        .foregroundStyle(Palette.textSecondary)
                        .lineLimit(2)
                }
                if !panel.buttons.isEmpty {
                    HStack(spacing: 10) {
                        ForEach(Array(panel.buttons.enumerated()), id: \.offset) { index, button in
                            if index == 0 {
                                Button { perform(button.action) } label: { PanelButtonLabel(button: button).frame(minWidth: compact ? 150 : 114) }
                                    .buttonStyle(PrimaryButtonStyle(height: 46, fullWidth: false))
                            } else {
                                Button { perform(button.action) } label: { PanelButtonLabel(button: button).frame(minWidth: compact ? 150 : 122) }
                                    .buttonStyle(GhostButtonStyle(height: 46, fullWidth: false))
                            }
                        }
                    }
                    .padding(.top, 6)
                }
            }
            .frame(maxWidth: compact ? .infinity : 620, alignment: .leading)
            .padding(EdgeInsets(top: 24, leading: 28, bottom: 24, trailing: compact ? 120 : 28))
            .accessibilityElement(children: .contain)
        }
        .frame(maxWidth: .infinity, minHeight: compact ? 420 : 300)
        .clipShape(RoundedRectangle(cornerRadius: 20))
        .contentShape(RoundedRectangle(cornerRadius: 20))
        .onTapGesture { if let action = panel.mainAction { perform(action) } }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(panel.accessibilityLabel)
    }

    private var facts: some View {
        FlowLayout(spacing: 8, lineSpacing: 4) {
            ForEach(Array(panel.facts.enumerated()), id: \.offset) { index, part in
                if index > 0 { dot }
                Text(part).scaledFont(14).foregroundStyle(Color(hex: 0xE5E5E5))
            }
            ForEach(Array(panel.tags.enumerated()), id: \.offset) { index, tag in
                if index == 0 && !panel.facts.isEmpty { dot }
                Tag(tag)
            }
            if let lead = panel.lead {
                if !panel.facts.isEmpty || !panel.tags.isEmpty { dot }
                Text(review: lead).scaledFont(14).foregroundStyle(Color(hex: 0xE5E5E5))
            } else if let score = panel.score {
                if !panel.facts.isEmpty || !panel.tags.isEmpty { dot }
                Text(score: score).scaledFont(14).foregroundStyle(Color(hex: 0xE5E5E5))
            }
        }
        .accessibilityElement(children: .combine)
    }

    private var dot: some View {
        Text("·").scaledFont(14).foregroundStyle(Palette.faint).accessibilityHidden(true)
    }
}

/// The big card at the top of Home: kicker, title, facts with the quality
/// tags, two lines of overview, Play and Go to show. The card is the full
/// width and at least 420 pt tall; the backdrop is drawn behind it at that
/// size, so a wide picture cannot push the text and buttons off the screen.
/// `wide` is the iPad's: 330 pt tall, with the copy on the left over a
/// darkened side.
private struct HomeHero: View {
    let hero: Hero
    let badges: [String]
    let imageURL: URL?
    let canPlay: Bool
    var wide = false
    /// On the iPad's first screen: as tall as the screen allows, not just 360 pt.
    var fillsHeight = false
    let onPlay: () -> Void
    let onOpen: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: wide ? 10 : 8) {
            Text(hero.kicker.uppercased())
                .scaledFont(wide ? 12 : 11, weight: .bold)
                .tracking(wide ? 1.4 : 1.3)
                .foregroundStyle(Palette.gold)
            Text(hero.title)
                .scaledFont(wide ? 44 : 30, weight: .heavy)
                .tracking(wide ? -1.1 : -0.6)
                .foregroundStyle(Palette.text)
                .lineLimit(2)
                .accessibilityAddTraits(.isHeader)
            facts
            if !hero.overview.isEmpty {
                Text(hero.overview)
                    .scaledFont(wide ? 15 : 13)
                    .lineSpacing(wide ? 3 : 2)
                    .foregroundStyle(Palette.textSecondary)
                    .lineLimit(2)
            }
            buttons
                .padding(.top, 6)
        }
        .frame(maxWidth: wide ? 620 : .infinity, alignment: .leading)
        .padding(wide ? EdgeInsets(top: 26, leading: 28, bottom: 26, trailing: 28) : EdgeInsets(top: 16, leading: 16, bottom: 16, trailing: 16))
        .frame(maxWidth: .infinity, minHeight: wide ? 360 : 420, maxHeight: fillsHeight ? .infinity : nil, alignment: .bottomLeading)
        .background { backdrop }
        .clipShape(RoundedRectangle(cornerRadius: wide ? 20 : 16))
        .contentShape(RoundedRectangle(cornerRadius: wide ? 20 : 16))
        .onTapGesture(perform: onOpen)
        .accessibilityElement(children: .contain)
    }

    /// Play and Go to show: halves of the card on iPhone, side by side at their own width on iPad.
    private var buttons: some View {
        HStack(spacing: 10) {
            if canPlay {
                Button(action: onPlay) { Label("Play", symbol: .play).frame(minWidth: wide ? 114 : nil) }
                    .buttonStyle(PrimaryButtonStyle(height: wide ? 46 : 44, fullWidth: !wide))
            }
            Button(action: onOpen) { Text(hero.pageLabel).frame(minWidth: wide ? 122 : nil) }
                .buttonStyle(GhostButtonStyle(height: wide ? 46 : 44, fullWidth: !wide))
        }
    }

    /// The backdrop with its gold light and the fade to the ground that keeps
    /// the text readable (on iPad, darker on the left, behind the copy); a
    /// background, so it takes the card's size.
    private var backdrop: some View {
        ZStack {
            Artwork(url: imageURL, seed: hero.title, maxPixel: wide ? 2000 : 1400)
            RadialGradient(colors: [Palette.gold.opacity(0.12), .clear], center: UnitPoint(x: wide ? 0.72 : 0.7, y: 0.2), startRadius: 0, endRadius: wide ? 420 : 260)
            if wide {
                LinearGradient(
                    stops: [
                        .init(color: Palette.ground.opacity(0.92), location: 0),
                        .init(color: Palette.ground.opacity(0.6), location: 0.45),
                        .init(color: Palette.ground.opacity(0), location: 0.75),
                    ],
                    startPoint: .leading, endPoint: .trailing
                )
                LinearGradient(
                    stops: [.init(color: Palette.ground.opacity(0), location: 0.5), .init(color: Palette.ground.opacity(0.9), location: 1)],
                    startPoint: .top, endPoint: .bottom
                )
            } else {
                LinearGradient(
                    stops: [.init(color: Palette.ground.opacity(0), location: 0.3), .init(color: Palette.ground.opacity(0.92), location: 0.75)],
                    startPoint: .top, endPoint: .bottom
                )
            }
        }
        .accessibilityHidden(true)
    }

    private var facts: some View {
        FlowLayout(spacing: wide ? 8 : 6, lineSpacing: 4) {
            ForEach(Array(hero.factParts.enumerated()), id: \.offset) { index, part in
                if index > 0 { dot }
                Text(part).scaledFont(wide ? 15 : 13).foregroundStyle(Color(hex: 0xE5E5E5))
            }
            ForEach(Array((badges + [hero.contentRating].compactMap { $0 }).enumerated()), id: \.offset) { index, tag in
                if index == 0 && !hero.factParts.isEmpty { dot }
                Tag(tag)
            }
        }
        .accessibilityElement(children: .combine)
    }

    private var dot: some View {
        Text("·").scaledFont(wide ? 15 : 13).foregroundStyle(Palette.faint).accessibilityHidden(true)
    }
}

/// A row panel's button: its words, with its picture where it has one.
private struct PanelButtonLabel: View {
    let button: RowPanel.Button

    var body: some View {
        if let symbol = button.symbol { Label(button.label, symbol: symbol) } else { Text(button.label) }
    }
}
