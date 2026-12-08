package media.watchmy.client.tv.home

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.Text
import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.DeepLink
import media.watchmy.client.model.Hero
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.ImageSize
import media.watchmy.client.model.REMOVE_FROM_CONTINUE
import media.watchmy.client.model.episodeCards
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.playLabel
import media.watchmy.client.model.playRequest
import media.watchmy.client.tv.components.Backdrop
import media.watchmy.client.tv.components.ContentStart
import media.watchmy.client.tv.components.FocusMemory
import media.watchmy.client.tv.components.Kicker
import media.watchmy.client.tv.components.TextBright
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvButtonStyle
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.bringWholeIntoView
import media.watchmy.client.tv.components.focusMemory
import media.watchmy.client.tv.components.inter
import media.watchmy.client.tv.components.overflowHeight
import media.watchmy.client.tv.components.rememberNow
import media.watchmy.client.tv.rows.TvRowActions
import media.watchmy.client.ui.InPlace
import media.watchmy.client.ui.open
import media.watchmy.client.ui.imageFor
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.ui.components.rememberLiveClockFormat

/** "S03 E07 · The Long Dark · 52 min · TV-14". The picture and sound are said on the title's page, never on Home. */
@Composable
private fun HeroFacts(hero: Hero) {
    val style = inter(24.sp)
    Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
        var before = false
        if (hero.facts.isNotBlank()) {
            Text(hero.facts, style = style, color = TextBright, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
            before = true
        }
        hero.contentRating?.let {
            if (before) Text("·", style = style, color = WmmColors.TextFaint)
            Text(it, style = style, color = TextBright, maxLines = 1)
        }
    }
}

@Composable
internal fun HeroSection(
    hero: Hero,
    home: HomeData,
    library: LibraryRepository,
    memory: FocusMemory,
    onPlay: (PlayRequest) -> Unit,
    onOpenShow: (Long) -> Unit,
    onOpenMovie: (Long) -> Unit,
    onOpenEpisode: (() -> Unit)? = null,
) {
    Box(Modifier.fillMaxWidth().height(476.dp).bringWholeIntoView()) {
        // The backdrop runs on behind the first row (620 tall from the top, starting 560 in).
        Backdrop(
            url = library.imageUrl(hero.backdropPath, ImageSize.W1280),
            seed = hero.title,
            modifier = Modifier
                .offset(x = 560.dp)
                .width(1360.dp)
                .overflowHeight(620.dp, reported = 476.dp),
            leftFade = listOf(0f to 1f, 0.22f to 0.85f, 0.6f to 0f),
            bottomFadeFrom = 0.55f,
            glowX = 0.7f,
            glowY = 0.3f,
        )
        Column(Modifier.padding(start = ContentStart, top = 112.dp).width(900.dp), verticalArrangement = Arrangement.spacedBy(18.dp)) {
            Kicker(hero.kicker, fontSize = 22.sp)
            Text(
                hero.title,
                style = inter(64.sp, FontWeight.ExtraBold, lineHeight = 80.sp, tracking = -0.025f),
                color = WmmColors.Text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            HeroFacts(hero)
            Text(
                hero.overview,
                style = inter(22.sp, lineHeight = 33.sp),
                color = WmmColors.TextSoft,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                // Measured after the buttons: with larger text the overview gives up its lines, not the buttons their height.
                modifier = Modifier.widthIn(max = 760.dp).weight(1f, fill = false),
            )
            Row(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                val play = hero.playRequest(home.episodeCards)
                if (play != null) {
                    TvButton(
                        "Play",
                        { onPlay(play) },
                        Modifier.focusMemory(memory, "hero:play"),
                        style = TvButtonStyle.Primary,
                        icon = WmmIcons.Play,
                    )
                }
                val open: (() -> Unit)? = when {
                    onOpenEpisode != null -> onOpenEpisode
                    hero.showId != null -> { { onOpenShow(hero.showId!!) } }
                    hero.movieId != null -> { { onOpenMovie(hero.movieId!!) } }
                    else -> null
                }
                if (open != null) {
                    TvButton(
                        when {
                            onOpenEpisode != null -> "Go to episode"
                            hero.kind == Hero.Kind.Movie -> "Go to movie"
                            else -> "Go to show"
                        },
                        open,
                        Modifier.focusMemory(memory, "hero:open"),
                        style = if (play == null) TvButtonStyle.Primary else TvButtonStyle.Ghost,
                    )
                }
            }
        }
    }
}

/**
 * Home's lead on servers without rows, when something is in progress: the
 * words and buttons arranged Home's lead has ([LeadPanel]), over the picture
 * as the server's pick lays it out, above Continue watching's other titles.
 */
@Composable
internal fun FixedResumeLead(lead: HomeLead.Resume, home: HomeData, library: LibraryRepository, memory: FocusMemory, actions: TvRowActions) {
    val item = lead.item
    Box(Modifier.fillMaxWidth().height(600.dp).bringWholeIntoView()) {
        Backdrop(
            url = library.imageFor(item.where, item.stillPath ?: item.backdropPath, ImageSize.W1280),
            seed = item.title,
            modifier = Modifier
                .offset(x = 560.dp)
                .width(1360.dp)
                .overflowHeight(720.dp, reported = 600.dp),
            leftFade = listOf(0f to 1f, 0.22f to 0.85f, 0.6f to 0f),
            bottomFadeFrom = 0.55f,
            glowX = 0.7f,
            glowY = 0.3f,
        )
        LeadPanel(lead, home, memory, actions, Modifier.padding(start = ContentStart, top = 112.dp).width(1100.dp))
    }
}

/**
 * What the fixed Home (servers without rows) leads with, above its rows: the
 * title the person is most likely to go back to, from Continue watching
 * (the server orders that row by it), or the server's pick when nothing is
 * in progress.
 */
@Immutable
internal sealed interface HomeLead {
    /** The focus key of the main button, where Home's focus starts. */
    val key: String

    data class Resume(val item: ContinueItem) : HomeLead {
        override val key: String get() = LEAD_RESUME
    }

    data class Pick(val hero: Hero) : HomeLead {
        override val key: String get() = if (hero.fileId != null) "hero:play" else "hero:open"
    }
}

internal const val LEAD_RESUME = "lead:resume"
internal const val LEAD_OPEN = "lead:open"
internal const val LEAD_REMOVE = "lead:remove"

/** The lead for Home from servers without rows: Continue watching's first title, else the server's pick. */
internal fun HomeData.fixedLead(): HomeLead? = continueWatching.firstOrNull()?.let(HomeLead::Resume) ?: hero?.let(HomeLead::Pick)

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
) {
    Column(modifier) {
        when (lead) {
            is HomeLead.Resume -> ResumeLead(lead.item, memory, actions, onRemoved, buttons)
            is HomeLead.Pick -> PickLead(lead.hero, home, memory, actions, buttons)
        }
    }
}

