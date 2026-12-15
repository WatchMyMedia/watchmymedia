import Foundation

/// A caption service a Live TV channel's broadcast carries (CEA-608), as
/// its player lists it.
public struct LiveCaptionTrack: Hashable, Sendable, Identifiable {
    /// "cc1", "cc2": its place among the channel's caption services.
    public var id: String
    /// The language the stream declares for it, if any (a BCP 47 tag).
    public var language: String?

    public init(id: String, language: String? = nil) {
        self.id = id
        self.language = language
    }
}

/// What reads along with a channel: one of its broadcast's caption
/// services, or the subtitles the device writes from the speech
/// (``GeneratedSubtitles``).
public enum LiveSubtitleShown: Hashable, Sendable {
    case captions(String)
    case generated

    var kind: Kind {
        switch self {
        case .captions: .captions
        case .generated: .generated
        }
    }

    enum Kind { case captions, generated }
}

/// What the person asks a channel's player to show.
public enum LiveSubtitleChoice: Hashable, Sendable {
    case off
    /// The best the channel has: its captions, else the generated
    /// subtitles, else nothing. What every channel shows while subtitles
    /// are on, until the person picks one kind on it.
    case best
    /// One of the broadcast's caption services, by ``LiveCaptionTrack/id``.
    case captions(String)
    case generated
}

/// What a channel offers to read along, as its player found it, and what
/// shows now.
public struct LiveSubtitleTracks: Hashable, Sendable {
    /// The player has read the channel's tracks. Until then the list holds Off alone.
    public var known: Bool
    /// The broadcast's caption services, in the playlist's order.
    public var captions: [LiveCaptionTrack]
    /// The system offers subtitles written from the speech.
    public var generated: Bool
    /// The sound's language as the stream declares it; nil or "und" when it doesn't.
    public var audioLanguage: String?
    /// What the player shows now; nil for nothing.
    public var shown: LiveSubtitleShown?

    public init(known: Bool = false, captions: [LiveCaptionTrack] = [], generated: Bool = false, audioLanguage: String? = nil, shown: LiveSubtitleShown? = nil) {
        self.known = known
        self.captions = captions
        self.generated = generated
        self.audioLanguage = audioLanguage
        self.shown = shown
    }

    /// The generated subtitles are listed: the system offers them and the
    /// sound is English or undeclared. The system writes English only, and
    /// nonsense from speech in another language.
    public var offersGenerated: Bool { generated && GeneratedSubtitles.follow(audioLanguage: audioLanguage) }

    /// What `choice` shows on this channel. A kind it doesn't have falls
    /// back to the best it has, since subtitles are still on.
    public func resolve(_ choice: LiveSubtitleChoice) -> LiveSubtitleShown? {
        switch choice {
        case .off:
            return nil
        case .best:
            if let first = captions.first { return .captions(first.id) }
            return offersGenerated ? .generated : nil
        case .captions(let id):
            return captions.contains { $0.id == id } ? .captions(id) : resolve(.best)
        case .generated:
            return offersGenerated ? .generated : resolve(.best)
        }
    }
}

/// A line the channel's banner shows after a change of channel, while
/// subtitles are on.
public struct LiveSubtitleNote: Hashable, Sendable {
    public var text: String
    /// Something shows (the line is drawn in gold), or nothing does.
    public var showing: Bool

    public init(text: String, showing: Bool) {
        self.text = text
        self.showing = showing
    }
}

/// Live TV's subtitles: the broadcast's captions and the subtitles the
/// device writes from the speech, the words of the player's Subtitles list
/// and the rules for what shows. Shared by the iPhone, the iPad and Apple
/// TV. Subtitles stay on across changes of channel until the person leaves
/// Live TV; each channel shows the best it has, captions first, because a
/// station's captions are written by people and carry sounds and speakers.
public enum LiveSubtitles {
    public static let title = "Subtitles"
    public static let captions = "Captions"
    public static let captionsDetail = "From the broadcast"
    /// "English (Generated)": the system writes English only.
    public static let generated = GeneratedSubtitles.option(language: "en").label

    /// Whether subtitles start on in Live TV: the person's Starting
    /// subtitles is On, or the device's Closed Captions + SDH is. Forced
    /// only and the foreign-audio choice start them off, since a broadcast
    /// has no forced track and the generated subtitles are English.
    public static func startOn(_ preferences: SubtitlePreferences, closedCaptioning: Bool) -> Bool {
        preferences.mode == .on || closedCaptioning
    }

    /// A row of the Subtitles list.
    public struct Row: Hashable, Sendable, Identifiable {
        /// What picking it asks for.
        public var choice: LiveSubtitleChoice
        public var label: String
        /// The line under it: "From the broadcast", "Written from the speech".
        public var detail: String?
        /// The ticked row: what shows, or Off when nothing does.
        public var chosen: Bool

        public var id: String {
            switch choice {
            case .off, .best: "off"
            case .captions(let id): id
            case .generated: GeneratedSubtitles.id
            }
        }
    }

