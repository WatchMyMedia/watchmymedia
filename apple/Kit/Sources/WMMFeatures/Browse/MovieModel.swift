import Foundation
import Observation
import WMMModel

/// A movie with its versions, how each would play on this
/// device (``PlaybackControllerFactory/plans(fileIDs:)``), and the selected
/// version's tracks. Play and Resume play the selected version (the first
/// unless another was picked); each version's Play this plays that one. The
/// page ends with its related titles (``RelatedRows``): the
/// movie's collection and More like this, asked for once the movie is in.
@MainActor
@Observable
public final class MovieModel {
    public let movieID: Int
    public private(set) var state: Loadable<MovieDetail> = .loading
    /// By file ID; empty until known, and when the server cannot say.
    public private(set) var plans: [Int: PlaybackPlan] = [:]
    public private(set) var selectedVersionID: Int?
    /// The sound and subtitles chosen before playing (Apple TV's More), for
    /// the selected version; choosing another version forgets them.
    public private(set) var tracks = TrackChoice()
    /// A mark is on its way to the server.
    public private(set) var busy = false
    public var message: String?
    /// YouTube's player for the movie's YouTube trailers, while it is open (iPhone and iPad).
    public var trailerPlayer: TrailerPlayerModel?
    /// Apple TV's code to scan for a YouTube trailer, while it shows.
    public var trailerCode: YouTubeTrailer?
    /// The rows at the end of the page: the collection, then More like this.
    public let related: RelatedRows
    /// The movie's copies on every server signed in to, once it has loaded
    /// with a TMDB id; nil with one server (``OneCardContext``).
    public private(set) var copies: TitleCopiesModel?
    @ObservationIgnored private let oneCard: OneCardContext?

    @ObservationIgnored private let library: any LibraryRepository
    @ObservationIgnored private let playback: any PlaybackControllerFactory
    @ObservationIgnored private let navigator: Navigator
    @ObservationIgnored private let device: String
    @ObservationIgnored private let downloads: (any DownloadRepository)?
    @ObservationIgnored private let changes: ScreenChanges
    @ObservationIgnored private let loads = LoadController<MovieDetail>()

    /// `device` names this device in how a version would play: "this phone", "this TV".
    /// With `downloads`, a downloaded movie's page opens with no server, and its marks wait for one.
    /// With `oneCard`, the page offers the movie's copies on other servers too.
    public init(library: any LibraryRepository, playback: any PlaybackControllerFactory, navigator: Navigator, movieID: Int, device: String = "this phone",
                downloads: (any DownloadRepository)? = nil, oneCard: OneCardContext? = nil, now: @escaping @MainActor () -> Date = { Date() }) {
        self.oneCard = oneCard
        changes = ScreenChanges(now: now)
        self.library = library
        self.playback = playback
        self.navigator = navigator
        self.movieID = movieID
        self.device = device
        self.downloads = downloads
        related = RelatedRows(.movie(id: movieID), library: library)
    }

    /// This movie's finished download, of any version.
    private var held: OfflineDownload? {
        downloads?.downloads.first { $0.item.movieID == movieID && $0.downloaded }
    }

    /// The page comes from the download: the server can't be reached.
    public private(set) var offline = false

    public var movie: MovieDetail? { state.value }

    public var selectedVersion: MediaVersion? {
        guard let movie else { return nil }
        return MediaVersion.playing(movie.versions, chosen: selectedVersionID)
    }

    public var watched: Bool { movie?.watched ?? false }

    /// Resume rather than Play: a place here, or on another server's copy.
    public var resumable: Bool { (movie?.resumable ?? false) || copies?.resumeMs != nil }

    /// "Resume · 1 h 12 min left" or "Play"; "Resume from 1:06:12, from
    /// Cabin" when the place is on another server's copy, which plays.
    public var playLabel: String {
        if let copies, let from = copies.resumeFrom, let ms = copies.resumeMs { return "Resume from \(formatClock(ms: ms)), \(from)" }
        return WMMFeatures.playLabel(movie?.watch)
    }

    /// Several servers have it: Play plays the chosen copy, and the chooser shows.
    public var offersCopies: Bool { copies?.onSeveralServers == true }

    public var watchToggleLabel: String { WMMFeatures.watchToggleLabel(watched: watched) }

    /// How a version would play here, or its file name while that is not known.
    public func planLine(for version: MediaVersion) -> String {
        plans[version.fileID]?.versionLine(on: device) ?? version.label
    }

    public func isDefault(_ version: MediaVersion) -> Bool { movie?.versions.first?.id == version.id }

