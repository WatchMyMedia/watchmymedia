package media.watchmy.client.mobile.settings

import android.provider.Settings
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.foundation.text.selection.TextSelectionColors
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import media.watchmy.client.mobile.components.IconTile
import media.watchmy.client.mobile.components.ListRow
import media.watchmy.client.mobile.components.WithName
import media.watchmy.client.model.GroupHit
import media.watchmy.client.model.ItemHit
import media.watchmy.client.model.Marked
import media.watchmy.client.model.NO_SETTINGS_MATCH_HELP
import media.watchmy.client.model.SEARCH_SETTINGS
import media.watchmy.client.model.SERVER_SETTING_POINTER
import media.watchmy.client.model.SearchResult
import media.watchmy.client.model.SettingsGroup
import media.watchmy.client.model.inTheWebApp
import media.watchmy.client.model.matchSpoken
import media.watchmy.client.model.noSettingsMatch
import media.watchmy.client.model.parts
import media.watchmy.client.model.resultCount
import media.watchmy.client.model.serverSettingsPointerLine
import media.watchmy.client.model.settingsGroupOf
import media.watchmy.client.model.webServerTab
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

// Search settings on the phone and the tablet: the field at the top of the
// menu, the menu filtered under it, and a match opening its page with the
// setting brought into view inside a ring for two seconds.

/** A setting search opened: its group, and the setting on its page ([anchor]), or null for the group itself. */
data class SettingsTarget(val group: SettingsGroup, val anchor: String?)

/**
 * What Search settings holds while Settings is open, above Settings' own
 * screens so it lasts as pages open and close: the text typed, whether the
 * phone's bar is the field, the match last opened (marked in the list) and
 * the setting the page that opens is to bring into view. Leaving Settings
 * forgets it ([forget]).
 */
@Stable
class SettingsSearchState internal constructor(text: String, active: Boolean, opened: SettingsTarget?) {
    val input = TextFieldState(text)

    /** On a phone, the bar is the field (from a tap on Search settings until Back or the arrow closes it). */
    var active by mutableStateOf(active)

    /** The field is to take the keyboard when it is next drawn: the search was just opened, not come back to. */
    var focusNext by mutableStateOf(false)

    /** The match last opened, marked among the matches. */
    var opened by mutableStateOf(opened)
        private set

    /** The setting the page that opens next brings into view and rings, once. */
    var target by mutableStateOf<Reveal?>(null)
        private set

    /** What is typed. */
    val typed: String get() = input.text.toString()

    /** Opens [to] from a match: its page then brings it into view. */
    fun open(to: SettingsTarget) {
        opened = to
        target = Reveal(to, ++shown)
    }

    /** A group opened from the menu as always, not from a match: nothing to bring into view. */
    fun browse() {
        target = null
    }

    /** The ring has been shown for [reveal]. */
    fun revealed(reveal: Reveal) {
        if (target == reveal) target = null
    }

    /** Clears the field and brings the whole menu back; the open page stays open. */
    fun clear() {
        input.clearText()
        opened = null
    }

    /** Closes the search: the phone's bar is Settings' again, and the field is empty. */
    fun close() {
        clear()
        active = false
    }

    /** Leaving Settings forgets what was typed. */
    fun forget() {
        close()
        target = null
    }

    private var shown = 0

    /** One opening of a match, told apart from the last so the same match opened again rings again. */
    data class Reveal(val to: SettingsTarget, val serial: Int)

    internal companion object {
        val Saver: Saver<SettingsSearchState, Any> = Saver(
            save = { listOf(it.typed, it.active, it.opened?.group?.name, it.opened?.anchor) },
            restore = {
                val saved = it as List<*>
                val group = (saved[2] as String?)?.let(::settingsGroupOf)
                SettingsSearchState(saved[0] as String, saved[1] as Boolean, group?.let { g -> SettingsTarget(g, saved[3] as String?) })
            },
        )
    }
}

