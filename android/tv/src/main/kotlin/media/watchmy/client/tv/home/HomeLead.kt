package media.watchmy.client.tv.home

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.DeepLink
import media.watchmy.client.model.Hero
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.ImageSize
import media.watchmy.client.model.HomeTitle
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.MORE_TO_WATCH
import media.watchmy.client.model.MoreToWatch
import media.watchmy.client.model.REMOVE_FROM_CONTINUE
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.ScreenRow
import media.watchmy.client.model.episodeCards
import media.watchmy.client.model.homeTitle
import media.watchmy.client.model.line
import media.watchmy.client.model.playRequest
import media.watchmy.client.model.playLabel
import media.watchmy.client.tv.components.CardRow
import media.watchmy.client.tv.components.ContentStart
import media.watchmy.client.tv.components.FocusMemory
import media.watchmy.client.tv.components.SafeY
import media.watchmy.client.tv.components.SectionHeader
import media.watchmy.client.tv.components.WideCardWidth
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvButtonStyle
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.focusMemory
import media.watchmy.client.tv.components.rememberNow
import media.watchmy.client.tv.live.TvOnNowCard
import media.watchmy.client.tv.rows.OnFocusItem
import media.watchmy.client.tv.rows.RowCard
import media.watchmy.client.tv.rows.StripCard
import media.watchmy.client.tv.rows.TvRowActions
import media.watchmy.client.tv.rows.rowCard
import media.watchmy.client.ui.InPlace
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.imageFor
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.ui.components.rememberLiveClockFormat
import media.watchmy.client.ui.components.rememberLiveNow

/**
 * What Home's first screen leads with, on its own, before the rows: the
 * title the person is most likely to go back to, from Continue watching
 * (the server orders that row by it), or the server's pick when nothing is
 * in progress. Every app leads Home this way.
 */
@Immutable
internal sealed interface HomeLead {
    /** The focus key of the main button, where Home's focus starts. */
    val key: String

    /** What it is of, which More to watch leaves out. */
    val title: HomeTitle

    data class Resume(val item: ContinueItem) : HomeLead {
        override val key: String get() = LEAD_RESUME
        override val title: HomeTitle get() = item.homeTitle
    }

    data class Pick(val hero: Hero) : HomeLead {
        override val key: String get() = if (hero.fileId != null) "hero:play" else "hero:open"
        override val title: HomeTitle get() = hero.homeTitle
    }
}

internal const val LEAD_RESUME = "lead:resume"
internal const val LEAD_OPEN = "lead:open"
internal const val LEAD_REMOVE = "lead:remove"

/** Home's lead and the rows that follow it ([homeLead]). */
@Immutable
internal data class LeadAndRows(val lead: HomeLead?, val rows: List<ScreenRow>)

/**
 * The lead for arranged Home's [rows] (those drawn): Continue watching's
 * first title, wherever the person put that row, which then leaves the row
 * (and the row goes when it held only that one); else [hero], the server's
 * pick; else nothing, and Home opens on its first row.
 */
internal fun homeLead(hero: Hero?, rows: List<ScreenRow>): LeadAndRows {
    val continuing = rows.firstOrNull { it.style == RowStyle.Continue && it.continueItems.isNotEmpty() }
        ?: return LeadAndRows(hero?.let(HomeLead::Pick), rows)
    val rest = continuing.continueItems.drop(1)
    val after = if (rest.isEmpty()) rows.filterNot { it === continuing } else rows.map { if (it === continuing) it.copy(continueItems = rest) else it }
    return LeadAndRows(HomeLead.Resume(continuing.continueItems.first()), after)
}

/** The lead for Home from servers without rows: Continue watching's first title, else the server's pick. */
internal fun HomeData.fixedLead(): HomeLead? = continueWatching.firstOrNull()?.let(HomeLead::Resume) ?: hero?.let(HomeLead::Pick)

/** Where the lead's words start from the top over More to watch: under the clock. */
private val LeadColumnTop = SafeY + 36.dp

/** Where they start on their own, with no More to watch: in the middle of the screen, the next row's name below. */
internal val LeadTop = 286.dp

/** Where More to watch starts from the top, under the lead's buttons. */
private val MoreTop = 560.dp

/**
 * Home's first screen: the lead's picture filling the screen, faded from the
 * left and the bottom, and over it what the lead is ([LeadPanel]). [more] is
 * More to watch under it, over plain ground: the lead sits under the clock,
 * the picture fades into the cards by the middle of the screen, and the lead
 * says one line about itself so the cards keep their place. Without it the
 * lead stands alone in the middle of the screen, as it did before More to
 * watch. The caller draws the next row's name along the foot.
 */
