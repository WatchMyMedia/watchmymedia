import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// Connect to your server's rows, on the first screen and as Add a server's
/// first step. Enter its address opens the keyboard with what was typed
/// before, and its Go tries it; under it Look on this network, or in its
/// place the servers found by themselves on an Apple TV that has looked
/// before; then those used before, which a long press forgets. On this
/// network replaces them with what is found and Enter an address instead.
///
/// Focus starts on Enter its address, and a server turning up never moves
/// it. The screen around this draws the title and handles Menu, which goes
/// back from On this network (``looking``) and gives up on connecting.
struct ConnectRows: View {
    let picker: ServerPickerModel
    /// On this network is open.
    @Binding var looking: Bool
    /// What a failure ends with: "You’re still on Living room server."
    var after: String?
    /// The servers this Apple TV has already, which aren't listed.
    var alreadyAdded: String?
    /// Connects to the typed address.
    let connect: () async -> Void
    let choose: (ServerPickerModel.Row) async -> Void

    @State private var typing = false
    /// Back from On this network, focus goes to where it was opened.
    @State private var hasLooked = false
    @State private var screen = UUID()
    @FocusState private var focus: ConnectPlace?
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        HStack(alignment: .top, spacing: 120) {
            ConnectList(failing: picker.failure?.key) {
                if looking {
                    NetworkRows(picker: picker, after: after, focus: $focus, choose: pick, enterAddress: enterAddress)
                } else {
                    AddressRows(picker: picker, after: after, alreadyAdded: alreadyAdded, focus: $focus,
                                type: { typing = true }, look: look, choose: pick)
                }
            }
            .frame(width: 1020)
            .defaultFocus($focus, start)
            .focusSection()
            if !looking { TypeOnYourIPhone() }
        }
        .background {
            TVKeyboardScreen(prompt: ConnectWords.fieldLabel, kind: .address, text: picker.address, open: $typing) { left in
                picker.address = left
                focus = .address
            } done: { typed in
                picker.address = typed
                focus = .address
                Task { await connect() }
            }
            .frame(width: 1, height: 1)
            .accessibilityHidden(true)
        }
        .onAppear { picker.appeared(screen: screen) }
        .onDisappear { picker.disappeared(screen: screen) }
        .onChange(of: scenePhase) { _, phase in
            switch phase {
            case .active:
                picker.appeared(screen: screen)
                // The system's question about the local network was over the app until now.
                if looking { picker.waitForServers() }
            case .background: picker.disappeared(screen: screen)
            default: break
            }
        }
        .onChange(of: looking, initial: true) { _, looking in
            if looking { hasLooked = true }
        }
        // Each page opens on its own row; asked for again until it is there to take focus.
        .task(id: looking) {
            let want = start
            for _ in 0..<8 where focus != want {
                focus = want
                try? await Task.sleep(for: .milliseconds(120))
            }
        }
        // Tried, the address has focus back: Cancel, which may have had it, is gone.
        .onChange(of: picker.connecting) { tried, now in
            if tried == ServerPickerModel.addressKey, now == nil { focus = .address }
        }
        .onChange(of: picker.failure) { _, failure in
            guard let notice = failure?.notice(after: after) else { return }
            AccessibilityNotification.Announcement("\(notice.title). \(notice.body)").post()
        }
    }

    /// The row a page opens on.
    private var start: ConnectPlace {
        let first = picker.found.first.map { ConnectPlace.server($0.id) }
        if looking { return first ?? .enterInstead }
        return hasLooked && !typing ? first ?? .look : .address
    }

    private func look() {
        picker.lookOnNetwork()
        looking = true
    }

    private func enterAddress() {
        typing = true
        looking = false
    }

    private func pick(_ row: ServerPickerModel.Row) {
        Task { await choose(row) }
    }
}

/// Where focus can be among the rows.
enum ConnectPlace: Hashable {
    case address, look, cancel, server(String), lookAgain, enterInstead
}

/// "Type on your iPhone", beside the rows.
private struct TypeOnYourIPhone: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(TVSignInWords.iPhoneTitle)
                .font(.tv(.callout))
                .foregroundStyle(Palette.text)
            Text(TVConnectWords.iPhoneBody)
                .font(.tv(.body))
                .foregroundStyle(Palette.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.top, 24)
        .frame(width: 620, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}

/// The column of rows, which scrolls when it is longer than the screen, with
/// room round it for the lift of the one that has focus.
private struct ConnectList<Content: View>: View {
    /// The row with a failure under it, brought into view.
    let failing: String?
    @ViewBuilder let content: () -> Content

