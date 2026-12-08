package media.watchmy.client.tv.home

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.drawn
import media.watchmy.client.model.headingLine
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.tv.components.rememberFocusMemory
import media.watchmy.client.tv.quietTvFakes
import media.watchmy.client.tv.rows.TvRowActions
import media.watchmy.client.ui.LocalAppServices
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Home's first screen on the fakes: the first row, focused on its first
 * card, under the words about it, with the next row's name and the top of
 * its cards under it at one height whatever the row's cards; a row that goes
 * while it shows hands focus to the one moving up. Home says which first
 * row it drew, for the skeleton the next load shows.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class HomeFirstScreenTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val services = quietTvFakes(several = false)
    private val full: HomeData = runBlocking { services.library.arrangedHome() }
    private var shape: HomeShape? = null
    private var home by mutableStateOf<HomeData?>(null)

    @Before fun noLatency() {
        fakeLatencyMs = 0
    }

    private fun show(first: HomeData) {
        home = first
        val actions = TvRowActions({}, {}, {}, { _, _, _ -> }, {}, null, {}, onHideContinue = {})
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) {
                TvTheme {
                    home?.let { ArrangedHomeContent(it, services.library, rememberFocusMemory(), actions, emptyList(), {}, liveListings = false, onLiveGuide = {}, onEditRows = {}, onFirstScreen = { s -> shape = s }) }
                }
            }
        }
        compose.waitForIdle()
    }

    /** Where a node's top is, in a 1080p TV's pixels. */
    private fun topOf(node: androidx.compose.ui.semantics.SemanticsNode): Float =
        node.boundsInRoot.top / compose.onRoot().fetchSemanticsNode().boundsInRoot.height * 1080f

    private fun focusedTitle(): String =
        compose.onNode(isFocused()).fetchSemanticsNode().config.getOrNull(SemanticsProperties.Text)?.firstOrNull { it.text.isNotBlank() }?.text.orEmpty()

    @Test
    fun `Home opens on Continue watching's first card, with the next row's name under it`() {
        show(full)
        val rows = full.rows!!.drawn(live = false)
        val cw = rows.first()
        assertEquals(RowStyle.Continue, cw.style)
        assertEquals(cw.continueItems.first().title, focusedTitle())
        // The row's name where a wide row's sits, and the next row's at 944, under it.
        val name = compose.onNodeWithText("Continue watching", useUnmergedTree = true).fetchSemanticsNode()
        assertEquals(548f, topOf(name), 4f)
        val next = compose.onNodeWithContentDescription("Next row: ${rows[1].headingLine(false)}").fetchSemanticsNode()
        assertEquals(944f, topOf(next), 4f)
        compose.onNodeWithContentDescription("Next row:", substring = true).assertIsDisplayed()
        // The words about the focused card, at the top: what OK and Hold OK do, since OK plays here.
        compose.onNodeWithText("Resume", useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithText("or remove it from this row", substring = true, useUnmergedTree = true).assertIsDisplayed()
        assertEquals(HomeShape.Rows, shape)
    }

    @Test
    fun `with nothing in progress Home opens on the first row there is, posters higher, the next name where it was`() {
        val rows = full.rows!!.filter { it.style != RowStyle.Continue }.drawn(live = false)
        val posters = rows.indexOfFirst { it.style == RowStyle.Poster }
        val first = rows[posters]
        show(full.copy(rows = rows.drop(posters)))
        assertEquals(first.items.first().title, focusedTitle())
        // The row's cards start a name's height under its name, which sits at 452, higher than a wide row's.
        val cards = compose.onAllNodesWithContentDescription("row 1 of", substring = true, useUnmergedTree = true).fetchSemanticsNodes().first()
        assertEquals(452f + 35f, topOf(cards), 6f)
        val next = compose.onNodeWithContentDescription("Next row:", substring = true).fetchSemanticsNode()
        assertEquals(944f, topOf(next), 4f)
        compose.onNodeWithText("or remove it from this row", substring = true, useUnmergedTree = true).assertDoesNotExist()
        assertEquals(HomeShape.Posters, shape)
    }

    @Test
    fun `a row that goes while it has focus hands it to the row that moves up into its place`() {
        show(full)
        val rows = full.rows!!.drawn(live = false)
        compose.runOnIdle { home = full.copy(rows = full.rows!!.filter { it.style != RowStyle.Continue }) }
        compose.waitForIdle()
        val next = rows[1]
        assertEquals("the next row's first card", next.items.firstOrNull()?.title ?: next.episodes.first().showTitle, focusedTitle())
        compose.onNodeWithContentDescription("row 1 of", substring = true, useUnmergedTree = true).assertIsDisplayed()
    }

    @Test
    fun `under the last row is the end's line`() {
        val rows = full.rows!!.drawn(live = false)
        show(full.copy(rows = rows.take(1)))
        // The end itself, composed under the row and faded out, says nothing until it shows.
        compose.onNodeWithText(END_TITLE).assertIsDisplayed()
        compose.onNodeWithText("Edit rows · Back to the top").assertIsDisplayed()
        compose.onAllNodesWithContentDescription("Next row:", substring = true).fetchSemanticsNodes().let { assertEquals(0, it.size) }
    }
}
