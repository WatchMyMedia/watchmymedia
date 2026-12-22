import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// Add a server on Apple TV:
/// full-screen
/// steps with their names across the top. Connect to your server (one this
/// Apple TV is registered with already isn't offered again, and is named
/// under the rows), sign in there, and Added, which says what changed and what
/// happens next with focus on Go to Home. Menu goes back a step, and from
/// the first back to where it was started; the first server stays signed in
/// throughout. The same steps, from Sign in, sign in again to a registered
/// server whose sign-in ended. `AddServerModel` decides; `RootView` keeps it
/// above the tabs, which a server added rebuilds.
struct AddServerScreen: View {
    let model: AddServerModel
    @Environment(AppFlow.self) private var flow
    @Environment(AppServices.self) private var services
    /// On this network is open, in the first step.
    @State private var looking = false

    /// The step on screen: 0 to choose, 1 to sign in, 3 when added.
    private var step: Int {
        switch model.phase {
        // Signing in again starts on Sign in: its server is asked first, and the list shows only if it doesn't answer.
        case .picking, .connecting: again != nil && model.picker.failure == nil && model.outcome == nil ? 1 : 0
        case .signingIn, .restoring: 1
        case .finished: model.outcome == .added ? 3 : 0
        }
    }

    var body: some View {
        Group {
            switch step {
            case 0: choose
            case 1: signInStep
            default: done
            }
        }
        .onExitCommand(perform: back)
    }

    private var original: String { model.originalServer.name }

    /// The registered server being signed in to again, when these steps were started on it.
    private var again: SavedServer? { flow.signingInAgain }

    /// Menu: back a step; from the first, back to where it was started (Settings or Servers), once it has given up
    /// on connecting and closed On this network; once added, Home.
    /// Signing in again has no first step to go back to, so Menu leaves it.
    private func back() {
        switch step {
        case 0 where model.picker.connecting != nil: model.picker.cancelConnecting()
        case 0 where looking: looking = false
        case 0: Task { await model.cancel() }
        case 1:
            guard !model.busy else { return }
            Task { if again != nil { await model.cancel() } else { await model.backToPicker() } }
        default: flow.endAdding(goingTo: .home)
        }
    }

    // MARK: 1. Choose a server

    /// Connect to your server, as on the first screen: the address first, then Look on this
    /// network. The servers this Apple TV is registered with aren't listed again, only named.
    private var choose: some View {
        TVTaskFrame(
            crumb: AddServerModel.tvPath, title: looking ? ConnectWords.onThisNetwork : ConnectWords.title,
            lede: looking ? TVConnectWords.lead(for: model.picker.look) : ConnectWords.lead,
            hint: "\(model.flowStep.shortLine) · Menu goes back to \(looking ? "the address" : flow.addOriginName)"
        ) {
            TVStepsBar(step: model.flowStep)
            ConnectRows(picker: model.picker, looking: $looking, after: model.stillOn, alreadyAdded: model.alreadyAdded) {
                await model.connectToAddress()
            } choose: { row in
                await model.choose(row)
            }
            // Over the hint.
            .padding(.bottom, 112)
        }
    }

    // MARK: 2. Sign in

    private var signInStep: some View {
        // Signing in again to a registered server isn't a step of adding one: its own path, and no steps.
        TVTaskFrame(
            crumb: again.map { ServersWords.tvPath($0.server.name) } ?? AddServerModel.tvPath,
            title: model.signingInTo == nil ? again.map { "Sign in to \($0.server.name)" } ?? model.signInTitle : model.signInTitle,
            lede: model.signingInTo == nil ? nil : model.signInLede,
            hint: again != nil ? "Menu goes back to \(flow.addOriginName)" : "\(model.flowStep.shortLine) · Menu goes back a step"
        ) {
            if again == nil { TVStepsBar(step: model.flowStep) }
            if let problem = model.signInProblem {
                TVMessage(title: problem.title, message: problem.body).accessibilityIdentifier("add-message")
            }
            if let signIn = model.signIn {
                AddSignIn(model: model, signIn: signIn)
                    .id(ObjectIdentifier(signIn))
                    .padding(.top, 12)
            } else if model.phase == .connecting {
                ProgressView().frame(maxWidth: .infinity, minHeight: 300)
            } else {
                ProgressView("Returning to \(original)…").frame(maxWidth: .infinity, minHeight: 300)
            }
        }
    }

    // MARK: 3. Added

