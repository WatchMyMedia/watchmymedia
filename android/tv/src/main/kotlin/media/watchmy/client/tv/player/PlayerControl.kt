package media.watchmy.client.tv.player

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.IntrinsicMeasurable
import androidx.compose.ui.layout.IntrinsicMeasureScope
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasurePolicy
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.layout.layoutId
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.constrainHeight
import androidx.compose.ui.unit.constrainWidth
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.isSpecified
import androidx.tv.material3.Icon
import androidx.tv.material3.Text
import media.watchmy.client.tv.components.SafeX
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.ui.WmmColors

/** The row of controls at a player's foot: where it starts and stops, inside the safe area with room for the focus shape, and how far up it sits. */
internal val ControlsStart = SafeX + 14.dp
internal val ControlsEnd = SafeX + 16.dp
internal val ControlsFoot = 72.dp

/** Between two controls. */
private val ControlGap = 8.dp

/** What a control behind an open menu or panel fades to, and one that can't be used now. */
internal const val STEPPED_BACK = 0.4f
private const val UNAVAILABLE = 0.45f

/** A control's two sizes: a name and a value, or the shorter one of the questions at the top. */
internal enum class ControlSize(val height: Dp, val icon: Dp) { Full(84.dp, 34.dp), Short(64.dp, 26.dp) }

/**
 * What a control with a value, and one with a name alone, looks like at rest:
 * nothing but its words and picture on the shade over the video. [Primary],
 * for an offer that comes and goes and has to be seen without focus (Skip
 * intro, Play now, a prompt's main answer), keeps its burgundy.
 */
internal enum class ControlStyle { Bare, Primary }

/** How a group of controls stands now: faded back to [dim], with those past [edge] (from the screen's left) gone as far as [covered]. Read while drawing. */
@Stable
internal class ControlsStand(val dim: State<Float>, val covered: State<Float>, private val edgeOf: () -> Dp) {
    val edge: Dp get() = edgeOf()

    companion object {
        /** All there, as every group but a player's row is. */
        val Forward = ControlsStand(mutableFloatStateOf(1f), mutableFloatStateOf(0f)) { Dp.Unspecified }
    }
}

/**
 * How a row stands while [steppedBack] (behind what is open, or while the
 * viewer seeks) and, with a panel at the side, with nothing drawn past the
 * [edge] it starts at: half a control says less than none.
 */
@Composable
internal fun rememberControlsStand(steppedBack: Boolean, edge: Dp = Dp.Unspecified): ControlsStand {
    val dim = rememberFade(if (steppedBack) STEPPED_BACK else 1f)
    val covered = rememberFade(if (edge.isSpecified) 1f else 0f)
    // Kept once the panel closes, so what it hid fades back in rather than jumping.
    val last = remember { mutableStateOf(edge) }
    if (edge.isSpecified) last.value = edge
    return remember(dim, covered) { ControlsStand(dim, covered) { last.value } }
}

/**
 * On a player's controls: while something opened from one of them is over
 * them ([behind]) they are only there to be seen, with no focus and nothing
 * for TalkBack. ([PointerShield] keeps the pointer off them.)
 */
internal fun Modifier.controlsGroup(behind: Boolean): Modifier = this
    .testTag(PLAYER_CONTROLS)
    .then(if (behind) Modifier.clearAndSetSemantics {} else Modifier)
    .focusProperties { onEnter = { if (behind) cancelFocusChange() } }
    .focusGroup()

/** What tests find a player's controls by, together. */
internal const val PLAYER_CONTROLS = "player-controls"

/** What a group's controls share: its one focus shape, and how it stands. */
@Stable
internal class PlayerControlsScope internal constructor(internal val ring: ControlRing, internal val stand: ControlsStand)

/**
 * The player's controls in a line, [spacing] apart, with one focus shape
 * between them, and one marked `atEnd` at the far end. Each takes the room
 * its name and value need, however large the TV's text is. Only where that
 * is more than the screen has do values give way, the longest first
 * ([ControlsLine]); names stay.
 */
