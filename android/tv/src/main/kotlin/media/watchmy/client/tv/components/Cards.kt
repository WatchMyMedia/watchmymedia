package media.watchmy.client.tv.components

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.height
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.cardMarks
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.zIndex
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.Text
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.Artwork
import media.watchmy.client.ui.components.Badge
import media.watchmy.client.ui.components.BadgeStyle
import media.watchmy.client.ui.components.ProgressStrip
import media.watchmy.client.ui.components.WatchedCheck
import kotlin.math.abs
import kotlin.math.min
import kotlin.math.roundToInt

/** Left edge of screen content: the rail's icons at the safe edge (96), 72 wide, and a gap of 48. */
val ContentStart = 216.dp

/** Right margin of screen content: the safe edge. Rows run past it to the screen's edge. */
val ContentEnd = SafeX

/** A wide (16:9) card's picture: four across with the fifth peeking. */
val WideCardWidth = 360.dp
val WideCardHeight = 202.dp

/** A poster (2:3): six across with the seventh peeking. */
val PosterWidth = 216.dp
val PosterHeight = 324.dp

/**
 * A card in a row or grid: artwork [artWidth]×[artHeight] with [overlay]
 * (badges, progress), then the title and an optional grey line. The whole
 * card takes the focus ring, as the mockups' focused `<a>` does. In a
 * [CardRow] the artwork grows while the row has focus (see [CardRowFocus]).
 * The grey line's space is kept when there is none, so every card in a row
 * is as tall as the next and the row does not change height as it scrolls.
 */
