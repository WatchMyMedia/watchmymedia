import Foundation
import WMMModel
import WMMTopShelf
import WMMWidgets

/// What the iPhone's and iPad's Continue watching widgets and Resume control
/// show, made from Home: Continue watching's first few, as Home has it
/// (every server's, one card a title), each with its lines worded here, its
/// picture, whether a downloaded copy of it is on this device, and a link
/// the app publishes for the server it is on that plays it. A row the
/// person hid from Home isn't in the widgets either, as on the Top Shelf.
public struct WidgetPlan: Hashable, Sendable {
    public struct Card: Hashable, Sendable {
        /// The item, without its picture's file yet.
        public var item: WidgetItem
        /// The server's image path the picture is made from, at ``WidgetPlan/pictureSize``.
        public var picturePath: String?
        /// The server the card is on when it isn't the one in use: its picture comes from there.
        public var server: String?
    }

    /// Big enough for StandBy's, which fills half the screen.
    public static let pictureSize = ImageSize.w780

    public var cards: [Card]
    public var serverName: String
    /// Home, published for the server in use.
    public var home: URL

    public var isEmpty: Bool { cards.isEmpty }

    /// The widgets for `home`, its links published for `serverID`. `downloaded`
    /// holds the files of the server in use this device has a finished download of.
    public init(_ home: HomeData, serverID: String, serverName: String, downloaded: Set<Int> = []) {
        let continuing: [ContinueItem] = if let rows = home.rows {
            rows.first { $0.id == "continue" && $0.style == .continue }?.continueItems ?? []
        } else {
            home.continueWatching
        }
        cards = continuing.prefix(WidgetRules.limit).map { item in
            let server = item.server ?? serverID
            return Card(
                item: WidgetItem(
                    id: "continue-\(item.id)", title: item.title, line: item.remainingLine, shortLine: item.widgetShortLine,
                    left: item.widgetLeft, inline: item.widgetInline, circleTop: item.widgetCircle.top, circleBottom: item.widgetCircle.bottom,
                    spoken: item.widgetSpoken, progress: item.shownProgress,
                    downloaded: item.server == nil && downloaded.contains(item.fileID),
                    play: DeepLink.play(fileID: item.fileID).url(publishedFor: server, source: WidgetRules.linkSource)
                ),
                picturePath: item.backdropPath ?? item.stillPath, server: item.server
            )
        }
        self.serverName = serverName
        self.home = DeepLink.home.url(publishedFor: serverID, source: WidgetRules.linkSource)
    }
}

extension ContinueItem {
    /// The episode's code, "S03 E07"; nil for a movie or an episode without numbers.
    private var widgetCode: String? {
        kind == .episode ? season.flatMap { s in episode.map { episodeCode(season: s, episode: $0) } } : nil
    }

    /// The medium widget's card, which has less room than ``remainingLine``:
    /// "S03 E07 · 29 min" partway through an episode, "1 h 12 min left" for a
    /// movie, "Next · S01 E04" (or "New · …") for the next episode.
    public var widgetShortLine: String {
        if let nextWord { return [nextWord, widgetCode].compactMap { $0 }.joined(separator: " · ") }
        guard let widgetCode else { return formatRemaining(ms: remainingMs) }
        return "\(widgetCode) · \(formatDuration(ms: remainingMs))"
    }

    /// The Resume control's line: "29 min left", or "Next · S01 E04".
    public var widgetLeft: String {
        if let nextWord { return [nextWord, widgetCode].compactMap { $0 }.joined(separator: " · ") }
        return formatRemaining(ms: remainingMs)
    }

    /// After the title on the Lock Screen's line: "29 min", "Next".
    public var widgetInline: String { nextWord ?? formatDuration(ms: remainingMs) }

    /// The Lock Screen's circle, inside its bar: "29m" over "left", "1:12"
    /// over "left" from an hour, and "E4" over "next" (or "new") for the next episode.
    public var widgetCircle: (top: String, bottom: String) {
        if let nextWord {
            return (episode.map { "E\($0)" } ?? nextWord, episode == nil ? "" : nextWord.lowercased())
        }
        let minutes = Int((Double(remainingMs) / 60_000).rounded())
        let top = minutes < 60 ? "\(minutes)m" : String(format: "%d:%02d", minutes / 60, minutes % 60)
        return (top, "left")
    }

    /// What VoiceOver reads for the card: "Resume Harbor Lights, season 3
    /// episode 7, 29 minutes left", "Play Northern Line, season 1 episode 4".
    public var widgetSpoken: String {
        let episodeWords = kind == .episode ? season.flatMap { s in episode.map { "season \(s) episode \($0)" } } : nil
        let left = next ? nil : "\(spokenDuration(ms: remainingMs)) left"
        return ["\(playLabel) \(title)", episodeWords, left].compactMap { $0 }.joined(separator: ", ")
    }
}

