package media.watchmy.client.mobile.search

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import media.watchmy.client.mobile.components.AiWaiting
import media.watchmy.client.mobile.components.TonalButton
import media.watchmy.client.model.ASK_AGAIN
import media.watchmy.client.model.ASK_IN_LIBRARY
import media.watchmy.client.model.ASK_MADE_BY
import media.watchmy.client.model.ASK_MADE_BY_PHONE
import media.watchmy.client.model.ASK_NOT_IN_LIBRARY
import media.watchmy.client.model.ASK_NOT_IN_LIBRARY_NOTE
import media.watchmy.client.model.ASK_READING
import media.watchmy.client.model.ASK_READ_AS
import media.watchmy.client.model.ASK_TYPING_SENDS_NOTHING
import media.watchmy.client.model.AskAnswer
import media.watchmy.client.model.AskOutcome
import media.watchmy.client.model.AskPart
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.Requestable
import media.watchmy.client.model.askNothing
import media.watchmy.client.model.askPartWords
import media.watchmy.client.model.askResultsNote
import media.watchmy.client.model.askRowNote
import media.watchmy.client.model.askRowTitle
import media.watchmy.client.model.askUnclear
import media.watchmy.client.model.canRemovePart
import media.watchmy.client.presentation.Load
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

private val Title = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 18.sp, color = WmmColors.Text)
private val Body = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 20.sp, color = WmmColors.TextSoft)
private val Note = TextStyle(fontFamily = Inter, fontSize = 13.sp, lineHeight = 18.sp, color = WmmColors.TextMuted)

/** Two short lines where the titles will be while the words are read. */
private val AskWait = listOf(listOf(0.46f, 0.38f))

/**
 * Ask, over the title results, once the words typed read as a question:
 * "Ask: short comedies from the 90s I haven’t seen", whose service the
 * words go to, and that typing sends nothing. A tap asks.
 */
@Composable
internal fun AskRow(typed: String, provider: String?, onAsk: () -> Unit, modifier: Modifier = Modifier) {
    Column(modifier) {
        Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(WmmColors.Surface).border(1.dp, WmmColors.Accent.copy(alpha = 0.45f), RoundedCornerShape(14.dp))
                .clickable(role = Role.Button, onClick = onAsk).padding(horizontal = 14.dp, vertical = 12.dp)
                .semantics(mergeDescendants = true) { },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Icon(WmmIcons.Ai, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.size(22.dp))
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(askRowTitle(typed), style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, lineHeight = 20.sp, color = WmmColors.Text), maxLines = 3, overflow = TextOverflow.Ellipsis)
                Text(askRowNote(provider), style = Note)
            }
        }
        Text(ASK_TYPING_SENDS_NOTHING, style = Note.copy(fontSize = 12.sp, color = WmmColors.TextFaint), modifier = Modifier.padding(start = 4.dp, top = 6.dp))
    }
}

