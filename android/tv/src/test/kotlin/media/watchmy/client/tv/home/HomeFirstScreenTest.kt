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
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.input.key.Key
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
import org.junit.Assert.assertTrue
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
@OptIn(androidx.compose.ui.test.ExperimentalTestApi::class)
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

    private companion object {
        /** A few frames: well inside a slide, which takes 300 ms. */
        const val FRAMES_MS = 64L

        /** Past any slide. */
        const val SETTLED_MS = 600L
    }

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
    fun `before a key is pressed, a Continue watching that arrives late becomes where Home opens, with no slide`() {
        val cw = full.rows!!.first { it.style == RowStyle.Continue }
        show(full.copy(rows = full.rows!!.filter { it.style != RowStyle.Continue }))
        compose.mainClock.autoAdvance = false
        compose.runOnIdle { home = full }
        framesUntil { focusedTitle() == cw.continueItems.first().title }
        // From the frame focus arrives, the row is where a wide first row's name sits: a slide would start lower.
        fun nameTop() = topOf(compose.onNodeWithText("Continue watching", useUnmergedTree = true).fetchSemanticsNode())
        assertEquals(548f, nameTop(), 4f)
        compose.mainClock.advanceTimeBy(FRAMES_MS)
        assertEquals(548f, nameTop(), 4f)
        compose.mainClock.autoAdvance = true
    }

    @Test
    fun `after a key, a row that arrives or goes above the focused row moves nothing on screen`() {
        show(full)
        val count = full.rows!!.drawn(live = false).size
        compose.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
        compose.waitForIdle()
        val title = focusedTitle()
        val top = topOf(compose.onNode(isFocused()).fetchSemanticsNode())
        fun assertStill(what: String) {
            assertEquals(what, title, focusedTitle())
            assertEquals(what, top, topOf(compose.onNode(isFocused()).fetchSemanticsNode()), 2f)
        }
        fun placed(place: String) = compose.onAllNodesWithContentDescription(place, substring = true, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()
        val arrived = full.rows!!.drawn(live = false).first { it.style == RowStyle.Poster }.copy(id = "arrived")
        compose.mainClock.autoAdvance = false

        compose.runOnIdle { home = full.copy(rows = listOf(arrived) + full.rows!!) }
        framesUntil { placed("row 3 of ${count + 1}") }
        assertStill("as a row arrives above")
        compose.mainClock.advanceTimeBy(FRAMES_MS)
        assertStill("a few frames after a row arrives above")
        compose.mainClock.advanceTimeBy(SETTLED_MS)
        assertStill("once a row has arrived above")

        compose.runOnIdle { home = full.copy(rows = listOf(arrived) + full.rows!!.filter { it.style != RowStyle.Continue }) }
        framesUntil { placed("row 2 of $count") }
        assertStill("as a row goes above")
        compose.mainClock.advanceTimeBy(FRAMES_MS)
        assertStill("a few frames after a row goes above")
        compose.mainClock.advanceTimeBy(SETTLED_MS)
        assertStill("once a row has gone above")
        compose.mainClock.autoAdvance = true
    }

    @Test
    fun `a card that leaves the row hands focus to the one in its place, with the row where it was`() {
        val cw = full.rows!!.first { it.style == RowStyle.Continue }
        // Eight cards, so the row has scrolled by the sixth.
        val items = (cw.continueItems + cw.continueItems.take(3).mapIndexed { i, c -> c.copy(fileId = 9100L + i, title = "Also ${c.title}") })
        val long = full.copy(rows = full.rows!!.map { if (it.id == cw.id) it.copy(continueItems = items) else it })
        show(long)
        repeat(5) { compose.onRoot().performKeyInput { pressKey(Key.DirectionRight) }; compose.waitForIdle() }
        assertEquals(items[5].title, focusedTitle())
        val place = topLeft()

        compose.runOnIdle { home = long.copy(rows = long.rows!!.map { if (it.id == cw.id) it.copy(continueItems = items - items[5]) else it }) }
        compose.waitForIdle()
        assertEquals("the card now in its place", items[6].title, focusedTitle())
        assertEquals("where the card that left was", place, topLeft())

        // The last card: the one before it, still where it was.
        compose.onRoot().performKeyInput { pressKey(Key.DirectionRight) }
        compose.waitForIdle()
        assertEquals(items[7].title, focusedTitle())
        val last = topLeft()
        compose.runOnIdle { home = long.copy(rows = long.rows!!.map { if (it.id == cw.id) it.copy(continueItems = items - items[5] - items[7]) else it }) }
        compose.waitForIdle()
        assertEquals("the one before", items[6].title, focusedTitle())
        assertTrue("on the screen, left of where the last card was", topLeft().first < last.first && topLeft().first > 0f)
    }

    /** The focused card's left edge and top, in a 1080p TV's pixels. */
    private fun topLeft(): Pair<Float, Float> {
        val node = compose.onNode(isFocused()).fetchSemanticsNode()
        val scale = 1080f / compose.onRoot().fetchSemanticsNode().boundsInRoot.height
        return node.boundsInRoot.left * scale to node.boundsInRoot.top * scale
    }

    /** Moves the stopped clock on a frame at a time until [done], for at most half a second. */
    private fun framesUntil(done: () -> Boolean) {
        repeat(30) {
            if (runCatching(done).getOrDefault(false)) return
            compose.mainClock.advanceTimeByFrame()
        }
        assertTrue("within half a second", done())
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
