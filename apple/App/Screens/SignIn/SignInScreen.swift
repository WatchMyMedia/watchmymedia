import SwiftUI
#if DEBUG
import WMMFakes
#endif
import WMMFeatures
import WMMModel
import WMMUI

/// Signing in to the server just connected to: the username and password
/// (with Sign in with a passkey when the server has passkeys at this
/// address), the server's own page when its sign-in protection is on or a
/// passkey was chosen, or the setup card when it has no accounts yet. Under
/// it, which server that is, with Change back to the address. The root
/// moves on by itself once signed in.
struct SignInScreen: View {
    @Environment(AppServices.self) private var services
    @Environment(AppFlow.self) private var flow

    var body: some View {
        // The root keeps the form, so going back to it keeps what was typed.
        SignInContent(model: flow.signInModel(services))
    }
}

private enum SignInField { case name, password }

private struct SignInContent: View {
    let model: SignInModel
    @FocusState private var focus: SignInField?
    @Environment(AppServices.self) private var services
    @Environment(AppFlow.self) private var flow

    var body: some View {
        EntryColumn(title: ConnectWords.signInTitle(model.server?.name), lead: lead) {
            if model.setupRequired {
                SetupCard(model: model)
            } else if model.codeSignIn {
                ServerPageSignIn(model: model)
            } else {
                PasswordForm(model: model, focus: $focus)
            }
            // Linking a TV needs an account, which a server that isn't set up has none of.
            if !model.setupRequired { LinkTVRow(model: model) { focus = .name } }
        } footer: {
            ConnectedLine(address: model.server?.displayAddress) { flow.choosingServer = true }
        }
        // The model runs the code's pairing, not this screen, so the code and
        // its page stay while the server is only being looked at again.
        .onChange(of: model.codeSignIn ? model.pairingRun : -1, initial: true) { model.followPairing() }
        .task { await debugPairing() }
    }

    private var lead: String? {
        if model.setupRequired { return nil }
        guard model.codeSignIn else { return ConnectWords.signInLead }
        // After "Sign in with a passkey" the page is the person's choice, not the server's.
        return model.usingPasskey ? model.serverPageLine(family: services.client.family) : ConnectWords.signInPageLead
    }

    /// `-signInPairing` (DEBUG) chooses the server used before whose sign-in
    /// protection is on, so its page's step can be screenshotted;
    /// `-signInPasskey` takes Sign in with a passkey (with `-fakesPasskeys`);
    /// `-chooseServer` opens Connect to your server over sign-in.
    private func debugPairing() async {
        if ScreenshotLaunch.has("-chooseServer") { flow.choosingServer = true }
        if ScreenshotLaunch.has("-signInPasskey") { model.usePasskey() }
        guard ScreenshotLaunch.has("-signInPairing"), model.server?.turnstile != true,
              let remote = services.servers.saved.first(where: { $0.server.turnstile }) else { return }
        try? await services.servers.select(remote.server)
    }
}

// MARK: Username and password

private struct PasswordForm: View {
    @Bindable var model: SignInModel
    @FocusState.Binding var focus: SignInField?
    @Environment(Navigator.self) private var navigator
    @State private var signInTask: Task<Void, Never>?