@Composable
internal fun PlayerControls(
    modifier: Modifier = Modifier,
    spacing: Dp = ControlGap,
    stand: ControlsStand = ControlsStand.Forward,
    content: @Composable PlayerControlsScope.() -> Unit,
) {
    val ring = rememberControlRing(RingLook.Control)
    val scope = remember(ring, stand) { PlayerControlsScope(ring, stand) }
    Layout({ scope.content() }, modifier.focusGroup().controlRing(ring), remember(spacing) { ControlsLine(spacing) })
}

/**
 * One control of a player: its picture, its [name], and under it what it is
 * set to ([value]), with no box: on a TV nothing is pressed before focus is
 * on it, so at rest it only has to be read. Focus is the group's one shape
 * under it.
 *
 * Where the line has no room for all of [value], one that [valueCuts] (a
 * title, a list) ends in an ellipsis, and any other isn't drawn: "Season 2…"
 * or "Auto · 10…" would say something else. TalkBack reads all of it either
 * way, after the name. [nameWithFocus] is for Pause: the picture alone until
 * it has focus, with the name's room kept so nothing beside it moves.
 * [atEnd] puts the picture after the words and the control at the line's far
 * end. [open] marks the control whose menu or panel is open, in a tint: the
 * ring is only ever focus. [fill] (0 to 1) runs a gold wash across it, for
 * Skip's own countdown.
 */
