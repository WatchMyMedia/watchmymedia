import AppKit
import SwiftUI

/// What a worker is doing, in two lines, as its menu and Settings say it.
struct WorkerSummary: Equatable {
    enum Mark: Equatable {
        case ok, idle, busy, problem

        /// Green working, grey idle, yellow busy, red a problem: the
        /// menu's and Settings' dot.
        var color: NSColor {
            switch self {
            case .ok: return .systemGreen
            case .idle: return .tertiaryLabelColor
            case .busy: return .systemYellow
            case .problem: return .systemRed
            }
        }

        /// The dot as a menu item's image. The title beside it says the
        /// state, so VoiceOver skips it.
        var dot: NSImage {
            let color = self.color
            let image = NSImage(size: NSSize(width: 8, height: 8), flipped: false) { rect in
                color.setFill()
                NSBezierPath(ovalIn: rect).fill()
                return true
            }
            image.accessibilityDescription = nil
            return image
        }
    }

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

    static func of(_ status: WorkerStatus?, server: String, running: Bool,
                   lastReached: Date?, setUp: Bool, app: String = Versions.app, program: SetupFault? = nil) -> WorkerSummary {
        guard setUp else {
            return WorkerSummary(mark: .idle, title: "Not set up yet", detail: "Choose a server to help", action: nil)
        }
        // This app's program refused: it runs nothing, whatever it last said.
        if let program, let line = program.inMenu {
            return WorkerSummary(mark: line.mark, title: FaultCard.words(program, server: server, code: nil).title,
                                 detail: line.detail, action: nil)
        }
        guard let status, running else {
            return WorkerSummary(mark: .idle, title: "Starting", detail: "For \(server)", action: nil)
        }
        let limit = status.limit > 0 ? " · up to \(status.limit) at once" : ""
        // A fault, or an update, is worded as setup's page for it says it,
        // in one place.
        switch SetupContext(step: .joining, appVersion: app).page(for: status) {
        case .fault(let fault):
            if let line = fault.inMenu {
                return WorkerSummary(mark: line.mark, title: FaultCard.words(fault, server: server, code: nil).title,
                                     detail: line.detail, action: nil)
            }
        case .updating(let version, .getting):
            return WorkerSummary(mark: .busy, title: "Getting \(version)", detail: "\(server) runs \(version)", action: nil)
        case .updating(let version, .waitingForPlays):
            return WorkerSummary(mark: .busy, title: "Waiting for its plays to move",
                                 detail: "Then it installs \(version)", action: .pauseUnavailable)
        case .updating(let version, .installing):
            return WorkerSummary(mark: .busy, title: "Installing \(version)", detail: "Opens again by itself", action: .pauseUnavailable)
        default:
            break
        }
        if status.error == .noGPU {
            return WorkerSummary(mark: .busy, title: "Waiting for an admin to allow its processor", detail: "On \(server)'s page", action: nil)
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
        case .unreachable:
            let when = lastReached.map { " · last reached \($0.formatted(date: .omitted, time: .shortened))" } ?? ""
            return WorkerSummary(mark: .problem, title: "Can't reach \(server)", detail: "Trying again\(when)", action: .tryNow)
        case .waiting:
            let code = status.code.map { "Code \($0)" } ?? "Waiting"
            return WorkerSummary(mark: .busy, title: "Waiting for an admin to approve it", detail: code, action: nil)
        case .turnedAway:
            // Set Up This Mac… opens setup, where Ask Again is.
            return WorkerSummary(mark: .problem, title: "\(server) turned this Mac away", detail: "Set it up again to ask again", action: nil)
        // A removal is always a fault above, and another version an update.
        case .removed, .needsUpdate, .finding, .asking, .stopping, .unknown:
            return WorkerSummary(mark: .busy, title: "Asking \(server)", detail: "Just a moment", action: nil)
        }
    }
}

extension WorkerSummary {
    /// The same, as the top of Settings says it: what it converts for
    /// whom, then how many it's ready for.
    static func inSettings(_ status: WorkerStatus?, server: String, running: Bool,
                           lastReached: Date?, setUp: Bool, app: String = Versions.app, program: SetupFault? = nil) -> WorkerSummary {
        var summary = of(status, server: server, running: running, lastReached: lastReached, setUp: setUp, app: app, program: program)
        guard let status, summary.action == .pause || summary.action == .resume else { return summary }
        if status.state == .paused {
            summary.detail = "\(server) sends it no new plays until Take new plays is on again"
        } else {
            summary.title = status.plays == 0 ? "Ready to convert for \(server)"
                : status.plays == 1 ? "Converting 1 play for \(server)" : "Converting \(status.plays) plays for \(server)"
            summary.detail = status.limit > 0 ? "Ready for up to \(status.limit) at once" : "Ready for more"
        }
        return summary
    }
}

/// A worker's menu: five items. What it does, Pause or Resume, the
/// server, Settings and Quit. Everything else lives in Settings.
struct WorkerMenu: View {
    let model: AppModel
    @Environment(\.openSettings) private var openSettings

    var body: some View {
        let worker = model.worker
        let summary = model.workerSummary
        if worker.chosen == nil || worker.status?.state == .turnedAway {
            Button("Set Up This Mac…") { model.changeServer() }
        } else {
            // The state's dot: green working, grey idle, yellow waiting, red a problem.
            StatusRow(title: summary.title, dot: summary.mark.dot)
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
        Button("Open \(TitleCase.of(worker.serverName))…") { open(worker.status?.serverURL ?? worker.chosen?.address.flatMap(WorkerStatus.url(for:))) }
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
