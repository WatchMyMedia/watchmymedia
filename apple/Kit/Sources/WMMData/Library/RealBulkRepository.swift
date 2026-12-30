import Foundation
import WMMAPI
import WMMModel

/// Several titles at once on the server in use (API level 52). Each mark
/// tells this device's screens what changed, as a single mark does, and the
/// server's echo of it is dropped (``ServerEvents/expect(_:)``), so every
/// screen showing those titles loads once.
@MainActor
final class RealBulkRepository: BulkRepository {
    private let store: LocalStore
    private let events: ServerEvents

    init(store: LocalStore, events: ServerEvents) {
        self.store = store
        self.events = events
    }

    var available: Bool { store.features.selectSeveral && store.currentCredential != nil }

    func mark(_ action: BulkWatchAction, _ titles: BulkTitles) async throws -> BulkWatchResult {
        let body = Components.Schemas.BulkWatchInputBody(
            action: .init(action), episodes: ids(titles.episodes), movies: ids(titles.movies), shows: ids(titles.shows))
        let echoes = expect(titles)
        let reply: Components.Schemas.BulkWatchResult
        do {
            reply = try await store.call { try await $0.bulkWatch(body: .json(body)).ok.body.json }
        } catch {
            echoes.forEach(events.forget)
            throw error
        }
        told(action, titles)
        return reply.model
    }

    func markThrough(episodeID: Int, showID: Int, season: Int, preview: Bool) async throws -> BulkWatchResult {
        let body = Components.Schemas.BulkWatchInputBody(action: .watched, preview: preview, through: Int64(episodeID))
        let echo = preview ? nil : events.expect(.episodes)
        let reply: Components.Schemas.BulkWatchResult
        do {
            reply = try await store.call { try await $0.bulkWatch(body: .json(body)).ok.body.json }
        } catch {
            if let echo { events.forget(echo) }
            throw error
        }
        // Which of the show's episodes changed isn't known here: the show's season, as a season's mark says.
        if !preview { events.notify(.markedShow(id: showID, season: season, watched: true)) }
        return reply.model
    }

    func undoMark(_ token: String) async throws -> BulkUndoResult {
        let reply = try await store.call { try await $0.undoBulkWatch(body: .json(.init(undo: token))).ok.body.json }
        // What it put back is the server's to say, in its watch.changed events.
        events.notify(.unknown)
        return BulkUndoResult(restored: Int(reply.restored), kept: Int(reply.kept))
    }

    func addToWatchlist(_ titles: [WatchlistTitle], listID: Int) async throws -> WatchlistBulkResult {
        let body = Components.Schemas.WatchlistBulkInputBody(action: .add, titles: titles.map(\.bulk))
        let reply = try await store.call { try await $0.bulkWatchlist(path: .init(id: Int64(listID)), body: .json(body)).ok.body.json }
        events.notify(.rows)
        return WatchlistBulkResult(changed: Int(reply.changed), already: Int(reply.already), didNotFit: Int(reply.didNotFit), skipped: Int(reply.skipped),
                                   undo: Mapping.nonBlank(reply.undo), watchlist: reply.watchlist.model(asked: false))
    }

    func undoWatchlist(_ token: String) async throws -> BulkUndoResult {
        let reply = try await store.call { try await $0.undoWatchlistBulk(body: .json(.init(undo: token))).ok.body.json }
        events.notify(.rows)
        return BulkUndoResult(restored: Int(reply.restored), kept: Int(reply.kept))
    }

    func previewDelete(_ titles: BulkTitles) async throws -> BulkDeletePreview {
        let body = Components.Schemas.BulkDeleteSelection(episodes: ids(titles.episodes), movies: ids(titles.movies), shows: ids(titles.shows))
        return try await store.call { try await $0.previewBulkDelete(body: .json(body)).ok.body.json }.model
    }

    func startDelete(_ titles: BulkTitles, choices: BulkDeleteChoices, check: String?) async throws -> BulkDeleteRun {
        // The same selection the preview had, with its check: the run deletes only what that preview said goes.
        let body = Components.Schemas.BulkDeleteInputBody(
            check: check, episodes: ids(titles.episodes), exclude: choices.keep ? nil : choices.exclude, keep: choices.keep, movies: ids(titles.movies), shows: ids(titles.shows))
        let run = try await store.call { try await $0.startBulkDelete(body: .json(body)).accepted.body.json }.model
        events.notify(.deletes)
        return run
    }

    func deleteRun() async throws -> BulkDeleteRun? {
        do {
            return try await store.call { try await $0.getBulkDelete().ok.body.json }.model
        } catch let error as APIError where error.status == 404 {
            return nil
        }
    }

    func stopDelete() async throws -> BulkDeleteRun? {
        do {
            return try await store.call { try await $0.stopBulkDelete().ok.body.json }.model
        } catch let error as APIError where error.status == 404 {
            return try await deleteRun()
        }
    }

    func confirmPassword(_ password: String) async throws {
        _ = try await store.call { try await $0.confirmPassword(body: .json(.init(password: password))).noContent }
    }

    func deleteChanges() -> AsyncStream<Void> {
        events.changes(.deletes)
    }

    private func ids(_ values: [Int]) -> [Int64]? {
        values.isEmpty ? nil : values.map(Int64.init)
    }

