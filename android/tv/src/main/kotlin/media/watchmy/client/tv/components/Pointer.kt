package media.watchmy.client.tv.components

import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.GraphicsLayerScope
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import kotlin.math.abs

/**
 * Whether the person is steering with a pointer (a Google TV pointer
 * remote, a mouse, a touchpad) rather than the D-pad. While [active], the
 * TV draws its one focus treatment on what the pointer hovers and not on
 * what has focus, so there is only ever one ring on the screen: the
 * pointer's while it is in use, focus's again from the next key.
 */
@Stable
class PointerUse {
    /** The pointer moved, pressed or scrolled since the last key. */
    var active by mutableStateOf(false)
        internal set
}

/**
 * The TV app's [PointerUse]; null outside it (a screen in a test on its
 * own), where focus is drawn as it always was and hover isn't.
 */
@Suppress("ComposeCompositionLocalUsage")
val LocalPointerUse = staticCompositionLocalOf<PointerUse?> { null }

/**
 * Follows which the person is using, for [use]: the pointer coming onto
 * the window, moving, pressing or scrolling makes it [PointerUse.active]; a
 * key, or the pointer leaving the window, ends it. Set on each window's root: the app's and
 * every panel's, since a panel is a window of its own.
 *
 * A move counts only when the pointer itself moved: Compose sends the last
 * hover again when what is under a still pointer moves (a row sliding after
 * a key), and that must not take the ring back from focus.
 */
fun Modifier.followPointerUse(use: PointerUse?): Modifier = if (use == null) {
    this
} else {
    onPreviewKeyEvent {
        use.active = false
        false
    }.pointerInput(use) {
        // Where the pointer was last seen: a hovering pointer's change has no position before this one.
        var at: Offset? = null
        awaitPointerEventScope {
            while (true) {
                val event = awaitPointerEvent(PointerEventPass.Initial)
                val position = event.changes.firstOrNull()?.position
                when (event.type) {
                    PointerEventType.Enter, PointerEventType.Press, PointerEventType.Scroll -> use.active = true
                    PointerEventType.Move -> if (position != at) use.active = true
                    PointerEventType.Exit -> use.active = false
                }
                at = position
            }
        }
    }
}

/**
 * Takes the pointer for what it covers in its parent: nothing under it is
 * hovered or clicked. For what is composed but not to be seen, such as
 * Home's rows that have slid away under the words, which would otherwise
 * take a click meant for what is drawn there.
 */
@Composable
fun PointerShield(modifier: Modifier = Modifier) {
    Box(
        modifier.pointerInput(Unit) {
            awaitPointerEventScope {
                while (true) awaitPointerEvent()
            }
        },
    )
}

/**
 * Clips this layer to nothing, so no pointer reaches anything inside it: a
 * layer's clip bounds what it hit-tests as well as what it draws. For a
 * layer faded out entirely that lies over things the pointer must reach;
 * focus and the D-pad are untouched.
 */
fun GraphicsLayerScope.unreachable() {
    clip = true
    shape = NoArea
}

private object NoArea : Shape {
    override fun createOutline(size: Size, layoutDirection: LayoutDirection, density: Density): Outline = Outline.Rectangle(Rect.Zero)
}

/**
 * Moves between pages as ▲ and ▼ do, for a screen that moves a page at a
 * time rather than scrolling (Home's rows): [onPage] gets 1 for the next
 * page and -1 for the one before, once for each notch of a wheel and each
 * [stroke] a touchpad or a drag moves up or down. Sideways scrolling is
 * left to the rows. [onPage] should be the same lambda from one
 * composition to the next: a new one starts the gestures again.
 */
fun Modifier.pageByPointer(onPage: (Int) -> Unit, stroke: Dp = PageStroke): Modifier =
    pointerInput(onPage) {
        // A touchpad scrolls in fractions of a notch: they add up to a page.
        var wheel = 0f
        awaitPointerEventScope {
            while (true) {
                val event = awaitPointerEvent()
                if (event.type != PointerEventType.Scroll) continue
                val change = event.changes.firstOrNull() ?: continue
                val down = change.scrollDelta.y
                if (change.isConsumed || down == 0f) continue
                if ((down > 0f) != (wheel > 0f)) wheel = 0f
                wheel += down
                while (abs(wheel) >= 1f) {
                    val step = if (wheel > 0f) 1 else -1
                    wheel -= step
                    onPage(step)
                }
                change.consume()
            }
        }
    }.pointerInput(onPage, stroke) {
        val length = stroke.toPx()
        var dragged = 0f
        detectVerticalDragGestures(onDragStart = { dragged = 0f }) { change, amount ->
            change.consume()
            dragged += amount
            if (abs(dragged) >= length) {
                // Dragged up brings the next page, as a finger moves a list.
                onPage(if (dragged < 0f) 1 else -1)
                dragged = 0f
            }
        }
    }

/** How far a touchpad or a drag moves for one page. */
val PageStroke = 160.dp
