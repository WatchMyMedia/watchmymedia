package media.watchmy.client.tv.components

import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Icon
import androidx.tv.material3.Text
import media.watchmy.client.ui.LocalFireTv
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

/**
 * A key on the remote, as a hint draws it in its cap: the picture the
 * remote prints on it (the arrows, Back, Play/Pause), or its word where it
 * prints one (OK). [spoken] is what TalkBack calls it.
 */
internal enum class RemoteKey(val word: String?, val pictures: List<ImageVector>, val spoken: String) {
    Ok("OK", emptyList(), "OK"),
    HoldOk("Hold OK", emptyList(), "Hold OK"),

    /** A Fire TV remote's Menu key, which Google TV's remotes don't have ([onThisTv]). */
    Menu(null, listOf(WmmIcons.KeyMenu), "Menu"),
    Back(null, listOf(WmmIcons.KeyBack), "Back"),
    PlayPause(null, listOf(WmmIcons.KeyPlayPause), "Play/Pause"),
    LeftRight(null, listOf(WmmIcons.KeyLeft, WmmIcons.KeyRight), "Left and Right"),
    UpDown(null, listOf(WmmIcons.KeyUp, WmmIcons.KeyDown), "Up and Down"),
    LeftUpDown(null, listOf(WmmIcons.KeyLeft, WmmIcons.KeyUp, WmmIcons.KeyDown), "Left, Up and Down"),
    Left(null, listOf(WmmIcons.KeyLeft), "Left"),
    Up(null, listOf(WmmIcons.KeyUp), "Up"),
    Down(null, listOf(WmmIcons.KeyDown), "Down"),
    Right(null, listOf(WmmIcons.KeyRight), "Right"),

    /** The on-screen keyboard's Delete a letter key, held. */
    HoldDeleteLetter("Hold", listOf(WmmIcons.DeleteLetter), "Hold Delete a letter"),
}

/**
 * One key and what it does: only for what a key does that no button on the
 * screen shows. [holdOnly] is for a held OK that the Menu key doesn't
 * match: a banner that never has the focus, or a hold that does something
 * at once ([AtOnce]).
 */
@Immutable
internal data class KeyHint(val key: RemoteKey, val does: String, val holdOnly: Boolean = false)

/**
 * The key a hint names on this TV. A Fire TV's remote has a Menu key, which
 * does what holding OK does and at once ([FocusableBox]), so there it is the
 * one to name, unless the hint is [holdOnly]. Holding OK still works.
 */
@Composable
@ReadOnlyComposable
internal fun RemoteKey.onThisTv(holdOnly: Boolean = false): RemoteKey = if (this == RemoteKey.HoldOk && !holdOnly && LocalFireTv.current) RemoteKey.Menu else this

/**
 * The keys' hints, one bar for every screen and panel: each key in its cap,
 * then what it does, in a line ([vertical] stacks them where a line would
 * run into what is beside it). [strong] draws the words brighter, for a
 * hint inside a card or banner rather than at a screen's foot, and [onVideo]
 * is for one right on a playing video.
 */
@Composable
internal fun HintBar(hints: List<KeyHint>, modifier: Modifier = Modifier, vertical: Boolean = false, strong: Boolean = false, onVideo: Boolean = false) {
    val items: @Composable () -> Unit = {
        hints.forEach { hint ->
            Row(Modifier.semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                KeyCap(hint.key.onThisTv(hint.holdOnly), color = if (onVideo) TvPalette.OnVideo else WmmColors.TextSoft)
                Text(
                    hint.does,
                    style = if (strong) TvType.Caption.copy(fontWeight = FontWeight.SemiBold) else TvType.Caption,
                    color = if (strong) WmmColors.Text else if (onVideo) TvPalette.OnVideo else TvPalette.Muted,
                    maxLines = if (vertical) 2 else 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
    if (vertical) {
        Column(modifier, verticalArrangement = Arrangement.spacedBy(10.dp)) { items() }
    } else {
        Row(modifier, horizontalArrangement = Arrangement.spacedBy(40.dp), verticalAlignment = Alignment.CenterVertically) { items() }
    }
}

/** "Back" and Close: the hint at the foot of a side panel. */
@Composable
internal fun BackClosesHint(modifier: Modifier = Modifier) {
    HintBar(listOf(KeyHint(RemoteKey.Back, "Close")), modifier)
}

/** A key's cap (`.kc`): a rounded outline at least 44 by 40, holding the key's word or pictures. */
@Composable
internal fun KeyCap(key: RemoteKey, modifier: Modifier = Modifier, color: Color = WmmColors.TextSoft) {
    Row(
        modifier
            .defaultMinSize(minWidth = 44.dp)
            .heightIn(min = 40.dp)
            .border(2.dp, TvPalette.Line3, RoundedCornerShape(10.dp))
            .padding(horizontal = 10.dp)
            .clearAndSetSemantics { contentDescription = key.spoken },
        horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        key.word?.let { Text(it, style = TvType.Caption.copy(fontWeight = FontWeight.Bold), color = color, maxLines = 1) }
        key.pictures.forEach { Icon(it, contentDescription = null, tint = color, modifier = Modifier.size(22.dp)) }
    }
}
