import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel
import WMMTopShelf
import WMMWidgets

/// The iPhone's and iPad's Continue watching widgets and Resume control, made from Home.
@MainActor
@Suite struct WidgetPublisherTests {
    init() { FakeLatency.duration = .zero }

    private static let address = "media.example.test"
    private static let port = "27587"
    private static let token = "secret-sign-in-token"
    private let owner = TopShelfOwner(serverID: "srv-a", userID: 7)

    /// The image URL as the real repository makes one: the server's address, here with a token to be sure it can't leak.
    private func imageURL(_ path: String?, _ size: ImageSize) -> URL? {
        path.map { URL(string: "https://\(Self.address):\(Self.port)/api/images/\(size.rawValue)\($0)?token=\(Self.token)")! }
    }

    private func store() -> WidgetStore {
        WidgetStore(folder: FileManager.default.temporaryDirectory
            .appendingPathComponent("WidgetPublisherTests-\(UUID().uuidString)", isDirectory: true)
            .appendingPathComponent("Widgets", isDirectory: true))
    }

    private func home(rows: [ScreenRow]? = nil) -> HomeData {
        HomeData(
            hero: nil,
            continueWatching: [
                ContinueItem(kind: .episode, title: "Harbor Lights", backdropPath: "/harbor.jpg", fileID: 9001, showID: 101, episodeID: 101037, season: 3, episode: 7,
                             positionMs: 23 * 60_000, durationMs: 52 * 60_000),
                ContinueItem(kind: .movie, title: "The Quiet Coast", stillPath: "/coast-still.jpg", fileID: 9002, movieID: 500, positionMs: 31 * 60_000, durationMs: 103 * 60_000),
                ContinueItem(kind: .episode, title: "Northern Line", backdropPath: "/northern.jpg", fileID: 9003, showID: 102, episodeID: 102014, season: 1, episode: 4,
                             positionMs: 0, durationMs: 48 * 60_000, next: true),
                ContinueItem(kind: .movie, title: "A Fourth", fileID: 9004, movieID: 501, positionMs: 1, durationMs: 2),
            ],
            recentlyAddedShows: [], recentlyAired: [], recentlyAddedMovies: [], recentlyReleased: [],
            totals: LibraryTotals(movies: 2, shows: 2, episodes: 9, files: 12, totalSizeBytes: 0),
            lastScannedAt: nil, movieLibraryID: 2, tvLibraryID: 1, rows: rows
        )
    }

    // MARK: What the widgets show

    @Test func continueWatchingsFirstThreeWithTheirLinesWordedAsTheBoardsWordThem() throws {
        let plan = WidgetPlan(home(), serverID: "srv-a", serverName: "Cabin server")
        #expect(plan.cards.map(\.item.title) == ["Harbor Lights", "The Quiet Coast", "Northern Line"], "three at most")
        #expect(plan.serverName == "Cabin server")

        let (episode, movie, next) = (plan.cards[0].item, plan.cards[1].item, plan.cards[2].item)
        #expect(episode.line == "S03 E07 · 29 min left")
        #expect(episode.shortLine == "S03 E07 · 29 min")
        #expect(episode.left == "29 min left")
        #expect(episode.inline == "29 min")
        #expect([episode.circleTop, episode.circleBottom] == ["29m", "left"])
        #expect(episode.spoken == "Resume Harbor Lights, season 3 episode 7, 29 minutes left")
        #expect(abs((episode.progress ?? 0) - 23.0 / 52.0) < 0.0001)

        #expect(movie.line == "1 h 12 min left")
        #expect(movie.shortLine == "1 h 12 min left")
        #expect([movie.circleTop, movie.circleBottom] == ["1:12", "left"])
        #expect(movie.spoken == "Resume The Quiet Coast, 1 hour 12 minutes left")

        #expect(next.line == "Next · S01 E04 · 48 min")
        #expect(next.shortLine == "Next · S01 E04")
        #expect(next.left == "Next · S01 E04")
        #expect(next.inline == "Next")
        #expect([next.circleTop, next.circleBottom] == ["E4", "next"])
        #expect(next.spoken == "Play Northern Line, season 1 episode 4")
        #expect(next.progress == nil, "the next episode has no bar")

        #expect(plan.cards.map(\.picturePath) == ["/harbor.jpg", "/coast-still.jpg", "/northern.jpg"], "the backdrop, else the still")
    }

