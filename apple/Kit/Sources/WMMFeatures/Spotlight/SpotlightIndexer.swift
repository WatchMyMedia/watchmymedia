import Foundation
import WMMModel

/// An item as the system's index gets it: the title, the account's domain
/// and a thumbnail from the image cache. No address and no sign-in.
public struct SpotlightItem: Hashable, Sendable {
    public var identifier: String
    public var domain: String
    public var title: SpotlightTitle
    /// The picture as cached, for the index to make its thumbnail from; nil when none is on the device.
    public var thumbnail: Data?

    public init(identifier: String, domain: String, title: SpotlightTitle, thumbnail: Data? = nil) {
        self.identifier = identifier
        self.domain = domain
        self.title = title
        self.thumbnail = thumbnail
    }
}

/// The system's search index (Core Spotlight on iPhone and iPad; a fake in tests).
public protocol SpotlightIndex: Sendable {
    /// Writes `items`, each replacing any item with its identifier.
    func index(_ items: [SpotlightItem]) async throws
    func delete(identifiers: [String]) async throws
    /// Deletes every item in each domain and in the domains under it.
    func delete(domains: [String]) async throws
    func deleteAll() async throws
}

/// Where the list of what the index holds is kept between launches.
public protocol SpotlightLedgerStore: Sendable {
    /// The list as last saved; nil when there is none. Throws when it is
    /// there but can't be read now (before the first unlock after a restart).
    func load() throws -> Data?
    func save(_ data: Data) throws
}

/// The list of what the index holds, in a file of the app's own: an
/// account's server ID and the person's ID, and each title's name, year
/// and ID. A file that is lost (a purged cache) clears the index, so it
/// never holds what the list doesn't know of.
public struct SpotlightLedgerFile: SpotlightLedgerStore {
    public let url: URL

    public init(url: URL) {
        self.url = url
    }

    /// In the app's caches, so a backup restored onto another device doesn't bring it.
    public static func inCaches() -> SpotlightLedgerFile {
        let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0]
        return SpotlightLedgerFile(url: caches.appendingPathComponent("Spotlight", isDirectory: true).appendingPathComponent("titles.json"))
    }

    public func load() throws -> Data? {
        guard FileManager.default.fileExists(atPath: url.path) else { return nil }
        return try Data(contentsOf: url)
    }

    public func save(_ data: Data) throws {
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        try data.write(to: url, options: .atomic)
    }
}

/// What the index holds, most recently seen first.
struct SpotlightLedger: Codable, Equatable {
    static let currentVersion = 1

    struct Entry: Codable, Hashable {
        var account: SpotlightAccount
        var title: SpotlightTitle
        /// Written with a thumbnail; one without is tried again when the title is seen again.
        var pictured: Bool

        var identifier: String { title.identifier(on: account.serverID) }
    }

    var version = Self.currentVersion
    var entries: [Entry] = []
    /// Every account the index has held titles for and not yet cleared,
    /// also one whose titles the limit has all let go.
    var accounts: Set<SpotlightAccount> = []

    func entry(_ identifier: String) -> Entry? { entries.first { $0.identifier == identifier } }
}

