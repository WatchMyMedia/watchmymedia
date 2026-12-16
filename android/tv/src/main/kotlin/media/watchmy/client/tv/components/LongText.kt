package media.watchmy.client.tv.components

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.hoverable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsHoveredAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import media.watchmy.client.model.READ_MORE
import media.watchmy.client.model.ReadMove
import media.watchmy.client.model.readMove
import media.watchmy.client.ui.components.fadingEdges

/** How far a panel's words fade at an edge with more beyond it: wider than a phone's, for the distance a TV is read from. */
val TvFadeEdge = 48.dp

/**
 * A panel's words that may run past its room ([TvReadBody]) and the
 * buttons under them ([readingButtons]): where the words are scrolled,
 * whether they have focus, and the way back down to the buttons.
 */
@Stable
class TvReading internal constructor(internal val scroll: ScrollState) {
    /** The buttons' group: Down at the end of the words comes back to the one focus left. */
    internal val buttons = FocusRequester()

    /** The words, for a panel with nothing else to focus. */
    internal val words = FocusRequester()

    /** The words have focus. */
    var focused by mutableStateOf(false)
        internal set

    /** The words run past their room, so they are a stop for focus and the hint shows. */
    val overflows: Boolean get() = scroll.maxValue > 0

    /** Where the words are going: a press during a move goes on from there, not from where the move has got to. */
    private var aim = 0

    /** Up and Down while the words have focus; [visible] is how much of them shows. */
    internal fun onKey(e: KeyEvent, visible: Int, scope: CoroutineScope): Boolean {
        if (e.type != KeyEventType.KeyDown) return false
        val down = when (e.key) {
            Key.DirectionDown -> true
            Key.DirectionUp -> false
            else -> return false
        }
        val from = if (scroll.isScrollInProgress) aim else scroll.value
        return when (val move = readMove(down, from, scroll.maxValue, visible)) {
            is ReadMove.To -> {
                aim = move.offset
                scope.launch { scroll.animateScrollTo(move.offset) }
                true
            }
            // Down at the end goes back to the buttons; where there are none it stays.
            ReadMove.LeaveDown -> {
                buttons.tryFocus()
                true
            }
            // Up at the top goes on to whatever is above, if anything, as any Up does.
            ReadMove.LeaveUp -> false
        }
    }

    /** The hint for [key] while the words run past their room and focus is elsewhere; null otherwise. */
    internal fun hint(key: RemoteKey = RemoteKey.Up): KeyHint? = if (overflows && !focused) KeyHint(key, READ_MORE) else null
}

@Composable
fun rememberTvReading(): TvReading {
    val scroll = rememberScrollState()
    return remember(scroll) { TvReading(scroll) }
}

/**
 * The row or column of buttons under a [TvReadBody]: Down at the end of
 * the words comes back to the button focus went up from, or the first
 * before any had it.
 */
fun Modifier.readingButtons(reading: TvReading): Modifier =
    // The restorer's properties need a focus target of their own after them: without one they were read as each button's.
    focusRequester(reading.buttons).focusRestorer().focusGroup()

/**
 * A panel's words, whatever their length: an answer, a recap, a file's
 * details, a programme's description. They take the room the panel has
 * left above its buttons ([fill] keeps the buttons at the panel's foot),
 * scroll when they run past it, and fade at an edge with more beyond it.
 *
 * Focus still opens on the panel's buttons. Words that fit take no focus;
 * words that run past their room are a stop above the buttons, and
 * "Read more" with the Up key says so while focus is elsewhere ([hint]
 * null leaves the hint to the panel's own hint bar, through
 * [TvReading.hint]). With focus the words take the gold ring as a block,
 * and Up and Down move them by most of what shows, so a few lines stay in
 * view; Down at the end goes back to the buttons ([readingButtons]) and Up
 * at the top to whatever is above. [takeFocus] gives them focus as soon as
 * they run past their room, for a panel with nothing else to focus.
 *
 * Focus is judged by the room the words show in, not their full length:
 * the focus target comes before the scroll. After it, the words' bottom
 * was far under the buttons and Up from them never reached the words.
 */
@Composable
internal fun ColumnScope.TvReadBody(
    reading: TvReading,
    modifier: Modifier = Modifier,
    fill: Boolean = false,
    spacing: Dp = 18.dp,
    hint: RemoteKey? = RemoteKey.Up,
    takeFocus: Boolean = false,
    content: @Composable ColumnScope.() -> Unit,
) {
    val scope = rememberCoroutineScope()
    val interaction = remember { MutableInteractionSource() }
    val hovered by interaction.collectIsHoveredAsState()
    val pointer = LocalPointerUse.current
    // One ring on the screen, as FocusableBox draws it: the pointer's while it is in use, focus's otherwise, in the window that has focus.
    val ringed = (if (pointer?.active == true) hovered else reading.focused) && LocalWindowInfo.current.isWindowFocused
    var visible by remember { mutableIntStateOf(0) }
    Column(modifier.weight(1f, fill), verticalArrangement = Arrangement.spacedBy(16.dp)) {
        Column(
            Modifier
                .weight(1f, fill)
                .onSizeChanged { visible = it.height }
                .focusRequester(reading.words)
                .onFocusChanged { reading.focused = it.isFocused }
                .focusProperties { canFocus = reading.overflows }
                .onPreviewKeyEvent { reading.onKey(it, visible, scope) }
                .focusable(interactionSource = interaction)
                .hoverable(interaction)
                // A pointer's click on the words gives them focus, so the remote's keys go on from there.
                .pointerInput(reading) { detectTapGestures { reading.words.tryFocus() } }
                .focusRing(ringed, cornerRadius = 12.dp, offset = 8.dp)
                .fadingEdges(reading.scroll, TvFadeEdge)
                .verticalScroll(reading.scroll),
            verticalArrangement = Arrangement.spacedBy(spacing),
            content = content,
        )
        if (hint != null && reading.overflows) {
            // Kept in place while the words have focus, so nothing under them moves.
            HintBar(
                listOf(KeyHint(hint, READ_MORE)),
                Modifier.alpha(if (reading.focused) 0f else 1f).then(if (reading.focused) Modifier.clearAndSetSemantics { } else Modifier),
            )
        }
    }
    if (takeFocus) {
        LaunchedEffect(reading.overflows) {
            if (reading.overflows) {
                withFrameNanos { }
                reading.words.tryFocus()
            }
        }
    }
}
