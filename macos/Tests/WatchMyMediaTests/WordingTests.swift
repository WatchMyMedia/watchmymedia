import XCTest

/// Words the app's views use, read from their source, where a view gives
/// no other way to check them.
final class WordingTests: XCTestCase {
    private var sources: URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/WatchMyMedia")
    }

    private func source(_ name: String) throws -> String {
        try String(contentsOf: sources.appendingPathComponent(name), encoding: .utf8)
    }

    /// One term for opening at login: "Open at Login" in a menu, as menus
    /// are worded, and "Open at login" in Settings; never "Launch".
    func testOpenAtLoginIsOneTerm() throws {
        for name in try FileManager.default.contentsOfDirectory(atPath: sources.path) where name.hasSuffix(".swift") {
            XCTAssertFalse(try source(name).localizedCaseInsensitiveContains("Launch at Login"), name)
        }
        XCTAssertTrue(try source("MenuContent.swift").contains(#"Toggle("Open at Login""#))
        XCTAssertTrue(try source("SettingsWindow.swift").contains(#"Toggle("Open at login""#))
    }
}
