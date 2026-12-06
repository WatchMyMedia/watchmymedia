package media.watchmy.client.tv.settings

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.key
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.tv.material3.Text
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import media.watchmy.client.model.LibraryType
import media.watchmy.client.model.RowScreens
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.attempt
import media.watchmy.client.model.editorLine
import media.watchmy.client.model.notShown
import media.watchmy.client.presentation.Load
import media.watchmy.client.presentation.rows.RowLayoutViewModel
import media.watchmy.client.tv.components.BackClosesHint
import media.watchmy.client.tv.components.OptionsDialog
import media.watchmy.client.tv.components.inter
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WmmColors

/** A screen the person arranges: Home, or a library's Movies or TV screen, by its name. */
private data class RowsScreen(val screen: String, val name: String)

private const val TV_LISTS_NOTE = "Lists are made in WatchMyMedia on the web. Lists for everyone, and your own, show up here."

/**
 * Settings › Home rows on the TV, as
 * the language lists are done: the Screen it arranges (Home, Movies, TV
 * Shows), then its rows numbered in order with their lines, Options (or
 * Hidden) on each, which opens Move up, Move down, Show as wide cards or
 * Show as posters (a row of titles, from a server that offers formats),
 * Hide or Show and Cancel in the side panel. Every change is saved as it is
 * made. Hidden rows stay
 * in the list; there is no Add a row on the TV. [initialScreen] is the
 * screen a library's Edit rows opened it on; [focus] then takes focus to
 * its Screen row, which is also the pane's [first].
 *
 * Reset asks first,
 * since it changes every device the person signs in on.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun ColumnScope.HomeRowsSettings(initialScreen: String?, focus: FocusRequester, first: FocusRequester) {
    val services = LocalAppServices.current
    var screen by rememberSaveable { mutableStateOf(initialScreen ?: RowScreens.HOME) }
    val screens by produceState(listOf(RowsScreen(RowScreens.HOME, "Home"))) {
        attempt { services.library.libraries() }.onSuccess { libs ->
            value = listOf(RowsScreen(RowScreens.HOME, "Home")) + libs.map { RowsScreen(RowScreens.library(it.id), if (it.type == LibraryType.Tv) it.name.ifBlank { "TV Shows" } else it.name.ifBlank { "Movies" }) }
        }
    }
    val current = screens.firstOrNull { it.screen == screen } ?: RowsScreen(screen, if (screen == RowScreens.HOME) "Home" else "Library")
    val vm = viewModel(key = "tv-rows-$screen") { RowLayoutViewModel(services.rows, screen, current.name, autosave = true) }
    val state by vm.state.collectAsStateWithLifecycle()
    var picking by remember { mutableStateOf(false) }
    var resetting by rememberSaveable { mutableStateOf<ResetStep?>(null) }
    val scope = rememberCoroutineScope()
    val serverName = services.servers.current.collectAsStateWithLifecycle().value?.server?.name
    var options by remember { mutableStateOf<String?>(null) }
    val requesters = remember { HashMap<String, FocusRequester>() }
    var refocus by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(refocus, state.entries) {
        val id = refocus ?: return@LaunchedEffect
        if (runCatching { requesters[id]?.requestFocus() }.getOrNull() == true) refocus = null
    }

    // Opened from a library's Edit rows: once its rows are in, bring the Screen row (which has focus) into view again,
    // as the section grew under it while they loaded.
    var shown by rememberSaveable { mutableStateOf(initialScreen == null) }
    val bring = remember { BringIntoViewRequester() }
    LaunchedEffect(state.layout is Load.Ready) {
        if (shown || state.layout !is Load.Ready) return@LaunchedEffect
        repeat(2) { withFrameNanos { } }
        runCatching { bring.bringIntoView() }
        shown = true
    }

    Note("The rows on ${current.name}, in your order. They are the same on every device you sign in on.")
    SettingRow(
        "Screen",
        onClick = { picking = true },
        description = "Movies and TV Shows have rows of their own",
        modifier = Modifier.focusRequester(focus).focusRequester(first).bringIntoViewRequester(bring),
    ) { Value(current.name, chevron = true) }
    when (val layout = state.layout) {
        Load.Loading -> Note("Loading…")
        is Load.Failed -> SettingRow("Couldn't load the rows", onClick = vm::retry, description = layout.message) { Value("Try again") }
        is Load.Ready -> state.entries.forEachIndexed { i, entry -> key(entry.id) {
            val line = entry.copy(hidden = false).editorLine(state.listFor(entry))
            val note = entry.notShown
            val requester = remember { FocusRequester() }
            DisposableEffect(requester) {
                requesters[entry.id] = requester
                onDispose { requesters.remove(entry.id) }
            }
            SettingRow(
                "${i + 1}. ${entry.title}",
                onClick = { options = entry.id },
                description = if (note == null) line else "$line\n$note",
                stacked = note != null,
                labelColor = if (entry.hidden) WmmColors.TextFaint else WmmColors.Text,
                modifier = Modifier.focusRequester(requester),
            ) { Value(if (entry.hidden) "Hidden" else "Options", chevron = true) }
        } }
    }
    Note(TV_LISTS_NOTE, Modifier.padding(top = 4.dp), color = WmmColors.TextFaint)
    SettingRow("Reset ${current.name} rows", onClick = { resetting = ResetStep.Asking }, description = "Back to the rows everyone on this server starts with") { Box {} }
    if (state.saving) Text("Saving…", style = inter(17.sp), color = WmmColors.TextMuted, modifier = Modifier.padding(horizontal = 18.dp))
    state.message?.let { message ->
        Text(message, style = inter(17.sp), color = WmmColors.TextSoft, modifier = Modifier.padding(horizontal = 18.dp))
        LaunchedEffect(message) {
            kotlinx.coroutines.delay(2600)
            vm.messageShown()
        }
    }

    if (resetting != null) {
        val step = resetting
        ConfirmDialog(
            ConfirmWords("Reset ${possessive(current.name)} rows?", keep = "Keep my rows", go = "Reset rows", busy = "Resetting…"),
            working = step == ResetStep.Working,
            failure = if (step == ResetStep.Failed) "Couldn’t reset. Your rows are as they were." else null,
            onKeep = { resetting = null },
            onGo = {
                resetting = ResetStep.Working
                scope.launch {
                    vm.reset()
                    // The view model says how a reset ended only in its message: the sentence it gives on success, else why it failed.
                    vm.state.first { it.saving }
                    val end = vm.state.first { !it.saving }
                    val done = listOf(true, false).map { RowLayoutViewModel.resetDone(current.name, it) }
                    if (resetting == ResetStep.Working) resetting = if (end.message in done) null else ResetStep.Failed
                }
            },
        ) {
            ConfirmPart(null, "${current.name} goes back to the rows everyone on ${serverName ?: "this server"} starts with, on every device you sign in on.")
            ConfirmPart("Deleted", if (state.formats) "Your order, which rows you hid, and the formats you chose." else "Your order, and which rows you hid.")
            ConfirmPart("Stays", "Your lists.")
        }
    }
    if (picking) {
        OptionsDialog(
            title = "Screen",
            context = "Which screen's rows to arrange",
            options = screens,
            selected = current,
            label = { it.name },
            onSelect = {
                picking = false
                screen = it.screen
            },
            onDismiss = { picking = false },
            footer = {
                Box(Modifier.weight(1f))
                BackClosesHint(Modifier.padding(horizontal = 24.dp))
            },
        )
    }
    options?.let { id ->
        val index = state.entries.indexOfFirst { it.id == id }
        val entry = state.entries.getOrNull(index)
        if (entry == null) {
            options = null
        } else {
            val actions = buildList {
                if (index > 0) add(RowAction.Up)
                if (index < state.entries.lastIndex) add(RowAction.Down)
                // A hidden row's format waits until it is shown again.
                if (entry.formatChoosable && !entry.hidden) add(if (entry.style == RowStyle.Wide.wire) RowAction.Posters else RowAction.Wide)
                add(if (entry.hidden) RowAction.Show else RowAction.Hide)
                add(RowAction.Cancel)
            }
            OptionsDialog<RowAction>(
                title = entry.title,
                context = "${current.name} rows · row ${index + 1} of ${state.entries.size}" + if (entry.hidden) " · hidden" else "",
                options = actions,
                selected = null,
                label = { it.label(current.name) },
                description = { it.description },
                onSelect = {
                    when (it) {
                        RowAction.Up -> vm.moveUp(id)
                        RowAction.Down -> vm.moveDown(id)
                        RowAction.Wide -> vm.setStyle(id, RowStyle.Wide)
                        RowAction.Posters -> vm.setStyle(id, RowStyle.Poster)
                        RowAction.Hide -> vm.hide(id)
                        RowAction.Show -> vm.show(id)
                        RowAction.Cancel -> Unit
                    }
                    options = null
                    refocus = id
                },
                onDismiss = {
                    options = null
                    refocus = id
                },
                // No spacer above the hint: one would take half the free height from the list, and up to five
                // actions, one with a second line, then ran past it and Cancel was cut in half.
                footer = { BackClosesHint(Modifier.padding(horizontal = 24.dp)) },
            )
        }
    }
}

/** Where Reset's confirmation is: asking, resetting, or failed. */
private enum class ResetStep { Asking, Working, Failed }

/** What the side panel offers for a row. */
private enum class RowAction {
    Up, Down, Wide, Posters, Hide, Show, Cancel;

    fun label(screen: String): String = when (this) {
        Up -> "Move up"
        Down -> "Move down"
        Wide -> "Show as wide cards"
        Posters -> "Show as posters"
        Hide -> "Hide from $screen"
        Show -> "Show on $screen"
        Cancel -> "Cancel"
    }

    /** The second line under a format, saying what it means on this screen. */
    val description: String?
        get() = when (this) {
            Wide -> "Each title’s backdrop, about four across"
            Posters -> "Each title’s poster, about seven across"
            else -> null
        }
}
