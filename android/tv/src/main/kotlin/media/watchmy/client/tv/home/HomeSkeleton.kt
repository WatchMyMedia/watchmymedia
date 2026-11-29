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

/** The lines under each of the fixed Home's wide cards. */
private val WideLines = listOf(230.dp to 160.dp, 190.dp to 120.dp, 250.dp to 150.dp, 170.dp to 130.dp, 210.dp to 110.dp, 200.dp to 140.dp)

/** Which first screen Home's skeleton stands in for: the one Home drew last, else what the server's level makes likely. */
enum class HomeShape {
    /** The lead under the clock and More to watch under it: arranged Home's usual first screen. */
    LeadAndMore,

    /** The lead on its own in the middle of the screen: no row had a card for More to watch. */
    Lead,

    /** No lead (nothing in progress and no pick): Home opens on its first row's screen. */
    Rows,

    /** An older server's fixed Home: the hero, then its rows in one scrolling page. */
    Fixed,
}

/**
 * Home loading on the TV, in the shape of its first screen ([shape]): a dim
 * backdrop, and the lead's lines and buttons with More to watch's heading
 * and five 16:9 cards under them, or the lead alone, or the first row's
 * panel and cards, or the fixed Home's hero and two rows, in place of a
 * spinner, beside the rail, and along the foot which server it is getting
 * Home from ([serverName]). TalkBack hears "Loading Home".
 */
@Composable
fun HomeSkeleton(modifier: Modifier = Modifier, sheen: Sheen = rememberSheen(1_800), serverName: String? = null, shape: HomeShape = HomeShape.LeadAndMore) {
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
        when (shape) {
            HomeShape.LeadAndMore -> {
                LeadLines(sheen, SafeY + 36.dp, short = true)
                SkeletonRow(sheen, heading = 240.dp, Modifier.padding(start = ContentStart, top = 560.dp)) {
                    repeat(5) { Box(Modifier.size(WideCardWidth, WideCardHeight).skeletonBlock(sheen, RoundedCornerShape(14.dp))) }
                }
            }
            HomeShape.Lead -> LeadLines(sheen, LeadTop, short = false)
            HomeShape.Rows -> {
                // A row screen's panel over its picture, and its wide cards under it.
                Column(Modifier.padding(start = ContentStart, top = 146.dp).width(900.dp)) {
                    Box(Modifier.skeletonLine(sheen, 300.dp, 22.dp))
                    Box(Modifier.padding(top = 20.dp).skeletonLine(sheen, 620.dp, 64.dp, SkeletonColors.Block, radius = 12.dp))
                    Box(Modifier.padding(top = 24.dp).skeletonLine(sheen, 520.dp, 26.dp))
                    Box(Modifier.padding(top = 30.dp).skeletonLine(sheen, 760.dp, 22.dp))
                    Box(Modifier.padding(top = 12.dp).skeletonLine(sheen, 600.dp, 22.dp))
                }
                SkeletonRow(sheen, heading = 300.dp, Modifier.padding(start = ContentStart, top = 570.dp)) {
                    repeat(5) { Box(Modifier.size(WideCardWidth, WideCardHeight).skeletonBlock(sheen, RoundedCornerShape(14.dp))) }
                }
            }
            HomeShape.Fixed -> FixedLines(sheen)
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

/** The lead's lines and buttons from [top]: over More to watch ([short]) one line about it, else two. */
@Composable
private fun LeadLines(sheen: Sheen, top: Dp, short: Boolean) {
    Column(Modifier.padding(start = ContentStart, top = top).width(900.dp)) {
        Box(Modifier.skeletonLine(sheen, 300.dp, 22.dp))
        Box(Modifier.padding(top = 20.dp).skeletonLine(sheen, 620.dp, 64.dp, SkeletonColors.Block, radius = 12.dp))
        Box(Modifier.padding(top = 16.dp).skeletonLine(sheen, 420.dp, 30.dp))
        Box(Modifier.padding(top = 24.dp).skeletonLine(sheen, 520.dp, 26.dp))
        Box(Modifier.padding(top = 30.dp).skeletonLine(sheen, 760.dp, 22.dp))
        if (!short) Box(Modifier.padding(top = 12.dp).skeletonLine(sheen, 600.dp, 22.dp))
        Row(Modifier.padding(top = 36.dp), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
            Box(Modifier.skeletonLine(sheen, 200.dp, 72.dp, SkeletonColors.Brand, radius = 16.dp))
            Box(Modifier.skeletonLine(sheen, 250.dp, 72.dp, SkeletonColors.Block, radius = 16.dp))
        }
    }
}

/** The fixed Home's hero lines and buttons, then a row of wide cards and a row of posters. */
@Composable
private fun FixedLines(sheen: Sheen, modifier: Modifier = Modifier) {
    Box(modifier.fillMaxSize()) {
        Column(Modifier.padding(start = ContentStart, top = 112.dp).width(900.dp), verticalArrangement = Arrangement.spacedBy(18.dp)) {
            Box(Modifier.skeletonLine(sheen, 340.dp, 18.dp))
            Box(Modifier.skeletonLine(sheen, 540.dp, 64.dp, SkeletonColors.Block, radius = 12.dp))
            Box(Modifier.skeletonLine(sheen, 470.dp, 22.dp))
            Box(Modifier.padding(top = 6.dp).skeletonLine(sheen, 760.dp, 20.dp))
            Box(Modifier.skeletonLine(sheen, 600.dp, 20.dp))
            Row(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                Box(Modifier.skeletonLine(sheen, 150.dp, 64.dp, SkeletonColors.Brand, radius = 14.dp))
                Box(Modifier.skeletonLine(sheen, 210.dp, 64.dp, SkeletonColors.Block, radius = 14.dp))
            }
        }
        SkeletonRow(sheen, heading = 300.dp, Modifier.padding(start = ContentStart, top = 490.dp)) {
            WideLines.forEach { (w1, w2) ->
                Column(Modifier.width(320.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Box(Modifier.size(320.dp, 180.dp).skeletonBlock(sheen, RoundedCornerShape(12.dp)))
                    Box(Modifier.padding(top = 4.dp).skeletonLine(sheen, w1, 18.dp))
                    Box(Modifier.skeletonLine(sheen, w2, 14.dp))
                }
            }
        }
        SkeletonRow(sheen, heading = 360.dp, Modifier.padding(start = ContentStart, top = 782.dp)) {
            repeat(10) { Box(Modifier.size(160.dp, 240.dp).skeletonBlock(sheen, RoundedCornerShape(12.dp))) }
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
