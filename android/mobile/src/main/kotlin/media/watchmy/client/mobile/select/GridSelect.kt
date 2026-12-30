package media.watchmy.client.mobile.select

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Box
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import media.watchmy.client.mobile.components.CardAction
import media.watchmy.client.mobile.components.CardPick
import media.watchmy.client.mobile.components.MenuPicture
import media.watchmy.client.mobile.components.MessageHost
import media.watchmy.client.mobile.components.WithName
import media.watchmy.client.mobile.navigation.LocalKeyboardShortcuts
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.BulkDeleteRun
import media.watchmy.client.model.LibraryType
import media.watchmy.client.model.MAX_SELECTION
import media.watchmy.client.model.SelectWords
import media.watchmy.client.presentation.select.BulkDeleteViewModel
import media.watchmy.client.presentation.select.SelectViewModel
import media.watchmy.client.presentation.select.selectKey
import media.watchmy.client.presentation.select.selectable
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

/**
 * What the app's frame does for a selection: draws its bar in the place of
 * the tabs while a grid selects, and puts a delete of several that started
 * on the line above them. [finished] counts the runs that ended, so a grid
 * can read itself again.
 */
@Stable
class SelectFrame(private val onStarted: (BulkDeleteRun) -> Unit) {
    /** The selection's bar, drawn in the place of the tabs; null shows the tabs. */
    var bar by mutableStateOf<Pair<SelectBar, SelectBarActions>?>(null)
        internal set

    var finished by mutableIntStateOf(0)
        internal set

    fun started(run: BulkDeleteRun) = onStarted(run)

    /** A run on the line ended. */
    fun ended() {
        finished++
    }
}

val LocalSelectFrame = staticCompositionLocalOf<SelectFrame?> { null }

/**
 * A Movies or TV Shows grid's selection, as its screens draw it: whether the
 * server offers it, each card's tick, the bars' words and actions. Made by
 * [rememberGridSelect]; it holds the grid's own calls rather than its model.
 */
@Stable
class GridSelect internal constructor(
    val state: SelectViewModel.State,
    /** The server can act on several titles at once: Select is offered. */
    val offered: Boolean,
    private val model: SelectViewModel,
    private val items: List<BrowseItem>,
    private val total: Int,
    private val loadUpTo: (Int, (List<BrowseItem>) -> Unit) -> Unit,
    private val showWatched: (Set<String>, Boolean) -> Unit,
    private val reload: () -> Unit,
) {
    val selecting: Boolean get() = state.selecting

    /** Select, from the ⋮ menu (nothing ticked) or a card's menu (that card ticked). */
    fun start(first: BrowseItem? = null) {
        if (offered) model.start(first)
    }

    /** Select, for a card's menu: null where the grid can't select it. */
    fun onSelect(item: BrowseItem): (() -> Unit)? = if (offered && item.selectable()) ({ model.start(item) }) else null

    /** The card's tick while selecting; null otherwise. */
    fun pick(item: BrowseItem): CardPick? {
        if (!state.selecting) return null
        return CardPick(
            ticked = item.selectKey() in state.selection,
            label = SelectWords.selectTitle(item.title, item.year),
            onPress = { shift -> if (shift) model.range(item, items) else model.tick(item) },
        )
    }

    /** Ctrl-A, or Select all: what the grid lists; again, once it has them all, what the library holds, up to 500. */
    fun selectAll() {
        val listed = items.filter(BrowseItem::selectable)
        if (listed.any { it.selectKey() !in state.selection }) {
            model.selectAll(listed)
        } else if (total > items.size) {
            loadUpTo(minOf(total, MAX_SELECTION)) { all -> model.selectAll(all.take(MAX_SELECTION + 1)) }
        }
    }

    private val selectAllLabel: String?
        get() {
            val listed = items.filter(BrowseItem::selectable)
            return when {
                listed.any { it.selectKey() !in state.selection } -> SelectWords.SELECT_ALL
                total > items.size && !state.selection.full -> SelectWords.selectAllOf(total)
                else -> null
            }
        }

    val bar: SelectBar
        get() = SelectBar(
            count = SelectWords.count(state.count),
            selectAll = selectAllLabel,
            markUnwatched = state.markUnwatched,
            // With nothing ticked yet the bar holds what the page offers, dimmed, so it doesn't jump at the first tick.
            watchlist = state.canWatchlist || state.count == 0 && state.watchlistsOn,
            download = state.canDownload || state.count == 0 && state.downloadsOn,
            more = listOfNotNull(
                CardAction(SelectWords.REMOVE_FROM_CONTINUE, WmmIcons.Hide) { model.removeFromContinue() }
                    .takeIf { state.canRemoveFromContinue || state.count == 0 && state.hideOn },
                CardAction(SelectWords.DELETE, WmmIcons.Delete) { model.delete() }.takeIf { state.canDelete || state.count == 0 && state.deleteOn },
            ),
            enabled = state.count > 0 && !state.busy,
        )

    val actions: SelectBarActions
        get() = SelectBarActions(
            onCancel = model::cancel,
            onSelectAll = ::selectAll,
            onMark = { model.mark(!state.markUnwatched, showWatched) },
            onWatchlist = model::addToWatchlist,
            onDownload = model::download,
        )

    internal val undo: (() -> Unit)? get() = if (state.undo != null) ({ model.undo(reload) }) else null

    internal fun messageShown() = model.messageShown()

    internal fun cancel() = model.cancel()

    internal fun stopChoosing() = model.stopChoosing()

    internal fun saveTo(id: Long) = model.saveTo(id)

    internal fun deleteClosed(started: Boolean) = model.deleteClosed(started)
}

