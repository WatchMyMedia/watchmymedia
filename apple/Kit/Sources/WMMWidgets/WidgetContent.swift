import Foundation

/// What the widgets and the Resume control show for a snapshot, in each of
/// their four states, and where a tap goes. The extension's views draw this
/// and decide nothing themselves.
public struct WidgetContent: Hashable, Sendable {
    public enum State: Hashable, Sendable {
        /// Continue watching has titles and the server answered.
        case titles
        /// Signed in, with nothing to continue.
        case nothing
        /// No one is signed in: there is no snapshot.
        case signedOut
        /// The server didn't answer when the app last asked: the last list
        /// stays, dimmed, and what is downloaded still plays.
        case offline
    }

    public let state: State
    /// The titles shown; none when there are none to show.
    public let items: [WidgetItem]
    let serverName: String
    let home: URL

    public init(_ snapshot: WidgetSnapshot?) {
        guard let snapshot else {
            state = .signedOut
            items = []
            serverName = ""
            home = WidgetRules.signedOutLink
            return
        }
        items = snapshot.items
        serverName = snapshot.serverName
        home = snapshot.home
        state = snapshot.items.isEmpty ? .nothing : (snapshot.answering ? .titles : .offline)
    }

    /// The first title, which the small widget, the Lock Screen, StandBy and the control show.
    public var first: WidgetItem? { items.first }

    /// Whether there are titles to draw (they may be dimmed).
    public var hasTitles: Bool { !items.isEmpty }

    // MARK: Each title

    /// Where a tap on `item` goes: it plays, unless the server isn't
    /// answering and it isn't downloaded. Then Home, which asks the server
    /// again and, if it still doesn't answer, says so and offers Downloads.
    public func link(_ item: WidgetItem) -> URL {
        dimmed(item) ? home : item.play
    }

    /// Drawn dimmed: the server isn't answering and there is no download of it to play.
    public func dimmed(_ item: WidgetItem) -> Bool { state == .offline && !item.downloaded }

    /// The download mark, on what plays while the server isn't answering.
    public func showsDownloadMark(_ item: WidgetItem) -> Bool { state == .offline && item.downloaded }

    /// The small widget's and the Lock Screen's line under the title.
    public func line(_ item: WidgetItem) -> String {
        dimmed(item) ? WidgetWords.serverNotAnswering : item.line
    }

    /// StandBy's line, which has room for the server's name.
    public func standByLine(_ item: WidgetItem) -> String {
        dimmed(item) ? notAnswering : item.line
    }

    /// What VoiceOver reads for `item`.
    public func label(_ item: WidgetItem) -> String {
        dimmed(item) ? WidgetWords.notAnsweringLabel(item.title) : item.spoken
    }

    // MARK: The whole widget

    /// Where a tap on the widget goes where it isn't on a title: the first
    /// title on the small widget and the Lock Screen; Home otherwise, or the
    /// sign-in when no one is signed in.
    public var widgetLink: URL { first.map(link) ?? home }

    /// The medium widget's tap outside its cards.
    public var homeLink: URL { home }

    /// The medium widget's heading's end when the server isn't answering:
    /// "Cabin server isn’t answering".
    public var notAnswering: String { serverName.isEmpty ? WidgetWords.serverNotAnswering : WidgetWords.notAnswering(serverName) }

    /// The medium widget's heading's end, longest first: it draws the first
    /// that fits whole beside "Continue watching", since a long server name
    /// cut short ("Living room server isn’…") loses what the line is saying.
    public var notAnsweringHeadings: [String] {
        serverName.isEmpty ? [WidgetWords.serverNotAnswering] : [notAnswering, WidgetWords.serverNotAnswering]
    }

    /// With nothing to show: "Nothing to continue", "Sign in to WatchMyMedia".
    public var emptyTitle: String { state == .signedOut ? WidgetWords.signIn : WidgetWords.nothing }

    /// The small widget's line under it.
    public var emptyLine: String { state == .signedOut ? WidgetWords.signInLine : WidgetWords.nothingLine }

    /// The medium widget's line under it.
    public var emptyLong: String { state == .signedOut ? WidgetWords.signInLong : WidgetWords.nothingLong }

    /// StandBy's line under it.
    public var standByEmptyLine: String { state == .signedOut ? WidgetWords.signInLong : WidgetWords.nothingStandBy }

    /// What VoiceOver reads for a widget with nothing to show.
    public var emptyLabel: String { state == .signedOut ? WidgetWords.openToSignIn : WidgetWords.openNothing }

    /// The Lock Screen's rectangle: its title and line.
    public var lockTitle: String { first?.title ?? WidgetWords.appName }
    public var lockLine: String {
        if let first { return line(first) }
        return state == .signedOut ? WidgetWords.signInToSee : WidgetWords.nothing
    }

    /// The Lock Screen's line above the clock: "Harbor Lights 29 min", "Nothing to continue", "Sign in".
    public var inline: String {
        if let first { return "\(first.title) \(first.inline)" }
        return state == .signedOut ? WidgetWords.signInShort : WidgetWords.nothing
    }

    /// What VoiceOver reads for the whole widget.
    public var widgetLabel: String { first.map(label) ?? emptyLabel }

    // MARK: The control

    /// The control's title and line: "Harbor Lights" over "29 min left".
    public var controlTitle: String { first?.title ?? WidgetWords.appName }
    public var controlLine: String {
        switch state {
        case .titles: first?.left ?? ""
        case .offline: first.map { dimmed($0) ? WidgetWords.notAnsweringShort : $0.left } ?? ""
        case .nothing: WidgetWords.nothingYet
        case .signedOut: WidgetWords.signInShort
        }
    }

    /// The control's line is a warning (orange).
    public var controlWarns: Bool { first.map(dimmed) ?? false }

    /// The control's symbol is gold while it has a title to resume.
    public var controlHasTitle: Bool { first != nil }

    /// What the control opens: the first title, as a tap on it would.
    public var controlLink: URL { widgetLink }

    /// What VoiceOver reads for the control.
    public var controlLabel: String { widgetLabel }
}

/// The widgets' and the control's own words. A title's lines come worded from the app.
public enum WidgetWords {
    public static let appName = "WatchMyMedia"
    public static let continueWatching = "Continue watching"
    /// The widget gallery's description.
    public static let widgetDescription = "Pick up what you’re watching."
    /// The control's name in the controls gallery.
    public static let controlName = "Resume"
    public static let controlDescription = "Resume what you were watching last."

    static let nothing = "Nothing to continue"
    static let nothingLine = "What you start shows here."
    static let nothingLong = "What you start in WatchMyMedia shows here, ready to resume."
    static let nothingStandBy = "What you start in WatchMyMedia shows here."
    static let nothingYet = "Nothing yet"
    static let signIn = "Sign in to WatchMyMedia"
    static let signInLine = "What you’re watching shows here."
    static let signInLong = "What you’re watching shows here once you’ve signed in."
    static let signInToSee = "Sign in to see it here"
    static let signInShort = "Sign in"
    static let serverNotAnswering = "Server isn’t answering"
    static let notAnsweringShort = "Not answering"
    static let openNothing = "Open WatchMyMedia: nothing to continue"
    static let openToSignIn = "Open WatchMyMedia to sign in"

    /// "Cabin server isn’t answering".
    static func notAnswering(_ server: String) -> String { "\(server) isn’t answering" }

    /// "Harbor Lights: your server isn’t answering".
    static func notAnsweringLabel(_ title: String) -> String { "\(title): your server isn’t answering" }
}
