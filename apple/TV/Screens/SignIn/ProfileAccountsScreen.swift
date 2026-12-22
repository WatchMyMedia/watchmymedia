import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

// Apple TV profiles: the app runs as the profile using the Apple TV
// (AppServices.profiles). A profile with no account of its own chooses one
// of the accounts signed in on the box, at its first open and from
// Settings › Account & devices › Account on this profile. An account with
// limits is chosen at once; one without is approved from that person's
// phone with the sign-in code, in a sheet over the list.

/// A profile's first open: what choosing does on the left, the accounts on
/// this Apple TV by server on the right, then Sign in with another account
/// and Add a server. Focus starts on the first account; Menu leaves the
/// app, as on Connect to your server, and nothing is chosen.
struct ProfileFirstOpenScreen: View {
    let profiles: any ProfilesRepository
    @Environment(AppServices.self) private var services

    var body: some View {
        ProfileFirstOpenContent(model: ProfileAccountsModel(profiles: profiles, servers: services.servers, auth: services.auth))
    }
}

private struct ProfileFirstOpenContent: View {
    @State var model: ProfileAccountsModel
    @Environment(AppFlow.self) private var flow
    @Environment(AppServices.self) private var services
    @Environment(ProfileWelcome.self) private var welcome
    @FocusState private var focus: String?

