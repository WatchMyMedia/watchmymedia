import Foundation
import Observation
import WMMModel

/// Signing in to the server in use:
/// with a password, or by pairing when the server's sign-in protection
/// (Turnstile or reCAPTCHA) refuses app passwords or the person chose a passkey, which
/// works on the server's own page (``Passkeys``). A server with no accounts yet sends the
/// person to its web page to make the first one. Success needs no event:
/// ``AuthRepository/user`` changes and the root moves on
/// (android/.../SignInViewModel.kt).
///
/// Apple TV (`pairsByDefault`) signs in by pairing first:
/// the code and its QR code show at once and a new code replaces one that
/// runs out, with "Sign in with a password instead" while the server allows
/// passwords.
@MainActor
@Observable
public final class SignInModel {
    private let servers: any ServerRepository
    private let auth: any AuthRepository

    /// Pairing is the way in, as on Apple TV; the password form is the fallback.
    public let pairsByDefault: Bool

    /// Apple TV: the person chose the password form over the code.
    public private(set) var usingPassword = false

    /// iPhone and iPad: the person chose a code from a signed-in device over
    /// the password form ("Use a code from a signed-in device instead").
    public private(set) var usingCode = false

    /// iPhone and iPad: the person chose "Sign in with a passkey": a code
    /// that the server's own page approves, where the passkey works.
    public private(set) var usingPasskey = false

    public var name = "" {
        didSet { if name != oldValue { error = nil } }
    }

    public var password = "" {
        didSet { if password != oldValue { error = nil } }
    }

    public var showPassword = false
    public private(set) var busy = false
    public private(set) var error: String? {
        didSet { if error == nil { errorStatus = nil } }
    }
    /// The HTTP status behind ``error``: 401 a wrong name or password, 429 too many tries; nil without one.
    public private(set) var errorStatus: Int?

    /// The pairing under way while ``codeSignIn``; nil before it starts.
    public private(set) var pairing: PairingState?

    /// Changes whenever a pairing should (re)start: Apple TV's screen runs
    /// ``pair()`` in a task keyed on it, which also stops polling when the
    /// screen goes; the phone's run it here (``followPairing()``).
    public private(set) var pairingRun = 0

    /// The server's page for the code, open in the in-app Safari, where the
    /// person signs in (with a passkey or the password) and approves this
    /// device; nil while it isn't open. The phone's root shows it, not the
    /// card, so the sign-in screens being swapped leaves it open; it closes
    /// once the code is approved, or given up.
    public var serverPage: URL?

    /// The pairing this model runs itself, and the ``pairingRun`` it is for.
    @ObservationIgnored private var follower: (run: Int, task: Task<Void, Never>)?
    @ObservationIgnored private var follows = false

    /// The server refused a password sign-in (403) since it was chosen:
    /// sign-in protection was turned on, so sign in by pairing.
    private var refusedPassword = false

    public init(servers: any ServerRepository, auth: any AuthRepository, pairsByDefault: Bool = false) {
        self.servers = servers
        self.auth = auth
        self.pairsByDefault = pairsByDefault
        approving = nil
        startPairing = { [auth] in auth.pair() }
        signInWithPassword = { [auth] in try await auth.signIn(name: $0, password: $1) }
    }

    /// Approving `account` on this profile of an Apple TV
    /// (``ProfilesRepository``): a code first, as sign-in's, on the
    /// account's own server, with the account's name in the password form.
    /// The server in use stays as it is until the code is approved.
    public init(approving account: DeviceAccount, profiles: any ProfilesRepository, servers: any ServerRepository, auth: any AuthRepository) {
        self.servers = servers
        self.auth = auth
        pairsByDefault = true
        approving = account
        name = account.user.name
        startPairing = { [profiles] in profiles.pair(for: account) }
        signInWithPassword = { [profiles] in try await profiles.signIn(for: account, name: $0, password: $1) }
    }

    /// The account being approved on this profile; nil for a plain sign-in.
    public let approving: DeviceAccount?
    @ObservationIgnored private let startPairing: @MainActor () -> AsyncStream<PairingState>
    @ObservationIgnored private let signInWithPassword: @MainActor (_ name: String, _ password: String) async throws -> User

