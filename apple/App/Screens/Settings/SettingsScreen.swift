import SwiftUI
import UIKit
#if DEBUG
import WMMFakes
#endif
import WMMFeatures
import WMMModel
import WMMUI

/// A page pushed from the Settings root, one per row.
enum SettingsPage: String, Hashable, CaseIterable {
    case playback, subtitles, notifications, ai, account, requests, downloads, server, inbox, about

    /// `-settingsPage` takes the pages' names, and the names of the pages
    /// they took in (Skip and Live TV are Playback's; This iPhone and
    /// Signed-in devices are Account & devices').
    init?(launchName: String) {
        switch launchName {
        case "skip", "liveTV": self = .playback
        case "thisDevice", "devices": self = .account
        default: self.init(rawValue: launchName)
        }
    }

    /// The page a root row opens; nil for Home rows, which is a sheet.
    init?(_ destination: SettingsDestination) {
        switch destination {
        case .playback: self = .playback
        case .languages: self = .subtitles
        case .notifications: self = .notifications
        case .homeRows: return nil
        case .ai: self = .ai
        case .account: self = .account
        case .requests: self = .requests
        case .downloads: self = .downloads
        case .server: self = .server
        case .inbox: self = .inbox
        case .about: self = .about
        }
    }
}

/// A page pushed on iPhone without its row's link: by `-settingsPage`, from
/// outside Settings, or by a match in Search settings, which opens it at a setting.
private struct SettingsOpening: Hashable, Identifiable {
    let page: SettingsPage
    var mark: SettingsMark?
    var id: Self { self }
}

/// Settings: the root is
/// the hub, in the web's groups and order. The account at the top opens
/// Account & devices; then You, This iPhone, Server and About, each row with
/// how things stand at its right. On iPad the root is
/// the sidebar of a split view and the page it selects stands beside it. Link
/// a TV and Add a server are tasks in a sheet over either (Add a server
/// stays in the iPad's detail column).
struct SettingsScreen: View {
    @Environment(AppServices.self) private var services
    @Environment(\.horizontalSizeClass) private var sizeClass

    var body: some View {
        let model = SettingsModel(
            servers: services.servers, auth: services.auth, preferences: services.preferences,
            facts: .current(client: services.client)
        )
        Group {
            if sizeClass.isWide {
                SettingsSplit(model: model)
            } else {
                SettingsRoot(model: model, rows: services.rows, liveTV: { services.liveTV.capabilities?.withheld != true })
            }
        }
        .modifier(SettingsTasks())
    }
}

/// `-settingsPage playback` (DEBUG) opens a page at launch, for screenshots.
private let launchPage = ScreenshotLaunch.value(after: "-settingsPage").flatMap(SettingsPage.init(launchName:))

/// `-settingsSearch sub` (DEBUG) opens Settings with that typed in Search settings, for screenshots.
private let launchQuery = ScreenshotLaunch.value(after: "-settingsSearch")

/// The tasks Settings starts, presented here so that both widths share them
/// and a window resized in the middle of one keeps its place: their models
/// live in ``AppFlow``. Link a TV is a sheet while the Settings tab's path
/// asks for it (from Account & devices, sign-in or a link); Add a server is
/// a sheet on a compact width and the detail column's on a regular one.
/// Servers opens here too while Settings is showing: a switch from a
/// server's page or the Downloads list that couldn't reach the server says
/// so there, with Try again.
private struct SettingsTasks: ViewModifier {
    @Environment(Navigator.self) private var navigator
    @Environment(AppFlow.self) private var flow
    @Environment(AppServices.self) private var services
    @Environment(ServersModel.self) private var servers
    @Environment(\.horizontalSizeClass) private var sizeClass

    func body(content: Content) -> some View {
        // Read here, in the body, so Settings is drawn again when Servers opens.
        let serversHere = ServersPresenter.current(navigator, flow, servers) == .settings
        content
            .sheet(isPresented: Binding(get: { flow.addingServer == nil && navigator.pendingLinkTV != nil },
                                        set: { if !$0 { closeLinkTV() } })) {
                LinkTVSheet(model: flow.linkTVModel(auth: services.auth, code: navigator.pendingLinkTV?.code,
                                                    serverName: services.servers.current?.server.name), close: closeLinkTV)
            }
            .sheet(isPresented: Binding(get: { !sizeClass.isWide && flow.addingServer != nil },
                                        set: { if !$0 { flow.closeAddServerSheet() } })) {
                if let adding = flow.addingServer {
                    AddServerSheet(model: adding)
                }
            }
            .sheet(isPresented: Binding(get: { serversHere }, set: { if !$0 { servers.presented = false } })) {
                ServersView()
            }
    }

