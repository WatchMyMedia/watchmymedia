import Darwin
import Foundation
import XCTest
@testable import WatchMyMedia

/// macOS's own checks of a signature, on programs this test compiles and
/// signs for this Mac alone (ad hoc), as a development build is.
final class HelperCheckTests: XCTestCase {
    static let identifier = "media.watchmy.WatchMyMedia.watchmymedia"
    private var root: URL!
    private var started: [Process] = []

    override func setUpWithError() throws {
        root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws {
        for p in started where p.isRunning { kill(p.processIdentifier, SIGKILL) }
        try? FileManager.default.removeItem(at: root)
    }

    private func run(_ tool: String, _ arguments: [String]) throws {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: tool)
        p.arguments = arguments
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        try p.run()
        p.waitUntilExit()
        XCTAssertEqual(p.terminationStatus, 0, "\(tool) \(arguments)")
    }

    /// A program that waits until it's killed, signed as `identifier`, for
    /// this Mac's architecture or, `universal`, both.
    private func program(_ name: String, identifier: String = identifier, universal: Bool = false,
                         code: String = #"""
                             #include <stdio.h>
                             #include <unistd.h>
                             int main(int argc, char **argv) { if (argc > 9) puts("WMM-CHECK-MARK"); pause(); return 0; }
                             """#) throws -> URL {
        let source = root.appendingPathComponent("\(name).c")
        let out = root.appendingPathComponent(name)
        try Data(code.utf8).write(to: source)
        try run("/usr/bin/cc", (universal ? ["-arch", "arm64", "-arch", "x86_64"] : []) + ["-o", out.path, source.path])
        try run("/usr/bin/codesign", ["-f", "-s", "-", "-i", identifier, out.path])
        return out
    }

    private func launch(_ program: URL) throws -> pid_t {
        let p = Process()
        p.executableURL = program
        try p.run()
        started.append(p)
        return p.processIdentifier
    }

    private let adHoc = HelperCheck(identifier: identifier, team: nil)
    private let ourTeam = HelperCheck(identifier: identifier, team: "ABCDE12345")

    func testTheRequirement() {
        XCTAssertEqual(HelperCheck.requirement(identifier: Self.identifier, team: "ABCDE12345"),
                       #"anchor apple generic and identifier "media.watchmy.WatchMyMedia.watchmymedia" and certificate leaf[subject.OU] = "ABCDE12345""#)
        XCTAssertEqual(HelperCheck.requirement(identifier: Self.identifier, team: nil),
                       #"identifier "media.watchmy.WatchMyMedia.watchmymedia""#)
        // The app's own: its bundle identifier and its team; nothing
        // passes when it couldn't read its signature.
        XCTAssertEqual(HelperCheck.forApp(bundleIdentifier: "media.watchmy.WatchMyMedia", team: .some("ABCDE12345")).requirement,
                       ourTeam.requirement)
        XCTAssertEqual(HelperCheck.forApp(bundleIdentifier: "media.watchmy.WatchMyMedia", team: .some(nil)).requirement,
                       adHoc.requirement)
        XCTAssertNil(HelperCheck.forApp(bundleIdentifier: "media.watchmy.WatchMyMedia", team: nil).requirement)
        XCTAssertNil(HelperCheck.forApp(bundleIdentifier: nil, team: .some("ABCDE12345")).requirement)
    }

    /// The identifier the app requires is the one build-app.sh signs the
    /// worker program with: the app's bundle identifier and the tool's name.
    func testTheBuildSignsTheProgramAsTheAppRequires() throws {
        let macos = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let script = try String(contentsOf: macos.appendingPathComponent("build-app.sh"), encoding: .utf8)
        XCTAssertTrue(script.contains(#"sign --identifier "media.watchmy.WatchMyMedia.$tool""#))
        let plist = try XCTUnwrap(NSDictionary(contentsOf: macos.appendingPathComponent("Info.plist")))
        XCTAssertEqual(plist["CFBundleIdentifier"] as? String, "media.watchmy.WatchMyMedia")
    }

    func testAProgramSignedAsTheWorkerProgramPasses() throws {
        let good = try program("watchmymedia")
        XCTAssertTrue(adHoc.file(good))
        XCTAssertFalse(ourTeam.file(good), "signed for this Mac, not by the team")
        XCTAssertFalse(HelperCheck(requirement: nil).file(good))

        let pid = try launch(good)
        XCTAssertTrue(adHoc.process(pid))
        XCTAssertFalse(ourTeam.process(pid))
        XCTAssertFalse(HelperCheck(requirement: nil).process(pid))
    }

    func testAnotherProgramFails() throws {
        let other = try program("other", identifier: "media.watchmy.Other")
        XCTAssertFalse(adHoc.file(other))
        XCTAssertFalse(adHoc.process(try launch(other)))
        XCTAssertFalse(adHoc.process(getpid()), "the tests themselves")
        XCTAssertFalse(adHoc.file(root.appendingPathComponent("missing")))
    }

    /// A program changed after it was signed, or with its signature taken
    /// off, fails the check of its file.
    func testAChangedProgramFails() throws {
        let changed = try program("watchmymedia")
        var bytes = try Data(contentsOf: changed)
        let mark = Data("WMM-CHECK-MARK".utf8)
        let at = try XCTUnwrap(bytes.range(of: mark))
        bytes.replaceSubrange(at, with: Data("WMM-CHANGED-MK".utf8))
        try bytes.write(to: changed)
        XCTAssertFalse(adHoc.file(changed))

        let unsigned = try program("unsigned")
        try run("/usr/bin/codesign", ["--remove-signature", unsigned.path])
        XCTAssertFalse(adHoc.file(unsigned))

        // Strict: nothing after what was signed.
        let added = try program("added")
        let handle = try FileHandle(forWritingTo: added)
        try handle.seekToEnd()
        try handle.write(contentsOf: Data("more".utf8))
        try handle.close()
        XCTAssertFalse(adHoc.file(added))
    }

    /// A refused program that has left the process group it was started
    /// in is stopped too.
    @MainActor
    func testARefusedProgramThatLeftItsGroupIsStopped() async throws {
        let left = root.appendingPathComponent("left")
        let leaver = try program("leaver", code: #"""
            #include <stdio.h>
            #include <unistd.h>
            int main(int argc, char **argv) {
                if (setpgid(0, getpgid(getppid())) != 0) return 1;
                FILE *f = fopen(argv[1], "w"); if (f) fclose(f);
                pause(); return 0;
            }
            """#)
        let runner = ProcessRunner(executable: leaver, logURL: root.appendingPathComponent("logs/leaver.log"))
        var checked: pid_t = 0
        XCTAssertThrowsError(try runner.start(arguments: [left.path], environment: [:], trusted: { pid in
            checked = pid
            // Refused once it has left its group.
            let deadline = Date() + 10
            while !FileManager.default.fileExists(atPath: left.path), Date() < deadline { usleep(10_000) }
            XCTAssertNotEqual(getpgid(pid), pid, "it left")
            return false
        }, exited: { _ in })) { XCTAssertTrue($0 is ProcessRunner.Refused) }
        defer { kill(checked, SIGKILL) }
        await eventually(10, "stopped") { kill(checked, 0) != 0 }
    }

    /// Every architecture in the file is checked, not only the one this
    /// Mac would run: a change in the other fails too.
    func testEveryArchitectureIsChecked() throws {
        let both = try program("watchmymedia", universal: true)
        XCTAssertTrue(adHoc.file(both))
        var bytes = try Data(contentsOf: both)
        func word(_ at: Int) -> UInt32 { bytes[at..<at + 4].reduce(0) { $0 << 8 | UInt32($1) } }
        XCTAssertEqual(word(0), 0xcafe_babe, "a universal file")
        #if arch(arm64)
        let other: UInt32 = 0x0100_0007 // x86_64
        #else
        let other: UInt32 = 0x0100_000c // arm64
        #endif
        let slice = try XCTUnwrap((0..<Int(word(4))).map { 8 + $0 * 20 }.first { word($0) == other })
        let range = Int(word(slice + 8))..<Int(word(slice + 8) + word(slice + 12))
        let at = try XCTUnwrap(bytes.range(of: Data("WMM-CHECK-MARK".utf8), in: range))
        bytes.replaceSubrange(at, with: Data("WMM-CHANGED-MK".utf8))
        try bytes.write(to: both)
        XCTAssertFalse(adHoc.file(both))
    }
}
