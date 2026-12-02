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
 * A control that is a picture alone shows its [name] above it while it has
 * focus, since a TV has no long press or pointer to ask with. The name
 * takes no room, so nothing around the control moves, and TalkBack reads
 * the control's own description rather than this. [fromStart] lines it up
 * with the control's left edge (a control at the start of a row); otherwise
 * it is centred over it. [beside] puts it to the control's left instead,
 * for a control at the top of the screen, where above would leave the safe
 * area.
 */
@Composable
internal fun BoxScope.NameWhileFocused(name: String, focused: Boolean, fromStart: Boolean = false, beside: Boolean = false) {
    if (!focused) return
    Text(
        name,
        Modifier
            .align(
                when {
                    beside -> Alignment.CenterStart
                    fromStart -> Alignment.TopStart
                    else -> Alignment.TopCenter
                },
            )
            .clearAndSetSemantics {}
            .layout { measurable, _ ->
                val tip = measurable.measure(Constraints())
                val gap = 18.dp.roundToPx()
                layout(0, 0) {
                    when {
                        beside -> tip.place(-tip.width - gap, -tip.height / 2)
                        else -> tip.place(if (fromStart) 0 else -tip.width / 2, -tip.height - gap)
                    }
                }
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
