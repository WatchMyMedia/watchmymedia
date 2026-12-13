package media.watchmy.client.tv.search

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.remember
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import media.watchmy.client.model.ASK_AGAIN
import media.watchmy.client.model.ASK_IN_LIBRARY
import media.watchmy.client.model.ASK_MADE_BY
import media.watchmy.client.model.ASK_MADE_BY_TV
import media.watchmy.client.model.ASK_NOT_IN_LIBRARY
import media.watchmy.client.model.ASK_NOT_IN_LIBRARY_NOTE
import media.watchmy.client.model.ASK_READING
import media.watchmy.client.model.ASK_READ_AS
import media.watchmy.client.model.ASK_SEARCH_TITLES
import media.watchmy.client.model.ASK_TYPING_SENDS_NOTHING
import media.watchmy.client.model.AskAnswer
import media.watchmy.client.model.AskOutcome
import media.watchmy.client.model.AskPart
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.ImageSize
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.Requestable
import media.watchmy.client.model.askNothing
import media.watchmy.client.model.askPartWords
import media.watchmy.client.model.askResultsNote
import media.watchmy.client.model.askRowNoteTv
import media.watchmy.client.model.askRowTitle
import media.watchmy.client.model.askUnclear
import media.watchmy.client.model.canRemovePart
import media.watchmy.client.presentation.Load
import media.watchmy.client.presentation.search.AskViewModel
import media.watchmy.client.tv.components.CardRow
import media.watchmy.client.tv.components.ContentEnd
import media.watchmy.client.tv.components.ContentStart
import media.watchmy.client.tv.components.FocusMemory
import media.watchmy.client.tv.components.MediaCard
import media.watchmy.client.tv.components.PanelRow
import media.watchmy.client.tv.components.SafeY
import media.watchmy.client.tv.components.SectionHeader
import media.watchmy.client.tv.components.TitleMarks
import media.watchmy.client.tv.components.TvAiWaiting
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvChip
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.focusMemory
import media.watchmy.client.tv.components.tryFocus
import media.watchmy.client.tv.library.gridFacts
import media.watchmy.client.tv.watchlists.holdFor
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

/** What Search's Ask calls: asking, taking a filter off, asking again. */
internal interface AskCalls {
    fun ask()
    fun remove(part: String)
    fun askAgain()
}

/** [AskViewModel] as Search's calls, so the parts take no ViewModel. */
internal fun AskViewModel.calls(): AskCalls = object : AskCalls {
    override fun ask() = this@calls.ask()
    override fun remove(part: String) = this@calls.remove(part)
    override fun askAgain() = this@calls.askAgain()
}

/**
 * Over the results while the words read as a question: Ask, which sends
 * them and says to whom, and Search titles for these words, which goes on to
 * the plain matches below. [entry] is where ▶ from the microphone lands.
 */
