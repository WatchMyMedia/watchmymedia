import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// Connect to your server, the first screen: the address the person was
/// given, typed with the keyboard or an iPhone's. Nothing is looked for and
/// nothing is asked as it opens, unless this Apple TV has looked on its
/// network before. Menu goes back from On this network and gives up on
/// connecting; otherwise it goes back to the accounts where the screen was
/// reached from them, and is the system's where the app starts here.
struct ConnectScreen: View {
    /// Back to the accounts, for Sign in with another account.
    var back: (() -> Void)?
    @Environment(AppServices.self) private var services

    var body: some View {
        ConnectContent(picker: ServerPickerModel(servers: services.servers), back: back)
    }
}

private struct ConnectContent: View {
    @State private var picker: ServerPickerModel
    let back: (() -> Void)?
    @State private var looking = false
    @Environment(AppFlow.self) private var flow

    init(picker: ServerPickerModel, back: (() -> Void)?) {
        _picker = State(initialValue: picker)
        self.back = back
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 20) {
            Text(looking ? ConnectWords.onThisNetwork : ConnectWords.title)
                .font(.tv(.title2))
                .foregroundStyle(Palette.text)
                .accessibilityAddTraits(.isHeader)
            Text(looking ? TVConnectWords.lead(for: picker.look) : ConnectWords.lead)
                .font(.tv(.body))
                .foregroundStyle(Palette.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: 1020, alignment: .leading)
            ConnectRows(picker: picker, looking: $looking) {
                finish(await picker.connectToAddress())
            } choose: { row in
                finish(await picker.choose(row))
            }
        }
        .padding(.leading, TVLayout.gutter)
        .padding(.top, 176)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .overlay(alignment: .topLeading) {
            BrandMark(size: 64)
                .padding(.leading, TVLayout.gutter)
                .padding(.top, TVLayout.safeTop)
                .accessibilityHidden(true)
        }
        .background(Palette.ground)
        .ignoresSafeArea()
        .onExitCommand(perform: menu)
    }

    /// What Menu does, or nil for the system's: leaving the app.
    private var menu: (() -> Void)? {
        if picker.connecting != nil { return { picker.cancelConnecting() } }
        if looking { return { looking = false } }
        return back
    }

    private func finish(_ connected: Bool) {
        if connected { flow.choosingServer = false }
    }
}
