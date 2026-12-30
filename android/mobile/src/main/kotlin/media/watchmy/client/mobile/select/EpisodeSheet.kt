package media.watchmy.client.mobile.select

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.state.ToggleableState
import androidx.compose.foundation.selection.triStateToggleable
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import media.watchmy.client.mobile.components.MenuPicture
import media.watchmy.client.mobile.components.WithName
import media.watchmy.client.model.BulkDeleteWords
import media.watchmy.client.model.EpisodeDetail
import media.watchmy.client.model.SelectWords
import media.watchmy.client.model.seasonName
import media.watchmy.client.model.watched
import media.watchmy.client.presentation.Load
import media.watchmy.client.presentation.select.BulkDeleteViewModel
import media.watchmy.client.presentation.select.EpisodePickActions
import media.watchmy.client.presentation.select.EpisodePickViewModel
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

private val Title = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 20.sp, color = WmmColors.Text)
private val Line = TextStyle(fontFamily = Inter, fontSize = 13.sp, color = WmmColors.TextMuted)
private val Row1 = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 15.sp, color = WmmColors.Text)

/**
 * Select episodes…: the season's episodes as a list with tick boxes, in a
 * sheet on a phone and a centered dialog on a tablet. The season tabs above
 * keep the selection across seasons, each saying how many of it are ticked;
 * Select all of the season comes first; Mark watched, Download and More
 * along the bottom. [reload] reads the show's page again after a mark.
 */
@Composable
fun EpisodePickSheet(state: EpisodePickViewModel.State, actions: EpisodePickActions, tablet: Boolean, reload: () -> Unit, modifier: Modifier = Modifier) {
    if (!state.open) return
    val body: @Composable () -> Unit = { EpisodePickBody(state, actions, reload, tablet, modifier) }
    if (tablet) {
        Dialog(onDismissRequest = actions::close, properties = DialogProperties(usePlatformDefaultWidth = false)) {
            Box(
                Modifier.padding(horizontal = 32.dp, vertical = 28.dp).widthIn(max = 640.dp).fillMaxWidth().fillMaxHeight()
                    .clip(RoundedCornerShape(28.dp)).background(WmmColors.Surface2),
            ) { body() }
        }
    } else {
        PhoneSheet(actions::close, body)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun PhoneSheet(onDismiss: () -> Unit, content: @Composable () -> Unit) {
    val sheet = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = sheet, containerColor = WmmColors.Surface2, contentWindowInsets = { androidx.compose.foundation.layout.WindowInsets(0) }) {
        content()
    }
}

@Composable
private fun EpisodePickBody(state: EpisodePickViewModel.State, actions: EpisodePickActions, reload: () -> Unit, tablet: Boolean, modifier: Modifier = Modifier) {
    // The sheet stands nearly the screen's height, the dialog the window's: the list fills it, the actions along the bottom.
    Column(modifier.fillMaxWidth().fillMaxHeight(if (tablet) 1f else 0.92f)) {
        // Close, the title and the count, read out as it changes.
        Row(Modifier.fillMaxWidth().padding(start = 4.dp, end = 16.dp, top = if (tablet) 12.dp else 0.dp), verticalAlignment = Alignment.CenterVertically) {
            WithName(SelectWords.CANCEL) {
                IconButton(onClick = actions::close, modifier = Modifier.size(48.dp)) { Icon(WmmIcons.Close, contentDescription = SelectWords.CANCEL, tint = WmmColors.Text) }
            }
            Column(Modifier.weight(1f).padding(start = 4.dp)) {
                Text(SelectWords.SELECT_EPISODES_TITLE, style = Title, modifier = Modifier.semantics { heading() })
                Text(state.countLabel, style = Line.copy(color = WmmColors.Accent, fontWeight = FontWeight.Medium), modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite })
            }
        }
        if (state.seasons.size > 1) SeasonTabs(state, actions)
        val listed = state.listed
        val load = state.episodes[state.tab]
        Column(Modifier.weight(1f)) {
            when (load) {
                is Load.Failed -> Text(load.message, style = Line.copy(color = WmmColors.Warn), modifier = Modifier.padding(24.dp))
                is Load.Ready -> {
                    SelectSeasonRow(state, actions, enabled = listed.isNotEmpty())
                    HorizontalDivider(color = WmmColors.Line2)
                    LazyColumn(Modifier.weight(1f).semantics { contentDescription = seasonName(state.tab) }) {
                        items(listed, key = { it.id }) { ep -> EpisodeTick(ep, ticked = ep.id in state.selection, onTick = { actions.tick(ep) }) }
                    }
                }
                else -> Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator(Modifier.size(28.dp), color = WmmColors.Accent, strokeWidth = 3.dp)
                }
            }
        }
        ActionsRow(state, actions, reload)
    }
}