@Composable
internal fun AskOffer(typed: String, provider: String?, calls: AskCalls, onSearch: () -> Unit, entry: FocusRequester, inset: Dp) {
    Column(Modifier.padding(start = inset - 24.dp, end = ContentEnd, bottom = 8.dp).widthIn(max = 1000.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        PanelRow(askRowTitle(typed), calls::ask, Modifier.focusRequester(entry), description = askRowNoteTv(provider), icon = WmmIcons.Ai, iconTint = WmmColors.Accent)
        PanelRow(ASK_SEARCH_TITLES, onSearch, description = ASK_TYPING_SENDS_NOTHING, icon = WmmIcons.Search, iconTint = TvPalette.Muted)
    }
}

/** Two short lines where the titles will be while the words are read. */
private val AskWait = listOf(listOf(0.46f, 0.38f))

/**
 * An answer, in the results' place: the filters the words were read as,
 * each taken off with OK, then the titles in the library that fit, and
 * those it lacks with Request. Nothing fitting says what would; words it
 * couldn't read give plain title matches, with Ask again. On arrival focus
 * goes to the first title, else the first filter, else Ask again.
 */
@Composable
internal fun AskAnswerResults(
    state: AskViewModel.State,
    library: LibraryRepository,
    memory: FocusMemory,
    calls: AskCalls,
    onOpen: (BrowseItem) -> Unit,
    onRequest: (Requestable) -> Unit,
    inset: Dp,
    notInLibraryCard: @Composable (Requestable, () -> Unit) -> Unit,
) {
    val first = remember { FocusRequester() }
    val chips = remember { ChipsFocus() }
    val answer = state.answer ?: return
    FollowRemovedChip(chips, (answer as? Load.Ready)?.data?.parts.orEmpty().map(::chipKey), first)
    LazyColumn(
        Modifier.fillMaxSize().padding(start = ContentStart - inset),
        state = rememberLazyListState(),
        contentPadding = PaddingValues(top = SafeY, bottom = 60.dp),
        verticalArrangement = Arrangement.spacedBy(24.dp),
    ) {
        when (answer) {
            Load.Loading -> item("asking") {
                TvAiWaiting(ASK_READING, AskWait, key = state.question, modifier = Modifier.padding(start = inset, end = ContentEnd).widthIn(max = 900.dp))
            }
            is Load.Failed -> item("failed") {
                Column(Modifier.padding(start = inset, end = ContentEnd).widthIn(max = 900.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                    Text("Couldn’t ask", style = TvType.CardTitle, color = WmmColors.Text)
                    Text(answer.message, style = TvType.Body, color = WmmColors.TextSoft, modifier = Modifier.semantics { liveRegion = LiveRegionMode.Assertive })
                    TvButton(ASK_AGAIN, calls::askAgain, Modifier.focusRequester(first))
                }
            }
            is Load.Ready -> answered(answer.data, state, library, memory, calls, onOpen, onRequest, inset, first, chips, notInLibraryCard)
        }
    }
    LaunchedEffect(answer is Load.Ready, answer is Load.Failed) {
        if (answer is Load.Loading) return@LaunchedEffect
        withFrameNanos { }
        first.tryFocus()
    }
}

private fun androidx.compose.foundation.lazy.LazyListScope.answered(
    a: AskAnswer,
    state: AskViewModel.State,
    library: LibraryRepository,
    memory: FocusMemory,
    calls: AskCalls,
    onOpen: (BrowseItem) -> Unit,
    onRequest: (Requestable) -> Unit,
    inset: Dp,
    first: FocusRequester,
    chips: ChipsFocus,
    notInLibraryCard: @Composable (Requestable, () -> Unit) -> Unit,
) {
    // Focus starts on the first title; with none, the first filter, else Ask again.
    val firstOnTitles = a.items.isNotEmpty()
    if (a.parts.isNotEmpty()) item("readAs") {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(ASK_READ_AS.uppercase(), style = TvType.Group, color = TvPalette.Muted, modifier = Modifier.padding(start = inset))
            LazyRow(contentPadding = PaddingValues(start = inset, end = ContentEnd), horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                itemsIndexed(a.parts, key = { _, p -> chipKey(p) }) { i, p ->
                    FilterChipTv(p, state.removing, calls, Modifier.chipFocus(chips, chipKey(p)).then(if (i == 0 && !firstOnTitles) Modifier.focusRequester(first) else Modifier))
                }
            }
            state.removeError?.let { Text(it, style = TvType.Second, color = WmmColors.Warn, modifier = Modifier.padding(start = inset)) }
            Text(
                buildAnnotatedString {
                    withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = WmmColors.TextSoft)) { append(ASK_MADE_BY) }
                    append(" ")
                    append(ASK_MADE_BY_TV)
                },
                style = TvType.Caption,
                color = TvPalette.Muted,
                modifier = Modifier.padding(start = inset, end = ContentEnd).widthIn(max = 1000.dp),
            )
        }
    }
    when (a.outcome) {
        AskOutcome.Nothing -> item("nothing") {
            val nothing = askNothing(a)
            Column(Modifier.padding(start = inset, end = ContentEnd).widthIn(max = 1000.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(nothing.title, style = TvType.CardTitle, color = WmmColors.Text)
                Text(nothing.body, style = TvType.Body, color = WmmColors.TextSoft)
                Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                    nothing.offers.forEachIndexed { i, (part, words) ->
                        TvButton("Without " + words.substringBefore(" · ").lowercase(), { calls.remove(part) }, if (i == 0 && a.parts.isEmpty()) Modifier.focusRequester(first) else Modifier)
                    }
                }
            }
        }
        AskOutcome.Unclear -> item("unclear") {
            val (title, body) = askUnclear(a.failure)
            Column(Modifier.padding(start = inset, end = ContentEnd).widthIn(max = 1000.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(title, style = TvType.CardTitle, color = WmmColors.Text)
                Text(body, style = TvType.Body, color = WmmColors.TextSoft)
                TvButton(ASK_AGAIN, calls::askAgain, if (!firstOnTitles && a.parts.isEmpty()) Modifier.focusRequester(first) else Modifier)
            }
        }
        AskOutcome.Results -> Unit
    }
    if (a.items.isNotEmpty()) item("inLibrary") {
        Column {
            SectionHeader(ASK_IN_LIBRARY, small = if (a.outcome == AskOutcome.Results) askResultsNote(a) else null, start = inset)
            CardRow(start = inset) {
                itemsIndexed(a.items, key = { _, it -> "ask${it.kind}:${it.id}" }) { i, item ->
                    MediaCard(
                        title = item.title,
                        subtitle = item.gridFacts().joinToString(" · ") { it.text },
                        imageUrl = library.imageUrl(item.posterPath, ImageSize.W342),
                        artWidth = 200.dp,
                        artHeight = 300.dp,
                        onClick = { onOpen(item) },
                        onLongClick = holdFor(item, null),
                        modifier = Modifier.focusMemory(memory, "ask:${item.kind}:${item.id}").then(if (i == 0) Modifier.focusRequester(first) else Modifier),
                    ) { TitleMarks(item) }
                }
            }
        }
    }
    if (a.requestable.isNotEmpty()) item("askNotIn") {
        Column {
            SectionHeader(ASK_NOT_IN_LIBRARY, small = ASK_NOT_IN_LIBRARY_NOTE, start = inset)
            CardRow(start = inset) {
                items(a.requestable, key = { "askR${it.mediaType}${it.tmdbId}" }) { r -> notInLibraryCard(r) { onRequest(r) } }
            }
        }
    }
}

