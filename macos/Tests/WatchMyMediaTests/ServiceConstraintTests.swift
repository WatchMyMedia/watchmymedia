import XCTest
@testable import WatchMyMedia

/// launchd runs the service's helper as root only if its signature meets
/// the plist's SpawnConstraint. build-app.sh holds the bundle's copy to the
/// helper it signed (service-constraint.sh): a release's names the team and
/// the identifier, an ad hoc build's the identifier alone, and anything else
/// stops the build. The worker's updater refuses a release whose plist
/// doesn't name exactly the two its tests hold it to.
@MainActor
final class ServiceConstraintTests: XCTestCase {
    /// The team every release is signed by (Developer ID Application:
    /// Eldwick Software LLC) and the identifier build-app.sh signs the
    /// helper with, as the updater requires them: one file, which the
    /// updater's tests read too.
    private var releaseTeam = ""
    private var helperIdentifier = ""

    private static let macos = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
    private var folder: URL!

    override func setUpWithError() throws {
        let wanted = try Self.wanted()
        releaseTeam = try XCTUnwrap(wanted["team-identifier"])
        helperIdentifier = try XCTUnwrap(wanted["signing-identifier"])
        folder = FileManager.default.temporaryDirectory.appendingPathComponent("service-constraint-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
    }

    /// The constraint the updater requires of a release's plist.
    private static func wanted() throws -> [String: String] {
        try JSONDecoder().decode([String: String].self, from: serverTestdata("service-constraint.json", of: "workers/macupdate"))
    }

    override func tearDownWithError() throws {
        try? FileManager.default.removeItem(at: folder)
    }

    /// The plist in the repository is a release's: exactly what the
    /// updater requires.
    func testTheServiceRunsOnlyTheReleasesHelper() throws {
        let plist = try Self.plist(Self.macos.appendingPathComponent("LaunchDaemons/\(SystemBackgroundItems.servicePlist)"))
        XCTAssertEqual(plist["SpawnConstraint"] as? [String: String], try Self.wanted())
        XCTAssertEqual(plist["BundleProgram"] as? String, "Contents/Helpers/watchmymedia")
        // The updater requires the app's identifier and .watchmymedia, which
        // is what build-app.sh signs the helper as; the helper is checked
        // against the plist before the app is sealed.
        let app = try XCTUnwrap(try Self.plist(Self.macos.appendingPathComponent("Info.plist"))["CFBundleIdentifier"] as? String)
        XCTAssertEqual(app + ".watchmymedia", helperIdentifier)
        let build = try String(contentsOf: Self.macos.appendingPathComponent("build-app.sh"), encoding: .utf8)
        XCTAssertTrue(build.contains(#"for tool in ffmpeg ffprobe watchmymedia; do"#))
        XCTAssertTrue(build.contains("sign --identifier \"\(app).$tool\""))
        let check = try XCTUnwrap(build.range(of: #""$root/macos/service-constraint.sh" "$app/Contents/Library/LaunchDaemons/media.watchmy.WatchMyMedia.worker.plist""#))
        let seal = try XCTUnwrap(build.range(of: "\nsign \"$app\"\n"))
        XCTAssertLessThan(check.lowerBound, seal.lowerBound, "checked before the bundle is sealed")
    }

    /// A release's helper, signed by the team: the bundle's plist is the
    /// repository's, byte for byte.
    func testAReleaseBuildKeepsTheTeamAndIdentifier() throws {
        let plist = try copyOfThePlist()
        let before = try Data(contentsOf: plist)
        let helper = try fakeSigned(team: releaseTeam, identifier: helperIdentifier)
        let result = try run(plist: plist, helper: helper)
        XCTAssertEqual(result.status, 0, result.error)
        XCTAssertEqual(try Data(contentsOf: plist), before)
    }

    /// An ad hoc build's: the team goes, as an ad hoc signature has none,
    /// and nothing else changes.
    func testAnAdHocBuildDiffersOnlyByTheTeam() throws {
        let plist = try copyOfThePlist()
        let before = try Self.plist(plist)
        let helper = try adHocSigned(identifier: helperIdentifier)
        let result = try run(plist: plist, helper: helper)
        XCTAssertEqual(result.status, 0, result.error)
        var after = try Self.plist(plist)
        XCTAssertEqual(after["SpawnConstraint"] as? [String: String], ["signing-identifier": helperIdentifier])
        after["SpawnConstraint"] = before["SpawnConstraint"]
        XCTAssertEqual(after as NSDictionary, before as NSDictionary, "only the team differs")
    }

    /// A helper the plist doesn't name stops the build: another team's,
    /// another identifier's, or one not signed at all.
    func testAnyOtherHelperStopsTheBuild() throws {
        let cases: [(String, URL, String)] = [
            ("another team", try fakeSigned(team: "ABCDE12345", identifier: helperIdentifier), "team ABCDE12345"),
            ("another identifier", try adHocSigned(identifier: "media.watchmy.WatchMyMedia.ffmpeg"), "signed as media.watchmy.WatchMyMedia.ffmpeg"),
            ("unsigned", try unsigned(), "isn't signed"),
        ]
        for (name, helper, says) in cases {
            let plist = try copyOfThePlist()
            let before = try Data(contentsOf: plist)
            let result = try run(plist: plist, helper: helper)
            XCTAssertNotEqual(result.status, 0, name)
            XCTAssertTrue(result.error.contains(says), "\(name): \(result.error)")
            XCTAssertEqual(try Data(contentsOf: plist), before, "\(name): the plist is left as it was")
        }
    }

    // MARK: Helpers

    private static func plist(_ url: URL) throws -> [String: Any] {
        try XCTUnwrap(try PropertyListSerialization.propertyList(from: Data(contentsOf: url), format: nil) as? [String: Any])
    }

    private func copyOfThePlist() throws -> URL {
        let copy = folder.appendingPathComponent("\(UUID().uuidString).plist")
        try FileManager.default.copyItem(at: Self.macos.appendingPathComponent("LaunchDaemons/\(SystemBackgroundItems.servicePlist)"), to: copy)
        return copy
    }

    /// A copy of a system program, signed ad hoc as build-app.sh signs
    /// without a Developer ID.
    private func adHocSigned(identifier: String) throws -> URL {
        let helper = folder.appendingPathComponent("\(UUID().uuidString)/watchmymedia")
        try FileManager.default.createDirectory(at: helper.deletingLastPathComponent(), withIntermediateDirectories: true)
        try FileManager.default.copyItem(at: URL(fileURLWithPath: "/usr/bin/true"), to: helper)
        let sign = try Self.shell("/usr/bin/codesign", ["--force", "--sign", "-", "--identifier", identifier, helper.path])
        XCTAssertEqual(sign.status, 0, sign.error)
        return helper
    }

    private func unsigned() throws -> URL {
        let helper = folder.appendingPathComponent("\(UUID().uuidString)-watchmymedia")
        try Data("#!/bin/sh\nexit 0\n".utf8).write(to: helper)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: helper.path)
        return helper
    }

    /// A team's signature can't be made here: a stand-in codesign, first on
    /// the script's PATH, describes the helper as one the team signed.
    private func fakeSigned(team: String, identifier: String) throws -> URL {
        let helper = try unsigned()
        let bin = helper.deletingLastPathComponent().appendingPathComponent("bin-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: bin, withIntermediateDirectories: true)
        let codesign = bin.appendingPathComponent("codesign")
        try Data("""
            #!/bin/sh
            [ "$1" = -dv ] && [ "$2" = '\(helper.path)' ] || exit 2
            printf 'Executable=%s\\nIdentifier=\(identifier)\\nFormat=Mach-O universal (x86_64 arm64)\\nTeamIdentifier=\(team)\\n' "$2" >&2

            """.utf8).write(to: codesign)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: codesign.path)
        fakeBins[helper] = bin
        return helper
    }
    private var fakeBins: [URL: URL] = [:]

    private func run(plist: URL, helper: URL) throws -> (status: Int32, error: String) {
        var path = "/usr/bin:/bin:/usr/sbin:/sbin"
        if let bin = fakeBins[helper] { path = bin.path + ":" + path }
        return try Self.shell("/bin/sh", [Self.macos.appendingPathComponent("service-constraint.sh").path, plist.path, helper.path],
                              environment: ["PATH": path])
    }

    private static func shell(_ program: String, _ arguments: [String], environment: [String: String]? = nil) throws -> (status: Int32, error: String) {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: program)
        process.arguments = arguments
        if let environment { process.environment = environment }
        let error = Pipe()
        process.standardError = error
        process.standardOutput = FileHandle.nullDevice
        try process.run()
        let data = error.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        return (process.terminationStatus, String(decoding: data, as: UTF8.self))
    }
}
