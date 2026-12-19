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

/// The brand mark in the menu bar. It is also the first view made at
/// launch, so it is where the app starts what this Mac does and opens
/// setup when it asks.
private struct MenuBarLabel: View {
    let model: AppModel
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        Image(nsImage: Self.menuIcon)
            .task {
                model.openSetupWindow = { openWindow(id: SetupWindow.id) }
                model.launched()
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

/// Stops what runs before the app quits, however the quit was asked for
/// (menu, Cmd-Q, log out), asking first only while plays convert here.
final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        MainActor.assumeIsolated { AppModel.shared.shouldTerminate() }
    }
}

extension Color {
    /// The brand's burgundy, the app's accent.
    static let brand = Color(red: 0x9b / 255, green: 0x2f / 255, blue: 0x2f / 255)
}
