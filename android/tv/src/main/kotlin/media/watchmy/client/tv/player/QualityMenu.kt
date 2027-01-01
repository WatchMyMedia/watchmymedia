package media.watchmy.client.tv.player

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.key
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.layout
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Icon
import androidx.tv.material3.Text
import media.watchmy.client.tv.components.PanelGroup
import media.watchmy.client.tv.components.SafeX
import media.watchmy.client.tv.components.SafeY
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

/**
 * Quality's choices, opened from its own control ([control]) and just above
 * it: one short list belongs to the control it came from, where a longer
 * one takes a panel at the side. Both players use it.
 *
 * A gold tick marks the choice in use, and focus starts there ([focus]); the
 * two part as soon as focus moves. ▲ ▼ move along the choices and stop at
 * the ends, ◀ ▶ do nothing, OK chooses at once and leaves the menu open, and
 * Back closes it (the screen's). [notes] go under the choices. It stays where
 * it opened, whatever moves in the controls under it.
 */
@Composable
internal fun QualityMenu(
    rows: List<PickerRow>,
    control: ControlAnchor,
    focus: FocusRequester,
    onChoose: (PickerChoice) -> Unit,
    notes: List<String>,
    modifier: Modifier = Modifier,
) {
    val ring = rememberControlRing(RingLook.Choice)
    val from = remember(control) { OpenedAt(control) }
    val shape = RoundedCornerShape(36.dp)
    Column(
        modifier
            .aboveControl(from)
            .width(MenuWidth)
            .shadow(40.dp, shape, ambientColor = Color.Black, spotColor = Color.Black)
            .background(WmmColors.Surface, shape)
            .border(2.dp, TvPalette.Line, shape)
            .padding(top = 16.dp, bottom = 24.dp),
    ) {
        PanelGroup("Quality", Modifier.padding(start = 22.dp, bottom = 6.dp).semantics { heading() })
        Column(
            Modifier
                .weight(1f, fill = false)
                .verticalScroll(rememberScrollState())
                // Room for the ring, which would be cut at the list's edge otherwise.
                .padding(horizontal = 20.dp, vertical = 9.dp)
                .selectableGroup()
                .focusProperties { onExit = { cancelFocusChange() } }
                .focusGroup()
                .controlRing(ring),
        ) {
            val start = rows.indexOfFirst { it.selected }.coerceAtLeast(0)
            rows.forEachIndexed { i, row ->
                key(row.choice) {
                    MenuChoice(
                        row,
                        ring,
                        onClick = { onChoose(row.choice) },
                        modifier = if (i == start) Modifier.focusRequester(focus) else Modifier,
                    )
                }
            }
        }
        Column(Modifier.padding(start = 46.dp, end = 46.dp, top = 5.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            for (note in notes) Text(note, style = TvType.Caption, color = TvPalette.Muted)
        }
    }
}

private val MenuWidth = 560.dp

/** Between the menu's foot and its control. */
private val MenuGap = 16.dp

/** A choice: its words, what they mean under them, and the tick on the one in use. */
@Composable
private fun MenuChoice(row: PickerRow, ring: ControlRing, onClick: () -> Unit, modifier: Modifier = Modifier) {
    RingTarget(
        ring,
        onClick,
        modifier
            .fillMaxWidth()
            .semantics {
                role = Role.RadioButton
                selected = row.selected
            },
        role = null,
    ) { focused ->
        Row(
            Modifier.fillMaxWidth().heightIn(min = 76.dp).padding(horizontal = 26.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(18.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(1.dp)) {
                Text(row.label, style = if (row.selected) ChosenStyle else ChoiceStyle, color = WmmColors.Text, maxLines = 1)
                if (row.detail != null) Text(row.detail, style = ChoiceDetailStyle, color = if (focused) WmmColors.TextSoft else TvPalette.Muted, maxLines = 2)
            }
            if (row.selected) Icon(WmmIcons.Chosen, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.size(30.dp))
        }
    }
}

private val ChoiceStyle = playerText(26, FontWeight.Medium)
private val ChosenStyle = playerText(26, FontWeight.SemiBold)
private val ChoiceDetailStyle = playerText(22)

/**
 * Where [control] was when the menu opened, for as long as it is open. The
 * control can move under it: Go live comes and goes beside it, and a value
 * before it changes. A menu that followed would carry the choice being read
 * across the screen.
 */
private class OpenedAt(private val control: ControlAnchor) {
    private var first: Rect? = null

    /** Null until the control's row has been laid out, in the menu's first frame; read while laying out, which is done again then. */
    val bounds: Rect? get() = first ?: control.bounds?.also { first = it }
}

/**
 * Places the menu over the screen, its foot just above the control it opened
 * from and a little left of it, kept inside the safe area. The control's own
 * row says where that is, as it is laid out, so the menu is in its place
 * from the first frame even while the controls are still sliding in.
 */
private fun Modifier.aboveControl(from: OpenedAt): Modifier = layout { measurable, constraints ->
    val at = from.bounds
    val rowHeight = at?.height ?: ControlSize.Full.height.toPx()
    val foot = constraints.maxHeight - (ControlsFoot + MenuGap).toPx() - rowHeight
    val menu = measurable.measure(Constraints(maxWidth = constraints.maxWidth, maxHeight = (foot - SafeY.toPx()).toInt().coerceAtLeast(0)))
    val left = ControlsStart.toPx() + (at?.left ?: 0f) - 20.dp.toPx()
    layout(constraints.maxWidth, constraints.maxHeight) {
        menu.place(left.toInt().coerceIn(SafeX.roundToPx(), constraints.maxWidth - SafeX.roundToPx() - menu.width), foot.toInt() - menu.height)
    }
}