    /// The echoes a mark of these will send: one watch.changed an item type.
    private func expect(_ titles: BulkTitles) -> [UUID] {
        var echoes: [UUID] = []
        if !titles.movies.isEmpty { echoes.append(events.expect(.watched(.movie, ids: Set(titles.movies)))) }
        if !titles.episodes.isEmpty || !titles.shows.isEmpty { echoes.append(events.expect(.episodes)) }
        return echoes
    }

    /// Tells this device's screens what the mark changed.
    private func told(_ action: BulkWatchAction, _ titles: BulkTitles) {
        let watched: Bool? = switch action {
        case .watched: true
        case .unwatched: false
        // Continue watching's rows follow a hide as they follow a mark, without a state to draw.
        case .hide, .unhide: nil
        }
        if !titles.movies.isEmpty { events.notify(.watched(.movie, ids: titles.movies, watched: watched)) }
        if !titles.episodes.isEmpty { events.notify(.watched(.episode, ids: titles.episodes, watched: watched)) }
        if let watched {
            for show in titles.shows { events.notify(.markedShow(id: show, season: nil, watched: watched)) }
        }
    }
}

extension Components.Schemas.BulkWatchInputBody.ActionPayload {
    init(_ action: BulkWatchAction) {
        switch action {
        case .watched: self = .watched
        case .unwatched: self = .unwatched
        case .hide: self = .hide
        case .unhide: self = .unhide
        }
    }
}

extension Components.Schemas.BulkWatchResult {
    var model: BulkWatchResult {
        BulkWatchResult(movies: Int(movies), shows: Int(shows), episodes: Int(episodes), changed: Int(changed), skipped: Int(skipped), undo: Mapping.nonBlank(undo))
    }
}

extension WatchlistTitle {
    fileprivate var bulk: Components.Schemas.WatchlistBulkTitle {
        .init(mediaType: key.mediaType == .tv ? .tv : .movie, posterPath: posterPath, title: title, tmdbId: Int64(key.tmdbID), year: year.map(Int64.init))
    }
}

extension Components.Schemas.BulkDeletePreview {
    var model: BulkDeletePreview {
        BulkDeletePreview(
            movies: Int(movies), shows: Int(shows), episodes: Int(episodes), recordings: Int(recordings), skipped: Int(skipped),
            files: Int(files), sizeBytes: size, apps: apps.compactMap(\.model), recordedFiles: Int(recordedFiles), trailers: Int(trailers),
            otherEpisodes: otherEpisodes.map { BulkOtherEpisode(show: $0.show, season: Int($0.season), episode: Int($0.episode)) },
            keptFiles: Int(keptFiles), kept: kept.compactMap(\.model), leftOut: (leftOut ?? []).compactMap(\.model), seerr: Mapping.nonBlank(seerr),
            running: running, keep: choices.keep, exclude: choices.exclude, check: Mapping.nonBlank(check)
        )
    }
}

extension Components.Schemas.BulkDeleteApp {
    /// Nil for a kind of app this version doesn't know.
    var model: BulkDeleteApp? {
        let kind: DeleteApp.Kind
        switch self.kind {
        case .radarr: kind = .radarr
        case .sonarr: kind = .sonarr
        case .undocumented: return nil
        }
        return BulkDeleteApp(connection: connection, kind: kind, titles: Int(titles), files: Int(files), sizeBytes: size, extra: Int(extra),
                             recycleBin: Mapping.nonBlank(recycleBin), recycleDays: Int(recycleDays ?? 0), unreachable: Int(unreachable ?? 0), error: Mapping.nonBlank(error))
    }
}

extension Components.Schemas.BulkDeleteRun {
    var model: BulkDeleteRun {
        let state: BulkDeleteRun.State = switch self.state {
        case .running: .running
        case .stopping: .stopping
        case .stopped: .stopped
        // A state this version doesn't know is read as the run's end, so the line doesn't wait forever.
        case .finished, .undocumented: .finished
        }
        return BulkDeleteRun(id: id, state: state, titles: Int(titles), done: Int(done), movies: Int(movies), shows: Int(shows), episodes: Int(episodes),
                             recordings: Int(recordings), files: Int(files), sizeBytes: size, failed: Int(failed), kept: Int(kept),
                             items: items.compactMap(\.model))
    }
}

extension Components.Schemas.BulkDeleteItem {
    /// Nil for a kind of title this version doesn't know.
    var model: BulkDeleteRun.Item? {
        guard let type = BulkTitleType(rawValue: _type.rawValue) else { return nil }
        let state = BulkDeleteRun.Item.State(rawValue: self.state.rawValue) ?? .failed
        return BulkDeleteRun.Item(type: type, title: title, id: id.map(Int.init), episodes: episodes.map(Int.init), state: state,
                                  errors: (errors ?? []).compactMap { done in Mapping.nonBlank(done.error).map { (done.connection, $0) } },
                                  error: Mapping.nonBlank(error))
    }
}

extension Components.Schemas.BulkDeleteTitle {
    var model: BulkKeptTitle? {
        guard let type = BulkTitleType(rawValue: _type.rawValue) else { return nil }
        return BulkKeptTitle(type: type, title: title, id: id.map(Int.init))
    }
}

extension Components.Schemas.BulkDeleteLeftOut {
    /// Nil for a kind of title this version doesn't know.
    var model: BulkLeftOutTitle? {
        guard let type = BulkTitleType(rawValue: _type.rawValue) else { return nil }
        return BulkLeftOutTitle(type: type, title: title, id: id.map(Int.init), connectionID: connectionId.map(Int.init),
                                connection: Mapping.nonBlank(connection), error: Mapping.nonBlank(error))
    }
}
