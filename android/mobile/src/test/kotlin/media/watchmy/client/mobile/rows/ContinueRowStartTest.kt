package media.watchmy.client.mobile.rows

import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import media.watchmy.client.fake.FakeLibraryRepository
import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.RowIds
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.ScreenRow
import media.watchmy.client.ui.WatchMyMediaPhoneTheme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Continue watching on the phone when a card arrives in front, as the show
 * just finished does with its next episode: a row at its start shows it,
 * where a keyed row used to keep the card that was first and leave the new
 * one off to the left. A row scrolled along keeps its place.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class ContinueRowStartTest {
    @get:Rule val compose = createComposeRule()

    private fun card(fileId: Long, title: String) = ContinueItem(
        ContinueItem.Kind.Movie, title, null, null, null, null, fileId, fileId, null, null, null, null,
        positionMs = 60_000, durationMs = 600_000,
    )

    @Test fun `a card that arrives in front shows at the start, and a row scrolled along keeps its place`() {
        var cards by mutableStateOf(listOf(card(1, "Alder"), card(2, "Birch"), card(3, "Cedar"), card(4, "Damson")))
        val state = LazyListState()
        val library = FakeLibraryRepository()
        val actions = RowActions({}, {}, {}, { _, _, _ -> }, {}, { _, _ -> })
        compose.setContent {
            WatchMyMediaPhoneTheme {
                ArrangedRow(ScreenRow(RowIds.CONTINUE, RowStyle.Continue, "Continue watching", continueItems = cards), library, tablet = false, actions = actions, seeAll = null, state = state)
            }
        }

        cards = listOf(card(5, "Elm")) + cards
        compose.waitForIdle()
        assertEquals("the new card is first in view", 0, state.firstVisibleItemIndex)
        compose.onAllNodesWithText("Elm").onFirst().assertIsDisplayed()

        compose.runOnIdle { state.requestScrollToItem(2) }
        compose.waitForIdle()
        cards = listOf(card(6, "Fir")) + cards
        compose.waitForIdle()
        assertEquals("Birch, which was first in view, still is", 3, state.firstVisibleItemIndex)
    }
}
