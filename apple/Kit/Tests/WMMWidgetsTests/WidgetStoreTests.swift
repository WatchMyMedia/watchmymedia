import Foundation
import Testing
import WMMTopShelf
@testable import WMMWidgets

/// The widgets' snapshot in the App Group: what may be in it, reading it
/// back, clearing it, and the Resume control's press in the app.
@Suite struct WidgetStoreTests {
    private let store = WidgetStore(folder: FileManager.default.temporaryDirectory
        .appendingPathComponent("WidgetStoreTests-\(UUID().uuidString)", isDirectory: true)
        .appendingPathComponent("Widgets", isDirectory: true))
    private let home = URL(string: "watchmymedia://home?source=widget&server=srv-a")!

    private func item(_ file: Int, play: String? = nil, picture: String? = nil, progress: Double? = 0.5) -> WidgetItem {
        WidgetItem(id: "continue-\(file)", title: "Title \(file)", line: "l", shortLine: "s", left: "29 min left", inline: "29 min",
                   circleTop: "29m", circleBottom: "left", spoken: "Resume Title \(file)", progress: progress, picture: picture,
                   play: URL(string: play ?? "watchmymedia://play/\(file)?source=widget&server=srv-a")!)
    }

    @Test func writesAndReadsBackWithItsPictures() throws {
        try store.savePicture(Data([0xFF, 0xD8, 0xFF]), as: "0011223344556677.jpg")
        try store.write(WidgetSnapshot(writtenAt: Date(), owner: "o", serverName: "Cabin server", items: [item(1, picture: "0011223344556677.jpg"), item(2, picture: "8899aabbccddeeff.jpg")], home: home))
        let snapshot = try #require(store.current())
        #expect(snapshot.items.map(\.title) == ["Title 1", "Title 2"])
        #expect(snapshot.items[0].picture == "0011223344556677.jpg")
        #expect(snapshot.items[1].picture == nil, "its file isn't there")
        #expect(store.storedOwner() == "o")
        #expect(store.savedPictureName(path: "/x.jpg", size: "w780") == nil)
    }

    @Test func onlyTheAppsOwnLinksAndBarePictureNamesGetIn() throws {
        try store.write(WidgetSnapshot(writtenAt: Date(), owner: "o", serverName: "Cabin server", items: [
            item(1, play: "https://media.example.test:27587/api/files/1/stream?token=secret"),
            item(2, play: "watchmymedia://play/2?source=widget&token=secret"),
            item(3, picture: "../../etc/passwd", progress: 3),
            item(4), item(5),
        ], home: home))
        let snapshot = try #require(store.stored())
        #expect(snapshot.items.map(\.id) == ["continue-3", "continue-4", "continue-5"], "three at most, none with another's link")
        #expect(snapshot.items[0].picture == nil)
        #expect(snapshot.items[0].progress == 1)

        let elsewhere = WidgetSnapshot(writtenAt: Date(), owner: "o", serverName: "s", items: [], home: URL(string: "https://media.example.test")!)
        #expect(throws: (any Error).self) { try store.write(elsewhere) }
    }

    @Test func writingRemovesThePicturesNoLongerNamed() throws {
        try store.savePicture(Data([1]), as: "0000000000000001.jpg")
        try store.savePicture(Data([2]), as: "0000000000000002.jpg")
        try store.write(WidgetSnapshot(writtenAt: Date(), owner: "o", serverName: "s", items: [item(1, picture: "0000000000000002.jpg")], home: home))
        #expect(store.pictureNames() == ["0000000000000002.jpg"])
        #expect(store.savedPictureName(path: "/x.jpg", size: "w780") == nil)
    }

    @Test func clearingRemovesEverything() throws {
        try store.savePicture(Data([1]), as: "0000000000000001.jpg")
        try store.write(WidgetSnapshot(writtenAt: Date(), owner: "o", serverName: "s", items: [item(1, picture: "0000000000000001.jpg")], home: home))
        #expect(store.clear())
        #expect(store.stored() == nil)
        #expect(store.storedOwner() == nil)
        #expect(store.pictureNames().isEmpty)
        #expect(!store.clear(), "nothing left to clear")
    }

    @Test func anotherFormatIsNotShown() throws {
        var snapshot = WidgetSnapshot(writtenAt: Date(), owner: "o", serverName: "s", items: [item(1)], home: home)
        snapshot.format = WidgetSnapshot.format + 1
        try FileManager.default.createDirectory(at: store.folder, withIntermediateDirectories: true)
        try WidgetStore.encoder.encode(snapshot).write(to: store.snapshotURL)
        #expect(store.current() == nil)
        #expect(store.storedOwner() == "o", "but it is still someone's, to clear")
    }

    @Test func aSavedPictureIsFoundByItsPathAndSize() throws {
        let name = TopShelfRules.pictureName(path: "/harbor.jpg", size: "w780", data: Data([0x89, 0x50, 0x4E, 0x47]))
        try store.savePicture(Data([0x89, 0x50, 0x4E, 0x47]), as: name)
        #expect(store.savedPictureName(path: "/harbor.jpg", size: "w780") == name)
        #expect(name.hasSuffix(".png"))
        #expect(store.savedPictureName(path: "/harbor.jpg", size: "w300") == nil)
    }

    @MainActor
    @Test func theControlsPressOpensItsLinkOnceTheAppCan() {
        let handoff = WidgetHandoff()
        let snapshot = WidgetSnapshot(writtenAt: Date(), owner: "o", serverName: "s", items: [item(7)], home: home)
        handoff.resume(snapshot)
        var opened: [URL] = []
        handoff.open = { opened.append($0) }
        #expect(opened == [URL(string: "watchmymedia://play/7?source=widget&server=srv-a")!], "a press that launched the app waits for it")
        handoff.resume(nil)
        #expect(opened.last == URL(string: "watchmymedia://home")!)
    }
}
