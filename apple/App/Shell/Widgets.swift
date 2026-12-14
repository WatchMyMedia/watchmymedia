import SwiftUI
import WidgetKit
import WMMFeatures
import WMMModel
import WMMTopShelf
import WMMWidgets

/// The Continue watching widgets and the Resume control:
/// Home publishes Continue watching's first few into the App Group the app
/// shares with its widget extension (`apple/Widgets`), with each picture
/// saved there as a file and whether a downloaded copy is on this device, and
/// tells the system; signing out or switching server or person clears it,
/// and a server that stops answering marks it, keeping the list. The rules
/// are the Kit's (``WidgetPublisher``, ``WidgetPlan``, ``WidgetContent``).
@MainActor
enum Widgets {
    static let publisher = WidgetPublisher(store: .appGroup(), notify: {
        WidgetCenter.shared.reloadTimelines(ofKind: WidgetRules.widgetKind)
        ControlCenter.shared.reloadControls(ofKind: WidgetRules.controlKind)
    })

    /// Who is signed in, as the widgets know them; nil when no one is.
    static func owner(_ services: AppServices) -> TopShelfOwner? {
        guard let server = services.servers.current?.server.id, let user = services.auth.user else { return nil }
        return TopShelfOwner(serverID: server, userID: user.id)
    }

    /// The widgets for `home` on the server in use.
    static func plan(_ home: HomeData, services: AppServices, owner: TopShelfOwner) -> WidgetPlan {
        let downloaded = Set(services.downloads.downloads.filter { $0.status == .downloaded }.map(\.fileID))
        return WidgetPlan(home, serverID: owner.serverID, serverName: services.servers.current?.server.name ?? "", downloaded: downloaded)
    }

    static func publish(_ plan: WidgetPlan, owner: TopShelfOwner, services: AppServices) async {
        let library = services.library
        await publisher.publish(plan, owner: owner, images: services.images,
                                imageURL: { library.imageURL($0, size: $1) }, imageOn: { library.imageURL($0, size: $1, serverID: $2) })
    }
}

extension View {
    /// Puts Home's Continue watching in the widgets whenever it, or what is downloaded, changes (Home's own hook).
    func publishesWidgets(_ home: HomeData?) -> some View {
        modifier(PublishesWidgets(home: home))
    }

    /// Clears the widgets when the person signs out or another person or
    /// server is signed in, and at launch when what they show isn't theirs;
    /// after a change to another server or person, publishes theirs from
    /// here, since the switch may land somewhere other than Home. Marks them
    /// when the server in use stops or starts answering.
    func keepsWidgetsForTheAccount() -> some View {
        modifier(KeepsWidgetsForTheAccount())
    }
}

private struct KeepsWidgetsForTheAccount: ViewModifier {
    @Environment(AppServices.self) private var services
    /// Who the widgets were last cleared or kept for; nil before the first look, at launch.
    @State private var seen: TopShelfOwner??
    /// Bumped when the device is unlocked: a launch before the first unlock looks again then.
    @State private var unlocks = 0

    private struct Key: Equatable {
        let owner: TopShelfOwner?
        let unlocks: Int
    }

    private struct Answer: Equatable {
        let owner: TopShelfOwner?
        let reachable: Bool?
    }

    func body(content: Content) -> some View {
        content
            .task(id: Key(owner: Widgets.owner(services), unlocks: unlocks)) {
                // Before the first unlock after a restart the sign-ins can't be
                // read and everyone looks signed out, and the App Group can't
                // be written: wait for the unlock.
                guard UIApplication.shared.isProtectedDataAvailable else { return }
                let owner = Widgets.owner(services)
                Widgets.publisher.signedIn(owner)
                // At launch Home loads and publishes; only a change while the app runs is published from here.
                let changed = seen != nil && seen != .some(owner)
                seen = .some(owner)
                guard changed, let owner, let home = try? await services.library.home(), !Task.isCancelled,
                      Widgets.owner(services) == owner else { return }
                await Widgets.publish(Widgets.plan(home, services: services, owner: owner), owner: owner, services: services)
            }
            // The server check at launch, on each return and when the event
            // stream comes back; nil until it has answered, which changes nothing.
            .task(id: Answer(owner: Widgets.owner(services), reachable: services.servers.reachable)) {
                guard UIApplication.shared.isProtectedDataAvailable, let owner = Widgets.owner(services),
                      let reachable = services.servers.reachable else { return }
                Widgets.publisher.answering(reachable, owner: owner)
            }
            .onReceive(NotificationCenter.default.publisher(for: UIApplication.protectedDataDidBecomeAvailableNotification)) { _ in
                unlocks += 1
            }
    }
}

private struct PublishesWidgets: ViewModifier {
    let home: HomeData?
    @Environment(AppServices.self) private var services

    private var key: WidgetPlan? {
        guard let home, let owner = Widgets.owner(services) else { return nil }
        return Widgets.plan(home, services: services, owner: owner)
    }

    func body(content: Content) -> some View {
        // A newer Home cancels the publishing still loading pictures for the last.
        content.task(id: key) {
            guard UIApplication.shared.isProtectedDataAvailable, let plan = key, let owner = Widgets.owner(services) else { return }
            await Widgets.publish(plan, owner: owner, services: services)
        }
    }
}
