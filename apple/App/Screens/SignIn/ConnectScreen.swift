import SwiftUI
#if DEBUG
import WMMFakes
#endif
import WMMFeatures
import WMMModel
import WMMUI

/// Connect to your server, the first screen: the address the person was
/// given. Nothing is looked for and nothing is asked as it opens, unless
/// this device has looked on its network before; servers it was signed in
/// to are under the address. One screen at every width, so what is typed
/// stays when an iPad window is resized or an iPhone Duo is folded.
struct ConnectScreen: View {
    @Environment(AppServices.self) private var services

    var body: some View {
        ConnectContent(picker: ServerPickerModel(servers: services.servers))
    }
}

private struct ConnectContent: View {
    @State private var picker: ServerPickerModel
    @Environment(AppFlow.self) private var flow
    @FocusState private var addressFocused: Bool

    init(picker: ServerPickerModel) {
        _picker = State(initialValue: picker)
    }

    var body: some View {
        // A failure over the keyboard needs the mark's room.
        EntryColumn(title: ConnectWords.title, lead: ConnectWords.lead, showsMark: !(addressFocused && picker.failure != nil)) {
            ConnectForm(picker: picker, addressFocused: $addressFocused) {
                finish(await picker.connectToAddress())
            } choose: { row in
                finish(await picker.choose(row))
            }
        } footer: {}
        .onAppear {
            // With servers used before to pick from, the keyboard would cover them; with
            // a link's address on its way in, there is nothing to type.
            if picker.remembered.isEmpty && flow.linkToConnect == nil { addressFocused = true }
        }
        .onChange(of: flow.linkToConnect, initial: true) { _, link in
            if let link { connect(to: link) }
        }
    }

    /// The person said yes to a link: as if its address had been typed and
    /// Connect pressed, and its name is in the form that follows.
    private func connect(to link: ConnectLink) {
        addressFocused = false
        Task {
            flow.linkToConnect = nil
            _ = finish(await picker.connect(to: link) { flow.fillSignIn(link.name, for: $0) })
        }
    }

    private func finish(_ connected: Bool) -> Bool {
        if connected { flow.choosingServer = false }
        return connected
    }
}

#if DEBUG
#Preview {
    ConnectScreen()
        .environment(AppServices.fake(signedIn: false, chosen: false))
        .environment(AppFlow())
        .preferredColorScheme(.dark)
}
#endif
