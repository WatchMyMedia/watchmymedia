import SwiftUI
import UniformTypeIdentifiers
import WMMFeatures
import WMMModel
import WMMUI

/// The address of a server, Connect, and Look on this network: the first
/// screen's and Add a server's first step's. The model decides what is said
/// and shown (``ServerPickerModel``); nothing here looks at the network
/// before the person asks to.
struct ConnectForm: View {
    let picker: ServerPickerModel
    @FocusState.Binding var addressFocused: Bool
    /// What a failure ends with: "You’re still on Living room server."
    var after: String?
    /// The servers this device has already, which aren't listed.
    var alreadyAdded: String?
    /// Connects to the typed address; true once that server is the one in use.
    let connect: () async -> Bool
    let choose: (ServerPickerModel.Row) async -> Bool
    @State private var looking = false
    @State private var screen = UUID()
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        VStack(alignment: .leading, spacing: 24) {
            VStack(alignment: .leading, spacing: 12) {
                AddressField(picker: picker, focused: $addressFocused, submit: connectToAddress)
                AddressNote(picker: picker, after: after)
            }
            ConnectButtons(picker: picker, connect: connectToAddress, look: look)
            ConnectServers(title: ConnectWords.onThisNetwork, rows: picker.found, picker: picker, after: after, choose: pick)
            ConnectServers(title: ConnectWords.usedBefore, rows: picker.remembered, picker: picker, after: after, choose: pick)
            if let alreadyAdded {
                GroupFootnote(alreadyAdded)
                    .padding(.horizontal, 4)
                    .accessibilityIdentifier("connect-already-added")
            }
        }
        .sheet(isPresented: $looking) {
            LookSheet(picker: picker, after: after, choose: pick) {
                looking = false
                addressFocused = true
            }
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
        // Tried and failed: put right what was typed, unless the address itself is the wrong one.
        // Here, once the field takes the cursor again, rather than as soon as connecting ends.
        .onChange(of: picker.connecting) { tried, now in
            // A link's address, said yes to over On this network, is tried in the field under it.
            if now == ServerPickerModel.addressKey { looking = false }
            guard tried == ServerPickerModel.addressKey, now == nil else { return }
            if picker.failure?.worthRetyping == true { addressFocused = true }
        }
        .onChange(of: picker.failure) { _, failure in
            guard let notice = failure?.notice(after: after) else { return }
            AccessibilityNotification.Announcement("\(notice.title). \(notice.body)").post()
        }
        .sensoryFeedback(.error, trigger: picker.failure) { _, failure in failure != nil }
    }

    private func look() {
        addressFocused = false
        picker.lookOnNetwork()
        looking = true
    }

    private func connectToAddress() {
        // With nothing typed there is nothing to wait for: the cursor stays in the field.
        addressFocused = picker.address.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        Task { _ = await connect() }
    }

    private func pick(_ row: ServerPickerModel.Row) {
        addressFocused = false
        Task { if await choose(row) { looking = false } }
    }
}

// MARK: The address

/// The address, with Paste while it is empty and Clear once it isn't.
private struct AddressField: View {
    @Bindable var picker: ServerPickerModel
    @FocusState.Binding var focused: Bool
    let submit: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            TextField(ConnectWords.fieldLabel, text: $picker.address, prompt: Text(ConnectWords.example).foregroundStyle(Palette.faint))
                .textContentType(.URL)
                .keyboardType(.URL)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.go)
                .focused($focused)
                .onSubmit(submit)
                .accessibilityLabel(ConnectWords.fieldLabel)
                .accessibilityIdentifier("connect-address")
            if picker.connecting == nil {
                if picker.address.isEmpty {
                    PasteAddressButton { picker.address = $0 }
                } else {
                    Button {
                        picker.address = ""
                        focused = true
                    } label: {
                        Image(symbol: .close)
                            .font(.body.weight(.medium))
                            .foregroundStyle(Palette.muted)
                            .frame(width: 40, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .iconOnly("Clear", symbol: .close)
                    .accessibilityIdentifier("connect-clear")
                }
            }
        }
        .modifier(EntryFieldBox(focused: focused, failed: picker.failure?.key == ServerPickerModel.addressKey) { focused = true })
        .disabled(picker.connecting != nil)
    }
}

/// The system's Paste button, which reads the pasteboard without asking:
/// an address copied from a message is text, or a link.
private struct PasteAddressButton: View {
    let paste: @MainActor @Sendable (String) -> Void

    var body: some View {
        PasteButton(supportedContentTypes: [.url, .plainText]) { providers in
            guard let provider = providers.first else { return }
            if provider.canLoadObject(ofClass: String.self) {
                _ = provider.loadObject(ofClass: String.self) { text, _ in deliver(text, to: paste) }
            } else {
                _ = provider.loadObject(ofClass: URL.self) { url, _ in deliver(url?.absoluteString, to: paste) }
            }
        }
        .labelStyle(.titleOnly)
        .buttonBorderShape(.roundedRectangle(radius: 10))
        .tint(Palette.outlineStrong)
        // Larger, it leaves the address no room.
        .dynamicTypeSize(...DynamicTypeSize.accessibility1)
        .accessibilityIdentifier("connect-paste")
    }