    /// The trailer Trailer plays: the first the server lists. Nil hides the
    /// button, as on servers before API level 20, which list none.
    public var trailer: MovieTrailer? { movie?.trailer }

    /// Every trailer the server lists, best first: with two or more Apple
    /// TV's Trailer opens a list of them, each named, with what it is and
    /// where it plays.
    public var trailers: [MovieTrailer] { movie?.trailers ?? [] }

    /// The rows at the end of the page, in order; none from a download, with no server.
    public var relatedRows: [ScreenRow] { offline ? [] : related.rows }

    /// Along the bottom of Apple TV's first screen while the shelves wait
    /// below it: their names, "Carrow Coast
    /// Collection · More like this"; nil with none.
    public var relatedLine: String? {
        relatedRows.isEmpty ? nil : relatedRows.map(\.title).joined(separator: " · ")
    }

    /// What Apple TV says under its button row while Trailer has the focus;
    /// nil for a trailer file, which plays here.
    public func trailerHint(youTubeApp: Bool) -> String? {
        guard trailer?.youTube != nil else { return nil }
        return youTubeApp ? "Opens the YouTube app" : "Shows a code to scan with your phone"
    }

    // MARK: Loading

    /// Loads the movie and its plans, then reloads quietly whenever it is
    /// marked or its library changes, until cancelled. Coming back to the page
    /// loads nothing unless that happened meanwhile (``ScreenChanges``).
    public func run() async {
        await changes.run(
            subscribe: { library.libraryChanges() },
            hasContent: state.value != nil,
            load: { quiet in await load(quiet: quiet) },
            apply: { changes in
                // A related title marked elsewhere: its card is asked for again, with the page or alone.
                let related = changes.contains { self.related.touches($0) }
                if related { self.related.expire() }
                if changes.contains(where: affects) {
                    await load(quiet: true)
                } else if related {
                    await self.related.load()
                }
            }
        )
    }

    /// Whether `change` can touch this movie.
    private func affects(_ change: LibraryChange) -> Bool {
        switch change {
        case .watched(.movie, let ids, _): ids.contains(movieID)
        case .watched(.episode, _, _), .markedShow, .scan: false
        // Its scores line, which the event doesn't say is this movie's.
        case .scores: true
        case .library, .unknown: change.touches(library: movie?.libraryID)
        }
    }

    public func retry() async {
        await load(quiet: false)
        changes.loaded()
    }

    /// Pull to refresh: keeps the page as it is, and says why if it fails.
    /// The related titles are asked for again.
    public func refresh() async {
        related.expire()
        await load(quiet: true)
        changes.loaded()
    }

    // MARK: Taps

    /// A related title's card: its page, over this one, so Back comes back here.
    public func open(_ item: BrowseItem) {
        _ = navigator.open(item, on: library)
    }

    /// A related title's long press: Mark watched or unwatched, with its note.
    public func setWatched(_ target: WatchTarget, _ watched: Bool) async {
        message = await markWatched(target, watched, in: library)
    }

    /// Shows a version's tracks, and makes it the one Play plays.
    public func select(_ version: MediaVersion) {
        if version.id != selectedVersion?.id { tracks = TrackChoice() }
        selectedVersionID = version.id
        if let copy = copies?.here.first(where: { $0.version.fileID == version.fileID }) { copies?.choose(copy) }
    }

    /// Chooses another server's copy, or one of the page's, for Play: kept
    /// for this title on this device.
    public func choose(_ copy: TitleCopy) {
        guard let copies else { return }
        if copies.here.contains(copy) {
            if copy.version.id != selectedVersion?.id { tracks = TrackChoice() }
            selectedVersionID = copy.version.id
        }
        copies.choose(copy)
    }

    /// Plays a copy at once (Versions' Play this), resuming at the latest place on any server.
    public func play(_ copy: TitleCopy) {
        guard let base = movie?.playRequest(version: selectedVersion), let request = copies?.request(base, copy: copy) else { return }
        navigator.play(request)
    }

    /// The sound Play starts with, of the selected version; nil is the file's default.
    public func chooseAudio(_ index: Int?) {
        tracks.audioIndex = index
    }

    /// The subtitles Play starts with: off, a track, or nil for the person's languages.
    public func chooseSubtitle(_ subtitle: TrackChoice.Subtitle?) {
        tracks.subtitle = subtitle
    }