@Composable
internal fun LeadScreen(
    lead: HomeLead,
    home: HomeData,
    library: LibraryRepository,
    memory: FocusMemory,
    actions: TvRowActions,
    modifier: Modifier = Modifier,
    buttons: Modifier = Modifier,
    onRemoved: () -> Unit = {},
    more: (@Composable () -> Unit)? = null,
) {
    val picture = when (lead) {
        is HomeLead.Resume -> lead.item.let { library.imageFor(it.where, it.stillPath ?: it.backdropPath, ImageSize.W1280) }
        is HomeLead.Pick -> library.imageUrl(lead.hero.backdropPath, ImageSize.W1280)
    }
    val seed = when (lead) {
        is HomeLead.Resume -> lead.item.title
        is HomeLead.Pick -> lead.hero.title
    }
    Box(modifier.fillMaxSize()) {
        RowBackdrop(picture, seed)
        if (more != null) Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0.26f to Color.Transparent, 0.46f to WmmColors.Ground.copy(alpha = 0.86f), 0.58f to WmmColors.Ground)))
        LeadPanel(lead, home, memory, actions, Modifier.padding(start = ContentStart, top = if (more != null) LeadColumnTop else LeadTop).width(1100.dp), buttons, onRemoved, short = more != null)
        if (more != null) Box(Modifier.padding(top = MoreTop)) { more() }
    }
}

/** A card's focus key in More to watch: `strip:<row id>:<card key>`, so focus comes back to it in its place. */
internal val MoreToWatch.focusKey: String get() = "strip:${row.id}:$key"

/**
 * More to watch: a card from each of Home's rows ([moreToWatch]), each as
 * its row draws it and doing what it does there, OK and Hold OK alike, with
 * its row's name on its picture and its own line under its title, since the
 * lead above stays as it is. Live TV's card is its first [channels] (those
 * available). It doesn't poll the channels (`ShowsLiveChannels`): the list
 * is asked again when a programme ends, which is when the card would change.
 * [onFocusCard] hears the focus key of the card that takes focus.
 */
@Composable
internal fun MoreToWatchStrip(
    cards: List<MoreToWatch>,
    channels: List<LiveChannel>,
    liveListings: Boolean,
    library: LibraryRepository,
    memory: FocusMemory,
    actions: TvRowActions,
    onWatchLive: (LiveChannel) -> Unit,
    onFocusCard: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val now = rememberLiveNow()
    val format = rememberLiveClockFormat()
    val onFocusItem: OnFocusItem = remember(onFocusCard) { { _, key -> onFocusCard(key) } }
    Column(modifier) {
        SectionHeader(MORE_TO_WATCH, modifier = Modifier.semantics(mergeDescendants = true) { heading() })
        CardRow(Modifier.semantics { contentDescription = MORE_TO_WATCH }) {
            itemsIndexed(cards, key = { _, card -> card.focusKey }) { i, card ->
                val focus = Modifier.rowCard(memory, card.focusKey, i, onFocusItem)
                if (card.row.style == RowStyle.Live) {
                    channels.firstOrNull()?.let { channel ->
                        TvOnNowCard(channel, now, { onWatchLive(channel) }, focus.width(WideCardWidth), strip = StripCard(card.label(liveListings), live = true))
                    }
                } else {
                    RowCard(card.row, card.index, library, actions, focus, strip = StripCard(card.label(liveListings), card.line(now, format)))
                }
            }
        }
    }
}

/**
 * The lead's words and buttons. Resuming: "Continue watching", the title,
 * the episode, "29 min left · ends 8:41 PM", how far in, two lines about
 * it, then Resume, Go to episode (or Go to movie) and, where the server
 * can, Remove from Continue watching. The server's pick: its kicker, title,
 * facts and two lines, then Play and Go to episode, Go to show or Go to movie.
 */
@Composable
internal fun LeadPanel(
    lead: HomeLead,
    home: HomeData,
    memory: FocusMemory,
    actions: TvRowActions,
    modifier: Modifier = Modifier,
    buttons: Modifier = Modifier,
    onRemoved: () -> Unit = {},
    /** Over More to watch: the short panel ([HomeFocusPanel]), its buttons a little closer. */
    short: Boolean = false,
) {
    Column(modifier) {
        when (lead) {
            is HomeLead.Resume -> ResumeLead(lead.item, memory, actions, onRemoved, buttons, short)
            is HomeLead.Pick -> PickLead(lead.hero, home, memory, actions, buttons, short)
        }
    }
}