    private func closeLinkTV() {
        flow.forgetLinkTV()
        navigator.setPath(navigator.path(for: .settings).filter { if case .linkTV = $0 { false } else { true } }, for: .settings)
    }
}

/// The iPad's Settings: the root as the sidebar, the selected page (Playback
/// at first) beside it.
private struct SettingsSplit: View {
    @State private var model: SettingsModel
    @State private var selection: SettingsPage? = launchPage ?? .playback
    /// The setting a match in Search settings opened the page at.
    @State private var mark: SettingsMark?
    @State private var columns = NavigationSplitViewVisibility.all
    @Environment(Navigator.self) private var navigator
    @Environment(AppFlow.self) private var flow
    @Environment(AppServices.self) private var services

    init(model: SettingsModel) {
        _model = State(initialValue: model)
    }

    var body: some View {
        NavigationSplitView(columnVisibility: $columns) {
            SettingsRoot(model: model, selection: $selection, mark: $mark, rows: services.rows, liveTV: { services.liveTV.capabilities?.withheld != true })
                .disabled(flow.addingServer != nil)
                .navigationBarTitleDisplayMode(.large)
                .navigationSplitViewColumnWidth(min: 320, ideal: 372, max: 420)
        } detail: {
            NavigationStack {
                if let adding = flow.addingServer {
                    AddServerSettingsPage(model: adding)
                } else if let selection {
                    SettingsPageView(page: selection, model: model)
                        .environment(\.settingsMark, mark)
                }
            }
            // A page of the sidebar's choosing starts at its root: a server's page
            // pushed over Server doesn't stay up over Playback.
            .id(selection)
        }
        .navigationSplitViewStyle(.balanced)
        .onChange(of: flow.addingServer != nil, initial: true) { _, adding in
            if adding { selection = .server }
        }
        // Your requests, the Inbox and Downloads, asked for by a link or the
        // request sheet, are pages of the split view rather than pushed screens.
        .onChange(of: navigator.path(for: .settings), initial: true) { _, path in
            let page: SettingsPage? = switch path.last {
            case .myRequests?: .requests
            case .inbox?: .inbox
            case .downloads?: .downloads
            default: nil
            }
            guard let page else { return }
            selection = page
        }
        // Keep those pages in the shared path so a narrower iPad window
        // opens the same page in the compact NavigationStack.
        .onChange(of: selection) { _, _ in
            guard navigator.pendingLinkTV == nil else { return }
            navigator.setPath(requestRoute.map { [$0] } ?? [], for: .settings)
        }
    }

    private var requestRoute: Route? {
        switch selection {
        case .requests?: .myRequests
        case .inbox?: .inbox
        case .downloads?: .downloads
        default: nil
        }
    }
}

