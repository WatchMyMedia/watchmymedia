import Foundation
import WMMModel

// Finding a setting by typing its name. Groups (the Settings root's rows)
// and the settings on their pages are searched by name, by the heading a
// setting sits under, and by a few other words people use for it. Nothing
// is ranked: what matches keeps the menu's order, so a setting is found
// where it lives.
//
// The rules are the web app's, held to the cases in
// web/src/lib/settingsSearch.cases.json, which this Kit's tests read too:
// a rule changes there and in every app's search together.

/// A setting or task a group's page holds, as the search sees it.
public struct SettingsSearchItem: Hashable, Sendable, Decodable {
    public var id: String
    public var name: String
    /// The heading it sits under on its page.
    public var heading: String?
    /// Other words people use for it.
    public var words: [String]

    public init(id: String, name: String, heading: String? = nil, words: [String] = []) {
        self.id = id
        self.name = name
        self.heading = heading
        self.words = words
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.decode(String.self, forKey: .name)
        heading = try c.decodeIfPresent(String.self, forKey: .heading)
        words = try c.decodeIfPresent([String].self, forKey: .words) ?? []
    }

    private enum CodingKeys: String, CodingKey { case id, name, heading, words }
}

/// A group of the Settings menu, with its other words and its page's settings.
public struct SettingsSearchGroup: Hashable, Sendable, Decodable {
    public var id: String
    public var name: String
    public var words: [String]
    public var items: [SettingsSearchItem]

    public init(id: String, name: String, words: [String] = [], items: [SettingsSearchItem] = []) {
        self.id = id
        self.name = name
        self.words = words
        self.items = items
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.decode(String.self, forKey: .name)
        words = try c.decodeIfPresent([String].self, forKey: .words) ?? []
        items = try c.decodeIfPresent([SettingsSearchItem].self, forKey: .items) ?? []
    }

    private enum CodingKeys: String, CodingKey { case id, name, words, items }
}

/// Text with the typed words it holds marked. Each mark is a run of UTF-16
/// offsets into `text`, start to end, as the web counts them.
public struct MarkedText: Hashable, Sendable {
    public var text: String
    public var marks: [Range<Int>]

    public init(text: String, marks: [Range<Int>] = []) {
        self.text = text
        self.marks = marks
    }

    /// The pieces of the text in order, each with whether it is a typed word, for drawing.
    public var parts: [(text: String, marked: Bool)] {
        let units = Array(text.utf16)
        var parts: [(String, Bool)] = []
        var at = 0
        func piece(_ from: Int, _ to: Int) -> String { String(decoding: units[from..<to], as: UTF16.self) }
        for mark in marks {
            if mark.lowerBound > at { parts.append((piece(at, mark.lowerBound), false)) }
            parts.append((piece(mark.lowerBound, mark.upperBound), true))
            at = mark.upperBound
        }
        if at < units.count { parts.append((piece(at, units.count), false)) }
        return parts
    }
}

/// Where a match's second line came from.
public enum SettingsSearchLineSource: Hashable, Sendable {
    case heading
    /// The other word at this place in the entry's `words`.
    case word(Int)
}

/// A setting that matched.
public struct SettingsItemHit: Hashable, Sendable, Identifiable {
    public var id: String
    public var name: MarkedText
    /// When the name doesn't hold every typed word: the heading, or the other word, that does.
    public var line: MarkedText?
    public var lineSource: SettingsSearchLineSource?
}

/// A group shown while filtering: for its own name or words, or as the parent of its matching settings.
public struct SettingsGroupHit: Hashable, Sendable, Identifiable {
    public var id: String
    /// The group's own name or words hold every typed word; otherwise it is shown only for its settings.
    public var matched: Bool
    public var name: MarkedText
    public var line: MarkedText?
    public var items: [SettingsItemHit]
}

public struct SettingsSearchResult: Hashable, Sendable {
    public var groups: [SettingsGroupHit]
    /// How many groups and settings matched: what "5 results" counts.
    public var count: Int

    public static let none = SettingsSearchResult(groups: [], count: 0)
}

public enum SettingsSearch {
    /// How short a typed word may be and still be found inside a word, not only at its start.
    public static let anywhereFrom = 3

    /// The words typed, folded as names are. Empty when nothing searchable was typed.
    public static func typedWords(_ typed: String) -> [String] {
        Folded(typed).words.map { String(String.UnicodeScalarView($0)) }
    }

    /// The groups and settings that hold every typed word, each in its name,
    /// its heading or its other words, in the order given. A group is listed
    /// when it matches itself or any of its settings do.
    public static func search(_ groups: [SettingsSearchGroup], typed: String) -> SettingsSearchResult {
        let words = Folded(typed).words
        guard !words.isEmpty else { return .none }
        var count = 0
        var hits: [SettingsGroupHit] = []
        for group in groups {
            let name = Field(group.name)
            let others = group.words.map(Field.init)
            let matched = words.allSatisfy { w in name.has(w) || others.contains { $0.has(w) } }
            var items: [SettingsItemHit] = []
            for item in group.items {
                let itemName = Field(item.name)
                let heading = item.heading.map(Field.init)
                let itemOthers = item.words.map(Field.init)
                guard words.allSatisfy({ w in itemName.has(w) || heading?.has(w) == true || itemOthers.contains { $0.has(w) } }) else { continue }
                let line = secondLine(name: itemName, heading: heading, others: itemOthers, words: words)
                items.append(SettingsItemHit(id: item.id, name: itemName.marked(words), line: line?.0, lineSource: line?.1))
            }
            guard matched || !items.isEmpty else { continue }
            count += (matched ? 1 : 0) + items.count
            hits.append(SettingsGroupHit(
                id: group.id, matched: matched,
                name: matched ? name.marked(words) : MarkedText(text: group.name),
                line: matched ? secondLine(name: name, heading: nil, others: others, words: words)?.0 : nil,
                items: items
            ))
        }
        return SettingsSearchResult(groups: hits, count: count)
    }

