import Foundation
import WMMModel

/// What a show or movie card on Apple TV carries on its picture for how far
/// the person is through it, on every TV screen that draws one: Home, the
/// libraries, Search and More like this. No card says New: a show counts
/// what is left to watch, which says more, and a movie card means the same
/// everywhere. A show page's episodes and the guide keep New.
///
/// A show's card has, at its top right, a round gold count of the episodes
/// left when there are two or more (as it is: 142, not 99+), and nothing for
/// one left or a show of one episode; the tick when every episode is
/// watched. Along its bottom, a gold bar for the share of its episodes
/// watched, while it is started and not finished: episodes, not minutes, so
/// a half-watched episode doesn't move it (its card in Continue watching
/// says that). The count and the bar come from ``BrowseItem/unwatchedCount``
/// and ``BrowseItem/episodeCount``, which servers send from API level 34; an
/// older server sends no count, and the card draws neither (its tick
/// stays). A movie keeps the tick or its bar, as before.
public struct TVCardMarks: Hashable, Sendable {
    /// The episodes left, in the round badge: two or more, else nil.
    public var count: Int?
    /// The tick: watched, every episode of a show.
    public var watched: Bool
    /// The gold bar along the bottom, 0 to 1: a show's share of episodes
    /// watched, a movie's place. Nil for none.
    public var progress: Double?
    /// What VoiceOver says after the title, where the card's words don't
    /// already: "6 episodes left", "1 episode left". The badge itself is
    /// silent; the tick says "Watched" itself.
    public var episodesLeft: String?

    public init(count: Int? = nil, watched: Bool = false, progress: Double? = nil, episodesLeft: String? = nil) {
        self.count = count
        self.watched = watched
        self.progress = progress
        self.episodesLeft = episodesLeft
    }

    public init(_ item: BrowseItem) {
        guard item.kind == .show else {
            // A movie or an unmatched file: the tick, or its place, as before.
            let place = item.progress.flatMap { $0 > 0 && !item.watched ? min($0, 1) : nil }
            self.init(watched: item.watched, progress: place)
            return
        }
        guard let left = item.unwatchedCount.map({ max($0, 0) }) else {
            // A show from a server below API level 34: the tick, and no bar,
            // which only the count could make a share of episodes.
            self.init(watched: item.watched)
            return
        }
        let episodes = item.episodeCount ?? 0
        let seen = max(episodes - left, 0)
        let finished = item.watched || (left == 0 && episodes > 0)
        self.init(
            count: left >= 2 && !finished ? left : nil,
            watched: finished,
            progress: episodes > 0 && seen > 0 && left > 0 ? Double(seen) / Double(episodes) : nil,
            episodesLeft: finished || left == 0 ? nil : "\(plural(left, "episode")) left"
        )
    }

    /// What VoiceOver says after the title for a card that names its own
    /// marks: "6 episodes left", "Watched", or nothing.
    public var spoken: String? { watched ? "Watched" : episodesLeft }
}
