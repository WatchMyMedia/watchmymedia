package media.watchmy.client.mobile.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import media.watchmy.client.model.aiWaitingLine
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.AiWaitLines
import media.watchmy.client.ui.components.AiWaitSpark
import media.watchmy.client.ui.components.rememberAiWaitMotion
import media.watchmy.client.ui.components.rememberWaitedLong

private val Doing = TextStyle(fontFamily = Inter, fontSize = 13.5.sp, lineHeight = 19.5.sp, color = WmmColors.TextSoft)

/**
 * The phone's and tablet's wait on a model, wherever one is awaited (a
 * question in the player, Ask in search, a recap being made): [groups] of
 * lines where the answer will be, each with a light passing along it, then
 * [line], what is being read, beside a breathing spark. Once the wait for
 * [key] has run eight seconds the line adds that it is still working.
 */
@Composable
internal fun AiWaiting(line: String, groups: List<List<Float>>, key: Any?, modifier: Modifier = Modifier, gap: Dp = 14.dp) {
    val motion = rememberAiWaitMotion()
    val long = rememberWaitedLong(key)
    Column(modifier, verticalArrangement = Arrangement.spacedBy(gap)) {
        groups.forEach { AiWaitLines(it, height = 12.dp, gap = 9.dp, motion = motion) }
        // What is happening, said to TalkBack as it changes: the lines above are only a picture of what is coming.
        Row(Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            AiWaitSpark(15.dp, motion, Modifier.padding(top = 2.dp))
            Text(aiWaitingLine(line, long), style = Doing)
        }
    }
}
