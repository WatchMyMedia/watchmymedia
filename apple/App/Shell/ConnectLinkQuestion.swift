import SwiftUI
import UIKit
import WMMFeatures
import WMMModel
import WMMUI

extension View {
    /// Asks about the link waiting in the ``Navigator`` ("Connect to
    /// tv.example.net?", or "Add tv.example.net?" while the app stays on
    /// `server`) over whatever is on screen. `connect` runs once the person
    /// has said yes and the question has gone, with the window the app is in.
    func asksAboutConnectLinks(stayingOn server: String?, connect: @escaping (ConnectLink, UIWindow?) async -> Void) -> some View {
        modifier(ConnectLinkQuestion(server: server, connect: connect))
    }
}

/// The question is a sheet in a window of its own. A link opens the app on
/// whatever was there, which can be a sheet, the player or an alert: over
/// one of those a sheet of the root's isn't shown at all, and one shown from
/// the topmost goes away with it when that closes. In its own window nothing
/// under it closes, stops or is laid out again, and it stays through a
/// rotation, an iPad window changing size and an iPhone Duo folding.
private struct ConnectLinkQuestion: ViewModifier {
    let server: String?
    let connect: (ConnectLink, UIWindow?) async -> Void
    @Environment(Navigator.self) private var navigator
    @Environment(ServersModel.self) private var servers
    @State private var window = QuestionWindow()

    func body(content: Content) -> some View {
        content
            .background {
                WindowReader { found in
                    window.app = found
                    // A link the app was opened with can be here before the window is.
                    if found != nil { Task { askIfWaiting() } }
                }
                .accessibilityHidden(true)
            }
            .onChange(of: between ? nil : navigator.connectLink, initial: true) { askIfWaiting() }
            // What the app stays on can change under it: signed out elsewhere, or a sign-in that just ended well.
            .onChange(of: server) { window.server = server }
    }

    /// On its way from one server to the next, the app doesn't know yet which question it is.
    private var between: Bool { servers.moving || servers.switching != nil }

    private func askIfWaiting() {
        guard !between, navigator.connectLink != nil else { return }
        window.server = server
        window.show(for: navigator) { link in
            let app = window.app
            Task { await connect(link, app) }
        }
    }
}

/// What one sheet asks and how it was answered. Each sheet has its own: two
/// that shared one would close and open each other.
@MainActor
@Observable
private final class QuestionState {
    var link: ConnectLink
    /// The name of the server the app stays signed in to; nil when it is on none.
    var server: String?
    var showing = false
    /// What the person tapped; nil until then, and when they swiped the sheet away.
    @ObservationIgnored var answer: Bool?

    init(link: ConnectLink, server: String?) {
        self.link = link
        self.server = server
    }
}

/// The window over the app's, up only while there is a question.
@MainActor
private final class QuestionWindow {
    /// The app's window.
    weak var app: UIWindow?
    /// The name of the server the app stays signed in to; nil when it is on none.
    var server: String? {
        didSet { question?.server = server }
    }
    private var question: QuestionState?
    private var window: UIWindow?
    /// Where VoiceOver was.
    private var focus: NSObject?

    /// Asks about the navigator's link, in the sheet that is up when one is.
    func show(for navigator: Navigator, connect: @escaping (ConnectLink) -> Void) {
        guard let link = navigator.connectLink else { return }
        if let question {
            // Its sheet leaving, a later link is asked about once that has gone (`closed`).
            if question.answer == nil { question.link = link }
            return
        }
        guard let scene = app?.windowScene else { return }
        let question = QuestionState(link: link, server: server)
        focus = UIAccessibility.focusedElement(using: nil) as? NSObject
        let host = UIHostingController(rootView: QuestionHost(question: question, answer: { [weak question, weak navigator] yes in
            question?.answer = yes
            navigator?.connectLink = nil
            question?.showing = false
        }, closed: { [weak self, weak question, weak navigator] in
            guard let self, let question, let navigator, question === self.question else { return }
            closed(question, navigator, connect: connect)
        }))
        host.view.backgroundColor = .clear
        let window = PassThroughWindow(windowScene: scene)
        window.windowLevel = .normal + 1
        window.overrideUserInterfaceStyle = .dark
        window.tintColor = UIColor(Palette.gold)
        window.accessibilityViewIsModal = true
        window.rootViewController = host
        // Key, so the keyboard under the question goes, and Escape is its Not now.
        window.makeKeyAndVisible()
        self.window = window
        self.question = question
    }

    private func closed(_ question: QuestionState, _ navigator: Navigator, connect: @escaping (ConnectLink) -> Void) {
        window?.isHidden = true
        window?.rootViewController = nil
        window = nil
        self.question = nil
        // The keyboard comes back with the app's window, where it was.
        app?.makeKey()
        // Swiped down or tapped beside, it is Not now.
        if question.answer == nil { navigator.connectLink = nil }
        if question.answer == true {
            connect(question.link)
        } else if let focus, UIAccessibility.isVoiceOverRunning {
            UIAccessibility.post(notification: .screenChanged, argument: focus)
        }
        focus = nil
        // One that arrived as the sheet was leaving.
        if navigator.connectLink != nil { show(for: navigator, connect: connect) }
    }
}