/**
 * The grid's selection, for [type]'s screens: [items] and [total] as the
 * grid has them, and its calls to load on, show marks at once and read
 * itself again.
 */
@Composable
fun rememberGridSelect(
    type: LibraryType,
    items: List<BrowseItem>,
    total: Int,
    loadUpTo: (Int, (List<BrowseItem>) -> Unit) -> Unit,
    showWatched: (Set<String>, Boolean) -> Unit,
    reload: () -> Unit,
): GridSelect {
    val services = LocalAppServices.current
    val model = viewModel(key = "select-$type") { SelectViewModel(services.library, services.watchlists, services.downloads, services.deletes) }
    val state by model.state.collectAsStateWithLifecycle()
    LaunchedEffect(items) { model.listed(items) }
    // A run that ended deleted titles: the grid reads itself again.
    val frame = LocalSelectFrame.current
    val ended = frame?.finished ?: 0
    val seen = remember { ended }
    val currentReload by rememberUpdatedState(reload)
    LaunchedEffect(ended) { if (ended != seen) currentReload() }
    return GridSelect(state, services.library.severalAtOnce, model, items, total, loadUpTo, showWatched, reload)
}

/** The ⋮ beside Search on a grid's top bar, with Select in it. */
@Composable
fun SelectOverflow(select: GridSelect, modifier: Modifier = Modifier) {
    if (!select.offered) return
    var open by remember { mutableStateOf(false) }
    Box(modifier) {
        WithName(SelectWords.MORE) {
            IconButton(onClick = { open = true }) { Icon(WmmIcons.More, contentDescription = SelectWords.MORE, tint = WmmColors.Text) }
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }, containerColor = WmmColors.Surface3) {
            DropdownMenuItem(
                text = { Text(SelectWords.SELECT, style = TextStyle(fontFamily = Inter, fontSize = 15.sp, color = WmmColors.Text)) },
                leadingIcon = { MenuPicture(WmmIcons.Select) },
                onClick = {
                    open = false
                    select.start()
                },
            )
        }
    }
}

/**
 * What a selecting grid adds to its screen: the phone's action bar in the
 * place of the tabs ([phone]), Back leaving the mode before the page, the
 * watchlist chooser and the delete dialog, and the message after an
 * action, with Undo. Ctrl-A selects all.
 */
@Composable
fun GridSelectLayer(select: GridSelect, phone: Boolean, modifier: Modifier = Modifier) {
    val frame = LocalSelectFrame.current
    val services = LocalAppServices.current
    val user by services.auth.user.collectAsStateWithLifecycle()
    val bar = select.bar
    val actions = select.actions
    val selecting = select.selecting
    // The bar's words change with each tick: the frame draws the latest, after each composition.
    SideEffect { if (frame != null) frame.bar = if (phone && selecting) bar to actions else null }
    DisposableEffect(frame) { onDispose { frame?.bar = null } }
    BackHandler(enabled = selecting) { select.cancel() }
    // Ctrl-A (Cmd-A) on a keyboard selects all while selecting, through the activity's shortcuts, so no focus is needed.
    val shortcuts = LocalKeyboardShortcuts.current
    val current by rememberUpdatedState(select)
    DisposableEffect(shortcuts) {
        val take = { current.selecting.also { if (it) current.selectAll() } }
        shortcuts?.onSelectAll = take
        onDispose { if (shortcuts?.onSelectAll === take) shortcuts.onSelectAll = null }
    }
    select.state.choosing?.let { lists ->
        WatchlistChooser(select.state.count, lists, onPick = select::saveTo, onDismiss = select::stopChoosing)
    }
    select.state.deleting?.let { picked ->
        val deleting = viewModel(key = "select-delete") { BulkDeleteViewModel(services.deletes) }
        val step by deleting.state.collectAsStateWithLifecycle()
        LaunchedEffect(picked) { deleting.open(picked) }
        val started = (step.step as? BulkDeleteViewModel.Step.Started)?.run
        LaunchedEffect(started) {
            if (started != null) {
                frame?.started(started)
                deleting.close()
                select.deleteClosed(true)
            }
        }
        BulkDeleteDialog(
            state = step,
            userName = user?.name,
            show = null,
            // What goes: once the server has said, not the movies it keeps or leaves out.
            listed = movieLines(select.state.deleting((step.step as? BulkDeleteViewModel.Step.Confirm)?.plan).map { it.title to it.year }),
            leftOut = select.state.deleteLeftOut,
            onKeep = deleting::setKeep,
            onExclude = deleting::setExclude,
            onPassword = deleting::setPassword,
            onDelete = deleting::delete,
            onCancel = {
                deleting.close()
                select.deleteClosed(false)
            },
        )
    }
    MessageHost(select.state.message, select::messageShown, modifier, undo = select.undo)
}
