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

    var body: some View {
        let status = worker.status
        let summary = WorkerSummary.inSettings(status, server: worker.serverName, running: worker.running,
            update: model.updateProgress, lastReached: worker.lastReached, setUp: worker.chosen != nil)
        Form {
            Section {
                HStack(spacing: 12) {
                    Image(nsImage: NSApp.applicationIconImage)
                        .resizable()
                        .frame(width: 40, height: 40)
                    if let fault = SetupFault.afterJoining(status) {
                        // What it is, and its fix as buttons.
                        FaultRow(words: FaultCard.words(fault, server: worker.serverName, code: nil)) { fix in
                            switch fix {
                            case .askAgain: Task { await worker.askAgain() }
                            case .chooseAnother: model.changeServer()
                            case .newMachine: Task { await worker.joinAsNewMachine() }
                            default: break
                            }
                        }
                    } else {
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
                Picker(selection: Binding(get: { status?.maxPlays ?? 0 }, set: { worker.setMaxPlays($0) })) {
                    Text(status.map { $0.measuredPlays > 0 ? "Automatic (\($0.measuredPlays))" : "Automatic" } ?? "Automatic").tag(0)
                    Divider()
                    ForEach(1...max(status?.measuredPlays ?? 0, 8, status?.maxPlays ?? 0), id: \.self) { n in
                        Text("\(n)").tag(n)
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
                .onSubmit { worker.rename(name) }
                .onChange(of: naming) { _, now in if !now { worker.rename(name) } }
                .disabled(status == nil)
                Toggle(isOn: Bindable(worker).keepAwake) {
                    Text("Keep awake while plugged in")
                    Text("The display still sleeps.")
                }
                Picker(selection: Binding(get: { model.starts }, set: { new in Task { await model.setStarts(new) } })) {
                    ForEach(WorkerStart.allCases, id: \.self) { start in
                        Text(start.title(person: person)).tag(start)
                    }
                } label: {
                    Text("Starts")
                    Text("Before anyone logs in keeps it converting after a restart, with nobody logged in.")
                }
                if model.serviceNeedsApproval {
                    LabeledContent {
                        Button("Open Login Items…") { model.openLoginItems() }
                    } label: {
                        Text("Waiting to be allowed")
                        Text("Allow WatchMyMedia in System Settings › General › Login Items. Until then it converts while \(person) is logged in.")
                    }
                }
                if worker.runsAsService, let status, WorkerController.onProcessor(status) {
                    LabeledContent {
                        Button("Test Again") { Task { await worker.retest() } }
                    } label: {
                        Text("This Mac couldn't use its video encoder before anyone logged in")
                        Text(processorLine(status.measuredPlays))
                    }
                }
                if let note = model.serviceNote {
                    LabeledContent {
                        EmptyView()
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
            }

            HStack {
                Button("Show Logs") { NSWorkspace.shared.activateFileViewerSelecting([worker.logURL]) }
                Spacer()
                Button("Use as a Server…") { model.useAsServer() }
                if worker.chosen != nil {
                    Button("Leave \(worker.serverName)…", role: .destructive) { model.leaveServer() }
                }
            }
        }
        .formStyle(.grouped)
        .frame(width: 520)
        .fixedSize()
        .onAppear { name = worker.name }
        .onChange(of: worker.status?.name) { _, new in if !naming, let new { name = new } }
    }

    private func processorLine(_ plays: Int) -> String {
        let count = plays > 0 ? ", up to \(plays == 1 ? "1 play" : "\(plays) plays") at once" : ""
        return "So it converts with its processor\(count), and tests again when someone logs in."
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
            .fill(color)
            .frame(width: 8, height: 8)
    }

    private var color: Color {
        switch mark {
        case .ok: return .green
        case .idle: return .secondary
        case .busy: return .yellow
        case .problem: return .red
        }
    }
}

/// A fault after joining, at the top of Settings: what it is, and its fix
/// as buttons.
private struct FaultRow: View {
    let words: FaultCard.Words
    let act: (FaultCard.Fix) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(words.title).fontWeight(.semibold)
            Text(words.text)
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                ForEach(words.fixes, id: \.label) { fix in
                    Button(fix.label) { act(fix.fix) }
                }
            }
        }
    }
}
