import Foundation

/// A title ticked on a page, with what the actions need to know of it.
public struct SelectedTitle: Hashable, Sendable, Identifiable {
    public enum Kind: String, Hashable, Sendable { case movie, show, episode }

    public var kind: Kind
    /// The title's id on its server.
    public var id: Int
    public var title: String
    public var year: Int?
    public var posterPath: String?
    public var tmdbID: Int?
    public var watched: Bool
    /// Started and not finished: Remove from Continue watching applies.
    public var partway: Bool
    /// An episode's show, season and number.
    public var showID: Int?
    public var showTitle: String?
    public var season: Int?
    public var number: Int?
    /// A movie's or episode's file, for Download; nil when it has none here.
    public var fileID: Int?
    /// The server the title is on; nil for the server in use.
    public var server: String?

    public init(kind: Kind, id: Int, title: String, year: Int? = nil, posterPath: String? = nil, tmdbID: Int? = nil, watched: Bool = false, partway: Bool = false,
                showID: Int? = nil, showTitle: String? = nil, season: Int? = nil, number: Int? = nil, fileID: Int? = nil, server: String? = nil) {
        self.kind = kind
        self.id = id
        self.title = title
        self.year = year
        self.posterPath = posterPath
        self.tmdbID = tmdbID
        self.watched = watched
        self.partway = partway
        self.showID = showID
        self.showTitle = showTitle
        self.season = season
        self.number = number
        self.fileID = fileID
        self.server = server
    }

    /// The title from a card, `server` nil when it is the server in use's.
    public init(_ item: BrowseItem, inUse: Bool) {
        self.init(kind: item.kind == .movie ? .movie : .show, id: item.id, title: item.title, year: item.year, posterPath: item.posterPath, tmdbID: item.tmdbID,
                  watched: item.watched, partway: item.kind == .movie && (item.progress ?? 0) > 0 && !item.watched, server: inUse ? nil : item.server ?? "other")
    }

    /// An episode of a season's list.
    public init(_ episode: EpisodeDetail, showID: Int, showTitle: String) {
        self.init(kind: .episode, id: episode.id, title: episode.title, showID: showID, showTitle: showTitle, season: episode.season, number: episode.number,
                  fileID: episode.fileID)
        watched = episode.watched
        partway = episode.watch.map { !$0.completed && $0.positionMs > 0 } ?? false
    }

    /// What a watchlist keeps of it; nil for an episode or a title TMDB doesn't know.
    public var watchlistTitle: WatchlistTitle? {
        guard kind != .episode, let tmdbID else { return nil }
        return WatchlistTitle(key: WatchlistKey(mediaType: kind == .movie ? .movie : .tv, tmdbID: tmdbID), title: title, year: year, posterPath: posterPath)
    }
}

/// What the actions offer for what is ticked: each only when it applies to
/// at least one of them, and only for the server in use's titles.
public struct BulkOffers: Hashable, Sendable {
    /// Mark unwatched when everything ticked is watched, else Mark watched.
    public var markWatched: Bool
    public var watchlist: Bool
    /// A movie or an episode partway through.
    public var removeFromContinue: Bool
    /// A movie (a card doesn't carry its file: Download fetches it) or an
    /// episode with a file, where this device downloads.
    public var download: Bool
    /// Admins, for movies and episodes: shows are deleted a season at a time on their pages.
    public var delete: Bool

    public init(_ titles: [SelectedTitle], admin: Bool, downloads: Bool) {
        markWatched = !titles.allSatisfy(\.watched)
        watchlist = titles.contains { $0.watchlistTitle != nil }
        removeFromContinue = titles.contains { $0.kind != .show && $0.partway }
        download = downloads && titles.contains { $0.kind == .movie || ($0.kind == .episode && $0.fileID != nil) }
        delete = admin && titles.contains { $0.kind != .show }
    }
}

extension Array where Element == SelectedTitle {
    /// The ids a bulk call takes, by kind, in the order ticked: the server in use's only.
    public var bulkTitles: BulkTitles {
        let here = filter { $0.server == nil }
        return BulkTitles(movies: here.filter { $0.kind == .movie }.map(\.id), shows: here.filter { $0.kind == .show }.map(\.id),
                          episodes: here.filter { $0.kind == .episode }.map(\.id))
    }
}

