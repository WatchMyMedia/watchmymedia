import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// The TV Shows or Movies grid: a title search, the
/// filter, genre and (for movies) decade chips, a Sort menu, and three
/// posters a row, a page at a time. Long-press a poster to mark it. On iPad
/// a collapsible filter panel sits beside the adaptive
/// grid, and the A–Z bar jumps using the server's whole-list offsets. From
/// API level 22 the library's rows sit above the grid, with Edit rows after
/// them and the grid as All movies or All shows;
/// a title search hides them. From API level 52 the page's ⋯ and a poster's
/// menu offer Select: taps tick posters, and what can be done to all of
/// them takes the tabs' place (iPhone) or the top bar's (iPad).
struct LibraryScreen: View {
    let type: LibraryType
    @Environment(AppServices.self) private var services
    @Environment(Navigator.self) private var navigator
    @Environment(BulkDeleteRuns.self) private var runs

    var body: some View {
        let services = services
        LibraryView(model: LibraryModel(library: services.library, navigator: navigator, type: type, rows: services.rows,
                                        oneCard: OneCardContext(services: services, choices: CopyChoices())),
                    selection: TitleSelection(bulk: services.bulk, watchlists: services.watchlists, downloads: services.downloads, library: services.library,
                                              admin: { services.auth.user?.isAdmin == true }, session: { downloadSession(services) },
                                              device: downloadsDevice(services.client), runs: runs))
    }
}

/// The account and server a download sheet belongs to, so it doesn't carry over a switch.
@MainActor func downloadSession(_ services: AppServices) -> String? {
    guard let user = services.auth.user, let server = services.servers.current?.server else { return nil }
    return "\(server.baseURL.absoluteString)|\(server.id)|\(user.id)"
}

private struct LibraryView: View {
    @State var model: LibraryModel
    @State var selection: TitleSelection
    @Environment(AppServices.self) private var services
    @Environment(\.horizontalSizeClass) private var sizeClass
    /// The poster under the pointer (iPad), whose circle shows.
    @State private var hovered: String?

    @State private var width: CGFloat = 0
    @State private var filtersExpanded = true
    @State private var filterSheet = false
    @State private var editingRows = false

    private var wide: Bool { sizeClass.isWide }
    private var panelAvailable: Bool { wide && width >= PadLayout.sideBySide }
    private var panelVisible: Bool { panelAvailable && filtersExpanded && !model.noLibrary }
    private var margin: CGFloat { wide ? PadLayout.margin : 16 }

