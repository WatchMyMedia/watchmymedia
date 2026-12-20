import AppKit
import SwiftUI

@main
struct WatchMyMediaApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate

    var body: some Scene {
        MenuBarExtra {
            AppMenu(model: AppModel.shared)
        } label: {
            MenuBarLabel(model: AppModel.shared)
        }
        .menuBarExtraStyle(.menu)

        // Setup, in a window shaped like macOS's own assistants: one
        // question a screen.
        Window("WatchMyMedia", id: SetupWindow.id) {
            SetupWindow(model: AppModel.shared)
        }
        .windowResizability(.contentSize)
        .windowStyle(.titleBar)
        .defaultPosition(.center)

        Settings {
            SettingsWindow(model: AppModel.shared)
        }
    }
}

/// The brand mark in the menu bar. It is the first view made at launch,
/// so it gives the app a way to open setup, which opens then if launching
/// already asked for it.
private struct MenuBarLabel: View {
    let model: AppModel
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        Image(nsImage: Self.menuIcon)
            .accessibilityLabel(model.menuBarLabel)
            .task {
                model.openSetupWindow = { openWindow(id: SetupWindow.id) }
            }
    }

    /// The brand mark as a template image, so it follows the menu bar's
    /// light or dark appearance. Falls back to a symbol if the resource is
    /// missing (a `swift run` outside the app bundle).
    static let menuIcon: NSImage = {
        if let url = Bundle.main.url(forResource: "MenuBarIcon", withExtension: "png"), let image = NSImage(contentsOf: url) {
            image.isTemplate = true
            image.size = NSSize(width: 18, height: 18)
            return image
        }
        let image = NSImage(systemSymbolName: "play.tv", accessibilityDescription: "WatchMyMedia")!
        image.isTemplate = true
        return image
    }()
}

/// The menu under the icon: a server's or a worker's.
private struct AppMenu: View {
    let model: AppModel

    var body: some View {
        switch model.role {
        case .server:
            MenuContent(model: model, server: model.server)
        case .worker:
            WorkerMenu(model: model)
        case nil:
            Button("Set Up WatchMyMedia…") { model.showSetup() }
            Divider()
            Button("Quit WatchMyMedia") { NSApp.terminate(nil) }
                .keyboardShortcut("q")
        }
    }
}

/// Starts what this Mac does once the app has launched, and stops it
/// before the app quits, however the quit was asked for (menu, Cmd-Q, log
/// out), asking first only while plays convert here.
final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        MainActor.assumeIsolated { AppModel.shared.launched() }
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        MainActor.assumeIsolated { AppModel.shared.shouldTerminate() }
    }
}

extension Color {
    /// The brand's burgundy, the app's accent: a fill, such as under the
    /// role tile's white symbol.
    static let brand = Color(red: 0x9b / 255, green: 0x2f / 255, blue: 0x2f / 255)

    /// A mark drawn on the window itself (a check, a selected tile's rim,
    /// setup's step dots): the brand's accent on light, its deep burgundy,
    /// in Light Mode, and in Dark Mode the brand's gold, which marks
    /// progress and selection on dark as the web app's dark theme does.
    /// The fill's lighter burgundy is about 2.5:1 on macOS 26's grey
    /// under a page, and 2:1 on Dark Mode's window.
    static let brandMark = Color(nsColor: .brandMark)
}

extension NSColor {
    static let brandMark = NSColor(name: "brandMark") { appearance in
        appearance.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua
            ? NSColor(srgbRed: 0xff / 255, green: 0xb6 / 255, blue: 0x12 / 255, alpha: 1)
            : NSColor(srgbRed: 0x5a / 255, green: 0x14 / 255, blue: 0x14 / 255, alpha: 1)
    }
}
