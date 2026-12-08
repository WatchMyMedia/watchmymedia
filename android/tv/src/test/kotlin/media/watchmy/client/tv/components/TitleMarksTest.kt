package media.watchmy.client.tv.components

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.size
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.ItemKind
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * A show card's marks: the count of episodes left is a disc for one or two
 * figures and a pill for more, and TalkBack hears the marks as words with
 * the card ("1 episode left" too, which draws no count), never the figures.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@org.robolectric.annotation.GraphicsMode(org.robolectric.annotation.GraphicsMode.Mode.NATIVE)
class TitleMarksTest {
    @get:Rule val compose = createComposeRule()

    private fun show(left: Int, of: Int) = BrowseItem(
        ItemKind.Show, 1, 2, TITLE, 2022, "", emptyList(), null, null, null, null, false, false, null, false, null, of, null, null,
        unwatchedCount = left,
    )

    /** A card as the rows draw one: a focusable box with the picture's marks and the title under it. */
    private fun card(item: BrowseItem) = compose.setContent {
        FocusableBox(onClick = {}) {
            Column {
                Box(Modifier.size(width = 240.dp, height = 360.dp)) { TitleMarks(item) }
                Text(item.title)
            }
        }
    }

    /** What TalkBack hears for the card: its merged descriptions and text. */
    private fun heard(): List<String> {
        val config = compose.onNodeWithText(TITLE, substring = true).fetchSemanticsNode().config
        return config.getOrNull(SemanticsProperties.ContentDescription).orEmpty() + config.getOrNull(SemanticsProperties.Text).orEmpty().map { it.text }
    }

    /** The count's bounds, drawn on its own: it says nothing to TalkBack, so a box around it is what can be found. */
    private fun badge(count: Int): androidx.compose.ui.geometry.Rect {
        compose.setContent { Box(Modifier.testTag("badge")) { EpisodesLeft(count) } }
        return compose.onNodeWithTag("badge").fetchSemanticsNode().boundsInRoot
    }

    @Test
    fun `142 left draws a pill`() {
        val badge = badge(142)
        assertEquals("40 high", 40f, badge.height / compose.density.density, 1f)
        assertTrue("wider than high: a pill (${badge.width} by ${badge.height})", badge.width > badge.height + 4f)
    }

    @Test
    fun `a count of one figure draws a disc`() {
        val badge = badge(8)
        assertEquals("as wide as high", badge.height, badge.width, 1f)
    }

    @Test
    fun `TalkBack hears the count as words with the card, not the figures`() {
        card(show(142, 210))
        assertEquals(listOf("142 episodes left", TITLE), heard())
    }

    @Test
    fun `one left draws no count, and TalkBack still hears it`() {
        card(show(1, 16))
        assertTrue(compose.onAllNodesWithText("1", useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
        assertEquals(listOf("1 episode left", TITLE), heard())
    }

    @Test
    fun `a watched show is heard as watched, once`() {
        card(show(0, 24))
        assertEquals(listOf("Watched", TITLE), heard())
    }

    private companion object {
        const val TITLE = "Harbor Lights"
    }
}
