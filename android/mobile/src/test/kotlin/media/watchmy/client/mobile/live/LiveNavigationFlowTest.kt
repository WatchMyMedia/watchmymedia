package media.watchmy.client.mobile.live

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import androidx.lifecycle.Lifecycle
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.Cabin
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.FakeLiveChannels
import media.watchmy.client.fake.FakeLivePlaybackController
import media.watchmy.client.fake.LivingRoom
import media.watchmy.client.fake.OfficeMini
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.mobile.MobileApp
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.LivePlaybackController
import media.watchmy.client.model.LivePlaybackControllerFactory
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.TestTags
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class LiveNavigationFlowTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val fake = FakeAppServices()
    private var released = 0
    private var stopped = 0
    private var created = 0
    private val controllers = mutableListOf<FakeLivePlaybackController>()
    private val services = object : AppServices by fake {
        override val livePlayback = LivePlaybackControllerFactory {
            created++
            val controller = FakeLivePlaybackController(latencyMs = 0).also(controllers::add)
            object : LivePlaybackController by controller {
                override fun stop() { stopped++; controller.stop() }
                override fun release() { released++; controller.release() }
            }
        }
    }

    // These cover navigation on the channel-only screens; LiveGuideScreenTest covers listings.
    @Before fun noLatency() {
        fakeLatencyMs = 0
        fake.live.listings = false
    }
    private fun open() {
        compose.setContent { CompositionLocalProvider(LocalAppServices provides services) { MobileApp() } }
        compose.waitForIdle()
    }
    private fun back() {
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
    }
    private fun tab(text: String) = compose.onAllNodes(hasText(text) and hasClickAction()).onFirst()
    private fun play() {
        tab("Live TV").performClick()
        compose.onAllNodes(hasText(FakeLiveChannels.first().name) and hasClickAction()).onFirst().performClick()
        compose.waitForIdle()
        assertEquals(1, created)
    }

    @Test
    @Config(qualifiers = "w800dp-h1280dp-port-xhdpi")
    fun `on a tablet the channel plays on between the guide and the full picture, and stops when the app goes`() {
        open()
        play()
        val playing = controllers.single()
        // The player's back stack entry stops as Back closes it; the channel must not.
        back()
        compose.runOnIdle {
            assertEquals("after Back from the full picture", 0, stopped)
            assertEquals(PlayerStatus.Playing, playing.state.value.status)
        }
        // Full screen again: now the guide's entry stops under the player.
        compose.onAllNodes(hasText(FakeLiveChannels.first().name) and hasClickAction()).onFirst().performClick()
        compose.waitForIdle()
        compose.runOnIdle {
            assertEquals("after full screen from the guide", 0, stopped)
            assertEquals(1, created)
            assertEquals(PlayerStatus.Playing, playing.state.value.status)
        }
        compose.activityRule.scenario.moveToState(Lifecycle.State.CREATED)
        compose.runOnIdle { assertEquals("after the app went to the background", 1, stopped) }
    }

    @Test
    fun `older server keeps settings tab and has no live destination or Home row`() {
        runBlocking { fake.servers.select(LivingRoom.copy(apiLevel = 10)) }
        open()
        compose.onAllNodes(hasText("Live TV")).assertCountEquals(0)
        assertTrue(compose.onAllNodes(hasText("Settings") and hasClickAction()).fetchSemanticsNodes().isNotEmpty())
    }

    @Test
    fun `the account button's Servers keeps the way to Settings while live occupies the old settings tab`() {
        open()
        tab("Live TV").performClick()
        compose.onAllNodes(hasTestTag(TestTags.ACCOUNT) and hasClickAction()).onFirst().performClick()
        compose.waitForIdle()
        // Servers: Settings has no tab of its own here, so it is a row at the end.
        compose.onNode(hasText("Settings") and hasClickAction()).performClick()
        compose.waitForIdle()
        assertTrue(compose.onAllNodes(hasText("Settings")).fetchSemanticsNodes().isNotEmpty())
        // Settings' overview: signing out is in Account & devices.
        assertTrue(compose.onAllNodes(hasText("Account & devices") and hasClickAction()).fetchSemanticsNodes().isNotEmpty())
    }

    @Test
    fun `signout removes the live player and releases its controller`() {
        open()
        play()
        runBlocking { fake.auth.signOut() }
        compose.waitForIdle()
        assertEquals(1, released)
        // Signed in to another server too: the phone moves to it, and says so.
        assertEquals(Cabin.id, fake.servers.current.value?.server?.id)
        assertTrue(compose.onAllNodes(hasText("Now on Cabin server")).fetchSemanticsNodes().isNotEmpty())
    }

    @Test
    fun `server change removes old live navigation and releases its controller`() {
        open()
        play()
        // Another server this phone is signed in to.
        runBlocking { fake.servers.switchTo(Cabin.id) }
        compose.waitForIdle()
        assertEquals(1, released)
        assertEquals(1, created)
        assertTrue(compose.onAllNodes(hasText("Home")).fetchSemanticsNodes().isNotEmpty())
    }
}
