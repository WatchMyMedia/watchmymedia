package media.watchmy.client.ui.components

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.verticalScroll
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import media.watchmy.client.model.FadeEdges
import media.watchmy.client.model.fadeEdges

/** How far a scrolling body's edge fades on a phone or tablet; the TV's is wider, for the distance it is read from. */
val PhoneFadeEdge = 24.dp

/**
 * Fades the content's edges to nothing over [edge] while [edges] says
 * there is more beyond them: the start (top) and the end (bottom), or left
 * and right for [Orientation.Horizontal]. It is a mask on the content, not
 * a shade laid over it, so it takes no touch or click and works on any
 * background. Read in the draw phase, so scrolling redraws it without
 * composing again.
 */
fun Modifier.fadingEdges(edge: Dp, orientation: Orientation = Orientation.Vertical, edges: () -> FadeEdges): Modifier =
    graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen }.drawWithContent {
        drawContent()
        val fade = edges()
        if (!fade.top && !fade.bottom) return@drawWithContent
        val vertical = orientation == Orientation.Vertical
        val length = if (vertical) size.height else size.width
        val px = edge.toPx().coerceAtMost(length / 2)
        if (px <= 0f) return@drawWithContent
        fun band(at: Float, from: Color, to: Color) {
            val brush = if (vertical) Brush.verticalGradient(listOf(from, to), startY = at, endY = at + px) else Brush.horizontalGradient(listOf(from, to), startX = at, endX = at + px)
            drawRect(
                brush,
                topLeft = if (vertical) Offset(0f, at) else Offset(at, 0f),
                size = if (vertical) Size(size.width, px) else Size(px, size.height),
                blendMode = BlendMode.DstIn,
            )
        }
        if (fade.top) band(0f, Color.Transparent, Color.Black)
        if (fade.bottom) band(length - px, Color.Black, Color.Transparent)
    }

/** [fadingEdges] for a body scrolled by [state]: each edge fades while there is more past it. */
fun Modifier.fadingEdges(state: ScrollState, edge: Dp, orientation: Orientation = Orientation.Vertical): Modifier =
    fadingEdges(edge, orientation) { fadeEdges(state.value, state.maxValue) }

/**
 * A body of words in a sheet or panel that scrolls by touch, mouse and
 * trackpad when it runs past its room, with its edges fading while there
 * is more beyond them ([PhoneFadeEdge] on phones and tablets). Put what
 * sizes it (a weight, a height) before this, and padding after it, so the
 * fade is at the body's edge and the padding scrolls with the words.
 */
fun Modifier.fadingScroll(state: ScrollState, edge: Dp = PhoneFadeEdge): Modifier =
    fadingEdges(state, edge).verticalScroll(state)
