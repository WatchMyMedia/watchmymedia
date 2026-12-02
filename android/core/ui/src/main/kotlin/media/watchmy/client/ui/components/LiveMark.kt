package media.watchmy.client.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors

/**
 * The Live mark, the same on every screen that shows it: a white dot and
 * the word "Live" in sentence case, white on red, drawn as the Recording
 * mark is. Red is kept for Live and Recording. The sizes suit where it
 * sits (a card's corner, a player's banner, a TV's picture); [rim] edges it
 * where the TV's flags have an edge.
 */
@Composable
fun LiveMark(
    modifier: Modifier = Modifier,
    fontSize: TextUnit = 10.sp,
    dotSize: Dp = 6.dp,
    horizontalPadding: Dp = 7.dp,
    verticalPadding: Dp = 2.dp,
    corner: Dp = 4.dp,
    minHeight: Dp = 0.dp,
    rim: Color? = null,
) {
    val shape = RoundedCornerShape(corner)
    Row(
        modifier
            .background(WmmColors.RecordFill, shape)
            .then(if (rim != null) Modifier.border(2.dp, rim, shape) else Modifier)
            .heightIn(min = minHeight)
            .padding(horizontal = horizontalPadding, vertical = verticalPadding),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(dotSize * 0.8f),
    ) {
        Box(Modifier.size(dotSize).background(Color.White, CircleShape))
        Text(LIVE, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = fontSize), color = Color.White, maxLines = 1)
    }
}

/** The Live mark's word. */
private const val LIVE = "Live"
