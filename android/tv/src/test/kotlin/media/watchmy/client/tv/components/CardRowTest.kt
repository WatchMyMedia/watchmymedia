package media.watchmy.client.tv.components

import androidx.activity.ComponentActivity
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.layout.layout
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.ui.LocalAppServices
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** What a row of cards does when focus comes to it and leaves it. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class CardRowTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    /** How many times each card was measured, by its tag. */
    private val measured = mutableMapOf<String, Int>()

    /** Counts the card's own measuring: it goes on the card's element, whose size the row reads. */
    private fun Modifier.counted(tag: String): Modifier = testTag(tag).layout { measurable, constraints ->
        measured[tag] = (measured[tag] ?: 0) + 1
        val placeable = measurable.measure(constraints)
        layout(placeable.width, placeable.height) { placeable.place(0, 0) }
    }

    /**
     * Growing is drawn, not laid out: the focused card is measured again at
     * most once (it goes above its neighbours, and a title moves down clear
     * of the picture), not on each frame it grows for, and no other card is.
     */
    @Test fun `focus coming to a row and leaving it measures none of its other cards`() {
        val away = FocusRequester()
        val cards = listOf("art", "picture and title").associateWith { FocusRequester() }
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides remember { FakeAppServices(tv = true) }) {
                TvTheme {
                    Column {
                        Box(Modifier.size(40.dp).focusRequester(away).focusable())
                        // A row each, since a row gives focus back to the card that had it.
                        for ((card, focus) in cards) CardRow {
                            item {
                                val modifier = Modifier.focusRequester(focus).counted(card)
                                if (card == "art") {
                                    RowArtCard(WideCardWidth, WideCardHeight, onClick = {}, modifier) {}
                                } else {
                                    MediaCard("Film", "2026", imageUrl = null, WideCardWidth, WideCardHeight, onClick = {}, modifier)
                                }
                            }
                            items(3) { i -> MediaCard("Film $i", "2026", imageUrl = null, WideCardWidth, WideCardHeight, onClick = {}, Modifier.counted("$card's neighbour $i")) }
                        }
                    }
                }
            }
        }
        compose.runOnIdle { away.requestFocus() }
        compose.waitForIdle()
        assertEquals("both rows are on screen: ${measured.keys}", 8, measured.size)

        for ((card, focus) in cards) {
            assertMeasuresOnly(card, "focus came to $card") { focus.requestFocus() }
            compose.onNodeWithTag(card).assertIsFocused()
            assertMeasuresOnly(card, "focus left $card") { away.requestFocus() }
        }
    }

    /** [move] measures [card] once at most, and nothing else in the row, up to the end of every animation it starts. */
    private fun assertMeasuresOnly(card: String, what: String, move: () -> Unit) {
        measured.clear()
        compose.runOnIdle(move)
        compose.waitForIdle()
        assertEquals("$what: other cards measured again", emptyMap<String, Int>(), measured - card)
        assertTrue("$what: measured again ${measured[card]} times", (measured[card] ?: 0) <= 1)
    }
}