/** [modifier] is the buttons' row's, which takes the page's ▲ ▼. */
@Composable
private fun ResumeLead(item: ContinueItem, memory: FocusMemory, actions: TvRowActions, onRemoved: () -> Unit, modifier: Modifier = Modifier) {
    val now by rememberNow()
    val format = rememberLiveClockFormat()
    val focus = remember(item, now, format) { continueFocus(item, now, format) }
    var removeFocused by remember { mutableStateOf(false) }
    HomeFocusPanel(focus)
    Row(modifier.padding(top = 36.dp), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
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
    if (removeFocused) Text(if (item.next) LEAD_REMOVE_NEXT_NOTE else LEAD_REMOVE_NOTE, style = TvType.Second, color = TvPalette.Muted, maxLines = 1, modifier = Modifier.padding(top = 18.dp))
}

/** What Remove from Continue watching does, under the buttons while it has the focus. */
internal const val LEAD_REMOVE_NOTE = "Your place in it is kept. The next title you were watching takes this card."

/** The same for the next episode of a show, whose show stays off Continue watching until one of its episodes is played. */
internal const val LEAD_REMOVE_NEXT_NOTE = "Playing an episode brings it back. The next title takes this card."

/** [modifier] is the buttons' row's, as [ResumeLead]'s. */
@Composable
private fun PickLead(hero: Hero, home: HomeData, memory: FocusMemory, actions: TvRowActions, modifier: Modifier = Modifier) {
    val focus = remember(hero) {
        HomeFocus(
            kicker = hero.kicker,
            title = hero.title,
            facts = listOfNotNull(hero.facts.takeIf { it.isNotBlank() }?.let(::HomeFact), hero.contentRating?.let { HomeFact(it, HomeFact.Kind.Tag) }),
            overview = hero.overview,
        )
    }
    HomeFocusPanel(focus)
    Row(modifier.padding(top = 36.dp), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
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
