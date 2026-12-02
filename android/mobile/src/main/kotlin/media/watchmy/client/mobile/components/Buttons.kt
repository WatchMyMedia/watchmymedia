package media.watchmy.client.mobile.components

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonColors
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors

/** The burgundy pill: the screen's main action. [large] is the 48 dp version (Sign in, Play). */
@Composable
fun FilledButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    large: Boolean = false,
    enabled: Boolean = true,
    busy: Boolean = false,
    icon: ImageVector? = null,
) = PillButton(
    text, onClick, modifier, large, enabled, busy, icon,
    ButtonDefaults.buttonColors(
        containerColor = WmmColors.Brand,
        contentColor = Color.White,
        disabledContainerColor = WmmColors.Brand.copy(alpha = 0.5f),
        disabledContentColor = Color.White.copy(alpha = 0.6f),
    ),
)

/** The grey pill: secondary actions ("Go to show", "Mark watched"). [compact] narrows it for two or more in a row. */
@Composable
fun TonalButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    large: Boolean = false,
    enabled: Boolean = true,
    busy: Boolean = false,
    icon: ImageVector? = null,
    compact: Boolean = false,
    /** Gold for a state that is on (a show's Notifications on), as a downloaded episode's button is. */
    contentColor: Color = WmmColors.Text,
) = PillButton(
    text, onClick, modifier, large, enabled, busy, icon,
    ButtonDefaults.buttonColors(
        containerColor = WmmColors.Line2,
        contentColor = contentColor,
        disabledContainerColor = WmmColors.Line2.copy(alpha = 0.5f),
        disabledContentColor = WmmColors.TextMuted,
    ),
    compact,
)

@Composable
private fun PillButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier,
    large: Boolean,
    enabled: Boolean,
    busy: Boolean,
    icon: ImageVector?,
    colors: ButtonColors,
    compact: Boolean = false,
) {
    Button(
        onClick = onClick,
        modifier = modifier.height(if (large) 48.dp else 40.dp),
        enabled = enabled && !busy,
        shape = CircleShape,
        colors = colors,
        contentPadding = PaddingValues(horizontal = if (compact) 12.dp else 24.dp),
    ) {
        val iconSize = if (large) 20.dp else 18.dp
        val words: @Composable () -> Unit = {
            Text(text, style = if (compact) buttonText(false).copy(fontSize = 13.sp) else buttonText(large), maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        if (busy) {
            CircularProgressIndicator(Modifier.size(iconSize), color = Color.White, strokeWidth = 2.dp)
            Spacer(Modifier.width(8.dp))
            words()
        } else if (icon != null) {
            PictureBeforeWords({ Icon(icon, contentDescription = null, modifier = Modifier.padding(end = 8.dp).size(iconSize)) }, words)
        } else {
            words()
        }
    }
}

/**
 * [picture] then [words], as long as the words fit whole beside it. Where
 * they wouldn't (two or three buttons to a row on a narrow phone), the
 * picture gives way and the words keep the room: a picture beside a word
 * never costs the word.
 */
@Composable
private fun PictureBeforeWords(picture: @Composable () -> Unit, words: @Composable () -> Unit) {
    Layout(contents = listOf(picture, words)) { (pictures, texts), constraints ->
        val text = texts.first()
        val pictureMeasurable = pictures.first()
        val pictureWidth = pictureMeasurable.maxIntrinsicWidth(constraints.maxHeight)
        val fits = !constraints.hasBoundedWidth || pictureWidth + text.maxIntrinsicWidth(constraints.maxHeight) <= constraints.maxWidth
        val loose = constraints.copy(minWidth = 0)
        val placedPicture = if (fits) pictureMeasurable.measure(loose) else null
        val textWidth = if (constraints.hasBoundedWidth) (constraints.maxWidth - (placedPicture?.width ?: 0)).coerceAtLeast(0) else Constraints.Infinity
        val placedText = text.measure(loose.copy(maxWidth = textWidth))
        val width = (placedPicture?.width ?: 0) + placedText.width
        val height = maxOf(placedPicture?.height ?: 0, placedText.height)
        layout(width.coerceIn(constraints.minWidth, constraints.maxWidth), height.coerceIn(constraints.minHeight, constraints.maxHeight)) {
            var x = ((constraints.minWidth - width) / 2).coerceAtLeast(0)
            placedPicture?.let {
                it.placeRelative(x, (height - it.height) / 2)
                x += it.width
            }
            placedText.placeRelative(x, (height - placedText.height) / 2)
        }
    }
}

/** The gold text button ("Change", "Play this", "Sign out"). */
@Composable
fun GoldTextButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    color: Color = WmmColors.Accent,
    /** Before the words, where it says who it is for (Save for everyone's person). */
    icon: androidx.compose.ui.graphics.vector.ImageVector? = null,
) {
    TextButton(
        onClick = onClick,
        modifier = modifier.heightIn(min = 40.dp),
        enabled = enabled,
        shape = CircleShape,
        colors = ButtonDefaults.textButtonColors(contentColor = color, disabledContentColor = WmmColors.TextFaint),
        contentPadding = PaddingValues(horizontal = 12.dp),
    ) {
        if (icon != null) androidx.compose.material3.Icon(icon, contentDescription = null, modifier = Modifier.padding(end = 6.dp).size(16.dp))
        Text(text, style = buttonText(false))
    }
}

private fun buttonText(large: Boolean) =
    TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = if (large) 15.sp else 14.sp)
