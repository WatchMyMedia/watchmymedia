package media.watchmy.client.tv.live

import android.view.KeyEvent
import media.watchmy.client.ui.PlayerKey
import media.watchmy.client.ui.playerKey

/** What is open over the picture: On now (Channels without listings), Quality, Go to channel, or the guide. */
internal enum class LivePanel { Channels, Quality, Number, Guide }

/**
 * What a key does in the live player. [ChannelsBefore] and [ChannelsAfter]
 * open On now on the channel before or after the one playing; nothing tunes
 * until a channel is picked there. [PreviousChannel] and [NextChannel] step
 * at once, and only a channel cast to this TV does that.
 */
internal enum class LiveAction { Pass, Swallow, Controls, Channels, ChannelsBefore, ChannelsAfter, Quality, PreviousChannel, NextChannel, LastChannel, Record, Guide, TogglePause, Play, Pause, Leave }
internal enum class LiveBackAction { ClosePanel, KeepWatching, HideControls, Stay, Leave }

/** Numeric remotes and the on-screen keypad share the same exact channel matcher. */
internal fun liveNumberKey(code: Int): Char? = when (code) {
    in KeyEvent.KEYCODE_0..KeyEvent.KEYCODE_9 -> '0' + (code - KeyEvent.KEYCODE_0)
    in KeyEvent.KEYCODE_NUMPAD_0..KeyEvent.KEYCODE_NUMPAD_9 -> '0' + (code - KeyEvent.KEYCODE_NUMPAD_0)
    KeyEvent.KEYCODE_PERIOD, KeyEvent.KEYCODE_NUMPAD_DOT, KeyEvent.KEYCODE_MINUS -> '.'
    KeyEvent.KEYCODE_DEL -> '\b'
    else -> null
}

/**
 * D-pad movement belongs to visible controls and panels. With the controls
 * hidden, ▲ and ▼ open On now on the channel before or after the one
 * playing (the list runs in channel order, so ▲ goes with CH−), ◀ opens On
 * now, ▶ the guide over the picture, and OK the controls. The channel keys
 * and Page Up and Down open On now the same way, controls or not. A channel
 * cast to this TV ([cast]) keeps stepping with ▲ ▼ and the channel keys, as
 * its phone has the list.
 */
internal fun liveKeyAction(code: Int, panel: LivePanel?, controls: Boolean, terminal: Boolean, prompt: Boolean, cast: Boolean = false): LiveAction {
    val key = playerKey(code)
    if (key == PlayerKey.Stop) return LiveAction.Leave
    // The remote's Guide opens the guide from wherever the player is.
    if (code == KeyEvent.KEYCODE_GUIDE) return LiveAction.Guide
    if (terminal || prompt) return if (key in listOf(PlayerKey.Left, PlayerKey.Right, PlayerKey.Up, PlayerKey.Down, PlayerKey.Centre, PlayerKey.Back, PlayerKey.Other)) LiveAction.Pass else LiveAction.Swallow
    if (cast) return castKeyAction(code, key, panel, controls)
    val before = code == KeyEvent.KEYCODE_CHANNEL_DOWN || code == KeyEvent.KEYCODE_PAGE_UP
    val after = code == KeyEvent.KEYCODE_CHANNEL_UP || code == KeyEvent.KEYCODE_PAGE_DOWN
    // Last goes back to the channel watched before this one; Record offers to record what is on,
    // except in the guide, whose programmes offer their own choices for it.
    if (code == KeyEvent.KEYCODE_LAST_CHANNEL) return LiveAction.LastChannel
    if (code == KeyEvent.KEYCODE_MEDIA_RECORD && panel != LivePanel.Guide) return LiveAction.Record
    if (panel == LivePanel.Guide) return when {
        key == PlayerKey.PlayPause -> LiveAction.TogglePause
        key == PlayerKey.Play -> LiveAction.Play
        key == PlayerKey.Pause -> LiveAction.Pause
        key in listOf(PlayerKey.Rewind, PlayerKey.FastForward, PlayerKey.Next) -> LiveAction.Swallow
        else -> LiveAction.Pass
    }
    if (panel != null) return when {
        before || after -> LiveAction.Swallow
        key == PlayerKey.PlayPause -> LiveAction.TogglePause
        key == PlayerKey.Play -> LiveAction.Play
        key == PlayerKey.Pause -> LiveAction.Pause
        key in listOf(PlayerKey.Rewind, PlayerKey.FastForward, PlayerKey.Next) -> LiveAction.Swallow
        else -> LiveAction.Pass
    }
    return when {
        before -> LiveAction.ChannelsBefore
        after -> LiveAction.ChannelsAfter
        key == PlayerKey.PlayPause -> LiveAction.TogglePause
        key == PlayerKey.Play -> LiveAction.Play
        key == PlayerKey.Pause -> LiveAction.Pause
        key == PlayerKey.Info -> LiveAction.Controls
        key == PlayerKey.Menu -> LiveAction.Quality
        key == PlayerKey.Up && !controls -> LiveAction.ChannelsBefore
        key == PlayerKey.Down && !controls -> LiveAction.ChannelsAfter
        key == PlayerKey.Left && !controls -> LiveAction.Channels
        key == PlayerKey.Right && !controls -> LiveAction.Guide
        key == PlayerKey.Centre && !controls -> LiveAction.Controls
        key in listOf(PlayerKey.Rewind, PlayerKey.FastForward, PlayerKey.Next, PlayerKey.Captions, PlayerKey.AudioTrack) -> LiveAction.Swallow
        else -> LiveAction.Pass
    }
}