@Composable
fun MediaCard(
    title: String,
    subtitle: String?,
    imageUrl: String?,
    artWidth: Dp,
    artHeight: Dp,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    onLongClick: (() -> Unit)? = null,
    focusedScale: Float = 1.06f,
    seed: String = title,
    /** A line between the title and the grey line: the server a search result is on. */
    line: (@Composable () -> Unit)? = null,
    /** False for a card that carries its title alone (a grid's poster): no grey line, and no room kept for one. */
    subtitleLine: Boolean = true,
    overlay: @Composable BoxScope.() -> Unit = {},
) {
    val row = LocalCardRowFocus.current
    val landscape = artWidth > artHeight
    val scale: () -> Float = { row?.scale(landscape) ?: 1f }
    val density = LocalDensity.current
    val placed = remember { arrayOfNulls<LayoutCoordinates>(1) }
    val inRow = if (row == null) {
        Modifier
    } else {
        Modifier
            .onPlaced { placed[0] = it }
            .onFocusChanged { if (it.isFocused) row.cardFocused(placed[0], with(density) { artWidth.toPx() }, landscape) }
    }
    FocusableBox(
        onClick = onClick,
        onLongClick = onLongClick,
        modifier = modifier.then(inRow).scaledSize(artWidth, null, scale),
        cornerRadius = 14.dp,
        ring = false,
    ) { focused ->
        Column {
            FocusedArt(focused, focusedScale) {
                Artwork(
                    url = imageUrl,
                    seed = seed,
                    // The title under it names the card; TalkBack would read it twice.
                    contentDescription = null,
                    modifier = Modifier.scaledSize(artWidth, artHeight, scale),
                    shape = RoundedCornerShape(14.dp),
                    // Decoded at the size it is drawn focused.
                    decodeSize = DpSize(artWidth, artHeight) * focusedScale,
                    overlay = { Box(Modifier.fillMaxSize(), content = overlay) },
                )
            }
            Text(
                title,
                // The picture grows over the gap when focused, so the title moves down with it.
                modifier = Modifier.padding(top = if (focused) CardTitleGap + artHeight * ((focusedScale - 1f) / 2f) else CardTitleGap),
                // A poster's title is a step smaller, so more of it fits across 216.
                style = (if (artWidth <= PosterWidth) TvType.Second else TvType.Body).copy(fontWeight = FontWeight.SemiBold),
                color = WmmColors.Text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            line?.invoke()
            if (subtitleLine || subtitle != null) Text(
                subtitle.orEmpty(),
                modifier = Modifier.padding(top = 2.dp),
                style = TvType.Caption,
                color = TvPalette.Muted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

/** The gap between a card's picture and its title. */
internal val CardTitleGap = 18.dp

/**
 * A card's picture with the focus treatment on it rather than on the card:
 * it grows by [scale] from its centre, takes the gold ring and casts a
 * shadow, and sinks a little while OK is held. The words under it stay
 * their size, so they stay sharp.
 */
@Composable
fun FocusedArt(focused: Boolean, scale: Float = FocusGrowth.CARD, cornerRadius: Dp = 14.dp, content: @Composable () -> Unit) {
    val grown by animateFloatAsState(if (focused) scale else 1f, tween(140), label = "artScale")
    val shape = remember(cornerRadius) { RoundedCornerShape(cornerRadius) }
    Box(
        Modifier
            .zIndex(if (focused) 1f else 0f)
            .graphicsLayer {
                scaleX = grown
                scaleY = grown
                if (focused) {
                    this.shape = shape
                    shadowElevation = 28.dp.toPx()
                }
            }
            .focusRing(focused, cornerRadius),
    ) { content() }
}

/**
 * A card in a [CardRow] that is all artwork, with no title under it (a
 * row's See all card): [width]×[height] as the row's artwork is, growing
 * with the row and held in place while it grows as a [MediaCard] is, so it
 * stays the size of the cards beside it. [content] fills it.
 */
@Composable
fun RowArtCard(width: Dp, height: Dp, onClick: () -> Unit, modifier: Modifier = Modifier, content: @Composable BoxScope.(focused: Boolean) -> Unit) {
    val row = LocalCardRowFocus.current
    val landscape = width > height
    val scale: () -> Float = { row?.scale(landscape) ?: 1f }
    val density = LocalDensity.current
    val placed = remember { arrayOfNulls<LayoutCoordinates>(1) }
    val inRow = if (row == null) {
        Modifier
    } else {
        Modifier
            .onPlaced { placed[0] = it }
            .onFocusChanged { if (it.isFocused) row.cardFocused(placed[0], with(density) { width.toPx() }, landscape) }
    }
    FocusableBox(onClick = onClick, modifier = modifier.then(inRow).scaledSize(width, height, scale), cornerRadius = 14.dp, focusedScale = FocusGrowth.CARD, content = content)
}

/**
 * Lays the content out [width] wide (and [height] tall, if given) times
 * [scale], read while laying out, so a growing row re-lays its cards out
 * each frame without composing them again.
 */
private fun Modifier.scaledSize(width: Dp, height: Dp?, scale: () -> Float): Modifier = layout { measurable, constraints ->
    val s = scale()
    val w = (width.toPx() * s).roundToInt()
    val h = height?.let { (it.toPx() * s).roundToInt() }
    val placeable = measurable.measure(
        if (h != null) Constraints.fixed(w, h) else Constraints(minWidth = w, maxWidth = w, maxHeight = constraints.maxHeight),
    )
    layout(placeable.width, placeable.height) { placeable.place(0, 0) }
}

/**
 * Whether a [CardRow] has focus, as it animates: the focused row's cards are
 * the largest on screen. Rows at rest show their cards at [REST]; a focused
 * row at [FOCUSED_POSTER] for posters and [FOCUSED_LANDSCAPE] for 16:9
 * cards, which start shorter. A focused 16:9 row (180 × 1.5 = 270 tall)
 * stands above the tallest poster row at rest (Search's 285 × 0.9 = 256).
 */
@Stable
class CardRowFocus internal constructor(private val animated: State<Float>, private val list: LazyListState) {
    /** 0 at rest, 1 focused, in between while it grows or shrinks. */
    val progress: Float get() = animated.value

    fun scale(landscape: Boolean): Float {
        val focused = if (landscape) FOCUSED_LANDSCAPE else FOCUSED_POSTER
        return REST + (focused - REST) * progress
    }

    /** The row's viewport, for placing its cards. */
    internal var viewport: LayoutCoordinates? = null

    private class Anchor(val index: Int, val widthPx: Float, val landscape: Boolean)

    private var anchor: Anchor? = null
    private var anchorX: Float? = null
    private var lastProgress = 0f

    /** A card in the row took focus: the row grows and shrinks around it. */
    internal fun cardFocused(card: LayoutCoordinates?, widthPx: Float, landscape: Boolean) {
        val viewport = viewport ?: return
        if (card == null || !card.isAttached || !viewport.isAttached) return
        val x = viewport.localPositionOf(card, Offset.Zero).x
        val item = list.layoutInfo.visibleItemsInfo.minByOrNull { abs(it.offset - x) } ?: return
        anchor = Anchor(item.index, widthPx, landscape)
    }

    /**
     * Keeps the card that has (or last had) focus where it was while the row
     * grows or shrinks, moving it left only as far as it must to stay whole
     * on screen. The cards before it widen too, and would otherwise push it
     * off the edge until the row scrolled after it. Runs before each frame's
     * layout, which reads the new sizes, so the two land together.
     */
    internal fun holdAnchor(progress: Float, leading: Float, trailing: Float, gap: Float) {
        if (progress == lastProgress) return
        if (REST == FOCUSED_POSTER && REST == FOCUSED_LANDSCAPE) {
            lastProgress = progress
            return
        }
        val starting = lastProgress == 0f || lastProgress == 1f
        lastProgress = progress
        val a = anchor ?: return
        val viewport = viewport ?: return
        if (starting) anchorX = list.layoutInfo.visibleItemsInfo.firstOrNull { it.index == a.index }?.offset?.toFloat()
        val from = anchorX ?: return
        val width = a.widthPx * scale(a.landscape)
        val end = viewport.size.width - trailing
        // The card before it grows as well and stays whole in view, as the row's KeylineSpec keeps it once this is done.
        val keyline = leading + width + gap
        val start = if (a.index > 0 && keyline + width <= end) keyline else leading
        val x = min(from, end - width).coerceAtLeast(start)
        list.requestScrollToItem(a.index, (leading - x).roundToInt())
    }

    companion object {
        // Every row's cards are one size, focused or not: the focused card grows on its own (FocusedArt).
        const val REST = 1f
        const val FOCUSED_POSTER = 1f
        const val FOCUSED_LANDSCAPE = 1f
    }
}

private val LocalCardRowFocus = compositionLocalOf<CardRowFocus?> { null }

/** A flag on artwork (`.flag`): 22 sp, bold, on gold for New or dark for the rest. */
@Composable
fun ArtBadge(text: String, modifier: Modifier = Modifier, style: BadgeStyle = BadgeStyle.Dark) {
    Badge(text, modifier, style = style, fontSize = 22.sp, horizontalPadding = 10.dp, verticalPadding = 3.dp)
}

/** The gold progress strip along the bottom of artwork (6 dp on TV). */
@Composable
fun BoxScope.ArtProgress(progress: Float?) {
    if (progress != null && progress > 0f) ProgressStrip(progress, Modifier.align(Alignment.BottomCenter), height = 8.dp)
}

/** The watched check in the top-right corner. */
@Composable
fun BoxScope.ArtWatched(watched: Boolean, size: Dp = 38.dp) {
    if (watched) WatchedCheck(Modifier.align(Alignment.TopEnd).padding(10.dp), size = size)
}

/**
 * A movie's or show's marks on its card's picture ([cardMarks]): a show's
 * episodes left, from two up, in a round gold count at the top right; the
 * watched tick there once none are; and a gold bar along the bottom for how
 * far along it is. Every movie and show card on the TV draws these, so a
 * card means the same on every screen. No card says New.
 */
@Composable
fun BoxScope.TitleMarks(item: BrowseItem, modifier: Modifier = Modifier, tickSize: Dp = 38.dp) {
    val marks = item.cardMarks()
    // Drawn for the eye: TalkBack hears the marks as words with the card ([CardMarks.spoken]), "1 episode left" too,
    // which draws no count, rather than the badge's figures or the tick's own name.
    Box(modifier.matchParentSize().clearAndSetSemantics { marks.spoken?.let { contentDescription = it } }) {
        marks.left?.let { EpisodesLeft(it, Modifier.align(Alignment.TopEnd).padding(10.dp)) }
        ArtWatched(marks.watched, size = tickSize)
        ArtProgress(marks.progress)
    }
}

/**
 * The count of a show's episodes left: dark figures on a gold disc 40
 * across, which grows into a pill for wider numbers and shows the number as
 * it is (142, not 99+), with a shadow so it reads on a light poster. It says
 * nothing to TalkBack: the card says "6 episodes left" ([TitleMarks]).
 */
@Composable
fun EpisodesLeft(count: Int, modifier: Modifier = Modifier) {
    val shape = RoundedCornerShape(20.dp)
    Box(
        modifier
            .shadow(8.dp, shape)
            .defaultMinSize(minWidth = 40.dp)
            .height(40.dp)
            .background(WmmColors.Accent, shape)
            .padding(horizontal = 9.dp)
            .clearAndSetSemantics { },
        contentAlignment = Alignment.Center,
    ) {
        Text(count.toString(), style = TvType.Caption.copy(fontWeight = FontWeight.Bold, fontFeatureSettings = "tnum"), color = WmmColors.OnAccent, maxLines = 1)
    }
}

/**
 * A horizontal row of cards that starts at [start], keeps the
 * focused card in view with the least scroll and the card before it in view
 * too ([KeylineSpec]), and gives focus back to the
 * card it had when focus comes back to the row; the first time, to [enter]
 * when given, else the card nearest where focus came from. Its cards grow
 * while it has focus, so the row in focus is the tallest on screen
 * ([CardRowFocus]). Cards it has scrolled past fade at its leading edge, and
 * a run of ◀ stops at its first card ([RowStart]).
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun CardRow(
    modifier: Modifier = Modifier,
    start: Dp = ContentStart,
    enter: FocusRequester = FocusRequester.Default,
    state: LazyListState? = null,
    content: LazyListScope.() -> Unit,
) {
    val density = LocalDensity.current
    val leading = with(density) { RowInset.toPx() }
    val trailing = with(density) { (ContentEnd + RowInset).toPx() }
    val gap = with(density) { CardGap.toPx() }
    val spec = remember(leading, gap, trailing) { KeylineSpec(leading, gap, trailing) }
    val own = rememberLazyListState()
    val list = state ?: own
    var hasFocus by remember { mutableStateOf(false) }
    val progress = animateFloatAsState(if (hasFocus) 1f else 0f, tween(220), label = "rowFocus")
    val rowFocus = remember(progress, list) { CardRowFocus(progress, list) }
    val rowStart = rememberRowStart()
    CompositionLocalProvider(LocalBringIntoViewSpec provides spec, LocalCardRowFocus provides rowFocus) {
        LazyRow(
            modifier = modifier
                .fillMaxWidth()
                .padding(start = start - RowInset)
                .onPlaced { rowFocus.viewport = it }
                .onFocusChanged { hasFocus = it.hasFocus }
                .fadePassedCards(list)
                .rowStart(rowStart)
                .focusRestorer(enter),
            state = list,
            contentPadding = PaddingValues(start = RowInset, end = ContentEnd, top = RowInset, bottom = RowInset),
            horizontalArrangement = Arrangement.spacedBy(CardGap),
            content = content,
        )
    }
    HoldFocusedCard(rowFocus, leading, trailing, gap)
}

/** The space between a row's cards. */
internal val CardGap = 40.dp

/** Room around a row's cards for the focused one's growth, ring and shadow, so its row doesn't clip them. */
internal val RowInset = 28.dp

/**
 * Fades a row into the ground at its leading edge while there are cards
 * before the ones showing, so a row that has more to the left looks unlike
 * one at its start. Drawn over the row rather than
 * masked, which would put every row in a layer of its own.
 */
internal fun Modifier.fadePassedCards(list: LazyListState): Modifier = drawWithContent {
    drawContent()
    if (list.canScrollBackward) {
        val width = PassedFade.toPx()
        drawRect(Brush.horizontalGradient(listOf(WmmColors.Ground, Color.Transparent), endX = width), size = Size(width, size.height))
    }
}

private val PassedFade = 56.dp

/** Composes again each frame the row grows or shrinks, to hold its focused card in place. */
@Composable
private fun HoldFocusedCard(row: CardRowFocus, leading: Float, trailing: Float, gap: Float) {
    val progress = row.progress
    SideEffect { row.holdAnchor(progress, leading, trailing, gap) }
}

/**
 * A row heading (`.rowh`): "Recently added" at 28 with a grey "TV Shows"
 * beside it on one line, [bottom] above what follows.
 */
@Composable
fun SectionHeader(title: String, modifier: Modifier = Modifier, small: String? = null, start: Dp = ContentStart, bottom: Dp = 10.dp) {
    Row(modifier.padding(start = start, end = ContentEnd, bottom = bottom), horizontalArrangement = Arrangement.spacedBy(18.dp)) {
        Text(title, style = TvType.CardTitle, color = WmmColors.Text, modifier = Modifier.alignByBaseline(), maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (small != null) Text(small, style = TvType.Second, color = TvPalette.Muted, modifier = Modifier.alignByBaseline(), maxLines = 1)
    }
}

/**
 * Lays the content out at [height] but tells the parent it is [reported]
 * tall, so a backdrop can run on behind what follows it (Home's hero).
 */
fun Modifier.overflowHeight(height: Dp, reported: Dp): Modifier = layout { measurable, constraints ->
    val h = height.roundToPx()
    val placeable = measurable.measure(constraints.copy(minHeight = h, maxHeight = h))
    layout(placeable.width, reported.roundToPx()) { placeable.place(0, 0) }
}
