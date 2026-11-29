package media.watchmy.client.tv

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import media.watchmy.client.fake.FakeData
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.MORE_TO_WATCH
import media.watchmy.client.tv.components.ContentStart
import media.watchmy.client.tv.components.RowStart
import media.watchmy.client.ui.LocalAppServices
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Moving around the TV app with the D-pad, on the fakes at a 1080p TV's
 * size: Home leads with what you were watching, with More to watch under
 * it, the rail hands focus back
 * to where it was, Home's screens page on
 * ▲ ▼ and restore each row's card, a key pressed
 * while a screen slides in acts on the row arriving, and Back from a page
 * puts focus back on the card that opened it.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class HomeFocusTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val home = FakeData.home()

    @Before
    fun start() {
        fakeLatencyMs = 0
        // One server: these rows and grids are the Living room server's own, as another server's titles would join them.
        val services = quietTvFakes(several = false)
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) { TvApp() }
        }
        compose.waitForIdle()
    }

    @Test
    fun `Home leads with what you were watching, and the rows follow without it`() {
        val lead = home.continueWatching.first().title
        assertEquals("Home opens on Resume", "Resume", focused())
        compose.onAllNodesWithText(lead, useUnmergedTree = true).fetchSemanticsNodes().single { it.boundsInRoot.height > 0f }
        compose.onNodeWithText("Go to episode", useUnmergedTree = true).assertIsDisplayed()
        // The next row's name along the foot (the screen after it, composed below, has one too).
        compose.onAllNodesWithContentDescription("Next row:", useUnmergedTree = true).onFirst().assertIsDisplayed()
        press(Key.DirectionLeft)
        assertEquals("The rail opens on its active section", "Home", focused())
        press(Key.DirectionRight)
        assertEquals("Right from the rail puts focus back on Resume", "Resume", focused())

        press(Key.DirectionDown)
        val first = home.continueWatching[1].title
        assertTrue("More to watch starts with Continue watching's next title", first in focusedTexts())
        press(Key.DirectionDown)
        assertEquals("Continue watching follows, without the title on the card", first, focused())
        compose.onNodeWithText("Row 1 of ", substring = true, useUnmergedTree = true).assertIsDisplayed()
        press(Key.DirectionUp)
        assertTrue("Up from the first row goes back to More to watch's card", first in focusedTexts())
        press(Key.DirectionUp)
        assertEquals("And up from there to Resume", "Resume", focused())
    }

    @Test
    fun `More to watch has a card from each row under the lead, each labelled with its row, and the lead stays put`() {
        compose.onNodeWithText(MORE_TO_WATCH, useUnmergedTree = true).assertIsDisplayed()
        press(Key.DirectionDown)
        // Its title, its own line ("1 h 12 min left · ends 8:41 PM"), and its row's name on its picture.
        val first = focusedTexts()
        assertEquals(home.continueWatching[1].title, first[0])
        assertTrue("${first[1]} says how long is left and when it ends", first[1].contains(" left · ends "))
        assertTrue("Continue watching" in first)
        press(Key.DirectionRight)
        assertTrue("then what's on now, from the Live TV row", focused().startsWith("On now: "))
        press(Key.DirectionRight)
        val show = focusedTexts()
        assertTrue("then Recently added's first show", "Recently added" in show)
        assertTrue("not the lead's", show[0] in home.recentlyAddedShows.map { it.title } && show[0] != home.continueWatching[0].title)
        // The lead doesn't follow focus: its title and its buttons stay.
        compose.onNodeWithText("Resume", useUnmergedTree = true).assertIsDisplayed()
        compose.onAllNodesWithText(home.continueWatching[0].title, useUnmergedTree = true).fetchSemanticsNodes().single { it.boundsInRoot.height > 0f }
    }

    @Test
    fun `Back from More to watch goes to Resume first`() {
        press(Key.DirectionDown)
        press(Key.DirectionRight)
        back()
        assertEquals("Resume", focused())
        compose.onNode(isFocused()).assertIsDisplayed()
    }

    @Test
    fun `Up from More to watch goes back to the lead's button used last, and down comes back to the card`() {
        press(Key.DirectionRight)
        assertEquals("Go to episode", focused())
        press(Key.DirectionDown)
        press(Key.DirectionRight)
        val card = focused()
        press(Key.DirectionUp)
        assertEquals("Go to episode", focused())
        press(Key.DirectionDown)
        assertEquals("More to watch comes back to the card it had", card, focused())
    }

    @Test
    fun `Left from More to watch's first card opens the rail, and right comes back to it`() {
        press(Key.DirectionDown)
        val first = focused()
        press(Key.DirectionLeft)
        assertEquals("Home", focused())
        press(Key.DirectionRight)
        assertEquals(first, focused())
    }

    @Test
    fun `A show opened from More to watch puts focus back on its card`() {
        press(Key.DirectionDown)
        press(Key.DirectionRight)
        press(Key.DirectionRight)
        val card = focusedTexts()
        press(Key.DirectionCenter)
        assertNotEquals("The show page took focus", card, focusedTexts())
        back()
        assertEquals(card, focusedTexts())
        compose.onNodeWithText(MORE_TO_WATCH, useUnmergedTree = true).assertIsDisplayed()
    }

    @Test
    fun `Remove from Continue watching puts the next title on the card and keeps the focus`() {
        press(Key.DirectionRight)
        press(Key.DirectionRight)
        assertEquals(media.watchmy.client.model.REMOVE_FROM_CONTINUE, focused())
        compose.onNodeWithText(media.watchmy.client.tv.home.LEAD_REMOVE_NOTE, useUnmergedTree = true).assertIsDisplayed()
        press(Key.DirectionCenter)
        compose.waitUntil(5_000) { compose.onAllNodesWithText(home.continueWatching[1].title, useUnmergedTree = true).fetchSemanticsNodes().any { it.boundsInRoot.height > 0f && it.boundsInRoot.top < 400f } }
        assertEquals("Remove keeps the focus, for the next one", media.watchmy.client.model.REMOVE_FROM_CONTINUE, focused())
        press(Key.DirectionDown)
        assertTrue("Continue watching's card is the title after the new lead", home.continueWatching[2].title in focusedTexts())
        press(Key.DirectionDown)
        assertEquals("Continue watching starts after the new lead", home.continueWatching[2].title, focused())
    }

    @Test
    fun `Remove from Continue watching on More to watch's card puts the next title on it, with the focus`() {
        press(Key.DirectionDown)
        assertEquals(home.continueWatching[1].title, focused())
        hold()
        assertTrue("Hold OK's menu opens on its first entry", focusedInPanel().startsWith("Go to the "))
        pressInPanel(Key.DirectionDown)
        assertEquals(media.watchmy.client.model.REMOVE_FROM_CONTINUE, focusedInPanel())
        pressInPanel(Key.DirectionCenter)
        compose.waitUntil(5_000) { runCatching { focused() == home.continueWatching[2].title }.getOrDefault(false) }
        assertTrue("the next title you were watching took the card, and the focus", home.continueWatching[2].title in focusedTexts())
        assertTrue("Continue watching" in focusedTexts())
    }

    @Test
    fun `Right from the rail goes back to the card left, and a run of left stops at the first`() {
        toFirstRow()
        val first = home.continueWatching[1].title
        assertEquals(first, focused())
        press(Key.DirectionLeft)
        assertEquals("The rail opens on its active section", "Home", focused())
        press(Key.DirectionRight)
        assertEquals("Right from the rail puts focus back on the first card", first, focused())

        press(Key.DirectionRight)
        val second = home.continueWatching[2].title
        assertEquals(second, focused())
        press(Key.DirectionLeft)
        // A press by itself, after the run that reached the first card: the rail.
        compose.onRoot().performKeyInput {
            advanceEventTime(RowStart.RUN_MS + 100)
            pressKey(Key.DirectionLeft)
        }
        compose.waitForIdle()
        assertEquals("Home", focused())
        press(Key.DirectionRight)
        assertEquals(first, focused())
    }

    @Test
    fun `Down at a row pages to the next row's screen, and up comes back to the card it had`() {
        toFirstRow()
        assertEquals(home.continueWatching[1].title, focused())
        press(Key.DirectionDown) // The second row screen: Live TV, as the fakes arrange it.
        val channel = focused()
        assertTrue("$channel is a channel card", channel.endsWith("Watch live"))
        press(Key.DirectionRight)
        val second = focused()
        assertNotEquals(channel, second)
        press(Key.DirectionDown) // The next row screen.
        assertTrue("${focused()} is in Recently added shows", focused() in home.recentlyAddedShows.map { it.title })
        compose.onNodeWithText("Row 3 of ", substring = true, useUnmergedTree = true).assertExists()
        press(Key.DirectionUp)
        assertEquals("The Live row comes back to the channel it had focus on", second, focused())
        press(Key.DirectionUp)
        assertEquals("Up from the second row screen returns to the first row", home.continueWatching[1].title, focused())
        press(Key.DirectionUp)
        assertTrue("And up from there to More to watch", home.continueWatching[1].title in focusedTexts())
        press(Key.DirectionUp)
        assertEquals("Then the lead", "Resume", focused())
    }

    @Test
    fun `Back from a row screen goes to the first screen before leaving Home`() {
        repeat(5) { press(Key.DirectionDown) } // More to watch, then four rows in: a list row.
        compose.onNodeWithText("Row 4 of ", substring = true, useUnmergedTree = true).assertExists()

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals("Back goes to the first screen, on Resume", "Resume", focused())
        compose.onNode(isFocused()).assertIsDisplayed()
    }

    @Test
    fun `The last screen offers Edit rows and Back to the top`() {
        repeat(17) { press(Key.DirectionDown) } // More presses than rows (the watchlists' too): the end screen swallows the rest.
        assertEquals("Edit rows", focused())
        compose.onNodeWithText("That's everything on Home").assertExists()
        press(Key.DirectionRight)
        assertEquals("Back to the top", focused())
        press(Key.DirectionCenter)
        assertEquals("Back to the top puts focus on the lead's Resume", "Resume", focused())
    }

    @Test
    fun `Back from a show puts focus back on its card`() {
        toFirstRow()
        press(Key.DirectionDown) // Live TV sits below Continue watching.
        press(Key.DirectionDown)
        // Down from a wide card lands on the poster below it, which needn't be the row's first.
        val shows = home.recentlyAddedShows.map { it.title }
        val landed = focused()
        assertTrue("$landed is in Recently added shows", landed in shows)
        press(Key.DirectionRight)
        val card = shows[shows.indexOf(landed) + 1]
        assertEquals(card, focused())

        press(Key.DirectionCenter)
        // The show page names the show at its top and again in About the show, below.
        assertTrue("the show page is open", compose.onAllNodesWithText(card, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        assertNotEquals("The show page took focus", card, focused())

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(card, focused())
        press(Key.DirectionLeft)
        assertEquals("And the row is where it was", landed, focused())
    }

    @Test
    fun `A row keeps its card while a page opened from the next row comes and goes`() {
        toFirstRow()
        press(Key.DirectionDown) // Live TV.
        press(Key.DirectionRight)
        val channel = focused()
        press(Key.DirectionDown) // Recently added shows.
        val show = focused()
        press(Key.DirectionCenter)
        assertNotEquals("The show page took focus", show, focused())

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(show, focused())
        press(Key.DirectionUp)
        assertEquals("The Live row comes back to the channel it had before the show page opened", channel, focused())
        assertFocusShowing("Row 2 of ")
    }

    @Test
    fun `Left or right pressed while the next row slides in moves along that row`() {
        toFirstRow()
        press(Key.DirectionDown) // Live TV.
        press(Key.DirectionDown) // Recently added shows: which cards ▼ and then ▶ land on.
        val first = focused()
        press(Key.DirectionRight)
        val second = focused()
        press(Key.DirectionLeft)
        press(Key.DirectionUp)

        // Every frame of the slide and the one after it: focus used to move only once the slide had ended, and a
        // sideways press before that left the row on screen with focus on the row above.
        for (at in 0L..480L step 16L) {
            compose.mainClock.autoAdvance = false
            tap(Key.DirectionDown)
            compose.mainClock.advanceTimeBy(at)
            tap(Key.DirectionRight)
            settle()
            assertEquals("▶ $at ms into the slide moves along the row arriving", second, focused())
            assertFocusShowing("Row 3 of ")

            press(Key.DirectionLeft)
            assertEquals(first, focused())
            press(Key.DirectionUp)
            assertFocusShowing("Row 2 of ")
        }
    }

    @Test
    fun `OK pressed while the next row slides in opens that row's card`() {
        toFirstRow()
        press(Key.DirectionDown) // Live TV.
        compose.mainClock.autoAdvance = false
        tap(Key.DirectionDown)
        compose.mainClock.advanceTimeBy(100)
        tap(Key.DirectionCenter)
        settle()
        compose.onNodeWithText("Row 3 of ", substring = true, useUnmergedTree = true).assertDoesNotExist()

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertTrue("${focused()} is the show that was opened, not the channel above it", focused() in home.recentlyAddedShows.map { it.title })
        assertFocusShowing("Row 3 of ")
    }

    @Test
    fun `Left from a row still sliding in opens the rail, and right comes back to that row`() {
        toFirstRow()
        press(Key.DirectionDown) // Live TV.
        compose.mainClock.autoAdvance = false
        tap(Key.DirectionDown)
        compose.mainClock.advanceTimeBy(100)
        tap(Key.DirectionLeft)
        settle()
        assertEquals("Home", focused())
        compose.onNodeWithText("Row 3 of ", substring = true, useUnmergedTree = true).assertIsDisplayed()

        press(Key.DirectionRight)
        assertTrue("${focused()} is in Recently added shows", focused() in home.recentlyAddedShows.map { it.title })
        assertFocusShowing("Row 3 of ")
    }

    @Test
    fun `Back while a row slides in goes to the first screen`() {
        toFirstRow()
        press(Key.DirectionDown)
        compose.mainClock.autoAdvance = false
        tap(Key.DirectionDown)
        compose.mainClock.advanceTimeBy(100)
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settle()
        assertEquals("Resume", focused())
        compose.onNode(isFocused()).assertIsDisplayed()
    }

    @Test
    fun `Up and down pressed against a slide leave focus on the screen showing`() {
        toFirstRow()
        press(Key.DirectionDown) // Live TV.
        for (at in listOf(0L, 100L, 300L, 416L, 432L)) {
            compose.mainClock.autoAdvance = false
            tap(Key.DirectionDown)
            compose.mainClock.advanceTimeBy(at)
            tap(Key.DirectionUp)
            compose.mainClock.advanceTimeBy(48)
            tap(Key.DirectionRight)
            tap(Key.DirectionDown)
            settle()
            compose.onNode(isFocused()).assertIsDisplayed()

            compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
            compose.waitForIdle()
            toFirstRow() // Back went to the lead: More to watch, Continue watching, then Live TV.
            press(Key.DirectionDown)
            assertFocusShowing("Row 2 of ")
        }
    }

    @Test
    fun `A run of left stops at a row's first card, and a press by itself opens the rail`() {
        val shows = toRecentlyAddedShows()
        repeat(4) { press(Key.DirectionRight) }

        // Presses 50 ms apart, more of them than there are cards to the left.
        compose.onRoot().performKeyInput { repeat(12) { pressKey(Key.DirectionLeft) } }
        compose.waitForIdle()
        assertEquals("The run stops at the first card instead of opening the rail", shows.first(), focused())

        compose.onRoot().performKeyInput {
            advanceEventTime(RowStart.RUN_MS + 100)
            pressKey(Key.DirectionLeft)
        }
        compose.waitForIdle()
        assertEquals("A press by itself goes to the rail", "Home", focused())
        press(Key.DirectionRight)
        assertEquals(shows.first(), focused())
    }

    @Test
    fun `Left held down stops at a row's first card`() {
        val shows = toRecentlyAddedShows()
        repeat(4) { press(Key.DirectionRight) }

        compose.onRoot().performKeyInput {
            keyDown(Key.DirectionLeft)
            advanceEventTime(3_000)
            keyUp(Key.DirectionLeft)
        }
        compose.waitForIdle()
        assertEquals(shows.first(), focused())
    }

    @Test
    fun `Moving back along a row keeps the card before the focused one in view`() {
        val shows = toRecentlyAddedShows()
        // To the row's end, which scrolls it (ten posters and See all are more than a screen holds), then back to the third card.
        repeat(shows.size + 1) { press(Key.DirectionRight) }
        repeat(shows.size - 2) { press(Key.DirectionLeft) }
        assertEquals(shows[2], focused())

        // The row has scrolled back with focus: the second card sits where the row starts, whole, and the third after it.
        val start = compose.onRoot().fetchSemanticsNode().boundsInRoot.width * ContentStart.value / 1920f
        // Its title, on the screen showing: other screens' rows have the show too, clipped to nothing.
        val before = compose.onAllNodesWithText(shows[1], useUnmergedTree = true).fetchSemanticsNodes().single { it.boundsInRoot.height > 0f }.boundsInRoot
        assertEquals("${shows[1]} starts where the row does", start, before.left, 2f)
        assertTrue("The focused card sits after it", compose.onNode(isFocused()).fetchSemanticsNode().boundsInRoot.left > before.left + 100f)

        // The row keeps that place while another row has focus and it shrinks, and when it grows again.
        press(Key.DirectionDown)
        press(Key.DirectionUp)
        assertEquals(shows[2], focused())
        val back = compose.onAllNodesWithText(shows[1], useUnmergedTree = true).fetchSemanticsNodes().single { it.boundsInRoot.height > 0f }.boundsInRoot
        assertEquals("${shows[1]} is back where the row starts", start, back.left, 2f)

        press(Key.DirectionLeft)
        press(Key.DirectionLeft)
        assertEquals(shows.first(), focused())
        assertEquals("At the start focus moves into the first place", start, compose.onNode(isFocused()).fetchSemanticsNode().boundsInRoot.left, 2f)
    }

    /** Pages to Recently added shows' row screen; its titles, in the row's order. */
    private fun toRecentlyAddedShows(): List<String> {
        toFirstRow()
        press(Key.DirectionDown) // Live TV.
        press(Key.DirectionDown)
        val shows = home.recentlyAddedShows.map { it.title }
        assertTrue("${focused()} is in Recently added shows", focused() in shows)
        return shows
    }

    /** The focused element is on screen, and so is the heading counter that starts with [counter]: the page showing is the one with focus. */
    private fun assertFocusShowing(counter: String) {
        compose.onNode(isFocused()).assertIsDisplayed()
        compose.onNodeWithText(counter, substring = true, useUnmergedTree = true).assertIsDisplayed()
    }

    /** From Resume: ▼ into More to watch, and ▼ again to the first row's screen, Continue watching. */
    private fun toFirstRow() {
        press(Key.DirectionDown)
        press(Key.DirectionDown)
        compose.onNodeWithText("Row 1 of ", substring = true, useUnmergedTree = true).assertIsDisplayed()
    }

    /** Hold OK: the key held past a long press. */
    private fun hold() {
        compose.onRoot().performKeyInput {
            keyDown(Key.DirectionCenter)
            advanceEventTime(1_500)
            keyUp(Key.DirectionCenter)
        }
        compose.waitForIdle()
    }

    /** The focused element's title in an open panel, a window of its own. */
    private fun focusedInPanel(): String {
        val node = compose.onNode(isFocused() and hasAnyAncestor(isDialog())).fetchSemanticsNode()
        return node.config.getOrNull(SemanticsProperties.Text)?.firstOrNull { it.text.isNotBlank() }?.text ?: error("The focused element has no text")
    }

    private fun pressInPanel(key: Key) {
        compose.onNode(isFocused() and hasAnyAncestor(isDialog())).performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    private fun back() {
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
    }

    /** Every line of the focused element: a More to watch card's title, its line and its row's name. */
    private fun focusedTexts(): List<String> =
        compose.onNode(isFocused()).fetchSemanticsNode().config.getOrNull(SemanticsProperties.Text)?.map { it.text }?.filter { it.isNotBlank() }.orEmpty()

    /** The focused element's title: a card's first line, a button's label or a rail item's name. */
    private fun focused(): String {
        val node = compose.onNode(isFocused()).fetchSemanticsNode()
        return node.config.getOrNull(SemanticsProperties.Text)?.firstOrNull { it.text.isNotBlank() && !BADGES.matches(it.text) }?.text
            ?: node.config.getOrNull(SemanticsProperties.ContentDescription)?.firstOrNull()
            ?: error("The focused element has no text")
    }

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    /** A key press with the clock stopped, for one that lands partway through a slide. */
    private fun tap(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
    }

    /** Lets the clock run again until everything has come to rest. */
    private fun settle() {
        compose.mainClock.autoAdvance = true
        compose.waitForIdle()
    }

    private companion object {
        /** Quality and New badges come before a poster's title. */
        val BADGES = Regex("4K|1080p|720p|SD|HDR|HDR10|New|Dolby Vision", RegexOption.IGNORE_CASE)
    }
}