/** The search's state, kept across Settings' pages and a restart of the process. */
@Composable
fun rememberSettingsSearch(): SettingsSearchState = rememberSaveable(saver = SettingsSearchState.Saver) { SettingsSearchState("", false, null) }

/**
 * The setting a page is to bring into the middle of its [scroll] and ring:
 * [SettingAnchor] with [anchor] does it, then calls [onShown]. [viewport] is
 * the scrolling column's own place on screen.
 */
@Stable
internal class SettingsReveal(
    val anchor: String,
    val serial: Int,
    val scroll: ScrollState,
    val viewport: () -> LayoutCoordinates?,
    val onShown: () -> Unit,
    /** How far in from the setting's sides the ring is drawn: a phone's rows run to the screen's edges. */
    val inset: Dp = 0.dp,
)

/**
 * The setting the page being drawn is to bring into view: a local, not a
 * parameter, as its rows sit at every depth of every page (inside Live TV
 * reminders, a sound choice, a tablet's panel), and only one of them reads it.
 */
@Suppress("ComposeCompositionLocalUsage")
internal val LocalSettingsReveal = compositionLocalOf<SettingsReveal?> { null }

/**
 * Where Search settings opens a page: [content], the setting's row or rows,
 * or a task's button. When a match opened it, the page scrolls so it sits in
 * the middle of the screen, a gold ring is drawn round it for two seconds,
 * fading at the end (shown and gone with no fade when animations are off),
 * and focus moves to its control where there is a keyboard to use it.
 * [fill] false keeps it to its content's width, for a button in a row.
 */
@Composable
internal fun SettingAnchor(id: String, modifier: Modifier = Modifier, fill: Boolean = true, content: @Composable ColumnScope.() -> Unit) {
    val reveal = LocalSettingsReveal.current?.takeIf { it.anchor == id }
    val ring = remember { Animatable(0f) }
    var place by remember { mutableStateOf<LayoutCoordinates?>(null) }
    val focus = remember { FocusRequester() }
    val still = rememberReducedMotion()
    val inset = reveal?.inset ?: 0.dp
    LaunchedEffect(reveal?.serial) {
        // Another match opened on this page before the ring had gone takes it away at once.
        val r = reveal ?: return@LaunchedEffect ring.snapTo(0f)
        // Where the page would be scrolled to with the setting in its middle, as far as it can go.
        val middle = {
            val viewport = r.viewport()
            val self = place
            if (viewport == null || self == null || !viewport.isAttached || !self.isAttached) null
            else {
                val top = viewport.localPositionOf(self, Offset.Zero).y
                (r.scroll.value + top - (viewport.size.height - self.size.height) / 2f).toInt().coerceIn(0, r.scroll.maxValue)
            }
        }
        // After the page has been laid out (and scrolled to its top as a page opening is).
        withFrameNanos {}
        withFrameNanos {}
        middle()?.let { r.scroll.animateScrollTo(it) }
        // Rows above it can still be loading (the devices, Passkeys): keep it in the middle while the
        // page settles, until the person scrolls it themselves.
        launch {
            var left = r.scroll.value
            val start = withFrameNanos { it }
            while (withFrameNanos { it } - start < SETTLE_NS && r.scroll.value == left) {
                val goal = middle() ?: break
                if (goal != left) {
                    r.scroll.scrollTo(goal)
                    left = r.scroll.value
                }
            }
        }
        runCatching { focus.requestFocus() }
        ring.snapTo(1f)
        if (still) {
            delay(RING_MS)
            ring.snapTo(0f)
        } else {
            delay(RING_MS * 55 / 100)
            ring.animateTo(0f, tween((RING_MS * 45 / 100).toInt(), easing = LinearEasing))
        }
        r.onShown()
    }
    Column(
        modifier
            .then(if (fill) Modifier.fillMaxWidth() else Modifier)
            .onGloballyPositioned { place = it }
            .focusRequester(focus)
            .drawWithContent {
                val a = ring.value
                val corner = CornerRadius(16.dp.toPx())
                val side = inset.toPx()
                val box = size.copy(width = size.width - 2 * side)
                if (a > 0f) drawRoundRect(WmmColors.Accent.copy(alpha = 0.10f * a), topLeft = Offset(side, 0f), size = box, cornerRadius = corner)
                drawContent()
                if (a > 0f) {
                    val stroke = 2.dp.toPx()
                    drawRoundRect(
                        WmmColors.Accent.copy(alpha = a),
                        topLeft = Offset(side + stroke / 2, stroke / 2),
                        size = box.copy(width = box.width - stroke, height = box.height - stroke),
                        cornerRadius = corner,
                        style = Stroke(stroke),
                    )
                }
            },
        content = content,
    )
}