/** [modifier] is the buttons' row's, which takes the page's ▲ ▼. */
@Composable
private fun ResumeLead(item: ContinueItem, memory: FocusMemory, actions: TvRowActions, onRemoved: () -> Unit, modifier: Modifier = Modifier, short: Boolean = false) {
    val now by rememberNow()
    val format = rememberLiveClockFormat()
    val focus = remember(item, now, format) { continueFocus(item, now, format) }
    var removeFocused by remember { mutableStateOf(false) }
    HomeFocusPanel(focus, short = short)
    Row(modifier.padding(top = if (short) 30.dp else 36.dp), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
        TvButton(item.playLabel, { actions.onPlay(item.playRequest()) }, Modifier.focusMemory(memory, LEAD_RESUME), style = TvButtonStyle.Primary, icon = WmmIcons.Play, growFrom = TransformOrigin(0f, 0.5f))
        TvButton(if (item.movieId != null && item.showId == null) "Go to movie" else "Go to episode", { item.openLeadPage(actions) }, Modifier.focusMemory(memory, LEAD_OPEN))
        actions.onHideContinue?.let { hide ->
            TvButton(
                REMOVE_FROM_CONTINUE,
                {
                    hide(item)
                    onRemoved()
                },
                Modifier.focusMemory(memory, LEAD_REMOVE).onFocusChanged { removeFocused = it.isFocused },
            )
        }
    }
    // What Remove does, while it has the focus: the place is kept (or, for the next episode of a show,
    // the show stays off the row until one of its episodes is played), and the next title takes the card.
    // Nothing is below it, so nothing moves as it comes and goes.
    if (removeFocused) Text(if (item.next) LEAD_REMOVE_NEXT_NOTE else LEAD_REMOVE_NOTE, style = TvType.Second, color = TvPalette.Muted, maxLines = 1, modifier = Modifier.padding(top = if (short) 14.dp else 18.dp))
}

/** What Remove from Continue watching does, under the buttons while it has the focus. */
internal const val LEAD_REMOVE_NOTE = "Your place in it is kept. The next title you were watching takes this card."

/** The same for the next episode of a show, whose show stays off Continue watching until one of its episodes is played. */
internal const val LEAD_REMOVE_NEXT_NOTE = "Playing an episode brings it back. The next title takes this card."

/** [modifier] is the buttons' row's, as [ResumeLead]'s. */
@Composable
private fun PickLead(hero: Hero, home: HomeData, memory: FocusMemory, actions: TvRowActions, modifier: Modifier = Modifier, short: Boolean = false) {
    val focus = remember(hero) {
        HomeFocus(
            kicker = hero.kicker,
            title = hero.title,
            facts = listOfNotNull(hero.facts.takeIf { it.isNotBlank() }?.let(::HomeFact), hero.contentRating?.let { HomeFact(it, HomeFact.Kind.Tag) }),
            overview = hero.overview,
        )
    }
    HomeFocusPanel(focus, short = short)
    Row(modifier.padding(top = if (short) 30.dp else 36.dp), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
        val play = hero.playRequest(home.episodeCards)
        if (play != null) {
            TvButton("Play", { actions.onPlay(play) }, Modifier.focusMemory(memory, "hero:play"), style = TvButtonStyle.Primary, icon = WmmIcons.Play, growFrom = TransformOrigin(0f, 0.5f))
        }
        // An episode's season comes from its card on Home; without one the hero goes to the show.
        val episode = hero.episodeId?.takeIf { hero.kind == Hero.Kind.Episode }?.let { id -> home.episodeCards.firstOrNull { it.episodeId == id } }
        val open: (() -> Unit)? = when {
            episode != null -> { { actions.onOpenEpisode(episode.showId, episode.season, episode.episodeId) } }
            hero.showId != null -> { { actions.onOpenShow(hero.showId!!) } }
            hero.movieId != null -> { { actions.onOpenMovie(hero.movieId!!) } }
            else -> null
        }
        if (open != null) {
            TvButton(
                when {
                    episode != null -> "Go to episode"
                    hero.kind == Hero.Kind.Movie -> "Go to movie"
                    else -> "Go to show"
                },
                open,
                Modifier.focusMemory(memory, "hero:open"),
                style = if (play == null) TvButtonStyle.Primary else TvButtonStyle.Ghost,
                growFrom = if (play == null) TransformOrigin(0f, 0.5f) else TransformOrigin.Center,
            )
        }
    }
}

/** The lead's page: the episode on its show's page, or the movie's, from the server it is on. */
private fun ContinueItem.openLeadPage(actions: TvRowActions) {
    val show = showId
    val movie = movieId
    val page = when {
        show != null -> DeepLink.Show(show, season, episodeId)
        movie != null -> DeepLink.Movie(movie)
        else -> return
    }
    if (InPlace.open(where.serverId, page)) return
    val s = season
    val e = episodeId
    when {
        show != null && s != null && e != null -> actions.onOpenEpisode(show, s, e)
        show != null -> actions.onOpenShow(show)
        movie != null -> actions.onOpenMovie(movie)
    }
}
