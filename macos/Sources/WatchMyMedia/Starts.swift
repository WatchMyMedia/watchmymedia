import Foundation
import ServiceManagement

/// When a worker starts, as Settings › Starts offers it, the same three
/// choices a Windows PC has.
enum WorkerStart: String, CaseIterable, Sendable {
    /// Only while WatchMyMedia is open.
    case whenOpened
    /// WatchMyMedia opens at login and runs it.
    case atLogin
    /// A system service runs it from startup, whether anyone logs in or
    /// not. WatchMyMedia still opens at login, to show it in the menu bar.
    case beforeLogin

    var opensAtLogin: Bool { self != .whenOpened }
    var runsAsService: Bool { self == .beforeLogin }

    /// What macOS has registered, read back as a choice. A service that
    /// waits for an administrator to allow it is still the choice made.
    static func from(app: SMAppService.Status, service: SMAppService.Status) -> WorkerStart {
        if service == .enabled || service == .requiresApproval { return .beforeLogin }
        return app == .enabled ? .atLogin : .whenOpened
    }

    /// "When I open WatchMyMedia", "When Robin logs in".
    func title(person: String) -> String {
        switch self {
        case .whenOpened: return "When I open WatchMyMedia"
        case .atLogin: return "When \(person) logs in"
        case .beforeLogin: return "Before anyone logs in"
        }
    }

    /// The first name of whoever is logged in, as the Starts menu names them.
    static var person: String {
        let full = NSFullUserName()
        let given = PersonNameComponentsFormatter().personNameComponents(from: full)?.givenName
        return [given, full, NSUserName()].compactMap { $0 }.first { !$0.isEmpty } ?? "you"
    }
}

/// The login item and the system service, as `SMAppService` keeps them;
/// a fake stands in for it in the tests.
@MainActor
protocol BackgroundItems: AnyObject {
    /// WatchMyMedia itself, opened at login.
    var app: SMAppService.Status { get }
    /// The worker, run by launchd from startup as the user who chose it.
    var service: SMAppService.Status { get }
    func setApp(_ on: Bool) throws
    /// macOS asks an administrator to allow it, once, in Login Items.
    func registerService() throws
    /// launchd stops it: its first signal drains it, as Quit does.
    func unregisterService() async throws
    func openLoginItems()
}

@MainActor
final class SystemBackgroundItems: BackgroundItems {
    /// In the bundle at Contents/Library/LaunchDaemons, where build-app.sh
    /// puts macos/LaunchDaemons.
    static let servicePlist = "media.watchmy.WatchMyMedia.worker.plist"

    private let daemon = SMAppService.daemon(plistName: servicePlist)

    var app: SMAppService.Status { SMAppService.mainApp.status }
    var service: SMAppService.Status { daemon.status }

    func setApp(_ on: Bool) throws {
        if on {
            try SMAppService.mainApp.register()
        } else {
            try SMAppService.mainApp.unregister()
        }
    }

    func registerService() throws { try daemon.register() }

    func unregisterService() async throws { try await daemon.unregister() }

    func openLoginItems() { SMAppService.openSystemSettingsLoginItems() }
}
