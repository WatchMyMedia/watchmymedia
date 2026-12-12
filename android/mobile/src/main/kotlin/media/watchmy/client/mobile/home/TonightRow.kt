package media.watchmy.client.mobile.home

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.FlingBehavior
import androidx.compose.foundation.gestures.ScrollableDefaults
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import media.watchmy.client.mobile.components.FilledButton
import media.watchmy.client.mobile.components.TonalButton
import media.watchmy.client.mobile.components.WideCard
import media.watchmy.client.mobile.components.watchToggle
import media.watchmy.client.mobile.components.withWatchlist
import media.watchmy.client.mobile.requests.RequestSheet
import media.watchmy.client.mobile.requests.RequestableRow
import media.watchmy.client.mobile.requests.StateChip
import media.watchmy.client.mobile.rows.RowActions
import media.watchmy.client.ui.open
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.ImageSize
import media.watchmy.client.model.ItemKind
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.RequestableState
import media.watchmy.client.model.Requestable
import media.watchmy.client.model.ScreenRow
import media.watchmy.client.model.TONIGHT
import media.watchmy.client.model.TONIGHT_NOT_NOW
import media.watchmy.client.model.TONIGHT_TURN_ON
import media.watchmy.client.model.TonightState
import media.watchmy.client.model.WORTH_ASKING_FOOT
import media.watchmy.client.model.WORTH_ASKING_NOTE
import media.watchmy.client.model.WORTH_ASKING_TITLE
import media.watchmy.client.ui.imageFor
import media.watchmy.client.model.tonightMadeBy
import media.watchmy.client.model.tonightNote
import media.watchmy.client.model.tonightOffer
import media.watchmy.client.model.watchTarget
import media.watchmy.client.presentation.home.TonightViewModel
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

private val Title = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 18.sp, color = WmmColors.Text)
private val Small = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 13.sp, color = WmmColors.TextMuted)
private val Why = TextStyle(fontFamily = Inter, fontSize = 13.sp, lineHeight = 18.sp, color = WmmColors.Accent.copy(alpha = 0.85f))
private val Foot = TextStyle(fontFamily = Inter, fontSize = 12.sp, lineHeight = 17.sp, color = WmmColors.TextMuted)

/**
 * Tonight, one of Home's rows, in the rows' own shape: its heading with
 * when the picks are for, a card for each pick whose words are the reason
 * it was picked, and how they were made; then Worth asking for, the titles
 * the library lacks. Stale picks say today's couldn't be made. While the
 * person hasn't answered, the row is the offer instead: what turning it on
 * sends, and to whom, with Turn on Tonight and Not now. [onAnswered] reads
 * Home again once the server has the answer.
 */
@Composable
internal fun TonightRow(
    row: ScreenRow,
    library: LibraryRepository,
    tablet: Boolean,
    actions: RowActions,
    onAnswered: () -> Unit,
    modifier: Modifier = Modifier,
    edge: Dp = if (tablet) 24.dp else 16.dp,
    state: LazyListState = rememberLazyListState(),
    flingBehavior: FlingBehavior = ScrollableDefaults.flingBehavior(),
    counter: String? = null,
) {
    val t = row.tonight ?: return
    val services = LocalAppServices.current
    val vm = viewModel(key = "tonight") { TonightViewModel(services.ai, services.requests) }
    val answer by vm.state.collectAsStateWithLifecycle()
    val now = remember(t) { System.currentTimeMillis() }
    Column(modifier, verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(Modifier.fillMaxWidth().padding(horizontal = edge), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.Bottom) {
            Text(row.title.ifBlank { TONIGHT }, style = Title, modifier = Modifier.alignByBaseline().semantics { heading() })
            Text(tonightNote(t, now), style = Small, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false).alignByBaseline())
            if (counter != null) Text("· $counter", style = Small, maxLines = 1, modifier = Modifier.alignByBaseline())
        }
        if (t.state == TonightState.Offer) {
            val status by vm.status.collectAsStateWithLifecycle()
            val (title, body) = tonightOffer(status, t)
            Column(
                Modifier.padding(horizontal = edge).fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(WmmColors.Surface)
                    .border(1.dp, WmmColors.Line, RoundedCornerShape(14.dp)).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(title, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 16.sp, lineHeight = 22.sp, color = WmmColors.Text))
                Text(body, style = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 20.sp, color = WmmColors.TextSoft))
                answer.error?.let { Text(it, style = Foot.copy(color = WmmColors.Error)) }
                Row(Modifier.padding(top = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FilledButton(TONIGHT_TURN_ON, { vm.answer(true, onAnswered) }, busy = answer.answering == true, enabled = answer.answering == null)
                    TonalButton(TONIGHT_NOT_NOW, { vm.answer(false, onAnswered) }, busy = answer.answering == false, enabled = answer.answering == null)
                }
            }
            return@Column
        }
        LazyRow(state = state, flingBehavior = flingBehavior, contentPadding = PaddingValues(horizontal = edge), horizontalArrangement = Arrangement.spacedBy(if (tablet) 16.dp else 12.dp)) {
            itemsIndexed(row.items, key = { _, it -> "${it.where.serverId}${it.kind}${it.id}" }) { _, item -> PickCard(item, library, tablet, actions) }
        }
        val (made, rest) = tonightMadeBy(t)
        Text(
            buildAnnotatedString {
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = WmmColors.TextSoft)) { append(made) }
                append(" ")
                append(rest)
            },
            style = Foot,
            modifier = Modifier.padding(horizontal = edge),
        )
        if (t.requestable.isNotEmpty()) WorthAskingFor(t.requestable.map { it.reason to it.title }, edge, vm)
    }
}