private fun chipKey(p: AskPart) = p.part + p.value

/**
 * Where focus goes when OK takes the focused filter off: its chip leaves
 * with focus on it, and the window gave focus to the search box. The chip
 * now in its place takes it, else the one before, else the first title.
 * Worked out from the chips as they were last composed, and moved in a
 * SideEffect of the composition that removed it, before the window acts.
 */
@Stable
internal class ChipsFocus {
    private val requesters = mutableMapOf<String, FocusRequester>()
    var shown = emptyList<String>()
    var focused: String? = null

    fun requester(key: String): FocusRequester = requesters.getOrPut(key) { FocusRequester() }

    fun focusChanged(key: String, isFocused: Boolean) {
        if (isFocused) focused = key else if (focused == key) focused = null
    }
}

/** Moves focus on from a filter that OK took off ([ChipsFocus]); [keys] are the chips now shown. */
@Composable
private fun FollowRemovedChip(chips: ChipsFocus, keys: List<String>, fallback: FocusRequester) {
    val gone = chips.focused?.takeIf { it !in keys }
    if (gone != null) {
        val at = chips.shown.indexOf(gone)
        SideEffect {
            chips.focused = null
            val next = keys.getOrNull(at) ?: keys.lastOrNull()
            if (next?.let { chips.requester(it).tryFocus() } != true) fallback.tryFocus()
        }
    }
    chips.shown = keys
}

private fun Modifier.chipFocus(chips: ChipsFocus, key: String): Modifier =
    focusRequester(chips.requester(key)).onFocusChanged { chips.focusChanged(key, it.isFocused) }

/** A filter the words were read as: its kind and value, and × when OK takes it off. */
@Composable
private fun FilterChipTv(p: AskPart, removing: String?, calls: AskCalls, modifier: Modifier = Modifier) {
    val removable = canRemovePart(p.part)
    val words = askPartWords(p)
    TvChip(
        text = if (removing == p.part) "Taking off…" else words,
        selected = false,
        onClick = { if (removable && removing == null) calls.remove(p.part) },
        modifier = modifier.semantics { contentDescription = if (removable) "Remove: $words" else words },
        trailingIcon = if (removable) WmmIcons.Close else null,
        role = Role.Button,
    )
}