    private nonisolated func deliver(_ text: String?, to paste: @escaping @MainActor @Sendable (String) -> Void) {
        guard let text = text?.trimmingCharacters(in: .whitespacesAndNewlines), !text.isEmpty else { return }
        Task { @MainActor in paste(text) }
    }
}

/// Under the address: why it couldn't be reached, or that it needs https.
private struct AddressNote: View {
    let picker: ServerPickerModel
    let after: String?

    var body: some View {
        if let failure = picker.addressFailure {
            ConnectProblem(notice: failure.notice(after: after), offersSettings: failure.kind == .localNetworkOff)
                .accessibilityIdentifier("connect-problem")
        } else if picker.showsHTTPSNudge {
            Text(httpsNudge)
                .font(.subheadline)
                .foregroundStyle(Palette.warning)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 4)
        }
    }
}

/// What went wrong and what to do about it.
private struct ConnectProblem: View {
    let notice: SettingsNotice
    var offersSettings = false

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            Image(symbol: .warning)
                .font(.title3)
                .foregroundStyle(Palette.warning)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 4) {
                Text(notice.title)
                    .font(.body.weight(.semibold))
                    .foregroundStyle(Palette.warning)
                    .fixedSize(horizontal: false, vertical: true)
                if !notice.body.isEmpty {
                    Text(notice.body)
                        .font(.subheadline)
                        .foregroundStyle(Palette.textSecondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if offersSettings { OpenSettingsButton() }
            }
        }
        .padding(.horizontal, 4)
        .padding(.vertical, 2)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .contain)
    }
}

/// Local network access is allowed in the app's page in iOS Settings.
private struct OpenSettingsButton: View {
    @Environment(\.openURL) private var openURL

    var body: some View {
        Button(ConnectWords.openSettings) {
            if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
        }
        .buttonStyle(GoldTextButtonStyle())
    }
}

// MARK: Connect and Look on this network

/// Connect, and under it Look on this network, or Cancel while connecting.
/// Servers that appeared by themselves take the link's place.
private struct ConnectButtons: View {
    let picker: ServerPickerModel
    let connect: () -> Void
    let look: () -> Void

    var body: some View {
        VStack(spacing: 6) {
            Button(action: connect) { ConnectLabel(connecting: picker.connectingToAddress, again: triesAgain) }
                .buttonStyle(PrimaryButtonStyle(cornerRadius: 14))
                // Under way, it says so at full strength rather than looking switched off.
                .allowsHitTesting(picker.connecting == nil)
                .accessibilityIdentifier("connect-go")
            if picker.connecting != nil {
                Button(ConnectWords.cancel) { picker.cancelConnecting() }
                    .buttonStyle(EntryLinkStyle())
                    .accessibilityIdentifier("connect-cancel")
            } else if picker.found.isEmpty {
                Button(ConnectWords.look, action: look)
                    .buttonStyle(EntryLinkStyle())
                    .accessibilityIdentifier("connect-look")
            }
        }
    }

    /// The address was the wrong one, not misspelled: the same one again is all the button can do.
    private var triesAgain: Bool {
        guard let failure = picker.failure, failure.key == ServerPickerModel.addressKey else { return false }
        return !failure.worthRetyping
    }
}

private struct ConnectLabel: View {
    let connecting: Bool
    let again: Bool

    var body: some View {
        HStack(spacing: 10) {
            if connecting { ProgressView().tint(.white) }
            Text(connecting ? ConnectWords.connecting : again ? ConnectWords.tryAgain : ConnectWords.connect)
        }
    }
}

// MARK: Servers

/// Servers to pick from under their heading, and nothing at all when there
/// are none. One used before can be forgotten: hold it.
private struct ConnectServers: View {
    var title: String?
    let rows: [ServerPickerModel.Row]
    let picker: ServerPickerModel
    let after: String?
    var identifier = "connect-server"
    let choose: (ServerPickerModel.Row) -> Void

    var body: some View {
        if !rows.isEmpty {
            VStack(alignment: .leading, spacing: 10) {
                if let title {
                    Text(title)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Palette.muted)
                        .padding(.horizontal, 4)
                        .accessibilityAddTraits(.isHeader)
                }
                RoundedGroup {
                    ForEach(rows) { row in
                        ConnectServerButton(row: row, connecting: picker.connecting == row.id) { choose(row) }
                            .accessibilityIdentifier("\(identifier)-\(row.id)")
                            .modifier(ForgetMenu(offered: row.kind == .remembered) { Task { await picker.forget(row) } })
                    }
                }
                .disabled(picker.connecting != nil)
                if let failure = picker.failure, rows.contains(where: { $0.id == failure.key }) {
                    ConnectProblem(notice: failure.notice(after: after))
                        .accessibilityIdentifier("connect-server-problem")
                }
            }
        }
    }
}

