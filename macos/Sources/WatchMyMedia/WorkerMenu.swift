import SwiftUI

/// What a worker is doing, in two lines, as its menu and Settings say it.
struct WorkerSummary: Equatable {
    enum Mark: Equatable { case ok, idle, busy, problem }

    var mark: Mark
    var title: String
    var detail: String
    /// The menu's second item: Pause or Resume Converting, or Try Now.
    var action: Action?

    enum Action: Equatable {
        case pause, resume, tryNow
        /// Shown, but not now: while it updates.
        case pauseUnavailable
    }

    static func of(_ status: WorkerStatus?, server: String, running: Bool, installing: String?,
                   lastReached: Date?, setUp: Bool) -> WorkerSummary {
        if let installing {
            return WorkerSummary(mark: .busy, title: "Updating to \(installing)", detail: "Back in about a minute", action: .pauseUnavailable)
        }
        guard setUp else {
            return WorkerSummary(mark: .idle, title: "Not set up yet", detail: "Choose a server to help", action: nil)
        }
        guard let status, running else {
            return WorkerSummary(mark: .idle, title: "Starting", detail: "For \(server)", action: nil)
        }
        let limit = status.limit > 0 ? " · up to \(status.limit) at once" : ""
        switch status.error {
        case .noGPU:
            return WorkerSummary(mark: .busy, title: "Waiting for an admin to allow its processor", detail: "On \(server)'s page", action: nil)
        case .serverChanged:
            return WorkerSummary(mark: .problem, title: "\(server) doesn't know this Mac any more", detail: "Set it up again to help", action: nil)
        case .duplicate:
            return WorkerSummary(mark: .problem, title: "Another machine is using this Mac's key", detail: "Remove it on \(server)'s page", action: nil)
        case .proxied:
            return WorkerSummary(mark: .problem, title: "\(server) answered through a proxy", detail: "Choose its own address in Settings", action: nil)
        default:
            break
        }
        switch status.state {
        case .joined:
            let title = status.plays == 0 ? "Ready to convert"
                : status.plays == 1 ? "Converting 1 play" : "Converting \(status.plays) plays"
            return WorkerSummary(mark: .ok, title: title, detail: "For \(server)\(limit)", action: .pause)
        case .paused:
            let finishing = status.plays > 0 ? " · finishing \(status.plays == 1 ? "1 play" : "\(status.plays) plays")" : ""
            return WorkerSummary(mark: .idle, title: "Paused", detail: "\(server) sends it no new plays\(finishing)", action: .resume)
        case .testing:
            return WorkerSummary(mark: .busy, title: "Testing its video engine", detail: "About a minute", action: nil)
        case .needsUpdate:
            if let update = status.update?.version, !Versions.serverIsBehind(update) {
                return WorkerSummary(mark: .busy, title: "Updating to \(update)", detail: "Back in about a minute", action: .pauseUnavailable)
            }
            let version = status.server?.version ?? "an older release"
            return WorkerSummary(mark: .problem, title: "\(server) needs an update",
                detail: "It's on \(version), this Mac on \(Versions.app)", action: nil)
        case .unreachable:
            let when = lastReached.map { " · last reached \($0.formatted(date: .omitted, time: .shortened))" } ?? ""
            return WorkerSummary(mark: .problem, title: "Can't reach \(server)", detail: "Trying again\(when)", action: .tryNow)
        case .removed:
            return WorkerSummary(mark: .problem, title: "\(server) removed this Mac", detail: "Set it up again to help", action: nil)
        case .waiting:
            let code = status.code.map { "Code \($0)" } ?? "Waiting"
            return WorkerSummary(mark: .busy, title: "Waiting for an admin to approve it", detail: code, action: nil)
        case .turnedAway:
            return WorkerSummary(mark: .problem, title: "\(server) turned this Mac away", detail: "Ask again in Settings", action: nil)
        case .finding, .asking, .stopping, .unknown:
            return WorkerSummary(mark: .busy, title: "Asking \(server)", detail: "Just a moment", action: nil)
        }
    }
}

/// A worker's menu: five items. What it does, Pause or Resume, the
/// server, Settings and Quit. Everything else lives in Settings.
struct WorkerMenu: View {
    let model: AppModel
    @Environment(\.openSettings) private var openSettings

    var body: some View {
        let worker = model.worker
        let summary = WorkerSummary.of(worker.status, server: worker.serverName, running: worker.running,
            installing: model.updater?.installing, lastReached: worker.lastReached, setUp: worker.chosen != nil)
        if worker.chosen == nil || worker.status?.state == .removed {
            Button("Set Up This Mac…") { model.changeServer() }
        } else {
            Text(summary.title)
        }
        Text(summary.detail)
        Divider()
        switch summary.action {
        case .pause:
            Button("Pause Converting") { worker.setPaused(true) }
        case .resume:
            Button("Resume Converting") { worker.setPaused(false) }
        case .tryNow:
            Button("Try Now") { worker.restart() }
        case .pauseUnavailable:
            Button("Pause Converting") {}.disabled(true)
        case nil:
            EmptyView()
        }
        Button("Open \(worker.serverName)…") { open(worker.status?.serverURL ?? worker.chosen?.address.flatMap(WorkerStatus.url(for:))) }
            .disabled(worker.status?.serverURL == nil && worker.chosen?.address == nil || summary.action == .tryNow)
        Divider()
        Button("Settings…") {
            NSApp.activate()
            openSettings()
        }
        .keyboardShortcut(",")
        Button("Quit WatchMyMedia") { NSApp.terminate(nil) }
            .keyboardShortcut("q")
    }

    private func open(_ url: URL?) {
        if let url { NSWorkspace.shared.open(url) }
    }
}