    @Test func spokenLengthsAreWholeWords() {
        #expect(spokenDuration(ms: 60_000) == "1 minute")
        #expect(spokenDuration(ms: 29 * 60_000) == "29 minutes")
        #expect(spokenDuration(ms: 60 * 60_000) == "1 hour")
        #expect(spokenDuration(ms: 121 * 60_000) == "2 hours 1 minute")
    }

    @Test func eachTitlePlaysThroughALinkPublishedForItsServer() throws {
        var data = home()
        data.continueWatching[1].server = "srv-b"
        let plan = WidgetPlan(data, serverID: "srv-a", serverName: "Cabin server")
        #expect(plan.cards[0].item.play == DeepLink.play(fileID: 9001).url(publishedFor: "srv-a", source: "widget"))
        #expect(plan.cards[1].item.play == DeepLink.play(fileID: 9002).url(publishedFor: "srv-b", source: "widget"))
        #expect(plan.cards[1].item.id == "continue-srv-b/9002", "two servers' file ids can be equal")
        #expect(plan.cards[1].server == "srv-b", "its picture comes from its server")
        #expect(plan.home == DeepLink.home.url(publishedFor: "srv-a", source: "widget"))
        for link in plan.cards.map(\.item.play) + [plan.home] {
            #expect(TopShelfRules.isAppLink(link))
            #expect(DeepLink.opening(link, signedInServer: "srv-c") == nil, "never opened for another server")
        }
    }

    @Test func onlyTheServerInUsesDownloadsAreMarked() {
        var data = home()
        data.continueWatching[1].server = "srv-b"
        let plan = WidgetPlan(data, serverID: "srv-a", serverName: "Cabin server", downloaded: [9001, 9002])
        #expect(plan.cards.map(\.item.downloaded) == [true, false, false], "another server's file 9002 isn't the one downloaded")
    }

    @Test func aContinueWatchingRowHiddenFromHomeLeavesNothingToContinue() {
        let arranged = home(rows: [ScreenRow(id: "recentlyAddedShows", style: .poster, title: "Recently added · TV Shows",
                                             items: [BrowseItem(kind: .show, id: 105, libraryID: 1, title: "Copperline")])])
        #expect(WidgetPlan(arranged, serverID: "srv-a", serverName: "Cabin server").isEmpty)
    }

    @Test func theFakesFillTheWidgets() async throws {
        let plan = WidgetPlan(try await FakeLibraryRepository().home(), serverID: "fake", serverName: "Fake")
        #expect(plan.cards.count == WidgetRules.limit)
    }

    // MARK: Publishing

    @Test func publishesTheSnapshotWithPicturesSavedAsFilesAndNoAddressOrToken() async throws {
        let store = store()
        let images = WidgetImages()
        var notified = 0
        let publisher = WidgetPublisher(store: store, notify: { notified += 1 })
        let plan = WidgetPlan(home(), serverID: owner.serverID, serverName: "Cabin server")
        await publisher.publish(plan, owner: owner, images: images, imageURL: imageURL)

        #expect(notified == 1)
        let snapshot = try #require(store.current())
        #expect(snapshot.owner == owner.key)
        #expect(snapshot.answering)
        #expect(snapshot.items.count == 3)
        #expect(snapshot.items.allSatisfy { $0.picture.map { store.pictureURL($0) != nil } == true })
        #expect(images.requested.count == 3, "the pictures were fetched with the app's sign-in")
        #expect(images.requested.allSatisfy { $0.path.contains("/w780/") })

        // Nothing the extension or the system can read names the server's
        // address, its port, an image's web address, the sign-in or the person.
        var everything = try Data(contentsOf: store.folder.appendingPathComponent("snapshot.json"))
        everything.append(Data(store.pictureNames().joined(separator: "\n").utf8))
        let text = String(decoding: everything, as: UTF8.self)
        for secret in [Self.address, Self.port, Self.token, "http", "/api/images", "srv-a|7", "\"7\""] {
            #expect(!text.contains(secret), "found \(secret)")
        }
        for link in snapshot.items.map(\.play) + [snapshot.home] {
            #expect(URLComponents(url: link, resolvingAgainstBaseURL: false)?.queryItems?.allSatisfy { TopShelfRules.linkQueryNames.contains($0.name) } == true)
        }

        // The same Continue watching again: nothing written, the system not told.
        await publisher.publish(plan, owner: owner, images: images, imageURL: imageURL)
        #expect(notified == 1)
        #expect(images.requested.count == 3)
    }

