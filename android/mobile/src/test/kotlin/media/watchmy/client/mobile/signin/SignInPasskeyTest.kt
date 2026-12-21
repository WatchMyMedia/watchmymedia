package media.watchmy.client.mobile.signin

import android.content.Intent
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.MediaServer
import media.watchmy.client.fake.RemoteHome
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.PasskeyWords
import media.watchmy.client.model.Server
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.TestTags
import media.watchmy.client.ui.WatchMyMediaPhoneTheme
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** Signing in with a passkey on a phone, through the server's own page, on the fakes. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class SignInPasskeyTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var latency = 0L
    private val fake = FakeAppServices(signedIn = false)

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    private fun show(server: Server? = null) {
        server?.let { runBlocking { fake.servers.select(it) } }
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides fake) {
                WatchMyMediaPhoneTheme { SignInScreen(onSwitchServer = {}) }
            }
        }
        compose.waitForIdle()
    }

    @Test fun `a server with passkeys here offers Sign in with a passkey under Sign in`() {
        show(MediaServer)
        val signIn = compose.onNodeWithTag(TestTags.SIGN_IN).getUnclippedBoundsInRoot()
        val passkey = compose.onNodeWithTag(TestTags.SIGN_IN_PASSKEY).assertExists().getUnclippedBoundsInRoot()
        assertTrue("under Sign in", passkey.top >= signIn.bottom)
        compose.onNodeWithText(PasskeyWords.signInCaption("phone")).assertExists()
    }

    @Test fun `without passkeys here there is no second button`() {
        show()
        compose.onNodeWithTag(TestTags.SIGN_IN).assertExists()
        compose.onNodeWithTag(TestTags.SIGN_IN_PASSKEY).assertDoesNotExist()
    }

    @Test fun `the button opens the server's page with the code, and the card offers a password instead`() {
        show(MediaServer)
        compose.onNodeWithTag(TestTags.SIGN_IN_PASSKEY).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(PasskeyWords.PAGE_TITLE).assertExists()
        compose.onNodeWithContentDescription("Code K Q 7 F 2 W").assertExists()
        compose.onNodeWithText(PasskeyWords.waiting(10)).assertExists()
        // No browser with Custom Tabs here, so the page opens as a link does, once, with the code in it, and saying
        // the app opened it for itself: the page signs the browser out again once it approves.
        val opened = shadowOf(compose.activity).nextStartedActivity
        assertEquals(Intent.ACTION_VIEW, opened.action)
        assertEquals("https://media.example.com/link?code=KQ7F2W&from=app", opened.dataString)
        assertNull("opened once", shadowOf(compose.activity).nextStartedActivity)

        compose.onNodeWithText(PasskeyWords.OPEN_PAGE).performClick()
        assertEquals("and again from its button", "https://media.example.com/link?code=KQ7F2W&from=app", shadowOf(compose.activity).nextStartedActivity.dataString)

        compose.onNodeWithText(PasskeyWords.USE_PASSWORD).performScrollTo().performClick()
        compose.waitForIdle()
        compose.onNodeWithText(PasskeyWords.PAGE_TITLE).assertDoesNotExist()
        compose.onNodeWithTag(TestTags.SIGN_IN_PASSWORD).assertExists()
        compose.onNodeWithTag(TestTags.SIGN_IN_PASSKEY).assertExists()
    }

    @Test fun `a server that checks for a browser signs people in on its own page, with a code to check there`() {
        show(RemoteHome)
        compose.onNodeWithText("Sign in to home.watchmy.media").assertExists()
        compose.onNodeWithText("This server has you sign in on its own page. Use the username and password you were given.").assertExists()
        compose.onNodeWithText("The page should show this code. If it does, approve it and you’re in.").assertExists()
        compose.onNodeWithContentDescription("Code K Q 7 F 2 W").assertExists()
        compose.onNodeWithText(PasskeyWords.PROTECTED_NOTE).assertExists()
        compose.onNodeWithTag(TestTags.SIGN_IN_NAME).assertDoesNotExist()
        compose.onNodeWithTag(TestTags.SIGN_IN_PASSKEY).assertDoesNotExist()
        compose.onNodeWithText(PasskeyWords.USE_PASSWORD).assertDoesNotExist()
        assertNull("nothing opens by itself", shadowOf(compose.activity).nextStartedActivity)
        // The phone's own page says it's the app's.
        compose.onNodeWithText("Continue").performScrollTo().performClick()
        assertEquals("https://home.watchmy.media/link?code=KQ7F2W&from=app", shadowOf(compose.activity).nextStartedActivity.dataString)
    }

    @Test fun `a passkey added since this phone signed out shows when the screen comes up`() {
        // Saved before anyone had a passkey for it; the server says it has one now.
        show(MediaServer.copy(passkeys = false))
        compose.waitForIdle()
        compose.onNodeWithTag(TestTags.SIGN_IN_PASSKEY).assertExists()
    }
}