/// A Settings page by name. Your requests, Downloads and Audio & subtitles
/// say why they aren't offered when the server or the account keeps them
/// out, since a link can still open them.
struct SettingsPageView: View {
    let page: SettingsPage
    let model: SettingsModel
    @Environment(AppServices.self) private var services
    /// The setting Search settings opened the page at, if it did.
    @Environment(\.settingsMark) private var mark
    /// The mark this page has scrolled to: coming back to the page doesn't scroll again.
    @State private var scrolled: UUID?
    /// The setting ringed now (`settingAnchor`).
    @State private var ringing: SettingsAnchor?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.settingsSheetDone) private var sheetDone

    var body: some View {
        // The page scrolls to the setting and times its ring, not the setting's
        // row: a List makes a row only once it is on screen, so a row below the
        // fold can't ask for itself.
        ScrollViewReader { proxy in
            content
                .environment(\.settingsRinging, ringing)
                .task(id: mark?.id) { await reveal(proxy) }
        }
        // In Settings' sheet, Done on every page as on its root.
        .toolbar {
            if let done = sheetDone {
                ToolbarItem(placement: .confirmationAction) {
                    Button(SettingsWords.done, action: done).accessibilityIdentifier("settings-sheet-done")
                }
            }
        }
    }

    private func reveal(_ proxy: ScrollViewProxy) async {
        guard let mark, scrolled != mark.id else { return }
        scrolled = mark.id
        // Let the page arrive (pushed, or beside the iPad's list) first.
        try? await Task.sleep(for: SettingsMark.arrival)
        guard !Task.isCancelled else { return }
        if reduceMotion {
            proxy.scrollTo(mark.anchor, anchor: .center)
        } else {
            withAnimation(.easeInOut(duration: SettingsMark.scrolling.seconds)) { proxy.scrollTo(mark.anchor, anchor: .center) }
            // The ring starts once the scroll has arrived, so it is seen for its whole two seconds.
            try? await Task.sleep(for: SettingsMark.scrolling)
        }
        guard !Task.isCancelled else { return }
        ringing = mark.anchor
        try? await Task.sleep(for: .seconds(2))
        // With reduced motion the ring goes without fading.
        if reduceMotion { ringing = nil } else { withAnimation(.easeOut(duration: 0.6)) { ringing = nil } }
    }

    @ViewBuilder private var content: some View {
        switch page {
        case .playback: PlaybackSettingsPage(model: model)
        case .subtitles:
            if let reason = services.keptOut(.languages) {
                KeptOutPage(title: model.languagesTitle, reason: reason)
            } else {
                LanguageSettingsPage(model: model)
            }
        case .notifications:
            if let reason = services.keptOut(.notifications) {
                KeptOutPage(title: NewEpisodeWords.title, reason: reason)
            } else {
                NotificationSettingsPage(model: model)
            }
        case .ai: AISettingsPage()
        case .account: AccountSettingsPage(model: model)
        case .server: ServerSettingsPage(model: model)
        case .about: AboutSettingsPage(model: model)
        case .requests: RequestsPage()
        case .inbox: InboxScreen()
        case .downloads: DownloadsPage()
        }
    }
}

/// Your requests, or why there are none to make here.
struct RequestsPage: View {
    @Environment(AppServices.self) private var services

    var body: some View {
        if let reason = services.keptOut(.requests) { KeptOutPage(title: SettingsWords.yourRequests, reason: reason) } else { MyRequestsScreen() }
    }
}

/// Downloads, or why this account may not download.
struct DownloadsPage: View {
    @Environment(AppServices.self) private var services

    var body: some View {
        if let reason = services.keptOut(.downloads) { KeptOutPage(title: SettingsWords.downloads, reason: reason) } else { DownloadsScreen() }
    }
}

/// The root. On iPhone its rows push their pages; given a `selection` (the
/// iPad's sidebar) they select them instead, and the selected row is gold.
/// Search settings sits at the top, always shown: typing filters the root
/// to the matching groups, each a card with its matching settings, and a
/// match opens its page at the setting.
private struct SettingsRoot: View {
    @State private var model: SettingsModel
    private let selection: Binding<SettingsPage?>?
    /// The iPad's: the setting a match opened the page beside the list at.
    private let markBinding: Binding<SettingsMark?>?
    /// The page pushed without a tap on its row: `-settingsPage` at launch,
    /// one asked for from outside Settings, or a match's.
    @State private var openPage = launchPage.map { SettingsOpening(page: $0) }
    @State private var editingRows = false
    /// Home's rows, for the row's "7 shown · 4 hidden".
    @State private var homeRows: RowEditorModel
    /// Your requests, for the row's "2 waiting".
    @State private var myRequests: MyRequestsModel?
    /// Add language from the Next step card.
    @State private var addingLanguage = false
    /// What is typed in Search settings. It stays while a match's page is
    /// open, so Back comes back to the matches, and goes on leaving Settings.
    @State private var query = launchQuery ?? ""
    @State private var searching = false
    @FocusState private var fieldFocused: Bool
    /// The match last opened, still marked among the matches.
    @State private var lastOpened: String?
    @Environment(Navigator.self) private var navigator
    @Environment(AppFlow.self) private var flow
    @Environment(AppServices.self) private var services
    @Environment(LiveExtrasStore.self) private var extras
    @Environment(NotificationRouter.self) private var notifier
    @Environment(FollowsStore.self) private var follows
    @Environment(AIStore.self) private var ai
    @Environment(\.openURL) private var openURL

