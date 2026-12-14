import Foundation
import WMMTopShelf

// The iPhone's and iPad's Continue watching widgets and Resume control:
// the app writes this snapshot into the App Group it shares with its widget
// extension, and the extension only reads it, as the Apple TV's Top Shelf
// reads its own (WMMTopShelf, whose rules for links, picture names and
// owners this shares). This target is Foundation alone besides, so the
// extension links nothing else of the Kit: no sign-in, no network, no server
// address. What the snapshot may hold is checked here, on both sides: titles
// and the lines the app worded for them, the server's name, the app's own
// `watchmymedia:` links and the names of picture files in the group. Never a
// server address, an image's web address, a token or the person.

/// What the widgets and the control show: the first of Continue watching,
/// as the person's Home had it when the app last wrote it.
public struct WidgetSnapshot: Codable, Hashable, Sendable {
    /// The snapshot's format. The extension ignores any other, so an app
    /// update that changes the format never shows a half-read widget.
    public static let format = 1

    public var format: Int
    /// When the app wrote it, by the app's clock.
    public var writtenAt: Date
    /// Whose it is: ``TopShelfOwner/key``, a hash of the server's ID and the
    /// person's, so a sign-out or a switch can tell a snapshot isn't theirs
    /// without the snapshot naming either.
    public var owner: String
    /// The server in use's name, as the app shows it: what the medium widget
    /// says isn't answering.
    public var serverName: String
    /// Whether the server in use answered when the app last asked. When it
    /// didn't, the widgets keep the list, dimmed, and what is downloaded
    /// still plays.
    public var answering: Bool
    /// Continue watching's first few, in its order (``WidgetRules/limit``).
    public var items: [WidgetItem]
    /// Home, as a link the app published for the server in use.
    public var home: URL

    public init(writtenAt: Date, owner: String, serverName: String, answering: Bool = true, items: [WidgetItem], home: URL) {
        format = Self.format
        self.writtenAt = writtenAt
        self.owner = owner
        self.serverName = serverName
        self.answering = answering
        self.items = items
        self.home = home
    }

    /// The picture files the snapshot names.
    public var pictures: Set<String> { Set(items.compactMap(\.picture)) }

    /// The snapshot with only what may be in it (``WidgetRules``): items
    /// whose link isn't the app's own, or whose picture isn't a bare file
    /// name, are dropped; progress is kept within 0…1; at most
    /// ``WidgetRules/limit`` items. Nil when Home's link isn't the app's own.
    public func validated() -> WidgetSnapshot? {
        guard TopShelfRules.isAppLink(home) else { return nil }
        var copy = self
        copy.serverName = String(serverName.prefix(WidgetRules.nameLength))
        copy.items = Array(items.compactMap { $0.validated() }.prefix(WidgetRules.limit))
        return copy
    }
}

/// One title. Every line is worded by the app (the Kit's shared wording),
/// so the extension draws words and never makes them.
public struct WidgetItem: Codable, Hashable, Sendable {
    /// Stable across snapshots: `continue-<fileID>`, with the server for another server's.
    public var id: String
    /// "Harbor Lights".
    public var title: String
    /// The small widget's, the Lock Screen's and StandBy's: "S03 E07 · 29 min
    /// left", "1 h 12 min left", "Next · S01 E04 · 51 min".
    public var line: String
    /// The medium widget's card: "S03 E07 · 29 min", "1 h 12 min left", "Next · S01 E04".
    public var shortLine: String
    /// The control's: "29 min left", "Next · S01 E04".
    public var left: String
    /// After the title on the Lock Screen's line: "29 min", "Next".
    public var inline: String
    /// The Lock Screen's circle: "29m" over "left", "E4" over "next".
    public var circleTop: String
    public var circleBottom: String
    /// What VoiceOver reads: "Resume Harbor Lights, season 3 episode 7, 29 minutes left".
    public var spoken: String
    /// 0…1; nil on the next episode, which has no bar.
    public var progress: Double?
    /// The picture's file name in the snapshot's folder; nil for none.
    public var picture: String?
    /// A downloaded copy is on this device: it plays while the server isn't answering.
    public var downloaded: Bool
    /// Plays it (resumes it, or the next episode from its start), as a link
    /// the app published for the server it is on.
    public var play: URL

    public init(id: String, title: String, line: String, shortLine: String, left: String, inline: String, circleTop: String, circleBottom: String,
                spoken: String, progress: Double? = nil, picture: String? = nil, downloaded: Bool = false, play: URL) {
        self.id = id
        self.title = title
        self.line = line
        self.shortLine = shortLine
        self.left = left
        self.inline = inline
        self.circleTop = circleTop
        self.circleBottom = circleBottom
        self.spoken = spoken
        self.progress = progress
        self.picture = picture
        self.downloaded = downloaded
        self.play = play
    }

    func validated() -> WidgetItem? {
        guard TopShelfRules.isAppLink(play), !title.isEmpty else { return nil }
        var item = self
        if let picture, !TopShelfRules.isPictureName(picture) { item.picture = nil }
        item.progress = progress.map { min(max($0, 0), 1) }
        return item
    }
}

/// What the snapshot may hold, where it lives, and the links it uses.
public enum WidgetRules {
    /// The App Group the iPhone app and its widget extension share
    /// (`apple/project.yml`, the entitlements in `apple/App/` and
    /// `apple/Widgets/`): the one the Apple TV app and its Top Shelf use.
    public static let appGroup = TopShelfRules.appGroup

    /// The medium widget's three cards; the rest show only one.
    public static let limit = 3

    /// A server's name is cut to this.
    static let nameLength = 60

    /// The source the widgets' and the control's links say they came from (`source=`).
    public static let linkSource = "widget"

    /// Home, published for no server: what a widget or the control opens
    /// while no one is signed in. The app then shows its sign-in.
    public static let signedOutLink = URL(string: "watchmymedia://home")!

    /// The kinds the extension declares and the app reloads.
    public static let widgetKind = "media.watchmy.client.continue-watching"
    public static let controlKind = "media.watchmy.client.resume"
}