    @Test func savedPicturesAreNotFetchedAgain() async throws {
        let store = store()
        let images = WidgetImages()
        let publisher = WidgetPublisher(store: store, notify: {})
        await publisher.publish(WidgetPlan(home(), serverID: owner.serverID, serverName: "Cabin server"), owner: owner, images: images, imageURL: imageURL)
        var changed = home()
        changed.continueWatching[0].positionMs += 60_000
        await publisher.publish(WidgetPlan(changed, serverID: owner.serverID, serverName: "Cabin server"), owner: owner, images: images, imageURL: imageURL)
        #expect(images.requested.count == 3)
        #expect(store.current()?.items[0].line == "S03 E07 · 28 min left")
    }

    @Test func anotherServersPictureComesFromThatServer() async throws {
        let store = store()
        var data = home()
        data.continueWatching[1].server = "srv-b"
        let images = WidgetImages()
        var asked: [String] = []
        await WidgetPublisher(store: store, notify: {}).publish(
            WidgetPlan(data, serverID: owner.serverID, serverName: "Cabin server"), owner: owner, images: images, imageURL: imageURL,
            imageOn: { path, _, server in asked.append(server); return path.map { URL(string: "https://other.example.test/api/images/w780\($0)")! } }
        )
        #expect(asked == ["srv-b"])
        #expect(images.requested.map(\.host) == [Self.address, "other.example.test", Self.address])
    }

    @Test func nothingToContinueIsWrittenSoTheWidgetsDontAskToSignIn() async throws {
        let store = store()
        var notified = 0
        let publisher = WidgetPublisher(store: store, notify: { notified += 1 })
        await publisher.publish(WidgetPlan(home(), serverID: owner.serverID, serverName: "Cabin server"), owner: owner, images: WidgetImages(), imageURL: imageURL)
        var empty = home()
        empty.continueWatching = []
        await publisher.publish(WidgetPlan(empty, serverID: owner.serverID, serverName: "Cabin server"), owner: owner, images: WidgetImages(), imageURL: imageURL)
        let snapshot = try #require(store.current())
        #expect(snapshot.items.isEmpty)
        #expect(store.pictureNames().isEmpty, "the old pictures go")
        #expect(WidgetContent(snapshot).state == .nothing)
        #expect(notified == 2)
    }

    @Test func signingOutOrSwitchingClearsTheWidgets() async throws {
        let store = store()
        var notified = 0
        let publisher = WidgetPublisher(store: store, notify: { notified += 1 })
        await publisher.publish(WidgetPlan(home(), serverID: owner.serverID, serverName: "Cabin server"), owner: owner, images: WidgetImages(), imageURL: imageURL)
        #expect(notified == 1)

        publisher.signedIn(owner)
        #expect(store.stored() != nil, "the same person keeps it")
        #expect(notified == 1)

        publisher.signedIn(TopShelfOwner(serverID: "srv-a", userID: 8))
        #expect(store.stored() == nil, "another person on the server")
        #expect(store.pictureNames().isEmpty)
        #expect(notified == 2)

        let other = TopShelfOwner(serverID: "srv-b", userID: 7)
        await publisher.publish(WidgetPlan(home(), serverID: "srv-b", serverName: "Studio"), owner: other, images: WidgetImages(), imageURL: imageURL)
        #expect(store.stored() != nil)
        publisher.signedIn(nil)
        #expect(store.stored() == nil, "signed out")
        #expect(WidgetContent(store.current()).state == .signedOut)
        #expect(notified == 4)

        publisher.signedIn(nil)
        #expect(notified == 4, "nothing more to clear")
    }

