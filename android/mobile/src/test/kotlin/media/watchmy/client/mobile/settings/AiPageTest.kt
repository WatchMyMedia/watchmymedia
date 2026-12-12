package media.watchmy.client.mobile.settings

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isToggleable
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AiFeature
import media.watchmy.client.model.AiState
import media.watchmy.client.model.SettingsGroup
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WatchMyMediaPhoneTheme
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
 * Settings › AI on a phone, on the fakes: whose key is in use, the switches,
 * the key's buttons, and Add your key from the key to the model to saved.
 * The page is there only for a person who has AI.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class AiPageTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var latency = 0L

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    private fun show(services: FakeAppServices, open: SettingsGroup? = SettingsGroup.Ai) {
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) {
                WatchMyMediaPhoneTheme { SettingsScreen(onAddServer = {}, onSignedOut = {}, onLinkTv = {}, onNavigate = {}, open = open) }
            }
        }
        compose.waitForIdle()
    }

    private fun exists(text: String, substring: Boolean = false) = compose.onAllNodes(hasText(text, substring = substring)).fetchSemanticsNodes().isNotEmpty()

    @Test fun `the menu says whose key is in use, and only for a person who has AI`() {
        show(FakeAppServices(ai = AiState.Own), open = null)
        compose.onNodeWithText("On · your own key").performScrollTo().assertExists()
    }

    @Test fun `with AI off there is no AI page`() {
        show(FakeAppServices(), open = null)
        assertFalse(exists("AI"))
        assertFalse(exists("On · your own key"))
    }

    @Test fun `a person's own key has Replace, Change model and Remove, and the switches save`() {
        val services = FakeAppServices(ai = AiState.Own)
        show(services)
        compose.onNodeWithText("Replace key").performScrollTo().assertExists()
        compose.onNodeWithText("Change model").assertExists()
        compose.onNodeWithText("Remove key…").assertExists()
        compose.onNode(hasText("Recap") and isToggleable()).performScrollTo().performClick()
        compose.waitForIdle()
        assertFalse(services.ai.status.value.has(AiFeature.Recap))
    }

    private fun addKey(services: FakeAppServices, saved: (media.watchmy.client.model.MyAi) -> Unit = {}) {
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) {
                WatchMyMediaPhoneTheme { AiAddKeyScreen(my = null, serverName = "Living room", onSaved = saved, onOpenSearch = {}, onClose = {}, asDialog = false) }
            }
        }
        compose.waitForIdle()
    }

    @Test fun `Add your key opens from the page`() {
        val opened = mutableListOf<Boolean>()
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides FakeAppServices(ai = AiState.NoKey)) {
                WatchMyMediaPhoneTheme { SettingsScreen(onAddServer = {}, onSignedOut = {}, onLinkTv = {}, onNavigate = {}, open = SettingsGroup.Ai, onAddAiKey = { opened += it }) }
            }
        }
        compose.waitForIdle()
        assertTrue(exists("What a key turns on", substring = true) || exists("WHAT A KEY TURNS ON"))
        compose.onNodeWithText("Add your key").performScrollTo().performClick()
        assertEquals("a screen of its own on a phone", listOf(false), opened)
    }

    @Test fun `Add your key checks the key, offers its models and saves the one chosen`() {
        val services = FakeAppServices(ai = AiState.NoKey)
        var saved: media.watchmy.client.model.MyAi? = null
        addKey(services) { saved = it }
        assertTrue(exists("Whose AI service do you want to use?"))
        // A made-up key: the fakes take any that starts with "test-".
        compose.onNode(hasSetTextAction()).performTextInput("test-made-up-key-0042")
        compose.onNodeWithText("Check this key").performClick()
        compose.waitForIdle()
        assertTrue(exists("Your key works. Which model should answer?"))
        compose.onNodeWithText("Save key and use it").performClick()
        compose.waitForIdle()
        assertEquals(AiState.Own, services.ai.status.value.state)
        assertEquals("0042", saved!!.ownKey!!.last4)
        assertFalse("the key itself is never shown again", exists("test-made-up-key-0042", substring = true))
    }

    @Test fun `a key the provider refuses stays on the key's step`() {
        addKey(FakeAppServices(ai = AiState.NoKey))
        compose.onNode(hasSetTextAction()).performTextInput("test-refused-made-up-0007")
        compose.onNodeWithText("Check this key").performClick()
        compose.waitForIdle()
        assertFalse(exists("Your key works. Which model should answer?"))
        assertTrue(exists("Check this key"))
    }
}
