package media.watchmy.client.tv.home

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.MORE_TO_WATCH
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.tv.components.rememberFocusMemory
import media.watchmy.client.tv.quietTvFakes
import media.watchmy.client.tv.rows.TvRowActions
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.LocalLiveChannelsShown
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Which of Home's screens poll Live TV's channels every half minute: only
 * the Live TV row's own, while it is the one showing. Home's first screen,
 * with Live TV's card in More to watch, and the screen next to Live TV's,
 * composed beside the one showing, ask nothing; the channels are asked
 * again when a programme ends all the same.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class HomeLivePollTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val services = quietTvFakes(several = false)

    /** The screens that say they show channels now. */
    private val showing = mutableSetOf<Any>()

    @Before
    fun show() {
        fakeLatencyMs = 0
        val home = runBlocking { services.library.arrangedHome() }
        val channels = runBlocking { services.live.channels() }
        assertTrue("the fakes have a channel to watch", channels.any { it.available })
        val actions = TvRowActions({}, {}, {}, { _, _, _ -> }, {}, null, {})
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services, LocalLiveChannelsShown provides { screen, shown -> if (shown) showing += screen else showing -= screen }) {
                TvTheme {
                    ArrangedHomeContent(home, services.library, rememberFocusMemory(), actions, channels, {}, liveListings = true, onLiveGuide = {}, onEditRows = {})
                }
            }
        }
        compose.waitForIdle()
    }

    @Test
    fun `only Live TV's own screen polls the channels, while it shows`() {
        compose.onNodeWithText(MORE_TO_WATCH, useUnmergedTree = true).assertExists()
        assertEquals("the first screen, with Live TV's card in More to watch, doesn't poll", emptySet<Any>(), showing)
        press(Key.DirectionDown) // More to watch.
        press(Key.DirectionDown) // Continue watching's screen, with Live TV's composed below it.
        assertEquals("nor the screen above Live TV's", emptySet<Any>(), showing)
        press(Key.DirectionDown) // Live TV's screen.
        assertEquals("Live TV's screen does", 1, showing.size)
        press(Key.DirectionUp)
        assertEquals("and stops once it is left", emptySet<Any>(), showing)
    }

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }
}