/** A pick: its picture and title, and the reason it was picked as its words. */
@Composable
private fun PickCard(item: BrowseItem, library: LibraryRepository, tablet: Boolean, actions: RowActions) {
    Column(Modifier.width(if (tablet) 260.dp else 232.dp)) {
        WideCard(
            title = item.title,
            subtitle = listOfNotNull(item.year?.toString(), if (item.kind == ItemKind.Movie) "Movie" else "Show").joinToString(" · "),
            imageUrl = library.imageFor(item.where, item.backdropPath ?: item.posterPath, ImageSize.W780),
            seed = item.title,
            width = if (tablet) 260.dp else 232.dp,
            onClick = { item.open(actions.onOpenShow, actions.onOpenMovie, actions.onPlay, actions.onNotMatched, actions.onOpenEpisode) },
            actions = listOfNotNull(item.watchTarget()?.let { t -> watchToggle(item.watched) { actions.onSetWatched(t, it) } }).withWatchlist(item),
        )
        item.reason?.let { Text(it, style = Why, maxLines = 3, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 4.dp)) }
    }
}

/** Worth asking for: titles the library lacks, each with its reason, and Request. */
@Composable
private fun WorthAskingFor(titles: List<Pair<String, Requestable>>, edge: Dp, vm: TonightViewModel) {
    LaunchedEffect(Unit) { vm.loadOptions() }
    val options by vm.options.collectAsStateWithLifecycle()
    var asking by rememberSaveable { mutableStateOf<Long?>(null) }
    var sent by remember { mutableStateOf(setOf<Long>()) }
    Column(Modifier.padding(top = 10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Row(Modifier.fillMaxWidth().padding(horizontal = edge), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.Bottom) {
            Text(WORTH_ASKING_TITLE, style = Title, modifier = Modifier.alignByBaseline().semantics { heading() })
            Text(WORTH_ASKING_NOTE, style = Small, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false).alignByBaseline())
        }
        titles.forEach { (reason, item) ->
            val state = if (item.tmdbId in sent) RequestableState.Requested else item.state
            Column {
                RequestableRow(item, onClick = null, sidePadding = edge) {
                    when (state) {
                        RequestableState.Requestable -> if (options.canRequest(item.mediaType)) TonalButton("Request", { asking = item.tmdbId }, compact = true)
                        RequestableState.Requested -> StateChip("Requested", WmmIcons.Clock, gold = false)
                        RequestableState.Downloading -> StateChip("Downloading", WmmIcons.Download, gold = true)
                        RequestableState.Available -> StateChip("In your library", WmmIcons.Done, gold = true)
                    }
                }
                Text(reason, style = Why, modifier = Modifier.padding(horizontal = edge).padding(bottom = 6.dp))
            }
        }
        Text(WORTH_ASKING_FOOT, style = Foot, modifier = Modifier.padding(horizontal = edge))
    }
    titles.firstOrNull { it.second.tmdbId == asking }?.second?.let { item ->
        RequestSheet(subject = item, options = options, onSent = { asking = null; sent = sent + item.tmdbId }, onDismiss = { asking = null })
    }
}
