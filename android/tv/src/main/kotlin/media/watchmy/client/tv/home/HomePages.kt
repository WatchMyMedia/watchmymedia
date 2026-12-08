package media.watchmy.client.tv.home

import media.watchmy.client.ui.imageFor
import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import coil3.SingletonImageLoader
import coil3.request.ImageRequest
import media.watchmy.client.model.ImageSize
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LiveClockFormat
import media.watchmy.client.model.LiveRepository
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.ScreenRow
import media.watchmy.client.model.cardCount
import media.watchmy.client.model.cardKey
import media.watchmy.client.tv.components.Backdrop

/**
 * Home's places: every row drawn, in the person's order, then the end (Edit
 * rows and the totals). Home opens on the first: the person's first row.
 */
internal sealed interface HomePage {
    val key: String

    /** A row, focused under the words about its card, or under the focused row as the next one's slice. */
    data class Row(val row: ScreenRow) : HomePage {
        override val key: String get() = "row-${row.id}"
    }

    data object End : HomePage {
        override val key: String get() = "end"
    }
}

/** Home's pages for the rows it draws (those with something in them). */
internal fun homePages(rows: List<ScreenRow>): List<HomePage> = buildList {
    rows.forEach { add(HomePage.Row(it)) }
    add(HomePage.End)
}

/** The row a page draws; none for the end. */
internal val HomePage.row: ScreenRow?
    get() = (this as? HomePage.Row)?.row

/**
 * The page showing, by [key]: that page, else the one now in its [index]'s
 * place. A row that has gone (Continue watching after its last title was
 * removed) hands over to the row after it, which moved up into its place.
 */
internal fun homePageAt(keys: List<String>, key: String?, index: Int): Int {
    if (keys.isEmpty()) return 0
    val found = key?.let(keys::indexOf) ?: -1
    return if (found >= 0) found else index.coerceIn(0, keys.lastIndex)
}

/** The focus keys of a row's cards, in order: Live TV's channels ([available]), else the row's titles. */
internal fun ScreenRow.focusKeys(available: List<LiveChannel>): List<String> =
    if (style == RowStyle.Live) available.map { "live:${it.id}" } else (0 until cardCount).mapNotNull(::cardKey)

/** What shows under the focused page, where the next row's slice goes. */
internal sealed interface UnderRow {
    /** The next row's name and the top of its cards. */
    data class Slice(val row: ScreenRow) : UnderRow

    /** Under the last row: "That's everything on Home", and the end's two buttons by name. */
    data object EndLine : UnderRow

    /** The end itself: nothing. */
    data object Nothing : UnderRow
}

internal fun List<HomePage>.under(index: Int): UnderRow = when (getOrNull(index)) {
    is HomePage.Row -> when (val next = getOrNull(index + 1)) {
        is HomePage.Row -> UnderRow.Slice(next.row)
        else -> UnderRow.EndLine
    }
    else -> UnderRow.Nothing
}

/** Where the focused row ends, whatever its cards: the next row's slice starts a [RowGap] below it, always at one height. */
internal val FocusedRowEnd = 908.dp

/**
 * How much closer to its name the next row's slice draws its cards than the
 * focused row does (21 under it, not 28): its cards don't grow, so they
 * need no room to, and they start at 1000, 80 above the screen's foot.
 */
internal val SliceLift = 7.dp

/** Between one row's block and the next's name. */
internal val RowGap = 36.dp

/** Where the words about the focused card start from the top. */
internal val WordsTop = 94.dp

/**
 * A page's block on the track, from its name to where the focused row ends:
 * posters are taller, so a row of them starts higher and leaves the words
 * less room. The end draws no block of its own on the track.
 */
internal fun HomePage.blockHeight(): Dp = when ((this as? HomePage.Row)?.row?.style) {
    RowStyle.Poster -> 456.dp
    else -> 360.dp
}

/** Each page's top on the track, one block after another with a [RowGap] between. */
internal fun trackTops(pages: List<HomePage>): List<Dp> {
    var top = 0.dp
    return pages.map { page -> top.also { top += page.blockHeight() + RowGap } }
}