    @ViewBuilder private var done: some View {
        let words = model.finished(device: "Apple TV", signedIn: services.servers.signedInCount, tv: true)
        TVTaskFrame(
            crumb: again.map { ServersWords.tvPath($0.server.name) } ?? AddServerModel.tvPath, title: words?.title ?? "",
            lede: words?.lede,
            hint: again != nil ? "Menu goes to Home" : AddServerModel.tvFinishedHint
        ) {
            if again == nil { TVStepsBar(step: model.flowStep) }
            HStack(alignment: .top, spacing: 24) {
                box(FinishedWords.whatChangedHeading, words?.whatChanged ?? [])
                box(FinishedWords.whatHappensNextHeading, words?.whatHappensNext ?? [])
            }
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: 1500)
            AddedButtons(goHome: { flow.endAdding(goingTo: .home) }, backToSettings: { flow.endAdding(goingTo: .settings) })
                .padding(.top, 8)
        }
    }

    private func box(_ title: String, _ paragraphs: [String]) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(title.uppercased())
                .font(.system(size: 16, weight: .bold))
                .tracking(1.6)
                .foregroundStyle(Palette.muted)
            ForEach(Array(paragraphs.enumerated()), id: \.offset) { _, paragraph in
                Text(paragraph)
                    .font(.system(size: 22))
                    .lineSpacing(6)
                    .foregroundStyle(Color.tvTitle)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(.horizontal, 30)
        .padding(.vertical, 26)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(.white.opacity(0.05), in: RoundedRectangle(cornerRadius: 20))
        .accessibilityElement(children: .combine)
    }
}

/// Go to Home, which has focus, and Back to Settings.
private struct AddedButtons: View {
    let goHome: () -> Void
    let backToSettings: () -> Void
    @FocusState private var homeFocused: Bool

    var body: some View {
        HStack(spacing: 16) {
            Button(AddServerModel.goHome, action: goHome)
                .buttonStyle(TVButtonStyle(height: 64, fontSize: 22))
                .focused($homeFocused)
                .accessibilityIdentifier("add-go-home")
            Button(AddServerModel.backToSettings, action: backToSettings)
                .buttonStyle(TVButtonStyle(height: 64, fontSize: 22))
                .accessibilityIdentifier("add-back-to-settings")
        }
        .focusSection()
        .defaultFocus($homeFocused, true)
        .task {
            for _ in 0..<5 where !homeFocused {
                homeFocused = true
                try? await Task.sleep(for: .milliseconds(120))
            }
        }
    }
}

/// Add a server's sign-in (the Kit's ``AddServerModel/signIn``, which
/// on Apple TV starts on the pairing code): the code with what to do with it
/// and its QR code, or a name and password while the server allows them,
/// with the other way under each. Code and form are built in this one body,
/// so focus finds the form's name field when it replaces the code
/// (apple/AGENTS.md).
private struct AddSignIn: View {
    let model: AddServerModel
    @Bindable var signIn: SignInModel
    @FocusState private var field: Field?

    private enum Field: Hashable { case name, password, codeOtherWay }

    var body: some View {
        HStack(alignment: .top, spacing: 80) {
            VStack(alignment: .leading, spacing: 26) {
                if signIn.codeSignIn {
                    Text(model.codeLede)
                        .font(.system(size: 26))
                        .lineSpacing(8)
                        .foregroundStyle(Palette.textSecondary)
                        .frame(maxWidth: 820, alignment: .leading)
                        .fixedSize(horizontal: false, vertical: true)
                    pairingCodeArea(signIn)
                    if let other = model.otherWayTitle {
                        Button(other) { model.usePassword() }
                            .buttonStyle(TVButtonStyle())
                            .padding(.top, 10)
                            .focused($field, equals: .codeOtherWay)
                            .accessibilityIdentifier("add-other-way")
                    }
                } else {
                    password
                }
            }
            .frame(width: 960, alignment: .leading)
            .focusSection()
            if signIn.codeSignIn { pairingQR(signIn, size: 340) }
        }
        // The code is followed until it is approved, runs out or the form takes its place.
        .task(id: signIn.codeSignIn ? signIn.pairingRun : -1) { await signIn.pair() }
        // The button pressed goes with the way in it named. The form's defaultFocus alone left
        // nothing focused after it on CI's tvOS 26.5 simulator, so focus is moved here.
        .onChange(of: signIn.codeSignIn) { _, code in field = code ? .codeOtherWay : .name }
    }

    private var password: some View {
        VStack(alignment: .leading, spacing: 22) {
            TextField("Username", text: $signIn.name)
                .textContentType(.username)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .font(.system(size: 28))
                .frame(width: 760)
                .focused($field, equals: .name)
                .onSubmit { field = .password }
            SecureField("Password", text: $signIn.password)
                .textContentType(.password)
                .font(.system(size: 28))
                .frame(width: 760)
                .focused($field, equals: .password)
                .onSubmit { Task { await signIn.signIn() } }
            if let problem = model.passwordProblem { WarningLine(text: problem) }
            if let reason = model.signInOffReason {
                Text(reason).font(.system(size: 18)).foregroundStyle(Palette.faint)
            }
            HStack(spacing: 24) {
                Button { Task { await signIn.signIn() } } label: {
                    if signIn.busy { ProgressView() } else { Text("Sign in") }
                }
                .buttonStyle(TVButtonStyle(kind: .primary))
                .disabled(signIn.busy)
                if let other = model.otherWayTitle {
                    Button(other) { model.useCode() }
                        .buttonStyle(TVButtonStyle())
                        .accessibilityIdentifier("add-other-way")
                }
            }
            .focusSection()
        }
        .disabled(signIn.busy)
        .defaultFocus($field, .name)
    }
}