/// What a selection and its actions say, the same on every app.
public enum BulkWords {
    /// "3 selected".
    public static func selected(_ n: Int) -> String { "\(formatCount(n)) selected" }

    /// What a full selection says when something more is asked for.
    public static let full = "500 is the most at once"

    /// "14 selected in 2 seasons", for the episodes sheet; one season says none.
    public static func selected(_ n: Int, seasons: Int) -> String {
        seasons > 1 ? "\(selected(n)) in \(plural(seasons, "season"))" : selected(n)
    }

    /// "Select all of Season 2", "Select all of Specials".
    public static func selectAll(season: Int) -> String { "Select all of \(seasonName(season))" }
    public static func deselectAll(season: Int) -> String { "Deselect all of \(seasonName(season))" }

    /// "6 of 10", what a season's tab and Select all say is ticked.
    public static func of(_ n: Int, _ total: Int) -> String { "\(formatCount(n)) of \(formatCount(total))" }

    public static func seasonName(_ number: Int) -> String { number == 0 ? "Specials" : "Season \(number)" }

    /// What a selection is: "3 movies", "14 episodes", "2 shows", or "5 titles" for a mix.
    public static func titles(movies: Int, shows: Int, episodes: Int) -> String {
        let kinds = [movies, shows, episodes].filter { $0 > 0 }.count
        if kinds > 1 { return plural(movies + shows + episodes, "title") }
        if shows > 0 { return plural(shows, "show") }
        if episodes > 0 { return plural(episodes, "episode") }
        return plural(movies, "movie")
    }

    static func titles(_ titles: [SelectedTitle]) -> String {
        Self.titles(movies: titles.count { $0.kind == .movie }, shows: titles.count { $0.kind == .show }, episodes: titles.count { $0.kind == .episode })
    }

    /// After a mark or Remove from Continue watching: how many of the titles
    /// ticked it applied to. "3 movies marked watched", "4 of 5 titles
    /// marked watched", "1 of 3 taken off Continue watching".
    public static func marked(_ action: BulkWatchAction, _ result: BulkWatchResult, titles: [SelectedTitle]) -> String {
        let what = Self.titles(titles)
        let ticked = titles.count
        if action == .hide {
            if result.changed == 0 { return ticked == 1 ? "It wasn’t on Continue watching." : "None of these were on Continue watching." }
            return result.changed == ticked ? "\(what) taken off Continue watching" : "\(result.changed) of \(ticked) taken off Continue watching"
        }
        let acted = ticked - result.skipped
        let done = action == .unwatched ? "marked unwatched" : "marked watched"
        if acted <= 0 { return "Nothing was \(done)." }
        return acted == ticked ? "\(what) \(done)" : "\(acted) of \(what) \(done)"
    }

    /// Titles on another server are left out of an action, and said so: "2 on Cabin aren’t included".
    public static func leftOut(_ n: Int) -> String? {
        n == 0 ? nil : n == 1 ? "1 on another server isn’t included." : "\(formatCount(n)) on other servers aren’t included."
    }

    /// "S2 E6", as the message after Mark watched up to here names the episode.
    public static func shortCode(season: Int, episode: Int) -> String { "S\(season) E\(episode)" }

    /// The small line under Mark watched up to here: "This episode and the 15 before it".
    public static func throughLine(_ episodes: Int) -> String {
        if episodes <= 1 { return "This episode" }
        return "This episode and the \(episodes - 1 == 1 ? "one" : formatCount(episodes - 1)) before it"
    }

    /// After Mark watched up to here: "16 episodes marked watched, up to S2 E6".
    public static func through(_ episodes: Int, season: Int, episode: Int) -> String {
        let code = shortCode(season: season, episode: episode)
        return episodes <= 1 ? "\(code) marked watched" : "\(plural(episodes, "episode")) marked watched, up to \(code)"
    }

    /// Apple TV's question: "Mark 16 episodes watched?"
    public static func throughQuestion(_ episodes: Int) -> String { "Mark \(plural(episodes, "episode")) watched?" }

