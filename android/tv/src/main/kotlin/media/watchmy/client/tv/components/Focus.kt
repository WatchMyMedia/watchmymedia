package media.watchmy.client.tv.components

import androidx.compose.animation.core.TweenSpec
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.BringIntoViewSpec
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.interaction.collectIsHoveredAsState
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.relocation.BringIntoViewModifierNode
import androidx.compose.ui.relocation.bringIntoView
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.zIndex
import media.watchmy.client.ui.WmmColors

/**
 * The focus ring: a gold outline [width] wide, drawn [offset] outside the
 * bounds (CSS outline-offset; negative draws inside).
 */
fun Modifier.focusRing(focused: Boolean, cornerRadius: Dp, offset: Dp = 4.dp, width: Dp = 4.dp, color: Color = WmmColors.Accent): Modifier =
    drawWithContent {
        drawContent()
        if (focused) {
            val o = offset.toPx() + width.toPx() / 2
            drawRoundRect(
                color = color,
                topLeft = Offset(-o, -o),
                size = Size(size.width + 2 * o, size.height + 2 * o),
                cornerRadius = CornerRadius((cornerRadius.toPx() + o).coerceAtLeast(0f)),
                style = Stroke(width.toPx()),
            )
        }
    }

/** How much a focused thing grows: cards and people the most, list rows the least (larger things grow less). */
object FocusGrowth {
    const val CARD = 1.08f
    const val BUTTON = 1.05f
    const val ROW = 1.02f
    const val NONE = 1f
}

/** Pressing OK sinks a focused thing a little and thickens its ring, held until the key comes up. */
internal const val PRESSED_SCALE = 0.98f
internal val PressedRing = 6.dp

/** The shadow under a focused thing, so it stands off the screen behind it. */
internal val FocusShadow = 24.dp

/**
 * How OK held on a focused thing sinks it: to [scale] in [inMs], and back in
 * [outMs] once the key comes up.
 */
@Immutable
class PressLook(val scale: Float, val inMs: Int, val outMs: Int = 140) {
    fun <T> spec(pressed: Boolean): TweenSpec<T> = tween(if (pressed) inMs else outMs)

    companion object {
        val Default = PressLook(PRESSED_SCALE, inMs = 60)
    }
}

/**
 * A D-pad target with the TV's one focus treatment: a 4 dp gold ring 4 dp
 * outside, growth by [focusedScale] and a shadow. OK (centre or Enter)
 * clicks, holding it long-clicks, and while the key is down the target
 * sinks to [PRESSED_SCALE] with a thicker ring, so every press shows.
 * The Menu key (☰, on every Fire TV remote) does at once what holding OK
 * does, a menu or a title's page, unless the hold plays or changes something
 * ([AtOnce]).
 * [content] gets the focused state, to lift its fill ([TvPalette.Lift]).
 * [growFrom] keeps something at the safe area's edge growing away from it.
 * Under an open panel (a window of its own) nothing is drawn focused.
 *
 * A pointer (Google TV's pointer remotes, a mouse) gets the same
 * treatment and no look of its own: while it is in use ([LocalPointerUse])
 * the ring is on what it hovers, and its click is OK's. Hovering doesn't
 * move focus, so a pointer passing over a row neither scrolls it nor
 * changes the page; a click moves focus to what it clicked, where it can,
 * so Back and the next D-pad key go on from there. With no pointer in use
 * everything is drawn and works as it always has.
 *
 * Not [enabled], it stays focusable and its clicks do nothing, and TalkBack
 * says it is disabled. A disabled clickable can't take focus, so a button
 * that disabled itself while it worked (Sign in, Connect, Mark season
 * watched) dropped focus to wherever the system put it next.
 *
 * The focus target sits outside the scale, so the bounds a scrolling
 * parent brings into view stay put while the scale animates. Inside it,
 * Home's pinned rows chased the growing card on every move along a row and
 * the screen bounced.
 */
