import Darwin
import Foundation
import Security

/// Checks that a program the app is about to run, or has just started, is
/// WatchMyMedia's worker program.
protocol ProgramCheck {
    /// The file, before it runs.
    func file(_ program: URL) -> Bool
    /// The process it became, by its pid, before the app tells it anything.
    func process(_ pid: pid_t) -> Bool
}

/// macOS's own checks of a signature, against the worker program's
/// requirement: its identifier, signed by the team that signed this app.
///
/// Before the app runs the program, the file is checked strictly, every
/// page of every architecture. Once it runs, the process is checked by its
/// pid: a file changed between the two checks runs as code the kernel
/// knows is not what was signed, which the second check refuses. What a
/// process of this account can still do to a program that passed both, it
/// could already do as this account.
struct HelperCheck: ProgramCheck {
    /// The requirement as text; nil when the app couldn't read its own
    /// signature, and then nothing passes.
    let requirement: String?

    init(requirement: String?) {
        self.requirement = requirement
    }

    /// The worker program's identifier (as `build-app.sh` signs it) and
    /// the team: with a team, a Developer ID signature of that team; with
    /// none, as in a development build signed only for this Mac, the
    /// identifier alone.
    init(identifier: String, team: String?) {
        requirement = Self.requirement(identifier: identifier, team: team)
    }

    static func requirement(identifier: String, team: String?) -> String {
        guard let team else { return "identifier \"\(identifier)\"" }
        return "anchor apple generic and identifier \"\(identifier)\" and certificate leaf[subject.OU] = \"\(team)\""
    }

    /// This app's: its own bundle identifier and team.
    static let own = forApp(bundleIdentifier: Bundle.main.bundleIdentifier, team: ownTeam())

    /// For an app of `bundleIdentifier` signed by `team`: .some(nil) for a
    /// signature with no team, nil when it couldn't be read, and then
    /// nothing passes.
    static func forApp(bundleIdentifier: String?, team: String??) -> HelperCheck {
        guard let bundleIdentifier, let team else {
            NSLog("worker check: couldn't read this app's own signature; no worker program passes")
            return HelperCheck(requirement: nil)
        }
        if team == nil {
            NSLog("worker check: this app is signed for this Mac only; its worker program is checked by its identifier alone")
        }
        return HelperCheck(identifier: bundleIdentifier + ".watchmymedia", team: team)
    }

    /// The team that signed this app: .some(nil) for a signature with none,
    /// nil when the signature couldn't be read.
    private static func ownTeam() -> String?? {
        var me: SecCode?
        var code: SecStaticCode?
        var info: CFDictionary?
        guard SecCodeCopySelf([], &me) == errSecSuccess, let me,
              SecCodeCopyStaticCode(me, [], &code) == errSecSuccess, let code,
              SecCodeCopySigningInformation(code, SecCSFlags(rawValue: kSecCSSigningInformation), &info) == errSecSuccess,
              let info = info as? [String: Any] else { return nil }
        return .some(info[kSecCodeInfoTeamIdentifier as String] as? String)
    }

    private func compiled() -> SecRequirement? {
        var compiled: SecRequirement?
        guard let requirement, SecRequirementCreateWithString(requirement as CFString, [], &compiled) == errSecSuccess
        else { return nil }
        return compiled
    }

    func file(_ program: URL) -> Bool {
        var code: SecStaticCode?
        guard let compiled = compiled(),
              SecStaticCodeCreateWithPath(program as CFURL, [], &code) == errSecSuccess, let code else { return false }
        let flags = SecCSFlags(rawValue: kSecCSStrictValidate | kSecCSCheckAllArchitectures)
        return SecStaticCodeCheckValidity(code, flags, compiled) == errSecSuccess
    }

    func process(_ pid: pid_t) -> Bool {
        var code: SecCode?
        let attributes = [kSecGuestAttributePid: NSNumber(value: pid)] as CFDictionary
        guard let compiled = compiled(),
              SecCodeCopyGuestWithAttributes(nil, attributes, [], &code) == errSecSuccess, let code else { return false }
        return SecCodeCheckValidity(code, [], compiled) == errSecSuccess
    }
}

/// Where the installer keeps the app it replaced (`update/kept` in the
/// worker's folder), until the new one has run: the program that can put
/// it back.
enum KeptApp {
    static func program(in folder: URL) -> URL {
        folder.appendingPathComponent("update/kept/WatchMyMedia.app/Contents/Helpers/watchmymedia")
    }
}
