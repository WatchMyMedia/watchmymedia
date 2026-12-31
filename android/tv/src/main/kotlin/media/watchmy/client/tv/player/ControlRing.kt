package media.watchmy.client.tv.player

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.VectorConverter
import androidx.compose.animation.core.tween
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.util.lerp
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.launch
import media.watchmy.client.tv.components.FocusGrowth
import media.watchmy.client.tv.components.FocusShadow
import media.watchmy.client.tv.components.FocusableBox
import media.watchmy.client.tv.components.PressLook
import media.watchmy.client.tv.components.PressedRing
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.rememberReducedMotion

/** How long the focus shape takes to reach the next control. */
internal const val GLIDE_MS = 160

/** The focus shape's fade where there is nothing to glide from, and its shadow's once it has arrived. */
private const val APPEAR_MS = 100

/** How much the focus shape and what it is under grow. */
internal enum class RingLook(val scale: Float) {
    Control(FocusGrowth.BUTTON),

    /** A choice in Quality's menu, as wide as the menu. */
    Choice(FocusGrowth.ROW),
}

/** Between the shape and its ring. */
private val RingGap = 4.dp

/** OK held on a player's control: the words and the shape under them sink together. */
private val ControlPress = PressLook(0.99f, inMs = 80)

/** Where one control is in its group, and nowhere once it has gone; nothing is composed again when it moves. */
@Stable
internal class ControlAnchor {
    var bounds by mutableStateOf<Rect?>(null)
        internal set
}

/**
 * The one focus shape of a group of player controls: a lifted ground, the
 * gold ring and a shadow, under whichever control has focus. It is drawn
 * once by the group ([controlRing]) and glides to the next control.
 *
 * Focus never waits for it. It follows from wherever it is, so a key pressed
 * while it glides turns it there and then, and a held arrow leaves it one
 * control behind at most. It appears in place when it has nothing to come
 * from: the group has just come up, or focus was elsewhere. With the
 * device's animations off it is always at once where focus is.
 *
 * What moves is read only while drawing, so a glide neither composes nor
 * lays out anything again. The shadow, the dearest part to draw, is left out
 * until the shape has arrived.
 */
@Stable
internal class ControlRing internal constructor(val look: RingLook, private val still: Boolean) {
    private var group: LayoutCoordinates? = null
    private var at by mutableStateOf<ControlAnchor?>(null)
    internal var pressed by mutableStateOf(false)

    private val place = Animatable(Rect.Zero, Rect.VectorConverter)
    private val strength = Animatable(0f)
    private val lift = Animatable(0f)
    private val press = Animatable(0f)

    /** Where the shape is drawn now, for tests; null while it isn't. */
    internal val shape: Rect? get() = place.value.takeIf { strength.value > 0f }

    internal fun groupPlaced(coordinates: LayoutCoordinates) {
        group = coordinates
    }

    internal fun placed(anchor: ControlAnchor, coordinates: LayoutCoordinates) {
        val g = group?.takeIf { it.isAttached } ?: return
        anchor.bounds = g.localBoundingBoxOf(coordinates, clipBounds = false)
    }

    internal fun take(anchor: ControlAnchor) {
        at = anchor
    }

    internal fun leave(anchor: ControlAnchor) {
        if (at === anchor) {
            at = null
            pressed = false
        }
    }

    /** Follows focus for as long as the group is composed. */
    internal suspend fun follow() = coroutineScope {
        launch { snapshotFlow { pressed }.collectLatest { press.animateTo(if (it) 1f else 0f, ControlPress.spec(it)) } }
        // The control it is under, and whether it has arrived there.
        var under: ControlAnchor? = null
        var arrived = false
        snapshotFlow { at to at?.bounds }.collectLatest { (anchor, bounds) ->
            if (anchor == null || bounds == null) {
                strength.animateTo(0f, tween(APPEAR_MS, easing = LinearEasing))
                under = null
                return@collectLatest
            }
            // A control that grew or moved under it (its value changed) takes it along.
            val inPlace = still || under == null || (under === anchor && arrived)
            under = anchor
            coroutineScope {
                launch { strength.animateTo(1f, tween(APPEAR_MS, easing = LinearEasing)) }
                if (inPlace) {
                    place.snapTo(bounds)
                } else {
                    arrived = false
                    lift.snapTo(0f)
                    place.animateTo(bounds, tween(GLIDE_MS, easing = PlayerEase))
                }
                arrived = true
                lift.animateTo(1f, tween(APPEAR_MS, easing = LinearEasing))
            }
        }
    }

