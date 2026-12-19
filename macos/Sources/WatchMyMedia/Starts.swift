import CryptoKit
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

    /// What it does, after "so it still": "starts when Robin logs in".
    func still(person: String) -> String {
        switch self {
        case .whenOpened: return "starts when you open WatchMyMedia"
        case .atLogin: return "starts when \(person) logs in"
        case .beforeLogin: return "starts before anyone logs in"
        }
    }

    /// Before anyone logs in runs the helper in the app's bundle as root, so
    /// it is offered only to an app in /Applications, which only an
    /// administrator can change: not one on its disk image, in Downloads,
    /// or opened where macOS translocated it.
    static func runsFromApplications(_ bundle: URL) -> Bool {
        bundle.resolvingSymlinksInPath().deletingLastPathComponent().path == "/Applications"
    }

    /// The first name of whoever is logged in, as the Starts menu names them.
    static var person: String {
        let name = givenName(NSFullUserName())
        return name.isEmpty ? NSUserName() : name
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
    /// The app's bundle, where the service's program lives.
    var bundle: URL { get }
    /// The service's launchd definition in the bundle, which an update can
    /// change; launchd keeps the one registered until it is registered
    /// again.
    var serviceDefinition: Data? { get }
}

extension BackgroundItems {
    /// A digest of the service's definition, kept by whoever registered it.
    var serviceDigest: String? {
        serviceDefinition.map { SHA256.hash(data: $0).map { String(format: "%02x", $0) }.joined() }
    }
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

    var bundle: URL { Bundle.main.bundleURL }

    var serviceDefinition: Data? {
        try? Data(contentsOf: bundle.appendingPathComponent("Contents/Library/LaunchDaemons/\(Self.servicePlist)"))
    }
}

/// Where the system service keeps the worker, all named here. launchd runs
/// it as root: the root folder stays root's (0755), `owner` (root's, 0644)
/// holds the uid of the user who claimed it, and `data/` (0700, that
/// user's) is the program's own folder, with its key, the server's pinned
/// key, the machine's ID, control.json and its log. Until someone claims
/// it, the service only listens on `claim.sock`.
struct ServicePaths: Equatable, Sendable {
    var root: URL

    static let system = ServicePaths(root: URL(fileURLWithPath: "/Library/Application Support/WatchMyMedia Worker", isDirectory: true))

    var data: URL { root.appendingPathComponent("data", isDirectory: true) }
    var owner: URL { root.appendingPathComponent("owner") }
    var socket: URL { root.appendingPathComponent("claim.sock") }
    /// The worker's log, which the worker writes and rotates, as the app
    /// does its own.
    var log: URL { data.appendingPathComponent("worker.log") }
    /// The service's own lines (claims, releases, restarts), which launchd
    /// writes: in /Library/Logs itself, as launchd makes no folder for it,
    /// and outside `data/`, where root opens nothing.
    static let daemonLog = URL(fileURLWithPath: "/Library/Logs/WatchMyMedia Worker.log")

    /// Who claimed the service; nil while nobody has.
    func ownerID() -> uid_t? {
        guard let text = try? String(contentsOf: owner, encoding: .utf8) else { return nil }
        return uid_t(text.trimmingCharacters(in: .whitespacesAndNewlines))
    }
}

/// What the app asks the service over `claim.sock`, a line each way.
enum ClaimRequest: String, Sendable {
    /// Run as the user asking. The service reads who asks from the socket
    /// and takes only an administrator of this Mac.
    case claim
    /// Stop converting and forget this user: only the owner may ask. It
    /// removes `owner` and `data/`, and waits to be claimed again.
    case release
}

enum ClaimAnswer: String, Sendable {
    case claimed, released
    /// The user asking isn't an administrator of this Mac.
    case notAdmin = "not_admin"
    /// Another user claimed it first.
    case taken
    /// Release, from someone other than the owner.
    case notOwner = "not_owner"
    case unknown
}

/// Talks to the service's `claim.sock`; a fake stands in for it in the tests.
protocol ServiceClaims: Sendable {
    func send(_ request: ClaimRequest) async throws -> ClaimAnswer
}

struct SocketClaims: ServiceClaims {
    var socket: URL
    /// How long the service may take to start after it's allowed.
    var startWait: Duration = .seconds(30)

    enum Failure: Error, Equatable {
        /// claim.sock never appeared: the service isn't running.
        case notRunning
        case socket(Int32)
    }

    func send(_ request: ClaimRequest) async throws -> ClaimAnswer {
        try await Self.waitForSocket(socket, upTo: startWait)
        let path = socket.path
        let line = request.rawValue
        return try await Task.detached { try Self.exchange(line, at: path) }.value
    }