/**
 * How far the track moves so that [index]'s block ends at [FocusedRowEnd]:
 * its name at 548 for wide cards and 452 for posters, and the next row's
 * name at 944 under either. The end moves nothing: it shows over the last
 * row where that row is.
 */
internal fun trackShift(pages: List<HomePage>, tops: List<Dp>, index: Int): Dp {
    val at = if (pages.getOrNull(index) is HomePage.Row) index else (index - 1).coerceAtLeast(0)
    val page = pages.getOrNull(at) ?: return 0.dp
    return FocusedRowEnd - page.blockHeight() - tops[at]
}

/** Where a page's name sits on the screen with [current] focused. */
internal fun nameTop(pages: List<HomePage>, index: Int, current: Int): Dp {
    val tops = trackTops(pages)
    return tops[index] + trackShift(pages, tops, current)
}

/** What Back does on Home: go to the first row's first card, or leave Home as Back does elsewhere. */
internal enum class HomeBack { FirstCard, Leave }

/** Back from the card at [card] of [page]: anywhere but the first row's first card goes there first. */
internal fun homeBack(page: Int, card: Int): HomeBack = if (page == 0 && card == 0) HomeBack.Leave else HomeBack.FirstCard

/**
 * A row's opacity by where its block ends on the screen ([bottom]): whole
 * while it ends where the focused row does or lower, gone once it has
 * moved up a row's height, under the words.
 */
internal fun rowAlpha(bottom: Float, fadeTo: Float, fadeFrom: Float): Float = ((bottom - fadeTo) / (fadeFrom - fadeTo)).coerceIn(0f, 1f)

/**
 * The focused card's picture behind Home, faded into the ground from the
 * left and the bottom so the words and the rows over it read, and
 * crossfading over 200 ms as focus moves. The seeded gradient shows until
 * the picture is in.
 */
@Composable
internal fun RowBackdrop(url: String?, seed: String, modifier: Modifier = Modifier) {
    Crossfade(targetState = url to seed, animationSpec = tween(200), label = "rowBackdrop", modifier = modifier) { (picture, placeholder) ->
        Backdrop(
            url = picture,
            seed = placeholder,
            modifier = Modifier.fillMaxSize(),
            leftFade = listOf(0f to 1f, 0.3f to 0.94f, 0.62f to 0.5f, 1f to 0f),
            bottomFade = listOf(0.22f to 0f, 0.46f to 0.92f, 0.58f to 1f),
            glowX = 0.78f,
            glowY = 0.25f,
        )
    }
}

/**
 * Loads the pictures of the cards either side of [index] into the image
 * cache, so moving along the row does not flash the seeded gradient.
 */
@Composable
internal fun PrefetchNeighbours(row: ScreenRow, index: Int, channels: List<LiveChannel>, library: LibraryRepository, live: LiveRepository, now: Long, format: LiveClockFormat) {
    val context = LocalContext.current
    LaunchedEffect(row.id, index) {
        val loader = SingletonImageLoader.get(context)
        listOf(index - 1, index + 1).filter { it >= 0 }.forEach { i ->
            val url = row.homeFocusAt(i, channels, now, format)?.pictureUrl(library, live, ImageSize.W1280) ?: return@forEach
            loader.enqueue(ImageRequest.Builder(context).data(url).build())
        }
    }
}

/** The picture behind Home for its focused card. */
internal fun HomeFocus.pictureUrl(library: LibraryRepository, live: LiveRepository, size: ImageSize): String? =
    livePicture?.let(live::artUrl) ?: picturePath?.let { library.imageFor(where, it, size) }

/**
 * ▲ and ▼ move between rows instead of moving focus: [up] and [down] run
 * once per press (a held key's repeats are swallowed, so a remote's repeat
 * rate cannot skip rows), and a direction without a handler is left to the
 * focus search.
 */
internal fun Modifier.pageKeys(up: (() -> Unit)?, down: (() -> Unit)?): Modifier = onPreviewKeyEvent { event ->
    val handler = when (event.key) {
        Key.DirectionDown -> down
        Key.DirectionUp -> up
        else -> null
    } ?: return@onPreviewKeyEvent false
    if (event.type == KeyEventType.KeyDown && event.nativeKeyEvent.repeatCount == 0) handler()
    true
}
