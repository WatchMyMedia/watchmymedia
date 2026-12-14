import Foundation

/// The Resume control's press, in the app. The control's intent opens the
/// app, so the system runs it there; it hands this the link the snapshot
/// says the control opens, and the app opens that as it opens any of its
/// links. A press that launches the app arrives before the app can open
/// links, and waits here until it can.
@MainActor
public final class WidgetHandoff {
    public static let shared = WidgetHandoff()

    /// Opens a link the app published; set once the app's navigator exists.
    public var open: ((URL) -> Void)? {
        didSet { if let open, let pending { self.pending = nil; open(pending) } }
    }
    private var pending: URL?

    public init() {}

    /// The control was pressed: what it shows now, opened.
    public func resume(_ snapshot: WidgetSnapshot?) {
        handle(WidgetContent(snapshot).controlLink)
    }

    func handle(_ url: URL) {
        if let open { open(url) } else { pending = url }
    }
}