    /// What the question says it covers: "All of Season 1, and Season 2 up to
    /// Episode 6. Specials aren’t marked." `seasons` are the numbered seasons
    /// before this one that have episodes; `specials` whether the show has any.
    public static func throughBody(season: Int, episode: Int, earlierSeasons: [Int], specials: Bool) -> String {
        let here = "Season \(season) up to Episode \(episode)"
        let before: String? = switch earlierSeasons.count {
        case 0: nil
        case 1: "All of Season \(earlierSeasons[0])"
        default: "All of Seasons \(earlierSeasons.first!) to \(earlierSeasons.last!)"
        }
        let covers = before.map { "\($0), and \(here)." } ?? "\(here)."
        return specials ? "\(covers) Specials aren’t marked." : covers
    }

    /// After Add to watchlist: "3 saved to Watchlist", and what didn't go on.
    public static func watchlist(_ result: WatchlistBulkResult) -> String {
        let name = result.watchlist.name
        if result.changed == 0, result.already > 0, result.didNotFit == 0 {
            return result.already == 1 ? "It’s on \(name) already." : "They’re all on \(name) already."
        }
        var parts = ["\(formatCount(result.changed)) saved to \(name)"]
        if result.already > 0 { parts.append("\(formatCount(result.already)) \(result.already == 1 ? "was" : "were") there already") }
        if result.didNotFit > 0 { parts.append("\(formatCount(result.didNotFit)) didn’t fit: a watchlist holds 500") }
        return parts.joined(separator: ", ")
    }

    /// After Undo: nothing when all went back; what stayed when some had changed since.
    public static func undone(_ result: BulkUndoResult) -> String? {
        if result.kept == 0 { return nil }
        if result.restored == 0 { return result.kept == 1 ? "It changed since, so it stays as it is." : "They changed since, so they stay as they are." }
        let one = result.kept == 1
        return "Put back \(formatCount(result.restored)). \(formatCount(result.kept)) changed since, so \(one ? "it stays" : "they stay") as \(one ? "it is" : "they are")."
    }

    /// An Undo after its minute.
    public static let tooLateToUndo = "It’s too late to undo that."

    // MARK: Deleting

    /// Whether a ticked title is one that stays, by the preview's kept and left-out titles.
    private static func stays(_ preview: BulkDeletePreview, _ title: SelectedTitle) -> Bool {
        let staying = preview.kept.map { ($0.type, $0.id) } + preview.leftOut.map { ($0.type, $0.id) }
        return staying.contains { type, id in
            guard let id else { return false }
            switch type {
            case .episodes: return title.kind == .episode && title.showID == id
            case .movie: return title.kind == .movie && title.id == id
            case .show: return title.kind == .show && title.id == id
            case .recording: return false
            }
        }
    }

    /// The titles ticked that go: not those no app manages, nor those an app that didn't answer holds.
    public static func goingTitles(_ preview: BulkDeletePreview, titles: [SelectedTitle]) -> [SelectedTitle] {
        titles.filter { !stays(preview, $0) }
    }

    /// What would go, by kind, leaving out what no app manages and what an
    /// app that didn't answer holds.
    public static func going(_ preview: BulkDeletePreview, titles: [SelectedTitle]) -> (movies: Int, shows: Int, episodes: Int) {
        let staying = preview.kept.map { ($0.type, $0.id) } + preview.leftOut.map { ($0.type, $0.id) }
        let stayingShows = Set(staying.filter { $0.0 == .episodes }.compactMap(\.1))
        let stayingEpisodes = titles.count { $0.kind == .episode && $0.showID.map(stayingShows.contains) == true }
        return (max(0, preview.movies - staying.count { $0.0 == .movie }),
                max(0, preview.shows - staying.count { $0.0 == .show }),
                max(0, preview.episodes - stayingEpisodes))
    }

    /// "Delete 14 episodes of Harbor Lights?", "Delete 9 movies?", "Delete 12 titles?"
    public static func deleteTitle(_ going: (movies: Int, shows: Int, episodes: Int), show: String?) -> String {
        let what = titles(movies: going.movies, shows: going.shows, episodes: going.episodes)
        if going.episodes > 0, going.movies == 0, going.shows == 0, let show { return "Delete \(what) of \(show)?" }
        return "Delete \(what)?"
    }

