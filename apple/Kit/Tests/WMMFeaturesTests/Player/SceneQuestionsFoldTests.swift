import Foundation
import Testing
@testable import WMMFeatures
import WMMModel

/// The questions about the moment folded into one sparkle on iPhone and
/// iPad: the tap that shows the controls pulls them out, and they fold 3 s
/// after the last touch on them, at a touch on another control, when the
/// controls hide and when a question is asked.
@MainActor
@Suite struct SceneQuestionsFoldTests {
    /// A tap in the middle of the picture, away from the double-tap seek's sides.
    private func tapMiddle(_ h: PlayerHarness) {
        h.model.tap(x: 500, width: 1_000)
    }

    /// Hides the controls with a tap and shows them again with another: the tap that pulls the questions out.
    private func showByTap(_ h: PlayerHarness) async {
        // Past any earlier tap, so this one isn't its second.
        await h.time.advance(byMs: PlayerChromeModel.doubleTapMs + 1)
        if h.model.controlsVisible {
            tapMiddle(h)
            await h.time.advance(byMs: PlayerChromeModel.doubleTapMs)
        }
        #expect(!h.model.controlsVisible)
        tapMiddle(h)
        await h.time.settle()
    }

    @Test func thePlayerOpensWithTheQuestionsFolded() async {
        let h = PlayerHarness()
        await h.time.settle()
        #expect(h.model.controlsVisible)
        #expect(!h.model.questionsFold.isOut)
    }

    @Test func theTapThatShowsTheControlsPullsThemOutAndTheyFoldThreeSecondsLater() async {
        // Paused, so the controls stay and only the questions fold.
        let h = PlayerHarness(status: .paused)
        await showByTap(h)
        #expect(h.model.controlsVisible)
        #expect(h.model.questionsFold.isOut)
        await h.time.advance(byMs: SceneQuestionsFold.foldDelayMs - 1)
        #expect(h.model.questionsFold.isOut)
        await h.time.advance(byMs: 1)
        #expect(!h.model.questionsFold.isOut, "folded after 3 s untouched")
        #expect(h.model.controlsVisible, "the controls stay up while paused")
    }

    @Test func whilePlayingTheyFoldAsTheControlsHide() async {
        let h = PlayerHarness()
        await showByTap(h)
        #expect(h.model.questionsFold.isOut)
        await h.time.advance(byMs: PlayerChromeModel.hideDelayMs)
        #expect(!h.model.controlsVisible)
        #expect(!h.model.questionsFold.isOut)
    }

    @Test func aTouchOnThemPushesTheFoldBack() async {
        let h = PlayerHarness(status: .paused)
        await showByTap(h)
        await h.time.advance(byMs: 2_000)
        h.model.questionsFold.touched()
        await h.time.advance(byMs: 2_999)
        #expect(h.model.questionsFold.isOut)
        await h.time.advance(byMs: 1)
        #expect(!h.model.questionsFold.isOut)
    }

    @Test func aTouchOnAnotherControlFoldsThemAtOnce() async {
        let h = PlayerHarness(status: .paused)
        await showByTap(h)
        h.model.togglePlayPause()
        #expect(!h.model.questionsFold.isOut)
        #expect(h.model.controlsVisible)

        await showByTap(h)
        h.model.seek(byMs: 10_000)
        #expect(!h.model.questionsFold.isOut, "the 10 s buttons and the scrubber")

        await showByTap(h)
        h.model.openPicker(.audio)
        #expect(!h.model.questionsFold.isOut, "the options")

        h.model.closePicker()
        await showByTap(h)
        h.model.showControls()
        #expect(!h.model.questionsFold.isOut, "Fill, Episodes, a key: whatever shows the controls but a tap on the picture")
    }

    @Test func theTapThatHidesTheControlsFoldsThem() async {
        let h = PlayerHarness(status: .paused)
        await showByTap(h)
        await h.time.advance(byMs: PlayerChromeModel.doubleTapMs + 1)
        tapMiddle(h)
        await h.time.advance(byMs: PlayerChromeModel.doubleTapMs)
        #expect(!h.model.controlsVisible)
        #expect(!h.model.questionsFold.isOut)
    }

    @Test func aDoubleTapThatSeeksFoldsThem() async {
        let h = PlayerHarness(status: .paused)
        await showByTap(h)
        await h.time.advance(byMs: 1_000)
        h.model.tap(x: 900, width: 1_000)
        h.model.tap(x: 900, width: 1_000)
        #expect(h.spy.calls.contains("seekBy \(DoubleTapSeek.stepMs)"))
        #expect(!h.model.questionsFold.isOut)
    }

    @Test func aQuestionFoldsThemAndResumeLeavesThemFolded() async {
        let h = PlayerHarness()
        await showByTap(h)
        h.model.pauseForQuestion()
        #expect(!h.model.questionsFold.isOut, "asking folds them")
        h.model.resumeFromQuestion()
        #expect(h.model.controlsVisible, "Resume brings the controls back")
        #expect(!h.model.questionsFold.isOut, "and not the questions")
    }

