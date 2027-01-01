package media.watchmy.client.tv.player

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

/**
 * A dark wash over the video, behind words that have no box: how dark it is
 * so far down from its own top, in the player's pixels ([stops], from 0 to
 * its height). All the contrast those words have is the shade's, and the
 * picture under it can be white, so the stops are set by where the words
 * sit: 4.5:1 takes 0.61 under `TvPalette.OnVideo` and 0.56 under a name,
 * which `VideoContrastTest` holds.
 */
@Immutable
internal class VideoShade(vararg stops: Pair<Int, Float>) {
    val stops = stops.toList()
    val height = stops.last().first
    val brush = Brush.verticalGradient(*stops.map { (y, dark) -> y.toFloat() / height to Color.Black.copy(alpha = dark) }.toTypedArray())

    companion object {
        /** From the top edge, under what is playing and the clock: deep enough to the foot of the title, with the Recording mark over it too. */
        val Title = VideoShade(0 to 0.78f, 175 to 0.57f, 340 to 0f)

        /** Over [Title] while the questions are out, which carries it on to the foot of their keys' line. */
        val Questions = VideoShade(0 to 0.3f, 268 to 0.52f, 460 to 0f)

        /** To the bottom edge, under the scrubber's times and keys and the buttons. */
        val Controls = VideoShade(0 to 0f, 250 to 0.62f, 460 to 0.92f)

        /** The same under Live TV's banner and controls, from the banner's first line when it has one more to say. */
        val Live = VideoShade(0 to 0f, 215 to 0.62f, 568 to 0.94f, 640 to 0.94f)
    }
}

/** [shade] across the screen, fading where it is with [reveal]: a shade never slides. [modifier] says which edge it is on. */
@Composable
internal fun Shade(reveal: Reveal, shade: VideoShade, modifier: Modifier = Modifier) {
    if (reveal.drawn) Box(modifier.fillMaxWidth().height(shade.height.dp).drawBehind { drawRect(shade.brush, alpha = reveal.progress) })
}