/// Touches reach the app under it when nothing is asked: the sheet not
/// there yet, or just gone.
private final class PassThroughWindow: UIWindow {
    override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? {
        rootViewController?.presentedViewController == nil ? nil : super.hitTest(point, with: event)
    }
}

/// Hands over the window it is in.
private struct WindowReader: UIViewRepresentable {
    let report: (UIWindow?) -> Void

    func makeUIView(context: Context) -> Reader {
        let view = Reader()
        view.isUserInteractionEnabled = false
        view.report = report
        return view
    }

    func updateUIView(_ view: Reader, context: Context) { view.report = report }

    final class Reader: UIView {
        var report: (UIWindow?) -> Void = { _ in }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            report(window)
        }
    }
}

// MARK: The sheet

/// The question's window has nothing in it but the sheet.
private struct QuestionHost: View {
    @Bindable var question: QuestionState
    /// The person tapped Connect or Add server (true), or Not now.
    let answer: (Bool) -> Void
    /// The sheet has gone.
    let closed: () -> Void
    // The window's: the sheet's own is compact on an iPad.
    @Environment(\.horizontalSizeClass) private var sizeClass

    var body: some View {
        Color.clear
            .ignoresSafeArea()
            .sheet(isPresented: $question.showing, onDismiss: closed) {
                QuestionSheet(question: question.link.question(stayingOn: question.server), centred: sizeClass.isWide) {
                    answer(true)
                } notNow: {
                    answer(false)
                }
            }
            .onAppear { question.showing = true }
            .preferredColorScheme(.dark)
            .tint(Palette.gold)
    }
}

/// The address and what saying yes does, then yes and Not now: at the
/// bottom of a phone, in the middle of a wide window.
private struct QuestionSheet: View {
    let question: ConnectLink.Question
    let centred: Bool
    let go: () -> Void
    let notNow: () -> Void
    @State private var height: CGFloat = 280

    var body: some View {
        Group {
            if centred {
                ViewThatFits(in: .vertical) {
                    measured.fixedSize(horizontal: false, vertical: true)
                    ScrollView { measured }
                }
                // As tall as its content when it opens; a later link's shorter one sits at the top.
                .frame(maxHeight: .infinity, alignment: .top)
                .frame(idealWidth: 460)
                .presentationSizing(.fitted)
            } else {
                ScrollView { measured }
                    .scrollBounceBehavior(.basedOnSize)
                    // On a phone held sideways too, rather than over all of it.
                    .presentationCompactAdaptation(.sheet)
            }
        }
        // An iPad's is as tall as its content without this; an unfolded iPhone Duo's,
        // wide too, comes up from the bottom and would take the screen's whole height.
        .presentationDetents([.height(height)])
        .presentationDragIndicator(.hidden)
        .presentationBackground(Palette.sheet)
        .presentationCornerRadius(28)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("connect-link-sheet")
    }

    private var measured: some View {
        QuestionContent(question: question, go: go, notNow: notNow)
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
    }
}

private struct QuestionContent: View {
    let question: ConnectLink.Question
    let go: () -> Void
    let notNow: () -> Void
    @AccessibilityFocusState private var titleFocused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 24) {
            VStack(alignment: .leading, spacing: 10) {
                Text(question.title)
                    .scaledFont(22, weight: .bold)
                    .foregroundStyle(Palette.text)
                    .accessibilityAddTraits(.isHeader)
                    .accessibilityFocused($titleFocused)
                    .accessibilityIdentifier("connect-link-title")
                Text(question.body)
                    .font(.body)
                    .foregroundStyle(Palette.muted)
                if let warning = question.warning {
                    Text(warning)
                        .font(.subheadline)
                        .foregroundStyle(Palette.warning)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
            VStack(spacing: 6) {
                Button(question.go, action: go)
                    .buttonStyle(PrimaryButtonStyle(cornerRadius: 14))
                    .accessibilityIdentifier("connect-link-go")
                Button(ConnectWords.notNow, action: notNow)
                    .buttonStyle(EntryLinkStyle())
                    .keyboardShortcut(.cancelAction)
                    .accessibilityIdentifier("connect-link-not-now")
            }
        }
        .padding(.horizontal, 20)
        .padding(.top, 18)
        .padding(.bottom, 6)
        .frame(maxWidth: .infinity, alignment: .leading)
        .task(id: question.title) {
            // The title takes VoiceOver's focus once the sheet is up, and again for a later link's.
            titleFocused = false
            try? await Task.sleep(for: .milliseconds(400))
            titleFocused = true
        }
    }
}

extension UIWindow {
    /// A sheet, a cover or an alert is over the app, or on its way.
    var presentsAnything: Bool { rootViewController?.presentedViewController != nil }

    /// Returns once nothing is presented, and in three seconds at the latest.
    func presentsNothing() async {
        for _ in 0..<60 where presentsAnything {
            try? await Task.sleep(for: .milliseconds(50))
        }
    }
}