    var body: some View {
        VStack(alignment: .leading, spacing: 24) {
            VStack(alignment: .leading, spacing: 12) {
                TextField(ConnectWords.username, text: $model.name, prompt: prompt(ConnectWords.username))
                    .textContentType(.username)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .submitLabel(.next)
                    .focused($focus, equals: .name)
                    .onSubmit { focus = .password }
                    .accessibilityLabel(ConnectWords.username)
                    .modifier(EntryFieldBox(focused: focus == .name) { focus = .name })
                HStack(spacing: 8) {
                    Group {
                        if model.showPassword {
                            TextField(ConnectWords.password, text: $model.password, prompt: prompt(ConnectWords.password))
                                .textInputAutocapitalization(.never)
                                .autocorrectionDisabled()
                        } else {
                            SecureField(ConnectWords.password, text: $model.password, prompt: prompt(ConnectWords.password))
                        }
                    }
                    .textContentType(.password)
                    .submitLabel(.go)
                    .focused($focus, equals: .password)
                    .onSubmit(signIn)
                    .accessibilityLabel(ConnectWords.password)
                    Button { model.toggleShowPassword() } label: {
                        Image(symbol: model.showPassword ? .hide : .show)
                            .font(.body)
                            .foregroundStyle(Palette.muted)
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .iconOnly(model.showPassword ? "Hide password" : "Show password", symbol: model.showPassword ? .hide : .show)
                }
                .modifier(EntryFieldBox(focused: focus == .password) { focus = .password })
                if let error = model.error {
                    ErrorLine(message: error).padding(.horizontal, 4)
                }
            }
            .disabled(model.busy)

            VStack(spacing: 12) {
                Button(action: signIn) {
                    BusyLabel(title: navigator.pendingLinkTV == nil ? "Sign in" : "Sign in and link a TV", busy: model.busy)
                }
                .buttonStyle(PrimaryButtonStyle(cornerRadius: 14))
                .disabled(model.busy)
                if model.offersPasskey {
                    SignInWithPasskey(model: model) { focus = nil }
                }
            }
        }
        .startsTyping(in: model) { focus = model.name.isEmpty ? .name : .password }
        .onDisappear { signInTask?.cancel() }
    }

    private func prompt(_ text: String) -> Text { Text(text).foregroundStyle(Palette.faint) }

    private func signIn() {
        focus = nil
        signInTask = Task { await model.signIn() }
    }
}

extension View {
    /// Puts the cursor in `form`'s first empty field as it shows, and again when
    /// another server's form takes its place on screen, as a link's does when
    /// its server answers at once. The fields are up by then: with the cursor in
    /// the password as they appear and the name filled in already, iOS can take
    /// signing in for signing up, and offer to make a password in place of the
    /// keyboard. A `.task` starts too early for that as well.
    func startsTyping(in form: SignInModel, focus: @escaping @MainActor () -> Void) -> some View {
        onChange(of: ObjectIdentifier(form), initial: true) { Task { focus() } }
    }
}

/// "Sign in with a passkey" under Sign in, and the line that says where it
/// goes: the code, approved on the server's page in the in-app Safari. The
/// sign-in screen and Add a server's sign-in step share it.
struct SignInWithPasskey: View {
    let model: SignInModel
    /// Puts the keyboard away first.
    var before: () -> Void = {}
    @Environment(AppServices.self) private var services

    var body: some View {
        VStack(spacing: 10) {
            Button {
                before()
                model.usePasskey()
            } label: {
                Label(PasskeyWords.signIn, systemImage: "key")
            }
            .buttonStyle(GhostButtonStyle(height: 50))
            .disabled(model.busy)
            .accessibilityIdentifier("signIn-passkey")
            Text(PasskeyWords.signInLine(family: services.client.family))
                .font(.footnote)
                .foregroundStyle(Palette.muted)
                .multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity)
                .padding(.horizontal, 4)
        }
    }
}

// MARK: The server's own page

/// Signing in on the server's own page, for a server whose sign-in
/// protection refuses app passwords or after "Sign in with a passkey" (a
/// passkey works only in a browser): Continue opens it in an in-app Safari,
/// and the code under it is what to look for there. The app signs itself in
/// once the code is approved, and the page closes. The page is the model's
/// (``SignInModel/serverPage``), which the root shows.
private struct ServerPageSignIn: View {
    let model: SignInModel

