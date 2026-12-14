import Foundation
import Testing
import WMMFakes
import WMMModel
@testable import WMMFeatures

/// The iPhone's Live TV subtitles, on the fakes: 4.1 sends captions, 7.1
/// none but speaks English, 14.1 none and speaks Spanish (``FakeLiveSubtitles``).
@Suite @MainActor
struct LiveSubtitlesModelTests {
    @MainActor private struct Harness {
        let time = ManualTime()
        let controller = FakeLivePlaybackController()
        let repository = FakeLiveTVRepository(guide: FakeLiveGuide())
        let model: LivePlayerModel
        var subtitles: LiveSubtitlesModel { model.subtitles }

        init(on: Bool?, number: String = "4.1") async throws {
            FakeLatency.duration = .zero
            try await repository.refresh()
            let time = time
            let channel = try #require(repository.channels.first { $0.number == number })
            model = LivePlayerModel(
                request: .init(channel: channel), repository: repository, controller: controller,
                subtitlesOn: on, now: { time.nowMs }, sleep: { try await time.sleep($0) }
            )
            model.start()
            await time.settle()
        }

        func change(to number: String) async throws {
            model.switchChannel(try #require(repository.channels.first { $0.number == number }))
            await time.settle()
        }
    }

    @Test func onAtTheStartTheChannelShowsItsCaptions() async throws {
        let h = try await Harness(on: true)
        #expect(h.subtitles.tracks.shown == .captions("cc1"))
        #expect(h.subtitles.showing)
        #expect(h.subtitles.lines == FakeLiveSubtitles.lines(.captions("cc1")))
        #expect(h.subtitles.rows.map(\.chosen) == [false, true, false])
        #expect(h.subtitles.value == "Captions")
        #expect(h.subtitles.footnote == ["Kept when you change channel."])
        // No line at the start: the banner's line is for a change of channel.
        #expect(h.subtitles.note == nil)
    }

    @Test func offAtTheStartNothingShowsAndOffIsTicked() async throws {
        let h = try await Harness(on: false)
        #expect(h.subtitles.tracks.shown == nil)
        #expect(h.subtitles.lines.isEmpty)
        #expect(h.subtitles.rows.map(\.label) == ["Off", "Captions", "English (Generated)"])
        #expect(h.subtitles.rows.first?.chosen == true)
        #expect(h.subtitles.nothingHere == nil)
    }

    @Test func withoutAnAnswerThePlayerLeavesSubtitlesToTheSystem() async throws {
        let h = try await Harness(on: nil)
        #expect(!h.subtitles.handled)
        h.subtitles.choose(.generated)
        #expect(h.subtitles.tracks.shown == nil)
        try await h.change(to: "7.1")
        #expect(h.subtitles.note == nil)
    }

    @Test func onStaysOnAcrossChannelsEachShowingTheBestItHasWithALineInTheBanner() async throws {
        let h = try await Harness(on: true)

        try await h.change(to: "7.1")
        #expect(h.subtitles.tracks.shown == .generated)
        #expect(h.subtitles.note == LiveSubtitleNote(text: "Subtitles: English (Generated) · 7.1 sends no captions", showing: true))
        #expect(h.subtitles.footnote == ["No captions came with 7.1.", "Kept when you change channel."])

        // The line goes after six seconds, not before.
        await h.time.advance(byMs: LiveSubtitlesModel.noteSeconds * 1000 - 1)
        #expect(h.subtitles.note != nil)
        await h.time.advance(byMs: 1)
        #expect(h.subtitles.note == nil)

        try await h.change(to: "14.1")
        #expect(h.subtitles.tracks.shown == nil)
        #expect(h.subtitles.note == LiveSubtitleNote(text: "No subtitles on 14.1 · back on a channel that has them", showing: false))
        #expect(h.subtitles.rows.map(\.label) == ["Off"])
        // Off is ticked because nothing shows, but subtitles are still on.
        #expect(h.subtitles.on)
        // Over the picture only once the banner's line has gone.
        #expect(h.subtitles.nothingHere == nil)
        await h.time.advance(byMs: LiveSubtitlesModel.noteSeconds * 1000)
        #expect(h.subtitles.nothingHere == "No subtitles on 14.1 · they come back on a channel that has them")

        try await h.change(to: "4.1")
        #expect(h.subtitles.tracks.shown == .captions("cc1"))
        #expect(h.subtitles.note == LiveSubtitleNote(text: "Subtitles: Captions", showing: true))
        #expect(h.subtitles.nothingHere == nil)
    }

    @Test func theSameKindOnTheNextChannelNeedsNoLine() async throws {
        let h = try await Harness(on: true)
        let other = try #require(h.repository.channels.first { $0.number != "4.1" && $0.number != "7.1" && $0.number != "14.1" })
        h.model.switchChannel(other)
        await h.time.settle()
        #expect(h.subtitles.tracks.shown == .captions("cc1"))
        #expect(h.subtitles.note == nil)
    }

    @Test func offStaysOffAcrossChannels() async throws {
        let h = try await Harness(on: true)
        h.subtitles.choose(.off)
        #expect(!h.subtitles.on)
        #expect(h.subtitles.tracks.shown == nil)
        try await h.change(to: "7.1")
        #expect(h.subtitles.tracks.shown == nil)
        #expect(h.subtitles.note == nil)
        try await h.change(to: "4.1")
        #expect(h.subtitles.tracks.shown == nil)
        #expect(h.subtitles.lines.isEmpty)
    }

    @Test func pickingOneKindTurnsThemOnAndTheNextChannelShowsItsBest() async throws {
        let h = try await Harness(on: false)
        h.subtitles.choose(.generated)
        #expect(h.subtitles.on)
        #expect(h.subtitles.tracks.shown == .generated)
        #expect(h.subtitles.lines == FakeLiveSubtitles.lines(.generated))
        let other = try #require(h.repository.channels.first { $0.number != "4.1" && $0.number != "7.1" && $0.number != "14.1" })
        h.model.switchChannel(other)
        await h.time.settle()
        // Captions come first on every channel that has them.
        #expect(h.subtitles.tracks.shown == .captions("cc1"))
        #expect(h.subtitles.note?.text == "Subtitles: Captions")
    }

    @Test func choosingClearsTheBannersLine() async throws {
        let h = try await Harness(on: true)
        try await h.change(to: "7.1")
        #expect(h.subtitles.note != nil)
        h.subtitles.choose(.off)
        #expect(h.subtitles.note == nil)
    }

    @Test func theOldChannelsLinesGoWhileAChangeTunes() async throws {
        let h = try await Harness(on: true)
        h.controller.holdsChanges = true
        try await h.change(to: "7.1")
        #expect(h.subtitles.lines.isEmpty)
        #expect(h.subtitles.note == nil)
        h.controller.finishChange()
        await h.time.settle()
        #expect(h.subtitles.lines == FakeLiveSubtitles.lines(.generated))
        #expect(h.subtitles.note?.text == "Subtitles: English (Generated) · 7.1 sends no captions")
    }

    @Test func theMenuKeepsTheControlsUp() async throws {
        let h = try await Harness(on: true)
        h.subtitles.menuOpen = true
        await h.time.advance(byMs: 10_000)
        #expect(h.model.showsControls)
        h.subtitles.menuOpen = false
        await h.time.advance(byMs: ControlsAutoHide.hideDelayMs)
        #expect(!h.model.showsControls)
    }
}