    @Test func aSnapshotLeftByAnotherAccountIsClearedAtLaunch() async throws {
        let store = store()
        await WidgetPublisher(store: store, notify: {}).publish(WidgetPlan(home(), serverID: owner.serverID, serverName: "Cabin server"), owner: owner, images: WidgetImages(), imageURL: imageURL)
        let relaunched = WidgetPublisher(store: store, notify: {})
        relaunched.signedIn(TopShelfOwner(serverID: "srv-b", userID: 1))
        #expect(store.stored() == nil)
    }

    @Test func aSnapshotClearedByASignOutIsWrittenAgainForTheSamePlan() async throws {
        let store = store()
        let publisher = WidgetPublisher(store: store, notify: {})
        let plan = WidgetPlan(home(), serverID: owner.serverID, serverName: "Cabin server")
        await publisher.publish(plan, owner: owner, images: WidgetImages(), imageURL: imageURL)
        store.clear()
        await publisher.publish(plan, owner: owner, images: WidgetImages(), imageURL: imageURL)
        #expect(store.stored() != nil)
    }

    @Test func nothingIsWrittenForSomeoneWhoSignedOutWhileItsPicturesLoaded() async throws {
        let store = store()
        let publisher = WidgetPublisher(store: store, notify: {})
        let images = WidgetImages()
        images.onRequest = { @MainActor in publisher.signedIn(nil) }
        await publisher.publish(WidgetPlan(home(), serverID: owner.serverID, serverName: "Cabin server"), owner: owner, images: images, imageURL: imageURL)
        #expect(store.stored() == nil)
        #expect(store.pictureNames().isEmpty, "nor their pictures")
    }

    @Test func aServerThatStopsAnsweringKeepsTheListAndMarksIt() async throws {
        let store = store()
        var notified = 0
        let publisher = WidgetPublisher(store: store, notify: { notified += 1 })
        let plan = WidgetPlan(home(), serverID: owner.serverID, serverName: "Cabin server", downloaded: [9002])
        await publisher.publish(plan, owner: owner, images: WidgetImages(), imageURL: imageURL)

        publisher.answering(false, owner: owner)
        let offline = try #require(store.current())
        #expect(!offline.answering)
        #expect(offline.items.count == 3, "the last list is kept")
        #expect(WidgetContent(offline).state == .offline)
        #expect(notified == 2)

        publisher.answering(false, owner: owner)
        #expect(notified == 2, "unchanged: not written again")

        // Home publishing again while it isn't answering keeps it marked.
        var changed = home()
        changed.continueWatching[0].positionMs += 60_000
        await publisher.publish(WidgetPlan(changed, serverID: owner.serverID, serverName: "Cabin server", downloaded: [9002]), owner: owner, images: WidgetImages(), imageURL: imageURL)
        #expect(store.current()?.answering == false)

        publisher.answering(true, owner: owner)
        #expect(store.current()?.answering == true)
        #expect(notified == 4)
    }

    @Test func answeringIsForgottenWithTheAccount() async throws {
        let store = store()
        let publisher = WidgetPublisher(store: store, notify: {})
        publisher.answering(false, owner: owner)
        let other = TopShelfOwner(serverID: "srv-b", userID: 1)
        await publisher.publish(WidgetPlan(home(), serverID: "srv-b", serverName: "Studio"), owner: other, images: WidgetImages(), imageURL: imageURL)
        #expect(store.current()?.answering == true, "another server's answer isn't this one's")
    }

    @Test func withoutAnAppGroupNothingIsPublished() async {
        var notified = 0
        let publisher = WidgetPublisher(store: nil, notify: { notified += 1 })
        await publisher.publish(WidgetPlan(home(), serverID: owner.serverID, serverName: "Cabin server"), owner: owner, images: WidgetImages(), imageURL: imageURL)
        publisher.answering(false, owner: owner)
        publisher.signedIn(nil)
        #expect(notified == 0)
    }
}

/// Answers every image with a few JPEG bytes and records what was asked.
@MainActor
private final class WidgetImages: ImageLoader {
    private(set) var requested: [URL] = []
    var onRequest: (@MainActor () -> Void)?

    nonisolated func data(for url: URL) async throws -> Data {
        await MainActor.run {
            requested.append(url)
            onRequest?()
            return Data([0xFF, 0xD8, 0xFF, 0xE0, UInt8(requested.count)])
        }
    }
}
