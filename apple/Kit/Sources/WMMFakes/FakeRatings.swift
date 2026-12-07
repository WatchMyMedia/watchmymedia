import WMMModel

/// Review scores as a server at API level 43 sends them while an admin has
/// ratings on (`-fakesRatings`), worded as the server words them, with the
/// numbers the design uses. The admin chose RT, RT Audience, IMDb,
/// Metacritic and Letterboxd, in that order; each title has what it has:
///
/// - Dead Reckoning Bay and Harbor Lights: four, the default line;
/// - Ninety Fathoms: all five, so the phone's line wraps;
/// - Signal to Noise (Recently released's first card) and The Quiet
///   Meridian: IMDb's alone, which leads where one score shows;
/// - every other title: none, so it keeps TMDB's star.
///
/// Every movie and show page carries TMDB's own score worded the same way
/// (``tmdb(_:)``), with or without `-fakesRatings`, as such a server sends it
/// whether scores are on or off.
public enum FakeRatings {
    /// The movie's scores in the admin's order; empty for none.
    public static func movie(id: Int) -> [ReviewScore] {
        switch id {
        case 500: [rt(92), audience(88), imdb("7.8"), metacritic(73)]
        case 502: [rt(92), audience(88), imdb("7.8"), metacritic(73), letterboxd("4.1")]
        case 504: [imdb("7.8")]
        default: []
        }
    }

    /// The show's scores in the admin's order; empty for none.
    public static func show(id: Int) -> [ReviewScore] {
        switch id {
        case 100: [rt(96), audience(91), imdb("8.4"), metacritic(81)]
        case 101: [imdb("8.4")]
        default: []
        }
    }

    /// TMDB's score as a page carries it (`tmdbRating`): the title's vote
    /// average in the server's words, "The Movie Database, 6.5 out of 10";
    /// nil for a title with none.
    public static func tmdb(_ rating: Double?) -> ReviewScore? {
        guard let rating, rating > 0 else { return nil }
        let n = String(format: "%.1f", rating)
        return ReviewScore(source: "tmdb", label: "TMDB", display: n, spoken: "The Movie Database, \(n) out of 10")
    }

    /// The card with its lead score, the first of its scores, as cards carry it.
    public static func withLead(_ item: BrowseItem) -> BrowseItem {
        var copy = item
        copy.leadRating = switch item.kind {
        case .movie: movie(id: item.id).first
        case .show: show(id: item.id).first
        case .unmatched: nil
        }
        return copy
    }

    private static func rt(_ n: Int) -> ReviewScore {
        ReviewScore(source: "tomatoes", label: "RT", display: "\(n)%", spoken: "Rotten Tomatoes, \(n) percent")
    }

    private static func audience(_ n: Int) -> ReviewScore {
        ReviewScore(source: "popcorn", label: "RT Audience", display: "\(n)%", spoken: "Rotten Tomatoes audience, \(n) percent")
    }

    private static func imdb(_ n: String) -> ReviewScore {
        ReviewScore(source: "imdb", label: "IMDb", display: n, spoken: "IMDb, \(n) out of 10")
    }

    private static func metacritic(_ n: Int) -> ReviewScore {
        ReviewScore(source: "metacritic", label: "Metacritic", display: "\(n)", spoken: "Metacritic, \(n) out of 100")
    }

    private static func letterboxd(_ n: String) -> ReviewScore {
        ReviewScore(source: "letterboxd", label: "Letterboxd", display: n, spoken: "Letterboxd, \(n) out of 5")
    }
}