    /// Waits for the service to listen, watching its folder rather than
    /// polling the socket.
    @MainActor
    private static func waitForSocket(_ socket: URL, upTo wait: Duration) async throws {
        let watch = FolderWatch(socket.deletingLastPathComponent())
        defer { watch.cancel() }
        let deadline = ContinuousClock.now + wait
        while !FileManager.default.fileExists(atPath: socket.path) {
            guard ContinuousClock.now < deadline else { throw Failure.notRunning }
            await watch.next(orAfter: .seconds(1))
        }
    }

    /// A socket for one exchange. A service that closes it early fails the
    /// write with EPIPE, never a SIGPIPE that would end the app.
    static func makeSocket() throws -> Int32 {
        let descriptor = Darwin.socket(AF_UNIX, SOCK_STREAM, 0)
        guard descriptor >= 0 else { throw Failure.socket(errno) }
        var on: Int32 = 1
        guard setsockopt(descriptor, SOL_SOCKET, SO_NOSIGPIPE, &on, socklen_t(MemoryLayout<Int32>.size)) == 0 else {
            let failure = errno
            close(descriptor)
            throw Failure.socket(failure)
        }
        return descriptor
    }

    /// Connects `descriptor` to the socket at `path`: 0, or -1 with errno.
    static func connect(_ descriptor: Int32, to path: String) throws -> Int32 {
        var address = sockaddr_un()
        address.sun_family = sa_family_t(AF_UNIX)
        let bytes = Array(path.utf8)
        guard bytes.count < MemoryLayout.size(ofValue: address.sun_path) else { throw Failure.socket(ENAMETOOLONG) }
        withUnsafeMutableBytes(of: &address.sun_path) { buffer in
            buffer.copyBytes(from: bytes)
        }
        return withUnsafePointer(to: &address) { pointer in
            pointer.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                Darwin.connect(descriptor, $0, socklen_t(MemoryLayout<sockaddr_un>.size))
            }
        }
    }

    /// One request and its answer, blocking: run off the main actor.
    static func exchange(_ line: String, at path: String) throws -> ClaimAnswer {
        let descriptor = try makeSocket()
        defer { close(descriptor) }
        // Release waits for the plays here to move to another machine.
        var timeout = timeval(tv_sec: 60, tv_usec: 0)
        setsockopt(descriptor, SOL_SOCKET, SO_RCVTIMEO, &timeout, socklen_t(MemoryLayout<timeval>.size))
        setsockopt(descriptor, SOL_SOCKET, SO_SNDTIMEO, &timeout, socklen_t(MemoryLayout<timeval>.size))
        let connected = try connect(descriptor, to: path)
        guard connected == 0 else { throw Failure.socket(errno) }
        let request = Array((line + "\n").utf8)
        guard write(descriptor, request, request.count) == request.count else { throw Failure.socket(errno) }
        var answer: [UInt8] = []
        var byte: UInt8 = 0
        while answer.count < 256 {
            let n = read(descriptor, &byte, 1)
            if n < 0 { throw Failure.socket(errno) }
            if n == 0 || byte == UInt8(ascii: "\n") { break }
            answer.append(byte)
        }
        let text = String(decoding: answer, as: UTF8.self).trimmingCharacters(in: .whitespaces)
        return ClaimAnswer(rawValue: text) ?? .unknown
    }
}

/// Whether a user is an administrator of this Mac, a member of the admin
/// group, as the service checks whoever claims it.
func isAdministrator(_ uid: uid_t = getuid()) -> Bool {
    guard let admin = getgrnam("admin")?.pointee.gr_gid, let entry = getpwuid(uid) else { return false }
    let name = entry.pointee.pw_name, primary = entry.pointee.pw_gid
    if primary == admin { return true }
    var count: Int32 = 64
    while true {
        var groups = [Int32](repeating: 0, count: Int(count))
        let wanted = count
        if getgrouplist(name, Int32(bitPattern: primary), &groups, &count) != -1 {
            return groups.prefix(Int(count)).contains(Int32(bitPattern: admin))
        }
        // Too few places: try again with room for every group.
        guard count > wanted || wanted < 4096 else { return false }
        count = max(count, wanted * 2)
    }
}

/// The first name in a full name, such as "Robin" in "Robin Park"; the
/// name itself when it has none.
func givenName(_ full: String) -> String {
    let given = PersonNameComponentsFormatter().personNameComponents(from: full)?.givenName
    return given.flatMap { $0.isEmpty ? nil : $0 } ?? full
}

/// A user's name for the words, such as "Sam Rivera"; nil for a user this
/// Mac doesn't know.
func userName(_ uid: uid_t) -> String? {
    guard let entry = getpwuid(uid) else { return nil }
    let full = String(cString: entry.pointee.pw_gecos)
    return full.isEmpty ? String(cString: entry.pointee.pw_name) : full
}
