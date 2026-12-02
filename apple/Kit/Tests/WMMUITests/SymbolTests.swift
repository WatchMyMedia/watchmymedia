import Foundation
import Testing
import WMMModel
@testable import WMMUI
#if canImport(UIKit)
import UIKit
#elseif canImport(AppKit)
import AppKit
#endif

/// One picture for each idea, and no typed character doing a picture's job.
@Suite struct SymbolTests {
    /// Every idea's symbol is one the system draws here, so no button is drawn blank.
    @Test(arguments: Symbol.allCases) func theSymbolExists(_ symbol: Symbol) {
        #if canImport(UIKit)
        #expect(UIImage(systemName: symbol.name) != nil, "\(symbol): \(symbol.name)")
        #elseif canImport(AppKit)
        #expect(NSImage(systemSymbolName: symbol.name, accessibilityDescription: nil) != nil, "\(symbol): \(symbol.name)")
        #endif
    }

    /// A picture means one thing: two ideas share one only where they are listed as one idea seen two ways.
    @Test func eachPictureHasOneIdea() {
        let shared = Set(Symbol.sharedPictures.flatMap { $0 })
        let byName = Dictionary(grouping: Symbol.allCases, by: \.name)
        for (name, ideas) in byName where ideas.count > 1 {
            #expect(Symbol.sharedPictures.contains { Set($0) == Set(ideas) }, "\(name) is drawn for \(ideas)")
        }
        for group in Symbol.sharedPictures {
            #expect(Set(group.map(\.name)).count == 1, "\(group) are listed as sharing a picture")
        }
        #expect(shared.allSatisfy(Symbol.allCases.contains))
    }

    @Test func picturesPeopleDontKnowKeepTheirWord() {
        for symbol in [Symbol.fromTheStart, .trailer, .audio, .episodes, .recording, .remindMe, .watchlist, .download, .delete, .tryAgain, .add, .goLive, .guide] {
            #expect(!symbol.standsAlone, "\(symbol)")
        }
        for symbol in [Symbol.play, .close, .search, .more, .channelDown, .channelUp, .pictureInPicture, .watched] {
            #expect(symbol.standsAlone, "\(symbol)")
        }
    }

    // MARK: Typed characters

    /// A character typed where a picture belongs: each is drawn as its symbol now.
    static let typedPictures: [Character] = [
        "✓", "✔", "✕", "✖", "✗", "‹", "⌫", "★", "☆", "▶", "◀", "▼", "▲", "►", "◄", "←", "→", "↗", "●", "⇧", "⋯", "❚",
    ]
    /// Words that stood for a picture.
    static let typedWords = ["Ch −", "Ch +"]
    /// The folders whose code draws what people see, under `apple/`.
    static let drawn = ["App", "TV", "TopShelf", "Kit/Sources"]

    /// What stays text: "›" between two words of a path ("Settings › Users"),
    /// "·" between facts and "…" ending a label. Anything else on the list
    /// above, or an emoji, in the code (not its comments) fails here.
    @Test func noTypedCharacterStandsInForAPicture() throws {
        let apple = URL(filePath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent() // Kit
            .deletingLastPathComponent()
        var found: [String] = []
        var files = 0
        for folder in Self.drawn {
            let root = apple.appending(path: folder)
            let walker = try #require(FileManager.default.enumerator(at: root, includingPropertiesForKeys: nil), "\(root.path())")
            for case let file as URL in walker where file.pathExtension == "swift" {
                files += 1
                let lines = try String(contentsOf: file, encoding: .utf8).components(separatedBy: "\n")
                for (index, line) in lines.enumerated() {
                    for problem in Self.problems(in: line) {
                        found.append("\(folder)/\(file.path().components(separatedBy: "/\(folder)/").last ?? file.lastPathComponent):\(index + 1): \(problem)")
                    }
                }
            }
        }
        #expect(files > 50, "read \(files) files under \(apple.path())")
        #expect(found.isEmpty, "Draw these as symbols (WMMModel's Symbol):\n\(found.joined(separator: "\n"))")
    }

    /// What is wrong with one line of code, comments left out.
    static func problems(in line: String) -> [String] {
        // Every character on the list is outside ASCII, and most lines are ASCII.
        guard line.utf8.contains(where: { $0 >= 0x80 }) || typedWords.contains(where: line.contains) else { return [] }
        var code = line
        if let comment = code.range(of: "//") { code = String(code[..<comment.lowerBound]) }
        while let start = code.range(of: "/*"), let end = code.range(of: "*/", range: start.upperBound..<code.endIndex) {
            code.removeSubrange(start.lowerBound..<end.upperBound)
        }
        var problems: [String] = []
        let characters = Array(code)
        for (index, character) in characters.enumerated() {
            if typedPictures.contains(character) {
                problems.append("\"\(character)\"")
            } else if character == "›" {
                let spaced = index > 0 && characters[index - 1] == " " && index + 1 < characters.count && characters[index + 1] == " "
                if !spaced { problems.append("\"›\" that isn't between the words of a path") }
            } else if character.unicodeScalars.contains(where: { $0.properties.isEmojiPresentation }) {
                problems.append("the emoji \(character)")
            }
        }
        for words in typedWords where code.contains(words) { problems.append("\"\(words)\"") }
        return problems
    }

    @Test func theCheckFindsWhatItShould() {
        #expect(Self.problems(in: #"Text("✓ Saved")"#) == [#""✓""#])
        #expect(Self.problems(in: #"TVRowLabel(title: "File details", value: "›")"#).count == 1)
        #expect(Self.problems(in: #"Label("Ch −", systemImage: "chevron.down")"#) == [#""Ch −""#])
        #expect(Self.problems(in: #"Text("Ch +")"#) == [#""Ch +""#])
        #expect(Self.problems(in: #"Text("Settings › Live TV › Recordings")"#).isEmpty)
        #expect(Self.problems(in: #"[a, b].joined(separator: " › ")"#).isEmpty)
        #expect(Self.problems(in: #"Text("2026 · 1 h 52 min")"#).isEmpty)
        #expect(Self.problems(in: #"Button("Delete episode…") {}"#).isEmpty)
        #expect(Self.problems(in: #"let x = 1 // the ✓ the boards drew"#).isEmpty)
        #expect(Self.problems(in: #"Text("1920 × 1080")"#).isEmpty)
    }
}
