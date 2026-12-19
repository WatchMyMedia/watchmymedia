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

    static func of(_ status: WorkerStatus?, server: String, running: Bool, update: UpdateProgress?,
                   lastReached: Date?, setUp: Bool) -> WorkerSummary {
        // Updating only while Sparkle installs it.
        if case .installing(let installing) = update {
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
        // The fix is a button in Settings.
        case .serverChanged:
            return WorkerSummary(mark: .problem, title: "\(server) doesn't know this Mac any more", detail: "Ask again in Settings", action: nil)
        case .duplicate:
            return WorkerSummary(mark: .problem, title: "This Mac's approval is in use on another machine", detail: "Join as a new machine in Settings", action: nil)
        case .proxied:
            return WorkerSummary(mark: .problem, title: "\(server) is reached through a proxy", detail: "Choose its own address in Settings", action: nil)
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
            // The program names a release only when the server runs a newer one.
            if let newer = status.update?.version {
                let title = "\(server) is on \(newer)"
                switch update ?? .held(newer, .unavailable) {
                case .installing, .looking:
                    return WorkerSummary(mark: .busy, title: "Getting \(newer)", detail: "\(server) moved to a new release", action: nil)
                case .held(_, .notOut):
                    return WorkerSummary(mark: .busy, title: title, detail: "\(newer) isn't out for Mac yet · looking again", action: nil)
                case .held(_, .failed):
                    return WorkerSummary(mark: .problem, title: title, detail: "Couldn't get \(newer) · trying again", action: nil)
                case .held(_, .turnedOff):
                    return WorkerSummary(mark: .problem, title: title, detail: "Update automatically is off", action: nil)
                case .held(_, .unavailable):
                    return WorkerSummary(mark: .problem, title: title, detail: "This Mac can't get \(newer) by itself", action: nil)
                }
            }
            let version = status.server?.version ?? "an older release"
            return WorkerSummary(mark: .problem, title: "\(server) needs an update",
                detail: "It's on \(version), this Mac on \(Versions.app)", action: nil)
        case .unreachable:
            let when = lastReached.map { " · last reached \($0.formatted(date: .omitted, time: .shortened))" } ?? ""
            return WorkerSummary(mark: .problem, title: "Can't reach \(server)", detail: "Trying again\(when)", action: .tryNow)
        case .removed where status.error == nil:
            return WorkerSummary(mark: .problem, title: "\(server) removed this Mac", detail: "Ask again in Settings", action: nil)
        case .removed:
            return WorkerSummary(mark: .problem, title: "\(server) no longer lets this Mac in", detail: "Ask again in Settings", action: nil)
        case .waiting:
            let code = status.code.map { "Code \($0)" } ?? "Waiting"
            return WorkerSummary(mark: .busy, title: "Waiting for an admin to approve it", detail: code, action: nil)
        case .turnedAway:
            // Set Up This Mac… opens setup, where Ask Again is.
            return WorkerSummary(mark: .problem, title: "\(server) turned this Mac away", detail: "Set it up again to ask again", action: nil)
        case .finding where !status.twins.isEmpty:
            return WorkerSummary(mark: .problem, title: "Two machines answer as \(server)", detail: "Choose yours in Settings", action: nil)
        case .finding, .asking, .stopping, .unknown:
            return WorkerSummary(mark: .busy, title: "Asking \(server)", detail: "Just a moment", action: nil)
        }
    }
}

extension WorkerSummary {
    /// The same, as the top of Settings says it: what it converts for
    /// whom, then how many it's ready for.
    static func inSettings(_ status: WorkerStatus?, server: String, running: Bool, update: UpdateProgress?,
                           lastReached: Date?, setUp: Bool) -> WorkerSummary {
        var summary = of(status, server: server, running: running, update: update, lastReached: lastReached, setUp: setUp)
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
            // The state's dot, as the menu boards draw it.
            Label { Text(summary.title) } icon: { Image(nsImage: summary.mark.dot) }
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
