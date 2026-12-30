import Foundation
import Observation
import WMMModel

/// The one sheet for deleting several movies or episodes: what goes, each
/// app's block with no choice of app, the choices once for all, the titles
/// under a disclosure, and the password again away from home. Delete
/// starts the server's background run and the sheet closes.
@MainActor
@Observable
public final class BulkDeleteModel: Identifiable {
    public let id = UUID()
    public let titles: [SelectedTitle]
    public private(set) var state: Loadable<BulkDeletePreview> = .loading
    public private(set) var deleting = false
    /// Keep the movies and shows in Radarr and Sonarr, unmonitored.
    public var keep = false
    /// Don't add them again from import lists (only with Remove).
    public var exclude = false
    /// The password, asked again away from home.
    public var password = ""
    /// Away from home, or the server said so: the password step shows.
    public private(set) var asksPassword: Bool
    public var message: String?
    /// The titles listed under the disclosure.
    public var showsTitles = false
    public var showsKept = false
    /// Runs once the run starts: the page closes the sheet and the mode.
    @ObservationIgnored public var onStarted: (@MainActor (BulkDeleteRun) -> Void)?

    @ObservationIgnored private let bulk: any BulkRepository
    public let account: String?
    /// Ticked titles on another server, which this delete leaves out.
    public let leftOut: Int

    public init(bulk: any BulkRepository, titles: [SelectedTitle], away: Bool, account: String?, leftOut: Int = 0) {
        self.bulk = bulk
        self.titles = titles
        self.asksPassword = away
        self.account = account
        self.leftOut = leftOut
    }

    /// "1 on another server isn’t included.", under the files line.
    public var leftOutLine: String? { BulkWords.leftOut(leftOut) }

    public func load() async {
        state = .loading
        do {
            let preview = try await bulk.previewDelete(titles.bulkTitles)
            keep = preview.keep
            exclude = preview.exclude
            state = .loaded(preview)
        } catch {
            state = .failed(error.displayMessage)
        }
    }

    // MARK: What it says

    /// Every episode ticked is one show's: the title names it.
    private var show: String? {
        let shows = Set(titles.compactMap(\.showTitle))
        return titles.allSatisfy { $0.kind == .episode } && shows.count == 1 ? shows.first : nil
    }

    public var episodesOnly: Bool { titles.allSatisfy { $0.kind == .episode } }

    private var going: (movies: Int, shows: Int, episodes: Int) {
        guard let preview = state.value else {
            return (titles.count { $0.kind == .movie }, 0, titles.count { $0.kind == .episode })
        }
        return BulkWords.going(preview, titles: titles)
    }

    private var goingCount: Int { going.movies + going.shows + going.episodes }

    public var title: String { BulkWords.deleteTitle(going, show: show) }
    public var button: String { BulkWords.deleteButton(going) }
    public var disclosure: String { BulkWords.disclosure((titles.count { $0.kind == .movie }, 0, titles.count { $0.kind == .episode })) }
    public var listed: [String] { BulkWords.listed(titles) }

    public var filesLine: String? {
        state.value.map { BulkWords.files($0, selected: titles.count, going: goingCount) }
    }

    /// Each app that answered, with its heading, what it does and where the files go.
    public struct AppBlock: Hashable, Identifiable, Sendable {
        public var id: String { heading }
        public var heading: String
        public var does: String
        public var bin: String
        public var forGood: Bool
    }

    public var apps: [AppBlock] {
        guard let preview = state.value else { return [] }
        return BulkWords.answering(preview).map { app in
            let bin = BulkWords.bin(app)
            return AppBlock(heading: BulkWords.app(app, episodes: episodesOnly), does: BulkWords.appDoes(app, episodes: episodesOnly, keep: keep), bin: bin.text, forGood: bin.forGood)
        }
    }

    public var warnings: [String] { state.value.map { BulkWords.goesAlong($0, keep: keep) } ?? [] }
    public var seerrLine: String? { BulkWords.seerr(state.value?.seerr, episodes: episodesOnly) }

    /// "3 of the 12 aren’t managed by Radarr or Sonarr, so they stay.", with the titles under it.
    public var keptLine: String? {
        guard let preview = state.value, !preview.kept.isEmpty else { return nil }
        // A show's episodes that stay count as each episode ticked.
        let keptShows = Set(preview.kept.filter { $0.type == .episodes }.compactMap(\.id))
        let kept = preview.kept.count { $0.type != .episodes } + titles.count { $0.kind == .episode && $0.showID.map(keptShows.contains) == true }
        return BulkWords.stays(kept, of: titles.count)
    }