/// Keeps Spotlight's titles on iPhone and iPad: the movies and shows the
/// app has loaded for the person signed in, so typing one into the
/// system's search finds it and opens its page in the app.
///
/// - **What**: only what screens loaded for the account in use
///   (``SpotlightSource``), noted as it loads, and at most
///   ``SpotlightRules/limit`` titles in all, the most recently seen kept.
///   Nothing is fetched for the index, and the library is never walked.
///   A thumbnail is the picture the image cache already holds, if any.
/// - **Whose**: each account's titles are in a domain of their own under
///   their server's. A sign-out, another person signed in on the server in
///   use, or a server removed deletes exactly that account's or server's
///   domain (``accountsChanged(_:)``). The other servers this device is
///   still signed in to keep theirs, and a result for one of them opens
///   there, in place.
/// - **Off the main actor**: noting is a quick hop here; the writes wait a
///   moment so the screen's pictures arrive first, then go out in batches,
///   in the order decided, one after another. The list of what is written
///   is saved after the writes and deletes before it, so a deletion is
///   never forgotten when the app is ended halfway.
/// - **Opening**: a result opens through the app's links
///   (``link(for:)``), only while the index still holds it for an account
///   signed in; otherwise the app opens as it is.
public actor SpotlightIndexer {
    private let index: any SpotlightIndex
    private let store: any SpotlightLedgerStore
    private let cachedPicture: @Sendable (URL) async -> Data?
    private let limit: Int
    private let batch: Int
    private let flushDelay: Duration?
    private let sleep: @Sendable (Duration) async -> Void

    /// Nil until read from the store.
    private var ledger: SpotlightLedger?
    /// Nil until the app says who is signed in.
    private var accounts: SpotlightAccounts?
    /// Titles noted since the last flush, in the order they came.
    private var pending: [SpotlightNote] = []
    private var scheduled: Task<Void, Never>?
    /// The writes, deletes and saves, each starting when the one before ends.
    private var tail: Task<Void, Never>?
    private var queued = 0

    /// - Parameters:
    ///   - cachedPicture: a picture already on the device (``ImageLoader/cachedData(for:)``).
    ///   - flushDelay: how long noted titles wait for more before they are
    ///     written; nil writes only on ``flush()`` (tests).
    public init(index: any SpotlightIndex, store: any SpotlightLedgerStore, cachedPicture: @escaping @Sendable (URL) async -> Data?,
                limit: Int = SpotlightRules.limit, batch: Int = SpotlightRules.batch, flushDelay: Duration? = .seconds(2),
                sleep: @escaping @Sendable (Duration) async -> Void = { try? await Task.sleep(for: $0) }) {
        self.index = index
        self.store = store
        self.cachedPicture = cachedPicture
        self.limit = limit
        self.batch = batch
        self.flushDelay = flushDelay
        self.sleep = sleep
    }

    // MARK: Who is signed in

    /// Who this device is signed in as now: at launch and whenever a
    /// sign-in, the server in use or the servers change. Deletes the titles
    /// of every account that isn't signed in any more, and keeps the rest.
    public func accountsChanged(_ accounts: SpotlightAccounts) {
        self.accounts = accounts
        guard var ledger = loaded() else { return }
        let gone = ledger.accounts.filter { !accounts.keeps($0) }
        if !gone.isEmpty {
            ledger.accounts.subtract(gone)
            ledger.entries.removeAll { gone.contains($0.account) }
            self.ledger = ledger
            // A server signed out of or removed goes whole, whoever's titles
            // the list knew of there; a person changed on a server still
            // signed in takes only their own.
            var domains: [String] = []
            for account in gone.sorted(by: { ($0.serverID, $0.userID) < ($1.serverID, $1.userID) }) {
                let domain = accounts.signedIn.contains(account.serverID) ? account.domain : SpotlightAccount.serverDomain(account.serverID)
                if !domains.contains(domain) { domains.append(domain) }
            }
            enqueue { [index, domains] in try? await index.delete(domains: domains) }
            enqueueSave()
        }
        if !pending.isEmpty { schedule() }
    }

    // MARK: Noting

    /// Titles a screen loaded for `note.account`: written soon, unless that
    /// isn't the account in use by then.
    public func note(_ note: SpotlightNote) {
        pending.append(note)
        schedule()
    }

    /// Writes what was noted now, rather than after the wait.
    public func flush() {
        scheduled?.cancel()
        scheduled = nil
        guard let accounts, var ledger = loaded() else { return }
        let notes = pending
        pending = []

        // Each note's titles go to the top in their own order, so the newest note's end up first.
        var changed: [String: [URL]] = [:], unpictured: [String: [URL]] = [:]
        var byIdentifier = Dictionary(ledger.entries.map { ($0.identifier, $0) }, uniquingKeysWith: { first, _ in first })
        for note in notes where note.account == accounts.active && accounts.keeps(note.account) {
            var front: [SpotlightLedger.Entry] = []
            var moved = Set<String>()
            for sighting in note.sightings {
                let identifier = sighting.title.identifier(on: note.account.serverID)
                guard moved.insert(identifier).inserted else { continue }
                var title = sighting.title
                let old = byIdentifier[identifier]
                // A source that doesn't know the year (Continue watching) doesn't take it away.
                if let old, old.account == note.account { title.year = title.year ?? old.title.year }
                let same = old.map { $0.title == title && $0.account == note.account } ?? false
                let entry = SpotlightLedger.Entry(account: note.account, title: title, pictured: same && old?.pictured == true)
                front.append(entry)
                byIdentifier[identifier] = entry
                if !same || changed[identifier] != nil {
                    changed[identifier] = sighting.pictures.isEmpty ? changed[identifier] ?? [] : sighting.pictures
                    unpictured[identifier] = nil
                } else if old?.pictured == false, !sighting.pictures.isEmpty {
                    unpictured[identifier] = sighting.pictures
                }
            }
            ledger.entries = front + ledger.entries.filter { !moved.contains($0.identifier) }
            ledger.accounts.insert(note.account)
        }

        // Past the limit, the titles seen longest ago go.
        let evicted = ledger.entries.count > limit ? Array(ledger.entries[limit...]) : []
        if !evicted.isEmpty { ledger.entries.removeLast(evicted.count) }
        for entry in evicted {
            changed[entry.identifier] = nil
            unpictured[entry.identifier] = nil
        }
        self.ledger = ledger
        guard !changed.isEmpty || !unpictured.isEmpty || !evicted.isEmpty else { return }

        if !evicted.isEmpty {
            let identifiers = evicted.map(\.identifier)
            enqueue { [index] in try? await index.delete(identifiers: identifiers) }
        }
        // In the list's order, newest first, a batch at a time.
        let writes = ledger.entries.compactMap { entry -> Write? in
            if let pictures = changed[entry.identifier] { return Write(entry: entry, pictures: pictures, always: true) }
            if let pictures = unpictured[entry.identifier] { return Write(entry: entry, pictures: pictures, always: false) }
            return nil
        }
        for start in stride(from: 0, to: writes.count, by: batch) {
            let part = Array(writes[start..<min(start + batch, writes.count)])
            enqueue { [self] in await self.write(part) }
        }
        enqueueSave()
    }

    /// A title to write, with where its picture may be: `always` for one
    /// new or changed, otherwise only once its picture is found.
    private struct Write: Sendable {
        var entry: SpotlightLedger.Entry
        var pictures: [URL]
        var always: Bool
    }

    /// Runs in turn with the other writes and deletes. The pictures are
    /// looked for here, off this actor, so noting never waits on the disk.
    private nonisolated func write(_ writes: [Write]) async {
        var items: [SpotlightItem] = []
        var pictured: [String] = []
        for write in writes {
            var picture: Data?
            for url in write.pictures {
                if let data = await cachedPicture(url) {
                    picture = data
                    break
                }
            }
            guard write.always || picture != nil else { continue }
            items.append(SpotlightItem(identifier: write.entry.identifier, domain: write.entry.account.domain,
                                       title: write.entry.title, thumbnail: picture))
            if picture != nil { pictured.append(write.entry.identifier) }
        }
        guard !items.isEmpty else { return }
        do {
            try await index.index(items)
            await written(items.map { ($0.identifier, $0.domain) }, pictured: Set(pictured))
        } catch {
            // Not written: forget them, so the next time they are seen they are written again.
            await notWritten(Set(writes.filter(\.always).map(\.entry.identifier)))
        }
    }

    private func written(_ items: [(identifier: String, domain: String)], pictured: Set<String>) {
        guard var ledger else { return }
        for item in items {
            // Only if it is still the same account's title.
            if let i = ledger.entries.firstIndex(where: { $0.identifier == item.identifier && $0.account.domain == item.domain }) {
                ledger.entries[i].pictured = pictured.contains(item.identifier)
            }
        }
        self.ledger = ledger
    }

    private func notWritten(_ identifiers: Set<String>) {
        ledger?.entries.removeAll { identifiers.contains($0.identifier) }
    }

    // MARK: Opening

    /// The app's link for the result `identifier`: the title's page,
    /// published for the server it is on. Nil when the index no longer
    /// holds it for an account signed in (signed out, another person,
    /// a server removed): the app then opens as it is.
    public func link(for identifier: String) -> URL? {
        guard let ledger = loaded(), let entry = ledger.entry(identifier) else { return nil }
        if let accounts, !accounts.keeps(entry.account) { return nil }
        return entry.title.link.url(publishedFor: entry.account.serverID, source: SpotlightRules.linkSource)
    }

    // MARK: For tests

    /// What the index holds, most recently seen first.
    public var titles: [(account: SpotlightAccount, title: SpotlightTitle)] {
        (ledger?.entries ?? []).map { ($0.account, $0.title) }
    }

    /// Returns once every write, delete and save asked for so far has ended.
    public func idle() async {
        while true {
            if let scheduled {
                await scheduled.value
                continue
            }
            guard let tail else { return }
            let count = queued
            await tail.value
            if count == queued { return }
        }
    }

    // MARK: The list, and the queue

    /// The list, read from the store the first time. One that isn't there,
    /// or can't be made sense of, starts empty and clears the index, which
    /// may hold what a lost list knew of. Nil while it can't be read.
    private func loaded() -> SpotlightLedger? {
        if let ledger { return ledger }
        let data: Data?
        do {
            data = try store.load()
        } catch {
            return nil
        }
        if let data, let read = try? JSONDecoder().decode(SpotlightLedger.self, from: data), read.version == SpotlightLedger.currentVersion {
            ledger = read
        } else {
            ledger = SpotlightLedger()
            enqueue { [index] in try? await index.deleteAll() }
            enqueueSave()
        }
        return ledger
    }

    private func schedule() {
        guard let flushDelay, scheduled == nil else { return }
        scheduled = Task { [self, sleep] in
            await sleep(flushDelay)
            guard !Task.isCancelled else { return }
            self.scheduledFlush()
        }
    }

    private func scheduledFlush() {
        scheduled = nil
        flush()
    }

    private func enqueue(_ work: @escaping @Sendable () async -> Void) {
        let before = tail
        queued += 1
        tail = Task {
            await before?.value
            await work()
        }
    }

    /// Saves the list as it is when the work before has ended.
    private func enqueueSave() {
        enqueue { [self] in await self.save() }
    }

    private func save() {
        guard let ledger, let data = try? JSONEncoder().encode(ledger) else { return }
        try? store.save(data)
    }
}