    /// The title when none of what is ticked can go, which asks nothing:
    /// "Can’t delete these 2 movies", "Can’t delete this movie", "Can’t
    /// delete these 3 episodes of Harbor Lights".
    public static func nothingTitle(_ ticked: (movies: Int, shows: Int, episodes: Int), show: String?) -> String {
        let n = ticked.movies + ticked.shows + ticked.episodes
        let what = titles(movies: ticked.movies, shows: ticked.shows, episodes: ticked.episodes)
        let these = n == 1 ? "this \(what.replacingOccurrences(of: "1 ", with: "", options: .anchored))" : "these \(what)"
        if ticked.episodes > 0, ticked.movies == 0, ticked.shows == 0, let show { return "Can’t delete \(these) of \(show)" }
        return "Can’t delete \(these)"
    }

    /// The button: what the title asks. "Delete 9 movies".
    public static func deleteButton(_ going: (movies: Int, shows: Int, episodes: Int)) -> String {
        "Delete \(titles(movies: going.movies, shows: going.shows, episodes: going.episodes))"
    }

    /// "14 files · 31.4 GB", with how many were selected when some stay: "12 selected · 9 files · 47.6 GB".
    public static func files(_ preview: BulkDeletePreview, selected: Int, going: Int) -> String {
        let files = preview.files == 0 ? "No files" : "\(plural(preview.files, "file")) · \(formatBytes(preview.sizeBytes))"
        return going < selected ? "\(Self.selected(selected)) · \(files)" : files
    }

    /// An app's heading line: "Radarr · 7 movies · 45.6 GB", "Sonarr · 14 episodes · 31.4 GB".
    public static func app(_ app: BulkDeleteApp, episodes: Bool) -> String {
        let what = episodes ? plural(app.files, "episode") : app.kind == .radarr ? plural(app.titles, "movie") : plural(app.titles, "show")
        return "\(app.connection) · \(what) · \(formatBytes(app.sizeBytes))"
    }

    /// What goes into an app's bin, or goes for good. `one`: its part is one
    /// thing (``appOne(_:episodes:)``), which is "it".
    public static func bin(_ app: BulkDeleteApp, one: Bool = false) -> (text: String, forGood: Bool) {
        guard let bin = app.recycleBin else { return ("\(app.connection) deletes \(one ? "it" : "them") for good: it has no recycling bin set.", true) }
        let after = app.recycleDays > 0 ? ", which is emptied after \(plural(app.recycleDays, "day"))." : "."
        return ("\(one ? "It goes" : "They go") to \(app.connection)’s recycling bin (\(bin))\(after)", false)
    }

    /// Whether an app's part is one thing: one file of episodes, or one movie or show.
    public static func appOne(_ app: BulkDeleteApp, episodes: Bool) -> Bool { episodes ? app.files == 1 : app.titles == 1 }

    /// What an app does with what is selected.
    public static func appDoes(_ app: BulkDeleteApp, episodes: Bool, keep: Bool) -> String {
        if episodes {
            return "\(app.connection) deletes the \(app.files == 1 ? "file" : "\(formatCount(app.files)) files") and stops monitoring the episodes, so they aren’t downloaded again."
        }
        let one = app.titles == 1
        let what = app.kind == .radarr ? (one ? "movie’s" : "\(formatCount(app.titles)) movies’") : (one ? "show’s" : "\(formatCount(app.titles)) shows’")
        if keep { return "\(app.connection) deletes the \(what) files and keeps \(one ? "it" : "them"), unmonitored." }
        return "\(app.connection) deletes the \(what) \(one ? "folder" : "folders")."
    }

    /// The apps that answered, which can delete.
    public static func answering(_ preview: BulkDeletePreview) -> [BulkDeleteApp] {
        preview.apps.filter { $0.titles > 0 && $0.error == nil }
    }

    /// The warnings for what goes along: an episode not ticked that shares a
    /// file, and files in folders the apps don't list.
    public static func goesAlong(_ preview: BulkDeletePreview, keep: Bool) -> [String] {
        var out: [String] = []
        let others = preview.otherEpisodes
        if others.count == 1 {
            out.append("One file also holds Season \(others[0].season) Episode \(others[0].episode), which isn’t selected. It goes too.")
        } else if others.count > 1 {
            out.append("\(formatCount(others.count)) files also hold an episode that isn’t selected. Those go too.")
        }
        let apps = answering(preview)
        let extra = apps.reduce(0) { $0 + $1.extra }
        if extra > 0, !keep {
            let kinds = appKinds(apps)
            out.append("The folders also hold \(plural(extra, "file")) \(kinds.joined(separator: " and ")) \(kinds.count == 1 ? "doesn’t" : "don’t") list. \(extra == 1 ? "It goes" : "They go") too.")
        }
        return out
    }

