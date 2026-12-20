import AppKit
import XCTest
@testable import WatchMyMedia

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

    /// The code an admin approves is only read off this Mac's screen: no
    /// source puts it in a query, on the pasteboard or in a log, and the
    /// setup window doesn't let it be selected and copied.
    func testTheCodeGoesInNoLinkPasteboardOrLog() throws {
        for name in try FileManager.default.contentsOfDirectory(atPath: sources.path) where name.hasSuffix(".swift") {
            let text = try source(name)
            XCTAssertFalse(text.contains(#"URLQueryItem(name: "code""#), name)
            XCTAssertFalse(text.contains("code="), name)
            XCTAssertFalse(text.contains("NSPasteboard"), name)
            for line in text.split(separator: "\n") where line.contains("NSLog") || line.contains("Logger") || line.contains("print(") {
                XCTAssertNil(line.firstMatch(of: #/\bcode\b/#), "\(name): \(line)")
            }
        }
        let setup = try source("SetupWindow.swift")
        XCTAssertFalse(setup.contains(".textSelection(.enabled)"), "the code isn't selectable")
        XCTAssertTrue(setup.contains("if setup.approvalLink != nil {"), "Sign In and Approve… only with a link")
        XCTAssertTrue(setup.contains("signIn: setup.approvalLink != nil"), "and the lead says so")
    }

    /// Starts' caption is the model's, which says it in both states.
    func testTheStartsCaptionIsTheModels() throws {
        let settings = try source("SettingsWindow.swift")
        XCTAssertTrue(settings.contains("Text(model.startsCaption)"))
        XCTAssertFalse(settings.contains("keeps it converting after a restart"))
    }

    /// The app reads its own version in one place, Versions: as it runs,
    /// and as it is on disk once replaced.
    func testTheAppsVersionIsReadInOnePlace() throws {
        for name in try FileManager.default.contentsOfDirectory(atPath: sources.path) where name.hasSuffix(".swift") {
            let reads = try source(name).components(separatedBy: "CFBundleShortVersionString").count - 1
            XCTAssertEqual(reads, name == "ServerBrowser.swift" ? 1 : 0, name)
        }
    }

    /// The modifiers chained under the line at `index`.
    private func chain(_ lines: [Substring], from index: Int) -> [Substring] {
        var chained: [Substring] = [lines[index]]
        var next = index + 1
        while next < lines.count, lines[next].trimmingCharacters(in: .whitespaces).hasPrefix(".") {
            chained.append(lines[next])
            next += 1
        }
        return chained
    }

    /// Every picture in setup and Settings is decoration beside words that
    /// say the same, so VoiceOver skips it: the app icon, the symbols, the
    /// dots and checkmarks (selection is said by a trait).
    func testDecorationIsHiddenFromVoiceOver() throws {
        for name in ["SetupWindow.swift", "SettingsWindow.swift"] {
            let lines = try source(name).split(separator: "\n", omittingEmptySubsequences: false)
            for (index, line) in lines.enumerated() where line.contains("Image(") || line.contains("Circle()") {
                XCTAssertTrue(chain(lines, from: index).contains { $0.contains(".accessibilityHidden(true)") },
                              "\(name):\(index + 1): \(line.trimmingCharacters(in: .whitespaces))")
            }
        }
        let setup = try source("SetupWindow.swift")
        XCTAssertEqual(setup.components(separatedBy: ".accessibilityAddTraits(on ? [.isSelected] : [])").count - 1, 2,
                       "the role tiles and server rows say which is picked")
    }

    /// On every setup page with Back, Escape is Back; on a fault page, and
    /// at the top of Settings, the first fix is the default button, and
    /// Continue gives that up.
    func testSetupsKeyboard() throws {
        let setup = try source("SetupWindow.swift")
        let lines = setup.split(separator: "\n", omittingEmptySubsequences: false)
        let backs = lines.indices.filter { lines[$0].contains(#"Button("Back")"#) }
        XCTAssertEqual(backs.count, 2)
        for index in backs {
            XCTAssertTrue(chain(lines, from: index).contains { $0.contains(".keyboardShortcut(.cancelAction)") }, "line \(index + 1)")
        }
        XCTAssertTrue(setup.contains(".keyboardShortcut(primary && index == 0 ? .defaultAction : nil)"))
        XCTAssertTrue(setup.contains("primary: true"), "the fault page's card is the page")
        XCTAssertTrue(setup.contains(".keyboardShortcut(page == .chooseServer ? .defaultAction : nil)"))
        let settings = try source("SettingsWindow.swift")
        let buttons = try XCTUnwrap(settings.range(of: "private struct FixButtons: View {"))
        XCTAssertTrue(settings[buttons.upperBound...].contains(".keyboardShortcut(primary && index == 0 ? .defaultAction : nil)"),
                      "Settings' fixes make the first the default button")
        XCTAssertEqual(settings.components(separatedBy: ".defaultAction").count - 1, 1, "and no other in Settings")
        // The top of Settings is setup's own card, the page's default;
        // the rows under Starts take Return only while there is none.
        XCTAssertTrue(settings.contains("FaultCard(fault: fault, server: worker.serverName, code: nil, primary: true)"))
        XCTAssertFalse(settings.contains("FaultRow"))
        // The refused program's card and line, at the top of Settings.
        XCTAssertTrue(settings.contains("lastReached: worker.lastReached, setUp: worker.chosen != nil, program: worker.programFault)"))
        XCTAssertTrue(settings.contains("if let fault = SetupFault.afterJoining(status, program: worker.programFault) {"))
        XCTAssertTrue(settings.contains("Button(\"Use as a Server…\") { model.useAsServer() }.fixedSize()\n                    .disabled(worker.programFault != nil)"))
        XCTAssertTrue(settings.contains("FixButtons(fixes: note.fixes.map { fix in (fix.label, { startsFix(fix) }) },\n                                   primary: SetupFault.afterJoining(status, program: worker.programFault) == nil)"))
    }

    /// The spinners and the groups of choices are named, as VoiceOver
    /// should say them.
    func testSetupNamesItsSpinnersAndChoices() throws {
        let setup = try source("SetupWindow.swift")
        XCTAssertTrue(setup.contains(".padding(.top, 18).accessibilityLabel(\"Asking\")"))
        XCTAssertTrue(setup.contains(".frame(maxWidth: 320).accessibilityLabel(\"Setting up\")"))
        XCTAssertTrue(setup.contains(".padding(.top, 18).accessibilityLabel(\"Updating\")"))
        XCTAssertEqual(setup.components(separatedBy: "ProgressView()").count - 1, 5,
                       "the three above, and the two beside words that say what they wait for")
        XCTAssertTrue(setup.contains(".accessibilityElement(children: .contain)\n        .accessibilityLabel(\"What this Mac will do\")"))
        XCTAssertTrue(setup.contains(".accessibilityElement(children: .contain)\n        .accessibilityLabel(\"Servers on this network\")"))
    }

    /// A page the program's status brings is announced, and the menu bar
    /// icon says the worker's state.
    func testChangesAreSpoken() throws {
        XCTAssertTrue(try source("SetupWindow.swift").contains("AccessibilityNotification.Announcement(text).post()"))
        XCTAssertTrue(try source("App.swift").contains(".accessibilityLabel(model.menuBarLabel)"))
        XCTAssertTrue(try source("WorkerMenu.swift").contains("StatusRow(title: summary.title, dot: summary.mark.dot)"))
        XCTAssertTrue(try source("MenuRows.swift").contains("Label { text } icon: { Image(nsImage: dot) }"))
    }
}

/// The brand's marks read in both appearances: 3:1 at least, as a graphic
/// needs, on every ground setup draws them on, on every macOS the app
/// runs on. The fill's burgundy is about 2.5:1 on macOS 26's grey under a
/// page, and 2:1 on Dark Mode's window.
final class ContrastTests: XCTestCase {
    private func luminance(_ color: NSColor) -> Double {
        let color = color.usingColorSpace(.sRGB)!
        func channel(_ value: CGFloat) -> Double {
            let value = Double(value)
            return value <= 0.04045 ? value / 12.92 : pow((value + 0.055) / 1.055, 2.4)
        }
        return 0.2126 * channel(color.redComponent) + 0.7152 * channel(color.greenComponent) + 0.0722 * channel(color.blueComponent)
    }

    private func ratio(_ a: NSColor, _ b: NSColor) -> Double {
        let (x, y) = (luminance(a), luminance(b))
        return (max(x, y) + 0.05) / (min(x, y) + 0.05)
    }

    /// `color` as `appearance` draws it.
    private func resolved(_ color: NSColor, in appearance: NSAppearance.Name) -> NSColor {
        var out = color
        NSAppearance(named: appearance)!.performAsCurrentDrawingAppearance {
            out = color.usingColorSpace(.sRGB)!
        }
        return out
    }

    /// `top`, at its alpha times `opacity`, over the opaque `ground`.
    private func over(_ top: NSColor, _ opacity: CGFloat, _ ground: NSColor) -> NSColor {
        let (top, ground) = (top.usingColorSpace(.sRGB)!, ground.usingColorSpace(.sRGB)!)
        let a = top.alphaComponent * opacity
        func mix(_ t: CGFloat, _ g: CGFloat) -> CGFloat { t * a + g * (1 - a) }
        return NSColor(srgbRed: mix(top.redComponent, ground.redComponent), green: mix(top.greenComponent, ground.greenComponent),
                       blue: mix(top.blueComponent, ground.blueComponent), alpha: 1)
    }

    private func grey(_ value: Int) -> NSColor {
        NSColor(srgbRed: CGFloat(value) / 255, green: CGFloat(value) / 255, blue: CGFloat(value) / 255, alpha: 1)
    }

    func testTheBrandsMarksReadInBothAppearances() throws {
        // The system's grounds on every macOS the app runs on, fixed so
        // the test doesn't hang on the macOS it runs on: in Light Mode
        // the window (#ECECEC), a control's white, and the darkest, the
        // grey under a page (#969696 from macOS 14 to 26, measured on
        // macOS 26 in CI); in Dark Mode a control (#1E1E1E), the grey
        // under a page (#282828) and the lightest, the window (#323232 on
        // macOS 14 and 15). The running macOS's own are checked too.
        let fixed: [NSAppearance.Name: [NSColor]] = [
            .aqua: [grey(0xEC), .white, grey(0x96)],
            .darkAqua: [grey(0x1E), grey(0x28), grey(0x32)],
        ]
        for appearance in [NSAppearance.Name.aqua, .darkAqua] {
            let mark = resolved(.brandMark, in: appearance)
            let secondary = resolved(.secondaryLabelColor, in: appearance)
            let running = [NSColor.windowBackgroundColor, .underPageBackgroundColor, .controlBackgroundColor]
                .map { resolved($0, in: appearance) }
            for base in fixed[appearance]! + running {
                // As setup draws under its marks: the window; a panel
                // (the secondary colour at 6% or 8%); a chosen tile or row
                // on a panel (the mark at 12% or 15% over that).
                let panel = over(secondary, 0.08, base)
                for ground in [base, panel, over(mark, 0.15, panel)] {
                    XCTAssertGreaterThanOrEqual(ratio(mark, ground), 3, "\(appearance.rawValue) on \(ground)")
                }
            }
        }
        // The burgundy stays the fill under the role tile's white symbol.
        let burgundy = NSColor(srgbRed: 0x9b / 255, green: 0x2f / 255, blue: 0x2f / 255, alpha: 1)
        XCTAssertGreaterThanOrEqual(ratio(burgundy, .white), 4.5)
        // Every mark on the window uses it; the burgundy is only that fill.
        let setup = try String(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/WatchMyMedia/SetupWindow.swift"), encoding: .utf8)
        XCTAssertEqual(setup.components(separatedBy: "Color.brand ").count - 1, 1)
        XCTAssertEqual(setup.components(separatedBy: "Color.brand)").count - 1, 0)
        XCTAssertEqual(setup.components(separatedBy: "Color.brand.").count - 1, 0)
        XCTAssertEqual(setup.components(separatedBy: "Color.brandMark").count - 1, 7)
    }
}
