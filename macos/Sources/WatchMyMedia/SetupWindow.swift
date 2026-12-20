import AppKit
import SwiftUI

/// The setup window: one question a screen, centred, with dots for the
/// step. The worker's status moves it on by itself, whether the Mac was
/// approved in the sheet or on the server's page.
struct SetupWindow: View {
    static let id = "setup"

    let model: AppModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openSettings) private var openSettings

    var body: some View {
        let setup = model.setup
        let page = setup.page
        VStack(spacing: 0) {
            VStack(spacing: 0) {
                if let step = page.step {
                    StepDots(step: step)
                        .padding(.bottom, 18)
                }
                content(page)
            }
            .padding(.horizontal, 44)
            .padding(.top, 28)
            .padding(.bottom, 26)
            .frame(maxWidth: .infinity)
            Divider()
            footer(page)
                .padding(.horizontal, 20)
                .padding(.vertical, 14)
        }
        .frame(width: 560)
        .fixedSize(horizontal: false, vertical: true)
        .tint(.brand)
        .navigationTitle(page == .role ? "Welcome to WatchMyMedia" : "Help a server convert video")
        .background(WindowReader { setup.window = $0 })
        .onAppear {
            // One the system restored at launch, unasked, closes again.
            if !model.setupWanted { dismiss() }
        }
        .onDisappear { model.setupClosed() }
        .onChange(of: model.browser.servers) { _, servers in setup.found(servers) }
        .onChange(of: model.worker.status) { old, new in setup.statusChanged(from: old, to: new) }
        .onChange(of: page) { _, new in
            if let text = new.announcement(server: model.worker.serverName, code: model.worker.status?.code) {
                AccessibilityNotification.Announcement(text).post()
            }
        }
    }

    @ViewBuilder
    private func content(_ page: SetupPage) -> some View {
        let setup = model.setup
        let worker = model.worker
        switch page {
        case .role:
            RolePage(title: page.title(server: worker.serverName, code: nil), helps: Bindable(setup).helps,
                     found: model.browser.servers.first?.name)
        case .chooseServer:
            if let left = setup.leftOffline {
                FaultCard(fault: .leftOffline, server: left.server, code: nil) { _ in }
                    .padding(.bottom, 12)
            }
            ChooseServerPage(title: page.title(server: worker.serverName, code: nil),
                             servers: model.browser.servers, selected: Bindable(setup).selected,
                             typing: Bindable(setup).enteringAddress, other: { setup.join($0) })
        case .asking:
            Heading(icon: true, title: page.title(server: worker.serverName, code: nil),
                    lead: "This Mac asks to help. In a moment it shows a code for an admin to approve.")
            ProgressView().controlSize(.small).padding(.top, 18).accessibilityLabel("Asking")
        case .approve(let code):
            Heading(title: page.title(server: worker.serverName, code: code),
                    lead: Self.approveLead(server: worker.serverName, signIn: setup.approvalLink != nil))
            // Read off this screen and typed: not selectable, so it goes
            // on no pasteboard.
            Text(code)
                .font(.system(size: 46, weight: .semibold, design: .monospaced))
                .tracking(10)
                .padding(.top, 20)
                .accessibilityLabel("Code \(code.map(String.init).joined(separator: " "))")
            Label { Text("Waiting for an admin to approve it") } icon: { ProgressView().controlSize(.small) }
                .foregroundStyle(.secondary)
                .padding(.top, 10)
        case .testing:
            Heading(icon: true, title: page.title(server: worker.serverName, code: nil),
                    lead: "Testing its video engine, to know how many plays it can take. About a minute.")
            ProgressView().progressViewStyle(.linear).padding(.top, 20).frame(maxWidth: 320).accessibilityLabel("Setting up")
        case .ready:
            ReadyPage(title: page.title(server: worker.serverName, code: nil), server: worker.serverName, name: worker.name, limit: worker.status?.limit ?? 0,
                      keepAwake: worker.keepAwake, automatic: worker.updatesAutomatically, starts: model.starts)
        case .updating(let version, let step):
            Heading(icon: true, title: page.title(server: worker.serverName, code: nil),
                    lead: Self.updating(version, step: step, server: worker.serverName))
            ProgressView().controlSize(.small).padding(.top, 18).accessibilityLabel("Updating")
        case .fault(let fault):
            FaultCard(fault: fault, server: worker.serverName, code: worker.status?.code, primary: true,
                      act: { act($0) })
            // A fix the program didn't take, such as Ask Again.
            if let failed = worker.actionFailed {
                Text(failed).font(.callout).foregroundStyle(.red).padding(.top, 10)
            }
        }
    }

    /// Approve this Mac's lead: with Sign In and Approve… when the program
    /// said its request's id, else only the code to type on the server.
    static func approveLead(server: String, signIn: Bool) -> String {
        signIn
            ? "\(server) lets a machine in once an admin approves it. Sign in to approve it here, or approve this code on \(server) from any device."
            : "\(server) lets a machine in once an admin approves it. Approve this code on \(server) from any device."
    }

    /// What Updating this Mac says at each step of the installer.
    static func updating(_ version: String, step: UpdateStep, server: String) -> String {
        switch step {
        case .getting:
            return "\(server) runs \(version). This Mac installs it, opens again and asks to join by itself."
        case .waitingForPlays:
            return "\(server) runs \(version). This Mac installs it once the plays it's converting have moved to another machine."
        case .installing:
            return "Installing \(version). WatchMyMedia opens again by itself in a moment."
        }
    }

    @ViewBuilder
    private func footer(_ page: SetupPage) -> some View {
        let setup = model.setup
        HStack {
            switch page {
            case .role:
                Button("Quit") { NSApp.terminate(nil) }
                Spacer()
                Button("Continue") {
                    if setup.helps { model.chooseHelping() } else {
                        model.chooseServerRole()
                        dismiss()
                    }
                }
                .keyboardShortcut(.defaultAction)
            case .chooseServer, .fault(.localNetwork):
                if setup.offersRole {
                    Button("Back") { setup.step = .role }
                        .keyboardShortcut(.cancelAction)
                }
                Spacer()
                Button("Continue") {
                    if let server = model.browser.servers.first(where: { $0.id == setup.selected }) {
                        setup.join(server.chosen)
                    }
                }
                // On a fault, its fix is the default button.
                .keyboardShortcut(page == .chooseServer ? .defaultAction : nil)
                .disabled(setup.selected == nil || page != .chooseServer)
            case .asking, .approve, .updating, .fault:
                Button("Back") { setup.chooseServer() }
                    .keyboardShortcut(.cancelAction)
                Spacer()
                if setup.approvalLink != nil {
                    Button("Sign In and Approve…") { setup.approve() }
                        .keyboardShortcut(.defaultAction)
                }
            case .testing:
                Spacer()
                Button("Done") {}.disabled(true)
            case .ready:
                Button("Open Settings…") {
                    dismiss()
                    openSettings()
                }
                Spacer()
                Button("Done") { dismiss() }
                .keyboardShortcut(.defaultAction)
            }
        }
    }

    private func act(_ fix: FaultCard.Fix) {
        let setup = model.setup
        switch fix {
        case .openPrivacy:
            NSWorkspace.shared.open(URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_LocalNetwork")!)
        case .lookAgain:
            model.browser.restart()
        case .tryAgain:
            model.worker.restart()
        case .chooseAnother:
            setup.chooseServer()
        case .askAgain:
            setup.askAgain()
        case .retest:
            Task { await model.worker.retest() }
        case .openServer:
            if let url = model.worker.status?.serverURL { NSWorkspace.shared.open(url) }
        case .newMachine:
            Task { await model.worker.joinAsNewMachine() }
        case .enterAddress:
            setup.enterAddress()
        case .continueOnProcessor:
            setup.continuedOnProcessor = true
        case .turnOnUpdates:
            model.setUpdatesAutomatically(true)
        }
    }
}

