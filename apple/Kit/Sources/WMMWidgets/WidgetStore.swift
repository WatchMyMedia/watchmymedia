import Foundation
import WMMTopShelf

/// The widgets' folder in the App Group: `Widgets/snapshot.json` and the
/// pictures beside it in `Widgets/Pictures/`. The app writes and clears it;
/// the extension reads it. No modification dates are read, so neither side
/// uses an API the privacy manifest would have to declare.
public struct WidgetStore: Sendable {
    public let folder: URL

    public init(folder: URL) {
        self.folder = folder
    }

    /// The store in the App Group's container; nil when the build has no
    /// App Group (an unsigned build on a device, where nothing runs anyway).
    public static func appGroup(_ group: String = WidgetRules.appGroup) -> WidgetStore? {
        FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: group)
            .map { WidgetStore(folder: $0.appendingPathComponent("Widgets", isDirectory: true)) }
    }

    var snapshotURL: URL { folder.appendingPathComponent("snapshot.json") }
    var picturesFolder: URL { folder.appendingPathComponent("Pictures", isDirectory: true) }

    // MARK: Reading (the extension, and the app before it writes)

    /// The snapshot as the widgets show it: nil when there is none (no one
    /// signed in), when it can't be read or is of another format. Pictures
    /// whose file has gone are dropped from their items.
    public func current() -> WidgetSnapshot? {
        guard var shown = stored()?.validated() else { return nil }
        for i in shown.items.indices where shown.items[i].picture.map({ pictureURL($0) == nil }) == true {
            shown.items[i].picture = nil
        }
        return shown
    }

    /// The snapshot on disk in this format, as written.
    public func stored() -> WidgetSnapshot? {
        guard let data = try? Data(contentsOf: snapshotURL),
              let snapshot = try? Self.decoder.decode(WidgetSnapshot.self, from: data),
              snapshot.format == WidgetSnapshot.format else { return nil }
        return snapshot
    }

    /// The owner key of whatever snapshot is on disk, in any format; nil when there is none.
    public func storedOwner() -> String? {
        guard let data = try? Data(contentsOf: snapshotURL) else { return nil }
        struct Owner: Decodable { var owner: String? }
        return (try? JSONDecoder().decode(Owner.self, from: data))?.owner ?? ""
    }

    /// A picture's file, when it is there.
    public func pictureURL(_ name: String) -> URL? {
        guard TopShelfRules.isPictureName(name) else { return nil }
        let url = picturesFolder.appendingPathComponent(name)
        return FileManager.default.fileExists(atPath: url.path) ? url : nil
    }

    /// The name a picture of `path` at `size` was saved under, when it is here.
    public func savedPictureName(path: String, size: String) -> String? {
        TopShelfRules.savedPictureName(path: path, size: size) { pictureURL($0) != nil }
    }

    // MARK: Writing (the app)

    /// Saves a picture's bytes under `name`.
    public func savePicture(_ data: Data, as name: String) throws {
        guard TopShelfRules.isPictureName(name) else { throw CocoaError(.fileWriteInvalidFileName) }
        try FileManager.default.createDirectory(at: picturesFolder, withIntermediateDirectories: true)
        try data.write(to: picturesFolder.appendingPathComponent(name), options: .atomic)
    }

    /// Writes the snapshot (validated first), then removes the pictures it no
    /// longer names. One whose Home link isn't the app's own isn't written.
    public func write(_ snapshot: WidgetSnapshot) throws {
        guard let snapshot = snapshot.validated() else { throw CocoaError(.fileWriteInvalidFileName) }
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        try Self.encoder.encode(snapshot).write(to: snapshotURL, options: .atomic)
        let keep = snapshot.pictures
        for name in pictureNames() where !keep.contains(name) {
            try? FileManager.default.removeItem(at: picturesFolder.appendingPathComponent(name))
        }
    }

    /// Removes the snapshot and every picture. True when there was something to remove.
    @discardableResult
    public func clear() -> Bool {
        guard FileManager.default.fileExists(atPath: folder.path) else { return false }
        try? FileManager.default.removeItem(at: folder)
        return true
    }

    /// The picture files on disk.
    public func pictureNames() -> [String] {
        (try? FileManager.default.contentsOfDirectory(atPath: picturesFolder.path)) ?? []
    }

    static var encoder: JSONEncoder {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return encoder
    }

    static var decoder: JSONDecoder {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        return decoder
    }
}
