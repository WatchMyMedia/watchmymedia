package media.watchmy.client.tv.detail

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.Icon
import androidx.tv.material3.Text
import media.watchmy.client.model.CANT_DELETE_NOTE
import media.watchmy.client.model.DELETE_HISTORY_NOTE
import media.watchmy.client.model.EpisodeDetail
import media.watchmy.client.model.SelectWords
import media.watchmy.client.model.SeveralWords
import media.watchmy.client.model.ShowDetail
import media.watchmy.client.model.deleteEpisodeTitle
import media.watchmy.client.model.deleteEpisodeWhat
import media.watchmy.client.model.deleteWhere
import media.watchmy.client.model.episodeKicker
import media.watchmy.client.model.formatBytes
import media.watchmy.client.model.otherEpisodesLine
import media.watchmy.client.model.unreachableLines
import media.watchmy.client.presentation.detail.ShowPageViewModel
import media.watchmy.client.tv.components.InitialFocus
import media.watchmy.client.tv.components.TextBright
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvButtonSize
import media.watchmy.client.tv.components.TvButtonStyle
import media.watchmy.client.tv.components.TvDialog
import media.watchmy.client.tv.components.inter
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.TvPalette
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState

/**
 * Delete episode: what Sonarr will do, as
 * previewDelete says, with Cancel focused and Delete episode beside it; or,
 * for a file no Radarr or Sonarr manages, that WatchMyMedia can't, with OK.
 */
@Composable
internal fun DeleteDialog(show: ShowDetail, ep: EpisodeDetail, step: ShowPageViewModel.Deleting, onDelete: () -> Unit, onDismiss: () -> Unit, onRecordAgain: (Boolean) -> Unit = {}) {
    val confirm = step as? ShowPageViewModel.Deleting.Confirm
    val cant = step == ShowPageViewModel.Deleting.Cant
    val v = ep.versions.firstOrNull()
    val size = confirm?.preview?.sizeBytes?.takeIf { it > 0 } ?: v?.sizeBytes
    ConfirmDialog(
        title = deleteEpisodeTitle(ep.title),
        kicker = episodeKicker(show.title, ep.season, ep.number),
        file = v?.let { it.label to formatBytes(size ?: it.sizeBytes) },
        confirm = if (cant) null else "Delete episode",
        confirmIcon = WmmIcons.Delete,
        confirmEnabled = confirm != null && !confirm.busy && (confirm.preview.recording || confirm.preview.reachable.isNotEmpty()),
        dismiss = if (cant) "OK" else "Cancel",
        busy = confirm?.busy == true,
        onConfirm = onDelete,
        onDismiss = onDismiss,
    ) {
        when (step) {
            ShowPageViewModel.Deleting.Checking -> CircularProgressIndicator(color = WmmColors.Accent, trackColor = WmmColors.Line2, strokeWidth = 4.dp, modifier = Modifier.size(40.dp))
            ShowPageViewModel.Deleting.Cant -> Body(CANT_DELETE_NOTE)
            is ShowPageViewModel.Deleting.Confirm -> {
                val apps = step.preview.reachable
                if (step.preview.recording) {
                    Body("WatchMyMedia will delete the files it recorded. This can’t be undone.")
                    // A check box: the tick shows while it is on; TalkBack hears it as checked or not.
                    val dontRecord = !step.recordAgain
                    TvButton(
                        "Don’t record it again",
                        { onRecordAgain(!step.recordAgain) },
                        Modifier.semantics {
                            role = Role.Checkbox
                            toggleableState = ToggleableState(dontRecord)
                        },
                        enabled = !step.busy,
                        size = TvButtonSize.Medium,
                        icon = if (dontRecord) WmmIcons.Chosen else null,
                        iconTint = WmmColors.Accent,
                    )
                } else Body(listOf(deleteEpisodeWhat(apps), deleteWhere(apps)).filter { it.isNotEmpty() }.joinToString(" "))
                otherEpisodesLine(apps)?.let { Body(it) }
                unreachableLines(step.preview.apps).forEach { Body(it, WmmColors.Warn) }
                Body(DELETE_HISTORY_NOTE, WmmColors.TextSoft)
            }
        }
    }
}