    private static var lift: CGFloat { 44 }
    private static var fade: CGFloat { 24 }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView(.vertical) {
                VStack(alignment: .leading, spacing: 24, content: content)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollIndicators(.hidden)
            .contentMargins(.horizontal, Self.lift, for: .scrollContent)
            .contentMargins(.top, Self.fade, for: .scrollContent)
            .contentMargins(.bottom, TVLayout.safeBottom, for: .scrollContent)
            // Rows scrolled up fade out under the screen's words.
            .mask {
                VStack(spacing: 0) {
                    LinearGradient(colors: [.clear, .black], startPoint: .top, endPoint: .bottom).frame(height: Self.fade)
                    Color.black
                }
            }
            .padding(.horizontal, -Self.lift)
            // Once it is laid out: a note under the last row in sight starts below the screen.
            .task(id: failing) {
                guard let failing, (try? await Task.sleep(for: .milliseconds(100))) != nil else { return }
                withAnimation { proxy.scrollTo(ConnectFailureNote.id(failing), anchor: UnitPoint(x: 0.5, y: 0.9)) }
            }
        }
    }
}

// MARK: The first rows

/// Enter its address, Look on this network and the servers known. One list
/// with an identity each, so a server used before that turns up on this
/// network moves without taking focus away.
private struct AddressRows: View {
    private enum Item: Hashable, Identifiable {
        case address, look, cancel, note, usedBefore, alreadyAdded
        case server(ServerPickerModel.Row)

        var id: String {
            switch self {
            case .address: "address"
            case .look: "look"
            case .cancel: "cancel"
            case .note: "note"
            case .usedBefore: "used-before"
            case .alreadyAdded: "already-added"
            case .server(let row): "server-\(row.id)"
            }
        }
    }

    let picker: ServerPickerModel
    let after: String?
    let alreadyAdded: String?
    @FocusState.Binding var focus: ConnectPlace?
    let type: () -> Void
    let look: () -> Void
    let choose: (ServerPickerModel.Row) -> Void

    private var items: [Item] {
        let found = picker.found, remembered = picker.remembered
        var items: [Item] = [.address]
        if picker.connectingToAddress {
            items.append(.cancel)
        } else if found.isEmpty || focus == .look {
            // Servers that turn up take its place, but not from under the person's focus.
            items.append(.look)
        }
        items.append(.note)
        items += found.map(Item.server)
        if !remembered.isEmpty { items.append(.usedBefore) }
        items += remembered.map(Item.server)
        if alreadyAdded != nil { items.append(.alreadyAdded) }
        return items
    }

    var body: some View {
        ForEach(items) { item in
            switch item {
            case .address:
                Button { if picker.connecting == nil { type() } } label: {
                    ConnectRowLabel(icon: "globe",
                                    title: picker.connectingToAddress ? ConnectWords.connecting : TVConnectWords.enterAddress,
                                    line: picker.address.isEmpty ? TVConnectWords.enterAddressLine : picker.address,
                                    busy: picker.connectingToAddress)
                }
                .connectRow(.address, focus: $focus)
                .accessibilityIdentifier("connect-address")
            case .look:
                Button(action: look) {
                    ConnectRowLabel(icon: "server.rack", title: TVConnectWords.look, line: TVConnectWords.lookLine)
                }
                .connectRow(.look, focus: $focus)
                .disabled(picker.connecting != nil)
                .accessibilityIdentifier("connect-look")
            case .cancel:
                Button { picker.cancelConnecting() } label: {
                    ConnectRowLabel(icon: Symbol.close.name, title: ConnectWords.cancel, opens: false)
                }
                .connectRow(.cancel, focus: $focus)
                .accessibilityIdentifier("connect-cancel")
            case .note:
                ConnectAddressNote(picker: picker, after: after)
            case .usedBefore:
                TVGroupLabel(ConnectWords.usedBefore).padding(.leading, 28)
            case .server(let row):
                ConnectServerRow(row: row, picker: picker, after: after, focus: $focus, choose: choose)
            case .alreadyAdded:
                Text(alreadyAdded ?? "")
                    .font(.tv(.caption2))
                    .foregroundStyle(Palette.muted)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 28)
                    .accessibilityIdentifier("connect-already-added")
            }
        }
    }
}

// MARK: On this network

/// What is announcing itself on this network, or that it is still looking;
/// Enter an address instead is always the last row.
private struct NetworkRows: View {
    let picker: ServerPickerModel
    let after: String?
    @FocusState.Binding var focus: ConnectPlace?
    let choose: (ServerPickerModel.Row) -> Void
    let enterAddress: () -> Void

