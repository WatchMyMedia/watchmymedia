package media.watchmy.client.tv.player

import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.PlayerUiState
import media.watchmy.client.model.Segment
import media.watchmy.client.model.SegmentKind
import media.watchmy.client.model.UpNext
import media.watchmy.client.model.UpNextPrompt
import media.watchmy.client.ui.PlayerKey
import org.junit.Assert.assertEquals
import org.junit.Test

class PlayerKeysTest {
    @Test
    fun leftAndRightSeekUnlessFocusIsInTheButtonRow() {
        assertEquals(KeyAction.Seek(forward = false), routeKey(PlayerKey.Left, Overlay.None, controlsVisible = false, FocusArea.Root))
        assertEquals(KeyAction.Seek(forward = true), routeKey(PlayerKey.Right, Overlay.None, controlsVisible = true, FocusArea.Scrubber))
        assertEquals(KeyAction.PassThrough, routeKey(PlayerKey.Right, Overlay.None, controlsVisible = true, FocusArea.Buttons))
    }

    @Test
    fun skipTakesOkAndDownToTheScrubberAndNothingElse() {
        for (shown in listOf(false, true)) {
            assertEquals(KeyAction.PassThrough, routeKey(PlayerKey.Centre, Overlay.None, controlsVisible = shown, FocusArea.Skip))
            assertEquals(KeyAction.ToScrubber, routeKey(PlayerKey.Down, Overlay.None, controlsVisible = shown, FocusArea.Skip))
            assertEquals(KeyAction.Swallow, routeKey(PlayerKey.Up, Overlay.None, controlsVisible = shown, FocusArea.Skip))
            assertEquals(KeyAction.Swallow, routeKey(PlayerKey.Left, Overlay.None, controlsVisible = shown, FocusArea.Skip))
            assertEquals(KeyAction.Swallow, routeKey(PlayerKey.Right, Overlay.None, controlsVisible = shown, FocusArea.Skip))
        }
        // Back from Skip goes to the scrubber, and from there hides the controls.
        assertEquals(BackAction.ToScrubber, backAction(Overlay.None, controlsVisible = false, FocusArea.Skip))
        assertEquals(BackAction.HideControls, backAction(Overlay.None, controlsVisible = true, FocusArea.Scrubber))
        // The remote's media keys still seek and play from Skip.
        assertEquals(KeyAction.Seek(forward = true), routeKey(PlayerKey.FastForward, Overlay.None, controlsVisible = false, FocusArea.Skip))
        assertEquals(KeyAction.TogglePlayPause, routeKey(PlayerKey.PlayPause, Overlay.None, controlsVisible = false, FocusArea.Skip))
    }

    @Test
    fun theQuestionsAboutTheSceneAreAboveSkipAndTheScrubber() {
        // Up from Skip reaches the questions where they are offered, and is swallowed where they aren't.
        assertEquals(KeyAction.ToQuestions, routeKey(PlayerKey.Up, Overlay.None, controlsVisible = true, FocusArea.Skip, questions = true))
        assertEquals(KeyAction.Swallow, routeKey(PlayerKey.Up, Overlay.None, controlsVisible = true, FocusArea.Skip, questions = false))
        // From the scrubber Up opens their icon, unless Skip shows: it goes there first. Without them it is the scrubber's.
        assertEquals(KeyAction.ToQuestions, routeKey(PlayerKey.Up, Overlay.None, controlsVisible = true, FocusArea.Scrubber, questions = true))
        assertEquals(KeyAction.PassThrough, routeKey(PlayerKey.Up, Overlay.None, controlsVisible = true, FocusArea.Scrubber, questions = true, skip = true))
        assertEquals(KeyAction.PassThrough, routeKey(PlayerKey.Up, Overlay.None, controlsVisible = true, FocusArea.Scrubber, questions = false))
        // In the row: ◀ ▶ move along it and OK asks; ▲ does nothing; ▼ and Back fold it, back where focus came from.
        for (key in listOf(PlayerKey.Left, PlayerKey.Right, PlayerKey.Centre)) {
            assertEquals("$key", KeyAction.PassThrough, routeKey(key, Overlay.None, controlsVisible = true, FocusArea.Questions, questions = true))
        }
        assertEquals(KeyAction.Swallow, routeKey(PlayerKey.Up, Overlay.None, controlsVisible = true, FocusArea.Questions, questions = true))
        assertEquals(KeyAction.FoldQuestions, routeKey(PlayerKey.Down, Overlay.None, controlsVisible = true, FocusArea.Questions, questions = true))
        assertEquals(BackAction.FoldQuestions, backAction(Overlay.None, controlsVisible = true, FocusArea.Questions))
        // The remote's media keys still work from the row.
        assertEquals(KeyAction.TogglePlayPause, routeKey(PlayerKey.PlayPause, Overlay.None, controlsVisible = true, FocusArea.Questions, questions = true))
    }

