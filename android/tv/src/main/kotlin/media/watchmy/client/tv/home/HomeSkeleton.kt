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
import media.watchmy.client.tv.components.PosterHeight
import media.watchmy.client.tv.components.PosterWidth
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
    /** The first row in wide cards under the words about its first card: arranged Home's usual first screen. */
    Rows,

    /** The same with a row of posters first, which sits higher. */
    Posters,

    /** An older server's fixed Home: the hero, then its rows in one scrolling page. */
    Fixed,
}

/**
 * Home loading on the TV, in the shape of its first screen ([shape]): a dim
 * backdrop, the words' lines and the first row's name and cards under them
 * where the first row sits (wide cards, or posters higher up), or the fixed
 * Home's hero and two rows, in place of a spinner, beside the rail, and
 * along the foot which server it is getting Home from ([serverName]).
 * TalkBack hears "Loading Home".
 */
@Composable
fun HomeSkeleton(modifier: Modifier = Modifier, sheen: Sheen = rememberSheen(1_800), serverName: String? = null, shape: HomeShape = HomeShape.Rows) {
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
            HomeShape.Rows, HomeShape.Posters -> {
                val posters = shape == HomeShape.Posters
                WordsLines(sheen, short = posters)
                // The row's name where the focused row's sits, and its cards running off the right edge.
                Column(Modifier.padding(start = ContentStart, top = if (posters) 452.dp else 548.dp)) {
                    Box(Modifier.skeletonLine(sheen, 280.dp, 30.dp, radius = 10.dp))
                    Row(Modifier.padding(top = 33.dp).wrapContentWidth(Alignment.Start, unbounded = true), horizontalArrangement = Arrangement.spacedBy(CardGap)) {
                        repeat(if (posters) 8 else 5) {
                            Box(Modifier.size(if (posters) PosterWidth else WideCardWidth, if (posters) PosterHeight else WideCardHeight).skeletonBlock(sheen, RoundedCornerShape(14.dp)))
                        }
                    }
                }
            }
            HomeShape.Fixed -> FixedLines(sheen)
        }
        serverName?.let {
            Text(
                if (shape == HomeShape.Fixed) "Getting your Home from $it…" else "Getting your rows from $it…",
                style = TvType.Second,
                color = TvPalette.Muted,
                maxLines = 1,
                modifier = Modifier.align(Alignment.BottomStart).padding(start = ContentStart, end = ContentEnd, bottom = SafeY),
            )
        }
    }
}

/** The words' lines from where they start: the kicker, the title, the episode, the facts and the lines about it; one over posters. */
@Composable
private fun WordsLines(sheen: Sheen, short: Boolean) {
    Column(Modifier.padding(start = ContentStart, top = WordsTop).width(1000.dp)) {
        Box(Modifier.skeletonLine(sheen, 300.dp, 26.dp))
        Box(Modifier.padding(top = 18.dp).skeletonLine(sheen, 620.dp, 64.dp, SkeletonColors.Block, radius = 12.dp))
        Box(Modifier.padding(top = 14.dp).skeletonLine(sheen, 420.dp, 34.dp))
        Box(Modifier.padding(top = 22.dp).skeletonLine(sheen, 520.dp, 30.dp))
        Box(Modifier.padding(top = if (short) 24.dp else 40.dp).skeletonLine(sheen, 760.dp, 26.dp))
        if (!short) Box(Modifier.padding(top = 14.dp).skeletonLine(sheen, 560.dp, 26.dp))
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
