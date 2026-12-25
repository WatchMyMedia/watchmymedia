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
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import media.watchmy.client.fake.FakeData
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.tv.home.END_TITLE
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
 * size: Home opens on its first row, the rail hands focus back to where it
 * was, ▲ ▼ bring each row up and restore its card, a key pressed while a
 * row slides in acts on the row arriving, Back goes to the first row's
 * first card, and Back from a page puts focus back on the card that opened
 * it.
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
    fun `Home opens on Continue watching's first card, with the next row's name under it`() {
        val first = home.continueWatching.first().title
        assertEquals("Home opens on Continue watching's first card", first, focused())
        assertFocusShowing(1)
        compose.onNodeWithContentDescription("Next row:", substring = true).assertIsDisplayed()
        // What OK and Hold OK do here, since OK plays and the card's menu holds the rest.
        compose.onNodeWithText("Resume", useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithText("or remove it from this row", substring = true, useUnmergedTree = true).assertIsDisplayed()
        press(Key.DirectionUp)
        assertEquals("Up from the first row stays", first, focused())
        press(Key.DirectionLeft)
        assertEquals("The rail opens on its active section", "Home", focused())
        press(Key.DirectionRight)
        assertEquals("Right from the rail puts focus back on the card", first, focused())
    }

    @Test
    fun `Remove from Continue watching in a card's menu puts the next title in its place, with the focus`() {
        assertEquals(home.continueWatching[0].title, focused())
        hold()
        assertTrue("Hold OK's menu opens on its first entry", focusedInPanel().startsWith("Go to the "))
        pressInPanel(Key.DirectionDown)
        assertEquals(media.watchmy.client.model.REMOVE_FROM_CONTINUE, focusedInPanel())
        pressInPanel(Key.DirectionCenter)
        compose.waitUntil(5_000) { runCatching { focused() == home.continueWatching[1].title }.getOrDefault(false) }
        assertFocusShowing(1)
    }

    @Test
    fun `the Menu key opens the menu Hold OK opens, on a title and on a channel`() {
        press(Key.Menu)
        assertTrue("on its first entry too", focusedInPanel().startsWith("Go to the "))
        // It opens nothing more over it.
        pressInPanel(Key.Menu)
        assertTrue(focusedInPanel().startsWith("Go to the "))
        pressInPanel(Key.DirectionDown)
        assertEquals(media.watchmy.client.model.REMOVE_FROM_CONTINUE, focusedInPanel())
        pressInPanel(Key.DirectionCenter)
        compose.waitUntil(5_000) { runCatching { focused() == home.continueWatching[1].title }.getOrDefault(false) }

        press(Key.DirectionDown) // Live TV, as the fakes arrange it.
        press(Key.Menu)
        assertEquals("Record", focusedInPanel())
    }

    @Test
    fun `the Menu key on an episode that Hold OK plays does nothing`() {
        repeat(4) { press(Key.DirectionDown) } // Live TV, Recently added shows, a list, then Recently aired.
        val aired = home.recentlyAired.first()
        assertEquals(aired.showTitle, focused())
        press(Key.Menu)
        assertEquals("still on its card", aired.showTitle, focused())
        assertTrue(compose.onAllNodes(isDialog()).fetchSemanticsNodes().isEmpty())
    }

    @Test
    fun `Hold OK on an On now card offers Record and See the guide`() {
        press(Key.DirectionDown) // Live TV, as the fakes arrange it.
        assertTrue("${focused()} is a channel card", focused().endsWith("Watch live"))
        compose.onNodeWithText("Record, or see the guide", useUnmergedTree = true).assertIsDisplayed()
        hold()
        assertEquals("The menu opens on Record", "Record", focusedInPanel())
        pressInPanel(Key.DirectionDown)
        assertEquals("See the guide", focusedInPanel())
        pressInPanel(Key.DirectionCenter)
        compose.waitUntil(5_000) { runCatching { compose.onNode(isFocused() and hasAnyAncestor(isDialog())).fetchSemanticsNode(); false }.getOrDefault(true) }
        compose.waitForIdle()
        assertTrue("The guide opened", compose.onAllNodesWithContentDescription("row 2 of", substring = true, useUnmergedTree = true).fetchSemanticsNodes().none { it.boundsInRoot.height > 0f })
    }

    @Test
    fun `Right from the rail goes back to the card left, and a run of left stops at the first`() {
        val first = home.continueWatching[0].title
        assertEquals(first, focused())
        press(Key.DirectionLeft)
        assertEquals("The rail opens on its active section", "Home", focused())
        press(Key.DirectionRight)
        assertEquals("Right from the rail puts focus back on the first card", first, focused())

        press(Key.DirectionRight)
        val second = home.continueWatching[1].title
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
    fun `Down brings the next row up, and up brings back the one before on the card it had`() {
        assertEquals(home.continueWatching[0].title, focused())
        press(Key.DirectionDown) // Live TV, as the fakes arrange it.
        val channel = focused()
        assertTrue("$channel is a channel card", channel.endsWith("Watch live"))
        assertFocusShowing(2)
        press(Key.DirectionRight)
        val second = focused()
        assertNotEquals(channel, second)
        press(Key.DirectionDown)
        assertTrue("${focused()} is in Recently added shows", focused() in home.recentlyAddedShows.map { it.title })
        assertFocusShowing(3)
        press(Key.DirectionUp)
        assertEquals("The Live row comes back to the channel it had focus on", second, focused())
        press(Key.DirectionUp)
        assertEquals("Up from the second row returns to the first", home.continueWatching[0].title, focused())
        assertFocusShowing(1)
    }

    @Test
    fun `Back goes to the first row's first card from a later row or a later card, then leaves`() {
        repeat(3) { press(Key.DirectionDown) } // Four rows in: a list row.
        assertFocusShowing(4)
        back()
        assertEquals("Back goes to the first row's first card", home.continueWatching[0].title, focused())
        assertFocusShowing(1)

        repeat(2) { press(Key.DirectionRight) }
        assertEquals(home.continueWatching[2].title, focused())
        back()
        assertEquals("from a later card of the first row too", home.continueWatching[0].title, focused())
        compose.onNode(isFocused()).assertIsDisplayed()

        back()
        assertTrue("From the first row's first card, Back leaves the app", compose.activity.isFinishing)
    }

    @Test
    fun `Removing a row's last card puts focus on the one before, and removing the only card on the next row`() {
        val titles = home.continueWatching.map { it.title }
        repeat(titles.size - 1) { press(Key.DirectionRight) }
        assertEquals(titles.last(), focused())
        for (left in titles.size - 1 downTo 1) {
            removeFromContinue()
            compose.waitUntil(5_000) { runCatching { focused() == titles[left - 1] }.getOrDefault(false) }
            assertFocusShowing(1)
            assertFocusWhole()
        }
        // Continue watching's only card: the row goes, and the next one moves up into its place, on its first card.
        removeFromContinue()
        compose.waitUntil(5_000) { runCatching { focused().endsWith("Watch live") }.getOrDefault(false) }
        assertFocusShowing(1)
        compose.onNodeWithText("Continue watching", useUnmergedTree = true).assertDoesNotExist()
    }

    @Test
    fun `Under the last row is the end's name, and the end offers Edit rows and Back to the top`() {
        repeat(17) { press(Key.DirectionDown) } // More presses than rows (the watchlists' too): the end swallows the rest.
        assertEquals("Edit rows", focused())
        compose.onNodeWithText(END_TITLE).assertIsDisplayed()
        press(Key.DirectionUp)
        // The last row, with what follows it in the next row's place.
        compose.onNodeWithText("Edit rows · Back to the top", useUnmergedTree = true).assertIsDisplayed()
        press(Key.DirectionDown)
        press(Key.DirectionRight)
        assertEquals("Back to the top", focused())
        press(Key.DirectionCenter)
        assertEquals("Back to the top puts focus on the first row's first card", home.continueWatching[0].title, focused())
        assertFocusShowing(1)
    }

    @Test
    fun `Back from a show puts focus back on its card`() {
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
        assertFocusShowing(2)
    }

    @Test
    fun `Left or right pressed while the next row slides in moves along that row`() {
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
            assertFocusShowing(3)

            press(Key.DirectionLeft)
            assertEquals(first, focused())
            press(Key.DirectionUp)
            assertFocusShowing(2)
        }
    }

    @Test
    fun `OK pressed while the next row slides in opens that row's card`() {
        press(Key.DirectionDown) // Live TV.
        compose.mainClock.autoAdvance = false
        tap(Key.DirectionDown)
        compose.mainClock.advanceTimeBy(100)
        tap(Key.DirectionCenter)
        settle()
        compose.onNodeWithContentDescription("row 3 of", substring = true, useUnmergedTree = true).assertDoesNotExist()

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertTrue("${focused()} is the show that was opened, not the channel above it", focused() in home.recentlyAddedShows.map { it.title })
        assertFocusShowing(3)
    }

    @Test
    fun `Left from a row still sliding in opens the rail, and right comes back to that row`() {
        press(Key.DirectionDown) // Live TV.
        compose.mainClock.autoAdvance = false
        tap(Key.DirectionDown)
        compose.mainClock.advanceTimeBy(100)
        tap(Key.DirectionLeft)
        settle()
        assertEquals("Home", focused())
        compose.onNodeWithContentDescription("row 3 of", substring = true, useUnmergedTree = true).assertIsDisplayed()

        press(Key.DirectionRight)
        assertTrue("${focused()} is in Recently added shows", focused() in home.recentlyAddedShows.map { it.title })
        assertFocusShowing(3)
    }

    @Test
    fun `Back while a row slides in goes to the first row's first card`() {
        press(Key.DirectionDown)
        compose.mainClock.autoAdvance = false
        tap(Key.DirectionDown)
        compose.mainClock.advanceTimeBy(100)
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settle()
        assertEquals(home.continueWatching[0].title, focused())
        compose.onNode(isFocused()).assertIsDisplayed()
    }

    @Test
    fun `Up and down pressed against a slide leave focus on the row showing`() {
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
            // Back went to the first row: then Live TV.
            press(Key.DirectionDown)
            assertFocusShowing(2)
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
        // Its title, in the row showing: the rows above and below it don't say theirs.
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

    /** Goes down to Recently added shows' row; its titles, in the row's order. */
    private fun toRecentlyAddedShows(): List<String> {
        press(Key.DirectionDown) // Live TV.
        press(Key.DirectionDown)
        val shows = home.recentlyAddedShows.map { it.title }
        assertTrue("${focused()} is in Recently added shows", focused() in shows)
        return shows
    }

    /** The focused element is on screen, in the row TalkBack hears as the [place]th: the row showing is the one with focus. */
    private fun assertFocusShowing(place: Int) {
        compose.onNode(isFocused()).assertIsDisplayed()
        compose.onNodeWithContentDescription("row $place of", substring = true, useUnmergedTree = true).assertIsDisplayed()
    }

    /** The focused element is wholly on the screen, not cut off at its edge. */
    private fun assertFocusWhole() {
        compose.waitForIdle()
        val screen = compose.onRoot().fetchSemanticsNode().boundsInRoot
        val card = compose.onNode(isFocused()).fetchSemanticsNode().boundsInRoot
        assertTrue("$card is within $screen", card.left >= screen.left - 1f && card.right <= screen.right + 1f)
    }

    /** Remove from Continue watching, from the focused card's menu. */
    private fun removeFromContinue() {
        hold()
        pressInPanel(Key.DirectionDown)
        assertEquals(media.watchmy.client.model.REMOVE_FROM_CONTINUE, focusedInPanel())
        pressInPanel(Key.DirectionCenter)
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

    /** Every line of the focused element: a card's title and its line. */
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