    @Test
    fun theAnswerKeepsTheDpadAndBackClosesIt() {
        val playing = PlayerUiState(status = PlayerStatus.Paused)
        assertEquals(Overlay.Scene, overlayOf(playing, picker = null, scene = true))
        // Audio & subtitles and the episode list are over it; an error is over everything.
        assertEquals(Overlay.Picker, overlayOf(playing, PickerSection.Audio, scene = true))
        assertEquals(Overlay.Episodes, overlayOf(playing, picker = null, episodes = true, scene = true))
        assertEquals(Overlay.Message, overlayOf(PlayerUiState(status = PlayerStatus.Error), picker = null, scene = true))
        for (key in listOf(PlayerKey.Left, PlayerKey.Right, PlayerKey.Up, PlayerKey.Down, PlayerKey.Centre)) {
            assertEquals("$key", KeyAction.PassThrough, routeKey(key, Overlay.Scene, controlsVisible = false, FocusArea.Root))
        }
        // Seeking waits until the answer is closed; Play is the answer's Resume (the screen turns it into one).
        assertEquals(KeyAction.Swallow, routeKey(PlayerKey.FastForward, Overlay.Scene, controlsVisible = false, FocusArea.Root))
        assertEquals(KeyAction.TogglePlayPause, routeKey(PlayerKey.PlayPause, Overlay.Scene, controlsVisible = false, FocusArea.Root))
        assertEquals(BackAction.CloseScene, backAction(Overlay.Scene, controlsVisible = false))
    }

    @Test
    fun centrePlaysOrPausesUnlessAControlHasFocus() {
        assertEquals(KeyAction.TogglePlayPause, routeKey(PlayerKey.Centre, Overlay.None, controlsVisible = false, FocusArea.Root))
        assertEquals(KeyAction.TogglePlayPause, routeKey(PlayerKey.Centre, Overlay.None, controlsVisible = true, FocusArea.Scrubber))
        assertEquals(KeyAction.PassThrough, routeKey(PlayerKey.Centre, Overlay.None, controlsVisible = false, FocusArea.Skip))
        assertEquals(KeyAction.PassThrough, routeKey(PlayerKey.Centre, Overlay.None, controlsVisible = true, FocusArea.Buttons))
    }

    @Test
    fun upAndDownBringTheControlsBackThenMoveFocus() {
        assertEquals(KeyAction.ShowControls, routeKey(PlayerKey.Up, Overlay.None, controlsVisible = false, FocusArea.Root))
        assertEquals(KeyAction.ShowControls, routeKey(PlayerKey.Down, Overlay.None, controlsVisible = false, FocusArea.Root))
        assertEquals(KeyAction.PassThrough, routeKey(PlayerKey.Down, Overlay.None, controlsVisible = true, FocusArea.Scrubber))
    }

    @Test
    fun overlaysKeepTheDpadAndMediaKeysStillWorkUnderTheCardAndPicker() {
        for (overlay in listOf(Overlay.UpNext, Overlay.Picker, Overlay.StillWatching, Overlay.Message)) {
            for (key in listOf(PlayerKey.Left, PlayerKey.Right, PlayerKey.Up, PlayerKey.Down, PlayerKey.Centre)) {
                assertEquals("$key under $overlay", KeyAction.PassThrough, routeKey(key, overlay, controlsVisible = false, FocusArea.Root))
            }
        }
        assertEquals(KeyAction.TogglePlayPause, routeKey(PlayerKey.PlayPause, Overlay.UpNext, false, FocusArea.Root))
        assertEquals(KeyAction.TogglePlayPause, routeKey(PlayerKey.PlayPause, Overlay.Picker, false, FocusArea.Root))
        assertEquals(KeyAction.Seek(forward = false), routeKey(PlayerKey.Rewind, Overlay.UpNext, false, FocusArea.Root))
        assertEquals(KeyAction.Swallow, routeKey(PlayerKey.Rewind, Overlay.Picker, false, FocusArea.Root))
        assertEquals(KeyAction.Swallow, routeKey(PlayerKey.PlayPause, Overlay.StillWatching, false, FocusArea.Root))
        assertEquals(KeyAction.Swallow, routeKey(PlayerKey.PlayPause, Overlay.Message, false, FocusArea.Root))
        assertEquals(KeyAction.PlayNext, routeKey(PlayerKey.Next, Overlay.UpNext, false, FocusArea.Root))
        // The remote's Next plays the next episode with nothing over the video too, when there is one.
        assertEquals(KeyAction.PlayNext, routeKey(PlayerKey.Next, Overlay.None, true, FocusArea.Scrubber, hasNext = true))
        assertEquals(KeyAction.Swallow, routeKey(PlayerKey.Next, Overlay.None, true, FocusArea.Scrubber, hasNext = false))
        assertEquals(KeyAction.Swallow, routeKey(PlayerKey.Next, Overlay.Episodes, false, FocusArea.Root, hasNext = true))
    }

