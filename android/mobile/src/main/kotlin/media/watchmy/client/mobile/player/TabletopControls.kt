package media.watchmy.client.mobile.player

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import media.watchmy.client.mobile.components.CastButton
import media.watchmy.client.model.PlaybackProgress
import media.watchmy.client.model.PlayerUiState
import media.watchmy.client.model.tracks
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

/** Where the tabletop's flat half is wide enough for its two-column layout: the inner screen of a book-style foldable. */
internal val TabletopWide = 600.dp

/**
 * The controls on the half of a foldable that lies flat, under the picture
 * standing up: Close, the title, the stream, Cast, picture in picture and
 * Use the whole screen along the top; the scrubber; back 10 seconds, play
 * or pause, forward 10 seconds, and Next episode; then [tabs] and the
 * chosen [tab]'s [content]. They stay shown, since they cover nothing. A
 * flip phone's narrower half keeps Close, the title, Cast and Use the whole
 * screen, and lists one column. The answer to a question about the scene
 * ([answer]) takes the tabs' place while it is open.
 */
@Composable
internal fun TabletopControls(
    state: PlayerUiState,
    progress: () -> PlaybackProgress,
    actions: ControlsActions,
    tabs: List<TabletopTab>,
    tab: TabletopTab,
    onTab: (TabletopTab) -> Unit,
    onWholeScreen: () -> Unit,
    content: @Composable (TabletopTab, Boolean, Modifier) -> Unit,
    modifier: Modifier = Modifier,
    questions: (@Composable (Modifier) -> Unit)? = null,
    answer: (@Composable (Modifier) -> Unit)? = null,
) {
    BoxWithConstraints(
        modifier.background(WmmColors.Ground).windowInsetsPadding(playerControlsInsets.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom)),
    ) {
        val wide = maxWidth >= TabletopWide
        val side = if (wide) 24.dp else 16.dp
        Column(
            Modifier.fillMaxSize().padding(start = side, end = side, top = if (wide) 12.dp else 6.dp, bottom = if (wide) 14.dp else 16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            TabletopTopRow(state, actions, wide, onWholeScreen)
            questions?.invoke(Modifier.fillMaxWidth())
            ScrubberRow(
                progress = progress,
                segments = state.segments,
                trickplay = state.trickplay,
                chapters = state.chapters,
                onSeek = actions.onSeekTo,
                onScrubbing = actions.onScrubbing,
                onScrub = actions.onScrub,
                onScrubCancel = actions.onScrubCancel,
                modifier = Modifier.fillMaxWidth(),
            )
            Box(Modifier.fillMaxWidth().height(64.dp)) {
                Transport(state.status, actions, Modifier.align(Alignment.Center), overPicture = false, gap = if (wide) 56.dp else 40.dp)
                if (wide && state.nextEpisode != null) NextEpisodePill(actions.onPlayNext, Modifier.align(Alignment.CenterEnd))
            }
            if (answer != null) {
                answer(Modifier.weight(1f).fillMaxWidth())
            } else {
                if (tabs.size > 1) TabletopTabs(tabs, tab, wide, onTab, Modifier.fillMaxWidth())
                content(tab, wide, Modifier.weight(1f).fillMaxWidth())
            }
        }
    }
}

@Composable
private fun TabletopTopRow(state: PlayerUiState, actions: ControlsActions, wide: Boolean, onWholeScreen: () -> Unit) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(if (wide) 8.dp else 4.dp)) {
        RoundButton(WmmIcons.Expand, "Close the player", actions.onBack)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(1.dp)) {
            Text(state.title, style = PlayerType.Title.copy(fontSize = if (wide) 17.sp else 16.sp), maxLines = 1, overflow = TextOverflow.Ellipsis)
            state.subtitle?.let { Text(it, style = PlayerType.Subtitle.copy(fontSize = if (wide) 13.sp else 12.sp), maxLines = 1, overflow = TextOverflow.Ellipsis) }
        }
        if (wide) streamChip(state.tracks)?.let { StreamChip(it, Modifier.padding(end = 4.dp)) }
        if (state.canCast) CastButton(overArt = true)
        if (wide) actions.onPictureInPicture?.let { RoundButton(WmmIcons.PictureInPicture, "Picture in picture", it, iconSize = 22.dp) }
        RoundButton(WmmIcons.FullScreen, "Use the whole screen", onWholeScreen, iconSize = 22.dp)
    }
}

/** Next episode, at the end of the transport row. */
@Composable
private fun NextEpisodePill(onClick: () -> Unit, modifier: Modifier = Modifier) {
    Row(
        modifier.heightIn(min = 40.dp).clip(RoundedCornerShape(20.dp)).background(WmmColors.Line2).clickable(role = Role.Button, onClick = onClick).padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(WmmIcons.Next, contentDescription = null, tint = WmmColors.Text, modifier = Modifier.size(18.dp))
        Text("Next episode", style = PlayerType.Button.copy(fontSize = 14.sp), maxLines = 1)
    }
}

/**
 * Episodes, Audio & subtitles and Quality, one chosen: what shows under the
 * controls. Each tab takes room for its name, so Audio & subtitles fits a
 * flip phone's 360 dp, where thirds cut it short.
 */
@Composable
private fun TabletopTabs(tabs: List<TabletopTab>, tab: TabletopTab, wide: Boolean, onTab: (TabletopTab) -> Unit, modifier: Modifier = Modifier) {
    val shape = RoundedCornerShape(22.dp)
    Row(modifier.height(44.dp).clip(shape).border(1.dp, WmmColors.Line3, shape).selectableGroup()) {
        tabs.forEachIndexed { index, option ->
            if (index > 0) Box(Modifier.width(1.dp).fillMaxHeight().background(WmmColors.Line3))
            val selected = option == tab
            Box(
                Modifier.weight(option.title.length + 6f).fillMaxHeight()
                    .background(if (selected) WmmColors.Accent.copy(alpha = .18f) else Color.Transparent)
                    .selectable(selected, role = Role.Tab, onClick = { onTab(option) })
                    .padding(horizontal = 6.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(option.title, color = if (selected) WmmColors.Accent else WmmColors.TextSoft, fontSize = if (wide) 14.sp else 13.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, softWrap = false)
            }
        }
    }
}
