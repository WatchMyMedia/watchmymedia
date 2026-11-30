import Foundation
import Testing
@testable import WMMFeatures
import WMMModel

/// Search settings' matcher: the cases the web app and the Android app run
/// too, then what only Swift's strings can get wrong.
@Suite struct SettingsSearchTests {
    // MARK: The shared cases

    @Test(arguments: SharedSearchCases.shared.cases)
    func matchAsEveryAppMatches(_ shared: SharedSearchCases.Case) {
        let result = SettingsSearch.search(SharedSearchCases.shared.groups, typed: shared.typed)
        #expect(result.count == shared.count, "\(shared.why)")
        #expect(result.groups.map(SharedSearchCases.Group.init) == shared.groups, "\(shared.why)")
    }

    @Test func theSharedCasesAreThere() throws {
        let file = try SharedSearchCases.read()
        #expect(file.cases.count >= 8, "the cases file was found and read")
        #expect(!file.groups.isEmpty)
        #expect(Set(file.cases.map(\.typed)).count == file.cases.count)
    }

    // MARK: Swift's own

    private let groups = [
        SettingsSearchGroup(id: "g", name: "Café & crème", items: [
            SettingsSearchItem(id: "emoji", name: "🎬 Film grain"),
            SettingsSearchItem(id: "apostrophe", name: "Kids’ room", words: ["children"]),
        ]),
    ]

    @Test func accentsInTheNamesDontCountAndTheMarksAreOnTheAccentedLetters() {
        let result = SettingsSearch.search(groups, typed: "cafe creme")
        let group = try? #require(result.groups.first)
        #expect(group?.matched == true)
        // "Café & crème": é is one UTF-16 unit, so "cafe" is 0..<4 and "creme" 7..<12.
        #expect(group?.name.marks == [0..<4, 7..<12])
        #expect(group?.name.parts.map(\.text) == ["Café", " & ", "crème"])
    }

    @Test func aDecomposedAccentIsMarkedWholeAndOffsetsCountUTF16() {
        // "e" followed by a combining acute accent: two scalars, two UTF-16 units, one letter.
        let decomposed = [SettingsSearchGroup(id: "g", name: "Cafe\u{301} menu")]
        let hit = SettingsSearch.search(decomposed, typed: "café").groups.first
        #expect(hit?.name.marks == [0..<4], "the accent folds away, the mark ends on the e")
        // An emoji before a word is two UTF-16 units and a space.
        let film = SettingsSearch.search(groups, typed: "grain").groups.first?.items.first
        #expect(film?.name.marks == [8..<13])
        #expect(film?.name.parts.map(\.marked) == [false, true])
    }

    @Test func curlyApostrophesGoAndTheLineIsTheOtherWord() {
        #expect(SettingsSearch.search(groups, typed: "kids room").groups.first?.items.map(\.id) == ["apostrophe"])
        #expect(SettingsSearch.search(groups, typed: "kid’s").groups.first?.items.map(\.id) == ["apostrophe"])
        let child = SettingsSearch.search(groups, typed: "child").groups.first?.items.first
        #expect(child?.line == MarkedText(text: "children", marks: [0..<5]))
        #expect(child?.lineSource == .word(0))
    }

    @Test func twoLettersFindOnlyTheStartOfAWord() {
        #expect(SettingsSearch.search(groups, typed: "ai").count == 0, "inside grain, too short")
        #expect(SettingsSearch.search(groups, typed: "ain").count == 1, "three letters are found inside a word")
        #expect(SettingsSearch.typedWords("  Wi-Fi,  ONLY ") == ["wi", "fi", "only"])
    }

    @Test func theCountIsSaidInWords() {
        #expect(SettingsSearchWords.count(1) == "1 result")
        #expect(SettingsSearchWords.count(5) == "5 results")
        #expect(SettingsSearchWords.count(1_200) == "1,200 results")
    }
}

/// `web/src/lib/settingsSearch.cases.json`, read from the repository.
/// Marks are UTF-16 offsets, start to end, as the matcher gives them.
enum SharedSearchCases {
    struct File: Decodable, Sendable {
        var groups: [SettingsSearchGroup]
        var cases: [Case]
    }

    struct Case: Decodable, Sendable, CustomTestStringConvertible {
        var why: String
        var typed: String
        var count: Int
        var groups: [Group]
        var testDescription: String { "“\(typed)”" }
    }

    struct Group: Decodable, Sendable, Equatable {
        var id: String
        var matched: Bool
        var name: [[Int]]
        var line: Line?
        var items: [Item]

        init(_ hit: SettingsGroupHit) {
            id = hit.id
            matched = hit.matched
            name = marks(hit.name)
            line = hit.line.map(Line.init)
            items = hit.items.map(Item.init)
        }
    }

    struct Item: Decodable, Sendable, Equatable {
        var id: String
        var name: [[Int]]
        var line: Line?

        init(_ hit: SettingsItemHit) {
            id = hit.id
            name = marks(hit.name)
            line = hit.line.map(Line.init)
        }
    }

    struct Line: Decodable, Sendable, Equatable {
        var text: String
        var marks: [[Int]]

        init(_ text: MarkedText) {
            self.text = text.text
            marks = SharedSearchCases.marks(text)
        }
    }

    static func marks(_ text: MarkedText) -> [[Int]] { text.marks.map { [$0.lowerBound, $0.upperBound] } }

    static func read() throws -> File {
        var folder = URL(filePath: #filePath).deletingLastPathComponent()
        while folder.pathComponents.count > 1 {
            let file = folder.appending(path: "web/src/lib/settingsSearch.cases.json")
            if FileManager.default.fileExists(atPath: file.path()) {
                return try JSONDecoder().decode(File.self, from: Data(contentsOf: file))
            }
            folder.deleteLastPathComponent()
        }
        throw CocoaError(.fileNoSuchFile)
    }

    /// Read once, for `@Test(arguments:)`; ``SettingsSearchTests/theSharedCasesAreThere()`` fails when it can't be.
    static let shared: File = (try? read()) ?? File(groups: [], cases: [])
}