/**
 * An answer, in Search's place: the words asked, the filters they were read
 * as (each taken off with a tap, which reads the titles again without a
 * model), then the library's titles that fit and what may be requested; or
 * what would fit with a filter off; or why the words couldn't be read, over
 * plain title matches. Asking, and a call that failed, are drawn here too.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun AskAnswerContent(
    question: String,
    answer: Load<AskAnswer>,
    removing: String?,
    removeError: String?,
    onRemove: (String) -> Unit,
    onAskAgain: () -> Unit,
    poster: @Composable (BrowseItem) -> Unit,
    requestRow: @Composable (Requestable) -> Unit,
    tablet: Boolean,
    grid: LazyGridState,
    posterMinimum: Dp,
    modifier: Modifier = Modifier,
) {
    val side = if (tablet) 24.dp else 16.dp
    when (answer) {
        Load.Loading -> Column(modifier.fillMaxSize().padding(horizontal = side, vertical = 16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text("“$question”", style = Title)
            AiWaiting(ASK_READING, AskWait, key = question, modifier = Modifier.widthIn(max = 520.dp).padding(top = 4.dp))
        }
        is Load.Failed -> Column(modifier.fillMaxSize().padding(horizontal = side, vertical = 16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text("“$question”", style = Title)
            Panel {
                Text("Couldn’t ask", style = Title.copy(fontSize = 16.sp), modifier = Modifier.semantics { heading() })
                Text(answer.message, style = Body, modifier = Modifier.semantics { liveRegion = LiveRegionMode.Assertive })
                TonalButton(ASK_AGAIN, onAskAgain, Modifier.padding(top = 4.dp), compact = true)
            }
        }
        is Load.Ready -> {
            val a = answer.data
            LazyVerticalGrid(
                columns = if (tablet) GridCells.Adaptive(posterMinimum) else GridCells.Fixed(3),
                state = grid,
                modifier = modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = side, end = side, top = 8.dp, bottom = 16.dp),
                horizontalArrangement = Arrangement.spacedBy(if (tablet) 16.dp else 8.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                item(key = "askHead", span = { GridItemSpan(maxLineSpan) }, contentType = "askHead") {
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        if (a.parts.isNotEmpty()) {
                            Text(ASK_READ_AS.uppercase(), style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 11.sp, letterSpacing = 0.88.sp, color = WmmColors.TextMuted))
                            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                a.parts.forEach { p -> FilterChip(p, removing = removing == p.part, enabled = removing == null, onRemove = { onRemove(p.part) }) }
                            }
                            removeError?.let { Text(it, style = Note.copy(color = WmmColors.Error), modifier = Modifier.semantics { liveRegion = LiveRegionMode.Assertive }) }
                            Text(
                                "$ASK_MADE_BY $ASK_MADE_BY_PHONE",
                                style = Note,
                                modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(WmmColors.Surface).padding(horizontal = 12.dp, vertical = 10.dp),
                            )
                        }
                        when (a.outcome) {
                            AskOutcome.Nothing -> {
                                val nothing = askNothing(a)
                                Panel {
                                    Text(nothing.title, style = Title.copy(fontSize = 16.sp), modifier = Modifier.semantics { heading() })
                                    Text(nothing.body, style = Body)
                                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                        nothing.offers.forEach { (part, label) -> TonalButton(label, { onRemove(part) }, enabled = removing == null, compact = true) }
                                    }
                                }
                            }
                            AskOutcome.Unclear -> {
                                val (title, body) = askUnclear(a.failure)
                                Panel {
                                    Text(title, style = Title.copy(fontSize = 16.sp), modifier = Modifier.semantics { heading() })
                                    Text(body, style = Body)
                                    TonalButton(ASK_AGAIN, onAskAgain, compact = true)
                                }
                            }
                            AskOutcome.Results -> Unit
                        }
                        if (a.items.isNotEmpty()) {
                            Row(Modifier.padding(top = 6.dp).semantics(mergeDescendants = true) { heading() }, horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.Bottom) {
                                Text(ASK_IN_LIBRARY, style = Title, modifier = Modifier.alignByBaseline())
                                if (a.outcome == AskOutcome.Results) Text(askResultsNote(a), style = Note, modifier = Modifier.alignByBaseline())
                            }
                        } else if (a.outcome == AskOutcome.Unclear) {
                            Text("No titles contain “${a.question}”.", style = Note)
                        }
                    }
                }
                items(a.items, key = { "ask${it.kind}:${it.id}" }, contentType = { "poster" }) { item -> poster(item) }
                if (a.requestable.isNotEmpty()) {
                    item(key = "askNotHead", span = { GridItemSpan(maxLineSpan) }, contentType = "heading") {
                        Row(Modifier.padding(top = 8.dp).semantics(mergeDescendants = true) { heading() }, horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.Bottom) {
                            Text(ASK_NOT_IN_LIBRARY, style = Title, modifier = Modifier.alignByBaseline())
                            Text(ASK_NOT_IN_LIBRARY_NOTE, style = Note, modifier = Modifier.alignByBaseline())
                        }
                    }
                    items(a.requestable, key = { "askR${it.mediaType}${it.tmdbId}" }, span = { GridItemSpan(maxLineSpan) }, contentType = { "requestable" }) { requestRow(it) }
                }
            }
        }
    }
}

/** A filter the words were read as: its kind small, its value, and × when it can be taken off. */
@Composable
private fun FilterChip(p: AskPart, removing: Boolean, enabled: Boolean, onRemove: () -> Unit) {
    val removable = canRemovePart(p.part)
    Row(
        Modifier.heightIn(min = 36.dp).clip(CircleShape).background(WmmColors.Surface2).border(1.dp, WmmColors.Line2, CircleShape)
            .then(if (removable) Modifier.clickable(enabled = enabled, onClick = onRemove) else Modifier)
            .padding(start = 12.dp, end = if (removable) 8.dp else 12.dp)
            .clearAndSetSemantics {
                contentDescription = if (removable) "Remove: ${askPartWords(p)}" else askPartWords(p)
                if (removable) role = Role.Button
            },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (p.label.isNotBlank()) Text(p.label, style = TextStyle(fontFamily = Inter, fontSize = 11.sp, color = WmmColors.TextMuted))
        Text(p.value, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 14.sp, color = WmmColors.Text))
        if (removing) CircularProgressIndicator(Modifier.size(14.dp), color = WmmColors.TextMuted, strokeWidth = 1.5.dp)
        else if (removable) Icon(WmmIcons.Close, contentDescription = null, tint = WmmColors.TextMuted, modifier = Modifier.size(16.dp))
    }
}

@Composable
private fun Panel(content: @Composable () -> Unit) {
    Column(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(WmmColors.Surface).border(1.dp, WmmColors.Line, RoundedCornerShape(14.dp)).padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) { content() }
}
