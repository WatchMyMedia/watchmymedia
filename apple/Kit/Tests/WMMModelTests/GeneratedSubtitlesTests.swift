import Foundation
import Testing
import WMMModel

@Suite struct GeneratedSubtitlesTests {
    @Test func theyFollowEnglishOrUndeterminedAudio() {
        for code in [nil, "", "und", "en", "eng", "EN", "en-US", "en_GB"] {
            #expect(GeneratedSubtitles.follow(audioLanguage: code), "\(code ?? "nil")")
        }
        for code in ["fre", "fr", "spa", "es-MX", "zxx", "jpn"] {
            #expect(!GeneratedSubtitles.follow(audioLanguage: code), "\(code)")
        }
    }

    @Test func theirRowSaysTheyAreGenerated() {
        let english = GeneratedSubtitles.option(language: "en-US")
        #expect(english.id == "generated")
        #expect(english.label == "English (Generated)")
        #expect(english.language == "en")
        #expect(english.source == .generated)
        #expect(english.detail == "Written from the speech")
        #expect(GeneratedSubtitles.option(language: nil).label == "Generated")
    }

    @Test func aPlaysFirstCuesLoseTheirTranscribedLabel() {
        #expect(GeneratedSubtitles.lines(["Transcribed: The tide is in."]) == ["The tide is in."])
        #expect(GeneratedSubtitles.lines(["Transcribed:\nThe tide is in."]) == ["The tide is in."])
        #expect(GeneratedSubtitles.lines(["Two boats left.\nOne came back."]) == ["Two boats left.", "One came back."])
        #expect(GeneratedSubtitles.lines(["She said Transcribed: twice."]) == ["She said Transcribed: twice."])
        #expect(GeneratedSubtitles.lines(["", "  "]).isEmpty)
        #expect(GeneratedSubtitles.lines([]).isEmpty)
    }
}
