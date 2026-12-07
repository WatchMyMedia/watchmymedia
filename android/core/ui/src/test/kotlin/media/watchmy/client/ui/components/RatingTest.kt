package media.watchmy.client.ui.components

import androidx.compose.material3.Text
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.text.buildAnnotatedString
import media.watchmy.client.model.TmdbStar
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** TMDB's star at the end of a title's facts, as TalkBack reads it. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class RatingTest {
    @get:Rule val compose = createComposeRule()

    private fun facts(star: TmdbStar) {
        val text = buildAnnotatedString {
            append("2025 · 1 h 58 min · ")
            appendRating(star)
        }
        compose.setContent { Text(text, Modifier.spokenRating(text), inlineContent = ratingStar) }
    }

    @Test
    fun `the star is drawn as before and read in the server's words`() {
        facts(TmdbStar("7.8", "The Movie Database, 7.8 out of 10"))
        compose.onNodeWithText("2025 · 1 h 58 min · rated 7.8")
            .assert(hasContentDescription("2025 · 1 h 58 min · The Movie Database, 7.8 out of 10"))
    }

    @Test
    fun `from a server that doesn't word it, the star reads as it always has`() {
        facts(TmdbStar("7.8"))
        compose.onNodeWithText("2025 · 1 h 58 min · rated 7.8")
            .assertExists()
            .assert(SemanticsMatcher.keyNotDefined(SemanticsProperties.ContentDescription))
    }
}