// MARK: Pages

/// The three dots of the worker's setup.
private struct StepDots: View {
    let step: Int

    var body: some View {
        HStack(spacing: 7) {
            ForEach(1...3, id: \.self) { dot in
                Circle()
                    .fill(dot == step ? Color.brandMark : Color.secondary.opacity(0.35))
                    .frame(width: 7, height: 7)
                    .accessibilityHidden(true)
            }
        }
        .accessibilityElement()
        .accessibilityLabel("Step \(step) of 3")
    }
}

private struct Heading: View {
    var icon = false
    let title: String
    let lead: String

    var body: some View {
        if icon {
            Image(nsImage: NSApp.applicationIconImage)
                .resizable()
                .frame(width: 64, height: 64)
                .padding(.bottom, 12)
                .accessibilityHidden(true)
        }
        Text(title)
            .font(.title2.weight(.semibold))
            .accessibilityAddTraits(.isHeader)
            .multilineTextAlignment(.center)
        Text(lead)
            .foregroundStyle(.secondary)
            .multilineTextAlignment(.center)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.top, 6)
    }
}

/// The first launch: Be my media server, or Help my server convert video.
private struct RolePage: View {
    let title: String
    @Binding var helps: Bool
    let found: String?

    var body: some View {
        Heading(icon: true, title: title, lead: "You can change this later in Settings.")
        HStack(alignment: .top, spacing: 14) {
            RoleTile(symbol: "server.rack", title: "Be my media server",
                     text: "Keep your movies, shows and Live TV here, and play them on your TVs, phones and computers.",
                     on: !helps) { helps = false }
            RoleTile(symbol: "arrow.left.arrow.right", title: "Help my server convert video",
                     text: "Take on the work of converting files a TV or phone can't play as they are. Nothing else is set up on this Mac.",
                     on: helps) { helps = true }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("What this Mac will do")
        .padding(.top, 22)
        if let found {
            Label("\(found) is on this network.", systemImage: "circle.fill")
                .labelStyle(DotLabel())
                .foregroundStyle(.secondary)
                .padding(.top, 14)
        }
    }
}

private struct DotLabel: LabelStyle {
    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 6) {
            Circle().fill(.green).frame(width: 7, height: 7)
                .accessibilityHidden(true)
            configuration.title
        }
    }
}

