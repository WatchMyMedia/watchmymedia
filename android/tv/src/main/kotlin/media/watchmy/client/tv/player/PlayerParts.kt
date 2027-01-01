package media.watchmy.client.tv.player

import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.sp
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors

/** The artboards' width: inside [MockupScale], 1 dp is one mockup pixel. */
internal const val MOCKUP_WIDTH = 1920f

/**
 * Lays the player out in the artboards' 1920-wide units on any screen: a
 * 1080p Google TV is 960×540 dp and the Pixel Tablet emulator 1280×800, so
 * the mockups' pixels are scaled to the screen's width. Worked out from
 * pixels, so it changes nothing if a parent already scales the same way.
 */
@Composable
internal fun MockupScale(content: @Composable () -> Unit) {
    BoxWithConstraints(Modifier.fillMaxSize()) {
        val fontScale = LocalDensity.current.fontScale
        val density = remember(constraints.maxWidth, fontScale) { Density(constraints.maxWidth / MOCKUP_WIDTH, fontScale) }
        CompositionLocalProvider(LocalDensity provides density, content = content)
    }
}

/** Inter at a mockup size; [tabular] for clocks, so digits do not jiggle. */
internal fun playerText(
    size: Int,
    weight: FontWeight = FontWeight.Normal,
    color: Color = WmmColors.Text,
    tabular: Boolean = false,
    tracking: Double = 0.0,
) = TextStyle(
    fontFamily = Inter,
    fontWeight = weight,
    fontSize = size.sp,
    lineHeight = (size * 1.25).sp,
    letterSpacing = (size * tracking).sp,
    color = color,
    fontFeatureSettings = if (tabular) "tnum" else null,
)

/** Requests focus once the target is attached (a frame after it is composed, at worst). */
internal suspend fun FocusRequester.focusSoon() {
    repeat(4) {
        if (requestFocus()) return
        withFrameNanos { }
    }
}
