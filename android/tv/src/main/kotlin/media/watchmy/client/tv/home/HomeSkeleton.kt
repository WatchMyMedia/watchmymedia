package media.watchmy.client.tv.home

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import media.watchmy.client.tv.components.CardGap
import media.watchmy.client.tv.components.ContentEnd
import media.watchmy.client.tv.components.ContentStart
import media.watchmy.client.tv.components.SafeY
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.WideCardHeight
import media.watchmy.client.tv.components.WideCardWidth
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.Sheen
import media.watchmy.client.ui.components.SkeletonColors
import media.watchmy.client.ui.components.loadingSemantics
import media.watchmy.client.ui.components.rememberSheen
import media.watchmy.client.ui.components.skeletonBlock
import media.watchmy.client.ui.components.skeletonLine

/**
 * Home loading on the TV, in the shape of its first screen: a dim backdrop,
 * the lead's lines and buttons under the clock, then More to watch's heading
 * and five 16:9 cards, in place of a spinner, beside the rail, and along the
 * foot which server it is getting Home from ([serverName]). TalkBack hears
 * "Loading Home".
 */
@Composable
fun HomeSkeleton(modifier: Modifier = Modifier, sheen: Sheen = rememberSheen(1_800), serverName: String? = null) {
    Box(modifier.fillMaxSize().clipToBounds().loadingSemantics("Loading Home")) {
        Box(
            Modifier
                .offset(x = 560.dp)
                .size(1360.dp, 620.dp)
                .drawBehind {
                    drawRect(Brush.verticalGradient(0f to Color(0xFF1C1C1F), 0.55f to WmmColors.Surface, 1f to WmmColors.Ground))
                    drawRect(Brush.radialGradient(0f to Color.White.copy(alpha = 0.04f), 0.6f to Color.Transparent, center = Offset(size.width * 0.7f, size.height * 0.3f), radius = 900.dp.toPx()))
                    drawRect(Brush.horizontalGradient(0f to WmmColors.Ground, 0.22f to WmmColors.Ground.copy(alpha = 0.85f), 0.6f to Color.Transparent))
                    drawRect(Brush.verticalGradient(0.55f to Color.Transparent, 1f to WmmColors.Ground))
                },
        )

        Column(Modifier.padding(start = ContentStart, top = SafeY + 36.dp).width(900.dp)) {
            Box(Modifier.skeletonLine(sheen, 300.dp, 22.dp))
            Box(Modifier.padding(top = 20.dp).skeletonLine(sheen, 620.dp, 64.dp, SkeletonColors.Block, radius = 12.dp))
            Box(Modifier.padding(top = 16.dp).skeletonLine(sheen, 420.dp, 30.dp))
            Box(Modifier.padding(top = 24.dp).skeletonLine(sheen, 520.dp, 26.dp))
            Box(Modifier.padding(top = 30.dp).skeletonLine(sheen, 760.dp, 22.dp))
            Row(Modifier.padding(top = 36.dp), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
                Box(Modifier.skeletonLine(sheen, 200.dp, 72.dp, SkeletonColors.Brand, radius = 16.dp))
                Box(Modifier.skeletonLine(sheen, 250.dp, 72.dp, SkeletonColors.Block, radius = 16.dp))
            }
        }

        SkeletonRow(sheen, heading = 240.dp, Modifier.padding(start = ContentStart, top = 560.dp)) {
            repeat(5) { Box(Modifier.size(WideCardWidth, WideCardHeight).skeletonBlock(sheen, RoundedCornerShape(14.dp))) }
        }
        serverName?.let {
            Text(
                "Getting your Home from $it…",
                style = TvType.Second,
                color = TvPalette.Muted,
                maxLines = 1,
                modifier = Modifier.align(Alignment.BottomStart).padding(start = ContentStart, end = ContentEnd, bottom = SafeY),
            )
        }
    }
}

/** A row heading over its cards, which run off the right edge. */
@Composable
private fun SkeletonRow(sheen: Sheen, heading: Dp, modifier: Modifier = Modifier, cards: @Composable () -> Unit) {
    Column(modifier, verticalArrangement = Arrangement.spacedBy(18.dp)) {
        Box(Modifier.skeletonLine(sheen, heading, 28.dp, radius = 10.dp))
        Row(Modifier.wrapContentWidth(Alignment.Start, unbounded = true), horizontalArrangement = Arrangement.spacedBy(CardGap)) { cards() }
    }
}
