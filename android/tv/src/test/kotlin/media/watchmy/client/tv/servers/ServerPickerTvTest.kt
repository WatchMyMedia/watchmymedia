package media.watchmy.client.tv.servers

import androidx.activity.ComponentActivity
import androidx.activity.ComponentDialog
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.isRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.lifecycle.Lifecycle
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.emitAll
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.Den
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.LivingRoom
import media.watchmy.client.fake.OfficeMini
import media.watchmy.client.fake.OldNas
import media.watchmy.client.fake.RemoteHome
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.ConnectWords
import media.watchmy.client.model.DiscoveredServer
import media.watchmy.client.model.Server
import media.watchmy.client.model.ServerRepository
import media.watchmy.client.model.ServerUnreachableException
import media.watchmy.client.tv.TvApp
import media.watchmy.client.ui.LanPermission
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.LocalFireTv
import media.watchmy.client.ui.LocalLanPermission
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
import org.robolectric.shadows.ShadowLooper
import org.robolectric.shadows.ShadowSystemClock

/** Connect to your server on a TV with the remote: where focus starts, where each key takes it, and what it never does by itself. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class ServerPickerTvTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var latency = 0L
    private val fake = FakeAppServices(signedIn = false, tv = true, several = false)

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
            if (address == "q") throw ServerUnreachableException("No answer")
            return fake.servers.probe(address)
        }
    }

    private val network = Network()

    private class Permission(override var missing: Boolean, override val blocksAddresses: Boolean = true) : LanPermission {
        /** As Android has it: true from the first no until the system stops asking. */
        override var rationaleDue = false
        var asked = 0
        override fun request(): Boolean {
            asked++
            return true
        }

        var settings = 0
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

    /** A TV with no server chosen; [used] are ones it used before. */
    private fun start(vararg used: Server, permission: Permission? = null, fireTv: Boolean = false) {
        runBlocking { listOf(RemoteHome, LivingRoom).filter { it !in used }.forEach { fake.servers.forget(it.id) } }
        val services = object : AppServices by fake {
            override val servers: ServerRepository = network
        }
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services, LocalLanPermission provides permission, LocalFireTv provides fireTv) { TvApp() }
        }
        compose.waitForIdle()
    }

    private fun shows(text: String) = compose.onAllNodesWithText(text).fetchSemanticsNodes().isNotEmpty()

    private fun found(server: Server) = DiscoveredServer(server.id, server.name, server.baseUrl, server.version, server.apiLevel)

    private fun appears(vararg servers: Server) {
        network.here.value = servers.map(::found)
        compose.waitForIdle()
    }

    private fun lookOut() {
        ShadowLooper.idleMainLooper(6, TimeUnit.SECONDS)
        compose.waitForIdle()
    }

    private fun focused(): String {
        val inDialog = compose.onAllNodes(isFocused() and hasAnyAncestor(isDialog())).fetchSemanticsNodes()
        val node = inDialog.firstOrNull() ?: compose.onNode(isFocused() and !hasAnyAncestor(isDialog())).fetchSemanticsNode()
        return node.config.getOrNull(SemanticsProperties.Text)?.firstOrNull()?.text ?: error("The focused element has no text")
    }

    private fun press(key: Key) {
        val inDialog = compose.onAllNodes(isFocused() and hasAnyAncestor(isDialog())).fetchSemanticsNodes().isNotEmpty()
        val target = if (inDialog) compose.onNode(isFocused() and hasAnyAncestor(isDialog())) else compose.onAllNodes(isRoot()).onFirst()
        target.performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    private fun back() {
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
    }

    /** OK on Enter its address, q on the keyboard, and its Connect key. */
    private fun connectToQ() {
        press(Key.DirectionCenter)
        press(Key.DirectionCenter)
        compose.onNodeWithText("Connect").performClick()
        compose.waitForIdle()
    }

    @Test fun `focus starts on the address, with the network under it, and stops at each end`() {
        start()
        compose.onNodeWithText("Connect to your server").assertExists()
        compose.onNodeWithText("Enter the address you were given by the person who runs it.").assertExists()
        compose.onNodeWithText("Such as tv.example.net").assertExists()
        compose.onNodeWithText("If the server is in this home").assertExists()
        assertEquals("Enter its address", focused())
        press(Key.DirectionUp)
        assertEquals("Enter its address", focused())
        press(Key.DirectionDown)
        assertEquals("Look on this network", focused())
        press(Key.DirectionDown)
        assertEquals("Look on this network", focused())
        press(Key.DirectionUp)
        assertEquals("Enter its address", focused())
        lookOut()
        for (said in listOf("Looking for servers…", "No servers on this Wi-Fi", "Used before", "On this network")) assertFalse(said, shows(said))
    }

    @Test fun `an address that doesn't answer says so under the rows, with focus on the address and what was typed kept`() {
        start()
        connectToQ()
        compose.onNodeWithText("That address only works at the server’s home").assertExists()
        assertEquals("Enter its address", focused())
        assertTrue("what was typed is on the row", shows("q"))
        // The keyboard opens on it: one more q.
        press(Key.DirectionCenter)
        press(Key.DirectionCenter)
        assertTrue(shows("qq"))
        val dialog = ShadowDialog.getLatestDialog() as? ComponentDialog
        assertNotNull(dialog)
        compose.runOnUiThread { dialog!!.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals("Enter its address", focused())
    }

    @Test fun `Connect with nothing typed asks for the address first`() {
        start()
        press(Key.DirectionCenter)
        compose.onNodeWithText("Connect").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Enter the address first.").assertExists()
        assertEquals("Enter its address", focused())
    }

    @Test fun `Back gives up on an address that is slow to answer`() {
        start()
        network.answer = CompletableDeferred()
        connectToQ()
        assertEquals("Connecting…", focused())
        back()
        assertEquals("Enter its address", focused())
        assertFalse(compose.activity.isFinishing)
    }

    @Test fun `a server on this network takes the second row's place by itself, and focus stays on the address`() {
        start()
        lookOut()
        appears(OfficeMini, OldNas)
        assertEquals("Enter its address", focused())
        assertFalse(shows("Look on this network"))
        press(Key.DirectionDown)
        assertEquals("Office Mac mini", focused())
        press(Key.DirectionDown)
        assertEquals("Old NAS", focused())
        press(Key.DirectionDown)
        assertEquals("Old NAS", focused())
        // With focus among them, one that goes, or comes, changes nothing under it.
        appears(OldNas, Den)
        assertEquals("Old NAS", focused())
        assertTrue(shows("Office Mac mini"))
        press(Key.DirectionUp)
        press(Key.DirectionUp)
        assertEquals("Enter its address", focused())
        assertFalse("back on the address, the rows are as they are now", shows("Office Mac mini"))
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        compose.onNodeWithText("Sign in to Old NAS", substring = true, ignoreCase = true).assertExists()
    }

    @Test fun `a server that turns up while focus is on Look on this network leaves it there`() {
        start()
        press(Key.DirectionDown)
        appears(OfficeMini)
        assertEquals("Look on this network", focused())
        press(Key.DirectionCenter)
        assertEquals("Office Mac mini", focused())
    }

    @Test fun `On this network lists servers with an address last, and Back returns to the row that led there`() {
        start()
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        compose.onNodeWithText("On this network").assertExists()
        compose.onNodeWithText("Pick your server, then sign in with your phone.").assertExists()
        assertEquals("Looking for servers…", focused())
        // The first one found has the place focus was waiting in; the next moves nothing.
        appears(OfficeMini)
        assertEquals("Office Mac mini", focused())
        appears(OfficeMini, OldNas)
        assertEquals("Office Mac mini", focused())
        press(Key.DirectionDown)
        assertEquals("Old NAS", focused())
        press(Key.DirectionDown)
        assertEquals("Enter an address instead", focused())
        press(Key.DirectionDown)
        assertEquals("Enter an address instead", focused())
        // A server arriving while focus is on it leaves it there, and so does one going.
        appears(OfficeMini)
        assertEquals("Enter an address instead", focused())
        back()
        compose.onNodeWithText("Connect to your server").assertExists()
        assertEquals("the server found has that row's place", "Office Mac mini", focused())
    }

    @Test fun `finding none is normal, with an address first, and Look again looks`() {
        start()
        lookOut()
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        assertEquals("Looking for servers…", focused())
        lookOut()
        compose.onNodeWithText("No servers on this Wi-Fi").assertExists()
        compose.onNodeWithText("That’s normal if the server is in someone else’s home. Enter the address they gave you.").assertExists()
        assertEquals("Enter an address", focused())
        back()
        assertEquals("Look on this network", focused())
        press(Key.DirectionCenter)
        lookOut()
        press(Key.DirectionDown)
        assertEquals("Look again", focused())
        val looks = network.looks
        press(Key.DirectionCenter)
        assertEquals(looks + 1, network.looks)
        assertEquals("Looking for servers…", focused())
        // Entering an address stays under the finger of someone already on it.
        press(Key.DirectionDown)
        assertEquals("Enter an address instead", focused())
        lookOut()
        assertEquals("Enter an address", focused())
        // It opens the keyboard on the first screen.
        press(Key.DirectionCenter)
        assertEquals("q", focused())
        compose.onNodeWithText("Connect to your server").assertExists()
    }

    @Test fun `a server that goes while focus is on it gives focus to the first row`() {
        start()
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        appears(OfficeMini, OldNas)
        lookOut()
        press(Key.DirectionDown)
        assertEquals("Old NAS", focused())
        appears(OfficeMini)
        assertEquals("Office Mac mini", focused())
    }

    @Test fun `without local network access the TV is asked only from On this network, after a reason`() {
        val permission = Permission(missing = true)
        appears(OfficeMini)
        start(permission = permission)
        lookOut()
        assertEquals(0, permission.asked)
        assertEquals(0, network.looks)
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        compose.onNodeWithText("Let WatchMyMedia look on your Wi-Fi").assertExists()
        assertEquals("Continue", focused())
        assertEquals(0, permission.asked)
        press(Key.DirectionCenter)
        assertEquals(1, permission.asked)
        permission.missing = false
        compose.activityRule.scenario.moveToState(Lifecycle.State.STARTED)
        compose.activityRule.scenario.moveToState(Lifecycle.State.RESUMED)
        compose.waitForIdle()
        assertEquals("Office Mac mini", focused())
    }

    /** The system's question answered, and the screen back in front: no, with [again] saying whether it can still ask. */
    private fun answered(permission: Permission, again: Boolean) {
        permission.rationaleDue = again
        // Longer than the system takes to say no by itself, without a question.
        ShadowSystemClock.advanceBy(2, TimeUnit.SECONDS)
        compose.activityRule.scenario.moveToState(Lifecycle.State.STARTED)
        compose.activityRule.scenario.moveToState(Lifecycle.State.RESUMED)
        compose.waitForIdle()
    }

    @Test fun `told no, the page says so with focus on the address, and Continue asks again`() {
        val permission = Permission(missing = true, blocksAddresses = false)
        start(permission = permission, fireTv = true)
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        assertFalse(shows(ConnectWords.TV_REFUSED))
        press(Key.DirectionCenter)
        answered(permission, again = true)
        assertTrue(shows("WatchMyMedia can’t look on your Wi-Fi"))
        assertTrue(shows("You chose not to allow it. Enter the address instead, or choose Continue to be asked again."))
        assertFalse(shows(ConnectWords.LET_IT_LOOK))
        assertEquals("Enter an address instead", focused())
        press(Key.DirectionUp)
        assertEquals("Continue", focused())
        press(Key.DirectionCenter)
        assertEquals(2, permission.asked)
        // No again, where the system can still ask: focus goes to the address again.
        answered(permission, again = true)
        assertEquals("Enter an address instead", focused())
        assertTrue(shows("WatchMyMedia can’t look on your Wi-Fi"))

        // Back, and in again to look: that is what has the focus, with the words still there.
        back()
        repeat(3) { if (focused() != "Look on this network") press(Key.DirectionDown) }
        press(Key.DirectionCenter)
        assertEquals("Continue", focused())
        assertTrue(shows("WatchMyMedia can’t look on your Wi-Fi"))
    }

    @Test fun `told no for good, a Fire TV says to allow it in its settings`() {
        val permission = Permission(missing = true, blocksAddresses = false)
        start(permission = permission, fireTv = true)
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        press(Key.DirectionCenter)
        answered(permission, again = true)
        press(Key.DirectionUp)
        press(Key.DirectionCenter)
        answered(permission, again = false)
        assertTrue(shows("Local network access is off"))
        assertTrue(shows("To look on your Wi-Fi, allow nearby devices for WatchMyMedia in your Fire TV’s settings. You don’t need it if you were given an address that works from anywhere."))
        assertEquals("Enter an address instead", focused())
        press(Key.DirectionUp)
        assertEquals("Open settings", focused())
        press(Key.DirectionCenter)
        assertEquals("the settings open, and nothing is asked", 2 to 1, permission.asked to permission.settings)
    }

    @Test fun `any other TV that stopped asking keeps its own words`() {
        val permission = Permission(missing = true)
        start(permission = permission)
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        press(Key.DirectionCenter)
        answered(permission, again = true)
        assertTrue(shows("WatchMyMedia can’t look on your Wi-Fi"))
        press(Key.DirectionUp)
        press(Key.DirectionCenter)
        answered(permission, again = false)
        assertTrue(shows(ConnectWords.ACCESS_OFF_BODY))
    }

    @Test fun `a Fire TV says who asks, and refused, a typed address is tried and the TV looks for nothing`() {
        val permission = Permission(missing = true, blocksAddresses = false)
        appears(OfficeMini)
        start(permission = permission, fireTv = true)
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        compose.onNodeWithText("Your Fire TV asks you to allow this.", substring = true).assertExists()
        assertFalse(shows("Android asks you to allow this. You don’t need it if you were given an address that works from anywhere."))
        press(Key.DirectionCenter)
        assertEquals(1, permission.asked)
        // Refused: back from the question, and back to the address.
        compose.activityRule.scenario.moveToState(Lifecycle.State.STARTED)
        compose.activityRule.scenario.moveToState(Lifecycle.State.RESUMED)
        compose.waitForIdle()
        assertEquals("nothing was looked for", 0, network.looks)
        back()
        repeat(3) { if (focused() != "Enter its address") press(Key.DirectionUp) }
        assertEquals("Enter its address", focused())
        connectToQ()
        compose.onNodeWithText("That address only works at the server’s home").assertExists()
        assertTrue("not told that access is off: the address was tried", compose.onAllNodesWithText("Local network access is off", substring = true).fetchSemanticsNodes().isEmpty())

        // One that answers connects.
        press(Key.DirectionCenter)
        press(Key.DirectionRight)
        press(Key.DirectionCenter)
        compose.onNodeWithText("Connect").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Sign in to Living room server", substring = true, ignoreCase = true).assertExists()
    }

    @Test fun `servers used before are under the rows, and one that doesn't answer says so there`() {
        start(LivingRoom, RemoteHome)
        // Signed out of the server in use: its sign-in shows first, and Choose another server leads here.
        compose.onNodeWithText("Choose another server").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Used before").assertExists()
        assertEquals("Enter its address", focused())
        fake.servers.unreachable = setOf(RemoteHome.id)
        press(Key.DirectionDown)
        press(Key.DirectionDown)
        assertEquals("Living room server", focused())
        press(Key.DirectionDown)
        assertEquals("home.watchmy.media", focused())
        assertTrue(shows("Sam · last used 3 days ago"))
        press(Key.DirectionCenter)
        compose.onNodeWithText("Couldn’t reach home.watchmy.media").assertExists()
        assertEquals("home.watchmy.media", focused())
    }
}
