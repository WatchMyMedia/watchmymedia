package media.watchmy.client.tv.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.key.utf16CodePoint
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.Text
import media.watchmy.client.ui.WmmColors
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.delete
import androidx.compose.foundation.text.input.rememberTextFieldState
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.runtime.LaunchedEffect
import media.watchmy.client.ui.onBack
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import kotlinx.coroutines.flow.dropWhile
import kotlinx.coroutines.flow.first
import media.watchmy.client.ui.components.WmmIcons
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics

private val Digits = "1234567890".map { it.toString() }
private val Letters = listOf("qwertyuiop", "asdfghjkl'", "zxcvbnm,.-").map { row -> row.map { it.toString() } }
private val Symbols = listOf("!@#$%^&*()", "_=+[]{};:\"", "/\\|~`<>?€£").map { row -> row.map { it.toString() } }

private enum class Layer { Lower, Upper, Symbols }

/**
 * An on-screen keyboard for the D-pad: digits, QWERTY letters (with Shift)
 * and symbols, Space, Delete and [doneLabel]. [extraKeys] adds a row of
 * shortcuts (".local", "https://"). [firstKey] goes on the first letter
 * (q), where focus starts. A hardware or remote keyboard types straight in
 * while any key has focus.
 */
@Composable
fun OnScreenKeyboard(
    onText: (String) -> Unit,
    onBackspace: () -> Unit,
    modifier: Modifier = Modifier,
    onDone: (() -> Unit)? = null,
    doneLabel: String = "Done",
    extraKeys: List<String> = emptyList(),
    keySize: Dp = 64.dp,
    firstKey: FocusRequester? = null,
) {
    var layer by remember { mutableStateOf(Layer.Lower) }
    val gap = 8.dp
    val unit = keySize + gap
    val empty = remember(onBackspace) { AtOnce { repeat(64) { onBackspace() } } }
    fun type(s: String) {
        onText(s)
        if (layer == Layer.Upper) layer = Layer.Lower
    }
    Column(
        modifier
            .focusRestorer()
            .onPreviewKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                when {
                    e.key == Key.Backspace -> {
                        onBackspace()
                        true
                    }
                    e.utf16CodePoint >= 32 && e.key != Key.DirectionCenter -> {
                        onText(e.utf16CodePoint.toChar().toString())
                        true
                    }
                    else -> false
                }
            },
        verticalArrangement = Arrangement.spacedBy(gap),
    ) {
        if (extraKeys.isNotEmpty()) {
            Row(horizontalArrangement = Arrangement.spacedBy(gap)) {
                for (k in extraKeys) Key(k, { type(k) }, Modifier.width(unit * 2.5f - gap).height(keySize), fontSize = 22.sp)
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(gap)) {
            for (d in Digits) Key(d, { type(d) }, Modifier.size(keySize))
        }
        val rows = if (layer == Layer.Symbols) Symbols else Letters
        rows.forEachIndexed { r, row ->
            Row(horizontalArrangement = Arrangement.spacedBy(gap)) {
                row.forEachIndexed { i, k ->
                    val label = if (layer == Layer.Upper) k.uppercase() else k
                    val first = r == 0 && i == 0 && firstKey != null
                    Key(label, { type(label) }, Modifier.size(keySize).then(if (first) Modifier.focusRequester(firstKey) else Modifier))
                }
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(gap)) {
            Key(
                if (layer == Layer.Upper) "ABC" else "abc",
                { layer = if (layer == Layer.Upper) Layer.Lower else Layer.Upper },
                Modifier.width(unit * 1.5f - gap / 2).height(keySize),
                fontSize = 22.sp,
                on = layer == Layer.Upper,
                icon = WmmIcons.Shift,
                name = "Capitals",
            )
            Key(
                if (layer == Layer.Symbols) "abc" else "#+=",
                { layer = if (layer == Layer.Symbols) Layer.Lower else Layer.Symbols },
                Modifier.width(unit * 1.5f - gap / 2).height(keySize),
                fontSize = 22.sp,
            )
            Key(null, { onText(" ") }, Modifier.width(unit * 3 - gap * 2).height(keySize), icon = WmmIcons.Space, name = "Space")
            Key(null, onBackspace, Modifier.width(unit * 1.5f - gap / 2).height(keySize), onLongClick = empty, icon = WmmIcons.DeleteLetter, name = "Delete a letter")
            if (onDone != null) {
                Key(doneLabel, onDone, Modifier.width(unit * 2.5f - gap * 1.5f).height(keySize), fontSize = 22.sp)
            }
        }
    }
}

/**
 * The keyboard typing into [field]: a field's text is held in its
 * TextFieldState, which the keys edit.
 * Under it, "Use the TV's keyboard" hands the same field to the system's
 * keyboard, with the TV's languages, accents and voice key. Back there comes
 * back to that key. The key that finishes there, whatever that keyboard
 * calls it (Done, Go, Next, Search), closes it and does [onTvKeyboardDone]:
 * what [onDone]'s key does, unless a screen says otherwise. [masked] fields
 * (passwords) ask it for a password keyboard. [note] goes under the key.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun OnScreenKeyboard(
    field: TextFieldState,
    modifier: Modifier = Modifier,
    onDone: (() -> Unit)? = null,
    onTvKeyboardDone: () -> Unit = onDone ?: {},
    doneLabel: String = "Done",
    extraKeys: List<String> = emptyList(),
    keySize: Dp = 64.dp,
    firstKey: FocusRequester? = null,
    masked: Boolean = false,
    note: String? = null,
    tvKey: FocusRequester = remember { FocusRequester() },
    opener: TvKeyboardOpener? = null,
) {
    val editor = remember { FocusRequester() }
    val ime = LocalSoftwareKeyboardController.current
    // The TV's keyboard was asked for, and the field it types into has the focus until something takes it.
    var onTvKeyboard by remember { mutableStateOf(false) }
    val openTvKeyboard: () -> Unit = {
        onTvKeyboard = true
        editor.requestFocus()
        ime?.show()
    }
    SideEffect { opener?.action = openTvKeyboard }
    val gap = 8.dp
    // Back with the TV's keyboard already hidden: back to the key, not out of the screen.
    Column(
        modifier.onBack(enabled = onTvKeyboard) {
            ime?.hide()
            tvKey.requestFocus()
        },
        verticalArrangement = Arrangement.spacedBy(gap),
    ) {
        OnScreenKeyboard(
            onText = { t -> field.edit { append(t) } },
            onBackspace = { field.edit { if (length > 0) delete(length - 1, length) } },
            onDone = onDone,
            doneLabel = doneLabel,
            extraKeys = extraKeys,
            keySize = keySize,
            firstKey = firstKey,
        )
        Key(
            "Use the TV’s keyboard",
            openTvKeyboard,
            Modifier.width((keySize + gap) * 10 - gap).height(keySize).focusRequester(tvKey),
            fontSize = 22.sp,
            icon = WmmIcons.Keyboard,
        )
        if (note != null) Text(note, style = TvType.Caption, color = TvPalette.Muted, modifier = Modifier.width((keySize + gap) * 10 - gap))
        // The system's keyboard types into the same field through an editor of its own, out of sight. Only the key above
        // leads there: the D-pad, coming down the left of the keyboard, used to find it before that key, and focusing it
        // opened the TV's keyboard with nothing on the screen saying where the focus was.
        BasicTextField(
            state = field,
            modifier = Modifier
                .size(1.dp)
                .alpha(0f)
                .focusRequester(editor)
                .focusProperties { canFocus = onTvKeyboard }
                .onFocusChanged { if (!it.isFocused) onTvKeyboard = false },
            // One line, so an Enter sent as a key finishes too, rather than going into the text.
            lineLimits = TextFieldLineLimits.SingleLine,
            keyboardOptions = KeyboardOptions(keyboardType = if (masked) KeyboardType.Password else KeyboardType.Text, imeAction = ImeAction.Done),
            // Whichever action it is: Fire OS's keyboard has a Next key where Google's has a tick, whatever the field asks for.
            onKeyboardAction = {
                ime?.hide()
                tvKey.requestFocus()
                onTvKeyboardDone()
            },
        )
    }
    // The TV's keyboard put away with its own Back: focus comes back to the key. Each opening waits to see it come up and
    // go again, with nothing kept from the one before, which once took the focus back as the keyboard was opening.
    val imeVisible by rememberUpdatedState(WindowInsets.isImeVisible)
    LaunchedEffect(onTvKeyboard) {
        if (!onTvKeyboard) return@LaunchedEffect
        snapshotFlow { imeVisible }.dropWhile { !it }.first { !it }
        tvKey.requestFocus()
    }
}

/** Opens the TV's keyboard for a [OnScreenKeyboard]'s field from elsewhere on the screen (Search's box). */
@Stable
class TvKeyboardOpener {
    internal var action: () -> Unit = {}

    fun open() = action()
}

/**
 * A key: its [label], its [icon] (Capitals, Space, Delete a letter), or
 * both. [name] is what TalkBack calls a key with a picture. Unlike other
 * picture-only controls, a key doesn't show its name while focused: the
 * keys sit 8 dp apart, so the name would cover the keys around it.
 */
@Composable
private fun Key(
    label: String?,
    onClick: () -> Unit,
    modifier: Modifier,
    fontSize: androidx.compose.ui.unit.TextUnit = 26.sp,
    /** A key that stays on (Shift): gold words and a gold underline, never a fill that reads as focus. */
    on: Boolean = false,
    onLongClick: (() -> Unit)? = null,
    icon: androidx.compose.ui.graphics.vector.ImageVector? = null,
    name: String? = null,
) {
    val shape = RoundedCornerShape(12.dp)
    FocusableBox(
        onClick = onClick,
        onLongClick = onLongClick,
        modifier = modifier.then(if (name != null) Modifier.semantics { contentDescription = name } else Modifier),
        cornerRadius = 12.dp,
        focusedScale = FocusGrowth.CARD,
        contentAlignment = Alignment.Center,
    ) { focused ->
        val tint = if (on) WmmColors.Accent else WmmColors.Text
        Row(
            Modifier.fillMaxSize().background(if (focused) TvPalette.Lift else WmmColors.Surface2, shape).border(2.dp, TvPalette.Lift, shape),
            horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (icon != null) androidx.tv.material3.Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(30.dp))
            if (label != null) {
                Text(
                    label,
                    style = inter(fontSize, FontWeight.SemiBold).copy(textDecoration = if (on) TextDecoration.Underline else null),
                    color = tint,
                    maxLines = 1,
                )
            }
        }
    }
}

