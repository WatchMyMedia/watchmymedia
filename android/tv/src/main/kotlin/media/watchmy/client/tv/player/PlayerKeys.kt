package media.watchmy.client.tv.player

import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.PlayerUiState
import media.watchmy.client.ui.PlayerKey

/** What is over the video and takes the remote. */
internal enum class Overlay { None, UpNext, Picker, Episodes, Scene, StillWatching, Message }

/**
 * The overlay up now, most important first: an admin's stop or a fatal
 * error, Still watching, the picker or the episode list, a question about
 * the scene (its answer, or the keyboard to type one), the Next Episode card.
 */
internal fun overlayOf(state: PlayerUiState, picker: PickerSection?, episodes: Boolean = false, scene: Boolean = false): Overlay = when {
    state.stopMessage != null || state.status == PlayerStatus.Error -> Overlay.Message
    state.askStillWatching -> Overlay.StillWatching
    picker != null -> Overlay.Picker
    episodes -> Overlay.Episodes
    scene -> Overlay.Scene
    state.upNext != null -> Overlay.UpNext
    else -> Overlay.None
}

/** Where focus is while no overlay is up. [Root] is the screen itself (controls hidden); [Questions] the row about the scene at the top. */
internal enum class FocusArea { Root, Skip, Scrubber, Buttons, Questions }

/** Where a panel opens: Audio & subtitles on its audio or its subtitles, Quality, or Playback info. */
internal enum class PickerSection { Audio, Subtitles, Quality, Info }

/** What a key press does. */
internal sealed interface KeyAction {
    /** The focused control takes it: focus moves, Centre clicks. */
    data object PassThrough : KeyAction

    /** Swallowed, so it neither moves focus nor clicks. */
    data object Swallow : KeyAction

    data object ShowControls : KeyAction

    /** From Skip, down to the scrubber, showing the controls. */
    data object ToScrubber : KeyAction

    /** From Skip or the scrubber, up to the questions about the scene: their icon opens, with focus on the first. */
    data object ToQuestions : KeyAction

    /** From the questions, down: they fold into their icon, and focus goes back to the control it came from. */
    data object FoldQuestions : KeyAction

    data class Seek(val forward: Boolean) : KeyAction

    data object TogglePlayPause : KeyAction

    data object Play : KeyAction

    data object Pause : KeyAction

    data object PlayNext : KeyAction

    data class OpenPicker(val section: PickerSection) : KeyAction

    data object Leave : KeyAction
}

/**
 * The player's remote, for a key-down. Left and right seek unless focus is in
 * the button row (where they move along it) or on Skip (where they do
 * nothing); Centre plays or pauses unless a control has focus; with the
 * controls hidden, Up and Down only bring them back. From Skip, Down goes to
 * the scrubber and Up to the questions about the scene ([questions]), or
 * nowhere without them; from the scrubber Up goes to Skip where it shows
 * ([skip]), else to the questions. The questions are folded into an icon
 * that is never focused: going up to them opens it. In them ◀ ▶ and Centre
 * are the row's, Up does nothing and Down folds them. An overlay (Up next, a panel, an answer, a
 * problem) keeps the D-pad for its own buttons; media keys still work under
 * Up next and the panels. Back is not routed here: the screen takes it on key-up and asks
 * [backAction].
 */
