package media.watchmy.client.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.BlurredEdgeTreatment
import androidx.compose.ui.draw.blur
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage

/**
 * A wide card's picture for a title with no backdrop: its poster at the
 * left at the card's full height, over a darkened, blurred copy of itself
 * that fills the card, so no poster is cropped to 16:9. [fillUrl] is the
 * same poster small: blurred from Android 12, and soft when scaled up
 * before it, where nothing blurs. Drawn over the card's placeholder, inside
 * its clip, under its badges.
 */
@Composable
fun PosterOnBlur(posterUrl: String, fillUrl: String, modifier: Modifier = Modifier, blur: Dp = 16.dp) {
    Box(modifier.fillMaxSize()) {
        AsyncImage(
            model = fillUrl,
            contentDescription = null,
            contentScale = ContentScale.Crop,
            modifier = Modifier
                .fillMaxSize()
                .blur(blur, BlurredEdgeTreatment.Rectangle)
                // Larger than the card, so the blur's soft edge falls outside it.
                .graphicsLayer {
                    scaleX = FILL_SCALE
                    scaleY = FILL_SCALE
                },
        )
        Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = DARKEN)))
        AsyncImage(
            model = posterUrl,
            contentDescription = null,
            contentScale = ContentScale.Crop,
            modifier = Modifier.fillMaxHeight().aspectRatio(2f / 3f).shadow(8.dp, RectangleShape),
        )
    }
}

private const val FILL_SCALE = 1.15f

/** How much the blurred copy is darkened, so the poster stands out and badges read over it. */
private const val DARKEN = 0.45f