    /// Plays the selected version, with the sound and subtitles chosen: resumes, or plays from 0:00 with `fromStart`.
    public func play(fromStart: Bool = false) {
        guard let request = movie?.playRequest(version: selectedVersion, fromStart: fromStart) else { return }
        if let copies, let chosen = copies.chosen, let other = copies.request(request, copy: chosen, fromStart: fromStart) {
            // The tracks chosen are the page's version's: they go with it alone.
            navigator.play(copies.here.contains(chosen) && chosen.version.id == selectedVersion?.id ? tracks.applied(to: other) : other)
            return
        }
        navigator.play(tracks.applied(to: request.on(library.serverScope)))
    }

    /// A version's Play this: that file, resuming.
    public func play(_ version: MediaVersion) {
        if let copy = copies?.here.first(where: { $0.version.fileID == version.fileID }) { return play(copy) }
        guard let request = movie?.playRequest(version: version) else { return }
        navigator.play(request.on(library.serverScope))
    }

    /// Trailer. A trailer file plays in our player
    /// from its start. A YouTube trailer opens YouTube's player in the app
    /// (`trailerPlayer`) on iPhone and iPad. On Apple TV, which passes
    /// `openApp`, it goes to the YouTube app when `openApp` opens its link,
    /// else to a code to scan (`trailerCode`).
    public func playTrailer(_ chosen: MovieTrailer? = nil, openApp: ((URL) -> Bool)? = nil) {
        guard let movie, let trailer = chosen ?? movie.trailer else { return }
        switch trailer.source {
        case .file(let fileID):
            navigator.play(movie.trailerRequest(fileID: fileID, name: trailer.name).on(library.serverScope))
        case .youTube(let youTube):
            if let openApp {
                if !openApp(youTube.appURL) { trailerCode = youTube }
            } else {
                trailerPlayer = TrailerPlayerModel(movieTitle: movie.title, trailers: movie.youTubeTrailers)
            }
        }
    }

    public func setWatched(_ watched: Bool) async {
        guard !busy else { return }
        busy = true
        // The mark's own notice reloads the page (``run()``).
        let note = await markWatched(.movie(id: movieID), watched, in: library, offline: {
            // No server: the mark waits with the download, by when it was made.
            guard let held else { return false }
            downloads?.mark(fileID: held.fileID, watched: watched)
            if offline, let detail = self.held?.movieDetail() { state = .loaded(detail) }
            return true
        })
        busy = false
        message = note
    }

    /// The page from the download again, after a play or a mark made here with no server.
    public func refreshOffline() {
        guard offline, let detail = held?.movieDetail(), detail != state.value else { return }
        state = .loaded(detail)
    }

    // MARK: Internals

    /// The page's copies, and the other servers asked once for theirs.
    private func updateCopies(_ movie: MovieDetail) {
        guard let oneCard, oneCard.applies, let tmdb = movie.tmdbID else { return }
        let copies = self.copies ?? TitleCopiesModel(services: oneCard.services, subject: .movie(tmdbID: tmdb), choices: oneCard.choices)
        self.copies = copies
        if let server = copies.pageServer { copies.setHere(TitleCopiesModel.copies(of: movie, on: server)) }
        if selectedVersionID == nil, let chosen = copies.chosen, copies.here.contains(chosen) { selectedVersionID = chosen.version.id }
        Task { await copies.load() }
    }

    /// A load still running when another starts is cancelled.
    func load(quiet: Bool) async {
        await loads.run { [weak self] load in await self?.fetch(load, quiet: quiet) }
    }

    private func fetch(_ load: LoadController<MovieDetail>.Load, quiet: Bool) async {
        loads.begin(&state, quiet: quiet)
        guard var result = await loads.fetch(load, { try await self.library.movie(id: self.movieID) }) else { return }
        if case .failed = result, let detail = held?.movieDetail() {
            // No server, but the movie is here: its page from the download.
            offline = true
            state = .loaded(detail)
            return
        }
        offline = false
        if let text = loads.quietFailure(result, quiet: quiet, over: state) {
            message = text
            return
        }
        if var movie = result.value, let held, held.watch != nil, movie.versions.contains(where: { $0.fileID == held.fileID }) {
            // Online, a downloaded movie resumes from what this device last heard, as it plays from the copy.
            movie.watch = held.watch
            result = .loaded(movie)
        }
        state = result
        guard let movie = result.value else { return }
        if let selectedVersionID, !movie.versions.contains(where: { $0.id == selectedVersionID }) { self.selectedVersionID = nil }
        updateCopies(movie)
        // Asked beside the plans, with the page already drawn; neither can fail the page.
        async let rows: Void = related.load()
        // A version list without the play mode is still right, so this cannot fail the page.
        let found = await playback.plans(fileIDs: movie.versions.map(\.fileID))
        if loads.isCurrent(load) { plans = found }
        await rows
    }
}
