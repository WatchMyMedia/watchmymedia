import SwiftUI

/// Settings (⌘,). A worker's is the one place to change it, applying each
/// change at once, as macOS's own settings do: a switch when it's flipped,
/// the name on Return or leaving the field. Take new plays, Plays at once
/// and the name are the server's too, shown and changed on its page.
struct SettingsWindow: View {
    let model: AppModel

    var body: some View {
        Group {
            if model.role == .worker {
                WorkerSettings(model: model, worker: model.worker)
            } else {
                ServerSettings(model: model)
            }
        }
        .tint(.brand)
    }
}

/// A server's settings are on its web pages; this window says so.
private struct ServerSettings: View {
    let model: AppModel

    var body: some View {
        Form {
            Section {
                Text("This Mac is a WatchMyMedia server. Its settings are in WatchMyMedia, in your browser.")
                    .fixedSize(horizontal: false, vertical: true)
                Toggle("Open at login", isOn: Binding(get: { model.openAtLogin }, set: { model.setOpenAtLogin($0) }))
            }
            HStack {
                Button("Open WatchMyMedia") { model.server.openInBrowser(path: "settings") }
                Spacer()
                Button("Make This Mac a Worker…") { model.makeThisMacAWorker() }
            }
        }
        .formStyle(.grouped)
        .frame(width: 480)
        .fixedSize()
    }
}

private struct WorkerSettings: View {
    let model: AppModel
    let worker: WorkerController
    @State private var name = ""
    @FocusState private var naming: Bool
    private let person = WorkerStart.person

    private func startsFix(_ fix: AppModel.StartsNote.Fix) {
        Task { await model.act(fix) }
    }