/** The season tabs, each with how many of it are ticked. */
@Composable
private fun SeasonTabs(state: EpisodePickViewModel.State, actions: EpisodePickActions) {
    val ticked = state.picked.values.groupingBy { it.season }.eachCount()
    LazyRow(contentPadding = PaddingValues(horizontal = 16.dp, vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        items(state.seasons, key = { it.number }) { s ->
            val chosen = s.number == state.tab
            val n = ticked[s.number] ?: 0
            val name = seasonName(s.number)
            Row(
                Modifier.heightIn(min = 40.dp).clip(CircleShape)
                    .background(if (chosen) WmmColors.Accent.copy(alpha = 0.16f) else Color.Transparent)
                    .border(1.dp, if (chosen) WmmColors.Accent else WmmColors.Line2, CircleShape)
                    .clickable(role = Role.Tab) { actions.selectTab(s.number) }
                    .semantics { contentDescription = if (n > 0) "$name, $n selected" else name }
                    .padding(horizontal = 14.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(name, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, color = if (chosen) WmmColors.Accent else WmmColors.TextSoft))
                if (n > 0) {
                    Box(Modifier.clip(CircleShape).background(WmmColors.Accent).padding(horizontal = 7.dp, vertical = 1.dp)) {
                        Text("$n", style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 12.sp, color = WmmColors.OnAccent))
                    }
                }
            }
        }
    }
}

