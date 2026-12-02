package media.watchmy.client.mobile.components

import androidx.compose.foundation.layout.Box
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.PlainTooltip
import androidx.compose.material3.Text
import androidx.compose.material3.TooltipAnchorPosition
import androidx.compose.material3.TooltipBox
import androidx.compose.material3.TooltipDefaults
import androidx.compose.material3.rememberTooltipState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.sp
import media.watchmy.client.ui.Inter

/**
 * A button that is a picture alone ([content]), with its [name] shown
 * above it on a long press, or while a mouse rests on it: Material's plain
 * tooltip. TalkBack reads the button's own description, so the tooltip
 * adds nothing for it. Layout modifiers for the button (align, weight,
 * padding) go on [modifier], which is this wrapper's.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WithName(name: String, modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    // In a box of its own: the tooltip's box doesn't pass a parent's align or weight on.
    Box(modifier) {
        TooltipBox(
            positionProvider = TooltipDefaults.rememberTooltipPositionProvider(TooltipAnchorPosition.Above),
            tooltip = { PlainTooltip { Text(name, style = TextStyle(fontFamily = Inter, fontSize = 13.sp)) } },
            state = rememberTooltipState(),
            content = content,
        )
    }
}