    /// What an app that didn't answer leaves out, and why: "Radarr 4K can’t
    /// delete its 2 movies now: it didn’t answer. They’re left out, so they
    /// stay." One line an app that failed itself, then one a reason for
    /// titles whose own call failed. The server never deletes them in this
    /// run, however soon the app answers.
    public static func leftOutLines(_ preview: BulkDeletePreview) -> [String] {
        let leftOut = preview.leftOut
        let shows = leftOut.filter { $0.error == nil && ($0.type == .show || $0.type == .episodes) }
        let episodesOnly = !shows.isEmpty && shows.allSatisfy { $0.type == .episodes }
        func stays(_ one: Bool) -> String { one ? "It’s left out, so it stays." : "They’re left out, so they stay." }
        // An app that failed itself: all it holds is left out.
        let whole: [String] = preview.apps.compactMap { app in
            let n = app.unreachable
            guard n > 0 else { return nil }
            let sonarrEpisodes = app.kind == .sonarr && episodesOnly
            let kind = app.kind == .radarr ? (n == 1 ? "movie" : "movies") : (n == 1 ? "show" : "shows")
            let what = sonarrEpisodes ? "the episodes it holds" : "its \(n == 1 ? "" : "\(formatCount(n)) ")\(kind)"
            return "\(app.connection) can’t delete \(what) now: \(app.error ?? "it didn’t answer"). \(stays(n == 1 && !sonarrEpisodes))"
        }
        // A title whose own call failed: that title alone, by app and reason.
        var alone: [(key: String, titles: [BulkLeftOutTitle])] = []
        for title in leftOut {
            guard let error = title.error, let connection = title.connection else { continue }
            let key = "\(title.connectionID.map(String.init) ?? connection)\u{0}\(error)"
            if let i = alone.firstIndex(where: { $0.key == key }) { alone[i].titles.append(title) } else { alone.append((key, [title])) }
        }
        let one: [String] = alone.compactMap { group in
            guard let first = group.titles.first, let connection = first.connection, let error = first.error else { return nil }
            if group.titles.count > 1 { return "\(connection) can’t delete \(formatCount(group.titles.count)) of these now: for each, \(error). \(stays(false))" }
            let what = first.type == .episodes ? "the episodes of \(first.title)" : first.title
            return "\(connection) can’t delete \(what) now: \(error). \(stays(first.type != .episodes))"
        }
        return whole + one
    }

    /// "Radarr", "Radarr and Sonarr": which apps the import-lists choice is about.
    public static func appKinds(_ apps: [BulkDeleteApp]) -> [String] {
        var kinds: [String] = []
        for app in apps {
            let name = app.kind == .radarr ? "Radarr" : "Sonarr"
            if !kinds.contains(name) { kinds.append(name) }
        }
        return kinds
    }

    /// "3 of the 12 aren’t managed by Radarr or Sonarr, so they stay."
    public static func stays(_ kept: Int, of selected: Int) -> String {
        let one = kept == 1
        let them = one ? "it" : "them"
        let where_ = "Delete \(them) where \(one ? "it was" : "they were") downloaded, or on disk."
        if kept == selected {
            return "\(one ? "It isn’t" : "None of them are") managed by Radarr or Sonarr, so WatchMyMedia can’t delete \(them). \(where_)"
        }
        return "\(formatCount(kept)) of the \(formatCount(selected)) \(one ? "isn’t" : "aren’t") managed by Radarr or Sonarr, so \(one ? "it stays" : "they stay"). \(where_)"
    }

