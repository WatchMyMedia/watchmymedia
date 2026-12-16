package media.watchmy.client.tv.detail

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Icon
import androidx.tv.material3.Text
import media.watchmy.client.model.OnTopReason
import media.watchmy.client.model.RECAP_STORY_SO_FAR
import media.watchmy.client.model.RECAP_TRY_AGAIN
import media.watchmy.client.model.RecapState
import media.watchmy.client.model.recapFailed
import media.watchmy.client.model.recapLastTimeHeading
import media.watchmy.client.model.recapMadeBy
import media.watchmy.client.model.recapMaking
import media.watchmy.client.model.recapResume
import media.watchmy.client.model.recapUpTo
import media.watchmy.client.presentation.detail.RecapViewModel
import media.watchmy.client.tv.components.TvAiWaiting
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvButtonStyle
import media.watchmy.client.tv.components.TvDialog
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvReadBody
import media.watchmy.client.tv.components.TvSidePanel
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.WidePanelWidth
import media.watchmy.client.tv.components.readingButtons
import media.watchmy.client.tv.components.rememberTvReading
import media.watchmy.client.tv.components.tryFocus
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

/** The show's Recap, for the episode on top's buttons: what it is, and opening it. */
@Immutable
internal class TvRecap(val state: RecapViewModel.State, val onOpen: () -> Unit)

/** Recap goes beside Resume only on the person's own next episode, the one the page chose for them. */
internal fun TvRecap.besideOn(reason: OnTopReason?): Boolean =
    state.offered && (reason == OnTopReason.UpNext || reason == OnTopReason.Resume)

/**
 * The story so far, at the side over the page: up to the person's place,
 * what happened last time, and how it was made. Focus opens on Resume (the
 * episode on top), and Close or Back puts the page back with focus on Recap.
 * While it is being made it says what it is reading; a recap that failed
 * says why, in place, with Try again. A recap longer than the panel reads
 * on with ▲ from the buttons ([TvReadBody]).
 */
@Composable
internal fun RecapPanel(state: RecapViewModel.State, season: Int?, episode: Int?, onResume: () -> Unit, onRetry: () -> Unit, onClose: () -> Unit) {
    val resume = remember { FocusRequester() }
    TvDialog(onClose) {
        val recap = state.recap
        TvSidePanel(RECAP_STORY_SO_FAR, width = WidePanelWidth, context = recapUpTo(recap?.upTo).replaceFirstChar { it.uppercaseChar() }.ifEmpty { null }) {
            val reading = rememberTvReading()
            TvReadBody(reading) {
                when {
                    state.error != null -> Failed("Couldn’t make the recap", state.error!!)
                    // Lines where the story will be, and what is being read: a slow model takes most of a minute.
                    recap == null || recap.state == RecapState.Making || recap.state == RecapState.None ->
                        TvAiWaiting(recapMaking(recap?.summaries ?: 0), RecapWait, key = recap?.upTo)
                    recap.state == RecapState.Failed -> recapFailed(recap.failure).let { (t, b) -> Failed(t, b) }
                    else -> {
                        recap.story?.split("\n\n")?.filter { it.isNotBlank() }?.forEach { Text(it.trim(), style = TvType.Body, color = WmmColors.Text) }
                        if (!recap.lastTime.isNullOrBlank()) {
                            Text(recapLastTimeHeading(recap.upTo).uppercase(), style = TvType.Group, color = TvPalette.Muted, modifier = Modifier.padding(top = 8.dp))
                            Text(recap.lastTime!!, style = TvType.Body, color = WmmColors.TextSoft)
                        }
                        val (made, rest) = recapMadeBy(recap.upTo)
                        Row(Modifier.padding(top = 8.dp).semantics(mergeDescendants = true) { }, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            Icon(WmmIcons.Ai, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.padding(top = 3.dp).size(24.dp))
                            Text(
                                buildAnnotatedString {
                                    withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = WmmColors.TextSoft)) { append(made) }
                                    append(" ")
                                    append(rest)
                                },
                                style = TvType.Caption,
                                color = TvPalette.Muted,
                            )
                        }
                    }
                }
            }
            val failed = state.error != null || recap?.state == RecapState.Failed
            Row(Modifier.padding(top = 8.dp).readingButtons(reading), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
                TvButton(recapResume(season, episode), onResume, Modifier.focusRequester(resume), style = TvButtonStyle.Primary, growFrom = TransformOrigin(0f, 0.5f))
                if (failed) TvButton(RECAP_TRY_AGAIN, onRetry)
                TvButton("Close", onClose)
            }
        }
        LaunchedEffect(Unit) {
            withFrameNanos { }
            resume.tryFocus()
        }
    }
}

/** The lines where the story will be while it is made. */
private val RecapWait = listOf(listOf(0.96f, 0.88f, 0.92f, 0.6f))

@Composable
private fun Failed(title: String, body: String) {
    Column(Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }, verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(title, style = TvType.BodyStrong, color = WmmColors.Text)
        Text(body, style = TvType.Body, color = WmmColors.TextSoft)
    }
}