private struct RoleTile: View {
    let symbol: String
    let title: String
    let text: String
    let on: Bool
    let pick: () -> Void

    var body: some View {
        Button(action: pick) {
            VStack(alignment: .leading, spacing: 8) {
                HStack {
                    Image(systemName: symbol)
                        .font(.title3)
                        .frame(width: 34, height: 34)
                        .foregroundStyle(on ? Color.white : Color.primary)
                        .background(on ? Color.brand : Color.secondary.opacity(0.15), in: RoundedRectangle(cornerRadius: 8))
                        .accessibilityHidden(true)
                    Spacer()
                    // Selected is said by the tile's trait.
                    Image(systemName: on ? "checkmark.circle.fill" : "circle")
                        .foregroundStyle(on ? Color.brandMark : Color.secondary)
                        .accessibilityHidden(true)
                }
                Text(title).font(.headline)
                Text(text)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(14)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .background(on ? Color.brandMark.opacity(0.12) : Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: 10))
            .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(on ? Color.brandMark : Color.secondary.opacity(0.25), lineWidth: on ? 2 : 1))
            .contentShape(RoundedRectangle(cornerRadius: 10))
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? [.isSelected] : [])
    }
}

/// Setup 1: the servers on the network, as a list like Wi-Fi's. One on an
/// older release is listed and can't be picked, with the reason on its
/// right. Other Server… takes an address.
private struct ChooseServerPage: View {
    let title: String
    let servers: [FoundServer]
    @Binding var selected: FoundServer.ID?
    @Binding var typing: Bool
    let other: (ChosenServer) -> Void
    @State private var address = ""