    public var keptTitles: [String] { state.value?.kept.map(\.title) ?? [] }

    /// Movies and shows go from Radarr and Sonarr, or stay there unmonitored: episodes have no such choice.
    public var asksKeep: Bool { !episodesOnly && state.value.map { !BulkWords.answering($0).isEmpty } == true }

    /// "Don’t add them again from import lists", only with Remove.
    public var asksExclude: Bool { asksKeep && !keep }

    public var passwordLabel: String { BulkWords.passwordFor(account ?? "your account") }

    /// Another delete runs on the server: this one waits for it.
    public var runningElsewhere: Bool { state.value?.running == true }

    public var canDelete: Bool {
        guard let preview = state.value, !deleting, !preview.running, preview.files > 0 || preview.recordedFiles > 0 else { return false }
        return !asksPassword || !password.isEmpty
    }

    // MARK: Delete

    public func confirm() async {
        guard canDelete else { return }
        deleting = true
        message = nil
        defer { deleting = false }
        do {
            if asksPassword { try await bulk.confirmPassword(password) }
            let run = try await bulk.startDelete(titles.bulkTitles, choices: BulkDeleteChoices(keep: keep, exclude: !keep && exclude))
            onStarted?(run)
        } catch let error as APIError where error.wantsPassword {
            // The server wants it again: away, or the last one is over ten minutes old.
            asksPassword = true
            password = ""
            message = BulkWords.away
        } catch let error as APIError where error.status == 401 && asksPassword {
            password = ""
            message = "That password is wrong."
        } catch let error as APIError where error.problemType == BulkProblem.deleteRunning {
            message = "Another delete is running. Try again when it ends."
        } catch {
            message = error.displayMessage
        }
    }
}

/// The delete of several running on the server, for every page: its line
/// above the tabs while it runs, and once one started here ends, until it
/// is dismissed. It follows the server's delete events.
@MainActor
@Observable
public final class BulkDeleteRuns {
    public private(set) var run: BulkDeleteRun?
    @ObservationIgnored private var startedHere: Set<String> = []
    /// Observed: dismissing the line has to redraw it.
    private var dismissed: Set<String> = []
    @ObservationIgnored private let bulk: @MainActor () -> any BulkRepository
    public private(set) var stopping = false
    public var message: String?

    /// `bulk` is asked each time, so a switch of server follows the one in use.
    public init(bulk: @escaping @MainActor () -> any BulkRepository) {
        self.bulk = bulk
    }

    /// Whether the line shows: while a run goes, and once one started here has ended.
    public var shown: BulkDeleteRun? {
        guard let run, !dismissed.contains(run.id) else { return nil }
        if !run.isOver { return run }
        return startedHere.contains(run.id) ? run : nil
    }

    public var line: String? { shown.map(BulkWords.run) }
    public var leftLines: [String] { shown.flatMap { $0.isOver ? BulkWords.runLeft($0) : nil } ?? [] }
    public var progress: Double? {
        // One show is one title: no bar that sits empty until it's done.
        guard let run = shown, !run.isOver, run.titles > 0, !BulkWords.oneShow(run) else { return nil }
        return Double(run.done) / Double(run.titles)
    }

    /// Starts following the server's runs; the screen's task cancels it.
    public func follow() async {
        guard bulk().available else { return }
        await refresh()
        for await _ in bulk().deleteChanges() {
            await refresh()
        }
    }

    public func refresh() async {
        guard bulk().available, let latest = try? await bulk().deleteRun() else { return }
        run = latest
        if latest.isOver { stopping = false }
    }

    /// A run this device started.
    public func started(_ run: BulkDeleteRun) {
        startedHere.insert(run.id)
        dismissed.remove(run.id)
        self.run = run
    }

    /// Stop: the run ends after the title in hand.
    public func stop() async {
        stopping = true
        do {
            if let latest = try await bulk().stopDelete() { run = latest }
        } catch {
            stopping = false
            message = error.displayMessage
        }
    }

    public func dismiss() {
        if let run { dismissed.insert(run.id) }
    }
}