    /// What Seerr is told, once a movie or show. `shows`: the shows whose
    /// episodes go; `titles`: the movies and shows Seerr is told about, so
    /// one is "it".
    public static func seerr(_ seerr: String?, episodes: Bool, shows: Int = 1, titles: Int = 2) -> String? {
        guard let seerr else { return nil }
        if episodes, shows > 1 {
            return "\(seerr) is told once for each show: it clears its record of the show and rebuilds it from Sonarr, which loses its request history for the show."
        }
        if episodes {
            return "\(seerr) is told once for the show: it clears its record of the show and rebuilds it from Sonarr, which loses its request history for the show."
        }
        if titles == 1 { return "\(seerr) is told too, so it stops showing it as available and it can be requested again." }
        return "\(seerr) is told too, so it stops showing them as available and they can be requested again."
    }

    public static let historyStays = "Your watch history stays."
    public static let away = "You’re away from home, so WatchMyMedia checks it’s you before deleting."
    public static func passwordFor(_ name: String) -> String { "Password for \(name)" }

    /// The disclosure's lines: "Season 1 · Episodes 1 to 8", "Borrowed Light (2019)".
    public static func listed(_ titles: [SelectedTitle]) -> [String] {
        var seasons: [Int: [Int]] = [:]
        for episode in titles where episode.kind == .episode {
            seasons[episode.season ?? 0, default: []].append(episode.number ?? 0)
        }
        let order = seasons.keys.sorted { a, b in a == 0 ? false : b == 0 ? true : a < b }
        let lines = order.map { "\(seasonName($0)) · \(episodeRuns(seasons[$0] ?? []))" }
        let rest = titles.filter { $0.kind != .episode }.map { title in title.year.map { "\(title.title) (\($0))" } ?? title.title }
        return lines + rest
    }

    /// "Episodes 1 to 8", "Episodes 1, 3 and 5 to 7", "Episode 4".
    public static func episodeRuns(_ numbers: [Int]) -> String {
        let sorted = Array(Set(numbers)).sorted()
        if sorted.count == 1 { return "Episode \(sorted[0])" }
        var runs: [String] = []
        var i = 0
        while i < sorted.count {
            var j = i
            while j + 1 < sorted.count, sorted[j + 1] == sorted[j] + 1 { j += 1 }
            runs.append(j - i >= 2 ? "\(sorted[i]) to \(sorted[j])" : j > i ? "\(sorted[i]), \(sorted[j])" : "\(sorted[i])")
            i = j + 1
        }
        let list = runs.count > 1 ? "\(runs.dropLast().joined(separator: ", ")) and \(runs.last!)" : runs[0]
        return "Episodes \(list)"
    }

    /// The disclosure's name: "The 9 movies", "The 14 episodes", "The movie".
    public static func disclosure(_ going: (movies: Int, shows: Int, episodes: Int)) -> String {
        let what = titles(movies: going.movies, shows: going.shows, episodes: going.episodes)
        return going.movies + going.shows + going.episodes == 1 ? "The \(what.replacingOccurrences(of: "1 ", with: "", options: .anchored))" : "The \(what)"
    }

    /// The disclosures of what stays: "The one that stays", "The 3 that stay".
    public static func keptDisclosure(_ n: Int) -> String { n == 1 ? "The one that stays" : "The \(formatCount(n)) that stay" }

    /// "The one left out", "The 2 left out".
    public static func leftOutDisclosure(_ n: Int) -> String { n == 1 ? "The one left out" : "The \(formatCount(n)) left out" }

    /// After Delete, when the server had no record of the check the sheet showed.
    public static let checkedAgain = "These were checked again, as the server had no record of the last check. Look it over, then delete."

    /// After Delete, when the server's check let nothing go.
    public static let nothingStarted = "None of these can be deleted now, so nothing was started."

    // MARK: The run

