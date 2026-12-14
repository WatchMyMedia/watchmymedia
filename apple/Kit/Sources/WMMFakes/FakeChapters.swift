import Foundation
import WMMModel

/// Chapters for the fake player, given only with `-fakesChapters` so the
/// player looks as it always has elsewhere (the store's screenshots):
/// `-fakesChapters` names them, `-fakesChapters unnamed` gives marks alone
/// (a file that names its chapters only by number), and
/// `-fakesChapters long` gives one name too long for the preview.
public enum FakeChapters {
    /// Where each chapter starts, in seconds; the first starts at the very start.
    static let starts = [0, 250, 760, 1290, 1865, 2420, 2985]
    static let names = ["Cold open", "Low tide", "The lamp room", "Storm warning", "Fog on the water", "Back to harbour", "End credits"]
    static let longName = "The keeper reads the old log aloud while the storm comes in"

    /// The chapters `arguments` ask for, inside a file `durationMs` long.
    public static func chapters(durationMs: Int, arguments: [String] = ProcessInfo.processInfo.arguments) -> [Chapter] {
        guard let i = arguments.firstIndex(of: "-fakesChapters") else { return [] }
        let style = arguments.indices.contains(i + 1) ? arguments[i + 1] : ""
        return zip(starts, names).enumerated().compactMap { n, pair in
            let startMs = pair.0 * 1000
            guard startMs < durationMs else { return nil }
            let name: String? = switch style {
            case "unnamed": nil
            case "long" where n == 4: longName
            default: pair.1
            }
            return Chapter(startMs: startMs, name: name)
        }
    }
}