    /** How far the shadow is out: none on the way, and gone with the shape. */
    internal val shadow: Float get() = lift.value * strength.value

    /** The shape now, grown (or sunk, with OK held) about its middle. */
    private fun rect(density: Density): Rect = with(density) {
        val r = place.value
        val scale = lerp(look.scale, ControlPress.scale, press.value)
        val w = r.width * scale / 2
        val h = r.height * scale / 2
        Rect(r.center.x - w, r.center.y - h, r.center.x + w, r.center.y + h)
    }

    /** What casts the shadow. */
    internal fun outline(): Shape = object : Shape {
        override fun createOutline(size: Size, layoutDirection: LayoutDirection, density: Density): Outline {
            val r = rect(density)
            return Outline.Rounded(RoundRect(r, CornerRadius(r.height / 2)))
        }
    }

    internal fun DrawScope.drawShape() {
        val alpha = strength.value
        if (alpha == 0f) return
        val r = rect(this)
        drawRoundRect(TvPalette.Lift, r.topLeft, r.size, CornerRadius(r.height / 2), alpha = alpha)
        val width = lerp(4.dp.toPx(), PressedRing.toPx(), press.value)
        val o = RingGap.toPx() + width / 2
        drawRoundRect(
            WmmColors.Accent,
            r.topLeft - Offset(o, o),
            Size(r.width + 2 * o, r.height + 2 * o),
            CornerRadius(r.height / 2 + o),
            style = Stroke(width),
            alpha = alpha,
        )
    }
}

@Composable
internal fun rememberControlRing(look: RingLook): ControlRing {
    val still = rememberReducedMotion()
    val ring = remember(look, still) { ControlRing(look, still) }
    LaunchedEffect(ring) { ring.follow() }
    return ring
}

/** Draws [ring] under everything in this group. On the group itself, whose controls are [RingTarget]s. */
internal fun Modifier.controlRing(ring: ControlRing): Modifier = this
    .onPlaced(ring::groupPlaced)
    .graphicsLayer {
        val shadow = ring.shadow
        if (shadow > 0f) {
            shadowElevation = FocusShadow.toPx() * shadow
            shape = ring.outline()
        }
    }
    .drawBehind { with(ring) { drawShape() } }

/**
 * A [FocusableBox] in a group with one [ring]: the same focus, keys, pointer
 * and growth as everywhere on the TV, with the ring under it drawn by the
 * group instead of by itself. [anchor] says where it is.
 */
@Composable
internal fun RingTarget(
    ring: ControlRing,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    anchor: ControlAnchor = remember { ControlAnchor() },
    enabled: Boolean = true,
    role: Role? = Role.Button,
    contentAlignment: Alignment = Alignment.TopStart,
    content: @Composable BoxScope.(focused: Boolean) -> Unit,
) {
    // A row that comes back may have moved while it was away: what opens with it must not go by the old place.
    DisposableEffect(anchor) { onDispose { anchor.bounds = null } }
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    FocusableBox(
        onClick = onClick,
        modifier = modifier.onPlaced { ring.placed(anchor, it) },
        focusedScale = ring.look.scale,
        enabled = enabled,
        role = role,
        contentAlignment = contentAlignment,
        ring = false,
        interactionSource = interaction,
        press = ControlPress,
    ) { focused ->
        DisposableEffect(ring, anchor, focused) {
            if (focused) ring.take(anchor)
            onDispose { ring.leave(anchor) }
        }
        LaunchedEffect(ring, focused, pressed) { if (focused) ring.pressed = pressed }
        content(focused)
    }
}