    /// - Parameter liveTV: whether the person has Live TV; without it Home rows leaves its row out.
    init(model: SettingsModel, selection: Binding<SettingsPage?>? = nil, mark: Binding<SettingsMark?>? = nil, rows: any RowsRepository,
         liveTV: @escaping @MainActor () -> Bool = { true }) {
        _model = State(initialValue: model)
        _homeRows = State(initialValue: RowEditorModel(rows: rows, screen: .home, screenName: "Home", liveTV: liveTV))
        self.selection = selection
        markBinding = mark
    }

    var body: some View {
        let facts = hubFacts
        // Nothing searchable typed (nothing, or only spaces and punctuation): the whole root.
        let found = SettingsSearch.typedWords(query).isEmpty
            ? nil
            : settingsIndex(facts).matches(query, serverSettingsOpen: model.serverSettingsRow?.enabled == true)
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                if let found {
                    matches(found.groups, count: found.count)
                } else {
                    hub(facts)
                }
            }
            .padding(.horizontal, selection == nil ? 16 : 0)
            .padding(.bottom, 16)
        }
        .contentMargins(.horizontal, selection == nil ? 0 : 24, for: .scrollContent)
        .scrollBounceBehavior(.basedOnSize)
        .scrollDismissesKeyboard(.interactively)
        .groundBackground()
        .navigationTitle("Settings")
        .searchable(text: $query, isPresented: $searching, placement: .navigationBarDrawer(displayMode: .always),
                    prompt: SettingsSearchWords.prompt)
        .searchFocused($fieldFocused)
        .autocorrectionDisabled()
        .textInputAutocapitalization(.never)
        // Return on an iPad's keyboard opens the first match, as Enter does on the web. On
        // iPhone the keyboard's Search key only puts the keyboard away, as iOS's own does.
        .onSubmit(of: .search) {
            guard selection != nil, let first = found?.groups.first else { return }
            if first.matched { openGroup(first.row) } else if let setting = first.settings.first { open(setting) }
        }
        // The count is a status: VoiceOver says it as it changes.
        .onChange(of: found?.count) { _, count in
            guard let count else { return }
            AccessibilityNotification.Announcement(SettingsSearchWords.count(count)).post()
        }
        .onChange(of: found == nil) { _, cleared in if cleared { lastOpened = nil } }
        // Leaving Settings forgets what was typed.
        .onChange(of: navigator.tab) { _, tab in
            guard tab != .settings else { return }
            query = ""
            searching = false
        }
        // ⌘F: the cursor in Search settings while this root shows.
        .onAppear { navigator.settingsFieldsShown += 1 }
        .onDisappear { navigator.settingsFieldsShown -= 1 }
        .onChange(of: navigator.settingsFieldRequested, initial: true) { _, requested in
            guard requested else { return }
            navigator.settingsFieldRequested = false
            fieldFocused = true
        }
        .task { if launchQuery != nil { searching = true } }
        .navigationDestination(item: selection == nil ? $openPage : .constant(nil)) { opening in
            SettingsPageView(page: opening.page, model: model)
                .environment(\.settingsMark, opening.mark)
        }
        // A page asked for from outside Settings (Manage servers, in Servers).
        .onChange(of: flow.settingsPage, initial: true) { _, page in
            guard let page else { return }
            flow.settingsPage = nil
            show(page, mark: nil)
        }
        .task(id: flow.addingServer != nil) {
            if flow.addingServer == nil { await model.loadSessions() }
        }
        .sheet(isPresented: $editingRows, onDismiss: { Task { await homeRows.load() } }) {
            RowEditorSheet(screen: .home, screenName: "Home")
        }
        .task(id: flow.addingServer != nil) {
            if flow.addingServer == nil { await model.loadPreferences() }
        }
        // Whether this admin may open Server settings and the server has passkeys, so search finds them.
        .task(id: flow.addingServer != nil) {
            if flow.addingServer == nil { await model.loadAccountStatus() }
        }
        .task(id: services.rows.available) {
            if services.rows.available { await homeRows.load() }
        }
        .task(id: services.requests.options.hasYourRequests) {
            guard services.requests.options.hasYourRequests else { return }
            let requests = myRequests ?? MyRequestsModel(requests: services.requests)
            myRequests = requests
            await requests.refresh()
        }
        .task { await notifier.refreshStatus() }
        // The Notifications row's "3 shows".
        .task(id: follows.available) { if follows.available { await follows.refresh() } }
        .sheet(isPresented: $addingLanguage) { AddLanguageSheet(model: model, list: .audio) }
    }

    /// The root at rest: the account, a Next step, the banner, the groups and the footer.
    @ViewBuilder private func hub(_ facts: SettingsHubFacts) -> some View {
        accountCard

        // One Next step, only when there is something to do.
        if let step = settingsNextStep(facts) { nextStepCard(step) }
        // The server can't be reached: what shows is what was last saved.
        if let banner = model.banner {
            SettingsBanner(kind: .problem, title: banner.title, message: banner.body,
                           action: (SettingsWords.tryAgain, { Task { await model.retry() } }))
                .accessibilityIdentifier("settings-banner")
        }

        // The web's groups and order, each row with how it stands (SettingsHub in the Kit).
        ForEach(settingsHub(facts)) { group in
            self.group(group.title) {
                ForEach(group.rows) { row in hubRow(row) }
            }
        }

        Text(settingsFooter(deviceName: model.deviceName, user: displayedUser, serverName: displayedServer?.name))
            .font(.caption)
            .foregroundStyle(Palette.faint)
            .multilineTextAlignment(.center)
            .frame(maxWidth: .infinity)
    }

    /// What the hub needs that the model doesn't hold itself.
    private var hubFacts: SettingsHubFacts {
        let shown = homeRows.state.value != nil ? homeRows.rows.filter { !$0.hidden }.count : nil
        let hidden = homeRows.state.value != nil ? homeRows.rows.filter(\.hidden).count : nil
        let waiting = myRequests?.state.value.map { $0.filter { $0.status == .pending }.count }
        let downloads = DownloadsModel(downloads: services.downloads, navigator: navigator)
        return model.hubFacts(
            followsAvailable: follows.available, followCount: follows.loaded ? follows.follows.count : nil,
            rowsAvailable: services.rows.available, homeRowsShown: shown, homeRowsHidden: hidden,
            requests: services.requests.options, requestsWaiting: waiting,
            downloadsEnabled: services.downloads.enabled, downloadCount: downloads.all.count, downloadBytes: downloads.usedBytes,
            remindersAvailable: extras.available, reminderCount: extras.reminders.count,
            notificationsOff: notifier.status == .denied, dismissedSteps: flow.dismissedSteps, ai: ai.status
        )
    }

    /// The icon tile each root row has.
    private func icon(_ destination: SettingsDestination) -> (String, RowIcon.Style) {
        switch destination {
        case .playback: ("play.fill", .burgundy)
        case .languages: ("captions.bubble", .burgundy)
        case .notifications: ("bell", .neutral)
        case .homeRows: ("rectangle.grid.1x2", .neutral)
        case .ai: ("sparkles", .gold)
        case .account: ("person.crop.circle", .neutral)
        case .requests: ("tray.and.arrow.down", .neutral)
        case .downloads: ("arrow.down.to.line", .gold)
        case .server: ("server.rack", .neutral)
        case .inbox: ("tray.full", .gold)
        case .about: ("info.circle", .neutral)
        }
    }

    /// A row's value; while a server is being added the Server row names the server it started on.
    private func value(_ row: SettingsHubRow) -> String? {
        row.destination == .server ? displayedServer?.name ?? row.value : row.value
    }

    /// A hub row: Home rows opens its sheet, every other row its page.
    @ViewBuilder private func hubRow(_ row: SettingsHubRow) -> some View {
        let (icon, style) = icon(row.destination)
        if let page = SettingsPage(row.destination) {
            link(page, icon: icon, style: style, title: row.title, value: value(row), gold: row.highlighted)
        } else {
            // Home rows, from API level 22: the same sheet as Edit Home.
            Button { editingRows = true } label: {
                SettingsRow(icon: icon, style: style, title: row.title, value: row.value)
            }
            .buttonStyle(SettingsRowStyle())
            .accessibilityIdentifier("settings-homeRows")
        }
    }

    // MARK: Search settings

    /// While filtering: how many matched, then a card per group with its
    /// matching settings under it; or nothing matched, said the system's way,
    /// with Server settings offered to an admin.
    @ViewBuilder private func matches(_ groups: [SettingsSearchGroupMatch], count: Int) -> some View {
        if groups.isEmpty {
            noMatches
        } else {
            Text(SettingsSearchWords.count(count))
                .font(.footnote)
                .foregroundStyle(Palette.muted)
                .padding(.horizontal, 16)
                .accessibilityAddTraits(.updatesFrequently)
                .accessibilityIdentifier("settings-search-count")
            ForEach(groups) { group in
                RoundedGroup {
                    groupMatch(group)
                    ForEach(group.settings) { setting in settingMatch(setting, in: group) }
                }
            }
        }
    }

    /// A group's row while filtering: its letters marked when its own name
    /// matched, as it is at rest when it is there for its settings.
    private func groupMatch(_ group: SettingsSearchGroupMatch) -> some View {
        let (icon, style) = icon(group.row.destination)
        let marked = lastOpened == "group-\(group.id.rawValue)"
        return Button { openGroup(group.row) } label: {
            AdaptiveRow {
                HStack(spacing: 12) {
                    RowIcon(systemImage: icon, style: style, size: 30)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(group.name.attributed)
                            .font(.body.weight(.medium))
                            .foregroundStyle(marked ? Palette.gold : Palette.text)
                        if let line = group.line {
                            Text(line.attributed).font(.footnote).foregroundStyle(Palette.muted)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .multilineTextAlignment(.leading)
                }
            } trailing: {
                RowValue(value: value(group.row), gold: group.row.highlighted)
            }
            .background(marked ? Palette.gold.opacity(0.12) : .clear)
        }
        .buttonStyle(SettingsRowStyle())
        .accessibilityLabel([group.row.title, group.line?.text].compactMap(\.self).joined(separator: ", "))
        .accessibilityValue(value(group.row) ?? "")
        .accessibilityAddTraits(marked ? .isSelected : [])
        .accessibilityIdentifier("settings-search-group-\(group.id.rawValue)")
    }

    /// A setting or task under its group, its name lined up with the group's,
    /// with the heading or other word that matched under it when its name
    /// doesn't hold the letters.
    private func settingMatch(_ setting: SettingsSearchMatch, in group: SettingsSearchGroupMatch) -> some View {
        let marked = lastOpened == setting.id
        return Button { open(setting) } label: {
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(setting.name.attributed)
                        .font(.subheadline.weight(.medium))
                        .foregroundStyle(marked ? Palette.gold : Palette.text)
                    if let line = setting.line {
                        Text(line.attributed).font(.footnote).foregroundStyle(Palette.muted)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .multilineTextAlignment(.leading)
                if setting.opensWebApp {
                    Image(symbol: .opensOutside)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Palette.faint)
                        .accessibilityHidden(true)
                } else {
                    RowChevron()
                }
            }
            .padding(.leading, 56)
            .padding(.trailing, 14)
            .padding(.vertical, 9)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .contentShape(Rectangle())
            .background(marked ? Palette.gold.opacity(0.12) : .clear)
        }
        .buttonStyle(SettingsRowStyle())
        // Read with its place: "Subtitle size, in Audio & subtitles".
        .accessibilityLabel([SettingsSearchWords.spoken(setting.entry.name, in: group.row.title), setting.line?.text]
            .compactMap(\.self).joined(separator: ", "))
        .accessibilityHint(setting.opensWebApp ? SettingsSearchWords.opensWebApp : "")
        .accessibilityAddTraits(marked ? .isSelected : [])
        .accessibilityIdentifier("settings-search-\(setting.id)")
    }

    /// Nothing matched: the system's words, and for an admin Server settings,
    /// since what they typed may be there.
    @ViewBuilder private var noMatches: some View {
        ContentUnavailableView.search(text: query)
            .accessibilityIdentifier("settings-search-none")
        if let row = model.serverSettingsRow, let server = model.server {
            SettingsSection(title: SettingsSearchWords.serverHeading) {
                Button { openURL(serverSettingsURL(server)) } label: {
                    AdaptiveRow {
                        HStack(spacing: 12) {
                            RowIcon(systemImage: "server.rack", style: .neutral, size: 30)
                            RowTitle(title: row.title, line: .plain(row.detail))
                        }
                    } trailing: {
                        Image(symbol: .opensOutside)
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(Palette.faint)
                            .accessibilityHidden(true)
                    }
                    .opacity(row.enabled ? 1 : 0.45)
                }
                .buttonStyle(SettingsRowStyle())
                .disabled(!row.enabled)
                .accessibilityHint(row.enabled ? SettingsSearchWords.opensWebApp : row.note)
                .accessibilityIdentifier("settings-search-server-pointer")
            } note: {
                SectionNote(row.enabled ? .plain(SettingsSearchWords.opensWebApp) : .failed(row.note))
            }
        }
    }

    private func openGroup(_ row: SettingsHubRow) {
        lastOpened = "group-\(row.destination.rawValue)"
        if let page = SettingsPage(row.destination) { show(page, mark: nil) } else { editingRows = true }
    }

    private func open(_ setting: SettingsSearchMatch) {
        lastOpened = setting.id
        switch setting.target {
        case .webSettings(let tab):
            if let server = model.server { openURL(serverSettingsURL(server, tab: tab)) }
        case .setting(let destination, let anchor):
            if let page = SettingsPage(destination) { show(page, mark: SettingsMark(anchor: anchor)) }
        }
    }

    /// Opens a page: pushed on iPhone; beside the list on iPad, where the
    /// keyboard goes down and the matches stay.
    private func show(_ page: SettingsPage, mark: SettingsMark?) {
        if let selection {
            selection.wrappedValue = page
            markBinding?.wrappedValue = mark
            fieldFocused = false
        } else {
            openPage = SettingsOpening(page: page, mark: mark)
        }
    }

    // MARK: Next step

    /// The Next step card (Settings2Root's `language` and `notifications`).
    private func nextStepCard(_ step: SettingsNextStep) -> some View {
        let words = step.words(device: model.facts.family)
        return VStack(alignment: .leading, spacing: 8) {
            Text(SettingsWords.nextStep.uppercased())
                .font(.caption.weight(.bold))
                .tracking(0.7)
                .foregroundStyle(Palette.gold)
            Text(words.title)
                .font(.headline)
                .foregroundStyle(Palette.text)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
            Text(words.body)
                .font(.subheadline)
                .foregroundStyle(Palette.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 8) { nextStepButtons(step, words) }
                VStack(alignment: .leading, spacing: 4) { nextStepButtons(step, words) }
            }
            .padding(.top, 4)
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Palette.gold.opacity(0.08), in: RoundedRectangle(cornerRadius: 14))
        .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(Palette.gold.opacity(0.32)))
        .accessibilityElement(children: .contain)
        .accessibilityLabel(SettingsWords.nextStep)
        .accessibilityIdentifier("settings-next-step")
    }

    @ViewBuilder private func nextStepButtons(_ step: SettingsNextStep, _ words: NextStepWords) -> some View {
        Button(words.primary) { nextStepPrimary(step) }
            .buttonStyle(PrimaryButtonStyle(height: 44, fullWidth: false))
            .accessibilityIdentifier("next-step-primary")
        if let secondary = words.secondary {
            Button(secondary) { nextStepSecondary(step) }
                .buttonStyle(GoldTextButtonStyle(font: .subheadline.weight(.semibold)))
                .padding(.horizontal, 8)
                .accessibilityIdentifier("next-step-secondary")
        }
    }

    private func nextStepPrimary(_ step: SettingsNextStep) {
        switch step {
        case .chooseLanguage(let suggested?): Task { await model.addLanguage(suggested, to: .audio) }
        case .chooseLanguage(nil): addingLanguage = true
        case .allowNotifications:
            if let url = URL(string: UIApplication.openNotificationSettingsURLString) { openURL(url) }
        }
    }

    private func nextStepSecondary(_ step: SettingsNextStep) {
        switch step {
        case .chooseLanguage: addingLanguage = true
        case .allowNotifications: flow.dismissedSteps.insert(.allowNotifications)
        }
    }

    private var displayedUser: User? { flow.addingServer?.originalUser ?? model.user }
    private var displayedServer: Server? { flow.addingServer?.originalServer ?? model.server }


    private func group(_ title: String, @ViewBuilder rows: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            GroupHeading(title).padding(.horizontal, 16)
            RoundedGroup(content: rows)
        }
    }

    /// The account: its initial, name and "Admin · Living room server"; it
    /// opens Account & devices, as the account does in iOS's own Settings.
    @ViewBuilder private var accountCard: some View {
        let card = HStack(spacing: 14) {
            Text(String(displayedUser?.name.first ?? "?").uppercased())
                .font(.title3.weight(.bold))
                .dynamicTypeSize(...DynamicTypeSize.xLarge)
                .foregroundStyle(Palette.text)
                .frame(width: 48, height: 48)
                .background(Palette.burgundy, in: Circle())
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(displayedUser?.name ?? "Not signed in")
                    .font(.title3.weight(.semibold))
                    .foregroundStyle(Palette.text)
                Text(accountCardLine(user: displayedUser, serverName: displayedServer?.name))
                    .font(.footnote)
                    .foregroundStyle(Palette.muted)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            RowChevron()
        }
        .padding(14)
        .background(selection?.wrappedValue == .account ? Palette.gold.opacity(0.12) : Palette.surface, in: RoundedRectangle(cornerRadius: 14))
        .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(Palette.separator))
        .contentShape(RoundedRectangle(cornerRadius: 14))

        Group {
            if selection != nil {
                Button { select(.account) } label: { card }
            } else {
                NavigationLink { SettingsPageView(page: .account, model: model) } label: { card }
            }
        }
        .buttonStyle(SettingsRowStyle())
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(displayedUser?.name ?? "Not signed in"), \(accountCardLine(user: displayedUser, serverName: displayedServer?.name))")
        .accessibilityHint("Account & devices")
        .accessibilityIdentifier("settings-accountCard")
    }

    /// The iPad's sidebar choosing a page by its row: at its top, not at a setting.
    private func select(_ page: SettingsPage) {
        selection?.wrappedValue = page
        markBinding?.wrappedValue = nil
    }

    @ViewBuilder
    private func link(_ target: SettingsPage, icon: String, style: RowIcon.Style, title: String, value: String?, gold: Bool = false) -> some View {
        if let selection {
            let selected = selection.wrappedValue == target
            Button { select(target) } label: {
                SettingsRow(icon: icon, style: style, title: title, value: value, selected: selected, gold: gold)
            }
            .buttonStyle(SettingsRowStyle())
            .accessibilityAddTraits(selected ? .isSelected : [])
            .accessibilityIdentifier("settings-\(target.rawValue)")
        } else {
            NavigationLink { SettingsPageView(page: target, model: model) } label: {
                SettingsRow(icon: icon, style: style, title: title, value: value, gold: gold)
            }
            .buttonStyle(SettingsRowStyle())
            .accessibilityIdentifier("settings-\(target.rawValue)")
        }
    }
}

