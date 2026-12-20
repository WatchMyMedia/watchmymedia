import AppKit
import SwiftUI
import XCTest
@testable import WatchMyMedia

/// The menus' rows as AppKit gets them from SwiftUI: the same menu items
/// the menu bar shows, built here without it.
@MainActor
final class MenuTests: XCTestCase {
    private func items<Content: View>(_ content: Content) throws -> [NSMenuItem] {
        guard #available(macOS 14.4, *) else { throw XCTSkip("NSHostingMenu is from macOS 14.4") }
        let menu = NSHostingMenu(rootView: content)
        menu.update()
        return menu.items
    }

    /// The status row is semibold, with or without its dot; the rest stay
    /// regular.
    func testTheStatusRowIsBold() throws {
        let rows = try items(Group {
            StatusRow(title: "Server running · port 27587")
            StatusRow(title: "Ready to convert", dot: WorkerSummary.Mark.ok.dot)
            Text("No streams playing")
        })
        XCTAssertEqual(rows.map(\.title), ["Server running · port 27587", "Ready to convert", "No streams playing"])
        for row in rows.prefix(2) {
            let font = try XCTUnwrap(row.attributedTitle?.attribute(.font, at: 0, effectiveRange: nil) as? NSFont, row.title)
            XCTAssertTrue(NSFontManager.shared.traits(of: font).contains(.boldFontMask), "\(font)")
        }
        XCTAssertNotNil(rows[1].image, "the dot")
        XCTAssertNil(rows[2].attributedTitle?.attribute(.font, at: 0, effectiveRange: nil))
    }

    /// Make This Mac a Worker… is marked New until it is first chosen,
    /// even if the Mac then stays a server, and stays unmarked after.
    func testMakeThisMacAWorkerIsNewUntilChosen() throws {
        XCTAssertEqual(try items(MakeWorkerItem(isNew: true) {}).first?.badge?.stringValue, "New")
        XCTAssertNil(try items(MakeWorkerItem(isNew: false) {}).first?.badge)

        let harness = try WorkerHarness(session: URLSession(configuration: .ephemeral))
        defer { harness.remove() }
        let app = try harness.app(role: .server, control: nil, items: FakeItems()) { _ in false }
        XCTAssertTrue(app.workerItemIsNew)
        app.makeThisMacAWorker()
        XCTAssertFalse(app.workerItemIsNew, "chosen, then cancelled")
        XCTAssertEqual(app.role, .server)
        XCTAssertFalse(try harness.app(role: .server, control: nil, items: FakeItems()) { _ in false }.workerItemIsNew,
                       "after the app opens again")

        let menu = try String(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .appendingPathComponent("../../Sources/WatchMyMedia/MenuContent.swift"), encoding: .utf8)
        XCTAssertTrue(menu.contains("MakeWorkerItem(isNew: model.workerItemIsNew) { model.makeThisMacAWorker() }"))
        XCTAssertTrue(menu.contains("StatusRow(title: statusLine)"))
        let worker = try String(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .appendingPathComponent("../../Sources/WatchMyMedia/WorkerMenu.swift"), encoding: .utf8)
        XCTAssertTrue(worker.contains("StatusRow(title: summary.title, dot: summary.mark.dot)"))
    }
}
