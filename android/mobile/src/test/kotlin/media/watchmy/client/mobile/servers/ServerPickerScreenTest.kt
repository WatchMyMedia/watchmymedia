package media.watchmy.client.mobile.servers

import android.content.ClipData
import android.content.ClipboardManager
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextClearance
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.emitAll
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.Den
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.LivingRoom
import media.watchmy.client.fake.OfficeMini
import media.watchmy.client.fake.RemoteHome
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.mobile.MobileApp
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.ConnectWords
import media.watchmy.client.model.DiscoveredServer
import media.watchmy.client.model.Server
import media.watchmy.client.model.ServerRepository
import media.watchmy.client.model.ServerUnreachableException
import media.watchmy.client.ui.LanPermission
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.LocalLanPermission
import media.watchmy.client.ui.TestTags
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
import org.robolectric.shadows.ShadowLooper
import org.robolectric.shadows.ShadowSystemClock

/** Connect to your server on a signed-out phone and tablet: by address, on this network, and one used before. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class ServerPickerScreenTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var latency = 0L
    private val fake = FakeAppServices(signedIn = false, several = false)

    /** What is on this network, how often it was looked at, and an address that never answers. */
    private inner class Network : ServerRepository by fake.servers {
        val here = MutableStateFlow(emptyList<DiscoveredServer>())
        var looks = 0
        var answer: CompletableDeferred<Unit>? = null
        override val discovered: Flow<List<DiscoveredServer>> = flow {
            looks++
            emitAll(here)
        }

        override suspend fun probe(address: String): Server {
            answer?.await()
            if (address in SILENT) throw ServerUnreachableException("No answer")
            return fake.servers.probe(address)
        }
    }

    private val network = Network()

    /** Android 17's local network access, as a phone that hasn't allowed it has it. */
    private class Permission(override var missing: Boolean) : LanPermission {
        override var rationaleDue = false
        var asked = 0
        var settings = 0
        override fun request(): Boolean {
            asked++
            return true
        }

        override fun openSettings() {
            settings++
        }
    }

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    private fun start(fresh: Boolean = true, permission: Permission? = null) {
        runBlocking { if (fresh) listOf(RemoteHome, LivingRoom).forEach { fake.servers.forget(it.id) } }
        val services = object : AppServices by fake {
            override val servers: ServerRepository = network
        }
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services, LocalLanPermission provides permission) { MobileApp() }
        }
        compose.waitForIdle()
    }

    private val address get() = compose.onNodeWithTag(TestTags.SERVER_ADDRESS)
    private val connect get() = compose.onNodeWithTag(TestTags.SERVER_CONNECT)

    private fun type(text: String) {
        address.performTextClearance()
        address.performTextInput(text)
    }

    private fun shows(text: String) = compose.onAllNodesWithText(text).fetchSemanticsNodes().isNotEmpty()

    private fun found(server: Server) = DiscoveredServer(server.id, server.name, server.baseUrl, server.version, server.apiLevel)

    /** Ends the look under way, which finds what is here at once and says none is only after a while. */
    private fun lookOut() {
        ShadowLooper.idleMainLooper(6, TimeUnit.SECONDS)
        compose.waitForIdle()
    }

    /** The app back in front, as after the system's question. */
    private fun resume() {
        compose.activityRule.scenario.moveToState(androidx.lifecycle.Lifecycle.State.STARTED)
        compose.activityRule.scenario.moveToState(androidx.lifecycle.Lifecycle.State.RESUMED)
        compose.waitForIdle()
    }

    @Test fun `the first screen asks for the address, with the field ready to type in, and says nothing of looking`() {
        start()
        compose.onNodeWithText("Connect to your server").assertIsDisplayed()
        compose.onNodeWithText("Enter the address you were given by the person who runs it.").assertIsDisplayed()
        address.assertIsFocused()
        compose.onNodeWithContentDescription("Server address").assertExists()
        compose.onNodeWithText("tv.example.net").assertIsDisplayed()
        compose.onNodeWithText("Look on this network instead").assertIsDisplayed()
        lookOut()
        for (said in listOf("Looking for servers…", "No servers on this Wi-Fi", "Used before", "On this network", "Tailscale")) assertFalse(said, shows(said))
        compose.onNodeWithText("Look on this network instead").assertIsDisplayed()
    }

    @Test fun `an address leads to a sign-in that names the server, and Change comes back`() {
        start()
        type("office-mini.local")
        address.performImeAction()
        compose.waitForIdle()
        compose.onNodeWithText("Sign in to Office Mac mini").assertIsDisplayed()
        compose.onNodeWithText("Use the username and password you were given.").assertIsDisplayed()
        compose.onNodeWithTag(TestTags.SIGN_IN_NAME).assertIsFocused()
        compose.onNodeWithText("Connected to").assertExists()
        compose.onNodeWithText("office-mini.local:27587").assertExists()
        compose.onNodeWithText("Change").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Connect to your server").assertIsDisplayed()
        // The server it was on is one used before now, and Back goes to its sign-in.
        compose.onNodeWithText("Used before").assertIsDisplayed()
        compose.onNodeWithContentDescription("Back").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Sign in to Office Mac mini").assertIsDisplayed()
    }

    @Test fun `Connect with nothing typed asks for the address`() {
        start()
        connect.performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Enter the address first.").assertIsDisplayed()
        address.assertIsFocused()
    }

    @Test fun `an address that doesn't answer says whom to ask, and typing on is one key away`() {
        start()
        type("tv.example.net")
        connect.performClick()
        compose.waitForIdle()
        compose.onNodeWithText("No answer from that address").assertIsDisplayed()
        compose.onNodeWithText("Check the spelling with the person who runs the server. It may also be switched off.").assertIsDisplayed()
        address.assertTextContains("tv.example.net").assertIsFocused()
        connect.assertTextContains("Connect")

        // Another letter: the message goes, and the field keeps the focus.
        address.performTextInput("w")
        compose.waitForIdle()
        assertFalse(shows("No answer from that address"))
        address.assertIsFocused()

        type("192.168.9.9")
        connect.performClick()
        compose.waitForIdle()
        compose.onNodeWithText("That address only works at the server’s home").assertIsDisplayed()
        connect.assertTextContains("Try again")
        address.assertTextContains("192.168.9.9").assertIsFocused()
    }

    @Test fun `Cancel stops connecting and keeps what was typed`() {
        start()
        network.answer = CompletableDeferred()
        type("office-mini.local")
        connect.performClick()
        compose.waitForIdle()
        connect.assertTextContains("Connecting…").assertIsNotEnabled()
        address.assertIsFocused()
        assertFalse("Cancel has its place", shows("Look on this network instead"))
        compose.onNodeWithText("Cancel").performClick()
        compose.waitForIdle()
        connect.assertTextContains("Connect")
        address.assertTextContains("office-mini.local").assertIsFocused()
        compose.onNodeWithText("Look on this network instead").assertIsDisplayed()
    }

    @Test fun `Paste fills the empty field, and a clear button empties it`() {
        val clipboard = compose.activity.getSystemService(ClipboardManager::class.java)
        clipboard.setPrimaryClip(ClipData.newPlainText("", " https://tv.example.net/login\n"))
        start()
        compose.onNodeWithText("Paste").performClick()
        compose.waitForIdle()
        address.assertTextContains("https://tv.example.net/login").assertIsFocused()
        assertFalse(shows("Paste"))
        compose.onNodeWithContentDescription("Clear address").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Paste").assertIsDisplayed()
        address.assertIsFocused()
    }

    @Test fun `http before a name still says it isn't encrypted`() {
        start()
        type("http://tv.example.net")
        compose.waitForIdle()
        compose.onNodeWithText("Plain http sends your password unencrypted. Use https for a hostname.").assertIsDisplayed()
    }

    @Test fun `a server on this network shows by itself in the link's place, and moves no focus`() {
        start()
        network.here.value = listOf(found(OfficeMini))
        compose.waitForIdle()
        compose.onNodeWithText("On this network").assertIsDisplayed()
        compose.onNodeWithText("Office Mac mini").assertIsDisplayed()
        compose.onNodeWithText("Not signed in").assertIsDisplayed()
        assertFalse(shows("Look on this network instead"))
        address.assertIsFocused()
        compose.onNodeWithText("Office Mac mini").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Sign in to Office Mac mini").assertIsDisplayed()
    }

    @Test fun `Look on this network says finding none is normal, and leads back to the address`() {
        start()
        lookOut()
        compose.onNodeWithText("Look on this network instead").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Looking for servers…").assertIsDisplayed()
        lookOut()
        compose.onNodeWithText("No servers on this Wi-Fi").assertIsDisplayed()
        compose.onNodeWithText("That’s normal if the server is in someone else’s home. Enter the address they gave you.").assertIsDisplayed()
        val looks = network.looks
        compose.onNodeWithText("Look again").performClick()
        compose.waitForIdle()
        assertEquals(looks + 1, network.looks)
        compose.onNodeWithText("Looking for servers…").assertIsDisplayed()
        lookOut()
        compose.onNodeWithText("Enter an address").performClick()
        compose.waitForIdle()
        assertFalse(shows("No servers on this Wi-Fi"))
        address.assertIsFocused()
    }

    @Test fun `the sheet lists what it finds, and a server there that doesn't answer is named`() {
        start()
        compose.onNodeWithText("Look on this network instead").performClick()
        network.here.value = listOf(found(OfficeMini), found(Den))
        fake.servers.unreachable = setOf(Den.id)
        compose.waitForIdle()
        compose.onNodeWithText("Only servers on the Wi-Fi you’re using now appear here. For one somewhere else, close this and enter its address.").assertIsDisplayed()
        compose.onAllNodesWithText("Den server")[1].performClick()
        compose.waitForIdle()
        assertTrue(shows("Couldn’t reach Den server"))
        compose.onAllNodesWithText("Office Mac mini")[1].performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Sign in to Office Mac mini").assertIsDisplayed()
    }

    @Test fun `without local network access nothing is asked or looked for until the person looks, and then with a reason`() {
        val permission = Permission(missing = true)
        network.here.value = listOf(found(OfficeMini))
        start(permission = permission)
        lookOut()
        assertEquals("no question as the app opens", 0, permission.asked)
        assertEquals(0, network.looks)
        assertFalse(shows("Office Mac mini"))

        compose.onNodeWithText("Look on this network instead").performClick()
        compose.waitForIdle()
        assertEquals("a reason first", 0, permission.asked)
        compose.onNodeWithText("Let WatchMyMedia look on your Wi-Fi").assertIsDisplayed()
        compose.onNodeWithText("Android asks you to allow this. You don’t need it if you were given an address that works from anywhere.").assertIsDisplayed()
        compose.onNodeWithText("Enter an address").assertIsDisplayed()
        compose.onNodeWithText("Continue").performClick()
        assertEquals(1, permission.asked)

        permission.missing = false
        resume()
        assertEquals(1, network.looks)
        assertTrue(shows("Only servers on the Wi-Fi you’re using now appear here. For one somewhere else, close this and enter its address."))
    }

    /** The system's question answered no, or put away with [answered] false, and the app back in front; [again] is whether the system can still ask. */
    private fun toldNo(permission: Permission, again: Boolean, answered: Boolean = true) {
        if (answered) permission.rationaleDue = again
        // Longer than the system takes to say no by itself, without a question.
        ShadowSystemClock.advanceBy(2, TimeUnit.SECONDS)
        resume()
    }

    @Test fun `told no, the sheet says so, and Continue asks again`() {
        val permission = Permission(missing = true)
        network.here.value = listOf(found(OfficeMini))
        start(permission = permission)
        compose.onNodeWithText("Look on this network instead").performClick()
        compose.waitForIdle()
        assertFalse(shows(ConnectWords.REFUSED))
        compose.onNodeWithText("Continue").performClick()
        toldNo(permission, again = true)
        compose.onNodeWithText("WatchMyMedia can’t look on your Wi-Fi").assertIsDisplayed()
        compose.onNodeWithText("You chose not to allow it. Enter the address instead, or tap Continue to be asked again.").assertIsDisplayed()
        assertFalse("not the words of someone who hasn't been asked", shows(ConnectWords.LET_IT_LOOK))
        compose.onNodeWithText("Enter an address").assertIsDisplayed()
        assertEquals("nothing was looked for", 0, network.looks)

        // Closed and opened again, it still says why there is nothing to pick.
        compose.onNodeWithText("Close").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Look on this network instead").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("WatchMyMedia can’t look on your Wi-Fi").assertIsDisplayed()

        // Asked again, and allowed this time: it looks.
        compose.onNodeWithText("Continue").performClick()
        assertEquals(2, permission.asked)
        permission.missing = false
        resume()
        assertFalse(shows(ConnectWords.REFUSED))
        assertTrue(shows("Only servers on the Wi-Fi you’re using now appear here. For one somewhere else, close this and enter its address."))
    }

    @Test fun `the system's question put away without an answer leaves the sheet's first words`() {
        val permission = Permission(missing = true)
        start(permission = permission)
        compose.onNodeWithText("Look on this network instead").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Continue").performClick()
        toldNo(permission, again = false, answered = false)
        compose.onNodeWithText("Let WatchMyMedia look on your Wi-Fi").assertIsDisplayed()
        assertFalse("nobody said no", shows(ConnectWords.REFUSED))
    }

    @Test fun `refused for good, the sheet leads to the settings`() {
        val permission = Permission(missing = true).apply { rationaleDue = true }
        start(permission = permission)
        compose.onNodeWithText("Look on this network instead").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Continue").performClick()
        permission.rationaleDue = false
        resume()
        compose.onNodeWithText("Local network access is off").assertIsDisplayed()
        compose.onNodeWithText("Open settings").performClick()
        assertEquals(1, permission.settings)
    }

    @Test fun `an address on this network that access keeps off offers to allow it, then connects`() {
        val permission = Permission(missing = true)
        start(permission = permission)
        type("192.168.9.9")
        connect.performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Couldn't reach 192.168.9.9. Local network access is off for WatchMyMedia, so this phone can't reach addresses on your network.").assertIsDisplayed()
        compose.onNodeWithText("Allow").performClick()
        assertEquals(1, permission.asked)
        // Allowed, and it answers now.
        SILENT -= "192.168.9.9"
        try {
            permission.missing = false
            resume()
            compose.onNodeWithText("Sign in to Living room server").assertIsDisplayed()
        } finally {
            SILENT += "192.168.9.9"
        }
    }

    @Test fun `servers used before are under the field, one tap from sign-in, and a long press forgets one`() {
        start(fresh = false)
        compose.onNodeWithText("Change").performScrollTo().performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Used before").assertIsDisplayed()
        address.assertIsFocused()
        compose.onNodeWithText("Sam · last used 3 days ago").assertIsDisplayed()
        compose.onNodeWithText("home.watchmy.media").performTouchInput { longClick() }
        compose.waitForIdle()
        compose.onNodeWithText("Forget this server").performClick()
        compose.waitForIdle()
        assertFalse(runBlocking { fake.servers.saved.first() }.any { it.server.id == RemoteHome.id })
        assertFalse(shows("home.watchmy.media"))
        compose.onNodeWithText("Living room server").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Sign in to Living room server").assertIsDisplayed()
    }

    @Test
    @Config(qualifiers = "w1280dp-h800dp-land-mdpi")
    fun `on a tablet it is one centred column, and sign-in has the screen to itself`() {
        start()
        val field = address.getUnclippedBoundsInRoot()
        assertEquals("a column of its own width", 460.dp, field.right - field.left)
        assertEquals("centred", 640f, (field.left + field.right).value / 2, 1f)
        type("office-mini.local")
        connect.performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Sign in to Office Mac mini").assertIsDisplayed()
        assertFalse("no list beside it", shows("Connect to your server"))
        val name = compose.onNodeWithTag(TestTags.SIGN_IN_NAME).getUnclippedBoundsInRoot()
        assertEquals(field.left, name.left)
        assertEquals(field.right, name.right)
    }

    private companion object {
        val SILENT = mutableSetOf("tv.example.net", "192.168.9.9")
    }
}