    var body: some View {
        Heading(title: title, lead: "These are the WatchMyMedia servers on your network.")
        VStack(spacing: 0) {
            if servers.isEmpty {
                Label { Text("Looking for servers…") } icon: { ProgressView().controlSize(.small) }
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, minHeight: 56)
            }
            ForEach(servers) { server in
                ServerRow(name: server.name, address: server.detail,
                          behind: Versions.serverIsBehind(server.version), on: selected == server.id) {
                    selected = server.id
                }
                if server.id != servers.last?.id { Divider().padding(.leading, 48) }
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Servers on this network")
        .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: 8))
        .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(Color.secondary.opacity(0.25)))
        .padding(.top, 18)
        HStack(spacing: 10) {
            Button("Other Server…") { typing = true }
                .controlSize(.small)
            Text("For one on another part of your network.")
                .font(.callout)
                .foregroundStyle(.secondary)
            Spacer()
        }
        .padding(.top, 10)
        .sheet(isPresented: $typing) {
            OtherServerSheet(address: $address) { typed in
                typing = false
                if let typed { other(ChosenServer(id: nil, name: typed, address: typed)) }
            }
        }
    }
}

private struct ServerRow: View {
    let name: String
    let address: String
    let behind: Bool
    let on: Bool
    let pick: () -> Void

    var body: some View {
        Button(action: pick) {
            HStack(spacing: 12) {
                Image(systemName: "server.rack")
                    .frame(width: 24)
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 1) {
                    Text(name).fontWeight(.medium)
                    Text(address).font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                if behind {
                    Text("Needs an update first").font(.caption).foregroundStyle(.secondary)
                } else if on {
                    // Selected is said by the row's trait.
                    Image(systemName: "checkmark").foregroundStyle(Color.brandMark).fontWeight(.bold)
                        .accessibilityHidden(true)
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 9)
            .background(on ? Color.brandMark.opacity(0.15) : .clear)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(behind)
        .opacity(behind ? 0.55 : 1)
        .accessibilityAddTraits(on ? [.isSelected] : [])
    }
}

private struct OtherServerSheet: View {
    @Binding var address: String
    let done: (String?) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Enter the server's address").font(.headline)
            Text("The address you open WatchMyMedia at, such as http://192.168.1.10:27587.")
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            TextField("Address", text: $address)
                .textFieldStyle(.roundedBorder)
                .onSubmit { submit() }
            HStack {
                Spacer()
                Button("Cancel") { done(nil) }
                    .keyboardShortcut(.cancelAction)
                Button("Continue") { submit() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(WorkerStatus.url(for: address)?.host == nil)
            }
        }
        .padding(20)
        .frame(width: 380)
    }

    private func submit() {
        guard WorkerStatus.url(for: address)?.host != nil else { return }
        done(address.trimmingCharacters(in: .whitespaces))
    }
}

/// Setup 3: what changed, and the defaults it took.
struct ReadyPage: View {
    let title: String
    let server: String
    let name: String
    let limit: Int
    let keepAwake: Bool
    let automatic: Bool
    let starts: WorkerStart

    /// What the Mac does from now on, as Starts has it.
    static func lead(server: String, starts: WorkerStart) -> String {
        let sends = "\(server) sends it plays to convert by itself."
        switch starts {
        case .atLogin:
            return "\(sends) WatchMyMedia stays in the menu bar and starts when you log in; to keep it converting with nobody logged in, choose Before anyone logs in in Settings."
        case .whenOpened:
            return "\(sends) WatchMyMedia stays in the menu bar and converts while it's open; to start it when you log in, or with nobody logged in, choose under Starts in Settings."
        case .beforeLogin:
            return "\(sends) It keeps converting with nobody logged in, and WatchMyMedia stays in the menu bar to show how it's doing."
        }
    }

