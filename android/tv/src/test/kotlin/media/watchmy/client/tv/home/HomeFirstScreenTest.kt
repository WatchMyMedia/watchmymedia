package media.watchmy.client.tv.home

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.MORE_TO_WATCH
import media.watchmy.client.model.RowStyle
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.tv.components.rememberFocusMemory
import media.watchmy.client.tv.quietTvFakes
import media.watchmy.client.tv.rows.TvRowActions
import media.watchmy.client.ui.LocalAppServices
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.Rule
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Home's first screen with and without More to watch, on the fakes: the
 * lead sits under the clock over the cards, and on its own in the middle of
 * the screen, as before them. Home says which it drew, for the skeleton the
 * next load shows.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class HomeFirstScreenTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val services = quietTvFakes(several = false)
    private val full: HomeData = runBlocking { services.library.arrangedHome() }
    private var shape: HomeShape? = null

    @Before fun noLatency() {
        fakeLatencyMs = 0
    }

    private fun show(home: HomeData) {
        val actions = TvRowActions({}, {}, {}, { _, _, _ -> }, {}, null, {})
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) {
                TvTheme {
                    ArrangedHomeContent(home, services.library, rememberFocusMemory(), actions, emptyList(), {}, liveListings = false, onLiveGuide = {}, onEditRows = {}, onFirstScreen = { shape = it })
                }
            }
        }
        compose.waitForIdle()
    }

    /** Where the lead's title starts, as a share of the screen's height. */
    private fun leadTitleAt(title: String): Float {
        val screen = compose.onRoot().fetchSemanticsNode().boundsInRoot.height
        val top = compose.onAllNodesWithText(title, useUnmergedTree = true).fetchSemanticsNodes().minOf { it.boundsInRoot.top }
        return top / screen
    }

    @Test
    fun `over More to watch the lead sits under the clock`() {
        show(full)
        compose.onNodeWithText(MORE_TO_WATCH, useUnmergedTree = true).assertExists()
        val lead = full.rows!!.first { it.style == RowStyle.Continue }.continueItems.first().title
        assertTrue("under the clock", leadTitleAt(lead) < 0.2f)
        assertEquals(HomeShape.LeadAndMore, shape)
    }

    @Test
    fun `with nothing for More to watch the lead stands in the middle of the screen, as before it`() {
        // Only the title on the lead in Continue watching, and nothing else: no row has a card to give.
        val cw = full.rows!!.first { it.style == RowStyle.Continue }
        val alone = full.copy(rows = listOf(cw.copy(continueItems = cw.continueItems.take(1))))
        show(alone)
        compose.onNodeWithText(MORE_TO_WATCH, useUnmergedTree = true).assertDoesNotExist()
        assertTrue("in the middle, not under the clock", leadTitleAt(cw.continueItems.first().title) > 0.25f)
        assertEquals(HomeShape.Lead, shape)
    }

    @Test
    fun `without a lead Home opens on its first row, and says so`() {
        val rows = full.rows!!.filter { it.style != RowStyle.Continue }
        show(full.copy(hero = null, rows = rows))
        assertEquals(HomeShape.Rows, shape)
    }
}