    /// The server being signed in to, for the card at the top: the one in
    /// use, or the server of the account being approved.
    public var server: Server? { approving?.server ?? servers.current?.server }

    /// The server takes passwords from apps: its sign-in protection is off.
    public var passwordAllowed: Bool { !refusedPassword && server?.turnstile != true }

    /// The server has no accounts yet: its first one (the admin) and its
    /// libraries are made on its web page, so the phone sends the person there
    /// rather than to a form that could only say "Wrong name or password".
    /// Apple TV keeps its code, which the web page approves once that account is made.
    public var setupRequired: Bool { !pairsByDefault && server?.setupRequired == true }

    /// The server's web page, where its first account is made.
    public var setupPage: URL? { setupRequired ? server?.baseURL : nil }

    /// Asking the server again whether it is set up.
    public private(set) var checking = false

    /// Show the pairing code instead of the form: the server wants a browser
    /// check before a password sign-in, or (Apple TV) the password was not asked
    /// for. Not before the server has an account to approve it with.
    public var codeSignIn: Bool {
        !setupRequired && (!passwordAllowed || usingCode || usingPasskey || (pairsByDefault && !usingPassword))
    }

    /// The code is approved on the server's own sign-in page, opened in the
    /// in-app Safari: sign-in protection is on, or the person chose a
    /// passkey. Otherwise a signed-in device approves it (Link a TV).
    public var pairsOnServerPage: Bool { codeSignIn && (!passwordAllowed || usingPasskey) }

    /// "Sign in with a passkey" under the password form: the server says
    /// someone has a passkey at this address. Apple TV keeps its code.
    public var offersPasskey: Bool {
        !pairsByDefault && !setupRequired && passwordAllowed && Passkeys.offered(on: server)
    }

    /// "Sign in with a passkey": a fresh code, approved on the server's
    /// page; the screen runs ``pair()`` keyed on ``pairingRun``.
    public func usePasskey() {
        guard offersPasskey else { return }
        usingPasskey = true
        usingCode = false
        error = nil
        newCode()
    }

    /// "Use a password instead" on the code a passkey sign-in shows.
    public var offersPasswordInstead: Bool { usingPasskey && passwordAllowed }

    /// The pairing card's words: why the server's page, and that a passkey
    /// works there when this address has one. `family` is "iPhone" or "iPad".
    public func serverPageLine(family: String) -> String {
        let passkey = Passkeys.offered(on: server)
        if passwordAllowed {
            return "Sign in on the page that opens, with a passkey or your password. Check that it shows this code, then approve. This \(family) signs in by itself."
        }
        let how = passkey ? "Sign in on the page that opens, with a passkey or your password, check" : "Sign in on the page that opens, check"
        return "This server checks sign-ins with a test only its web page can show. \(how) that it shows this code, and approve. This \(family) then signs in by itself."
    }

    /// "Sign in with a password instead", or "Use a password instead" after
    /// a passkey: the form, while the server allows passwords. The code is
    /// given up: its page closes and its polling stops.
    public func usePassword() {
        guard passwordAllowed else { return }
        usingPassword = true
        usingCode = false
        usingPasskey = false
        pairing = nil
        serverPage = nil
        syncPairing()
    }

    /// "Open the sign-in page": the server's page for the code being waited
    /// on, for this device's own sign-in. It says so (`from=app`), and the
    /// page then signs the in-app Safari out again once it has approved this
    /// device, if it signed in on that visit, so the next person to open it
    /// isn't signed in as this one. Apple TV's code, which another device
    /// opens, is ``PairingCode/linkURL`` as it is.
    public func openServerPage() {
        guard let code = waitingCode else { return }
        serverPage = code.linkURL.appending(queryItems: [URLQueryItem(name: "from", value: "app")])
    }

    /// "Use a pairing code instead" on Apple TV, back to the code; "Use a
    /// code from a signed-in device instead" on iPhone and iPad. A fresh code
    /// either way; the screen runs ``pair()`` keyed on ``pairingRun``.
    public func usePairingCode() {
        guard !setupRequired else { return }
        usingPassword = false
        usingPasskey = false
        if !pairsByDefault { usingCode = true }
        error = nil
        newCode()
    }

