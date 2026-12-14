import CoreSpotlight
import ImageIO
import SwiftUI
import UniformTypeIdentifiers
import WMMFeatures
import WMMModel

/// The library's titles in the system's search: the movies and shows the
/// app has loaded for the person signed in (Home's Continue watching and
/// Recently added, the pages opened, watchlists, downloads), each with its
/// year, kind and the poster already in the image cache. A result opens
/// the title's page through the app's links. The rules (what, how many,
/// whose, when they go) are the Kit's (``SpotlightIndexer``); this is the
/// Core Spotlight side. iOS's own setting for the app's search results turns it off.
@MainActor
enum Spotlight {
    /// Made at launch, once the services exist (``start(images:)``).
    private(set) static var indexer: SpotlightIndexer?

    static func start(images: any ImageLoader) {
        guard indexer == nil, CSSearchableIndex.isIndexingAvailable() else { return }
        indexer = SpotlightIndexer(index: CoreSpotlightIndex(), store: SpotlightLedgerFile.inCaches(),
                                   cachedPicture: { await images.cachedData(for: $0) })
    }

    /// The result the person chose in the system's search, from the activity it opened the app with.
    nonisolated static func result(_ activity: NSUserActivity) -> String? {
        activity.userInfo?[CSSearchableItemActivityIdentifier] as? String
    }

    /// The app's link for a result; nil when the index no longer holds it
    /// for an account signed in, and the app opens as it is.
    static func link(for result: String) async -> URL? {
        await indexer?.link(for: result)
    }
}

/// Core Spotlight's index. Items never expire on their own: the Kit lets
/// them go, by the limit or with their account.
private struct CoreSpotlightIndex: SpotlightIndex {
    /// A thumbnail's longest side, in pixels: Spotlight draws it small.
    private static let thumbnailPixels = 240

    func index(_ items: [SpotlightItem]) async throws {
        let searchable = items.map { item in
            let attributes = CSSearchableItemAttributeSet(contentType: .movie)
            attributes.title = item.title.name
            attributes.displayName = item.title.name
            attributes.contentDescription = item.title.line
            attributes.thumbnailData = item.thumbnail.flatMap(Self.thumbnail)
            let searchable = CSSearchableItem(uniqueIdentifier: item.identifier, domainIdentifier: item.domain, attributeSet: attributes)
            searchable.expirationDate = .distantFuture
            return searchable
        }
        try await CSSearchableIndex.default().indexSearchableItems(searchable)
    }

    func delete(identifiers: [String]) async throws {
        try await CSSearchableIndex.default().deleteSearchableItems(withIdentifiers: identifiers)
    }

    func delete(domains: [String]) async throws {
        try await CSSearchableIndex.default().deleteSearchableItems(withDomainIdentifiers: domains)
    }

    func deleteAll() async throws {
        try await CSSearchableIndex.default().deleteAllSearchableItems()
    }

    /// The cached poster made small, as a JPEG: a few KB in the index rather than the poster's tens.
    private static func thumbnail(_ data: Data) -> Data? {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil) else { return nil }
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: thumbnailPixels,
        ]
        guard let image = CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary) else { return nil }
        let out = NSMutableData()
        guard let destination = CGImageDestinationCreateWithData(out, UTType.jpeg.identifier as CFString, 1, nil) else { return nil }
        CGImageDestinationAddImage(destination, image, [kCGImageDestinationLossyCompressionQuality: 0.8] as CFDictionary)
        guard CGImageDestinationFinalize(destination) else { return nil }
        return out as Data
    }
}

extension View {
    /// Hands the titles `source` holds to Spotlight, for the person signed
    /// in on the server in use; nothing for another server's page.
    func indexesInSpotlight(_ source: SpotlightSource?) -> some View {
        modifier(IndexesInSpotlight(source: source))
    }

    /// Keeps Spotlight to the accounts this device is signed in to: a
    /// sign-out, another person or a removed server deletes theirs. Also
    /// hands it this account's downloads.
    func keepsSpotlightToTheAccounts() -> some View {
        modifier(KeepsSpotlightToTheAccounts())
    }
}

private struct IndexesInSpotlight: ViewModifier {
    let source: SpotlightSource?
    @Environment(AppServices.self) private var services

    func body(content: Content) -> some View {
        let note = SpotlightNote(source, services: services)
        content.task(id: note) {
            guard let note, let indexer = Spotlight.indexer else { return }
            await indexer.note(note)
        }
    }
}

private struct KeepsSpotlightToTheAccounts: ViewModifier {
    @Environment(AppServices.self) private var services
    /// Bumped when the device is unlocked: what launched before the first
    /// unlock after a restart looked again then.
    @State private var unlocks = 0

    private struct Key: Equatable {
        let accounts: SpotlightAccounts
        let unlocks: Int
    }

    func body(content: Content) -> some View {
        let accounts = SpotlightAccounts(services)
        content
            .task(id: Key(accounts: accounts, unlocks: unlocks)) {
                // Before the first unlock the sign-ins can't be read, and every
                // server would look signed out: wait for the unlock.
                guard UIApplication.shared.isProtectedDataAvailable, let indexer = Spotlight.indexer else { return }
                await indexer.accountsChanged(accounts)
            }
            .onReceive(NotificationCenter.default.publisher(for: UIApplication.protectedDataDidBecomeAvailableNotification)) { _ in
                unlocks += 1
            }
            .indexesInSpotlight(.downloads(services.downloads.downloads))
    }
}
