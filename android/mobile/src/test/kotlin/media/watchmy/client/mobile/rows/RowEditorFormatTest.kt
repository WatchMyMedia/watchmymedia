package media.watchmy.client.mobile.rows

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.hasScrollToKeyAction
import androidx.compose.ui.test.performScrollToKey
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.LivingRoom
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.ROW_FORMATS_API_LEVEL
import media.watchmy.client.model.RowIds
import media.watchmy.client.model.RowScreens
import media.watchmy.client.ui.LocalAppServices
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Edit Home on the phone, on the fakes: a row of titles has Posters and
 * Wide cards under its line, from a server that offers formats, and Done
 * saves the one chosen.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class RowEditorFormatTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val fake = FakeAppServices()
    private var latency = 0L
    private var closed = 0

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    private fun open(level: Int) {
        runBlocking { fake.servers.select(LivingRoom.copy(apiLevel = level)) }
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides fake) {
                RowEditorScreen(RowScreens.HOME, "Home", onClose = { closed++ }, onOpenList = {})
            }
        }
        compose.waitForIdle()
    }

    private fun format(row: String, word: String) = compose.onNodeWithContentDescription("Show $row as $word")

    private fun scrollTo(id: String) {
        compose.onNode(hasScrollToKeyAction()).performScrollToKey(id)
        compose.waitForIdle()
    }

    @Test
    fun `a row of titles turns to wide cards, and Done saves it`() {
        open(ROW_FORMATS_API_LEVEL)
        compose.onNode(hasText("Show a row of titles as posters or wide cards.", substring = true)).assertExists()
        compose.onNode(hasText("Reset goes back to the rows and formats everyone on this server starts with.")).assertExists()
        assertTrue("Continue watching has no formats", compose.onAllNodes(hasContentDescription("Show Continue watching as", substring = true)).fetchSemanticsNodes().isEmpty())
        scrollTo(RowIds.RECENTLY_ADDED_MOVIES)
        format("Movies · Recently added", "posters").assertIsSelected()
        format("Movies · Recently added", "wide cards").assertIsNotSelected().performClick()
        compose.waitForIdle()
        format("Movies · Recently added", "wide cards").assertIsSelected()
        format("Movies · Recently added", "posters").assertIsNotSelected()
        scrollTo(RowIds.RECENTLY_RELEASED)
        format("Movies · Recently released", "wide cards").assertIsSelected()

        compose.onNode(hasText("Done")).performClick()
        compose.waitForIdle()
        assertEquals(1, closed)
        val saved = runBlocking { fake.rows.layout(RowScreens.HOME) }.rows.first { it.id == RowIds.RECENTLY_ADDED_MOVIES }
        assertEquals("wide", saved.style)
    }

    @Test
    fun `a server from before formats offers none`() {
        open(ROW_FORMATS_API_LEVEL - 1)
        scrollTo(RowIds.RECENTLY_ADDED_MOVIES)
        compose.onNode(hasText("Recently added · Movies"), useUnmergedTree = true).assertExists()
        assertTrue(compose.onAllNodes(hasContentDescription("as wide cards", substring = true)).fetchSemanticsNodes().isEmpty())
        compose.onNode(hasText("Show a row of titles", substring = true)).assertDoesNotExist()
        compose.onNode(hasText("Reset goes back to the rows everyone on this server starts with.")).assertExists()
    }
}