    /// The list: Off, the broadcast's caption services, then English
    /// (Generated), each only where the channel has it. A caption service is
    /// "Captions" whatever its language, which is named only when the
    /// channel carries two.
    public static func rows(_ tracks: LiveSubtitleTracks) -> [Row] {
        guard tracks.known else { return [Row(choice: .off, label: "Off", detail: nil, chosen: true)] }
        var rows = [Row(choice: .off, label: "Off", detail: nil, chosen: tracks.shown == nil)]
        for (index, track) in tracks.captions.enumerated() {
            rows.append(Row(choice: .captions(track.id), label: captionLabel(track, index: index, of: tracks.captions.count),
                            detail: captionsDetail, chosen: tracks.shown == .captions(track.id)))
        }
        if tracks.offersGenerated {
            rows.append(Row(choice: .generated, label: generated, detail: GeneratedSubtitles.detail, chosen: tracks.shown == .generated))
        }
        return rows
    }

    /// The row Apple TV's Subtitles tab opens on: the ticked one, or with Off
    /// ticked the row after it, so one click turns subtitles on. Off where
    /// it is the only row.
    public static func openingRow(_ rows: [Row]) -> Row? {
        guard let ticked = rows.firstIndex(where: \.chosen) else { return rows.first }
        if rows[ticked].choice == .off, rows.indices.contains(ticked + 1) { return rows[ticked + 1] }
        return rows[ticked]
    }

    /// The lines under the list, about the channel `number` ("7.1"): that the
    /// choice is kept across channels, and why a kind is missing. A sentence
    /// a line, since a menu's line stops at three rows. Empty until the
    /// channel's tracks are known.
    public static func footnote(_ tracks: LiveSubtitleTracks, number: String) -> [String] {
        guard tracks.known else { return [] }
        let kept = "Kept when you change channel."
        if !tracks.captions.isEmpty { return [kept] }
        let none = "No captions came with \(number)."
        if tracks.offersGenerated { return [none, kept] }
        if !GeneratedSubtitles.follow(audioLanguage: tracks.audioLanguage) {
            return [none, "Subtitles written from the speech are in English only."]
        }
        return [none]
    }

    /// What shows, in the list's words: "Captions", "English (Generated)", "Off".
    public static func value(_ tracks: LiveSubtitleTracks) -> String {
        switch tracks.shown {
        case .captions(let id)?:
            let index = tracks.captions.firstIndex { $0.id == id } ?? 0
            return tracks.captions.indices.contains(index) ? captionLabel(tracks.captions[index], index: index, of: tracks.captions.count) : captions
        case .generated?: return generated
        case nil: return "Off"
        }
    }

    /// The channel's banner after a change of channel, while subtitles are
    /// on: one line, only when what shows changed in kind (captions to the
    /// generated subtitles, or to nothing). `before` is what showed on the
    /// channel left.
    public static func changeNote(before: LiveSubtitleShown?, after tracks: LiveSubtitleTracks, number: String) -> LiveSubtitleNote? {
        guard tracks.known, before?.kind != tracks.shown?.kind else { return nil }
        switch tracks.shown {
        case .generated?:
            let why = tracks.captions.isEmpty ? " · \(number) sends no captions" : ""
            return LiveSubtitleNote(text: "Subtitles: \(generated)\(why)", showing: true)
        case .captions?:
            return LiveSubtitleNote(text: "Subtitles: \(value(tracks))", showing: true)
        case nil:
            return LiveSubtitleNote(text: "No subtitles on \(number) · back on a channel that has them", showing: false)
        }
    }

    /// Over the picture while subtitles are on and the channel `number` has
    /// none: "No subtitles on 31.1 · they come back on a channel that has them".
    public static func nothingHere(number: String) -> String {
        "No subtitles on \(number) · they come back on a channel that has them"
    }

    /// A cue's text as the player gives it, as lines to draw: the generated
    /// subtitles' first "Transcribed: " goes (``GeneratedSubtitles/lines(_:)``),
    /// and empty lines go.
    public static func lines(_ strings: [String], shown: LiveSubtitleShown?) -> [String] {
        if shown == .generated { return GeneratedSubtitles.lines(strings) }
        return strings.flatMap { $0.components(separatedBy: .newlines) }
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }
    }

    /// What VoiceOver hears for the lines on screen: "Captions: Ten minutes
    /// left." or "Subtitles written from the speech: Third down."
    public static func cueLabel(_ lines: [String], shown: LiveSubtitleShown?) -> String {
        let text = lines.joined(separator: " ")
        switch shown {
        case .generated?: return "Subtitles written from the speech: \(text)"
        default: return "\(captions): \(text)"
        }
    }

    private static func captionLabel(_ track: LiveCaptionTrack, index: Int, of count: Int) -> String {
        guard count > 1 else { return captions }
        return "\(captions) (\(languageName(track.language) ?? "\(index + 1)"))"
    }
}
