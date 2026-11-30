package media.watchmy.client.mobile.settings

import android.content.Intent
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextReplacement
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.SettingsAnchor
import media.watchmy.client.model.SettingsGroup
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WatchMyMediaPhoneTheme
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * Search settings on a phone: the field first in the list, the bar becoming
 * the field, the list filtering to the matches, a match opening its page at
 * the setting, Back to the matches and Back again closing the search.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class SettingsSearchScreenTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var latency = 0L

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    private val search = SettingsSearchState("", false, null)
    private var open by mutableStateOf<SettingsGroup?>(null)
    private val opened = mutableListOf<Pair<SettingsGroup, Boolean>>()

    /** Settings as the app hosts it: the search held above it, and [open] the page a match or a row opened. */
    private fun show(services: FakeAppServices = FakeAppServices(), admin: Boolean = true) {
        if (!admin) runBlocking { services.auth.signIn("Alex", "password") }
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) {
                WatchMyMediaPhoneTheme {
                    SettingsScreen(
                        onAddServer = {}, onSignedOut = {}, onLinkTv = {}, onNavigate = {},
                        open = open,
                        onOpenPage = { group, beside ->
                            opened += group to beside
                            open = group
                        },
                        onBack = { open = null },
                        onOpenRequests = {}, onOpenInbox = {}.takeIf { admin }, inboxCount = 3,
                        search = search,
                    )
                }
            }
        }
        compose.waitForIdle()
    }

    private fun type(text: String) {
        compose.onNode(hasSetTextAction()).performTextReplacement(text)
        compose.waitForIdle()
    }

    @Test fun `the field is first in the list, and a tap makes the bar the field`() {
        show()
        val field = compose.onNodeWithContentDescription("Search settings")
        field.assertIsDisplayed()
        compose.onNodeWithText("Settings").assertExists()
        field.performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription("Close search").assertExists()
        compose.onNode(hasSetTextAction()).performTextInput("sub")
        compose.waitForIdle()
        compose.onNodeWithText("5 results").assertExists()
        compose.onNodeWithContentDescription("Subtitle size, in Audio & subtitles").assertExists()
        // A setting found by its heading says so under its name.
        compose.onNodeWithContentDescription("Automatic download, in Audio & subtitles, Online subtitles").assertExists()
        // Groups with nothing to show are gone.
        compose.onNodeWithText("Playback").assertDoesNotExist()
        compose.onNodeWithText("Account & devices").assertDoesNotExist()
    }

    @Test fun `a match opens its page at the setting, and Back comes back to the matches, then closes the search`() {
        show()
        compose.onNodeWithContentDescription("Search settings").performClick()
        type("sub")
        compose.mainClock.autoAdvance = false
        compose.onNodeWithContentDescription("Subtitle size, in Audio & subtitles").performClick()
        compose.mainClock.advanceTimeBy(800)
        assertEquals(listOf(SettingsGroup.Languages to false), opened)
        assertEquals(SettingsTarget(SettingsGroup.Languages, SettingsAnchor.SUBTITLE_SIZE), search.target?.to)
        // The page has scrolled the setting into view; the ring goes after two seconds, and with it the target.
        compose.onNodeWithText("Largest").assertIsDisplayed()
        compose.mainClock.advanceTimeBy(2_500)
        compose.mainClock.autoAdvance = true
        compose.waitForIdle()
        assertNull(search.target)

        open = null
        compose.waitForIdle()
        compose.onNodeWithText("5 results").assertExists()
        compose.onNodeWithContentDescription("Subtitle size, in Audio & subtitles").assertIsSelected()
        compose.onNodeWithContentDescription("Subtitle languages, in Audio & subtitles").assertIsNotSelected()
        assertEquals("sub", search.typed)

        compose.activity.onBackPressedDispatcher.onBackPressed()
        compose.waitForIdle()
        compose.onNodeWithContentDescription("Close search").assertDoesNotExist()
        compose.onNodeWithText("Playback").assertExists()
        assertEquals("", search.typed)
    }

    @Test fun `a web app's tab finds Server settings, which opens the web app on that tab`() {
        show()
        compose.onNodeWithContentDescription("Search settings").performClick()
        type("libraries")
        compose.onNodeWithText("1 result").assertExists()
        compose.onNode(hasText("Libraries is in the web app")).assertExists()
        compose.onNodeWithText("Server settings").performClick()
        val started = shadowOf(compose.activity).nextStartedActivity
        assertEquals(Intent.ACTION_VIEW, started.action)
        assertEquals("/settings/libraries", android.net.Uri.parse(started.dataString).path)
    }

    @Test fun `nothing matching says so, and points an admin at Server settings`() {
        show()
        compose.onNodeWithContentDescription("Search settings").performClick()
        type("parental")
        compose.onNodeWithText("No settings match “parental”").assertExists()
        compose.onNodeWithText("LOOKING FOR A SERVER SETTING?").assertExists()
        compose.onNodeWithText("Server settings").performClick()
        assertEquals("/settings", android.net.Uri.parse(shadowOf(compose.activity).nextStartedActivity.dataString).path)
    }

    @Test fun `a member finds no server settings and isn't pointed at them`() {
        show(admin = false)
        compose.onNodeWithContentDescription("Search settings").performClick()
        type("libraries")
        compose.onNodeWithText("No settings match “libraries”").assertExists()
        compose.onNodeWithText("LOOKING FOR A SERVER SETTING?").assertDoesNotExist()
        type("inbox")
        compose.onNodeWithText("No settings match “inbox”").assertExists()
    }

    @Test fun `clearing the field brings the whole list back`() {
        show()
        compose.onNodeWithContentDescription("Search settings").performClick()
        type("sub")
        compose.onNode(hasContentDescription("Clear search")).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Playback").assertExists()
        compose.onNodeWithText("results", substring = true).assertDoesNotExist()
    }
}