    /// Three posters a row on iPhone; on iPad as many as fit at 170 pt or more.
    private var columns: [GridItem] {
        wide
            ? [GridItem(.adaptive(minimum: PadLayout.posterMinimum), spacing: 16, alignment: .top)]
            : Array(repeating: GridItem(.flexible(), spacing: 8, alignment: .top), count: 3)
    }

    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            if panelVisible {
                ScrollView { filterPanel.padding(PadLayout.margin) }
                    .frame(width: 220)
                    .background(Palette.surface)
                    .overlay(alignment: .trailing) { Rectangle().fill(Palette.separator).frame(width: 1) }
            }
            ScrollViewReader { proxy in
                VStack(alignment: .leading, spacing: wide ? 14 : 0) {
                    if wide && !model.noLibrary && !arranged {
                        resultsHeader
                        if !model.letters.isEmpty { alphabet }
                    }
                    ScrollView {
                        VStack(alignment: .leading, spacing: wide ? 14 : 12) {
                            // Selecting is the grid's: its rows step aside.
                            if arranged && !model.isSearching && !selecting { rowsSection(proxy) }
                            if !wide && !model.noLibrary {
                                chips
                                resultsHeader
                            } else if wide && arranged {
                                resultsHeader
                                if !model.letters.isEmpty { alphabet }
                            }
                            grid
                        }
                        .padding(.bottom, 24)
                    }
                    .refreshable { await model.refresh() }
                    // Selecting from a poster's menu keeps that poster in view as the rows step aside.
                    .onChange(of: selection.active) { _, active in
                        guard active, let key = model.gridItems.map(\.cardID).first(where: selection.isPicked) else { return }
                        Task { @MainActor in proxy.scrollTo(key, anchor: .center) }
                    }
                    .onChange(of: model.scrollRequestID) {
                        if let target = model.scrollTargetID { proxy.scrollTo(target, anchor: .top) }
                    }
                    // A Home row's See all opens the tab at its grid, below the tab's own rows,
                    // once the grid has loaded sorted the row's way.
                    .onChange(of: model.gridJump) {
                        Task { @MainActor in proxy.scrollTo(Self.gridAnchor, anchor: .top) }
                    }
                }
            }
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .scrollDismissesKeyboard(.immediately)
        .groundBackground()
        .navigationTitle(model.title)
        .navigationBarTitleDisplayMode(selecting ? .inline : .large)
        .modifier(NavigationSubtitle(text: selecting ? nil : model.headerCount))
        .searchable(
            text: Binding(get: { model.searchText }, set: { model.setSearchText($0) }),
            placement: wide ? .toolbar : .navigationBarDrawer(displayMode: .always),
            prompt: model.searchPrompt
        )
        .toolbar {
            if selecting {
                selectingBar
            } else {
                if wide && !model.noLibrary {
                    ToolbarItem(placement: .topBarTrailing) { sortMenu }
                }
                if offersSelect || arranged {
                    // On iPad in the empty corner, where Select all comes: beside
                    // Sort, an iPad held upright folds both into one menu.
                    ToolbarItem(placement: wide ? .topBarLeading : .topBarTrailing) { pageMenu }
                }
            }
        }
        // While selecting the actions take the tabs' place, and search
        // keeps to its button so the actions have the bar.
        .modifier(SearchMinimized(on: selecting))
        .toolbar(selecting ? .hidden : .automatic, for: .tabBar)
        .navigationBarBackButtonHidden(selecting)
        // Under the bar, so Undo sits above it.
        .selectionOverlays(selection)
        .safeAreaInset(edge: .bottom) {
            if selecting && !wide {
                SelectionBottomBar(selection: selection, downloads: offersDownload, delete: askDelete)
            }
        }
        // A filter takes what it hides out of the selection; a sort keeps it.
        .onChange(of: filterKey) { _, _ in pendingKeep = true }
        .onChange(of: model.gridItems.map(\.cardID)) { _, _ in
            guard pendingKeep, model.state.value != nil else { return }
            pendingKeep = false
            selection.keep(listed)
        }
        .autocorrectionDisabled()
        .sheet(isPresented: $filterSheet) {
            NavigationStack {
                ScrollView { filterPanel.padding(24) }
                    .groundBackground()
                    .navigationTitle("Filters")
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { filterSheet = false } } }
            }
            .presentationDetents([.large])
        }
        .task { await model.run() }
        .messageToast($model.message)
        .noticeAlert($model.notice)
        .sheet(isPresented: $editingRows) {
            if let screen = model.screen { RowEditorSheet(screen: screen, screenName: model.title) }
        }
        // With rows above the grid, the iPad's filter panel starts folded away.
        .onChange(of: arranged) { _, now in if now { filtersExpanded = false } }
    }

    /// The library's rows are arranged (API level 22).
    private var arranged: Bool { model.canEditRows }

    // MARK: Selecting

    @State private var pendingKeep = false
    @State private var heldKeys = HeldKeys()

    private var selecting: Bool { selection.active }
    /// The server takes several at once (API level 52).
    private var offersSelect: Bool { selection.available && !model.noLibrary }
    private var offersDownload: Bool { model.type == .movie && services.downloads.canDownload }
    private var filterKey: String { "\(model.filter)|\(model.genre ?? "")|\(model.decade.map(String.init) ?? "")|\(model.searchText)" }

    /// The grid's posters as the selection lists them, in the order drawn.
    private var listed: [(key: String, title: SelectedTitle)] {
        model.gridItems.map { ($0.cardID, SelectedTitle($0, inUse: $0.server == nil)) }
    }

    private var allTicked: Bool { selection.allSelected(model.gridItems.map(\.cardID)) }

    /// The page's ⋯: Select, then Edit rows.
    private var pageMenu: some View {
        Menu {
            if offersSelect {
                Button { selection.start() } label: { Label("Select", symbol: .select) }
                    .accessibilityIdentifier("library-select")
            }
            if arranged {
                Button { editingRows = true } label: { Label("Edit rows", symbol: .edit) }
            }
        } label: {
            Image(symbol: .more)
                .font(.system(size: 17, weight: .semibold))
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(Rectangle())
        }
        .menuOrder(.fixed)
        .accessibilityLabel("More for \(model.title)")
        .accessibilityIdentifier("library-more")
    }

    /// Select all, the count and Cancel; on iPad the actions too, in words.
    @ToolbarContentBuilder private var selectingBar: some ToolbarContent {
        ToolbarItem(placement: .topBarLeading) {
            Button(allTicked ? "Deselect all" : "Select all") {
                if allTicked { selection.deselect(model.gridItems.map(\.cardID)) } else { selection.selectAll(listed) }
            }
            .keyboardShortcut("a", modifiers: .command)
            .accessibilityIdentifier("select-all")
        }
        // The count takes the title's place.
        ToolbarItem(placement: .principal) { countText }
        if wide { SelectionPadActions(selection: selection, downloads: offersDownload, delete: askDelete) }
        // Where the system lets it, Cancel stays in the bar and the actions
        // go into its ⋯ first.
        if #available(iOS 27.0, *) {
            ToolbarItem(placement: .topBarTrailing) { cancelButton }
                .visibilityPriority(.high)
        } else {
            ToolbarItem(placement: .topBarTrailing) { cancelButton }
        }
    }

    private var cancelButton: some View {
        Button("Cancel") { selection.cancel() }
            .keyboardShortcut(.cancelAction)
            .accessibilityIdentifier("select-cancel")
    }

    private var countText: some View {
        Text(selection.countLine)
            .font(.system(size: 17, weight: .semibold))
            .foregroundStyle(Palette.text)
            .monospacedDigit()
            .lineLimit(1)
            .fixedSize()
            .accessibilityAddTraits(.updatesFrequently)
            .accessibilityIdentifier("select-count")
    }

    private func askDelete() {
        Task {
            let away = await services.auth.adminAccess() == .away
            selection.askDelete(away: away, account: services.auth.user?.name)
        }
    }

    /// A tap while selecting ticks; Shift takes everything from the last
    /// ticked to it, Command ticks it alone (with a keyboard, iPad).
    private func tap(_ item: BrowseItem, shift: Bool = false, command: Bool = false) {
        let title = SelectedTitle(item, inUse: item.server == nil)
        if !selecting {
            guard shift || command, offersSelect else { model.open(item); return }
            selection.start(with: item.cardID, title)
            return
        }
        if shift { selection.extend(to: item.cardID, in: listed) } else { selection.tick(item.cardID, title) }
    }

    /// The rows, Edit rows, and the grid's heading.
    private func rowsSection(_ proxy: ScrollViewProxy) -> some View {
        VStack(alignment: .leading, spacing: 22) {
            ForEach(model.shownRows) { row in
                ArrangedRow(row: row, actions: rowActions(proxy))
            }
            EditRowsButton(title: "Edit rows") { editingRows = true }
                .padding(.horizontal, margin)
            VStack(alignment: .leading, spacing: 12) {
                RowSeparator()
                Text(model.allTitle)
                    .scaledFont(wide ? 26 : 20, weight: wide ? .bold : .semibold)
                    .foregroundStyle(Palette.text)
                    .accessibilityAddTraits(.isHeader)
            }
            .padding(.horizontal, margin)
            .id(Self.gridAnchor)
        }
        .padding(.top, 8)
    }

    private static let gridAnchor = "allItems"

    /// A row's See all: a list's page, or the grid below with the row's sort and filters.
    private func rowActions(_ proxy: ScrollViewProxy) -> RowActions {
        RowActions(
            open: { model.open($0) },
            openEpisode: { model.open($0) },
            playEpisode: { model.play($0) },
            resume: { model.resume($0) },
            setWatched: { await model.setWatched($0, $1) },
            seeAll: { row in
                guard let link = row.seeAll, let words = model.seeAll(row) else { return nil }
                return RowSeeAll(words: words) {
                    Task {
                        await model.open(link)
                        if case .library = link { withAnimation { proxy.scrollTo(Self.gridAnchor, anchor: .top) } }
                    }
                }
            }
        )
    }

    private var resultsHeader: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                if wide { filterButton }
                Text(model.resultLine ?? "")
                    .scaledFont(13)
                    .foregroundStyle(Palette.muted)
                    .lineLimit(wide ? 2 : 1)
                Spacer(minLength: 8)
                if !wide { sortMenu }
            }
            // Other servers: still asking, one that didn't answer (with Try again), one that can't filter.
            if let line = model.otherServersLine {
                HStack(spacing: 8) {
                    Text(line).scaledFont(12).foregroundStyle(Palette.muted).lineLimit(2)
                    if model.merged?.retryable != nil {
                        Button { Task { await model.retryOtherServer() } } label: { TryAgainLabel() }
                            .buttonStyle(SmallGhostButtonStyle())
                    }
                }
                .accessibilityIdentifier("library-other-servers")
            }
        }
        .padding(.horizontal, margin)
    }

    private var filterButton: some View {
        Button {
            if panelAvailable { filtersExpanded.toggle() } else { filterSheet = true }
        } label: {
            Label("Filters · \(model.activeFilterCount)", symbol: .filter)
                .scaledFont(15, weight: .semibold)
                .foregroundStyle(Palette.gold)
                .frame(minHeight: 44)
        }
        .accessibilityValue(panelVisible ? "Expanded" : "Collapsed")
        .accessibilityHint(panelAvailable ? "Shows or hides the filter panel" : "Opens filters")
    }

    private var alphabet: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 0) {
                ForEach(model.letters, id: \.letter) { letter in
                    Button { Task { await model.jump(to: letter) } } label: {
                        Text(letter.letter)
                            .scaledFont(13, weight: .semibold)
                            .foregroundStyle(model.selectedLetter == letter.letter ? Palette.ground : Palette.muted)
                            .frame(minWidth: 44, minHeight: 44)
                            .background(model.selectedLetter == letter.letter ? Palette.gold : .clear, in: RoundedRectangle(cornerRadius: 8))
                    }
                    .accessibilityLabel("Jump to \(letter.letter)")
                    .accessibilityAddTraits(model.selectedLetter == letter.letter ? .isSelected : [])
                }
            }
        }
        .contentMargins(.horizontal, margin, for: .scrollContent)
        .scrollIndicators(.hidden)
        .stopsAtVerticalBar()
    }

    private var filterPanel: some View {
        VStack(alignment: .leading, spacing: 22) {
            VStack(alignment: .leading, spacing: 4) {
                DetailHeading(title: "Show or quality")
                // The API accepts one of these choices, not independent status and quality filters.
                ForEach(model.filters, id: \.self) { filter in
                    filterOption(filter.label, selected: model.filter == filter) {
                        Task { await model.setFilter(filter) }
                    }
                }
            }
            if !model.genres.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    DetailHeading(title: "Genre")
                    ForEach(model.genres, id: \.self) { genre in
                        filterOption(genre, selected: model.genre == genre, count: model.genreCounts[genre]) { Task { await model.toggleGenre(genre) } }
                    }
                }
            }
            if !model.decades(includingShows: true).isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    DetailHeading(title: "Decade")
                    ForEach(model.decades(includingShows: true), id: \.self) { decade in
                        filterOption(decadeLabel(decade), selected: model.decade == decade) { Task { await model.toggleDecade(decade) } }
                    }
                }
            }
            Button("Clear filters") { Task { await model.clearFilters() } }
                .buttonStyle(GhostButtonStyle(height: 44))
                .disabled(!model.isFiltered)
        }
    }

    private func filterOption(_ text: String, selected: Bool, count: Int? = nil, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 10) {
                Image(systemName: selected ? "checkmark.circle.fill" : "circle")
                    .foregroundStyle(selected ? Palette.gold : Palette.faint)
                Text(text).foregroundStyle(selected ? Palette.gold : Palette.textSecondary)
                Spacer(minLength: 0)
                if let count { Text(formatCount(count)).foregroundStyle(Palette.muted).monospacedDigit() }
            }
            .scaledFont(15)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private var chips: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 8) {
                ForEach(model.filters, id: \.self) { filter in
                    Chip(filter.label, selected: model.filter == filter) { Task { await model.setFilter(filter) } }
                }
                if !model.genres.isEmpty {
                    chipDivider
                    ForEach(model.genres, id: \.self) { genre in
                        Chip(genre, selected: model.genre == genre) { Task { await model.toggleGenre(genre) } }
                    }
                }
                let decades = model.decades(includingShows: wide)
                if !decades.isEmpty {
                    chipDivider
                    ForEach(decades, id: \.self) { decade in
                        Chip(decadeLabel(decade), selected: model.decade == decade) { Task { await model.toggleDecade(decade) } }
                    }
                }
            }
        }
        .contentMargins(.horizontal, margin, for: .scrollContent)
        .scrollIndicators(.hidden)
        .stopsAtVerticalBar()
    }

    private var chipDivider: some View {
        Rectangle().fill(Palette.outline).frame(width: 1, height: 24).accessibilityHidden(true)
    }

    private var sortMenu: some View {
        Menu {
            Picker("Sort by", selection: Binding(get: { model.sort }, set: { sort in Task { await model.setSort(sort) } })) {
                ForEach(model.sorts, id: \.self) { Text($0.label).tag($0) }
            }
        } label: {
            HStack(spacing: 4) {
                Text(model.sortLabel)
                Image(symbol: .opensList).font(.system(size: 12, weight: .bold))
            }
            .scaledFont(15, weight: .semibold)
            .foregroundStyle(Palette.gold)
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .accessibilityLabel("Sort by")
        .accessibilityValue(model.sort.label)
    }

    @ViewBuilder private var grid: some View {
        switch model.state {
        case .loading:
            ProgressView()
                .tint(Palette.muted)
                .frame(maxWidth: .infinity)
                .padding(.top, 80)
        case .failed(let message):
            ErrorState(message: message, retry: model.retry)
                .padding(.top, 40)
        case .loaded(let grid):
            if grid.items.isEmpty {
                empty
            } else {
                LazyVGrid(columns: columns, spacing: wide ? 18 : 14) {
                    ForEach(model.gridItems, id: \.gridID) { item in
                        // A keyboard's Shift or Command with the click (iPad).
                        Button { tap(item, shift: heldKeys.shift, command: heldKeys.command) } label: {
                            // Every signed-in server's titles, one card each; one only another server has says so.
                            PosterCard(item: item, imageURL: services.library.imageURL(item.posterPath, size: .w342, on: item.server), compact: true,
                                       server: item.server.flatMap { model.serverName($0) }.map(OneCardWords.on),
                                       picked: selecting ? selection.isPicked(item.cardID) : nil,
                                       circleOnHover: offersSelect && hovered == item.cardID)
                        }
                        .buttonStyle(CardButtonStyle())
                        .onHover { inside in
                            if inside { hovered = item.cardID } else if hovered == item.cardID { hovered = nil }
                        }
                        // The circle under the pointer starts selecting with this poster ticked.
                        .overlay(alignment: .topLeading) {
                            if !selecting && offersSelect && hovered == item.cardID {
                                Button { selection.start(with: item.cardID, SelectedTitle(item, inUse: item.server == nil)) } label: {
                                    Color.clear.frame(width: 44, height: 44).contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                                .accessibilityLabel("Select \(item.title)")
                            }
                        }
                        .accessibilityAddTraits(selecting && selection.isPicked(item.cardID) ? .isSelected : [])
                        .accessibilityHint(selecting ? "Double-tap to \(selection.isPicked(item.cardID) ? "deselect" : "select")" : "")
                        .contextMenu {
                            if !selecting {
                                if offersSelect {
                                    Button { selection.start(with: item.cardID, SelectedTitle(item, inUse: item.server == nil)) } label: {
                                        Label("Select", symbol: .select)
                                    }
                                }
                                if item.watchTarget != nil {
                                    WatchToggleButton(watched: item.watched) { await model.setWatched(item, $0) }
                                }
                                WatchlistMenuButton(item)
                            }
                        }
                        .id(item.cardID)
                        .onAppear { Task { await model.itemAppeared(item) } }
                    }
                }
                .gesture(HeldKeysReader(keys: heldKeys))
                .padding(.horizontal, margin)
                .padding(.top, 2)
                more
            }
        }
    }

    @ViewBuilder private var more: some View {
        if let error = model.moreError {
            VStack(spacing: 8) {
                Text(error).scaledFont(13).foregroundStyle(Palette.muted).multilineTextAlignment(.center)
                Button { Task { await model.retryMore() } } label: { TryAgainLabel() }
                    .buttonStyle(GhostButtonStyle(height: 44, fullWidth: false))
            }
            .frame(maxWidth: .infinity)
            .padding(16)
        } else if model.loadingMore {
            ProgressView().tint(Palette.muted).frame(maxWidth: .infinity).padding(16)
        }
    }

    private var empty: some View {
        let words = model.emptyMessage
        return VStack(spacing: 4) {
            EmptyState(systemImage: model.isFiltered ? "line.3.horizontal.decrease" : (model.type == .tv ? "tv" : "film"), title: words.title, message: words.message)
            if model.isFiltered && !model.noLibrary {
                Button("Clear filters") { Task { await model.clearFilters() } }
                    .buttonStyle(GhostButtonStyle(height: 44, fullWidth: false))
            }
        }
        .padding(.top, 40)
    }
}

/// The count under a large title ("142 shows"), where the system offers it (iOS 26).
private struct NavigationSubtitle: ViewModifier {
    let text: String?

    func body(content: Content) -> some View {
        if #available(iOS 26.0, *) {
            content.navigationSubtitle(text ?? "")
        } else {
            content
        }
    }
}

/// Search as a button in the bar, where the system offers it.
private struct SearchMinimized: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View {
        if #available(iOS 26.0, *) {
            content.searchToolbarBehavior(on ? .minimize : .automatic)
        } else {
            content
        }
    }
}
