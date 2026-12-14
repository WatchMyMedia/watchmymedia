import Foundation

/// Subtitles the device writes from the speech as it plays (iOS and tvOS
/// 27). The system's player offers them for a stream or file whose audio
/// is English or undetermined; the app lists them among the subtitles,
/// selects them on the player and draws their cues as its own. They are
/// never the server's: choosing them asks the server for no subtitle.
public enum GeneratedSubtitles {
    /// Their id among a play's subtitles. The server's ids are a letter and
    /// a number ("s3", "x0", "d12"), so this one never names a track of its.
    public static let id = "generated"

    /// The line under them in the Subtitles list.
    public static let detail = "Written from the speech"

    /// The Subtitles list's row for them: "English (Generated)", named in
    /// the language the system's option gives (a BCP 47 tag, "en-US").
    public static func option(language: String?) -> SubtitleOption {
        let code = language.flatMap { Locale.Language(identifier: $0).languageCode?.identifier }
        let name = languageName(code ?? language)
        return SubtitleOption(id: id, label: name.map { "\($0) (Generated)" } ?? "Generated", language: code ?? language, source: .generated)
    }

    /// Whether they are offered for audio in `audioLanguage`: English, or
    /// undetermined (none given, "und"). The system writes English only,
    /// and writes nonsense from speech in another language, so a track
    /// tagged with one gets none.
    public static func follow(audioLanguage: String?) -> Bool {
        let code = audioLanguage?.trimmingCharacters(in: .whitespaces).lowercased() ?? ""
        if code.isEmpty || code == "und" { return true }
        let base = code.split(whereSeparator: { $0 == "-" || $0 == "_" }).first.map(String.init) ?? code
        return base == "en" || base == "eng"
    }

    /// A cue's text as the system gives it, as lines to draw: a play's first
    /// cues start "Transcribed: ", which is dropped, and empty lines go.
    public static func lines(_ strings: [String]) -> [String] {
        strings.flatMap { $0.components(separatedBy: .newlines) }.enumerated().compactMap { index, line in
            var text = line.trimmingCharacters(in: .whitespaces)
            if index == 0, text.hasPrefix(transcribed) {
                text = String(text.dropFirst(transcribed.count)).trimmingCharacters(in: .whitespaces)
            }
            return text.isEmpty ? nil : text
        }
    }

    private static let transcribed = "Transcribed:"
}
