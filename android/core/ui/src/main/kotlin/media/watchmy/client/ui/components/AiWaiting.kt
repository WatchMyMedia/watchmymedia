package media.watchmy.client.ui.components

import android.animation.ValueAnimator
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.Dp
import kotlinx.coroutines.delay
import media.watchmy.client.model.AI_SLOW_AFTER_MS
import media.watchmy.client.ui.WmmColors

// What every app shows while a model writes an answer: lines where the
// answer will be, with a light passing along them, and a spark that breathes
// beside what is being read. A slow model takes most of a minute, and a
// still screen for that long reads as stuck. With the device's animations
// off nothing moves; the lines and the words stay.

/** A waiting line's fill, and the light that passes along it. */
object AiWaitColors {
    val Line = Color(0xFF232327)
    val Light = Color(0xFF655535)
}

/** One pass of the light along a line, and one breath of the spark. */
const val AI_WAIT_PASS_MS = 1_600

/** How far each line's light runs behind the one above it. */
const val AI_WAIT_LINE_LAG_MS = 120

/** The web's ease-in-out, so the light slows at each end of its pass as it does there. */
private val EaseInOut = CubicBezierEasing(0.42f, 0f, 0.58f, 1f)

/**
 * The clock a wait's lines and spark move by: milliseconds into the
 * current pass, over and over. [Still] when the device has animations
 * turned off (Remove animations, or an animator duration scale of 0), and
 * in previews.
 */
@Stable
class AiWaitMotion internal constructor(private val clock: State<Float>?) {
    /** Milliseconds into the pass; null while nothing moves. */
    internal val ms: Float? get() = clock?.value

    /** Whether anything moves: false with the device's animations off. */
    val moving: Boolean get() = clock != null

    companion object {
        val Still = AiWaitMotion(null)
    }
}

/** An [AiWaitMotion] that runs while it is composed, or [AiWaitMotion.Still] with the device's animations off, as the skeletons' [rememberSheen] does. */
@Composable
fun rememberAiWaitMotion(): AiWaitMotion {
    val moving = remember { ValueAnimator.areAnimatorsEnabled() }
    if (!moving) return AiWaitMotion.Still
    val transition = rememberInfiniteTransition(label = "aiWait")
    val clock = transition.animateFloat(
        0f,
        AI_WAIT_PASS_MS.toFloat(),
        infiniteRepeatable(tween(AI_WAIT_PASS_MS, easing = LinearEasing)),
        label = "aiWaitClock",
    )
    return remember(clock) { AiWaitMotion(clock) }
}

/** Where line [index]'s pass is, 0 to 1, a little behind the line above it. */
private fun AiWaitMotion.pass(index: Int): Float? {
    val ms = ms ?: return null
    val period = AI_WAIT_PASS_MS.toFloat()
    val local = ((ms - index * AI_WAIT_LINE_LAG_MS) % period + period) % period
    return EaseInOut.transform(local / period)
}

/**
 * A waiting line: its fill, and the light passing along it, the [index]th
 * line of its group. The light is the middle of a band a little over twice
 * the line's width that slides from before the line's start to past its
 * end, so the line rests between passes. Only the drawing reads the clock:
 * nothing is composed again as it moves.
 */
fun Modifier.aiWaitLine(motion: AiWaitMotion, index: Int, height: Dp): Modifier = this
    .height(height)
    .clip(RoundedCornerShape(height / 2))
    .drawBehind {
        drawRect(AiWaitColors.Line)
        val p = motion.pass(index) ?: return@drawBehind
        val w = size.width
        val centre = w * (-0.22f + 2.64f * p)
        val half = w * 0.44f
        drawRect(Brush.horizontalGradient(0f to AiWaitColors.Line, 0.5f to AiWaitColors.Light, 1f to AiWaitColors.Line, startX = centre - half, endX = centre + half))
    }

/**
 * A group of waiting lines, [widths] as fractions of the width available,
 * [height] tall and [gap] apart. They are a picture of what is coming, so
 * TalkBack skips them; the line beside the spark says what is happening.
 */
@Composable
fun AiWaitLines(widths: List<Float>, height: Dp, gap: Dp, motion: AiWaitMotion, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxWidth().clearAndSetSemantics { }, verticalArrangement = Arrangement.spacedBy(gap)) {
        widths.forEachIndexed { i, w -> Box(Modifier.fillMaxWidth(w).aiWaitLine(motion, i, height)) }
    }
}

/** The gold spark beside what is being read, breathing: fainter and smaller, then full, once a pass. */
@Composable
fun AiWaitSpark(size: Dp, motion: AiWaitMotion, modifier: Modifier = Modifier) {
    Icon(
        WmmIcons.Ai,
        contentDescription = null,
        tint = WmmColors.Accent,
        modifier = modifier.size(size).graphicsLayer {
            val ms = motion.ms ?: return@graphicsLayer
            val p = ms / AI_WAIT_PASS_MS
            val e = EaseInOut.transform(if (p < 0.5f) p * 2 else (1 - p) * 2)
            alpha = 0.45f + 0.55f * e
            scaleX = 0.9f + 0.2f * e
            scaleY = scaleX
        },
    )
}

/**
 * Whether the wait for [key] has run [AI_SLOW_AFTER_MS]: from then the
 * line says it is still working. A new [key] (another question asked while
 * one is awaited) starts it again.
 */
@Composable
fun rememberWaitedLong(key: Any?): Boolean {
    var long by remember(key) { mutableStateOf(false) }
    LaunchedEffect(key) {
        delay(AI_SLOW_AFTER_MS)
        long = true
    }
    return long
}
