package media.watchmy.client.ui.components

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import media.watchmy.client.model.ReviewScore
import media.watchmy.client.model.ScoresLine
import media.watchmy.client.model.scoresLine
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** The review scores' line: read as words with each source's full name, and never a control. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class ReviewScoresTest {
    @get:Rule val compose = createComposeRule()

    private val line = scoresLine(
        listOf(
            ReviewScore("tomatoes", "RT", "92%", "Rotten Tomatoes, 92 percent"),
            ReviewScore("popcorn", "RT Audience", "88%", "Rotten Tomatoes audience, 88 percent"),
            ReviewScore("imdb", "IMDb", "7.8", "IMDb, 7.8 out of 10"),
        ),
    )!!

    @Test
    fun `TalkBack reads the line once, by the sources' full names, and it can't be pressed or focused`() {
        compose.setContent { ReviewScores(line, TextStyle(color = Color.Gray), Color.White, gap = 4.dp) }
        compose.onNodeWithContentDescription(line.spoken)
            .assertExists()
            .assert(SemanticsMatcher.keyNotDefined(SemanticsActions.OnClick))
            .assert(SemanticsMatcher.keyNotDefined(SemanticsProperties.Focused))
        assertEquals("\"RT\" is never read out letter by letter", 0, compose.onAllNodes(hasText("RT", substring = true)).fetchSemanticsNodes().size)
    }

    @Test
    fun `a score's label and number hold together, its number in bold`() {
        val text = scoreText(ScoresLine.Score("RT Audience", "88%", dot = true), Color.White)
        assertEquals("RT Audience 88%", text.text)
        val number = text.spanStyles.single()
        assertEquals("88%", text.text.substring(number.start, number.end))
        assertEquals(FontWeight.SemiBold, number.item.fontWeight)
        assertEquals(Color.White, number.item.color)
    }
}
