package media.watchmy.client.mobile.select

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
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
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import media.watchmy.client.mobile.components.CardAction
import media.watchmy.client.mobile.components.GoldTextButton
import media.watchmy.client.mobile.components.MenuPicture
import media.watchmy.client.mobile.components.WithName
import media.watchmy.client.model.SelectWords
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

/**
 * What the selection's bars show: the count, Select all (or its second
 * step, "Select all 236", or nothing once it has nothing left to take), and
 * the actions that apply to at least one ticked title. [more] is what More
 * holds, Delete… last; an empty list leaves More out.
 */
@Immutable
data class SelectBar(
    val count: String,
    val selectAll: String?,
    val markUnwatched: Boolean,
    val watchlist: Boolean,
    val download: Boolean,
    val more: List<CardAction>,
    /** Something is ticked and nothing is going: the actions can be pressed. */
    val enabled: Boolean,
)

/** The bar's actions. */
@Immutable
data class SelectBarActions(
    val onCancel: () -> Unit,
    val onSelectAll: () -> Unit,
    val onMark: () -> Unit,
    val onWatchlist: () -> Unit,
    val onDownload: () -> Unit,
)

private val CountStyle = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 20.sp, color = WmmColors.Text)
private val ActionWord = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 12.sp)

/** The selection's color behind the bars: lighter than the page, so the mode reads at a glance. */
internal val SelectGround = WmmColors.Surface2

/**
 * A phone's top bar while selecting, in the place of the page's: close
 * (Cancel), the count, read out when it changes, and Select all.
 */
@Composable
fun SelectTopBar(bar: SelectBar, actions: SelectBarActions, modifier: Modifier = Modifier) {
    Row(
        modifier.fillMaxWidth().background(SelectGround).statusBarsPadding().height(64.dp).padding(start = 4.dp, end = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        WithName(SelectWords.CANCEL) {
            IconButton(onClick = actions.onCancel, modifier = Modifier.size(48.dp)) {
                Icon(WmmIcons.Close, contentDescription = SelectWords.CANCEL, tint = WmmColors.Text)
            }
        }
        Text(
            bar.count,
            style = CountStyle,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f).padding(start = 8.dp).semantics { liveRegion = LiveRegionMode.Polite },
        )
        bar.selectAll?.let { GoldTextButton(it, actions.onSelectAll) }
    }
}

/**
 * A phone's bottom bar of worded actions while selecting, in the place of
 * the tabs: Mark watched (or Mark unwatched), Watchlist, Download and More,
 * each where it applies. With nothing ticked they are dimmed.
 */
@Composable
fun SelectActionBar(bar: SelectBar, actions: SelectBarActions, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxWidth().background(SelectGround)) {
        HorizontalDivider(thickness = 1.dp, color = WmmColors.Line)
        Row(
            Modifier.fillMaxWidth().navigationBarsPadding().height(80.dp).padding(horizontal = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceEvenly,
        ) {
            // Each action takes an equal share of the bar, More's menu included.
            BarAction(markLabel(bar), markIcon(bar), bar.enabled, actions.onMark, Modifier.weight(1f))
            if (bar.watchlist) BarAction(SelectWords.WATCHLIST, WmmIcons.Watchlist, bar.enabled, actions.onWatchlist, Modifier.weight(1f), spoken = SelectWords.ADD_TO_WATCHLIST)
            if (bar.download) BarAction(SelectWords.DOWNLOAD, WmmIcons.Download, bar.enabled, actions.onDownload, Modifier.weight(1f))
            if (bar.more.isNotEmpty()) {
                MoreAction(bar, Modifier.weight(1f)) { open -> BarAction(SelectWords.MORE, WmmIcons.More, bar.enabled, open, Modifier.fillMaxWidth()) }
            }
        }
    }
}

/**
 * A tablet's top bar while selecting, beside the rail: close, the count,
 * Select all, and the actions in words ("Add to watchlist…" in full).
 */
