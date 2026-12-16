package media.watchmy.client.tv.detail

import androidx.activity.ComponentActivity
import androidx.activity.ComponentDialog
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.isRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AiFailure
import media.watchmy.client.model.AiState
import media.watchmy.client.model.READ_MORE
import media.watchmy.client.model.ShowArrival
import media.watchmy.client.tv.TvTheme
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowDialog
import media.watchmy.client.ui.LocalAppServices

/**
 * Recap on the TV's show page, on the fakes: beside Resume for a show
 * partway through, the time left saying when it was last watched; OK opens
 * the story so far at the side on Resume, made once; Back puts focus back on
 * Recap. Without AI the page is as it was.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class ShowPageRecapTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private var latency = 0L

    @Before fun fast() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restore() {
        fakeLatencyMs = latency
    }

    /** Harbor Lights, partway through, last watched three weeks ago in the fakes. */
    private fun show(services: FakeAppServices) {
        services.ai.modelMs = 0
        compose.setContent { CompositionLocalProvider(LocalAppServices provides services) { TvTheme { ShowPageScreen(100, ShowArrival.Show, onPlay = {}) } } }
        compose.waitForIdle()
    }

    @Test fun `Recap is beside Resume and opens the story so far on Resume`() {
        val services = FakeAppServices(tv = true, ai = AiState.Own)
        show(services)
        assertTrue("Resume first: ${focused()}", focused().startsWith("Resume"))
        assertTrue("when it was last watched", exists("You last watched 3 weeks ago", substring = true))
        press(Key.DirectionRight)
        assertEquals("Recap", focused())
        press(Key.DirectionCenter)
        compose.waitUntil(5_000) { exists("The harbour closed in the first storm", substring = true) }
        assertTrue(exists("The story so far"))
        assertTrue("Resume in the panel: ${focused()}", focused().startsWith("Resume S"))
        assertTrue(exists("Made by AI from what the server has of the show", substring = true))

        backInDialog()
        assertFalse(exists("The story so far"))
        assertEquals("Recap", focused())

        // Again: the same recap, not another.
        press(Key.DirectionCenter)
        assertTrue(exists("The harbour closed in the first storm", substring = true))
        assertEquals(1, services.ai.recapsMade)
    }

    @Test fun `a recap that couldn't be made says why, with Try again`() {
        val services = FakeAppServices(tv = true, ai = AiState.Server)
        services.ai.recapFailure = AiFailure("provider", own = false, providerName = "Anthropic")
        show(services)
        press(Key.DirectionRight)
        press(Key.DirectionCenter)
        compose.waitUntil(5_000) { exists("Couldn’t make the recap") }
        services.ai.recapFailure = null
        press(Key.DirectionRight)
        assertEquals("Try again", focused())
        press(Key.DirectionCenter)
        compose.waitUntil(5_000) { exists("The harbour closed in the first storm", substring = true) }
    }

    /** Opens the recap from Recap, beside Resume, and waits for the story, with focus on Resume in the panel. */
    private fun openRecap(services: FakeAppServices) {
        show(services)
        press(Key.DirectionRight)
        press(Key.DirectionCenter)
        compose.waitUntil(5_000) { exists("The harbour closed in the first storm", substring = true) }
        assertTrue("Resume in the panel: ${focused()}", focused().startsWith("Resume S"))
    }

    /** The story's words have focus: the focused element in the panel holds them. */
    private fun storyFocused() =
        compose.onAllNodes(isFocused() and hasAnyAncestor(isDialog()) and hasAnyDescendant(hasText("The harbour closed in the first storm", substring = true))).fetchSemanticsNodes().isNotEmpty()

    /** How the recap was made, its last line, is in sight. */
    private fun endInSight() = runCatching { compose.onNode(hasText("Made by AI from what the server has of the show", substring = true), useUnmergedTree = true).assertIsDisplayed() }.isSuccess

    @Test fun `a long recap is read with up and down, and down at its end goes back to Resume`() {
        val services = FakeAppServices(tv = true, ai = AiState.Own)
        services.ai.recapLong = true
        openRecap(services)
        assertTrue("the hint says how to read on", exists(READ_MORE))
        assertFalse("how it was made is out of sight", endInSight())

        press(Key.DirectionUp)
        assertTrue("up from the buttons reaches the story: ${focused()}", storyFocused())
        assertFalse("the hint goes while the story has focus", exists(READ_MORE))

        var presses = 0
        while (!endInSight() && presses < 30) {
            press(Key.DirectionDown)
            presses++
            assertTrue("down moves the story, keeping focus", storyFocused())
        }
        assertTrue("down reaches how it was made", endInSight())
        assertTrue("the buttons stay", exists("Close"))

        press(Key.DirectionDown)
        assertTrue("down at the end goes back to Resume: ${focused()}", focused().startsWith("Resume S"))
    }

    @Test fun `a recap that fits takes no focus and shows no hint`() {
        openRecap(FakeAppServices(tv = true, ai = AiState.Own))
        assertTrue(endInSight())
        assertFalse(exists(READ_MORE))
        press(Key.DirectionUp)
        assertTrue(focused(), focused().startsWith("Resume S"))
    }

    @Test fun `without AI there is no Recap`() {
        show(FakeAppServices(tv = true))
        assertFalse(exists("Recap"))
        assertFalse(exists("You last watched", substring = true))
    }

    private fun exists(text: String, substring: Boolean = false) = compose.onAllNodes(hasText(text, substring = substring)).fetchSemanticsNodes().isNotEmpty()

    private fun focused(): String {
        val inDialog = compose.onAllNodes(isFocused() and hasAnyAncestor(isDialog())).fetchSemanticsNodes()
        val node = inDialog.firstOrNull() ?: compose.onNode(isFocused() and !hasAnyAncestor(isDialog())).fetchSemanticsNode()
        return node.config.getOrNull(SemanticsProperties.ContentDescription)?.firstOrNull()
            ?: node.config.getOrNull(SemanticsProperties.Text)?.joinToString(" ") { it.text }
            ?: ""
    }

    private fun press(key: Key) {
        val inDialog = compose.onAllNodes(isFocused() and hasAnyAncestor(isDialog())).fetchSemanticsNodes().isNotEmpty()
        val target = if (inDialog) compose.onNode(isFocused() and hasAnyAncestor(isDialog())) else compose.onAllNodes(isRoot()).onFirst()
        target.performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    private fun backInDialog() {
        val dialog = ShadowDialog.getLatestDialog() as? ComponentDialog
        assertNotNull("a panel is open", dialog)
        compose.runOnUiThread { dialog!!.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
    }
}
