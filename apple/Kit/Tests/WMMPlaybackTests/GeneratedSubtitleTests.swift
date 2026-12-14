import Foundation
import Testing
@testable import WMMPlayback
import WMMModel

/// The subtitles the device writes from the speech (iOS and tvOS 27): listed
/// where the player offers them for English or undetermined audio, chosen
/// on the player with nothing asked of the server, and drawn from the
/// player's cue. Simulators offer none, so this is the only place the
/// choosing runs before a device.
@MainActor
@Suite struct GeneratedSubtitleTests {
    let h = Harness()
    let french = AudioOption(index: 3, label: "French · AAC Stereo", language: "fre", isDefault: false)

    @Test func offeredForEnglishAudioTheyComeAfterOffAndChoosingThemAsksTheServerNothing() async {
        h.player.offersGenerated = .offered(language: "en-US")
        await h.start(decision(subtitles: [textSub("s3")]))
        #expect(h.state.subtitles.map(\.id) == [GeneratedSubtitles.id, "s3"])
        #expect(h.state.subtitles.first?.label == "English (Generated)")
        #expect(h.state.subtitles.first?.detail == "Written from the speech")
        #expect(h.state.selectedSubtitle == nil)

        h.controller.selectSubtitle(GeneratedSubtitles.id)
        await h.run()
        #expect(h.state.selectedSubtitle == GeneratedSubtitles.id)
        #expect(h.player.showsGenerated)
        #expect(h.gateway.decisions.count == 1, "no new stream")
        #expect(h.gateway.subtitleFetches.isEmpty)
        #expect(h.state.timing == nil, "no timing to move")

        await h.advance(4_000)
        h.player.write("The tide is in.")
        #expect(h.state.cues == [SubtitleCue(startMs: 4_000, endMs: 4_000, text: "The tide is in.")])
        h.player.write(nil)
        #expect(h.state.cues.isEmpty)
    }

    @Test func audioWithNoLanguageGivenGetsThemAndAudioInAnotherLanguageDoesNot() async {
        h.player.offersGenerated = .offered(language: "en-US")
        await h.start(decision(audio: [AudioOption(index: 1, label: "Track 1", language: "und", isDefault: true)], selectedAudio: 1))
        #expect(h.state.subtitles.map(\.id) == [GeneratedSubtitles.id])
        await h.release()

        let other = Harness()
        other.player.offersGenerated = .offered(language: "en-US")
        await other.start(decision(audio: [french], selectedAudio: 3))
        #expect(other.state.subtitles.isEmpty)
        other.controller.selectSubtitle(GeneratedSubtitles.id)
        await other.run()
        #expect(other.state.selectedSubtitle == nil)
        #expect(!other.player.showsGenerated)
    }

    @Test func nothingIsListedWhileThePlayerOffersNoneOrDoesNotKnowYet() async {
        h.player.offersGenerated = .unknown
        await h.start(decision(subtitles: [textSub("s3")]))
        #expect(h.state.subtitles.map(\.id) == ["s3"])
        h.controller.selectSubtitle(GeneratedSubtitles.id)
        await h.run()
        #expect(h.state.selectedSubtitle == nil)
        h.player.offer(.none)
        await h.run()
        #expect(h.state.subtitles.map(\.id) == ["s3"])
        h.player.offer(.offered(language: "en"))
        await h.run()
        #expect(h.state.subtitles.map(\.id) == [GeneratedSubtitles.id, "s3"])
    }

    @Test func aTrackOrOffTurnsThemOff() async {
        h.gateway.subtitleFiles = ["/api/files/1/subtitles/s3.vtt": "WEBVTT\n\n00:00:05.000 --> 00:00:08.000\nFirst\n"]
        h.player.offersGenerated = .offered(language: "en-US")
        await h.start(decision(subtitles: [textSub("s3")]))
        h.controller.selectSubtitle(GeneratedSubtitles.id)
        await h.run()

        h.controller.selectSubtitle("s3")
        await h.run()
        #expect(h.state.selectedSubtitle == "s3")
        #expect(!h.player.showsGenerated)
        #expect(h.gateway.subtitleFetches.count == 1)

        h.controller.selectSubtitle(GeneratedSubtitles.id)
        await h.run()
        #expect(h.state.selectedSubtitle == GeneratedSubtitles.id)
        #expect(h.state.cues.isEmpty, "the track's cues went with it")
        h.controller.selectSubtitle(nil)
        await h.run()
        #expect(h.state.selectedSubtitle == nil)
        #expect(!h.player.showsGenerated)
        #expect(h.gateway.decisions.count == 1)
    }

    @Test func aBurnedInSubtitleGivesWayToAStreamWithoutIt() async throws {
        h.player.offersGenerated = .offered(language: "en-US")
        await h.start(PlayRequest(fileID: 1, startMs: 5_000, title: "Lighthouse", subtitleID: "s4"), answer: { r in
            decision(subtitles: [textSub("s3"), textSub("s4", "image")], burnInSubtitleID: r.subtitleID == "s4" || r.burnIn ? r.subtitleID : nil)
        })
        #expect(h.state.selectedSubtitle == "s4")
        h.controller.selectSubtitle(GeneratedSubtitles.id)
        await h.run()
        let asked = try #require(h.gateway.decisions.last)
        #expect(h.gateway.decisions.count == 2)
        #expect(asked.subtitleID == nil && !asked.burnIn)
        #expect(h.player.loads.last?.generatedSubtitles == true)
        #expect(h.state.selectedSubtitle == GeneratedSubtitles.id)
    }

    @Test func aNewStreamKeepsThemOnUntilItTurnsOutNotToOfferThem() async {
        h.player.offersGenerated = .offered(language: "en-US")
        await h.start(decision())
        h.controller.selectSubtitle(GeneratedSubtitles.id)
        await h.run()

        // Another quality: a new stream, its tracks not known yet.
        h.player.offersGenerated = .unknown
        h.controller.selectQuality(.hd)
        await h.run()
        #expect(h.player.loads.count == 2)
        #expect(h.player.loads.last?.generatedSubtitles == true)
        #expect(h.state.selectedSubtitle == GeneratedSubtitles.id)
        #expect(h.state.subtitles.map(\.label) == ["English (Generated)"])
        #expect(h.gateway.decisions.last?.subtitleID == nil)

        h.player.offer(.none)
        await h.run()
        #expect(h.state.selectedSubtitle == nil)
        #expect(h.state.subtitles.isEmpty)
        #expect(!h.player.showsGenerated)
    }

    @Test func audioInAnotherLanguageTurnsThemOff() async {
        h.player.offersGenerated = .offered(language: "en-US")
        await h.start { r in decision(audio: [english, french], selectedAudio: r.audioIndex ?? 1) }
        h.controller.selectSubtitle(GeneratedSubtitles.id)
        await h.run()
        h.controller.selectAudio(3)
        await h.run()
        #expect(h.state.selectedAudio == 3)
        #expect(h.state.selectedSubtitle == nil)
        #expect(h.state.subtitles.isEmpty)
        #expect(!h.player.showsGenerated)
    }

    @Test func theNextPlayStartsWithThemOff() async {
        h.player.offersGenerated = .offered(language: "en-US")
        await h.start(decision())
        h.controller.selectSubtitle(GeneratedSubtitles.id)
        await h.run()
        await h.start(PlayRequest(fileID: 2, title: "Copper Valley"), decision(playID: "b2"))
        #expect(h.player.loads.last?.generatedSubtitles == false)
        #expect(h.state.selectedSubtitle == nil)
        #expect(h.state.subtitles.map(\.id) == [GeneratedSubtitles.id])
    }
}