/** Select all of Season 2, ticked, partly ticked or not, with "6 of 10". */
@Composable
private fun SelectSeasonRow(state: EpisodePickViewModel.State, actions: EpisodePickActions, enabled: Boolean) {
    val total = state.listed.size
    val here = state.tickedHere
    val box = when {
        total > 0 && here == total -> ToggleableState.On
        here > 0 -> ToggleableState.Indeterminate
        else -> ToggleableState.Off
    }
    Row(
        Modifier.fillMaxWidth().heightIn(min = 56.dp).triStateToggleable(state = box, enabled = enabled, role = Role.Checkbox, onClick = actions::toggleSeason)
            .padding(horizontal = 20.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        TickBox(box)
        Text(SelectWords.selectAllOf(seasonName(state.tab)), style = Row1, modifier = Modifier.weight(1f))
        Text(SelectWords.ofSeason(here, total), style = Line)
    }
}

/** One episode: its box, "6. The Bar", the air date and length, what is left of a partway one, and its watched mark. */
@Composable
private fun EpisodeTick(ep: EpisodeDetail, ticked: Boolean, onTick: () -> Unit) {
    val left = ep.watch?.takeIf { !it.completed && it.positionMs > 0 && it.durationMs > it.positionMs }?.let { ((it.durationMs - it.positionMs) / 60_000).coerceAtLeast(1) }
    Row(
        Modifier.fillMaxWidth().heightIn(min = 64.dp).toggleable(value = ticked, role = Role.Checkbox, onValueChange = { onTick() })
            .semantics { if (ep.watched) stateDescription = (if (ticked) "Selected" else "Not selected") + ", watched" }
            .padding(horizontal = 20.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        TickBox(if (ticked) ToggleableState.On else ToggleableState.Off)
        Column(Modifier.weight(1f)) {
            Text("${ep.number}. ${ep.title}", style = Row1, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(listOfNotNull(ep.airDate?.let(::airDay), ep.runtimeMin?.let { "$it min" }).joinToString(" · "), style = Line, maxLines = 1)
        }
        left?.let { Text("$it min left", style = Line) }
        if (ep.watched) Icon(WmmIcons.Watched, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.size(20.dp))
    }
}

/** The list's tick box: gold with a tick, gold with a dash for some, or an empty square. */
@Composable
private fun TickBox(state: ToggleableState) {
    val on = state != ToggleableState.Off
    Box(
        Modifier.size(22.dp).clip(RoundedCornerShape(5.dp))
            .background(if (on) WmmColors.Accent else Color.Transparent)
            .border(2.dp, if (on) WmmColors.Accent else WmmColors.TextMuted, RoundedCornerShape(5.dp)),
        contentAlignment = Alignment.Center,
    ) {
        when (state) {
            ToggleableState.On -> Icon(WmmIcons.Chosen, contentDescription = null, tint = WmmColors.OnAccent, modifier = Modifier.size(16.dp))
            ToggleableState.Indeterminate -> Box(Modifier.size(width = 10.dp, height = 2.dp).background(WmmColors.OnAccent))
            ToggleableState.Off -> Unit
        }
    }
}

/** Mark watched (or Mark unwatched), Download and More along the sheet's foot. */
@Composable
private fun ActionsRow(state: EpisodePickViewModel.State, actions: EpisodePickActions, reload: () -> Unit) {
    val enabled = state.count > 0 && !state.busy
    Column(Modifier.fillMaxWidth().background(WmmColors.Surface3)) {
        HorizontalDivider(color = WmmColors.Line2)
        Row(Modifier.fillMaxWidth().navigationBarsPadding().heightIn(min = 72.dp).padding(horizontal = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            SheetAction(
                if (state.markUnwatched) SelectWords.MARK_UNWATCHED else SelectWords.MARK_WATCHED,
                if (state.markUnwatched) WmmIcons.MarkUnwatched else WmmIcons.Watched,
                enabled,
            ) { actions.mark(!state.markUnwatched, reload) }
            if (state.downloadsOn) SheetAction(SelectWords.DOWNLOAD, WmmIcons.Download, enabled && state.canDownload, actions::download)
            if (state.hideOn || state.deleteOn) {
                var open by remember { mutableStateOf(false) }
                Box(Modifier.weight(1f)) {
                    Row { SheetAction(SelectWords.MORE, WmmIcons.More, enabled && state.hasMore) { open = true } }
                    DropdownMenu(expanded = open, onDismissRequest = { open = false }, containerColor = WmmColors.Surface3, modifier = Modifier.widthIn(min = 280.dp)) {
                        if (state.canRemoveFromContinue) {
                            DropdownMenuItem(
                                text = { Text(SelectWords.REMOVE_FROM_CONTINUE, style = Row1) },
                                leadingIcon = { MenuPicture(WmmIcons.Hide) },
                                onClick = {
                                    open = false
                                    actions.removeFromContinue(reload)
                                },
                            )
                        }
                        if (state.canDelete) {
                            if (state.canRemoveFromContinue) HorizontalDivider(color = WmmColors.Line2)
                            DropdownMenuItem(
                                text = { Text(SelectWords.DELETE, style = Row1.copy(color = DeleteText)) },
                                leadingIcon = { Icon(WmmIcons.Delete, contentDescription = null, tint = DeleteText, modifier = Modifier.size(20.dp)) },
                                onClick = {
                                    open = false
                                    actions.delete()
                                },
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun RowScope.SheetAction(label: String, icon: ImageVector, enabled: Boolean, onClick: () -> Unit) {
    Column(
        Modifier.weight(1f).heightIn(min = 60.dp).clip(RoundedCornerShape(16.dp)).clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .alpha(if (enabled) 1f else 0.4f).padding(vertical = 6.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterVertically),
    ) {
        Icon(icon, contentDescription = null, tint = WmmColors.Text, modifier = Modifier.size(24.dp))
        Text(label, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 12.sp, color = WmmColors.Text), maxLines = 1)
    }
}

/** "Mar 6, 2023" from the air date's ISO day; the day itself where it can't be read. */
private fun airDay(iso: String): String = runCatching {
    val d = java.time.LocalDate.parse(iso.take(10))
    d.format(java.time.format.DateTimeFormatter.ofPattern("MMM d, yyyy", java.util.Locale.US))
}.getOrDefault(iso)

/**
 * The episodes sheet and its delete dialog for a show's page: [show] names
 * the show in the dialog's title. The dialog asks the server what goes, and
 * once confirmed the run's line takes over and the sheet closes.
 */
@Composable
fun EpisodePickDelete(state: EpisodePickViewModel.State, actions: EpisodePickActions, show: String) {
    val picked = state.deleting ?: return
    val services = LocalAppServices.current
    val frame = LocalSelectFrame.current
    val user by services.auth.user.collectAsStateWithLifecycle()
    val deleting = viewModel(key = "episodes-delete") { BulkDeleteViewModel(services.deletes) }
    val step by deleting.state.collectAsStateWithLifecycle()
    LaunchedEffect(picked) { deleting.open(picked) }
    val started = (step.step as? BulkDeleteViewModel.Step.Started)?.run
    LaunchedEffect(started) {
        if (started != null) {
            frame?.started(started)
            deleting.close()
            actions.deleteClosed(true)
        }
    }
    val listed = remember(picked) { BulkDeleteWords.episodeRuns(actions.deletingEpisodes()) }
    BulkDeleteDialog(
        state = step,
        userName = user?.name,
        show = show,
        listed = listed,
        onKeep = deleting::setKeep,
        onExclude = deleting::setExclude,
        onPassword = deleting::setPassword,
        onDelete = deleting::delete,
        onCancel = {
            deleting.close()
            actions.deleteClosed(false)
        },
    )
}