    var body: some View {
        switch picker.look {
        case .looking:
            HStack(spacing: 20) {
                TVSpinner()
                Text(ConnectWords.looking)
            }
            .font(.tv(.body))
            .foregroundStyle(Palette.text)
            .frame(minHeight: 124)
            .padding(.horizontal, 28)
            .accessibilityElement(children: .combine)
        case .none:
            Button { picker.lookAgain() } label: {
                ConnectRowLabel(icon: Symbol.tryAgain.name, title: ConnectWords.lookAgain, opens: false)
            }
            .connectRow(.lookAgain, focus: $focus)
            .accessibilityIdentifier("connect-look-again")
        case .found, .off:
            EmptyView()
        }
        ForEach(picker.found) { row in
            ConnectServerRow(row: row, picker: picker, after: after, focus: $focus, choose: choose)
        }
        Button(action: enterAddress) {
            ConnectRowLabel(icon: "globe", title: TVConnectWords.enterInstead, line: TVConnectWords.enterInsteadLine)
        }
        .connectRow(.enterInstead, focus: $focus)
        .disabled(picker.connecting != nil)
        .accessibilityIdentifier("connect-enter-instead")
    }
}

// MARK: Rows

private extension View {
    /// One of the rows: 124 pt tall, white with focus.
    func connectRow(_ place: ConnectPlace, focus: FocusState<ConnectPlace?>.Binding) -> some View {
        buttonStyle(TVListRowStyle(minHeight: 124)).focused(focus, equals: place)
    }
}

/// A server, by its name and where it is, never by an address, with what
/// went wrong under it. One used before can be forgotten: hold it.
private struct ConnectServerRow: View {
    let row: ServerPickerModel.Row
    let picker: ServerPickerModel
    let after: String?
    @FocusState.Binding var focus: ConnectPlace?
    let choose: (ServerPickerModel.Row) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            Button { choose(row) } label: {
                ConnectRowLabel(icon: "server.rack", title: row.name, line: TVConnectWords.line(for: row), warns: row.tooOld,
                                busy: picker.connecting == row.id)
            }
            .connectRow(.server(row.id), focus: $focus)
            // Disabled while it connects, it keeps focus (apple/AGENTS.md).
            .disabled(picker.connecting != nil)
            .contextMenu {
                if row.kind == .remembered {
                    Button(role: .destructive) { Task { await picker.forget(row) } } label: { Label(ConnectWords.forget, symbol: .delete) }
                }
            }
            .accessibilityHint(row.kind == .remembered ? "Hold to forget it" : "")
            .accessibilityIdentifier("connect-server-\(row.id)")
            if let failure = picker.failure(of: row) { ConnectFailureNote(failure: failure, after: after) }
        }
    }
}

/// A row's picture, title and the line under it, with a chevron, or a
/// spinner while it connects.
private struct ConnectRowLabel: View {
    let icon: String
    let title: String
    var line: String?
    /// The line in orange: this server can't be used.
    var warns = false
    var busy = false
    var opens = true
    @Environment(\.tvRowFocused) private var focused

    var body: some View {
        HStack(spacing: 28) {
            Image(systemName: icon)
                .font(.tv(.headline, .medium))
                .frame(width: 48)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 6) {
                Text(title).font(.tv(.callout)).lineLimit(1)
                if let line {
                    Text(line)
                        .font(.tv(.caption1))
                        .foregroundStyle(warns ? (focused ? Color(hex: 0x9A4A10) : Palette.warning) : focused ? Color.tvOnWhiteMuted : Palette.muted)
                        .lineLimit(1)
                }
            }
            Spacer(minLength: 12)
            if busy {
                TVSpinner().tint(focused ? Palette.ground : Palette.text)
            } else if opens {
                Image(symbol: .opensPage)
                    .font(.tv(.callout))
                    .accessibilityHidden(true)
            }
        }
        .accessibilityElement(children: .combine)
    }
}

// MARK: What went wrong

/// Under the first two rows: why the address couldn't be reached, and that
/// one typed with http:// needs https.
private struct ConnectAddressNote: View {
    let picker: ServerPickerModel
    let after: String?

    var body: some View {
        if let failure = picker.addressFailure { ConnectFailureNote(failure: failure, after: after) }
        if picker.showsHTTPSNudge, picker.connecting == nil {
            Text(httpsNudge)
                .font(.tv(.caption1))
                .foregroundStyle(Palette.warning)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 28)
        }
    }
}

private struct ConnectFailureNote: View {
    let failure: ConnectFailure
    let after: String?

    /// What the list scrolls to.
    static func id(_ key: String) -> String { "failure-\(key)" }

    var body: some View {
        let notice = failure.notice(after: after)
        HStack(alignment: .firstTextBaseline, spacing: 20) {
            Image(symbol: .warning).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 6) {
                Text(notice.title).font(.tv(.body, .semibold))
                if !notice.body.isEmpty {
                    Text(notice.body).font(.tv(.caption1)).foregroundStyle(Palette.textSecondary)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
        }
        .font(.tv(.body, .semibold))
        .foregroundStyle(Palette.warning)
        .padding(.horizontal, 28)
        .id(Self.id(failure.key))
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("connect-problem")
    }
}