/**
 * What a keyboard is typing into: a field-looking box (`input` in the
 * mockups) with a gold caret while [active]. [masked] shows dots.
 */
@Composable
fun KeyboardField(
    value: String,
    modifier: Modifier = Modifier,
    placeholder: String = "",
    masked: Boolean = false,
    active: Boolean = false,
    height: Dp = 80.dp,
    dim: Boolean = false,
    /** A leading icon (Search's magnifier). */
    icon: androidx.compose.ui.graphics.vector.ImageVector? = null,
) {
    val shape = RoundedCornerShape(16.dp)
    Row(
        modifier
            .fillMaxWidth()
            .height(height)
            .background(WmmColors.Surface, shape)
            .border(2.dp, if (active) WmmColors.TextFaint else TvPalette.Line, shape)
            .padding(horizontal = 24.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        if (icon != null) androidx.tv.material3.Icon(icon, contentDescription = null, tint = TvPalette.Muted, modifier = Modifier.size(30.dp))
        val shown = if (masked) "•".repeat(value.length) else value
        Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically) {
            if (shown.isEmpty() && !active) {
                Text(placeholder, style = TvType.CardTitle.copy(fontWeight = FontWeight.Normal), color = TvPalette.Muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
            } else {
                // [dim]: words still being heard (voice typing), a shade softer.
                Text(shown, style = TvType.CardTitle.copy(fontWeight = FontWeight.Medium), color = if (dim) WmmColors.TextSoft else WmmColors.Text, maxLines = 1, overflow = TextOverflow.StartEllipsis, modifier = Modifier.weight(1f, fill = false))
                if (active) Box(Modifier.padding(start = 2.dp).width(3.dp).height(36.dp).background(WmmColors.Accent))
                if (shown.isEmpty()) Text(placeholder, style = TvType.CardTitle.copy(fontWeight = FontWeight.Normal), color = TvPalette.Muted, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(start = 12.dp))
            }
        }
    }
}

/**
 * Typing one value full screen: [title], the field, an optional [note] and
 * the keyboard. [onSubmit] gets the text from the keyboard's [submitLabel]
 * key; Back closes it without a change. [warning] is what is wrong with
 * the text as it stands, in orange in the note's place.
 */
@Composable
fun KeyboardDialog(
    title: String,
    initial: String,
    onDismiss: () -> Unit,
    onSubmit: (String) -> Unit,
    masked: Boolean = false,
    placeholder: String = "",
    note: String? = null,
    submitLabel: String = "Done",
    extraKeys: List<String> = emptyList(),
    warning: (String) -> String? = { null },
) {
    val field = rememberTextFieldState(initial)
    val first = remember { FocusRequester() }
    TvDialog(onDismiss) {
        Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.55f)), contentAlignment = Alignment.BottomCenter) {
            Column(
                Modifier
                    .fillMaxWidth()
                    .background(WmmColors.Surface, RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp))
                    .border(1.dp, WmmColors.Line, RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp))
                    .padding(start = 160.dp, end = 160.dp, top = 44.dp, bottom = SafeY),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(22.dp),
            ) {
                Column(Modifier.width(980.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                    Text(title, style = TvType.Heading, color = WmmColors.Text)
                    KeyboardField(field.text.toString(), placeholder = placeholder, masked = masked, active = true)
                    val warns = warning(field.text.toString())
                    (warns ?: note)?.let { Text(it, style = TvType.Second, color = if (warns != null) WmmColors.Warn else TvPalette.Muted) }
                }
                OnScreenKeyboard(
                    field = field,
                    masked = masked,
                    onDone = { onSubmit(field.text.toString()) },
                    doneLabel = submitLabel,
                    extraKeys = extraKeys,
                    firstKey = first,
                )
            }
        }
        InitialFocus(first)
    }
}
