package media.watchmy.client.tv.components

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.layout
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text

/**
 * A control that is a picture alone shows its [name] while it has focus,
 * since a TV has no long press or pointer to ask with: to its left, as such
 * a control is at the top of the screen, where above it would leave the safe
 * area. The name takes no room, so nothing around the control moves, and
 * TalkBack reads the control's own description rather than this. (The
 * player's Pause has room of its own for its name.)
 */
@Composable
internal fun BoxScope.NameWhileFocused(name: String, focused: Boolean) {
    if (!focused) return
    Text(
        name,
        Modifier
            .align(Alignment.CenterStart)
            .clearAndSetSemantics {}
            .layout { measurable, _ ->
                val tip = measurable.measure(Constraints())
                layout(0, 0) { tip.place(-tip.width - 18.dp.roundToPx(), -tip.height / 2) }
            }
            .background(NameGround, RoundedCornerShape(10.dp))
            .padding(horizontal = 14.dp, vertical = 6.dp),
        style = TvType.Caption.copy(fontWeight = FontWeight.Bold),
        color = NameInk,
        maxLines = 1,
    )
}

private val NameGround = Color(0xFFF5F5F5)
private val NameInk = Color(0xFF0F0F10)