    public var canSubmit: Bool {
        !name.trimmingCharacters(in: .whitespaces).isEmpty && !password.isEmpty && !busy && !codeSignIn && !setupRequired
    }

    public func toggleShowPassword() { showPassword.toggle() }

    /// Password sign-in. A wrong password and throttling say so under the
    /// fields; a 403 means sign-in protection came on, so it turns to pairing.
    public func signIn() async {
        guard !busy else { return }
        guard canSubmit else {
            if !codeSignIn && !setupRequired { error = "Enter your name and password." }
            return
        }
        busy = true
        error = nil
        defer { busy = false }
        do {
            _ = try await signInWithPassword(name.trimmingCharacters(in: .whitespaces), password)
            password = ""
            showPassword = false
        } catch is CancellationError {
        } catch {
            if (error as? APIError)?.status == 403 {
                refusedPassword = true
                pairing = nil
                pairingRun += 1
                syncPairing()
            } else {
                self.error = signInMessage(error)
                errorStatus = (error as? APIError)?.status
            }
        }
    }

    /// Asks the server again whether it has an account yet, after the person
    /// made one on its web page; once it has, choosing it again saves that and
    /// the sign-in takes over. `quiet` for the check on coming back to the
    /// app, which says nothing while the server is still waiting.
    public func checkSetup(quiet: Bool = false) async {
        guard setupRequired, !checking, let current = server else { return }
        checking = true
        error = nil
        defer { checking = false }
        do {
            let fresh = try await servers.probe(current.baseURL.absoluteString)
            if fresh.id == current.id && !fresh.setupRequired {
                try await servers.select(fresh)
            } else if !quiet {
                error = "No account on this server yet. Make one on its web page first."
            }
        } catch is CancellationError {
        } catch {
            if !quiet { self.error = connectMessage(error, label: current.name) }
        }
    }

    /// Follows a pairing until it is approved, runs out or fails; cancelling
    /// the calling task stops it. Apple TV runs it from the screen, keyed on
    /// ``pairingRun``; the phone through ``followPairing()``.
    /// On Apple TV a code that runs out is replaced by a new one at once.
    public func pair() async {
        guard codeSignIn else { return }
        repeat {
            pairing = .starting
            for await state in startPairing() {
                pairing = state
                if case .approved = state { serverPage = nil }
            }
        } while pairsByDefault && pairing == .expired && !Task.isCancelled
    }

    /// From now on this model runs the pairing itself: a fresh one each
    /// time ``pairingRun`` changes while ``codeSignIn``, none otherwise,
    /// until ``stopPairing()``. The phone's sign-in screens call it as they
    /// show and when the way in changes: a pairing run in a screen's task
    /// ends with the screen (Change, or Add a server moving between its
    /// sheet and Settings' column as a window is resized), replacing the
    /// code and throwing away an approval on its way. Calling it again for the same run
    /// leaves that pairing as it is.
    public func followPairing() {
        follows = true
        syncPairing()
    }

    /// Stops the pairing this model runs, and closes its page: the form was
    /// forgotten (signed in, or another server chosen).
    public func stopPairing() {
        follows = false
        follower?.task.cancel()
        follower = nil
        // Only when open: the root may ask for another server's form while it draws,
        // and a write, even of nil over nil, tells whatever read the page to draw again.
        if serverPage != nil { serverPage = nil }
    }

    /// Starts the pairing ``pairingRun`` asks for, or stops one no longer wanted.
    private func syncPairing() {
        guard follows else { return }
        let run = codeSignIn ? pairingRun : nil
        guard run != follower?.run else { return }
        follower?.task.cancel()
        follower = run.map { run in (run, Task { [weak self] in await self?.pair() }) }
    }

    /// Starts over with a fresh code (after one ran out or failed, or on
    /// request); the page of the one before closes.
    public func newCode() {
        pairing = nil
        serverPage = nil
        pairingRun += 1
        syncPairing()
    }

