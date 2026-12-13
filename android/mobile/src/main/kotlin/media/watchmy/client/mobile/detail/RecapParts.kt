package media.watchmy.client.mobile.detail

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import media.watchmy.client.mobile.components.AiWaiting
import media.watchmy.client.mobile.components.BarIconButton
import media.watchmy.client.mobile.components.TonalButton
import media.watchmy.client.model.OnTopReason
import media.watchmy.client.model.RECAP_STORY_SO_FAR
import media.watchmy.client.model.RECAP_TRY_AGAIN
import media.watchmy.client.model.RecapState
import media.watchmy.client.model.recapFailed
import media.watchmy.client.model.recapLastTimeHeading
import media.watchmy.client.model.recapLastWatched
import media.watchmy.client.model.recapMadeBy
import media.watchmy.client.model.recapMaking
import media.watchmy.client.model.recapStandsOut
import media.watchmy.client.model.recapUpTo
import media.watchmy.client.presentation.detail.RecapActions
import media.watchmy.client.presentation.detail.RecapViewModel
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

/** The show's Recap, for the page's parts: what it is and what it calls. */
internal class RecapPart(val state: RecapViewModel.State, val actions: RecapActions)

/** Recap goes beside Resume only on the person's own next episode, the one the page chose for them. */
internal fun recapBeside(reason: OnTopReason?): Boolean = reason == OnTopReason.UpNext || reason == OnTopReason.Resume

/**
 * Recap, beside Play or Resume: gold words when the person last watched two
 * weeks ago or more, when a recap helps most.
 */
@Composable
internal fun RecapButton(recap: RecapPart, modifier: Modifier = Modifier) {
    val now = remember { System.currentTimeMillis() }
    val standsOut = recapStandsOut(recap.state.recap, now)
    TonalButton(
        "Recap",
        recap.actions::open,
        modifier,
        large = true,
        busy = recap.state.making && recap.state.open,
        contentColor = if (standsOut) WmmColors.Accent else WmmColors.Text,
    )
}

/** "You last watched 3 weeks ago", under the buttons once it has been two weeks. */
@Composable
internal fun RecapLastWatched(recap: RecapPart, modifier: Modifier = Modifier) {
    val now = remember { System.currentTimeMillis() }
    if (!recapStandsOut(recap.state.recap, now)) return
    recapLastWatched(recap.state.recap, now)?.let { line ->
        Text(line.replaceFirstChar { it.uppercaseChar() }, style = TextStyle(fontFamily = Inter, fontSize = 13.sp, color = WmmColors.TextMuted), modifier = modifier)
    }
}

/**
 * The story so far, under the buttons: up to the person's place, what
 * happened last time, and how it was made. While it is being made, and when
 * it couldn't be, the panel says so in place, with Try again.
 */
@Composable
internal fun RecapPanel(recap: RecapPart, modifier: Modifier = Modifier) {
    val r = recap.state.recap ?: return
    val shape = RoundedCornerShape(14.dp)
    Column(
        modifier.fillMaxWidth().clip(shape).background(WmmColors.Surface).border(1.dp, WmmColors.Line, shape)
            .padding(start = 16.dp, end = 4.dp, top = 4.dp, bottom = 16.dp)
            .semantics { paneTitle = RECAP_STORY_SO_FAR },
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f).padding(top = 10.dp).semantics(mergeDescendants = true) { heading() }) {
                Text(RECAP_STORY_SO_FAR, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 17.sp, color = WmmColors.Text))
                val upTo = recapUpTo(r.upTo)
                if (upTo.isNotEmpty()) Text(upTo, style = TextStyle(fontFamily = Inter, fontSize = 12.sp, color = WmmColors.TextMuted))
            }
            BarIconButton(WmmIcons.Close, "Close the recap", recap.actions::close)
        }
        Column(Modifier.padding(end = 12.dp, top = 8.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            val error = recap.state.error
            when {
                error != null -> Failed("Couldn’t make the recap", error, recap.actions::retry)
                // Lines where the story will be, and what is being read: a slow model takes most of a minute.
                r.state == RecapState.Making -> AiWaiting(recapMaking(r.summaries), RecapWait, key = r.upTo, modifier = Modifier.padding(top = 4.dp), gap = 12.dp)
                r.state == RecapState.Failed -> {
                    val (title, body) = recapFailed(r.failure)
                    Failed(title, body, recap.actions::retry)
                }
                else -> {
                    r.story?.split("\n\n")?.filter { it.isNotBlank() }?.forEach { para -> Text(para.trim(), style = Body.copy(color = WmmColors.Text, fontSize = 15.sp, lineHeight = 23.sp)) }
                    r.lastTime?.takeIf { it.isNotBlank() }?.let { last ->
                        Text(recapLastTimeHeading(r.upTo), style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, color = WmmColors.Text), modifier = Modifier.padding(top = 4.dp).semantics { heading() })
                        Text(last, style = Body)
                    }
                    val (made, rest) = recapMadeBy(r.upTo)
                    Row(Modifier.padding(top = 4.dp).semantics(mergeDescendants = true) { }, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Icon(WmmIcons.Ai, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.padding(top = 2.dp).size(14.dp))
                        Text(
                            buildAnnotatedString {
                                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = WmmColors.TextSoft)) { append(made) }
                                append(" ")
                                append(rest)
                            },
                            style = TextStyle(fontFamily = Inter, fontSize = 12.5.sp, lineHeight = 18.sp, color = WmmColors.TextMuted),
                        )
                    }
                }
            }
        }
    }
}

private val Body = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 21.sp, color = WmmColors.TextSoft)

/** The lines where the story will be while it is made. */
private val RecapWait = listOf(listOf(0.96f, 0.88f, 0.92f, 0.6f))

@Composable
private fun Failed(title: String, body: String, onRetry: () -> Unit) {
    Column(Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Assertive }) {
        Text(title, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, color = WmmColors.Text))
        Text(body, style = Body, modifier = Modifier.padding(top = 2.dp))
    }
    TonalButton(RECAP_TRY_AGAIN, onRetry, compact = true)
}