    @Test func picturesInPictureFoldsThemWithTheControls() async {
        let h = PlayerHarness(status: .paused)
        await showByTap(h)
        h.model.pictureInPictureChanged(active: true, appActive: true)
        #expect(!h.model.questionsFold.isOut)
        h.model.pictureInPictureChanged(active: false, appActive: true)
        #expect(h.model.controlsVisible)
        #expect(!h.model.questionsFold.isOut)
    }

    // MARK: Holds

    @Test func thePointerRestingOnTheSparkleBringsThemOutAndHoldsTheControls() async {
        let h = PlayerHarness()
        await h.time.settle()
        h.model.holdQuestions("pointer", true)
        #expect(h.model.questionsFold.isOut)
        await h.time.advance(byMs: 10_000)
        #expect(h.model.controlsVisible, "the controls stay while the pointer rests on them")
        #expect(h.model.questionsFold.isOut)
        h.model.holdQuestions("pointer", false)
        #expect(h.model.questionsFold.isOut, "out a while after the pointer leaves")
        await h.time.advance(byMs: SceneQuestionsFold.foldDelayMs)
        #expect(!h.model.questionsFold.isOut)
    }

    @Test func askingWithThePointerStillOnThemLeavesThemFolded() async {
        let h = PlayerHarness()
        await h.time.settle()
        h.model.holdQuestions("pointer", true)
        h.model.pauseForQuestion()
        #expect(!h.model.questionsFold.isOut)
        h.model.holdQuestions("pointer", false)
        await h.time.settle()
        #expect(!h.model.questionsFold.isOut, "letting go doesn't bring them back")
    }

    @Test func askSomethingElseOpensTheFieldAndTheKeyboardHoldsItOut() async {
        let h = PlayerHarness()
        await h.time.settle()
        h.model.askSomethingElse()
        #expect(h.model.questionsFold.isOut)
        #expect(h.model.questionsFold.typing)
        h.model.holdQuestions("typing", true)
        await h.time.advance(byMs: 10_000)
        #expect(h.model.questionsFold.typing)
        #expect(h.model.controlsVisible)
        // Return asks: the field closes and they fold; the keyboard going changes nothing.
        h.model.pauseForQuestion()
        #expect(!h.model.questionsFold.typing)
        #expect(!h.model.questionsFold.isOut)
        h.model.holdQuestions("typing", false)
        await h.time.settle()
        #expect(!h.model.questionsFold.isOut)
    }

    @Test func aFieldClosedEmptyLeavesTheQuestionsOutAWhile() async {
        let h = PlayerHarness(status: .paused)
        await h.time.settle()
        h.model.askSomethingElse()
        h.model.holdQuestions("typing", true)
        await h.time.advance(byMs: 5_000)
        h.model.holdQuestions("typing", false)
        h.model.stopTyping()
        #expect(!h.model.questionsFold.typing)
        #expect(h.model.questionsFold.isOut)
        await h.time.advance(byMs: SceneQuestionsFold.foldDelayMs)
        #expect(!h.model.questionsFold.isOut)
    }

    @Test func theMenuFoldsThemAndHoldsTheControlsWhileOpen() async {
        let h = PlayerHarness()
        await showByTap(h)
        h.model.questionsMenu(open: true)
        #expect(!h.model.questionsFold.isOut, "the menu holds the same questions")
        await h.time.advance(byMs: 10_000)
        #expect(h.model.controlsVisible, "the menu's sparkle stays under it")
        h.model.questionsMenu(open: false)
        await h.time.advance(byMs: PlayerChromeModel.hideDelayMs)
        #expect(!h.model.controlsVisible)
    }

    @Test func withVoiceOverTheyAreAlwaysOut() async {
        let h = PlayerHarness()
        await h.time.settle()
        h.model.questionsFold.voiceOver = true
        #expect(h.model.questionsFold.isOut)
        h.model.pauseForQuestion()
        h.model.resumeFromQuestion()
        await h.time.advance(byMs: 10_000)
        #expect(h.model.questionsFold.isOut)
    }

    // MARK: The fold on its own

    @Test func aHoldLetGoByAFoldIsIgnored() async {
        let time = ManualTime()
        let fold = SceneQuestionsFold(now: { time.nowMs }, sleep: { try await time.sleep($0) })
        fold.hold("scrolling", true)
        #expect(fold.isOut)
        #expect(fold.foldAtMs == nil)
        fold.fold()
        #expect(!fold.isOut)
        fold.hold("scrolling", false)
        #expect(!fold.isOut)
        #expect(fold.foldAtMs == nil)
    }

    @Test func aTouchWhileFoldedDoesNotBringThemOut() async {
        let time = ManualTime()
        let fold = SceneQuestionsFold(now: { time.nowMs }, sleep: { try await time.sleep($0) })
        fold.touched()
        #expect(!fold.isOut)
        fold.stopTyping()
        #expect(!fold.isOut)
    }
}
