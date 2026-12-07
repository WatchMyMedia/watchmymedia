import Foundation

// How numbers, times, dates and media facts are written for people. Shared
// by every screen (and the Apple TV app), and worded as the Android app words
// them (android/core/model/.../Formats.kt and MediaLabels.kt), so the apps read alike.

/// "S03 E07".
public func episodeCode(season: Int, episode: Int) -> String {
    String(format: "S%02d E%02d", season, episode)
}

/// The episode's own title: "" when it has none, or when it only says
/// "Episode 7" for its own number, as TMDB names an episode until it has a
/// title. A line that already gives the number would otherwise say it twice
/// ("S03 E07 · Episode 7"), so lines that put a title beside its number take
/// it from here. "Episode 27" on episode 3 stays, as it says something the
/// number doesn't. A title that stands alone keeps "Episode 7".
public func ownTitle(_ title: String?, number: Int?) -> String {
    let trimmed = (title ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    guard let number, let match = trimmed.wholeMatch(of: /(?i)episode\s+0*(\d+)/), Int(match.1) == number else { return trimmed }
    return ""
}

/// "S03 E07 · The Long Dark", or "S03 E07" while the episode has no title of
/// its own.
public func episodeCodeAndTitle(season: Int, episode: Int, title: String?) -> String {
    let own = ownTitle(title, number: episode)
    let code = episodeCode(season: season, episode: episode)
    return own.isEmpty ? code : "\(code) · \(own)"
}

/// A line that leads with an episode's code, as the server's Continue
/// watching line does ("S03E07 The Long Dark") and the apps' do ("S03 E07 ·
/// The Long Dark"), with the title dropped when it is not the episode's own:
/// "S03E07" for "S03E07 Episode 7". Any other line stays as it is.
public func ownTitleLine(_ line: String) -> String {
    guard let match = line.wholeMatch(of: /(S\d+ ?E(\d+))(?: · |\s+)(.*)/), let number = Int(match.2) else { return line }
    let own = ownTitle(String(match.3), number: number)
    return own.isEmpty ? String(match.1) : line
}

/// "1:02:03" or "52:10" for a player clock.
public func formatClock(ms: Int) -> String {
    let total = max(ms, 0) / 1000
    let h = total / 3600, m = total / 60 % 60, s = total % 60
    return h > 0 ? String(format: "%d:%02d:%02d", h, m, s) : String(format: "%d:%02d", m, s)
}

/// "1 h 12 min", "1 h" or "23 min".
public func formatDuration(ms: Int) -> String {
    let minutes = Int((Double(max(ms, 0)) / 60_000).rounded())
    let h = minutes / 60, m = minutes % 60
    if h > 0 && m > 0 { return "\(h) h \(m) min" }
    if h > 0 { return "\(h) h" }
    return "\(m) min"
}

/// "23 min left".
public func formatRemaining(ms: Int) -> String { "\(formatDuration(ms: ms)) left" }

/// "18.4 TB", "740 GB".
public func formatBytes(_ bytes: Int64) -> String {
    if bytes < 1024 { return "\(bytes) B" }
    let units = ["KB", "MB", "GB", "TB", "PB"]
    var v = Double(bytes)
    var i = -1
    while v >= 1024 && i < units.count - 1 {
        v /= 1024
        i += 1
    }
    return v >= 100 ? String(format: "%.0f %@", v, units[i]) : String(format: "%.1f %@", v, units[i])
}

/// "just now", "12 min ago", "3 h ago", "yesterday", "4 days ago", "2 weeks ago", "3 months ago".
public func formatAgo(_ then: Date, now: Date = .now) -> String {
    let diff = max(Int(now.timeIntervalSince(then)), 0)
    switch diff {
    case ..<60: return "just now"
    case ..<3600: return "\(diff / 60) min ago"
    case ..<86_400: return "\(diff / 3600) h ago"
    case ..<(2 * 86_400): return "yesterday"
    case ..<(14 * 86_400): return "\(diff / 86_400) days ago"
    case ..<(60 * 86_400): return "\(diff / (7 * 86_400)) weeks ago"
    default: return "\(diff / (30 * 86_400)) months ago"
    }
}

/// "3,418".
public func formatCount(_ n: Int) -> String { n.formatted(.number) }

/// "1 season", "3 seasons".
public func plural(_ n: Int, _ one: String, _ many: String? = nil) -> String {
    "\(formatCount(n)) \(n == 1 ? one : many ?? one + "s")"
}

/// A title's score from TMDB, "8.1". The apps draw it after the rating's
/// star (``Symbol/rating``), never a typed star. On a movie's or show's page
/// the server words it, as it words the review scores, and VoiceOver says
/// "The Movie Database, 8.1 out of 10"; on cards, episodes and from servers
/// below API level 43 it is TMDB's vote average, said "rated 8.1".
public struct Score: Hashable, Sendable {
    /// "8.1".
    public let text: String
    /// "The Movie Database, 8.1 out of 10", or "rated 8.1".
    public let spoken: String

    /// TMDB's vote average; nil for no rating.
    public init?(_ rating: Double?) {
        guard let rating, rating > 0 else { return nil }
        text = String(format: "%.1f", rating)
        spoken = "rated \(text)"
    }

    /// TMDB's score as the server words it (a page's `tmdbRating`).
    public init(_ tmdb: ReviewScore) {
        text = tmdb.display
        spoken = tmdb.spoken
    }

    /// TMDB's score where a title's facts show one: only while it has none
    /// of the review scores the server chose (`reviews`), which take its
    /// place (``ScoresLine``).
    public init?(_ rating: Double?, reviews: [ReviewScore]) {
        guard reviews.isEmpty else { return nil }
        self.init(rating)
    }

    /// The star in a movie's or show's facts, while it has no review scores
    /// (`reviews`): TMDB's score as the server words it (`tmdb`), else, from
    /// a server that doesn't send that, its vote average (`rating`); nil
    /// with neither.
    public init?(tmdb: ReviewScore?, rating: Double?, reviews: [ReviewScore]) {
        guard reviews.isEmpty else { return nil }
        if let tmdb { self.init(tmdb) } else { self.init(rating) }
    }
}

/// Review scores as a line of their own, under a movie's or show's facts:
/// "RT 92% · RT Audience 88% · IMDb 7.8 · Metacritic 73". The server words
/// each score and the apps only join them, in the order sent. Each score is
/// drawn whole, its label then its number, with the dot after it, so a line
/// that wraps ends on a dot and never splits a score or starts with a dot.
/// Nil for no scores, where the facts keep TMDB's star (``Score``).
public struct ScoresLine: Hashable, Sendable {
    /// One score as drawn, never split across lines.
    public struct Piece: Hashable, Sendable {
        public let score: ReviewScore
        /// A dot follows it: every score but the last.
        public let dot: Bool

        /// "RT Audience 88% ·": what wraps as one.
        public var text: String { "\(score.label) \(score.display)" + (dot ? " ·" : "") }
    }

    public let pieces: [Piece]

    public init?(_ reviews: [ReviewScore]) {
        guard !reviews.isEmpty else { return nil }
        pieces = reviews.enumerated().map { Piece(score: $1, dot: $0 < reviews.count - 1) }
    }

    /// The line as VoiceOver reads it: "Rotten Tomatoes, 92 percent; IMDb, 7.8 out of 10".
    public var spoken: String { pieces.map(\.score.spoken).joined(separator: "; ") }

    /// "RT 92% · IMDb 7.8", the line's words.
    public var text: String { pieces.map(\.text).joined(separator: " ") }
}

private let isoDay: DateFormatter = {
    let f = DateFormatter()
    f.calendar = Calendar(identifier: .gregorian)
    f.locale = Locale(identifier: "en_US_POSIX")
    f.dateFormat = "yyyy-MM-dd"
    return f
}()

/// An ISO date ("2026-10-28", or the start of a date-time) as midnight that day in the device's time zone.
public func parseDay(_ iso: String?) -> Date? {
    guard let iso, iso.count >= 10 else { return nil }
    return isoDay.date(from: String(iso.prefix(10)))
}

/// An ISO date as midnight that day in `calendar`'s time zone, counted in
/// the Gregorian calendar whatever calendar the device uses.
func parseDay(_ iso: String?, in calendar: Calendar) -> Date? {
    guard let iso, iso.count >= 10 else { return nil }
    let parts = iso.prefix(10).split(separator: "-")
    guard parts.count == 3, let year = Int(parts[0]), let month = Int(parts[1]), let day = Int(parts[2]) else { return nil }
    var gregorian = Calendar(identifier: .gregorian)
    gregorian.timeZone = calendar.timeZone
    return gregorian.date(from: DateComponents(year: year, month: month, day: day))
}

/// "Oct 17, 2026".
public func formatDate(_ iso: String?) -> String? {
    parseDay(iso)?.formatted(.dateTime.month(.abbreviated).day().year())
}

/// "Nov 21", without the year: when a film came out, beside "Out".
public func formatMonthDay(_ iso: String?, calendar: Calendar = .current, locale: Locale = .autoupdatingCurrent) -> String? {
    guard let date = parseDay(iso, in: calendar) else { return nil }
    var style = Date.FormatStyle.dateTime.month(.abbreviated).day().locale(locale)
    style.timeZone = calendar.timeZone
    return date.formatted(style)
}

/// When a title was added, after "added": "today", "yesterday", the
/// weekday from two to six days ago ("Tuesday"), else the date ("Nov 12",
/// with the year when it isn't this year). `date` is an instant, so the day
/// is `calendar`'s, in its time zone.
public func formatAddedDay(_ date: Date, today: Date = .now, calendar: Calendar = .current, locale: Locale = .autoupdatingCurrent) -> String {
    let days = calendar.dateComponents([.day], from: calendar.startOfDay(for: date), to: calendar.startOfDay(for: today)).day ?? 0
    var style: Date.FormatStyle
    switch days {
    case 0: return "today"
    case 1: return "yesterday"
    case 2...6: style = Date.FormatStyle.dateTime.weekday(.wide)
    default:
        let sameYear = calendar.component(.year, from: date) == calendar.component(.year, from: today)
        style = sameYear ? Date.FormatStyle.dateTime.month(.abbreviated).day() : Date.FormatStyle.dateTime.month(.abbreviated).day().year()
    }
    style.timeZone = calendar.timeZone
    return date.formatted(style.locale(locale))
}

/// A day relative to `today`: "today", "yesterday", "3 days ago" in the last
/// week, otherwise "Oct 21" (with the year when it is not this year). Future
/// days read the same way: "Nov 4". The day is `calendar`'s, in its time zone.
public func formatDay(_ iso: String?, today: Date = .now, calendar: Calendar = .current) -> String? {
    guard let date = parseDay(iso, in: calendar) else { return nil }
    let days = calendar.dateComponents([.day], from: calendar.startOfDay(for: date), to: calendar.startOfDay(for: today)).day ?? 0
    switch days {
    case 0: return "today"
    case 1: return "yesterday"
    case 2...6: return "\(days) days ago"
    default:
        let sameYear = calendar.component(.year, from: date) == calendar.component(.year, from: today)
        var style = sameYear ? Date.FormatStyle.dateTime.month(.abbreviated).day() : Date.FormatStyle.dateTime.month(.abbreviated).day().year()
        style.timeZone = calendar.timeZone
        return date.formatted(style)
    }
}

/// When a show's next episode airs, after its count on a card: "next
/// today", "next tomorrow", "next on Thursday" within the week, else "next
/// on Nov 30" (with the year when it is not this year); nil without a date
/// or for one already past.
public func nextAirLine(_ iso: String?, today: Date = .now, calendar: Calendar = .current) -> String? {
    guard let date = parseDay(iso) else { return nil }
    let days = calendar.dateComponents([.day], from: calendar.startOfDay(for: today), to: calendar.startOfDay(for: date)).day ?? 0
    switch days {
    case ..<0: return nil
    case 0: return "next today"
    case 1: return "next tomorrow"
    case 2...6:
        var style = Date.FormatStyle.dateTime.weekday(.wide)
        style.timeZone = calendar.timeZone
        return "next on \(date.formatted(style))"
    default:
        let sameYear = calendar.component(.year, from: date) == calendar.component(.year, from: today)
        return "next on \(sameYear ? date.formatted(.dateTime.month(.abbreviated).day()) : date.formatted(.dateTime.month(.abbreviated).day().year()))"
    }
}

/// "Aired yesterday", "Aired Oct 21" or "Airs Nov 4"; nil without a date.
public func airedLabel(_ iso: String?, today: Date = .now, calendar: Calendar = .current) -> String? {
    guard let date = parseDay(iso), let day = formatDay(iso, today: today, calendar: calendar) else { return nil }
    return calendar.startOfDay(for: date) > calendar.startOfDay(for: today) ? "Airs \(day)" : "Aired \(day)"
}

/// "4K", "1080p", "720p" or "SD" from a video size; nil when unknown.
public func resolutionLabel(width: Int?, height: Int?) -> String? {
    let w = width ?? 0, h = height ?? 0
    if w == 0 && h == 0 { return nil }
    return qualityFor(width: w, height: h)
}

/// "Dolby Vision", "HDR10", "HLG"; nil for SDR.
public func hdrLabel(_ hdr: String?) -> String? {
    guard let h = hdr?.lowercased().trimmingCharacters(in: .whitespaces), !h.isEmpty, h != "sdr" else { return nil }
    switch h {
    case "dolbyvision", "dolby vision", "dovi", "dv": return dolbyVision
    case "hdr10": return "HDR10"
    case "hdr10plus", "hdr10+": return "HDR10+"
    case "hlg": return "HLG"
    default: return h.uppercased()
    }
}

/// "HEVC", "H.264", "AV1".
public func codecLabel(_ codec: String?) -> String? {
    guard let c = codec?.lowercased().trimmingCharacters(in: .whitespaces), !c.isEmpty else { return nil }
    switch c {
    case "hevc", "h265", "h.265": return "HEVC"
    case "h264", "avc", "h.264": return "H.264"
    case "mpeg2video": return "MPEG-2"
    default: return c.uppercased()
    }
}

/// "TrueHD 7.1" from "TrueHD 7.1 · English".
public func audioLabel(_ summary: String?) -> String? {
    guard let first = summary?.components(separatedBy: " · ").first?.trimmingCharacters(in: .whitespaces), !first.isEmpty else { return nil }
    return first
}

/// One line of a version's Tracks section; `kind` ("Audio", "Subtitles") is on the first line of each group.
public struct TrackLine: Hashable, Sendable {
    public var kind: String?
    public var text: String
    public var isDefault: Bool
    public var burnIn: Bool

    public init(kind: String?, text: String, isDefault: Bool = false, burnIn: Bool = false) {
        self.kind = kind
        self.text = text
        self.isDefault = isDefault
        self.burnIn = burnIn
    }
}

extension MediaVersion {
    /// "4K", "1080p"… from the frame size; nil when not probed.
    public var quality: QualityLabel? { resolutionLabel(width: width, height: height) }

    /// A version's heading: "4K Dolby Vision", "1080p".
    public var title: String {
        let parts = [quality, hdrLabel(hdr)].compactMap { $0 }
        return parts.isEmpty ? (container ?? "Version") : parts.joined(separator: " ")
    }

    /// Container, codec, HDR, audio and size.
    public var tags: [String] {
        [container?.uppercased(), codecLabel(videoCodec), hdrTag, audioLabel(audioSummary), formatBytes(sizeBytes)].compactMap { $0 }
    }

    /// The audio and subtitle tracks, a few of each with "+ 3 more" after.
    public func trackLines(perKind: Int = 3) -> [TrackLine] {
        var lines: [TrackLine] = []
        if audio.isEmpty {
            if let s = audioSummary { lines.append(TrackLine(kind: "Audio", text: s, isDefault: true)) }
        } else {
            for (i, a) in audio.prefix(perKind).enumerated() {
                let text = a.label.hasSuffix(" (Default)") ? String(a.label.dropLast(" (Default)".count)) : a.label
                lines.append(TrackLine(kind: i == 0 ? "Audio" : nil, text: text, isDefault: a.isDefault))
            }
            if audio.count > perKind { lines.append(TrackLine(kind: nil, text: "+ \(audio.count - perKind) more")) }
        }
        for (i, s) in subtitles.prefix(perKind).enumerated() {
            lines.append(TrackLine(kind: i == 0 ? "Subtitles" : nil, text: [s.label, s.format].compactMap { $0 }.joined(separator: " · "), burnIn: s.burnInOnly))
        }
        if subtitles.count > perKind { lines.append(TrackLine(kind: nil, text: "+ \(subtitles.count - perKind) more")) }
        return lines
    }
}

extension DeviceSession {
    /// "Apple TV", "Web browser": what kind of device this is.
    public var kindLabel: String {
        if kind == .browser { return "Web browser" }
        switch platform {
        case "androidtv": return "Android TV"
        case "android": return "Android"
        case "tvos": return "Apple TV"
        case "ios": return "iPhone or iPad"
        default: return product ?? "Device"
        }
    }
}
