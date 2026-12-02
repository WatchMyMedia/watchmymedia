package media.watchmy.client.ui.components

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.foundation.text.appendInlineContent
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.Placeholder
import androidx.compose.ui.text.PlaceholderVerticalAlign
import androidx.compose.ui.unit.em
import media.watchmy.client.ui.WmmColors

private const val STAR = "rating-star"

/**
 * A rating in a line of facts: the drawn star, then its number ("7.6"),
 * where the star was once typed. TalkBack reads it as "rated 7.6". Draw the
 * text with [ratingStar] as its inline content.
 */
fun AnnotatedString.Builder.appendRating(value: String) {
    appendInlineContent(STAR, "rated")
    append(" $value")
}

/** "7.6" with its star in front, as a line of its own. */
fun ratingText(value: String): AnnotatedString = AnnotatedString.Builder().apply { appendRating(value) }.toAnnotatedString()

/** The star [appendRating] leaves room for, a letter high, in gold. */
val ratingStar: Map<String, InlineTextContent> = mapOf(
    STAR to InlineTextContent(Placeholder(1.em, 1.em, PlaceholderVerticalAlign.TextCenter)) { RatingStar(WmmColors.Accent) },
)

@Composable
private fun RatingStar(tint: Color) {
    Image(rememberVectorPainter(WmmIcons.Rating), contentDescription = null, modifier = Modifier.fillMaxSize(), colorFilter = ColorFilter.tint(tint))
}