/// A root row: an icon tile, the page's name, and how it stands; gold on a
/// faint gold ground while its page shows beside it (iPad). At the largest
/// text sizes the value goes under the name rather than being cut short.
private struct SettingsRow: View {
    let icon: String
    let style: RowIcon.Style
    let title: String
    let value: String?
    var selected = false
    var gold = false

    var body: some View {
        AdaptiveRow {
            HStack(spacing: 12) {
                RowIcon(systemImage: icon, style: style, size: 30)
                Text(title)
                    .font(.body.weight(.medium))
                    .foregroundStyle(selected ? Palette.gold : Palette.text)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        } trailing: {
            RowValue(value: value, gold: gold)
        }
        .background(selected ? Palette.gold.opacity(0.12) : .clear)
    }
}

#if DEBUG
#Preview {
    NavigationStack {
        SettingsScreen()
    }
    .environment(AppServices.fake())
    .environment(LiveExtrasStore(repository: UnavailableLiveTVRepository()))
    .environment(NotificationRouter.shared)
    .environment(FollowsStore(repository: UnavailableFollows()))
    .environment(AIStore(repository: UnavailableAI()))
    .environment(AppFlow())
    .environment(Navigator())
    .environment(ServersModel(servers: FakeServerRepository(), navigator: Navigator()))
    .preferredColorScheme(.dark)
}
#endif