private const val RING_MS = 2_000L

/** How long a page opened at a setting keeps it in the middle while what is above it loads. */
private const val SETTLE_NS = 1_500_000_000L

/** Whether the person has turned animations off (Remove animations, or an animator scale of 0). */
@Composable
internal fun rememberReducedMotion(): Boolean {
    val context = LocalContext.current
    return remember(context) { runCatching { Settings.Global.getFloat(context.contentResolver, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f }.getOrDefault(false) }
}

/** The typed letters marked in [text]: bold, gold and underlined, so the mark never rests on colour alone. */
internal fun markedText(text: Marked): AnnotatedString = buildAnnotatedString {
    text.parts().forEach { part ->
        if (part.mark) withStyle(MarkStyle) { append(part.text) } else append(part.text)
    }
}

private val MarkStyle = SpanStyle(color = WmmColors.Accent, fontWeight = FontWeight.Bold, textDecoration = TextDecoration.Underline)

/**
 * The phone's Search settings at rest: shaped like the library search's
 * field, the first thing in the Settings list. A tap makes the bar the
 * field, with the keyboard up.
 */
@Composable
internal fun SearchSettingsButton(onClick: () -> Unit, modifier: Modifier = Modifier) {
    Row(
        modifier.fillMaxWidth().height(56.dp).clip(RoundedCornerShape(28.dp)).background(WmmColors.Surface2)
            .border(1.dp, WmmColors.FieldOutline, RoundedCornerShape(28.dp))
            .clickable(role = Role.Button, onClickLabel = "Search", onClick = onClick)
            .clearAndSetSemantics {
                contentDescription = SEARCH_SETTINGS
                role = Role.Button
                onClick(label = "Search") { onClick(); true }
            }
            .padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Icon(WmmIcons.Search, contentDescription = null, tint = WmmColors.TextMuted, modifier = Modifier.size(22.dp))
        Text(SEARCH_SETTINGS, style = TextStyle(fontFamily = Inter, fontSize = 16.sp, color = WmmColors.TextFaint))
    }
}

/**
 * The field itself: the search icon where it rests (the tablet's list
 * pane), Clear once something is typed, a gold rim while it has focus.
 */
@Composable
internal fun SettingsSearchField(
    state: TextFieldState,
    onClear: () -> Unit,
    modifier: Modifier = Modifier,
    focus: FocusRequester = remember { FocusRequester() },
    icon: Boolean = true,
    onDone: () -> Unit = {},
) {
    var focused by remember { mutableStateOf(false) }
    TextField(
        state = state,
        placeholder = { Text(SEARCH_SETTINGS, style = TextStyle(fontFamily = Inter, fontSize = 16.sp)) },
        lineLimits = TextFieldLineLimits.SingleLine,
        textStyle = TextStyle(fontFamily = Inter, fontSize = 16.sp, color = WmmColors.Text),
        leadingIcon = if (icon) ({ Icon(WmmIcons.Search, contentDescription = null) }) else null,
        trailingIcon = if (state.text.isNotEmpty()) {
            { WithName("Clear search") { IconButton(onClick = onClear) { Icon(WmmIcons.Close, contentDescription = "Clear search") } } }
        } else {
            null
        },
        shape = RoundedCornerShape(28.dp),
        colors = TextFieldDefaults.colors(
            focusedContainerColor = WmmColors.Surface2,
            unfocusedContainerColor = WmmColors.Surface2,
            focusedIndicatorColor = Color.Transparent,
            unfocusedIndicatorColor = Color.Transparent,
            cursorColor = WmmColors.Accent,
            selectionColors = TextSelectionColors(handleColor = WmmColors.Accent, backgroundColor = WmmColors.Accent.copy(alpha = 0.3f)),
            focusedLeadingIconColor = WmmColors.TextMuted,
            unfocusedLeadingIconColor = WmmColors.TextMuted,
            focusedTrailingIconColor = WmmColors.TextMuted,
            unfocusedTrailingIconColor = WmmColors.TextMuted,
            focusedPlaceholderColor = WmmColors.TextFaint,
            unfocusedPlaceholderColor = WmmColors.TextFaint,
        ),
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
        onKeyboardAction = { onDone() },
        modifier = modifier
            .border(if (focused) 2.dp else 1.dp, if (focused) WmmColors.Accent else WmmColors.FieldOutline, RoundedCornerShape(28.dp))
            .focusRequester(focus)
            .onFocusChanged { focused = it.isFocused }
            .semantics { contentDescription = SEARCH_SETTINGS },
    )
}

/**
 * The phone's bar while searching: a back arrow that closes the search,
 * and the field, which takes the keyboard when the search opens.
 */
@Composable
internal fun PhoneSearchBar(state: SettingsSearchState, focus: FocusRequester, onClose: () -> Unit, onDone: () -> Unit, modifier: Modifier = Modifier) {
    Row(
        modifier.fillMaxWidth().background(WmmColors.Ground).statusBarsPadding().height(64.dp).padding(start = 4.dp, end = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        WithName("Close search") {
            IconButton(onClick = onClose, modifier = Modifier.size(48.dp)) {
                Icon(WmmIcons.Back, contentDescription = "Close search", tint = WmmColors.Text)
            }
        }
        SettingsSearchField(state.input, onClear = state::clear, modifier = Modifier.weight(1f).height(52.dp), focus = focus, icon = false, onDone = onDone)
    }
}

/** "5 results" over the matches, said when it changes. */
@Composable
internal fun ResultCount(result: SearchResult, modifier: Modifier = Modifier) {
    Text(
        resultCount(result.count),
        style = TextStyle(fontFamily = Inter, fontSize = 13.sp, color = WmmColors.TextMuted),
        modifier = modifier.semantics { liveRegion = LiveRegionMode.Polite },
    )
}

/**
 * Nothing matches: what was typed, what search looks at and words to try,
 * then for an admin ([onServerSettings] set) the way to Server settings,
 * since what they typed may be in the web app.
 */
@Composable
internal fun NoSettingsMatch(typed: String, serverName: String?, onServerSettings: (() -> Unit)?, tablet: Boolean, modifier: Modifier = Modifier) {
    Column(modifier) {
        Column(
            Modifier.padding(horizontal = if (tablet) 12.dp else 16.dp).padding(top = if (tablet) 8.dp else 20.dp, bottom = 8.dp)
                .semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        ) {
            Text(noSettingsMatch(typed), style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = if (tablet) 16.sp else 18.sp, lineHeight = if (tablet) 22.sp else 24.sp, color = WmmColors.Text))
            Text(NO_SETTINGS_MATCH_HELP, style = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 21.sp, color = WmmColors.TextMuted), modifier = Modifier.padding(top = 8.dp))
        }
        if (onServerSettings != null) {
            PageHeading(SERVER_SETTING_POINTER, tablet = false)
            ListRow(
                SettingsGroup.ServerSettings.title,
                subtitle = serverSettingsPointerLine(serverName ?: "the server"),
                minHeight = 60.dp,
                modifier = Modifier.clickable(onClickLabel = "Open in your browser", onClick = onServerSettings),
                leading = { IconTile(WmmIcons.Server, background = WmmColors.Surface2, tint = WmmColors.TextSoft) },
                trailing = { Icon(WmmIcons.OpensElsewhere, contentDescription = null, tint = WmmColors.TextMuted, modifier = Modifier.size(18.dp)) },
            )
        }
    }
}

