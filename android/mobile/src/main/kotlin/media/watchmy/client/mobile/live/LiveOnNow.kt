package media.watchmy.client.mobile.live

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.items as gridItems
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LiveClockFormat
import media.watchmy.client.model.onAt
import media.watchmy.client.presentation.live.OnNow
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

/**
 * What On now lists: [last], Last channel, first when there is one, then
 * every channel in channel order. [watchingId] is the channel playing and
 * [tuningId] the one a change is tuning; each is marked so.
 */
@Immutable
internal data class OnNowEntries(
    val last: LiveChannel?,
    val channels: List<LiveChannel>,
    val watchingId: String?,
    val tuningId: String?,
    val listings: Boolean,
)

/**
 * On now: Last channel, then each channel with what is on, the time left and
 * what comes next ("48 min left · then Night Ferry at 9:00"). A tap picks the
 * channel at once; moving through the list tunes nothing. Without listings a
 * channel is its number and name.
 */
internal fun LazyListScope.onNowEntries(
    entries: OnNowEntries,
    now: Long,
    format: LiveClockFormat,
    onLast: (LiveChannel) -> Unit,
    onPick: (LiveChannel) -> Unit,
    pictureWidth: Dp = 104.dp,
) {
    entries.last?.let { last -> item(OnNow.LAST) { LastChannelRow(last, now, onClick = { onLast(last) }, pictureWidth = pictureWidth) } }
    items(entries.channels, key = { it.id }) { channel -> OnNowEntry(channel, entries, now, format, onPick, pictureWidth) }
}

/** [onNowEntries] in a grid: a foldable's flat half lists On now in two columns. */
internal fun LazyGridScope.onNowEntries(
    entries: OnNowEntries,
    now: Long,
    format: LiveClockFormat,
    onLast: (LiveChannel) -> Unit,
    onPick: (LiveChannel) -> Unit,
    pictureWidth: Dp = 104.dp,
) {
    entries.last?.let { last -> item(OnNow.LAST) { LastChannelRow(last, now, onClick = { onLast(last) }, pictureWidth = pictureWidth) } }
    gridItems(entries.channels, key = { it.id }) { channel -> OnNowEntry(channel, entries, now, format, onPick, pictureWidth) }
}

/** A channel in On now, marked Watching or Tuning when it is the one playing or being tuned. */
@Composable
private fun OnNowEntry(channel: LiveChannel, entries: OnNowEntries, now: Long, format: LiveClockFormat, onPick: (LiveChannel) -> Unit, pictureWidth: Dp) {
    val tag = when (channel.id) {
        entries.tuningId -> "Tuning"
        entries.watchingId -> "Watching"
        else -> null
    }
    if (entries.listings) {
        OnNowRow(
            channel, now, format, watching = tag != null, onClick = { onPick(channel) }, pictureWidth = pictureWidth,
            watchingLabel = tag ?: "Watching", description = onNowSpoken(channel, tag, now, format), then = true,
        )
    } else {
        LiveChannelRow(channel, selected = tag != null, onClick = { onPick(channel) }, selectedLabel = tag ?: "Watching", modifier = Modifier.padding(horizontal = 12.dp, vertical = 3.dp))
    }
}

/** "Watching 4.1 NFLD, Valley Bake-Off, 18 min left, then Quiz Parlor at 8:30", or Watch or Tuning first. */
private fun onNowSpoken(channel: LiveChannel, tag: String?, now: Long, format: LiveClockFormat): String =
    "${tag ?: "Watch"} ${channel.number} ${channel.name}" +
        (channel.onAt(now)?.let { ", ${it.title}" } ?: "") +
        (onNowThen(channel, now, format)?.let { ", " + it.replace(" · ", ", ") } ?: "")

/** On now's first entry: the channel watched before this one, and what is on it. A tap goes back to it. */
@Composable
internal fun LastChannelRow(channel: LiveChannel, now: Long, onClick: () -> Unit, modifier: Modifier = Modifier, pictureWidth: Dp = 104.dp) {
    val on = channel.onAt(now)
    Row(
        modifier.fillMaxWidth().clickable(role = Role.Button, onClick = onClick)
            .semantics(mergeDescendants = true) { contentDescription = "Last channel, ${channel.number} ${channel.name}" + (on?.let { ", ${it.title}" } ?: "") }
            .padding(horizontal = 12.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.width(pictureWidth).aspectRatio(16f / 9f).clip(RoundedCornerShape(6.dp)).background(WmmColors.Surface2), contentAlignment = Alignment.Center) {
            Icon(WmmIcons.FromTheStart, contentDescription = null, tint = WmmColors.Text, modifier = Modifier.size(22.dp))
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text("Last channel", color = WmmColors.Text, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, maxLines = 1)
            Text("${channel.number} ${channel.name}" + (on?.let { " · ${it.title}" } ?: ""), color = WmmColors.TextMuted, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}
