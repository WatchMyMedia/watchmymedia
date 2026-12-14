import Testing
@testable import WMMModel

/// Live TV's Subtitles list, what each channel shows and the lines that say so.
struct LiveSubtitlesTests {
    private let both = LiveSubtitleTracks(known: true, captions: [LiveCaptionTrack(id: "cc1", language: "en")], generated: true, audioLanguage: "en")
    private let generatedOnly = LiveSubtitleTracks(known: true, generated: true, audioLanguage: "en")
    private let spanishNone = LiveSubtitleTracks(known: true, generated: true, audioLanguage: "es")

    @Test func untilTheTracksAreReadTheListIsOffAlone() {
        let rows = LiveSubtitles.rows(LiveSubtitleTracks())
        #expect(rows.map(\.label) == ["Off"])
        #expect(rows[0].chosen)
        #expect(LiveSubtitles.footnote(LiveSubtitleTracks(), number: "4.1").isEmpty)
    }

    @Test func offThenCaptionsThenGeneratedEachWithItsLine() {
        var tracks = both
        tracks.shown = .captions("cc1")
        let rows = LiveSubtitles.rows(tracks)
        #expect(rows.map(\.label) == ["Off", "Captions", "English (Generated)"])
        #expect(rows.map(\.detail) == [nil, "From the broadcast", "Written from the speech"])
        #expect(rows.map(\.chosen) == [false, true, false])
        #expect(rows.map(\.choice) == [.off, .captions("cc1"), .generated])
    }

    @Test func appleTVsTabOpensOnTheRowAfterOffSoOneClickTurnsThemOn() {
        // Off ticked: the next row, the channel's captions, or the generated subtitles where it has none.
        #expect(LiveSubtitles.openingRow(LiveSubtitles.rows(both))?.choice == .captions("cc1"))
        #expect(LiveSubtitles.openingRow(LiveSubtitles.rows(generatedOnly))?.choice == .generated)
        // Something ticked: that row.
        var tracks = both
        tracks.shown = .generated
        #expect(LiveSubtitles.openingRow(LiveSubtitles.rows(tracks))?.choice == .generated)
        // Off alone, on a channel with nothing or before the tracks are read.
        #expect(LiveSubtitles.openingRow(LiveSubtitles.rows(spanishNone))?.choice == .off)
        #expect(LiveSubtitles.openingRow(LiveSubtitles.rows(LiveSubtitleTracks()))?.choice == .off)
        #expect(LiveSubtitles.openingRow([]) == nil)
    }

    @Test func eachKindIsListedOnlyWhereTheChannelHasIt() {
        #expect(LiveSubtitles.rows(generatedOnly).map(\.label) == ["Off", "English (Generated)"])
        // The device writes English only: a channel speaking Spanish offers nothing.
        #expect(LiveSubtitles.rows(spanishNone).map(\.label) == ["Off"])
        #expect(!spanishNone.offersGenerated)
        // Undeclared sound is taken for English.
        #expect(LiveSubtitleTracks(known: true, generated: true, audioLanguage: "und").offersGenerated)
        #expect(LiveSubtitleTracks(known: true, generated: true).offersGenerated)
    }

    @Test func theLanguageIsNamedOnlyWhenAChannelCarriesTwoCaptionServices() {
        var tracks = LiveSubtitleTracks(known: true, captions: [LiveCaptionTrack(id: "cc1", language: "en"), LiveCaptionTrack(id: "cc3", language: "es")])
        tracks.shown = .captions("cc3")
        #expect(LiveSubtitles.rows(tracks).map(\.label) == ["Off", "Captions (English)", "Captions (Spanish)"])
        #expect(LiveSubtitles.value(tracks) == "Captions (Spanish)")
        #expect(LiveSubtitles.value(both) == "Off")
        var one = both
        one.shown = .captions("cc1")
        #expect(LiveSubtitles.value(one) == "Captions")
        one.shown = .generated
        #expect(LiveSubtitles.value(one) == "English (Generated)")
    }

    @Test func theBestIsCaptionsThenGeneratedThenNothing() {
        #expect(both.resolve(.best) == .captions("cc1"))
        #expect(generatedOnly.resolve(.best) == .generated)
        #expect(spanishNone.resolve(.best) == nil)
        #expect(both.resolve(.off) == nil)
        #expect(both.resolve(.generated) == .generated)
    }