@Composable
fun TabletSelectBar(bar: SelectBar, actions: SelectBarActions, modifier: Modifier = Modifier) {
    Row(
        modifier.fillMaxWidth().background(SelectGround).statusBarsPadding().heightIn(min = 72.dp).padding(start = 8.dp, end = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        WithName(SelectWords.CANCEL) {
            IconButton(onClick = actions.onCancel, modifier = Modifier.size(48.dp)) {
                Icon(WmmIcons.Close, contentDescription = SelectWords.CANCEL, tint = WmmColors.Text)
            }
        }
        Text(bar.count, style = CountStyle, maxLines = 1, modifier = Modifier.padding(horizontal = 8.dp).semantics { liveRegion = LiveRegionMode.Polite })
        bar.selectAll?.let { GoldTextButton(it, actions.onSelectAll) }
        Spacer(Modifier.weight(1f))
        ToolButton(markLabel(bar), markIcon(bar), bar.enabled, actions.onMark)
        if (bar.watchlist) ToolButton(SelectWords.ADD_TO_WATCHLIST, WmmIcons.Watchlist, bar.enabled, actions.onWatchlist)
        if (bar.download) ToolButton(SelectWords.DOWNLOAD, WmmIcons.Download, bar.enabled, actions.onDownload)
        if (bar.more.isNotEmpty()) MoreAction(bar) { open -> ToolButton(SelectWords.MORE, WmmIcons.More, bar.enabled, open) }
    }
}

private fun markLabel(bar: SelectBar) = if (bar.markUnwatched) SelectWords.MARK_UNWATCHED else SelectWords.MARK_WATCHED

private fun markIcon(bar: SelectBar) = if (bar.markUnwatched) WmmIcons.MarkUnwatched else WmmIcons.Watched

/** One of a phone bar's actions: its picture over its word. */
@Composable
private fun BarAction(label: String, icon: ImageVector, enabled: Boolean, onClick: () -> Unit, modifier: Modifier = Modifier, spoken: String = label) {
    Column(
        modifier.heightIn(min = 64.dp).clip(RoundedCornerShape(16.dp))
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .semantics { contentDescription = spoken }
            .alpha(if (enabled) 1f else 0.4f)
            .padding(vertical = 8.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterVertically),
    ) {
        Icon(icon, contentDescription = null, tint = WmmColors.Text, modifier = Modifier.size(24.dp))
        Text(label, style = ActionWord, color = WmmColors.Text, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** One of a tablet bar's actions: its picture beside its word. */
@Composable
private fun ToolButton(label: String, icon: ImageVector, enabled: Boolean, onClick: () -> Unit) {
    Row(
        Modifier.heightIn(min = 48.dp).clip(CircleShape).clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .alpha(if (enabled) 1f else 0.4f).padding(horizontal = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(icon, contentDescription = null, tint = WmmColors.Text, modifier = Modifier.size(20.dp))
        Text(label, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, color = WmmColors.Text), maxLines = 1)
    }
}

/** More, and the menu it opens: Remove from Continue watching, a line, then Delete…. */
@Composable
private fun MoreAction(bar: SelectBar, modifier: Modifier = Modifier, button: @Composable (open: () -> Unit) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box(modifier) {
        button { open = true }
        DropdownMenu(
            expanded = open,
            onDismissRequest = { open = false },
            containerColor = WmmColors.Surface3,
            modifier = Modifier.widthIn(min = 260.dp),
        ) {
            bar.more.forEachIndexed { i, action ->
                if (i > 0 && action.label == SelectWords.DELETE) HorizontalDivider(color = WmmColors.Line2)
                DropdownMenuItem(
                    text = { Text(action.label, style = TextStyle(fontFamily = Inter, fontSize = 15.sp, color = if (action.label == SelectWords.DELETE) DeleteText else WmmColors.Text)) },
                    leadingIcon = { MenuPicture(action.icon) },
                    onClick = {
                        open = false
                        action.onClick()
                    },
                )
            }
        }
    }
}

/** Delete…'s words in a menu, as the episode menu's Delete episode… is drawn. */
internal val DeleteText = Color(0xFFFCA5A5)