/// "29 minutes", "1 minute", "1 hour 12 minutes", "2 hours": a length read
/// out, rounded to the minute as ``formatDuration(ms:)`` rounds it.
public func spokenDuration(ms: Int) -> String {
    let minutes = Int((Double(max(ms, 0)) / 60_000).rounded())
    let h = minutes / 60, m = minutes % 60
    func unit(_ n: Int, _ word: String) -> String { "\(n) \(word)\(n == 1 ? "" : "s")" }
    if h > 0 && m > 0 { return "\(unit(h, "hour")) \(unit(m, "minute"))" }
    if h > 0 { return unit(h, "hour") }
    return unit(m, "minute")
}

/// Writes the widgets' snapshot into the App Group whenever Home's Continue
/// watching changes, saving each picture as a file there, and tells the
/// system to draw the widgets and the control again. It clears it when the
/// person signs out or another person or server is signed in, and marks it
/// when the server in use stops or starts answering. The pictures are
/// fetched with the app's own sign-in and saved as bytes: no address, token
/// or image URL goes into the group, so the extension and the system see
/// none (``WidgetRules``).
@MainActor
public final class WidgetPublisher {
    private let store: WidgetStore?
    private let notify: @MainActor () -> Void
    private let now: @MainActor () -> Date
    private var owner: TopShelfOwner?
    /// Whether the server in use answered when last asked, for ``owner``.
    private var answering = true
    /// What was last written for ``owner``.
    private var published: WidgetPlan?

    /// - Parameters:
    ///   - store: the App Group's folder; nil (no App Group) publishes nothing.
    ///   - notify: tells the system the widgets and the control changed.
    public init(store: WidgetStore?, notify: @escaping @MainActor () -> Void, now: @escaping @MainActor () -> Date = { Date() }) {
        self.store = store
        self.notify = notify
        self.now = now
    }

    /// Who is signed in now; nil when no one is. A snapshot that isn't
    /// theirs (a sign-out, another person, another server) is cleared, and
    /// the widgets say to sign in, or show theirs once Home publishes it.
    public func signedIn(_ owner: TopShelfOwner?) {
        if owner != self.owner {
            self.owner = owner
            published = nil
            answering = true
        }
        guard let store, let stored = store.storedOwner(), stored != owner?.key else { return }
        if store.clear() { notify() }
    }

    /// Whether the server in use answered when the app asked: when it
    /// didn't, the widgets keep their titles, dimmed, and what is downloaded
    /// still plays. Rewrites the snapshot only when that changed.
    public func answering(_ answering: Bool, owner: TopShelfOwner) {
        signedIn(owner)
        self.answering = answering
        guard let store, var stored = store.stored(), stored.owner == owner.key, stored.answering != answering else { return }
        stored.answering = answering
        do {
            try store.write(stored)
            notify()
        } catch {
            // The App Group couldn't be written; the widgets keep what they had.
        }
    }

    /// Publishes `plan` for `owner`: fetches the pictures it hasn't saved yet
    /// (another server's card's from that server, through `imageOn`), then
    /// writes the snapshot and tells the system. Nothing is written if the
    /// person changed meanwhile or the task was cancelled (Home changed
    /// again). A plan with nothing in it is written too: the widgets then
    /// say there is nothing to continue.
    public func publish(_ plan: WidgetPlan, owner: TopShelfOwner, images: any ImageLoader,
                        imageURL: @MainActor (String?, ImageSize) -> URL?,
                        imageOn: @MainActor (String?, ImageSize, String) -> URL? = { _, _, _ in nil }) async {
        signedIn(owner)
        guard let store, published != plan || store.storedOwner() != owner.key else { return }
        var items: [WidgetItem] = []
        for card in plan.cards {
            var item = card.item
            if let path = card.picturePath {
                if let server = card.server {
                    item.picture = await picture(path: path, store: store, images: images, imageURL: { imageOn($0, $1, server) })
                } else {
                    item.picture = await picture(path: path, store: store, images: images, imageURL: imageURL)
                }
            }
            items.append(item)
        }
        guard self.owner == owner else {
            // Signed out or switched while the pictures loaded: none of theirs is kept.
            if store.storedOwner() == nil { store.clear() }
            return
        }
        guard !Task.isCancelled else { return }
        do {
            try store.write(WidgetSnapshot(writtenAt: now(), owner: owner.key, serverName: plan.serverName, answering: answering, items: items, home: plan.home))
            published = plan
            notify()
        } catch {
            // The App Group couldn't be written; the widgets keep what they had.
        }
    }

    /// The saved picture's file name, fetching and saving it first if needed; nil when it can't be had.
    private func picture(path: String, store: WidgetStore, images: any ImageLoader,
                         imageURL: @MainActor (String?, ImageSize) -> URL?) async -> String? {
        let size = WidgetPlan.pictureSize
        if let saved = store.savedPictureName(path: path, size: size.rawValue) { return saved }
        guard let url = imageURL(path, size), let data = try? await images.data(for: url), !data.isEmpty, !Task.isCancelled else { return nil }
        let name = TopShelfRules.pictureName(path: path, size: size.rawValue, data: data)
        do {
            try store.savePicture(data, as: name)
            return name
        } catch {
            return nil
        }
    }
}