/** A channel cast to this TV: ▲ ▼ and the channel keys step, as before; the list is on the phone. */
private fun castKeyAction(code: Int, key: PlayerKey, panel: LivePanel?, controls: Boolean): LiveAction = when {
    code == KeyEvent.KEYCODE_CHANNEL_UP -> LiveAction.NextChannel
    code == KeyEvent.KEYCODE_CHANNEL_DOWN -> LiveAction.PreviousChannel
    code == KeyEvent.KEYCODE_LAST_CHANNEL -> LiveAction.LastChannel
    code == KeyEvent.KEYCODE_MEDIA_RECORD -> LiveAction.Record
    key == PlayerKey.PlayPause -> LiveAction.TogglePause
    key == PlayerKey.Play -> LiveAction.Play
    key == PlayerKey.Pause -> LiveAction.Pause
    key in listOf(PlayerKey.Rewind, PlayerKey.FastForward, PlayerKey.Next) -> LiveAction.Swallow
    panel != null -> LiveAction.Pass
    key == PlayerKey.Info -> LiveAction.Controls
    key == PlayerKey.Up && !controls -> LiveAction.NextChannel
    key == PlayerKey.Down && !controls -> LiveAction.PreviousChannel
    key == PlayerKey.Centre && !controls -> LiveAction.Controls
    key == PlayerKey.Left && !controls -> LiveAction.Swallow
    key == PlayerKey.Right && !controls -> LiveAction.Swallow
    key in listOf(PlayerKey.Menu, PlayerKey.Captions, PlayerKey.AudioTrack) -> LiveAction.Swallow
    else -> LiveAction.Pass
}

/**
 * Back closes one layer: a panel or the guide over the picture first, then
 * the controls; during a change it stays on the channel being left, and on a
 * change that failed it goes back to that channel. Otherwise it leaves.
 */
internal fun liveBackAction(panel: LivePanel?, controls: Boolean, terminal: Boolean, prompt: Boolean, changing: Boolean = false, failed: Boolean = false): LiveBackAction = when {
    failed -> if (panel != null) LiveBackAction.ClosePanel else LiveBackAction.Stay
    terminal -> LiveBackAction.Leave
    prompt -> LiveBackAction.KeepWatching
    panel != null -> LiveBackAction.ClosePanel
    changing -> LiveBackAction.Stay
    controls -> LiveBackAction.HideControls
    else -> LiveBackAction.Leave
}
