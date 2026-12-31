package media.watchmy.client.tv.player

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.layer.drawLayer
import androidx.compose.ui.graphics.rememberGraphicsLayer
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasurePolicy
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import media.watchmy.client.ui.components.rememberReducedMotion

/** The ease of everything that moves over the video: quick at first, then settling. */
internal val PlayerEase = CubicBezierEasing(0.2f, 0.8f, 0.2f, 1f)

/** How long what dims or steps back takes. */
internal const val DIM_MS = 150

/**
 * How something over the video comes and goes: it fades in from [x] and [y]
 * off its place in [inMs], and back there in [outMs]. The distance says where
 * it belongs (a panel to the right edge, Quality's menu to its control) and
 * is always short: a slide across a big screen is tiring to watch.
 */
@Immutable
internal class Slide(
    val inMs: Int,
    val outMs: Int,
    val x: Dp = 0.dp,
    val y: Dp = 0.dp,
    /** It stays as it is until it goes, for what something else slides over. */
    val fades: Boolean = true,
) {
    companion object {
        /** What is playing and the clock, from the top. */
        val Title = Slide(200, 200, y = (-24).dp)

        /** The scrubber and the buttons, from the foot. */
        val Controls = Slide(200, 200, y = 24.dp)

        /** Quality's menu, out of its control. */
        val Menu = Slide(180, 150, y = 24.dp)

        /** A panel from the right edge, and On now from the left. */
        val Panel = Slide(220, 180, x = 64.dp)
        val PanelLeft = Slide(220, 180, x = (-64).dp)

        /** A list inside a panel, in place of its rows. */
        val Inside = Slide(180, 150, x = 40.dp)

        /** The rows such a list slides over, which are back at once when it goes. */
        val Covered = Slide(0, 180, fades = false)

        /** The questions, out of their icon's row. */
        val Questions = Slide(200, 150, y = (-24).dp)

        val Skip = Slide(200, 150, x = 40.dp)
        val UpNext = Slide(250, 180, x = 64.dp)

        /** A prompt's words rise as they come ([rising]) and only fade as they go. */
        val Prompt = Slide(200, 150)

        /** The picture a seek would land on: it follows the thumb, so it only fades. */
        val SeekPicture = Slide(150, 150)

        /** A note, and the shade under Up next. */
        val Fade = Slide(200, 150)
    }
}

/**
 * Where something that comes and goes is on its way: [progress] from 0 (away)
 * to 1 (in its place), one number however often it turns round, so a press
 * halfway goes on from where things are. It is read only while drawing.
 */
@Stable
internal class Reveal internal constructor(shown: Boolean, val slide: Slide, private val still: Boolean) {
    private val way = Animatable(if (shown) 1f else 0f)

    /** It is up, or coming up. */
    var shown by mutableStateOf(shown)
        internal set

    /** It was drawn and hasn't gone yet. */
    private var lingering by mutableStateOf(shown)

    /** There is something of it to draw: itself, or the last picture of it on its way out. */
    val drawn: Boolean get() = shown || lingering

    val progress: Float get() = way.value

    /** How much of a slide's distance is left; none with the device's animations off. */
    internal val away: Float get() = if (still) 0f else 1f - way.value

    internal suspend fun follow(shown: Boolean) {
        if (shown) lingering = true
        way.animateTo(if (shown) 1f else 0f, tween(if (shown) slide.inMs else slide.outMs, easing = PlayerEase))
        if (!shown) lingering = false
    }
}

/**
 * A [Reveal] that follows [shown]. What is up when the screen opens is there
 * at once, with no entrance; everything after that moves by [slide].
 */
@Composable
internal fun rememberReveal(shown: Boolean, slide: Slide): Reveal {
    val still = rememberReducedMotion()
    val reveal = remember { Reveal(shown, slide, still) }
    reveal.shown = shown
    LaunchedEffect(reveal, shown) { reveal.follow(shown) }
    return reveal
}

/**
 * [content] while [reveal] is up, coming in and going out by its slide.
 *
 * On its way out it is only a picture: [content] leaves the composition at
 * once, so it can hold no focus, take no key and no pointer and isn't read
 * aloud, and what is seen going is the last drawing of it. Focus moves first
 * and never rests on something fading.
 *
 * The slide moves a layer, so nothing is laid out or composed again for a
 * frame of it, and the fade is drawn into the screen rather than into a
 * picture of its own, which a slow TV would have to fill twice.
 */
@Composable
internal fun Revealed(reveal: Reveal, modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    if (!reveal.drawn) return
    val picture = rememberGraphicsLayer()
    val size = remember { LastSize() }
    Layout(
        content = { if (reveal.shown) content() },
        modifier = modifier
            .graphicsLayer {
                alpha = if (reveal.slide.fades) reveal.progress else 1f
                compositingStrategy = CompositingStrategy.ModulateAlpha
                val away = reveal.away
                translationX = reveal.slide.x.toPx() * away
                translationY = reveal.slide.y.toPx() * away
            }
            .drawWithContent {
                if (reveal.shown) picture.record { this@drawWithContent.drawContent() }
                drawLayer(picture)
            },
        measurePolicy = size,
    )
}

/** [content] of [value] while there is one, coming in and going out by [slide] ([Revealed]). */
@Composable
internal fun <T : Any> Sliding(value: T?, slide: Slide, modifier: Modifier = Modifier, content: @Composable (T) -> Unit) {
    Revealed(rememberReveal(value != null, slide), modifier) { if (value != null) content(value) }
}

/** Keeps the room its content took once the content has left, so its picture stays where it was. */
private class LastSize : MeasurePolicy {
    private var width = 0
    private var height = 0

    override fun MeasureScope.measure(measurables: List<Measurable>, constraints: Constraints): MeasureResult {
        val placed = measurables.map { it.measure(constraints) }
        if (placed.isNotEmpty()) {
            width = placed.maxOf { it.width }
            height = placed.maxOf { it.height }
        }
        return layout(width, height) { placed.forEach { it.place(0, 0) } }
    }
}

/** Rises [by] into its place with [reveal], for the words of something that fades in around them. */
internal fun Modifier.rising(reveal: Reveal, by: Dp = 24.dp): Modifier = graphicsLayer { translationY = by.toPx() * reveal.away }

/** A wash of [brush] that fades where it is with [reveal]; a shade never slides. */
@Composable
internal fun Shade(reveal: Reveal, brush: Brush, modifier: Modifier = Modifier) {
    if (reveal.drawn) Box(modifier.drawBehind { drawRect(brush, alpha = reveal.progress) })
}

/** The dark over the whole picture, [level] of it, under what is drawn over the video: behind a panel, and under a prompt. */
@Composable
internal fun ScreenDim(level: Float, modifier: Modifier = Modifier) {
    val now = rememberFade(level)
    val there by remember { derivedStateOf { now.value > 0f } }
    if (level > 0f || there) Box(modifier.fillMaxSize().drawBehind { drawRect(Color.Black, alpha = now.value) })
}

/** [to], reached in [DIM_MS] whenever it changes. Read it while drawing. */
@Composable
internal fun rememberFade(to: Float): State<Float> = animateFloatAsState(to, tween(DIM_MS), label = "fade")