/**
 * A centred confirmation over the page: [title], [kicker] and the [file],
 * then [body] and the buttons, focus starting on [dismiss] (Cancel, or OK
 * when there is nothing to confirm).
 */
@Composable
internal fun ConfirmDialog(
    title: String,
    kicker: String,
    file: Pair<String, String>?,
    confirm: String?,
    confirmIcon: ImageVector,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
    confirmEnabled: Boolean = true,
    dismiss: String = "Cancel",
    busy: Boolean = false,
    body: @Composable () -> Unit,
) {
    val cancel = remember { FocusRequester() }
    TvDialog(onDismiss = { if (!busy) onDismiss() }) {
        Box(Modifier.fillMaxSize().background(TvPalette.Dim), contentAlignment = Alignment.Center) {
            Column(
                Modifier
                    .width(1000.dp)
                    .background(WmmColors.Surface, RoundedCornerShape(28.dp))
                    .border(2.dp, TvPalette.Line, RoundedCornerShape(28.dp))
                    .padding(56.dp),
                verticalArrangement = Arrangement.spacedBy(24.dp),
            ) {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(title, style = TvType.Title, color = WmmColors.Text, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    Text(kicker, style = TvType.Second, color = TvPalette.Muted)
                }
                if (file != null) {
                    Row(
                        Modifier.fillMaxWidth().background(WmmColors.Ground, RoundedCornerShape(12.dp)).border(1.dp, WmmColors.Line2, RoundedCornerShape(12.dp)).padding(horizontal = 20.dp, vertical = 16.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(14.dp),
                    ) {
                        Icon(WmmIcons.File, contentDescription = null, tint = WmmColors.TextMuted, modifier = Modifier.size(24.dp))
                        Text(file.first, style = inter(22.sp).copy(fontFamily = FontFamily.Monospace), color = WmmColors.TextSoft, modifier = Modifier.weight(1f))
                        Text(file.second, style = inter(22.sp), color = WmmColors.TextMuted)
                    }
                }
                body()
                Row(Modifier.padding(top = 12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                    TvButton(dismiss, { if (!busy) onDismiss() }, Modifier.focusRequester(cancel), size = TvButtonSize.Large)
                    if (confirm != null) TvButton(confirm, onConfirm, style = TvButtonStyle.Danger, size = TvButtonSize.Large, icon = confirmIcon, enabled = confirmEnabled)
                }
            }
        }
        InitialFocus(cancel)
    }
}

@Composable
internal fun Body(text: String, color: Color = TextBright) {
    Text(text, style = TvType.Body, color = color)
}

/**
 * Mark watched up to here's question: a remote can't reach a toast's Undo,
 * so the TV asks once. [count] is how many it marks, once the server has
 * counted; focus starts on Mark watched, and Back is Cancel.
 */
@Composable
internal fun UpToHereDialog(count: Int?, season: Int, episode: Int, onMark: () -> Unit, onDismiss: () -> Unit) {
    val mark = remember { FocusRequester() }
    TvDialog(onDismiss = onDismiss) {
        Box(Modifier.fillMaxSize().background(TvPalette.Dim), contentAlignment = Alignment.Center) {
            Column(
                Modifier
                    .width(1000.dp)
                    .background(WmmColors.Surface, RoundedCornerShape(28.dp))
                    .border(2.dp, TvPalette.Line, RoundedCornerShape(28.dp))
                    .padding(56.dp),
                verticalArrangement = Arrangement.spacedBy(24.dp),
            ) {
                Text(count?.let(SeveralWords::upToHereQuestion) ?: "${SeveralWords.UP_TO_HERE}?", style = TvType.Title, color = WmmColors.Text, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Body(SeveralWords.upToHereCovers(season, episode))
                Row(Modifier.padding(top = 12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                    TvButton(SelectWords.MARK_WATCHED, onMark, Modifier.focusRequester(mark), style = TvButtonStyle.Primary, size = TvButtonSize.Large, icon = WmmIcons.Watched)
                    TvButton(SelectWords.CANCEL, onDismiss, size = TvButtonSize.Large)
                }
            }
        }
        InitialFocus(mark)
    }
}