    /// The second line: only when the name leaves a word out; the heading if
    /// it holds one, else the first other word that does.
    private static func secondLine(name: Field, heading: Field?, others: [Field], words: [Word]) -> (MarkedText, SettingsSearchLineSource)? {
        let missing = words.filter { !name.has($0) }
        guard !missing.isEmpty else { return nil }
        if let heading, missing.contains(where: { heading.has($0) }) { return (heading.marked(words), .heading) }
        guard let at = others.firstIndex(where: { other in missing.contains { other.has($0) } }) else { return nil }
        return (others[at].marked(words), .word(at))
    }
}

// MARK: - Folding

private typealias Word = [Unicode.Scalar]

private let apostrophes: Set<Unicode.Scalar> = ["'", "\u{2018}", "\u{2019}", "\u{02BC}"]
private let space: Unicode.Scalar = " "

/// Letters and digits in lower case without accents; every other character
/// is a space, except apostrophes, which go, so "what’s" is "whats". `from`
/// and `to` give each folded character's place in the original text, in
/// UTF-16 offsets.
private struct Folded {
    var text: [Unicode.Scalar] = []
    var from: [Int] = []
    var to: [Int] = []

    init(_ s: String) {
        var offset = 0
        for scalar in s.unicodeScalars {
            let end = offset + scalar.utf16.count
            defer { offset = end }
            if apostrophes.contains(scalar) { continue }
            let bare = String(scalar).decomposedStringWithCanonicalMapping.unicodeScalars.filter { !$0.isMark }
            for folded in String(String.UnicodeScalarView(bare)).lowercased().unicodeScalars {
                text.append(folded.isLetterOrDigit ? folded : space)
                from.append(offset)
                to.append(end)
            }
        }
    }

    /// The folded words, split at the spaces.
    var words: [Word] { text.split(separator: space).map(Array.init) }
}

private struct Field {
    let raw: String
    let folded: Folded

    init(_ raw: String) {
        self.raw = raw
        folded = Folded(raw)
    }

    func has(_ word: Word) -> Bool { place(word) != nil }

    /// Where a typed word is: at the start of a word, else anywhere once it is long enough.
    func place(_ word: Word) -> Int? {
        let text = folded.text
        guard !word.isEmpty, word.count <= text.count else { return nil }
        var anywhere: Int?
        for i in 0...(text.count - word.count) where text[i] == word[0] && Array(text[i..<(i + word.count)]) == word {
            if i == 0 || text[i - 1] == space { return i }
            if anywhere == nil { anywhere = i }
        }
        return word.count >= SettingsSearch.anywhereFrom ? anywhere : nil
    }

    /// The text with each typed word it holds marked, joined where they touch.
    func marked(_ words: [Word]) -> MarkedText {
        let spans = words.compactMap { w in place(w).map { folded.from[$0]..<folded.to[$0 + w.count - 1] } }
            .sorted { $0.lowerBound < $1.lowerBound }
        var marks: [Range<Int>] = []
        for span in spans {
            if let last = marks.last, span.lowerBound <= last.upperBound {
                marks[marks.count - 1] = last.lowerBound..<max(last.upperBound, span.upperBound)
            } else {
                marks.append(span)
            }
        }
        return MarkedText(text: raw, marks: marks)
    }
}

private extension Unicode.Scalar {
    var isMark: Bool {
        switch properties.generalCategory {
        case .nonspacingMark, .spacingMark, .enclosingMark: true
        default: false
        }
    }

    var isLetterOrDigit: Bool {
        switch properties.generalCategory {
        case .uppercaseLetter, .lowercaseLetter, .titlecaseLetter, .modifierLetter, .otherLetter,
             .decimalNumber, .letterNumber, .otherNumber: true
        default: false
        }
    }
}

// MARK: - Words

/// Search settings' own words.
public enum SettingsSearchWords {
    /// The field's prompt, so it can't be taken for the library's.
    public static let prompt = "Search settings"

    /// "5 results", above the matches; said when it changes.
    public static func count(_ n: Int) -> String { n == 1 ? "1 result" : "\(formatCount(n)) results" }

    /// Under no results, for an admin: what they typed may be in the web app.
    public static let serverHeading = "Looking for a server setting?"

    /// Under the Server settings row there.
    public static let opensWebApp = "Opens the web app in Safari."

    /// The line under Open Server settings when one of the web's tab names matched: "Libraries is in the web app".
    public static func inWebApp(_ tab: String) -> String { "\(tab) is in the web app" }

    /// A match read with its place: "Subtitle size, in Audio & subtitles".
    public static func spoken(_ name: String, in group: String) -> String { "\(name), in \(group)" }
}
