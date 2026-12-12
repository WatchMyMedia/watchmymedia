package media.watchmy.client.tv.settings

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.isRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AI_TV_ADD_KEY_TITLE
import media.watchmy.client.model.AiFeature
import media.watchmy.client.model.AiState
import media.watchmy.client.tv.TvApp
import media.watchmy.client.tv.quietTvFakes
import media.watchmy.client.ui.LocalAppServices
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Settings › AI on the TV, on the fakes: after Notifications only for a
 * person who has AI; what is on and on whose key; a switch per feature in
 * the boards' order, each saved with OK; the key in use; and where a key is
 * added, which is never on the TV.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class SettingsAiTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private var latency = 0L

    @Before fun fast() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restore() {
        fakeLatencyMs = latency
    }

    private fun start(ai: AiState?): FakeAppServices {
        val services = quietTvFakes(ai = ai)
        compose.setContent { CompositionLocalProvider(LocalAppServices provides services) { TvApp() } }
        compose.waitForIdle()
        press(Key.DirectionLeft)
        repeat(8) { if (focused() != "Settings") press(Key.DirectionDown) }
        press(Key.DirectionCenter)
        assertEquals("Playback", focused())
        return services
    }

    @Test fun `AI follows Notifications, and its switches are saved with OK`() {
        val services = start(AiState.Own)
        repeat(4) { press(Key.DirectionDown) }
        assertEquals("AI", focused())
        assertTrue(exists("On · your own key"))
        assertTrue(exists("On for you, using your own Anthropic key. The same on every device you sign in on."))
        press(Key.DirectionRight)
        assertEquals("Questions while you watch", focused())
        press(Key.DirectionDown)
        assertEquals("Recap", focused())
        press(Key.DirectionDown)
        assertEquals("Ask the library", focused())
        press(Key.DirectionDown)
        assertEquals("Tonight", focused())
        assertTrue("Tonight starts off", exists("Off until you turn it on.", substring = true))
        press(Key.DirectionCenter)
        compose.waitForIdle()
        assertTrue(services.ai.status.value.has(AiFeature.Tonight))
        assertFalse("now on", exists("Off until you turn it on.", substring = true))
        press(Key.DirectionDown)
        assertEquals("Your key", focused())
        assertTrue(exists(AI_TV_ADD_KEY_TITLE))
        press(Key.DirectionDown)
        assertEquals("the key's note is the pane's foot, and takes no focus", "Your key", focused())
    }

    @Test fun `without a key of their own a person on the server's key sees it and where to add one`() {
        start(AiState.Server)
        repeat(4) { press(Key.DirectionDown) }
        assertTrue(exists("On for you, on this server’s key. The same on every device you sign in on."))
        assertTrue(exists(AI_TV_ADD_KEY_TITLE))
        // Places that exist: the phone app's page and the web's.
        assertTrue(exists("Open Settings › AI in the phone app, or Settings › You › AI on the web.", substring = true))
    }

    @Test fun `a person who needs a key is told what one turns on`() {
        start(AiState.NoKey)
        repeat(4) { press(Key.DirectionDown) }
        assertEquals("AI", focused())
        assertTrue(exists("What a key turns on"))
        assertFalse(exists("What you can use"))
    }

    @Test fun `with AI off there is no AI group`() {
        start(null)
        repeat(4) { press(Key.DirectionDown) }
        assertEquals("Account & devices", focused())
        assertFalse(exists("AI"))
    }

    private fun exists(text: String, substring: Boolean = false) = compose.onAllNodes(hasText(text, substring = substring, ignoreCase = true)).fetchSemanticsNodes().isNotEmpty()

    private fun focused(): String {
        val node = compose.onNode(isFocused()).fetchSemanticsNode()
        return node.config.getOrNull(SemanticsProperties.Text)?.firstOrNull { it.text.isNotBlank() && it.text.any(Char::isLetter) }?.text
            ?: node.config.getOrNull(SemanticsProperties.ContentDescription)?.firstOrNull()
            ?: ""
    }

    private fun press(key: Key) {
        compose.onAllNodes(isRoot()).onFirst().performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }
}