@Composable
fun FocusableBox(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    onLongClick: (() -> Unit)? = null,
    cornerRadius: Dp = 14.dp,
    focusedScale: Float = FocusGrowth.BUTTON,
    ringOffset: Dp = 4.dp,
    ringColor: Color = WmmColors.Accent,
    enabled: Boolean = true,
    contentAlignment: Alignment = Alignment.TopStart,
    /** What TalkBack calls it: a button for the TV's controls; null leaves it to the modifier (a switch row, a chip). */
    role: Role? = null,
    /** Where it grows from: [TransformOrigin.Center], or the left edge for the rail and a row at the safe edge. */
    growFrom: TransformOrigin = TransformOrigin.Center,
    /** False for things that draw their own focus inside (a card's picture grows, not the card). */
    ring: Boolean = true,
    /** Its presses, for something outside it that follows them. */
    interactionSource: MutableInteractionSource? = null,
    press: PressLook = PressLook.Default,
    content: @Composable BoxScope.(focused: Boolean) -> Unit,
) {
    val interaction = interactionSource ?: remember { MutableInteractionSource() }
    val hasFocus by interaction.collectIsFocusedAsState()
    // A panel opens in a window of its own; what had focus under it keeps it there, but only one thing on the screen
    // may look focused, so focus is drawn only in the window that has it.
    val windowFocused = LocalWindowInfo.current.isWindowFocused
    val hovered by interaction.collectIsHoveredAsState()
    // One ring on the screen: the pointer's while it is in use, focus's otherwise.
    val pointer = LocalPointerUse.current
    val shown = if (pointer?.active == true) hovered else hasFocus
    val focused = shown && windowFocused
    val own = remember { FocusRequester() }
    val pressed by interaction.collectIsPressedAsState()
    val target = when {
        !focused -> 1f
        pressed -> press.scale
        else -> focusedScale
    }
    val scale by animateFloatAsState(target, press.spec(pressed), label = "focusScale")
    val shape = remember(cornerRadius) { RoundedCornerShape(cornerRadius) }
    Box(
        modifier
            .zIndex(if (shown) 1f else 0f)
            .focusRequester(own)
            .then(if (onLongClick != null && onLongClick !is AtOnce) Modifier.onMenuKey(enabled, onLongClick) else Modifier)
            .combinedClickable(
                interactionSource = interaction,
                indication = null,
                role = role,
                onLongClick = onLongClick?.let { long ->
                    {
                        if (pointer?.active == true) own.tryFocus()
                        if (enabled) long()
                    }
                },
                onClick = {
                    // A key cleared [PointerUse.active] before its click, so this was the pointer's.
                    if (pointer?.active == true) own.tryFocus()
                    if (enabled) onClick()
                },
            )
            .then(if (enabled) Modifier else Modifier.semantics { disabled() })
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
                transformOrigin = growFrom
                if (ring && focused) {
                    this.shape = shape
                    shadowElevation = FocusShadow.toPx()
                }
            }
            .then(if (ring) Modifier.focusRing(focused, cornerRadius, ringOffset, if (pressed) PressedRing else 4.dp, ringColor) else Modifier),
        contentAlignment = contentAlignment,
    ) { content(focused) }
}

/**
 * What holding OK does where it plays or changes something: play an episode,
 * mark a movie watched, empty a field. The remote's Menu key does nothing
 * there, since whoever presses it wants to see choices, not have one made for
 * them. A hold that only opens a title's page is not one of these.
 */
internal class AtOnce(private val act: () -> Unit) : () -> Unit {
    override fun invoke() = act()
}

/**
 * The remote's Menu key does [onMenu], once for each press. The players take
 * the key before it gets here, for Audio and Quality.
 */
private fun Modifier.onMenuKey(enabled: Boolean, onMenu: () -> Unit): Modifier = onKeyEvent { e ->
    val pressed = enabled && e.key == Key.Menu && e.type == KeyEventType.KeyDown && e.nativeKeyEvent.repeatCount == 0
    if (pressed) onMenu()
    pressed
}

/**
 * Which item of a screen had focus, by key, kept across navigation (it is
 * saved with the screen), so coming back puts focus where it was.
 */
@Stable
class FocusMemory internal constructor(private val saved: MutableState<String?>) {
    private val requesters = HashMap<String, FocusRequester>()

    /** The key of the item focused last, or null before anything was. */
    val key: String? get() = saved.value

    fun requester(key: String): FocusRequester = requesters.getOrPut(key) { FocusRequester() }

    internal fun focused(key: String) {
        saved.value = key
    }

    /** Focuses the remembered item, else [fallback]. False when neither is on screen. */
    fun restore(fallback: String?): Boolean {
        saved.value?.let { k -> if (requesters[k]?.tryFocus() == true) return true }
        return fallback?.let { requesters[it]?.tryFocus() } == true
    }

    /** Focuses the item registered as [key]; false when it isn't on screen (never registered, or gone with its page). */
    fun focus(key: String): Boolean = requesters[key]?.tryFocus() == true
}

/**
 * Requests focus, false where nothing on screen has this requester: a
 * requester whose element left the composition (a row of a pane that was
 * swapped, a device that was signed out) throws on requestFocus.
 */
fun FocusRequester.tryFocus(): Boolean = runCatching { requestFocus() }.getOrDefault(false)

@Composable
fun rememberFocusMemory(): FocusMemory {
    val saved = rememberSaveable { mutableStateOf<String?>(null) }
    return remember { FocusMemory(saved) }
}