    @Test
    fun mediaKeysAndShortcuts() {
        assertEquals(KeyAction.Seek(forward = true), routeKey(PlayerKey.FastForward, Overlay.None, controlsVisible = true, FocusArea.Buttons))
        assertEquals(KeyAction.Play, routeKey(PlayerKey.Play, Overlay.None, false, FocusArea.Root))
        assertEquals(KeyAction.Pause, routeKey(PlayerKey.Pause, Overlay.None, false, FocusArea.Root))
        assertEquals(KeyAction.OpenPicker(PickerSection.Subtitles), routeKey(PlayerKey.Captions, Overlay.None, false, FocusArea.Root))
        assertEquals(KeyAction.OpenPicker(PickerSection.Audio), routeKey(PlayerKey.AudioTrack, Overlay.None, false, FocusArea.Root))
        assertEquals(KeyAction.Leave, routeKey(PlayerKey.Stop, Overlay.Message, false, FocusArea.Root))
    }

    @Test
    fun backIsNeverSwallowedSoTheBackHandlerGetsIt() {
        for (overlay in Overlay.entries) {
            assertEquals(KeyAction.PassThrough, routeKey(PlayerKey.Back, overlay, controlsVisible = true, FocusArea.Scrubber))
            assertEquals(KeyAction.PassThrough, routeKey(PlayerKey.Other, overlay, controlsVisible = true, FocusArea.Scrubber))
        }
    }

    @Test
    fun backClosesTheSheetOrCardThenHidesTheControlsThenLeaves() {
        assertEquals(BackAction.ClosePicker, backAction(Overlay.Picker, controlsVisible = false))
        assertEquals(BackAction.WatchCredits, backAction(Overlay.UpNext, controlsVisible = false))
        // A problem screen's Back does what its last button does: Stop.
        assertEquals(BackAction.StopWatching, backAction(Overlay.StillWatching, controlsVisible = true))
        assertEquals(BackAction.HideControls, backAction(Overlay.None, controlsVisible = true))
        assertEquals(BackAction.Leave, backAction(Overlay.None, controlsVisible = false))
        assertEquals(BackAction.Leave, backAction(Overlay.Message, controlsVisible = true))
    }

    @Test
    fun overlaysInOrderOfImportance() {
        val card = UpNextPrompt(UpNext(2, 2, 1, "Show", 1, 2, "Two", null), 10_000)
        val base = PlayerUiState(status = PlayerStatus.Playing)
        assertEquals(Overlay.None, overlayOf(base, null))
        assertEquals(Overlay.UpNext, overlayOf(base.copy(upNext = card), null))
        assertEquals(Overlay.Picker, overlayOf(base.copy(upNext = card), PickerSection.Audio))
        assertEquals(Overlay.StillWatching, overlayOf(base.copy(upNext = card, askStillWatching = true), PickerSection.Audio))
        assertEquals(Overlay.Message, overlayOf(base.copy(askStillWatching = true, stopMessage = "Stopped by admin"), null))
        assertEquals(Overlay.Message, overlayOf(base.copy(status = PlayerStatus.Error, error = "Failed"), null))
        // A non-fatal error is a banner, not an overlay.
        assertEquals(Overlay.None, overlayOf(base.copy(error = "Track change failed", segments = listOf(Segment(SegmentKind.Intro, 0, 1))), null))
    }
}
