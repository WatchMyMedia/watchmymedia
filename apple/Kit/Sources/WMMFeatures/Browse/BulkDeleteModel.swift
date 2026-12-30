import Foundation
import Observation
import WMMModel

/// The one sheet for deleting several movies or episodes: what goes, each
/// app's block with no choice of app, what stays and why, the choices once
/// for all, the titles under a disclosure, and the password again away from
/// home. Delete starts the server's background run, which keeps to the
/// preview the sheet showed, and the sheet closes. When nothing can go the
/// sheet says why and asks nothing.
@MainActor
@Observable
public final class BulkDeleteModel: Identifiable {
    public let id = UUID()
    public let titles: [SelectedTitle]
    public private(set) var state: Loadable<BulkDeletePreview> = .loading
    public private(set) var deleting = false
    /// Checking again while the last preview stays in view: Delete waits.
    public private(set) var checking = false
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
    public var showsLeftOut = false
    /// Runs once the run starts: the page closes the sheet and the mode.
    @ObservationIgnored public var onStarted: (@MainActor (BulkDeleteRun) -> Void)?

    @ObservationIgnored private let bulk: any BulkRepository
    /// The choices take the server's defaults once: checking again keeps what was chosen.
    @ObservationIgnored private var chose = false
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
        await check()
    }

    /// Previews the selection, and keeps the preview's check for Delete.
    private func check() async {
        do {
            let preview = try await bulk.previewDelete(titles.bulkTitles)
            if !chose {
                keep = preview.keep
                exclude = preview.exclude
                chose = true
            }
            state = .loaded(preview)
        } catch {
            state = .failed(error.displayMessage)
        }
    }

    /// Checks again with the last preview in view, then says `why`: Delete
    /// stays off until the new preview is here, and keeps to it.
    private func checkAgain(_ why: String) async {
        checking = true
        await check()
        checking = false
        if state.value != nil { message = why }
    }

    // MARK: What it says

    /// Every episode ticked is one show's: the title names it.
    private var show: String? {
        let shows = Set(titles.compactMap(\.showTitle))
        return titles.allSatisfy { $0.kind == .episode } && shows.count == 1 ? shows.first : nil
    }

    private var ticked: (movies: Int, shows: Int, episodes: Int) {
        (titles.count { $0.kind == .movie }, titles.count { $0.kind == .show }, titles.count { $0.kind == .episode })
    }

    /// What goes: neither the titles no app manages nor those an app that didn't answer holds.
    private var going: (movies: Int, shows: Int, episodes: Int) {
        guard let preview = state.value else { return ticked }
        return BulkWords.going(preview, titles: titles)
    }

    private var goingCount: Int { going.movies + going.shows + going.episodes }

    /// The titles ticked that go, for the disclosure and Seerr's line.
    private var goingTitles: [SelectedTitle] { state.value.map { BulkWords.goingTitles($0, titles: titles) } ?? titles }

    /// The preview is here and none of what is ticked can go: the sheet says
    /// why, and its only button is OK.
    public var nothingGoes: Bool { state.value != nil && goingCount == 0 }

    /// Only episodes go: their apps delete files, with no choice of keeping the show.
    public var episodesOnly: Bool {
        state.value == nil ? titles.allSatisfy { $0.kind == .episode } : going.movies == 0 && going.shows == 0
    }

    public var title: String { nothingGoes ? BulkWords.nothingTitle(ticked, show: show) : BulkWords.deleteTitle(going, show: show) }
    public var button: String { BulkWords.deleteButton(going) }
    public var disclosure: String { BulkWords.disclosure(going) }
    public var listed: [String] { BulkWords.listed(goingTitles) }

    public var filesLine: String? {
        guard !nothingGoes else { return nil }
        return state.value.map { BulkWords.files($0, selected: titles.count, going: goingCount) }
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
            let bin = BulkWords.bin(app, one: BulkWords.appOne(app, episodes: episodesOnly))
            return AppBlock(heading: BulkWords.app(app, episodes: episodesOnly), does: BulkWords.appDoes(app, episodes: episodesOnly, keep: keep), bin: bin.text, forGood: bin.forGood)
        }
    }

    public var warnings: [String] { state.value.map { BulkWords.goesAlong($0, keep: keep) } ?? [] }

    /// What Seerr is told, for the shows and movies that go.
    public var seerrLine: String? {
        guard let preview = state.value, !BulkWords.answering(preview).isEmpty else { return nil }
        let going = goingTitles
        let shows = Set(going.filter { $0.kind == .episode }.compactMap(\.showID)).count
        let told = going.count { $0.kind != .episode } + shows
        return BulkWords.seerr(preview.seerr, episodes: episodesOnly, shows: shows, titles: told)
    }

    /// How many of the titles ticked no app manages: a show's episodes that
    /// stay count as each episode ticked.
    private var keptCount: Int {
        guard let preview = state.value else { return 0 }
        let keptShows = Set(preview.kept.filter { $0.type == .episodes }.compactMap(\.id))
        return preview.kept.count { $0.type != .episodes } + titles.count { $0.kind == .episode && $0.showID.map(keptShows.contains) == true }
    }

    /// "3 of the 12 aren’t managed by Radarr or Sonarr, so they stay.", with the titles under it.
    public var keptLine: String? {
        guard let preview = state.value, !preview.kept.isEmpty else { return nil }
        return BulkWords.stays(keptCount, of: titles.count)
    }

    public var keptTitles: [String] { state.value?.kept.map(\.title) ?? [] }
    public var keptDisclosure: String { BulkWords.keptDisclosure(keptTitles.count) }

    /// Each Radarr or Sonarr that couldn't say what it would do, and the titles it leaves out.
    public var leftOutLines: [String] { state.value.map(BulkWords.leftOutLines) ?? [] }
    public var leftOutTitles: [String] { state.value?.leftOut.map(\.title) ?? [] }
    public var leftOutDisclosure: String { BulkWords.leftOutDisclosure(leftOutTitles.count) }

    /// Why nothing can go: those no app manages, then those left out.
    public var nothingLines: [String] {
        guard nothingGoes else { return [] }
        let why = (keptLine.map { [$0] } ?? []) + leftOutLines
        return why.isEmpty ? [BulkWords.stays(titles.count, of: titles.count)] : why
    }

    /// Movies and shows go from Radarr and Sonarr, or stay there unmonitored: episodes have no such choice.
    public var asksKeep: Bool { !nothingGoes && !episodesOnly && state.value.map { !BulkWords.answering($0).isEmpty } == true }

    /// "Don’t add them again from import lists", only with Remove.
    public var asksExclude: Bool { asksKeep && !keep }

    public var passwordLabel: String { BulkWords.passwordFor(account ?? "your account") }

    /// Another delete runs on the server: this one waits for it.
    public var runningElsewhere: Bool { state.value?.running == true }

    public var canDelete: Bool {
        guard let preview = state.value, !deleting, !checking, !preview.running, goingCount > 0 else { return false }
        return !asksPassword || !password.isEmpty
    }

    // MARK: Delete

    public func confirm() async {
        guard canDelete, let preview = state.value else { return }
        deleting = true
        message = nil
        defer { deleting = false }
        do {
            if asksPassword { try await bulk.confirmPassword(password) }
            // The check names the preview this sheet shows, which the run keeps to.
            let run = try await bulk.startDelete(titles.bulkTitles, choices: BulkDeleteChoices(keep: keep, exclude: !keep && exclude), check: preview.check)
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
        } catch let error as APIError where error.deleteUnchecked {
            // The server has no record of the check this sheet showed (it
            // restarted, or the check is old): check again, and show what that says first.
            await checkAgain(BulkWords.checkedAgain)
        } catch let error as APIError where error.deleteNothing {
            await checkAgain(BulkWords.nothingStarted)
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
