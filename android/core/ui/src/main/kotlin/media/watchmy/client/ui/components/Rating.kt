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
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.Placeholder
import androidx.compose.ui.text.PlaceholderVerticalAlign
import androidx.compose.ui.unit.em
import media.watchmy.client.model.TmdbStar
import media.watchmy.client.ui.WmmColors

private const val STAR = "rating-star"
private const val SPOKEN = "rating-spoken"

/**
 * A rating in a line of facts: the drawn star, then its number ("7.6"),
 * where the star was once typed. TalkBack reads it as "rated 7.6", or as
 * [spoken] where the server words it ("The Movie Database, 7.6 out of 10")
 * and the text's [Modifier.spokenRating] says so. Draw the text with
 * [ratingStar] as its inline content.
 */
fun AnnotatedString.Builder.appendRating(value: String, spoken: String? = null) {
    if (spoken != null) pushStringAnnotation(SPOKEN, spoken)
    appendInlineContent(STAR, "rated")
    append(" $value")
    if (spoken != null) pop()
}

/** TMDB's score after its star ([TmdbStar]). */
fun AnnotatedString.Builder.appendRating(star: TmdbStar) = appendRating(star.display, star.spoken)

/** "7.6" with its star in front, as a line of its own. */
fun ratingText(value: String): AnnotatedString = AnnotatedString.Builder().apply { appendRating(value) }.toAnnotatedString()

/** TMDB's score with its star in front, as a line of its own. */
fun ratingText(star: TmdbStar): AnnotatedString = AnnotatedString.Builder().apply { appendRating(star) }.toAnnotatedString()

/**
 * What TalkBack reads for [text]: its words, with a rating the server
 * worded ([appendRating]'s spoken) read as those words in place of "rated
 * 7.6". Unchanged for text without one.
 */
fun Modifier.spokenRating(text: AnnotatedString): Modifier {
    val rating = text.getStringAnnotations(SPOKEN, 0, text.length).firstOrNull() ?: return this
    val said = text.text.replaceRange(rating.start, rating.end, rating.item)
    return semantics { contentDescription = said }
}

/** The star [appendRating] leaves room for, a letter high, in gold. */
val ratingStar: Map<String, InlineTextContent> = mapOf(
    STAR to InlineTextContent(Placeholder(1.em, 1.em, PlaceholderVerticalAlign.TextCenter)) { RatingStar(WmmColors.Accent) },
)

@Composable
private fun RatingStar(tint: Color) {
    Image(rememberVectorPainter(WmmIcons.Rating), contentDescription = null, modifier = Modifier.fillMaxSize(), colorFilter = ColorFilter.tint(tint))
}
