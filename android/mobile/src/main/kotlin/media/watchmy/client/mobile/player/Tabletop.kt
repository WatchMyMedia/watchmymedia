package media.watchmy.client.mobile.player

import androidx.compose.material3.adaptive.HingeInfo
import androidx.compose.material3.adaptive.Posture
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay

/*
 * The players on a foldable half open on a table: the picture on the half
 * that stands up, the controls on the half that lies flat. They lay out by
 * the window's posture (WindowInfoTracker, through Material's adaptive
 * library) and the window's size, never by the orientation they asked for:
 * Android 16 and later ignore an app's orientation on a large screen, and
 * the inner screen of a book-style foldable is one.
 */

/**
 * What the window says of its folds: [halfOpen] while any fold is neither
 * flat nor closed, across or down, and [across] the fold that lies across
 * the window half open, in window pixels, if there is one.
 */
@Immutable
internal data class WindowFold(val halfOpen: Boolean = false, val across: Rect? = null)

/**
 * Where the screen folds across a player, in the player's own space: the
 * half that stands up ends at [top], and the half that lies flat starts at
 * [bottom]. On the emulator the two are the same line; a real hinge can
 * take room of its own.
 */
@Immutable
internal data class Fold(val top: Dp, val bottom: Dp)

/** Stands in for the window's posture in tests; null reads the window's own. */
@Suppress("ComposeCompositionLocalUsage")
internal val LocalPosture = staticCompositionLocalOf<Posture?> { null }

/** [WindowFold] for the hinges a window reports. */
internal fun windowFold(hinges: List<HingeInfo>): WindowFold =
    WindowFold(halfOpen = hinges.any { !it.isFlat }, across = hinges.firstOrNull { !it.isFlat && !it.isVertical }?.bounds)

/**
 * The window's folds as the players use them. A fold that goes away is
 * held for [FOLD_SETTLE_MS] first: a report can drop and come back while
 * the window turns or resizes, and the layout shouldn't jump to the flat
 * one and back in between. A fold that comes is taken at once.
 */
@Composable
internal fun rememberWindowFold(): WindowFold {
    val posture = LocalPosture.current ?: currentWindowAdaptiveInfoV2().windowPosture
    val reported = windowFold(posture.hingeList)
    var held by remember { mutableStateOf(reported) }
    LaunchedEffect(reported) {
        if (held.across != null && reported.across == null) delay(FOLD_SETTLE_MS)
        held = reported
    }
    // A new fold shows in this frame; only a fold going away waits.
    return if (reported.across != null || reported.halfOpen && !held.halfOpen) reported else held
}

/**
 * [across] (window pixels) in a player whose [frame] in the window is known:
 * a [Fold] when it runs the player's width and leaves each half room for
 * what goes on it, else null (the player keeps its flat layout).
 */
internal fun foldIn(across: Rect?, frame: Rect?, density: Float): Fold? {
    if (across == null || frame == null || frame.isEmpty || density <= 0f) return null
    if (across.left > frame.left + EDGE_PX || across.right < frame.right - EDGE_PX) return null
    val top = (across.top - frame.top) / density
    val bottom = (across.bottom - frame.top) / density
    val height = frame.height / density
    if (top < MIN_UPRIGHT_DP || height - bottom < MIN_FLAT_DP) return null
    return Fold(top.dp, bottom.dp)
}

/** [foldIn] with the composition's density. */
@Composable
@ReadOnlyComposable
internal fun foldIn(across: Rect?, frame: Rect?): Fold? = foldIn(across, frame, LocalDensity.current.density)

/** How long a fold that goes away is held, so a report that drops and returns doesn't flicker the layout. */
internal const val FOLD_SETTLE_MS = 400L

/** The least room above a fold for the picture, and below it for the controls. */
private const val MIN_UPRIGHT_DP = 160f
private const val MIN_FLAT_DP = 240f

/** A fold's ends can fall a pixel short of the window's edges. */
private const val EDGE_PX = 2f

/** What shows under the controls on the half that lies flat. */
internal enum class TabletopTab(val title: String) { Episodes("Episodes"), Tracks("Audio & subtitles"), Quality("Quality") }

/** The tabs a play has: Episodes for an episode, and Quality unless it plays a download. */
internal fun tabletopTabs(episode: Boolean, offline: Boolean): List<TabletopTab> =
    listOfNotNull(TabletopTab.Episodes.takeIf { episode }, TabletopTab.Tracks, TabletopTab.Quality.takeIf { !offline })

/** The tab shown: the one chosen while the play has it, else the first. */
internal fun shownTab(chosen: TabletopTab?, tabs: List<TabletopTab>): TabletopTab = chosen?.takeIf { it in tabs } ?: tabs.first()

/**
 * The tab a panel beside the picture becomes when the screen folds:
 * Episodes for the episode list, Audio & subtitles for those pickers,
 * Quality for Quality; [chosen] when no panel is open.
 */
internal fun tabFromPanel(picker: PickerTab?, episodes: Boolean, chosen: TabletopTab?): TabletopTab? = when {
    episodes -> TabletopTab.Episodes
    picker == PickerTab.Quality -> TabletopTab.Quality
    picker != null -> TabletopTab.Tracks
    else -> chosen
}

/** What opens beside the picture when the screen is laid flat with [tab] open below the fold. */
internal sealed interface FlatPanel {
    data object Episodes : FlatPanel
    data class Picker(val tab: PickerTab) : FlatPanel
}

/** [tab]'s panel, laid flat: on a tablet's player only, whose panels sit beside a picture that plays on. */
internal fun panelFromTab(tab: TabletopTab, tablet: Boolean, episodes: Boolean): FlatPanel? = when {
    !tablet -> null
    tab == TabletopTab.Episodes -> FlatPanel.Episodes.takeIf { episodes }
    tab == TabletopTab.Quality -> FlatPanel.Picker(PickerTab.Quality)
    else -> FlatPanel.Picker(PickerTab.Audio)
}
