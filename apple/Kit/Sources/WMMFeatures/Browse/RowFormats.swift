import Foundation
import WMMModel

// A row of titles (Recently added, Recently released, lists, watchlists) is
// drawn as posters or wide cards, as each person chooses in Edit rows, from
// ServerFeatures.rowFormats. The words for the two formats, the same in the
// iPhone and iPad editor and Apple TV's Home rows, and what a wide card says.

/// How the two formats are named.
public enum RowFormatWords {
    /// "Posters", "Wide cards": the menu's choices and the end of a row's line.
    public static func name(_ style: RowStyle) -> String {
        style == .wide ? "Wide cards" : "Posters"
    }

    /// The line under each choice in the iPhone and iPad menu.
    public static func detail(_ style: RowStyle) -> String {
        style == .wide ? "Each title’s backdrop, fewer across" : "Tall pictures, more across"
    }

    /// The menu's heading, and what VoiceOver says for its button with the
    /// format as its value: "Show Movies · Recently added as".
    public static func menuTitle(_ rowTitle: String) -> String { "Show \(rowTitle) as" }

    /// The other format, which Apple TV's button turns the row to.
    public static func other(_ style: RowStyle) -> RowStyle { style == .wide ? .poster : .wide }

    /// Apple TV's button among the row's: "Show as wide cards" while the row
    /// is posters, "Show as posters" while it is wide.
    public static func tvAction(from style: RowStyle) -> String {
        other(style) == .wide ? "Show as wide cards" : "Show as posters"
    }

    /// What VoiceOver says for Apple TV's button: "Show Top rated this year as wide cards".
    public static func tvActionLabel(_ rowTitle: String, from style: RowStyle) -> String {
        "Show \(rowTitle) as \(name(other(style)).lowercased())"
    }
}

extension ScreenRow {
    /// The date on a wide card's picture: only in Recently released, where it
    /// is the point of the row. "Oct 17, 2026".
    public func wideCardDate(_ item: BrowseItem) -> String? {
        isRecentlyReleased ? formatDate(item.releaseDate) : nil
    }

    /// The line under a wide card's title: what a poster in this row says
    /// (when it was added, a show's newest episode, a movie's year and running
    /// time); none in Recently released, whose date is on the picture.
    public func wideCardLine(_ item: BrowseItem) -> String? {
        // Tonight's picks say why each was picked, in the model's own words.
        if isTonight, let reason = item.reason { return reason }
        return isRecentlyReleased ? nil : item.gridSubtitle
    }
}