    /// The run's line: "Deleting 6 of 9…", "Deleted 9 movies, 61.2 GB.", "Deleted 7 of 9 movies."
    /// A show's episodes are one title to the server, so a run of one show
    /// says how many episodes rather than "0 of 1": "Deleting 14 episodes…".
    public static func run(_ run: BulkDeleteRun) -> String {
        let one = oneShow(run)
        switch run.state {
        case .running:
            if one { return run.episodes > 0 ? "Deleting \(titles(movies: 0, shows: 0, episodes: run.episodes))…" : "Deleting…" }
            return "Deleting \(formatCount(run.done)) of \(formatCount(run.titles))…"
        case .stopping:
            if one { return "Stopping after this show…" }
            return "Stopping after the one in hand, \(formatCount(run.done)) of \(formatCount(run.titles)) done…"
        case .stopped, .finished: break
        }
        let went = run.items.filter { $0.state == .deleted }
        // Titles no app manages are kept from the start, and Delete didn't count them.
        let all = counts(run.items.filter { $0.state != .kept })
        let size = run.sizeBytes > 0 ? ", \(formatBytes(run.sizeBytes))" : ""
        let allWords = titles(movies: all.movies, shows: all.shows, episodes: all.episodes)
        if run.state == .stopped { return "Stopped. Deleted \(formatCount(went.count)) of \(allWords)\(size)." }
        if went.isEmpty { return "Nothing was deleted." }
        // Titles no app manages were named before Delete, which counted only
        // what goes: the line says what went, and they stay a quiet line under it.
        if !troubled(run) {
            let wentCounts = counts(went)
            return "Deleted \(titles(movies: wentCounts.movies, shows: wentCounts.shows, episodes: wentCounts.episodes))\(size)."
        }
        return "Deleted \(formatCount(went.count)) of \(allWords)."
    }

    /// One show's episodes and nothing else that goes: one title to the
    /// server. Titles no app manages are among the items, kept from the
    /// start, and not among the run's titles.
    public static func oneShow(_ run: BulkDeleteRun) -> Bool {
        run.titles == 1 && run.movies == 0 && run.recordings == 0
            && (run.items.first { $0.state != .kept }.map { $0.type == .episodes } ?? (run.episodes > 0))
    }

    /// A title an app couldn't delete, or one the stop left: the line warns.
    public static func troubled(_ run: BulkDeleteRun) -> Bool {
        run.items.contains { $0.state == .failed || $0.state == .stopped || $0.state == .waiting || $0.state == .deleting }
    }

    /// Why titles were left: one line an app, then those no app manages.
    public static func runLeft(_ run: BulkDeleteRun) -> [String] {
        var byApp: [(app: String, n: Int, why: String)] = []
        var unexplained = 0
        var firstError = ""
        for item in run.items where item.state == .failed {
            if item.errors.isEmpty {
                unexplained += 1
                if firstError.isEmpty { firstError = item.error ?? "" }
            }
            for error in item.errors {
                if let i = byApp.firstIndex(where: { $0.app == error.connection }) { byApp[i].n += 1 } else { byApp.append((error.connection, 1, error.error)) }
            }
        }
        var out = byApp.map { "\($0.app) couldn’t delete \(formatCount($0.n))\($0.why.isEmpty ? "" : ": \(lowerFirst($0.why))")".ending() }
        if unexplained > 0 { out.append("\(formatCount(unexplained)) couldn’t be deleted\(firstError.isEmpty ? "" : ": \(lowerFirst(firstError))")".ending()) }
        let kept = run.items.count { $0.state == .kept }
        if kept > 0 { out.append("\(formatCount(kept)) \(kept == 1 ? "isn’t" : "aren’t") managed by Radarr or Sonarr, so \(kept == 1 ? "it stays" : "they stay").") }
        let stopped = run.items.count { $0.state == .stopped }
        if stopped > 0 { out.append("\(formatCount(stopped)) \(stopped == 1 ? "was" : "were") left when it stopped.") }
        return out
    }

    /// "6 of 9 deleted", what the progress says to VoiceOver; one show's run says its line.
    public static func runProgress(_ run: BulkDeleteRun) -> String {
        oneShow(run) ? self.run(run) : "\(formatCount(run.done)) of \(formatCount(run.titles)) deleted"
    }

    private static func counts(_ items: [BulkDeleteRun.Item]) -> (movies: Int, shows: Int, episodes: Int) {
        (items.count { $0.type == .movie }, items.count { $0.type == .show },
         items.filter { $0.type == .episodes }.reduce(0) { $0 + ($1.episodes ?? 0) } + items.count { $0.type == .recording })
    }

    private static func lowerFirst(_ s: String) -> String { s.isEmpty ? s : s.prefix(1).lowercased() + s.dropFirst() }
}

private extension String {
    /// One full stop at the end.
    func ending() -> String { hasSuffix(".") ? self : self + "." }
}