@Composable
internal fun PlayerControlsScope.PlayerControl(
    name: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    value: String? = null,
    style: ControlStyle = ControlStyle.Bare,
    size: ControlSize = ControlSize.Full,
    nameWithFocus: Boolean = false,
    atEnd: Boolean = false,
    valueCuts: Boolean = atEnd,
    open: Boolean = false,
    enabled: Boolean = true,
    iconTint: Color = WmmColors.Text,
    /** What TalkBack calls it, where the name and value on the screen say it in fewer words. */
    spoken: String? = if (nameWithFocus) name else null,
    anchor: ControlAnchor = remember { ControlAnchor() },
    fill: () -> Float = NoFill,
) {
    RingTarget(
        ring,
        onClick,
        modifier
            .layoutId(remember(atEnd, valueCuts) { InLine(atEnd, valueCuts) })
            .then(if (spoken != null) Modifier.semantics { contentDescription = spoken } else Modifier),
        anchor = anchor,
        enabled = enabled,
    ) { focused ->
        val primary = style == ControlStyle.Primary
        // On the shape, or on its own burgundy, the words need no shadow to be read.
        val bare = !focused && !primary
        val named = if (nameWithFocus) animateFloatAsState(if (focused) 1f else 0f, tween(100, easing = LinearEasing), label = "name") else null
        Row(
            Modifier
                .graphicsLayer {
                    alpha = standing(anchor, open, density) * if (enabled) 1f else UNAVAILABLE
                    compositingStrategy = CompositingStrategy.ModulateAlpha
                }
                .then(if (primary) Modifier.burgundy(fill) else if (open) Modifier.opened() else Modifier)
                .heightIn(min = size.height)
                .widthIn(min = if (nameWithFocus) NameWithFocusWidth else 0.dp)
                .padding(horizontal = 24.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(14.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val picture: @Composable () -> Unit = {
                if (icon != null) {
                    Icon(icon, contentDescription = null, tint = iconTint, modifier = Modifier.then(if (bare) IconShade else Modifier).size(if (nameWithFocus) 36.dp else size.icon))
                }
            }
            if (!atEnd) picture()
            ControlWords(name, value, focused || primary, bare, size, atEnd, valueCuts, if (named != null) Modifier.graphicsLayer { alpha = named.value } else Modifier)
            if (atEnd) picture()
        }
    }
}

private val NoFill = { 0f }

/** Pause's width, and Play's: the same with its name hidden, shown, or swapped for the other. */
private val NameWithFocusWidth = 186.dp

private val Pill = RoundedCornerShape(percent = 50)

/** How much of a control is drawn: faded back with its group unless it is the [open] one, and none of it where a panel would cut it. */
private fun PlayerControlsScope.standing(anchor: ControlAnchor, open: Boolean, density: Float): Float {
    val edge = stand.edge
    val right = anchor.bounds?.right
    val cut = edge.isSpecified && right != null && right > (edge - ControlsStart).value * density
    return (if (open) 1f else stand.dim.value) * if (cut) 1f - stand.covered.value else 1f
}

private fun Modifier.burgundy(fill: () -> Float): Modifier = this
    .clip(Pill)
    .background(WmmColors.Brand)
    .drawBehind {
        val f = fill()
        if (f > 0f) drawRect(WmmColors.Accent.copy(alpha = 0.35f), size = Size(size.width * f.coerceAtMost(1f), size.height))
    }
    .border(2.dp, WmmColors.BrandLine, Pill)

private fun Modifier.opened(): Modifier = this
    .background(WmmColors.Accent.copy(alpha = 0.16f), Pill)
    .border(2.dp, WmmColors.Accent.copy(alpha = 0.6f), Pill)

/** A soft dark behind a resting picture, as the words' shadow is behind them: it reads over a bright scene too. */
private val IconShade = Modifier.drawBehind {
    val r = size.minDimension * 0.85f
    drawCircle(Brush.radialGradient(0f to Color.Black.copy(alpha = 0.45f), 0.5f to Color.Black.copy(alpha = 0.28f), 1f to Color.Transparent, center = center, radius = r), r)
}

/** The words' own shadow over the video; in the screen's pixels, so it is made once for a density. */
@Composable
private fun rememberWordShadow(): Shadow {
    val density = LocalDensity.current
    return remember(density) { with(density) { Shadow(Color.Black.copy(alpha = 0.85f), Offset(0f, 2.dp.toPx()), blurRadius = 12.dp.toPx()) } }
}

/** A control's name and its value, one over the other ([WordsLayout] says what gives when there is little room). */
@Composable
private fun ControlWords(name: String, value: String?, lit: Boolean, shadow: Boolean, size: ControlSize, atEnd: Boolean, valueCuts: Boolean, modifier: Modifier = Modifier) {
    val dark = if (shadow) rememberWordShadow() else null
    Layout(
        content = {
            Text(name, style = (if (size == ControlSize.Full) NameStyle else ShortNameStyle).copy(shadow = dark), color = WmmColors.Text, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (value != null) Text(value, style = ValueStyle.copy(shadow = dark), color = if (lit) WmmColors.Text else WmmColors.TextSoft, maxLines = 1, overflow = TextOverflow.Ellipsis)
        },
        modifier = modifier,
        measurePolicy = remember(atEnd, valueCuts) { WordsLayout(atEnd, valueCuts) },
    )
}

private val NameStyle: TextStyle = playerText(26, FontWeight.SemiBold)
private val ShortNameStyle: TextStyle = playerText(24, FontWeight.SemiBold)
/** Digits all as wide as each other: a value that counts (how far behind live) would push the controls after it to and fro. */
private val ValueStyle: TextStyle = TvType.Caption.copy(fontWeight = FontWeight.Medium, fontFeatureSettings = "tnum")

/**
 * What a control may need less without giving it up. Even those digits are a
 * pixel apart once drawn (a 4 is the narrowest), so a count would still move
 * what is after it as it goes.
 */
private val SteadyWithin = 8.dp

/**
 * A name over a value, both against the right where the control is [atEnd].
 * Its widest is what either needs and its narrowest the name's: given less
 * than the value needs, the value [cuts] short with an ellipsis, or isn't
 * drawn and the name takes the middle.
 */
private class WordsLayout(private val atEnd: Boolean, private val cuts: Boolean) : MeasurePolicy {
    /** The width it last asked for, which it keeps while it needs only a little less. */
    private var kept = 0

    private fun Density.steady(needed: Int): Int = if (needed in kept - SteadyWithin.roundToPx()..kept) kept else needed

    override fun MeasureScope.measure(measurables: List<Measurable>, constraints: Constraints): MeasureResult {
        val name = measurables[0].measure(Constraints(maxWidth = constraints.maxWidth))
        val value = measurables.getOrNull(1)?.let {
            if (cuts || it.maxIntrinsicWidth(Constraints.Infinity) <= constraints.maxWidth) it.measure(Constraints(maxWidth = constraints.maxWidth)) else null
        }
        val width = constraints.constrainWidth(steady(maxOf(name.width, value?.width ?: 0)))
        return layout(width, name.height + (value?.height ?: 0)) {
            name.place(if (atEnd) width - name.width else 0, 0)
            value?.place(if (atEnd) width - value.width else 0, name.height)
        }
    }

    override fun IntrinsicMeasureScope.maxIntrinsicWidth(measurables: List<IntrinsicMeasurable>, height: Int): Int =
        steady(measurables.maxOf { it.maxIntrinsicWidth(height) }).also { kept = it }

    override fun IntrinsicMeasureScope.minIntrinsicWidth(measurables: List<IntrinsicMeasurable>, height: Int): Int = measurables[0].maxIntrinsicWidth(height)
}

/** What a control's line knows of it: it goes to the far end, and its value may be cut short. */
@Immutable
private class InLine(val atEnd: Boolean, val valueCuts: Boolean)

private val Measurable.inLine: InLine? get() = layoutId as? InLine

/**
 * [PlayerControls]' line. While there is room for every control it gives each
 * what it needs. Past that the longest values give way first, each as much
 * as is asked where it cuts and all of it where it doesn't; what that leaves
 * over goes back to them, the shortest first, so that none is lost for room
 * another has made.
 */
@Immutable
private class ControlsLine(private val spacing: Dp) : MeasurePolicy {
    override fun MeasureScope.measure(measurables: List<Measurable>, constraints: Constraints): MeasureResult {
        val gap = spacing.roundToPx()
        val gaps = gap * (measurables.size - 1).coerceAtLeast(0)
        val widths = widths(measurables, if (constraints.hasBoundedWidth) constraints.maxWidth - gaps else Constraints.Infinity)
        var room = if (constraints.hasBoundedWidth) constraints.maxWidth - gaps else Constraints.Infinity
        val placed = measurables.mapIndexed { i, it ->
            it.measure(Constraints(maxWidth = minOf(widths[i], room))).also { p -> if (room != Constraints.Infinity) room = (room - p.width).coerceAtLeast(0) }
        }
        val far = measurables.any { it.inLine?.atEnd == true } && constraints.hasBoundedWidth
        val width = if (far) constraints.maxWidth else constraints.constrainWidth(placed.sumOf { it.width } + gaps)
        val height = constraints.constrainHeight(placed.maxOfOrNull { it.height } ?: 0)
        return layout(width, height) {
            var x = 0
            var end = width
            placed.forEachIndexed { i, p ->
                val y = (height - p.height) / 2
                if (measurables[i].inLine?.atEnd == true) {
                    end -= p.width
                    p.place(end, y)
                    end -= gap
                } else {
                    p.place(x, y)
                    x += p.width + gap
                }
            }
        }
    }

    private fun widths(measurables: List<Measurable>, room: Int): IntArray {
        val wanted = IntArray(measurables.size) { measurables[it].maxIntrinsicWidth(Constraints.Infinity) }
        var over = if (room == Constraints.Infinity) 0 else wanted.sum() - room
        if (over <= 0) return wanted
        val widths = wanted.copyOf()
        val longestFirst = measurables.indices.sortedByDescending { wanted[it] }
        for (i in longestFirst) {
            if (over <= 0) break
            val value = wanted[i] - measurables[i].minIntrinsicWidth(Constraints.Infinity)
            val given = if (measurables[i].inLine?.valueCuts == true) minOf(value, over) else value
            widths[i] -= given
            over -= given
        }
        for (i in longestFirst.asReversed()) {
            val missing = wanted[i] - widths[i]
            val back = if (measurables[i].inLine?.valueCuts == true) minOf(missing, -over) else missing
            if (back <= 0 || back > -over) continue
            widths[i] += back
            over += back
        }
        return widths
    }
}
