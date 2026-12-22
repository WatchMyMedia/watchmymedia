package media.watchmy.client.mobile.components

import android.view.Window
import android.view.WindowManager
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.platform.LocalWindowInfo

/**
 * While shown, the [window] leaves the keyboard to content that pads for it:
 * the player's question and its field, and the address and the sign-in,
 * which scroll. The activity pans for the keyboard otherwise, on top of that
 * padding: on a phone emulator that hid half the player's field, and pushed
 * the answer off the top of the screen with it, and held sideways it left
 * half the address field over an empty strip.
 *
 * The activity names no mode, so the system works one out, panning, each
 * time the window comes to the front, whatever was set before: so this sets
 * it again then, and puts panning back on leaving.
 */
@Composable
internal fun KeyboardPaddedByContent(window: Window) {
    val inFront = LocalWindowInfo.current.isWindowFocused
    LaunchedEffect(window, inFront) { window.adjustForKeyboard(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE) }
    DisposableEffect(window) { onDispose { window.adjustForKeyboard(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_PAN) } }
}

private fun Window.adjustForKeyboard(mode: Int) =
    setSoftInputMode((attributes.softInputMode and WindowManager.LayoutParams.SOFT_INPUT_MASK_ADJUST.inv()) or mode)
