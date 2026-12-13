package media.watchmy.client.tv.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import media.watchmy.client.model.aiWaitingLine
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.AiWaitLines
import media.watchmy.client.ui.components.AiWaitMotion
import media.watchmy.client.ui.components.AiWaitSpark
import media.watchmy.client.ui.components.rememberAiWaitMotion
import media.watchmy.client.ui.components.rememberWaitedLong

/** A group of lines where an answer will be, at the TV's size: 22 tall and 16 apart, each light a little after the one above. */
@Composable
internal fun TvWaitLines(widths: List<Float>, motion: AiWaitMotion, modifier: Modifier = Modifier) {
    AiWaitLines(widths, height = 22.dp, gap = 16.dp, motion = motion, modifier = modifier)
}

/**
 * What is being read, beside the breathing spark; once the wait for [key]
 * has run eight seconds it adds that it is still working. Said to TalkBack
 * as it changes.
 */
@Composable
internal fun TvWaitDoing(line: String, key: Any?, motion: AiWaitMotion, modifier: Modifier = Modifier) {
    val long = rememberWaitedLong(key)
    Row(modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        AiWaitSpark(26.dp, motion, Modifier.padding(top = 3.dp))
        Text(aiWaitingLine(line, long), style = TvType.Second, color = WmmColors.TextSoft)
    }
}

/**
 * The TV's wait on a model, wherever one is awaited (a question in the
 * player, Ask in search, a recap being made): [groups] of lines where the
 * answer will be, then what is being read.
 */
@Composable
internal fun TvAiWaiting(line: String, groups: List<List<Float>>, key: Any?, modifier: Modifier = Modifier, gap: Dp = 20.dp) {
    val motion = rememberAiWaitMotion()
    Column(modifier, verticalArrangement = Arrangement.spacedBy(gap)) {
        groups.forEach { TvWaitLines(it, motion) }
        TvWaitDoing(line, key, motion)
    }
}