    @Test func aKindTheChannelLacksFallsBackToItsBest() {
        // Generated picked on one channel, then a channel speaking Spanish with captions.
        let spanishCaptions = LiveSubtitleTracks(known: true, captions: [LiveCaptionTrack(id: "cc1", language: "es")], generated: true, audioLanguage: "es")
        #expect(spanishCaptions.resolve(.generated) == .captions("cc1"))
        #expect(generatedOnly.resolve(.captions("cc2")) == .generated)
        #expect(spanishNone.resolve(.generated) == nil)
    }

    @Test func theyStartOnWithStartingSubtitlesOnOrTheDevicesClosedCaptions() {
        #expect(LiveSubtitles.startOn(SubtitlePreferences(mode: .on), closedCaptioning: false))
        #expect(LiveSubtitles.startOn(SubtitlePreferences(mode: .off), closedCaptioning: true))
        #expect(!LiveSubtitles.startOn(SubtitlePreferences(mode: .off), closedCaptioning: false))
        // Forced only has nothing to show on a broadcast.
        #expect(!LiveSubtitles.startOn(SubtitlePreferences(mode: .forced), closedCaptioning: false))
        #expect(!LiveSubtitles.startOn(SubtitlePreferences(mode: .forced, foreignAudio: true), closedCaptioning: false))
    }

    @Test func theFootnoteSaysTheChoiceIsKeptAndWhyAKindIsMissing() {
        #expect(LiveSubtitles.footnote(both, number: "4.1") == ["Kept when you change channel."])
        #expect(LiveSubtitles.footnote(generatedOnly, number: "7.1") == ["No captions came with 7.1.", "Kept when you change channel."])
        #expect(LiveSubtitles.footnote(spanishNone, number: "31.1") == ["No captions came with 31.1.", "Subtitles written from the speech are in English only."])
        #expect(LiveSubtitles.footnote(LiveSubtitleTracks(known: true, audioLanguage: "en"), number: "9.1") == ["No captions came with 9.1."])
    }

    @Test func afterAChangeTheBannerSaysSoOnlyWhenTheKindChanged() {
        var generated = generatedOnly
        generated.shown = .generated
        #expect(LiveSubtitles.changeNote(before: .captions("cc1"), after: generated, number: "7.1")
            == LiveSubtitleNote(text: "Subtitles: English (Generated) · 7.1 sends no captions", showing: true))
        #expect(LiveSubtitles.changeNote(before: .generated, after: spanishNone, number: "31.1")
            == LiveSubtitleNote(text: "No subtitles on 31.1 · back on a channel that has them", showing: false))
        var captions = both
        captions.shown = .captions("cc1")
        #expect(LiveSubtitles.changeNote(before: nil, after: captions, number: "4.1") == LiveSubtitleNote(text: "Subtitles: Captions", showing: true))
        #expect(LiveSubtitles.changeNote(before: .generated, after: captions, number: "4.1") == LiveSubtitleNote(text: "Subtitles: Captions", showing: true))
        // The same kind, or nothing to nothing: no line.
        #expect(LiveSubtitles.changeNote(before: .captions("cc2"), after: captions, number: "4.1") == nil)
        #expect(LiveSubtitles.changeNote(before: nil, after: spanishNone, number: "31.1") == nil)
        // Generated on a channel that has captions too, because the person picked it: no "sends no captions".
        var picked = both
        picked.shown = .generated
        #expect(LiveSubtitles.changeNote(before: nil, after: picked, number: "4.1")?.text == "Subtitles: English (Generated)")
        // Not until the tracks are read.
        #expect(LiveSubtitles.changeNote(before: .captions("cc1"), after: LiveSubtitleTracks(), number: "7.1") == nil)
    }

    @Test func overThePictureWhenAChannelHasNone() {
        #expect(LiveSubtitles.nothingHere(number: "31.1") == "No subtitles on 31.1 · they come back on a channel that has them")
    }

    @Test func linesDropEmptyLinesAndTheGeneratedPrefix() {
        #expect(LiveSubtitles.lines(["[KETTLE WHISTLES]\nFive minutes left.", "  "], shown: .captions("cc1")) == ["[KETTLE WHISTLES]", "Five minutes left."])
        #expect(LiveSubtitles.lines(["Transcribed: Third down."], shown: .generated) == ["Third down."])
        #expect(LiveSubtitles.cueLabel(["Ten minutes", "left."], shown: .captions("cc1")) == "Captions: Ten minutes left.")
        #expect(LiveSubtitles.cueLabel(["Third down."], shown: .generated) == "Subtitles written from the speech: Third down.")
    }
}