    var body: some View {
        VStack(alignment: .leading, spacing: 24) {
            switch model.pairing {
            case .approved:
                Label(pairingCodeAccepted, systemImage: "checkmark.circle.fill")
                    .font(.body.weight(.semibold))
                    .foregroundStyle(Palette.gold)
                    .frame(maxWidth: .infinity, minHeight: 50)
            case .expired, .failed:
                if let problem = model.pairingProblem { ErrorLine(message: problem).padding(.horizontal, 4) }
                Button(pairingNewCode) { model.newCode() }
                    .buttonStyle(PrimaryButtonStyle(cornerRadius: 14))
                PasswordInstead(model: model)
            case .waiting, .starting, nil:
                Button { model.openServerPage() } label: {
                    BusyLabel(title: ConnectWords.continueToPage, busy: model.waitingCode == nil)
                }
                .buttonStyle(PrimaryButtonStyle(cornerRadius: 14))
                .disabled(model.waitingCode == nil)
                .accessibilityIdentifier("signIn-continue")
                if let code = model.waitingCode { PageCode(code: code.code) }
                PasswordInstead(model: model)
            }
        }
    }
}

/// Back to the form, after "Sign in with a passkey".
private struct PasswordInstead: View {
    let model: SignInModel

    var body: some View {
        if model.offersPasswordInstead {
            Button(PasskeyWords.usePassword) { model.usePassword() }
                .buttonStyle(EntryLinkStyle())
                .accessibilityIdentifier("signIn-usePassword")
        }
    }
}

/// The code the server's page should show, to look at rather than to type.
private struct PageCode: View {
    let code: String

    var body: some View {
        VStack(spacing: 24) {
            Text(ConnectWords.pageShowsCode)
                .font(.subheadline)
                .foregroundStyle(Palette.muted)
                .multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)
            Text(spacedCode(code))
                .scaledFont(28, weight: .bold)
                .tracking(3.4)
                .foregroundStyle(Palette.text)
                .accessibilityLabel(pairingCodeAccessibilityLabel(code))
                .accessibilityIdentifier("signIn-code")
        }
        .frame(maxWidth: .infinity)
    }
}

// MARK: Link a TV

private struct LinkTVRow: View {
    let model: SignInModel
    /// Linking starts with signing in, and no username is typed yet.
    let wantsName: () -> Void
    @Environment(Navigator.self) private var navigator

    var body: some View {
        let pending = navigator.pendingLinkTV != nil
        Button {
            Task { if await model.linkTV(navigator: navigator) == .focusName { wantsName() } }
        } label: {
            HStack(spacing: 14) {
                RowIcon(systemImage: "tv", style: .gold, size: 38)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Link a TV")
                        .font(.body.weight(.semibold))
                        .foregroundStyle(Palette.text)
                    Text(model.linkTVSubtitle(navigator: navigator))
                        .font(.subheadline)
                        .foregroundStyle(pending ? Palette.gold : Palette.muted)
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                RowChevron()
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .frame(minHeight: 68)
            .background(Palette.surfaceRaised, in: RoundedRectangle(cornerRadius: 14))
            .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(pending ? Palette.gold.opacity(0.6) : Palette.separator))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

// MARK: The server

/// Which server this is, and Change, back to its address.
private struct ConnectedLine: View {
    let address: String?
    let change: () -> Void

    var body: some View {
        VStack(spacing: 8) {
            Rectangle().fill(Palette.outline).frame(height: 1)
            HStack(spacing: 10) {
                Image(systemName: "checkmark")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Palette.connected)
                    .accessibilityHidden(true)
                Text(address.map(ConnectWords.connectedTo) ?? "")
                    .font(.subheadline)
                    .foregroundStyle(Palette.muted)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityIdentifier("signIn-server")
                Button(ConnectWords.change, action: change)
                    .buttonStyle(GoldTextButtonStyle())
                    .accessibilityLabel("Change server")
                    .accessibilityIdentifier("signIn-change")
            }
        }
    }
}

#if DEBUG
#Preview("Password") {
    SignInScreen()
        .environment(AppServices.fake(signedIn: false))
        .environment(AppFlow())
        .environment(Navigator())
        .preferredColorScheme(.dark)
}
#endif