internal fun routeKey(key: PlayerKey, overlay: Overlay, controlsVisible: Boolean, focus: FocusArea, hasNext: Boolean = false, questions: Boolean = false, skip: Boolean = false): KeyAction {
    if (key == PlayerKey.Back || key == PlayerKey.Other) return KeyAction.PassThrough
    if (overlay == Overlay.Message) return if (key == PlayerKey.Stop) KeyAction.Leave else if (isDpad(key)) KeyAction.PassThrough else KeyAction.Swallow
    val prompt = overlay == Overlay.StillWatching
    return when (key) {
        PlayerKey.Left, PlayerKey.Right -> when {
            overlay != Overlay.None -> KeyAction.PassThrough
            focus == FocusArea.Skip -> KeyAction.Swallow
            controlsVisible && (focus == FocusArea.Buttons || focus == FocusArea.Questions) -> KeyAction.PassThrough
            else -> KeyAction.Seek(forward = key == PlayerKey.Right)
        }
        PlayerKey.Up, PlayerKey.Down -> when {
            overlay != Overlay.None -> KeyAction.PassThrough
            focus == FocusArea.Skip -> if (key == PlayerKey.Down) KeyAction.ToScrubber else if (questions) KeyAction.ToQuestions else KeyAction.Swallow
            focus == FocusArea.Questions -> if (key == PlayerKey.Down) KeyAction.FoldQuestions else KeyAction.Swallow
            !controlsVisible -> KeyAction.ShowControls
            focus == FocusArea.Scrubber && key == PlayerKey.Up && questions && !skip -> KeyAction.ToQuestions
            else -> KeyAction.PassThrough
        }
        PlayerKey.Centre -> when {
            overlay != Overlay.None -> KeyAction.PassThrough
            focus == FocusArea.Skip || focus == FocusArea.Buttons || focus == FocusArea.Questions -> KeyAction.PassThrough
            else -> KeyAction.TogglePlayPause
        }
        PlayerKey.PlayPause -> if (prompt) KeyAction.Swallow else KeyAction.TogglePlayPause
        PlayerKey.Play -> if (prompt) KeyAction.Swallow else KeyAction.Play
        PlayerKey.Pause -> if (prompt) KeyAction.Swallow else KeyAction.Pause
        PlayerKey.Rewind, PlayerKey.FastForward ->
            if (overlay == Overlay.None || overlay == Overlay.UpNext) KeyAction.Seek(forward = key == PlayerKey.FastForward) else KeyAction.Swallow
        PlayerKey.Stop -> KeyAction.Leave
        // The remote's Next plays the next episode, from the card or with nothing over the video.
        PlayerKey.Next -> if (overlay == Overlay.UpNext || (overlay == Overlay.None && hasNext)) KeyAction.PlayNext else KeyAction.Swallow
        PlayerKey.Captions -> if (overlay == Overlay.None) KeyAction.OpenPicker(PickerSection.Subtitles) else KeyAction.Swallow
        PlayerKey.AudioTrack -> if (overlay == Overlay.None) KeyAction.OpenPicker(PickerSection.Audio) else KeyAction.Swallow
        PlayerKey.Menu -> if (overlay == Overlay.None) KeyAction.OpenPicker(PickerSection.Audio) else KeyAction.Swallow
        PlayerKey.Info -> if (overlay == Overlay.None) KeyAction.ShowControls else KeyAction.Swallow
        PlayerKey.Back, PlayerKey.Other -> KeyAction.PassThrough
    }
}

private fun isDpad(key: PlayerKey) = key == PlayerKey.Left || key == PlayerKey.Right || key == PlayerKey.Up || key == PlayerKey.Down || key == PlayerKey.Centre

/**
 * What Back does: close what is open first, then hide the controls, then
 * leave. From Skip it goes to the scrubber; from the questions about the
 * scene they fold, and focus goes back to the control it came from; an
 * answer closes, with the picture still paused. On a problem screen it does
 * what the last button does: Stop, or Back to the title.
 */
internal enum class BackAction { Leave, StopWatching, ClosePicker, CloseEpisodes, CloseScene, WatchCredits, HideControls, ToScrubber, FoldQuestions }

internal fun backAction(overlay: Overlay, controlsVisible: Boolean, focus: FocusArea = FocusArea.Root): BackAction = when (overlay) {
    Overlay.Message -> BackAction.Leave
    Overlay.StillWatching -> BackAction.StopWatching
    Overlay.Picker -> BackAction.ClosePicker
    Overlay.Episodes -> BackAction.CloseEpisodes
    Overlay.Scene -> BackAction.CloseScene
    Overlay.UpNext -> BackAction.WatchCredits
    Overlay.None -> when {
        focus == FocusArea.Skip -> BackAction.ToScrubber
        focus == FocusArea.Questions -> BackAction.FoldQuestions
        controlsVisible -> BackAction.HideControls
        else -> BackAction.Leave
    }
}
