package media.watchmy.client.mobile.servers

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.Cabin
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.LivingRoom
import media.watchmy.client.fake.MediaServer
import media.watchmy.client.fake.OfficeMini
import media.watchmy.client.fake.RemoteHome
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.mobile.MobileApp
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.ConnectWords
import media.watchmy.client.model.Server
import media.watchmy.client.model.ServerRepository
import media.watchmy.client.model.ServerSwitch
import media.watchmy.client.model.ServerUnreachableException
import media.watchmy.client.model.linkAccount
import media.watchmy.client.ui.LocalAppServices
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

/**
 * The phone opened with a link to a server: it asks first, sends nothing
 * before the yes, and then connects as if the address had been typed.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class ServerLinkFlowTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var latency = 0L

    /** Everything asked of a server's address, and every change of the server in use, with one address that doesn't answer until [up]. */
    private class Watched(private val fake: FakeAppServices) : ServerRepository by fake.servers {
        val asked = mutableListOf<String>()
        var up = false

        override suspend fun probe(address: String): Server {
            asked += address
            if (address == "tv.harbourhouse.example" && !up) throw ServerUnreachableException("No answer")
            return fake.servers.probe(address)
        }

        override suspend fun select(server: Server) {
            asked += "select ${server.id}"
            fake.servers.select(server)
        }

        override suspend fun switchTo(serverId: String, ask: Boolean): ServerSwitch {
            asked += "switch $serverId"
            return fake.servers.switchTo(serverId, ask)
        }
    }

    private lateinit var fake: FakeAppServices
    private lateinit var servers: Watched
    private lateinit var services: AppServices
    private val current get() = servers.current.value?.server?.id

    private var link by mutableStateOf<String?>(null)
    private var links by mutableIntStateOf(0)

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    /** [opened] is the link the app is launched by; without one it was running already. */
    private fun start(with: FakeAppServices, opened: String? = null) {
        fake = with
        servers = Watched(with)
        link = opened
        services = object : AppServices by with {
            override val servers = this@ServerLinkFlowTest.servers
        }
        show()
    }

    private fun show() {
        compose.setContent { CompositionLocalProvider(LocalAppServices provides services) { MobileApp(link, deepLinkKey = links) } }
        compose.waitForIdle()
    }

    private fun open(opened: String) {
        compose.runOnIdle {
            link = opened
            links++
        }
        compose.waitForIdle()
    }

    private fun shown(text: String) = compose.onAllNodesWithText(text).fetchSemanticsNodes().isNotEmpty()

    /** The last one with [text]: the question's Connect is over the first screen's own. */
    private fun tap(text: String) {
        compose.onAllNodesWithText(text).onLast().performScrollTo().performClick()
        compose.waitForIdle()
    }

    private fun signIn() {
        compose.onNodeWithTag(TestTags.SIGN_IN_PASSWORD).performTextInput("password")
        compose.onNodeWithTag(TestTags.SIGN_IN).performScrollTo().performClick()
        compose.waitForIdle()
    }

    /** No server chosen yet: the first screen. */
    private fun fresh() = FakeAppServices(signedIn = false, several = false).also { fake -> runBlocking { fake.servers.forget(LivingRoom.id) } }

    @Test fun `on the first screen it asks whether to connect, and Not now changes nothing`() {
        start(fresh(), opened = OFFICE)
        compose.onNodeWithText("Connect to office-mini.local:27587?").assertIsDisplayed()
        compose.onNodeWithText("You opened a link to this server. Connect if you know who sent it.").assertIsDisplayed()
        assertFalse("not the server's name, which it hasn't asked for", shown("Office Mac mini?"))
        assertTrue(servers.asked.isEmpty())

        tap("Not now")
        assertFalse(shown("Connect to office-mini.local:27587?"))
        assertTrue("nothing was sent", servers.asked.isEmpty())
        compose.onNodeWithText("Connect to your server").assertIsDisplayed()
        assertEquals("", compose.onNodeWithTag(TestTags.SERVER_ADDRESS).fetchSemanticsNode().config[SemanticsProperties.EditableText].text)
    }

    @Test fun `it is announced by its title, which is a heading`() {
        start(fresh(), opened = OFFICE)
        val title = "Connect to office-mini.local:27587?"
        val panes = compose.onAllNodes(SemanticsMatcher.keyIsDefined(SemanticsProperties.PaneTitle)).fetchSemanticsNodes()
        assertEquals("and by nothing else", listOf(title), panes.map { it.config[SemanticsProperties.PaneTitle] })
        compose.onNode(isHeading() and SemanticsMatcher("is the title") { title in it.config.getOrElse(SemanticsProperties.Text) { emptyList() }.map { t -> t.text } }).assertIsDisplayed()
    }

    @Test fun `Connect goes to that server's sign-in, with the name filled in and the cursor in the password`() {
        start(fresh(), opened = OFFICE)
        tap("Connect")
        assertEquals(listOf("office-mini.local:27587", "select ${OfficeMini.id}"), servers.asked.take(2))
        compose.onNodeWithText("Sign in to Office Mac mini").assertIsDisplayed()
        compose.onNodeWithTag(TestTags.SIGN_IN_NAME).assertTextContains("Riley")
        compose.onNodeWithTag(TestTags.SIGN_IN_PASSWORD).assertIsFocused()

        signIn()
        assertEquals("Riley", fake.servers.user.value?.name)
        // Used up: signing out leaves an empty form.
        runBlocking { fake.auth.signOut() }
        compose.waitForIdle()
        assertFalse(shown("Riley"))
        assertFalse(shown("Connect to office-mini.local:27587?"))
    }

    @Test fun `a link without a name leaves the cursor in the name`() {
        start(fresh(), opened = "watchmymedia://connect?address=media.example.com")
        tap("Connect")
        assertEquals(MediaServer.id, current)
        compose.onNodeWithTag(TestTags.SIGN_IN_NAME).assertIsFocused()
    }

    @Test fun `an address that doesn't answer is in the field with the first screen's words, and Connect there still has the name`() {
        start(fresh(), opened = "watchmymedia://connect?address=https%3A%2F%2Ftv.harbourhouse.example&name=Riley")
        tap("Connect")
        compose.onNodeWithTag(TestTags.SERVER_ADDRESS).assertTextContains("tv.harbourhouse.example")
        assertTrue(shown(ConnectWords.NO_ANSWER))
        assertEquals(null, current)

        servers.up = true
        tap("Connect")
        compose.onNodeWithTag(TestTags.SIGN_IN_NAME).assertTextContains("Riley")
        compose.onNodeWithTag(TestTags.SIGN_IN_PASSWORD).assertIsFocused()
    }

    @Test fun `over another server's sign-in it connects to the link's, and Change there works after`() {
        start(FakeAppServices(signedIn = false, several = false))
        compose.onNodeWithText("Sign in to Living room server").assertIsDisplayed()
        compose.onNodeWithTag(TestTags.SIGN_IN_NAME).performTextInput("Sam")
        open(OFFICE)
        compose.onNodeWithText("Connect to office-mini.local:27587?").assertIsDisplayed()
        tap("Connect")
        compose.onNodeWithText("Sign in to Office Mac mini").assertIsDisplayed()
        compose.onNodeWithTag(TestTags.SIGN_IN_NAME).assertTextContains("Riley")
        tap("Change")
        compose.onNodeWithText("Connect to your server").assertIsDisplayed()
    }

    @Test fun `an address that doesn't answer over a sign-in leads back to it with Back`() {
        start(FakeAppServices(signedIn = false, several = false))
        open("watchmymedia://connect?address=tv.harbourhouse.example")
        tap("Connect")
        assertTrue(shown(ConnectWords.NO_ANSWER))
        compose.onNodeWithContentDescription("Back").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Sign in to Living room server").assertIsDisplayed()
    }

    @Test fun `the same link opened again at its own sign-in fills the name in again`() {
        start(fresh(), opened = OFFICE)
        tap("Connect")
        compose.onNodeWithTag(TestTags.SIGN_IN_NAME).performTextInput("x")
        open(OFFICE)
        tap("Connect")
        compose.onNodeWithText("Sign in to Office Mac mini").assertIsDisplayed()
        assertEquals("Riley", compose.onNodeWithTag(TestTags.SIGN_IN_NAME).fetchSemanticsNode().config[SemanticsProperties.EditableText].text)
        compose.onNodeWithTag(TestTags.SIGN_IN_PASSWORD).assertIsFocused()
    }

    @Test fun `a server where people sign in on its own page doesn't use the name`() {
        start(fresh(), opened = "watchmymedia://connect?address=home.watchmy.media&name=Riley")
        tap("Connect")
        assertEquals(RemoteHome.id, current)
        assertFalse(shown("Riley"))
        assertTrue(compose.onAllNodesWithTag(TestTags.SIGN_IN_NAME).fetchSemanticsNodes().isEmpty())
    }

    @Test fun `plain http beyond this network says so before anything is sent`() {
        start(fresh(), opened = "watchmymedia://connect?address=http%3A%2F%2Ftv.example.net")
        compose.onNodeWithText("Connect to http://tv.example.net?").assertIsDisplayed()
        compose.onNodeWithText("Not encrypted. Your password and what you watch can be read on the way to this server.").assertIsDisplayed()
        assertTrue(servers.asked.isEmpty())
    }

    @Test fun `a refused address asks nothing, and the app opens as it would have`() {
        start(fresh(), opened = "watchmymedia://connect?address=watchmymedia%3A%2F%2Flink%3Fcode%3DKQ7F2W&name=Riley")
        assertFalse(shown("Not now"))
        compose.onNodeWithText("Connect to your server").assertIsDisplayed()
        assertTrue(servers.asked.isEmpty())
    }

    @Test fun `a later link replaces the question, which outlives its screen being built again`() {
        start(fresh(), opened = OFFICE)
        open("watchmymedia://connect?address=media.example.com&name=Avery")
        assertFalse(shown("Connect to office-mini.local:27587?"))
        compose.onNodeWithText("Connect to media.example.com?").assertIsDisplayed()
        // As the activity is when it is rebuilt: a new one, which isn't handed the link again.
        link = null
        compose.activityRule.scenario.recreate()
        show()
        assertTrue(shown("Connect to media.example.com?"))
        assertTrue(servers.asked.isEmpty())
        tap("Connect")
        assertEquals(MediaServer.id, current)
        compose.onNodeWithTag(TestTags.SIGN_IN_NAME).assertTextContains("Avery")
    }

    @Test fun `signed in, it asks whether to add the server, over what is up, and Not now leaves it there`() {
        start(FakeAppServices())
        compose.onAllNodesWithTag(TestTags.ACCOUNT).onLast().performClick()
        compose.waitForIdle()
        open(OFFICE)
        compose.onNodeWithText("Add office-mini.local:27587?").assertIsDisplayed()
        compose.onNodeWithText("You opened a link to this server. You stay signed in to Living room server, and can switch between them in Servers.").assertIsDisplayed()
        tap("Not now")
        assertTrue("nothing was sent, or changed", servers.asked.isEmpty())
        assertEquals(LivingRoom.id, current)
        compose.onNodeWithTag(TestTags.SERVERS).assertIsDisplayed()
    }

    @Test fun `Add server goes through Add a server's steps with the name filled in`() {
        start(FakeAppServices())
        open(OFFICE)
        tap("Add server")
        compose.onNodeWithContentDescription("Step 2 of 3 · Sign in · next: Added").assertIsDisplayed()
        compose.onNodeWithTag(TestTags.SIGN_IN_NAME).assertTextContains("Riley")
        compose.onNodeWithTag(TestTags.SIGN_IN_PASSWORD).assertIsFocused()
        signIn()
        compose.onNodeWithText("Office Mac mini is added").assertIsDisplayed()
        compose.onNodeWithText("You’re on it now, signed in as Riley.").assertIsDisplayed()
    }

    @Test fun `closing the sign-in of a link's server goes back to the one before`() {
        start(FakeAppServices())
        open(OFFICE)
        tap("Add server")
        compose.onNodeWithContentDescription("Close").performClick()
        compose.waitForIdle()
        assertEquals(LivingRoom.id, current)
        assertFalse(runBlocking { fake.servers.saved.first() }.any { it.server.id == OfficeMini.id })
    }

    @Test fun `at the sign-in of a server being added it names the server they stay signed in to, and adds the link's to it`() {
        start(FakeAppServices())
        open(OFFICE)
        tap("Add server")
        open("watchmymedia://connect?address=media.example.com&name=Avery")
        compose.onNodeWithText("You opened a link to this server. You stay signed in to Living room server, and can switch between them in Servers.").assertIsDisplayed()
        assertEquals("the question changes nothing under it", OfficeMini.id, current)
        tap("Add server")
        assertEquals(MediaServer.id, current)
        compose.onNodeWithContentDescription("Step 2 of 3 · Sign in · next: Added").assertIsDisplayed()
        compose.onNodeWithTag(TestTags.SIGN_IN_NAME).assertTextContains("Avery")
        compose.onNodeWithContentDescription("Close").performClick()
        compose.waitForIdle()
        assertEquals(LivingRoom.id, current)
        assertFalse(runBlocking { fake.servers.saved.first() }.any { it.server.id == OfficeMini.id || it.server.id == MediaServer.id })
    }

    @Test fun `a server that is already added says so on Add a server`() {
        start(FakeAppServices())
        open("watchmymedia://connect?address=http%3A%2F%2F192.168.4.31%3A27587&name=Riley")
        tap("Add server")
        assertTrue(shown("Cabin server is already added. Choose it in Servers to switch to it."))
        compose.onNodeWithTag(TestTags.SERVER_ADDRESS).assertTextContains("192.168.4.31:27587")
        assertEquals(LivingRoom.id, current)
    }

    @Test fun `what else is written in a link never switches server`() {
        start(FakeAppServices())
        val cabin = runBlocking { fake.servers.saved.first() }.first { it.server.id == Cabin.id }.linkAccount()
        open("$OFFICE&source=widget&account=$cabin")
        compose.onNodeWithText("Add office-mini.local:27587?").assertIsDisplayed()
        assertEquals(LivingRoom.id, current)
        assertTrue(servers.asked.isEmpty())
    }

    private companion object {
        const val OFFICE = "watchmymedia://connect?address=http%3A%2F%2Foffice-mini.local%3A27587&name=Riley"
    }
}