    /// The code being waited on, when there is one.
    public var waitingCode: PairingCode? {
        if case .waiting(let code) = pairing { return code }
        return nil
    }

    /// The pairing ended without a sign-in: offer a new code.
    public var pairingEnded: Bool {
        switch pairing {
        case .expired, .failed: true
        default: false
        }
    }

    /// The reason the pairing ended, for the card.
    public var pairingProblem: String? {
        switch pairing {
        case .expired: "The code ran out. Get a new one to sign in."
        case .failed(let message): message.trimmingCharacters(in: .whitespaces).isEmpty ? "Couldn't get a code." : message
        default: nil
        }
    }

    // MARK: Link a TV

    /// What tapping Link a TV did, so the screen can follow up.
    public enum LinkTVFollowUp: Equatable, Sendable {
        /// Signing in now, then Link a TV opens.
        case signingIn
        /// The name is empty: put the cursor there.
        case focusName
        /// Remembered; Link a TV opens once signed in.
        case none
    }

    /// Linking a TV needs a signed-in phone, so Link a TV is remembered on the
    /// navigator (Settings › Link a TV opens after sign-in) and signs in when
    /// the form is filled in.
    public func linkTV(navigator: Navigator) async -> LinkTVFollowUp {
        if navigator.pendingLinkTV == nil { navigator.queueLinkTV(code: nil) }
        if codeSignIn { return .none }
        if canSubmit {
            await signIn()
            return .signingIn
        }
        return name.trimmingCharacters(in: .whitespaces).isEmpty ? .focusName : .none
    }

    /// The Link a TV row's line, from whether one is waiting for the sign-in.
    public func linkTVSubtitle(navigator: Navigator) -> String {
        let pending = navigator.pendingLinkTV
        return linkTVRowSubtitle(pending: pending != nil, code: pending?.code, codeSignIn: codeSignIn)
    }
}

/// A Link a TV waiting for the sign-in, with the TV's code if a link brought one.
public struct PendingLinkTV: Hashable, Sendable {
    public var code: String?
}

extension Navigator {
    /// A Link a TV waiting for the sign-in (from the sign-in screen's row or a
    /// watchmymedia://link opened before signing in): Settings › Link a TV is
    /// what the tabs show first. Nil when none is waiting.
    public var pendingLinkTV: PendingLinkTV? {
        guard tab == .settings, case .linkTV(let code) = path(for: .settings).last else { return nil }
        return PendingLinkTV(code: code)
    }

    /// Opens Settings › Link a TV, now or (before sign-in) once the tabs show.
    public func queueLinkTV(code: String?) {
        tab = .settings
        setPath([.linkTV(code: code)], for: .settings)
    }
}

/// A sign-in form kept above the screens that show it, as the server switch
/// is: Change goes back to the address, and choosing the same server again
/// finds what was typed still there.
/// One per server; ``forget()`` on a sign-in
/// or sign-out, so the next starts afresh.
@MainActor
public final class SignInForm {
    private var held: (serverID: String?, model: SignInModel)?
    /// The name a link gave, until the form for its server is made.
    private var linked: (serverID: String, name: String)?

    public init() {}

    /// The person said yes to a link that names them on `serverID`: the
    /// form for that server starts afresh, with `name` in it. With no name
    /// it is as it was left.
    public func fill(_ name: String?, for serverID: String) {
        guard let name else { return }
        if held?.serverID == serverID { forget() }
        linked = (serverID, name)
    }

    /// The form for the server in use, the same one each time it is asked
    /// for. Another server's form stops the last one's pairing.
    public func model(servers: any ServerRepository, auth: any AuthRepository) -> SignInModel {
        let serverID = servers.current?.server.id
        if let held, held.serverID == serverID { return held.model }
        held?.model.stopPairing()
        let model = SignInModel(servers: servers, auth: auth)
        if let linked, linked.serverID == serverID {
            model.name = linked.name
            self.linked = nil
        }
        held = (serverID, model)
        return model
    }

    /// The form being kept, if there is one; the root shows its server page.
    public var current: SignInModel? { held?.model }

    public func forget() {
        held?.model.stopPairing()
        held = nil
        linked = nil
    }
}