/** Registers this item with [memory] under [key]. */
fun Modifier.focusMemory(memory: FocusMemory, key: String): Modifier =
    focusRequester(memory.requester(key)).onFocusChanged { if (it.isFocused) memory.focused(key) }

/**
 * Focus scrolling for TV rows and pages: no scroll while the focused item is
 * inside [leading]..container-[trailing]; otherwise the least scroll that
 * puts it back inside, so the rows around it stay in view.
 */
@OptIn(ExperimentalFoundationApi::class)
class KeepInViewSpec(private val leading: Float, private val trailing: Float) : BringIntoViewSpec {
    override fun calculateScrollDistance(offset: Float, size: Float, containerSize: Float): Float =
        keepInView(offset, size, leading, containerSize - trailing)
}

/**
 * Focus scrolling for a row of cards: as [KeepInViewSpec], with the leading
 * edge one card and [gap] further in, so the card before the focused one
 * stays in view. At the row's start there is nothing left to scroll back to,
 * so focus itself moves into the first place: the first card is the one
 * with nothing before it. A row's cards are one
 * width, so the focused card's own size stands for its neighbour's. Where
 * two cards don't fit, the focused one is kept whole as before.
 */
@OptIn(ExperimentalFoundationApi::class)
class KeylineSpec(private val leading: Float, private val gap: Float, private val trailing: Float) : BringIntoViewSpec {
    override fun calculateScrollDistance(offset: Float, size: Float, containerSize: Float): Float {
        val end = containerSize - trailing
        val keyline = leading + size + gap
        return keepInView(offset, size, if (keyline + size <= end) keyline else leading, end)
    }
}

/** The least scroll that puts an item [size] long at [offset] between [start] and [end]; its start wins when it is longer than that. */
private fun keepInView(offset: Float, size: Float, start: Float, end: Float): Float = when {
    offset >= start && offset + size <= end -> 0f
    size > end - start -> offset - start
    offset < start -> offset - start
    else -> offset + size - end
}

/**
 * Focus scrolling that pins the focused item's top [pivot] from the top of
 * the container (the scroll stops early at either end): Home's focused row
 * sits at the top with its heading in view, as in the scrolled mockup. It
 * has no "already visible" case, because the spec runs every animation frame
 * and would stop the scroll halfway.
 */
@OptIn(ExperimentalFoundationApi::class)
class PivotSpec(private val pivot: Float) : BringIntoViewSpec {
    override fun calculateScrollDistance(offset: Float, size: Float, containerSize: Float): Float = offset - pivot
}

/**
 * Focus inside this element asks the scrolling parent to show the whole
 * element rather than just the focused child: the hero's buttons keep the
 * page at the top instead of pivoting like a row's cards.
 */
fun Modifier.bringWholeIntoView(): Modifier = this then WholeIntoViewElement

private object WholeIntoViewElement : ModifierNodeElement<WholeIntoViewNode>() {
    override fun create() = WholeIntoViewNode()

    override fun update(node: WholeIntoViewNode) = Unit

    override fun hashCode() = "bringWholeIntoView".hashCode()

    override fun equals(other: Any?) = other === this

    override fun InspectorInfo.inspectableProperties() {
        name = "bringWholeIntoView"
    }
}

private class WholeIntoViewNode : Modifier.Node(), BringIntoViewModifierNode {
    override suspend fun bringIntoView(childCoordinates: LayoutCoordinates, boundsProvider: () -> Rect?) {
        bringIntoView(bounds = null)
    }
}

/**
 * Bring-into-view requests from inside this element stop here. A focus
 * change asks every scrolling parent to show the focused item, and a pager
 * answers even when told not to scroll: mid-move it settles on a page of
 * its own choosing and takes the scroll from whoever was moving it. Put
 * this on each page of a pager that only the D-pad pages (Home's screens),
 * so a card focused inside a page never moves the pager.
 */
fun Modifier.stopBringIntoView(): Modifier = this then StopBringIntoViewElement

private object StopBringIntoViewElement : ModifierNodeElement<StopBringIntoViewNode>() {
    override fun create() = StopBringIntoViewNode()

    override fun update(node: StopBringIntoViewNode) = Unit

    override fun hashCode() = "stopBringIntoView".hashCode()

    override fun equals(other: Any?) = other === this

    override fun InspectorInfo.inspectableProperties() {
        name = "stopBringIntoView"
    }
}

private class StopBringIntoViewNode : Modifier.Node(), BringIntoViewModifierNode {
    override suspend fun bringIntoView(childCoordinates: LayoutCoordinates, boundsProvider: () -> Rect?) = Unit
}