    var body: some View {
        AccountChrome {
            HStack(alignment: .top, spacing: 100) {
                VStack(alignment: .leading, spacing: 24) {
                    Kicker(text: ProfileWords.kicker)
                    Text(ProfileWords.firstOpenTitle)
                        .font(.tv(.title2))
                        .foregroundStyle(Palette.text)
                        .accessibilityAddTraits(.isHeader)
                    Text(ProfileWords.firstOpenBody)
                        .font(.tv(.body))
                        .foregroundStyle(Palette.textSecondary)
                        .fixedSize(horizontal: false, vertical: true)
                    Text(ProfileWords.firstOpenNote)
                        .font(.tv(.caption1))
                        .foregroundStyle(Palette.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .frame(width: 720, alignment: .leading)
                .padding(.top, 90)
                ScrollView(.vertical) {
                    ProfileAccountList(model: model, focus: $focus, marksThisProfile: false,
                                       signInAnother: { flow.signingInAnother = true },
                                       addServer: { flow.startAdding(services) })
                        .padding(.vertical, 24)
                        .padding(.horizontal, 30)
                }
                .padding(.horizontal, -30)
                .frame(width: 940)
                .frame(maxHeight: 870)
                .focusSection()
            }
            .padding(.leading, TVLayout.gutter)
            .padding(.top, 150)
            .padding(.bottom, TVLayout.safeBottom)
        }
        .defaultFocus($focus, model.groups.first?.rows.first?.id)
        .task { await model.check() }
        .onAppear { welcome.expectsChoice = true }
        // After the root has heard of a change of account, which takes this screen away.
        .onDisappear { Task { welcome.expectsChoice = false } }
        .profileApproval(model)
    }
}

/// Settings › Account & devices › Account on this profile: the same
/// accounts, this profile's marked This profile, with what choosing each
/// would do beside the list. Menu goes back and changes nothing.
struct TVProfileAccountScreen: View {
    let profiles: any ProfilesRepository
    let onClose: () -> Void
    @Environment(AppServices.self) private var services

    var body: some View {
        TVProfileAccountContent(model: ProfileAccountsModel(profiles: profiles, servers: services.servers, auth: services.auth), onClose: onClose)
    }
}

private struct TVProfileAccountContent: View {
    @State var model: ProfileAccountsModel
    let onClose: () -> Void
    @Environment(AppFlow.self) private var flow
    @Environment(AppServices.self) private var services
    @Environment(ProfileWelcome.self) private var welcome
    @FocusState private var focus: String?

    private var focusedRow: ProfileAccountsModel.Row? {
        model.groups.lazy.flatMap(\.rows).first { $0.id == focus }
    }

    var body: some View {
        TVTaskFrame(
            crumb: "\(SettingsWords.settings) › \(SettingsWords.accountAndDevices) › \(ProfileWords.accountRow)",
            title: ProfileWords.accountRow, lede: ProfileWords.choosePageLede,
            hint: focusedRow.map { ProfileWords.accountHint($0.account, current: model.current) }
        ) {
            HStack(alignment: .top, spacing: 70) {
                ScrollView(.vertical) {
                    ProfileAccountList(model: model, focus: $focus, marksThisProfile: true,
                                       // Sign-in on the server in use, as Add a server's second step: the account
                                       // signed in becomes this profile's, and the one before stays on the box.
                                       signInAnother: { onClose(); flow.startAdding(services, signingInTo: services.servers.current?.server.id) },
                                       addServer: { onClose(); flow.startAdding(services) },
                                       chosen: onClose)
                        .padding(.vertical, 24)
                        .padding(.horizontal, 30)
                }
                // Clipped above the hint; the padding inside leaves room for a focused row's lift.
                .padding(.horizontal, -30)
                .frame(width: 940)
                .frame(maxHeight: 660)
                .focusSection()
                if let row = focusedRow {
                    VStack(alignment: .leading, spacing: 12) {
                        Text(row.name).font(.system(size: 24, weight: .bold)).foregroundStyle(Palette.text)
                        ForEach(model.help(for: row, current: model.current), id: \.self) { line in
                            Text(line).font(.system(size: 18)).lineSpacing(4).foregroundStyle(Palette.textSecondary)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    .padding(.horizontal, 28).padding(.vertical, 26)
                    .frame(width: 400, alignment: .leading)
                    .background(.white.opacity(0.05), in: RoundedRectangle(cornerRadius: 20))
                    .accessibilityElement(children: .combine)
                }
            }
        }
        .defaultFocus($focus, model.current?.id ?? model.groups.first?.rows.first?.id)
        .task { await model.check() }
        .onAppear { welcome.expectsChoice = true }
        .onDisappear { Task { welcome.expectsChoice = false } }
        .onExitCommand(perform: onClose)
        .profileApproval(model)
    }
}

/// The accounts by server, then Sign in with another account and Add a server.
private struct ProfileAccountList: View {
    let model: ProfileAccountsModel
    var focus: FocusState<String?>.Binding
    /// Settings marks the account this profile uses; the first open has none.
    let marksThisProfile: Bool
    let signInAnother: () -> Void
    let addServer: () -> Void
    /// After an account is chosen at once (the account in use changing rebuilds the tabs by itself).
    var chosen: () -> Void = {}

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ForEach(model.groups) { group in
                Text("\(Text(group.title.uppercased()))\(group.down ? Text("  \(ProfileWords.notAnswering)").foregroundStyle(Palette.warning) : Text(""))")
                    .font(.system(size: 16, weight: .bold))
                    .tracking(1.2)
                    .foregroundStyle(Palette.muted)
                    .padding(.top, 12)
                    .accessibilityAddTraits(.isHeader)
                ForEach(group.rows) { row in
                    Button { Task { if await model.choose(row) { chosen() } } } label: {
                        ProfileAccountLabel(row: row, marksThisProfile: marksThisProfile, choosing: model.choosing == row.id)
                    }
                    .buttonStyle(TVListRowStyle(minHeight: 96))
                    .disabled(!row.canChoose || model.choosing != nil)
                    .focused(focus, equals: row.id)
                    .accessibilityLabel(row.accessibilityLabel)
                    .accessibilityIdentifier("profile-account-\(row.id)")
                }
            }
            if let error = model.error { WarningLine(text: error) }
            VStack(alignment: .leading, spacing: 12) {
                Button(action: signInAnother) { Text(ProfileWords.signInAnother) }
                    .buttonStyle(TVListRowStyle(minHeight: 88))
                    .focused(focus, equals: "sign-in")
                    .accessibilityIdentifier("profile-sign-in")
                Button(action: addServer) { Text(ProfileWords.addServer) }
                    .buttonStyle(TVListRowStyle(minHeight: 88))
                    .focused(focus, equals: "add-server")
                    .accessibilityIdentifier("profile-add-server")
            }
            .padding(.top, 18)
        }
    }
}

private struct ProfileAccountLabel: View {
    let row: ProfileAccountsModel.Row
    let marksThisProfile: Bool
    let choosing: Bool
    @Environment(\.tvRowFocused) private var focused

    var body: some View {
        HStack(spacing: 18) {
            ProfileMonogram(initial: row.initial, size: 56)
            VStack(alignment: .leading, spacing: 2) {
                Text(row.name).lineLimit(1)
                Text(row.line)
                    .font(.tv(.caption2))
                    .foregroundStyle(row.canChoose ? (focused ? Color.tvOnWhiteMuted : Palette.muted) : (focused ? Color(hex: 0x9A4A10) : Palette.warning))
                    .lineLimit(1)
            }
            Spacer(minLength: 12)
            if choosing {
                TVSpinner().tint(focused ? Palette.ground : Palette.text)
            } else if marksThisProfile && row.isThisProfiles {
                TVBadge(ProfileWords.thisProfile, style: .gold, size: 13)
            }
        }
        .accessibilityElement(children: .combine)
    }
}

/// The account's initial in a burgundy circle, as Servers draws the person's.
struct ProfileMonogram: View {
    let initial: String
    var size: CGFloat = 56

    var body: some View {
        Text(initial)
            .font(.system(size: size * 0.45, weight: .bold))
            .foregroundStyle(.white)
            .frame(width: size, height: size)
            .background(Palette.burgundy, in: Circle())
            .overlay(Circle().strokeBorder(Palette.burgundyEdge, lineWidth: 2))
            .accessibilityHidden(true)
    }
}

extension View {
    /// The code for an account without limits, over the list while the model has one.
    func profileApproval(_ model: ProfileAccountsModel) -> some View {
        fullScreenCover(isPresented: Binding(get: { model.approval != nil }, set: { if !$0 { model.endApproval() } })) {
            if let approval = model.approval { ProfileApprovalSheet(model: approval, close: model.endApproval) }
        }
    }
}

/// "Sam approves this once": the account's server's sign-in code and its QR
/// code, the steps on that person's phone, and New code, Use a password
/// instead (the account's name filled in) and Choose another account. The
/// profile opens as the account by itself once it is approved.
private struct ProfileApprovalSheet: View {
    private enum Field: Hashable { case newCode, password, signIn }

    @State var model: SignInModel
    let close: () -> Void
    @FocusState private var field: Field?

    private var account: DeviceAccount? { model.approving }
    private var name: String { account?.user.name ?? "" }

    var body: some View {
        ZStack {
            Color.black.opacity(0.66).ignoresSafeArea()
            VStack(alignment: .leading, spacing: 24) {
                Text(ProfileWords.approvesOnce(name))
                    .font(.tv(.title3))
                    .foregroundStyle(Palette.text)
                    .accessibilityAddTraits(.isHeader)
                if let account {
                    Text(ProfileWords.approveBody(account))
                        .font(.tv(.body))
                        .foregroundStyle(Palette.textSecondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if model.codeSignIn { code } else { password }
            }
            .padding(56)
            .frame(width: 1380, alignment: .leading)
            .background(Color(hex: 0x242428).opacity(0.98), in: RoundedRectangle(cornerRadius: 32))
            .shadow(color: .black.opacity(0.7), radius: 50, y: 40)
        }
        .presentationBackground(.clear)
        .task(id: model.codeSignIn ? model.pairingRun : -1) { await model.pair() }
        .onExitCommand {
            if model.codeSignIn { close() } else { model.usePairingCode() }
        }
    }

    // Code and form in this one body, so focus finds the form (apple/AGENTS.md).
    @ViewBuilder private var code: some View {
        HStack(alignment: .center, spacing: 40) {
            pairingQR(model, size: 300)
            VStack(alignment: .leading, spacing: 20) {
                Text(TVSignInWords.stepOne(link: model.waitingCode?.linkURL)).font(.tv(.body))
                Text(ProfileWords.stepTwo(name)).font(.tv(.body))
                if case .waiting(let code) = model.pairing {
                    PairingCodeText(code: code.code)
                    TimelineView(.periodic(from: .now, by: 30)) { context in
                        Text(ProfileWords.goodFor(expiresAt: code.expiresAt, name: name, now: context.date))
                            .font(.tv(.caption1))
                            .foregroundStyle(Palette.muted)
                    }
                } else {
                    pairingCodeArea(model)
                }
            }
            .foregroundStyle(Palette.textSecondary)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        HStack(spacing: 24) {
            Button(ProfileWords.newCode) { model.newCode() }
                .buttonStyle(TVButtonStyle(kind: .secondary))
                .focused($field, equals: .newCode)
                .accessibilityIdentifier("profile-new-code")
            if model.passwordAllowed {
                Button(ProfileWords.usePassword) { model.usePassword() }
                    .buttonStyle(TVButtonStyle())
            }
            Button(ProfileWords.chooseAnother, action: close)
                .buttonStyle(TVButtonStyle())
                .accessibilityIdentifier("profile-choose-another")
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .focusSection()
        .defaultFocus($field, .newCode)
    }

    @ViewBuilder private var password: some View {
        HStack(spacing: 16) {
            Text(TVSignInWords.passwordLabel).font(.tv(.body)).foregroundStyle(Palette.muted).frame(width: 150, alignment: .leading)
            SecureField(TVSignInWords.passwordLabel, text: $model.password)
                .textContentType(.password)
                .font(.tv(.body))
                .frame(width: 714)
                .focused($field, equals: .password)
                .onSubmit { Task { await model.signIn() } }
        }
        .disabled(model.busy)
        if let error = model.error { WarningLine(text: error) }
        HStack(spacing: 24) {
            Button { Task { await model.signIn() } } label: {
                if model.busy { TVSpinner() } else { Text(TVSignInWords.signIn) }
            }
            .buttonStyle(TVButtonStyle(kind: .primary))
            .disabled(model.busy)
            .focused($field, equals: .signIn)
            Button(TVSignInWords.useCode) { model.usePairingCode() }
                .buttonStyle(TVButtonStyle())
            Button(ProfileWords.chooseAnother, action: close)
                .buttonStyle(TVButtonStyle())
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .focusSection()
        .defaultFocus($field, .password)
    }
}

/// "Watching as Robin" at the top right, the account's initial beside it,
/// and whose it is under it: after a profile switch and after choosing an
/// account. It takes no focus and goes after four seconds, as the Servers
/// note does (`-serverNoteSeconds` keeps both up longer in a debug build).
struct ProfileNoteBanner: View {
    let note: ProfileWelcome.Note

    var body: some View {
        HStack(spacing: 20) {
            ProfileMonogram(initial: note.initial, size: 64)
            VStack(alignment: .leading, spacing: 4) {
                Text(note.title).font(.tv(.callout, .bold)).foregroundStyle(Palette.text)
                Text(note.line).font(.tv(.caption2)).foregroundStyle(Palette.muted)
            }
            .lineLimit(1)
        }
        .padding(.leading, 18).padding(.trailing, 32).padding(.vertical, 18)
        .background(Color(hex: 0x1C1C1E).opacity(0.95), in: RoundedRectangle(cornerRadius: 26))
        .shadow(color: .black.opacity(0.7), radius: 40, y: 30)
        .padding(.trailing, TVLayout.gutter)
        .allowsHitTesting(false)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(note.title). \(note.line)")
        .accessibilityIdentifier("profile-note")
        .transition(.move(edge: .trailing).combined(with: .opacity))
    }
}

extension View {
    func profileNote(_ welcome: ProfileWelcome, duration: Duration) -> some View {
        overlay(alignment: .topTrailing) {
            if let note = welcome.note {
                ProfileNoteBanner(note: note)
                    .padding(.top, 140)
                    .task(id: note) {
                        AccessibilityNotification.Announcement("\(note.title). \(note.line)").post()
                        guard (try? await Task.sleep(for: duration)) != nil else { return }
                        if welcome.note == note { welcome.note = nil }
                    }
            }
        }
        .animation(.easeOut(duration: 0.25), value: welcome.note)
    }
}