/**
 * Search settings on a tablet: the field at the top of the list pane, the
 * page beside it staying as it was until a match is chosen, then opening
 * beside the list with the match marked in it.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w1280dp-h800dp-land-mdpi")
class TabletSettingsSearchTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var latency = 0L

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    @Test fun `typing filters the list, and the page beside it changes only when a match is chosen`() {
        val search = SettingsSearchState("", false, null)
        var open by mutableStateOf<SettingsGroup?>(null)
        val opened = mutableListOf<Pair<SettingsGroup, Boolean>>()
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides FakeAppServices()) {
                WatchMyMediaPhoneTheme {
                    SettingsScreen(
                        onAddServer = {}, onSignedOut = {}, onLinkTv = {}, onNavigate = {},
                        open = open,
                        onOpenPage = { group, beside ->
                            opened += group to beside
                            open = group
                        },
                        search = search,
                    )
                }
            }
        }
        compose.waitForIdle()
        // At rest: the field above the name, and Playback's page.
        compose.onNodeWithText("Admin", substring = true).assertExists()
        compose.onNodeWithText("Default quality").assertExists()

        compose.onNode(hasSetTextAction()).performTextInput("link")
        compose.waitForIdle()
        compose.onNodeWithText("1 result").assertExists()
        compose.onNodeWithText("Admin", substring = true).assertDoesNotExist()
        // The page is still Playback's.
        compose.onNodeWithText("Default quality").assertExists()

        compose.onNodeWithContentDescription("Link a TV, in Account & devices").performClick()
        compose.waitForIdle()
        assertEquals(listOf(SettingsGroup.Account to true), opened)
        compose.onNodeWithText("Enter the code shown on your TV").assertIsDisplayed()
        compose.onNodeWithContentDescription("Link a TV, in Account & devices").assertIsSelected()
        assertEquals("link", search.typed)
    }
}