/** A group's line while filtering: the other word it was found by, or Server settings' tab "in the web app"; null keeps its own line. */
internal fun foundLine(hit: GroupHit): AnnotatedString? {
    val line = hit.line ?: return null
    return if (webServerTab(hit) != null) {
        buildAnnotatedString {
            append(markedText(line))
            append(inTheWebApp(line.text).removePrefix(line.text))
        }
    } else {
        markedText(line)
    }
}

/**
 * A matching setting under its group on the phone: aligned with
 * the group's name, its line only when the name doesn't hold what was
 * typed, tinted when it is the one last opened.
 */
@Composable
internal fun PhoneMatchRow(item: ItemHit, groupTitle: String, opened: Boolean, onClick: () -> Unit) {
    Column(
        Modifier.fillMaxWidth().heightIn(min = 52.dp).background(if (opened) WmmColors.Accent.copy(alpha = 0.12f) else Color.Transparent)
            .clickable(onClick = onClick)
            .clearAndSetSemantics {
                contentDescription = matchSpoken(item.name.text, groupTitle) + (item.line?.let { ", ${it.text}" } ?: "")
                role = Role.Button
                selected = opened
                onClick { onClick(); true }
            }
            .padding(start = 70.dp, end = 16.dp, top = 6.dp, bottom = 6.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
    ) {
        Text(markedText(item.name), style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 15.sp, color = WmmColors.Text))
        item.line?.let { Text(markedText(it), style = TextStyle(fontFamily = Inter, fontSize = 13.sp, lineHeight = 18.sp, color = WmmColors.TextMuted)) }
    }
}