private struct ConnectServerButton: View {
    let row: ServerPickerModel.Row
    let connecting: Bool
    let choose: () -> Void

    var body: some View {
        Button(action: choose) {
            HStack(spacing: 14) {
                RowIcon(systemImage: row.kind == .found ? "server.rack" : "globe", style: row.kind == .found ? .burgundy : .neutral, size: 38)
                VStack(alignment: .leading, spacing: 2) {
                    Text(row.name)
                        .font(.body.weight(.semibold))
                        .foregroundStyle(Palette.text)
                    Text(row.detail)
                        .font(.subheadline)
                        .foregroundStyle(row.tooOld ? Palette.warning : Palette.muted)
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                if connecting { ProgressView().tint(Palette.gold) } else { RowChevron() }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .frame(minHeight: 68)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
    }
}

private struct ForgetMenu: ViewModifier {
    let offered: Bool
    let forget: () -> Void

    func body(content: Content) -> some View {
        content
            .contextMenu {
                if offered {
                    Button(role: .destructive, action: forget) { Label(ConnectWords.forget, symbol: .delete) }
                }
            }
            .accessibilityActions {
                if offered { Button(ConnectWords.forget, action: forget) }
            }
    }
}

// MARK: On this network

/// On this network, over the first screen: what is announcing itself here,
/// and what to do when nothing is.
private struct LookSheet: View {
    let picker: ServerPickerModel
    let after: String?
    let choose: (ServerPickerModel.Row) -> Void
    /// Closes it and puts the cursor in the address.
    let enterAddress: () -> Void
    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        VStack(spacing: 18) {
            HStack(alignment: .firstTextBaseline) {
                Text(ConnectWords.onThisNetwork)
                    .scaledFont(22, weight: .bold)
                    .foregroundStyle(Palette.text)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityAddTraits(.isHeader)
                Button(ConnectWords.close) { dismiss() }
                    .buttonStyle(GoldTextButtonStyle(font: .body.weight(.semibold)))
                    .keyboardShortcut(.cancelAction)
                    .accessibilityIdentifier("look-close")
            }
            ScrollView {
                LookContent(picker: picker, after: after, choose: choose)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollBounceBehavior(.basedOnSize)
            LookButtons(look: picker.look, enterAddress: enterAddress) { picker.lookAgain() }
        }
        .padding(.horizontal, 20)
        .padding(.top, 18)
        .padding(.bottom, 12)
        .background(Palette.sheet.ignoresSafeArea())
        .presentationDetents(typeSize.isAccessibilitySize ? [.large] : [.medium, .large])
        .presentationDragIndicator(.hidden)
        .presentationBackground(Palette.sheet)
        .presentationCornerRadius(28)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("look-sheet")
    }
}

private struct LookContent: View {
    let picker: ServerPickerModel
    let after: String?
    let choose: (ServerPickerModel.Row) -> Void

    var body: some View {
        switch picker.look {
        case .looking:
            HStack(spacing: 12) {
                ProgressView().tint(Palette.muted)
                Text(ConnectWords.looking).font(.body).foregroundStyle(Palette.muted)
            }
            .frame(minHeight: 68)
        case .found:
            VStack(alignment: .leading, spacing: 18) {
                ConnectServers(rows: picker.found, picker: picker, after: after, identifier: "look-server", choose: choose)
                Text(ConnectWords.onlyThisWiFi)
                    .font(.subheadline)
                    .foregroundStyle(Palette.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
        case .none:
            LookNothing(title: ConnectWords.noneTitle, line: ConnectWords.noneBody)
        case .off:
            VStack(alignment: .leading, spacing: 8) {
                LookNothing(title: ConnectWords.offTitle, line: ConnectWords.offBody)
                OpenSettingsButton()
            }
        }
    }
}

private struct LookNothing: View {
    let title: String
    let line: String

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title)
                .scaledFont(19, weight: .semibold)
                .foregroundStyle(Palette.text)
            Text(line)
                .font(.body)
                .foregroundStyle(Palette.muted)
        }
        .fixedSize(horizontal: false, vertical: true)
        .accessibilityElement(children: .combine)
    }
}

/// With nothing found, the way on: the address, or another look.
private struct LookButtons: View {
    let look: ServerPickerModel.Look
    let enterAddress: () -> Void
    let lookAgain: () -> Void

    var body: some View {
        if look == .none || look == .off {
            VStack(spacing: 6) {
                Button(ConnectWords.enterAnAddress, action: enterAddress)
                    .buttonStyle(PrimaryButtonStyle(cornerRadius: 14))
                    .accessibilityIdentifier("look-enter-address")
                if look == .none {
                    Button(ConnectWords.lookAgain, action: lookAgain)
                        .buttonStyle(EntryLinkStyle())
                        .accessibilityIdentifier("look-again")
                }
            }
        }
    }
}