    var body: some View {
        Image(systemName: "checkmark.circle.fill")
            .font(.system(size: 52))
            .foregroundStyle(Color.brandMark)
            .padding(.bottom, 12)
            .accessibilityHidden(true)
        Heading(title: title, lead: Self.lead(server: server, starts: starts))
        Form {
            LabeledContent("Name on \(server)", value: name)
            LabeledContent("Plays at once", value: limit > 0 ? "Up to \(limit), as tested" : "As tested")
            LabeledContent("Keep this Mac awake", value: keepAwake ? "While plugged in" : "While converting")
            LabeledContent("Updates", value: automatic ? "Automatic, with \(server)" : "Off")
        }
        .formStyle(.grouped)
        .scrollDisabled(true)
        .frame(height: 176)
        .padding(.top, 6)
        Text("Change any of these in Settings, now or later.")
            .font(.callout)
            .foregroundStyle(.secondary)
    }
}

/// Setup when it can't go on: why, in place of the step, with the fix as a
/// button.
struct FaultCard: View {
    enum Fix: Equatable {
        case openPrivacy, lookAgain, tryAgain, chooseAnother, askAgain, retest, openServer
        case newMachine, enterAddress, continueOnProcessor, turnOnUpdates
    }

    /// A count at the start of a sentence: "Three", up to "Nine", then
    /// digits.
    static func count(_ count: Int) -> String {
        let words = ["Zero", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine"]
        return words.indices.contains(count) ? words[count] : "\(count)"
    }

    /// "21:40", "21:40 tomorrow", or the day and time.
    static func time(_ date: Date, now: Date) -> String {
        let clock = date.formatted(date: .omitted, time: .shortened)
        let calendar = Calendar.current
        if calendar.isDate(date, inSameDayAs: now) { return clock }
        if let tomorrow = calendar.date(byAdding: .day, value: 1, to: now), calendar.isDate(date, inSameDayAs: tomorrow) {
            return "\(clock) tomorrow"
        }
        return date.formatted(date: .abbreviated, time: .shortened)
    }

    let fault: SetupFault
    let server: String
    let code: String?
    /// The page itself: its first fix is the default button.
    var primary = false
    let act: (Fix) -> Void

    var body: some View {
        let words = Self.words(fault, server: server, code: code)
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: words.mark.symbol)
                .font(.title2)
                .foregroundStyle(words.mark.color)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 6) {
                Text(words.title).font(.headline).accessibilityAddTraits(.isHeader)
                Text(Self.styled(words))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                HStack {
                    ForEach(Array(words.fixes.enumerated()), id: \.element.label) { index, fix in
                        Button(fix.label) { act(fix.fix) }
                            .keyboardShortcut(primary && index == 0 ? .defaultAction : nil)
                    }
                }
                .padding(.top, 6)
            }
            Spacer(minLength: 0)
        }
        .padding(16)
        .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: 10))
    }

    struct Words: Equatable {
        var title: String
        var text: String
        var mark: Mark
        var fixes: [Labelled]
        /// What the text names to type or look for (an address), set in a
        /// monospaced font.
        var code: [String] = []
    }

    /// The card's text, with what it names to type or look for set as code
    /// wherever it stands whole: 192.0.2.1 inside 192.0.2.10 isn't it.
    static func styled(_ words: Words) -> AttributedString {
        var text = AttributedString(words.text)
        for code in Set(words.code) where !code.isEmpty {
            var from = text.startIndex
            while let found = text[from...].range(of: code) {
                from = found.upperBound
                let before = found.lowerBound > text.startIndex ? text.characters[text.characters.index(before: found.lowerBound)] : nil
                let after = found.upperBound < text.endIndex ? text.characters[found.upperBound] : nil
                guard !(before.map(continuesCode) ?? false), !(after.map(continuesCode) ?? false) else { continue }
                text[found].inlinePresentationIntent = .code
            }
        }
        return text
    }

    private static func continuesCode(_ character: Character) -> Bool { character.isLetter || character.isNumber }

    /// What a card is: a problem, something to see to, or a wait that
    /// passes by itself, marked in the yellow of the menu's dot for the
    /// same state.
    enum Mark: Equatable {
        case problem, warning, wait

        var symbol: String {
            switch self {
            case .problem: return "xmark.octagon.fill"
            case .warning: return "exclamationmark.triangle.fill"
            case .wait: return "clock.fill"
            }
        }

        var color: Color {
            switch self {
            case .problem: return .red
            case .warning: return .orange
            case .wait: return Color(nsColor: WorkerSummary.Mark.busy.color)
            }
        }
    }

    struct Labelled: Equatable {
        var label: String
        var fix: Fix
    }

    static func words(_ fault: SetupFault, server: String, code: String?, now: Date = Date()) -> Words {
        switch fault {
        case .localNetwork:
            return Words(title: "WatchMyMedia can't look on your network",
                text: "macOS asked the first time, and the answer was Don't Allow. Turn on WatchMyMedia in Privacy & Security › Local Network.",
                mark: .problem, fixes: [Labelled(label: "Open Privacy & Security", fix: .openPrivacy), Labelled(label: "Try Again", fix: .lookAgain)])
        case .noAnswer:
            return Words(title: "\(server) didn't answer",
                text: "Check that it's on and that this Mac is on the same network. This Mac keeps trying.",
                mark: .problem, fixes: [Labelled(label: "Try Again", fix: .tryAgain), Labelled(label: "Choose Another Server", fix: .chooseAnother)])
        case .notLocal:
            return Words(title: "\(server) only lets in machines on its own network",
                text: "This Mac reaches it from outside, such as through a VPN. Join the network the server is on, then try again.",
                mark: .problem, fixes: [Labelled(label: "Try Again", fix: .tryAgain)])
        case .turnedAway(let after):
            let when = after.map { "This Mac can ask again after \(Self.time($0, now: now)); it won't ask by itself." }
                ?? "This Mac won't ask again by itself."
            return Words(title: "\(server) turned this Mac away",
                text: "An admin chose Turn Away. \(when)",
                mark: .warning, fixes: [Labelled(label: "Choose Another Server", fix: .chooseAnother)])
        case .expired:
            let ran = code.map { "Code \($0) ran out" } ?? "The code ran out"
            return Words(title: "Nobody approved this Mac in time",
                text: "\(ran) after 10 minutes. Ask again for a new one, and approve it on \(server).",
                mark: .warning, fixes: [Labelled(label: "Ask Again", fix: .askAgain)])
        case .serverBehind(let theirs, let mine):
            return Words(title: "\(server) needs an update first",
                text: "It's on \(theirs) and this Mac on \(mine). Update \(server), and this Mac joins by itself.",
                mark: .warning, fixes: [Labelled(label: "Open \(TitleCase.of(server))", fix: .openServer)])
        case .busy(let retry):
            let when = retry.map { RelativeDateTimeFormatter.full.localizedString(for: max($0, now), relativeTo: now) } ?? "in a moment"
            return Words(title: "Five machines are already waiting at \(server)",
                text: "An admin has to approve or turn some away first. This Mac asks again by itself \(when).",
                mark: .warning, fixes: [Labelled(label: "Choose Another Server", fix: .chooseAnother)])
        case .noGPU(let plays, let canContinue):
            // As the Windows app says it of a graphics card, for a Mac's encoder.
            let count = plays > 0 ? ": up to \(plays == 1 ? "1 play" : "\(plays) plays") at once" : ""
            let text = canContinue
                ? "macOS didn't let it use the encoder, so this Mac converts with its processor\(count). Update macOS, then test again."
                : "macOS didn't let it use the encoder, so this Mac would convert with its processor\(count), once an admin allows that on \(server)'s Transcoding page. Update macOS, then test again."
            var fixes = [Labelled(label: "Test Again", fix: .retest)]
            if canContinue { fixes.append(Labelled(label: "Continue with the Processor", fix: .continueOnProcessor)) }
            return Words(title: "This Mac couldn't use its video encoder", text: text, mark: .warning, fixes: fixes)
        case .removed:
            return Words(title: "\(server) removed this Mac",
                text: "An admin removed it on the server's page, so it no longer converts there. To help again, ask to join; an admin approves it once more.",
                mark: .warning, fixes: [Labelled(label: "Ask Again", fix: .askAgain), Labelled(label: "Choose Another Server", fix: .chooseAnother)])
        case .serverChanged(let host):
            return Words(title: "\(server) doesn't know this Mac any more",
                text: "Something at \(host ?? "its address") answers as \(server), but not with the key this Mac trusts. If \(server) was reinstalled or restored from a backup, ask to join it again. If not, leave this Mac as it is.",
                mark: .problem, fixes: [Labelled(label: "Ask Again", fix: .askAgain)], code: host.map { [$0] } ?? [])
        case .duplicate(let from):
            return Words(title: "This Mac's approval is in use on another machine",
                text: "\(server) also sees it from \(from ?? "another address"), and lets in only one. That's usually a Mac restored from this one's backup. Join this Mac as a new machine, then remove the copy on the server's page.",
                mark: .problem, fixes: [Labelled(label: "Join as a New Machine", fix: .newMachine)], code: from.map { [$0] } ?? [])
        case .proxied(let example):
            let address = example.map { ", such as \($0)" } ?? ""
            return Words(title: "\(server) is reached through a proxy",
                text: "From there it can't tell that this Mac is on its network, so it lets no machine ask that way. Choose the server by its own address\(address).",
                mark: .problem, fixes: [Labelled(label: "Enter an Address…", fix: .enterAddress), Labelled(label: "Choose Another Server", fix: .chooseAnother)],
                code: example.map { [$0] } ?? [])
        case .cantUpdate(let version, let why, let retry):
            let title = "\(server) is on \(version)"
            // The installer waits longer after each failure, and says when.
            let when = retry.map { " at \(Self.time($0, now: now))" } ?? ""
            let byHand = Labelled(label: "Open \(TitleCase.of(server))", fix: .openServer)
            switch why {
            case .turnedOff:
                return Words(title: title,
                    text: "Update automatically is off, so this Mac doesn't install \(version) by itself. Turn it on, or install \(version) on this Mac yourself, and it joins.",
                    mark: .warning, fixes: [Labelled(label: "Turn On Update Automatically", fix: .turnOnUpdates)])
            case .notOut:
                return Words(title: title,
                    text: "\(version) isn't out for Mac yet. This Mac looks for it again by itself\(when), installs it, and joins.",
                    mark: .wait, fixes: [])
            case .tooOld:
                return Words(title: title,
                    text: "\(version) is too old to download for this Mac. It joins once \(server) is on a newer release, or install \(version) on this Mac yourself.",
                    mark: .wait, fixes: [])
            case .limit:
                return Words(title: title,
                    text: "This Mac has installed several versions in a short time, so it waits before the next. It installs \(version) by itself\(when), and joins.",
                    mark: .wait, fixes: [])
            case .download:
                return Words(title: title,
                    text: "This Mac couldn't download \(version). It tries again by itself\(when), or install \(version) on this Mac yourself, and it joins.",
                    mark: .warning, fixes: [])
            case .untrusted:
                return Words(title: title,
                    text: "The copy of \(version) this Mac downloaded wasn't signed by WatchMyMedia, so it wasn't installed. It tries again by itself\(when).",
                    mark: .warning, fixes: [])
            case .wrongVersion:
                return Words(title: title,
                    text: "The copy of \(version) this Mac installed reports itself as another version, so it can't join \(server) with it. It tries again by itself\(when).",
                    mark: .warning, fixes: [])
            case .helper:
                return Words(title: title,
                    text: "The worker program in the copy of \(version) this Mac installed wasn't signed by WatchMyMedia, so this Mac didn't run it and put back the version it had. It tries again by itself\(when).",
                    mark: .warning, fixes: [])
            case .notWritable:
                return Words(title: title,
                    text: "Install the new version by hand. This account can't replace WatchMyMedia: another account installed it, or it's on another disk. Once this Mac has \(version), it joins by itself.",
                    mark: .warning, fixes: [byHand])
            case .plays:
                return Words(title: title,
                    text: "The plays converting here didn't move to another machine within 30 minutes, so this Mac kept converting them. It tries again by itself\(when).",
                    mark: .wait, fixes: [])
            case .system:
                return Words(title: title,
                    text: "macOS didn't let this Mac install \(version). It tries again by itself\(when), or install \(version) on this Mac yourself, and it joins.",
                    mark: .warning, fixes: [])
            case .noInstaller:
                return Words(title: title,
                    text: "This copy of WatchMyMedia can't update itself. Install \(version) on this Mac, and it joins by itself.",
                    mark: .warning, fixes: [byHand])
            case .failed:
                return Words(title: title,
                    text: "This Mac couldn't install \(version). It tries again by itself\(when), or install \(version) on this Mac yourself, and it joins.",
                    mark: .warning, fixes: [])
            case .development:
                return Words(title: title,
                    text: "\(version) is a development build, which this Mac can't download. Install the same build on this Mac, or a release on \(server), and it joins by itself.",
                    mark: .warning, fixes: [byHand])
            }
        case .refused:
            return Words(title: "\(server) no longer lets this Mac in",
                text: "Its key no longer works there. Ask again to have an admin approve it.",
                mark: .warning, fixes: [Labelled(label: "Ask Again", fix: .askAgain), Labelled(label: "Choose Another Server", fix: .chooseAnother)])
        case .twoServers(let addresses):
            let list = addresses.formatted(.list(type: .and))
            let choose = [Labelled(label: "Choose Server…", fix: .chooseAnother)]
            guard addresses.count > 2 else {
                return Words(title: "Two machines answer as \(server)",
                    text: "Machines at \(list) both announce \(server), so this Mac joins neither. One may be a copy of the server. Choose the one that's yours.",
                    mark: .warning, fixes: choose, code: addresses)
            }
            return Words(title: "\(Self.count(addresses.count)) machines answer as \(server)",
                text: "Machines at \(list) all announce \(server), so this Mac joins none of them. Some may be copies of the server. Choose the one that's yours.",
                mark: .warning, fixes: choose, code: addresses)
        case .notOurs(let puttingBack):
            // Not about any server: macOS's check of this copy.
            return Words(title: "This copy of WatchMyMedia can't convert",
                text: puttingBack
                    ? "Its worker program wasn't signed by WatchMyMedia, so this Mac didn't run it. WatchMyMedia puts back the version it had before, and opens again by itself."
                    : "Its worker program wasn't signed by WatchMyMedia, so this Mac doesn't run it. Download WatchMyMedia again from watchmy.media, and replace this copy with it.",
                mark: puttingBack ? .wait : .problem, fixes: [])
        case .cantPutBack(let version, let retry):
            // Not about any server either: this Mac's own copy.
            let when = retry.map { " at \(Self.time($0, now: now))" } ?? ""
            return Words(title: "WatchMyMedia \(version) can't convert",
                text: "The copy of \(version) this Mac installed didn't check out when it first started, and this Mac couldn't put back the version it had yet, so it doesn't convert. It tries again by itself\(when), or download WatchMyMedia again from watchmy.media, and replace this copy with it.",
                mark: .warning, fixes: [])
        case .leftOffline:
            // No button: the server that didn't answer wouldn't open either.
            return Words(title: "Left \(server)",
                text: "\(server) didn't answer, so it still lists this Mac. Remove it on the server's Transcoding page when it's back.",
                mark: .warning, fixes: [])
        }
    }
}

/// Hands the hosting window to the model, for the approval sheet.
private struct WindowReader: NSViewRepresentable {
    let found: (NSWindow?) -> Void

    func makeNSView(context: Context) -> NSView {
        let view = NSView()
        DispatchQueue.main.async { [weak view] in found(view?.window) }
        return view
    }

    func updateNSView(_ nsView: NSView, context: Context) {}
}

extension RelativeDateTimeFormatter {
    /// "in 2 minutes".
    static let full: RelativeDateTimeFormatter = {
        let formatter = RelativeDateTimeFormatter()
        formatter.unitsStyle = .full
        return formatter
    }()
}