/**
 * A matching setting in the tablet's list: indented under its
 * group, marked when it is the one open beside the list.
 */
@Composable
internal fun TabletMatchRow(item: ItemHit, groupTitle: String, opened: Boolean, onClick: () -> Unit) {
    Column(
        Modifier.padding(start = 20.dp).fillMaxWidth().heightIn(min = 48.dp).clip(RoundedCornerShape(14.dp))
            .background(if (opened) WmmColors.Accent.copy(alpha = 0.16f) else Color.Transparent)
            .clickable(onClick = onClick)
            .clearAndSetSemantics {
                contentDescription = matchSpoken(item.name.text, groupTitle) + (item.line?.let { ", ${it.text}" } ?: "")
                role = Role.Button
                selected = opened
                onClick { onClick(); true }
            }
            .padding(horizontal = 12.dp, vertical = 4.dp),
        verticalArrangement = Arrangement.spacedBy(1.dp, Alignment.CenterVertically),
    ) {
        Text(markedText(item.name), style = TextStyle(fontFamily = Inter, fontSize = 14.sp, color = WmmColors.Text))
        item.line?.let { Text(markedText(it), style = TextStyle(fontFamily = Inter, fontSize = 12.sp, color = WmmColors.TextMuted)) }
    }
}

/** The groups in [result], with each one's place in [groups] (the menu's rows), for drawing the matches in the menu's order. */
internal fun <R> matchedRows(result: SearchResult, groups: List<R>, groupOf: (R) -> SettingsGroup): List<Pair<R, GroupHit>> =
    result.groups.mapNotNull { hit -> groups.firstOrNull { groupOf(it).name == hit.id }?.let { it to hit } }

/** A small heading over the Server group's matches. */
@Composable
internal fun ServerHeading(tablet: Boolean) {
    if (tablet) {
        Text(
            "SERVER",
            style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 11.sp, letterSpacing = 0.88.sp, color = WmmColors.TextMuted),
            modifier = Modifier.padding(start = 12.dp, end = 12.dp, top = 14.dp, bottom = 4.dp).semantics { heading() },
        )
    } else {
        PageHeading("Server", tablet = false, Modifier.padding(top = 8.dp))
    }
}