    var body: some View {
        let status = worker.status
        let summary = WorkerSummary.inSettings(status, server: worker.serverName, running: worker.running,
            lastReached: worker.lastReached, setUp: worker.chosen != nil, program: worker.programFault)
        Form {
            Section {
                if let fault = SetupFault.afterJoining(status, program: worker.programFault) {
                    // Setup's own card for it, with its mark, and its fix
                    // as the default button.
                    FaultCard(fault: fault, server: worker.serverName, code: nil, primary: true) { fix in
                        switch fix {
                        case .askAgain: Task { await worker.askAgain() }
                        case .chooseAnother: model.changeServer()
                        case .enterAddress: model.enterAddress()
                        case .newMachine: Task { await worker.joinAsNewMachine() }
                        default: break
                        }
                    }
                } else {
                    HStack(spacing: 12) {
                        Image(nsImage: NSApp.applicationIconImage)
                            .resizable()
                            .frame(width: 40, height: 40)
                            .accessibilityHidden(true)
                        VStack(alignment: .leading, spacing: 2) {
                            Label { Text(summary.title).fontWeight(.semibold) } icon: { StatusDot(mark: summary.mark) }
                            Text(summary.detail).font(.callout).foregroundStyle(.secondary)
                        }
                        Spacer()
                        Button("Open Server…") { if let url = status?.serverURL { NSWorkspace.shared.open(url) } }
                            .disabled(status?.serverURL == nil)
                    }
                }
                if let failed = worker.actionFailed {
                    Text(failed).font(.callout).foregroundStyle(.red)
                }
            }

            Section("Converting") {
                Toggle(isOn: Binding(get: { !(status?.paused ?? false) }, set: { worker.setPaused(!$0) })) {
                    Text("Take new plays")
                    Text("Turn off to pause. Plays already here finish first.")
                }
                .disabled(status == nil)
                let choices = WorkerSettingsChange.playsChoices(measured: status?.measuredPlays ?? 0, current: status?.maxPlays ?? 0)
                Picker(selection: Binding(get: { status?.maxPlays ?? 0 }, set: { worker.setMaxPlays($0) })) {
                    ForEach(choices, id: \.self) { choice in
                        Text(choice.label).tag(choice.plays)
                        if choice.plays == 0, choices.count > 1 { Divider() }
                    }
                } label: {
                    Text("Plays at once")
                    Text("Automatic is what this Mac measured.")
                }
                .disabled(status == nil)
                LabeledContent {
                    Button("Change…") { model.changeServer() }
                } label: {
                    Text("Server")
                    Text(serverLine)
                }
            }

            Section("This Mac") {
                TextField(text: $name) {
                    Text("Name")
                    Text("How \(worker.serverName) lists it.")
                }
                .focused($naming)
                .onSubmit { name = worker.rename(name) }
                .onChange(of: naming) { _, now in if !now { name = worker.rename(name) } }
                .disabled(status == nil)
                Toggle(isOn: Bindable(worker).keepAwake) {
                    Text("Keep awake while plugged in")
                    Text("The display still sleeps.")
                }
                Picker(selection: Binding(get: { model.starts }, set: { new in Task { await model.setStarts(new) } })) {
                    ForEach(WorkerStart.allCases, id: \.self) { start in
                        Text(start.title(person: person)).tag(start)
                            .disabled(start == .beforeLogin && !model.canRunBeforeLogin)
                    }
                } label: {
                    Text("Starts")
                    Text(model.startsCaption)
                }
                if model.serviceNeedsApproval {
                    LabeledContent {
                        Button("Open Login Items…") { model.openLoginItems() }
                    } label: {
                        Text("Waiting to be allowed")
                        Text("Allow WatchMyMedia in System Settings › General › Login Items. Until then it converts while \(person) is logged in.")
                    }
                }
                if worker.runsAsService, let note = AppModel.processorNote(status, server: worker.serverName) {
                    LabeledContent {
                        Button("Test Again") { Task { await worker.retest() } }
                    } label: {
                        Text(note.title)
                        Text(note.detail)
                    }
                }
                if let note = model.beforeLoginNote ?? model.serviceNote {
                    LabeledContent {
                        // Return is the card's at the top, while there is one.
                        FixButtons(fixes: note.fixes.map { fix in (fix.label, { startsFix(fix) }) },
                                   primary: SetupFault.afterJoining(status, program: worker.programFault) == nil)
                    } label: {
                        Text(note.title)
                        Text(note.detail)
                    }
                }
                if let failed = model.startsFailed {
                    Text(failed).font(.callout).foregroundStyle(.red)
                }
                Toggle(isOn: Binding(get: { worker.updatesAutomatically }, set: { model.setUpdatesAutomatically($0) })) {
                    Text("Update automatically")
                    Text(status?.server?.version.map { "Keeps it on \(worker.serverName)'s version, \($0) now." }
                         ?? "Keeps it on \(worker.serverName)'s version.")
                }
                .disabled(status == nil)
            }

            HStack {
                Button("Show Logs") { NSWorkspace.shared.activateFileViewerSelecting([worker.logURL]) }.fixedSize()
                Spacer()
                Button("Use as a Server…") { model.useAsServer() }.fixedSize()
                    .disabled(worker.programFault != nil)
                if worker.chosen != nil {
                    // Its name already shortened; past that, the middle goes.
                    // VoiceOver reads it whole.
                    Button(role: .destructive) { model.leaveServer() } label: {
                        Text("Leave \(TitleCase.short(worker.serverName))…").lineLimit(1).truncationMode(.middle)
                    }
                    .help("Leave \(worker.serverName)")
                    .accessibilityLabel("Leave \(TitleCase.of(worker.serverName))…")
                }
            }
        }
        .formStyle(.grouped)
        .frame(width: 520)
        .fixedSize()
        .onAppear { name = worker.name }
        .onChange(of: worker.status?.name) { _, new in if !naming, let new { name = new } }
    }

    private var serverLine: String {
        let address = worker.status?.server?.address ?? worker.chosen?.address
        let host = address.flatMap(WorkerStatus.url(for:))?.host
        return [worker.serverName, host].compactMap { $0 }.joined(separator: " · ")
    }
}

private struct StatusDot: View {
    let mark: WorkerSummary.Mark

    var body: some View {
        Circle()
            .fill(Color(nsColor: mark.color))
            .frame(width: 8, height: 8)
            .accessibilityHidden(true)
    }
}

/// A row's fixes: the first is the default button, as on setup's card,
/// unless another holds Return.
private struct FixButtons: View {
    let fixes: [(label: String, act: () -> Void)]
    var primary = true

    var body: some View {
        HStack {
            ForEach(fixes.indices, id: \.self) { index in
                Button(fixes[index].label, action: fixes[index].act)
                    .keyboardShortcut(primary && index == 0 ? .defaultAction : nil)
            }
        }
    }
}
