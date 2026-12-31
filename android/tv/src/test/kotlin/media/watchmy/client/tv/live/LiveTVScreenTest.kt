package media.watchmy.client.tv.live

import android.text.format.DateFormat
import android.view.KeyEvent as AndroidKey
import android.view.ViewGroup
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.activity.ComponentDialog
import org.robolectric.shadows.ShadowDialog
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.isRoot
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.media3.common.Player
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.Cabin
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.FakeLiveChannels
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.LiveCapabilities
import media.watchmy.client.model.LiveChange
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LiveClockFormat
import media.watchmy.client.model.LivePlaybackController
import media.watchmy.client.model.LivePlaybackControllerFactory
import media.watchmy.client.model.LivePlayerState
import media.watchmy.client.model.LiveSession
import media.watchmy.client.model.LiveSessionState
import media.watchmy.client.model.LiveTarget
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.StreamQuality
import media.watchmy.client.model.canRemind
import media.watchmy.client.model.spokenName
import media.watchmy.client.presentation.live.LiveChannelsViewModel
import media.watchmy.client.presentation.live.LiveWatching
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.tv.TvApp
import media.watchmy.client.tv.components.LocalLiveTVAvailable
import media.watchmy.client.tv.quietTvFakes
import media.watchmy.client.tv.player.PLAYER_CONTROLS
import media.watchmy.client.ui.LocalAppServices
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.isFocused
import java.time.ZoneId
import java.util.Locale

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class LiveTVScreenTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val channels = FakeLiveChannels

    @Test fun `channel browser restores selected focus and starts the typed channel without listings`() {
        var watched: LiveTarget? = null
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides FakeAppServices(tv = true), LocalLiveTVAvailable provides true) {
                TvTheme {
                    LiveChannelsScreen(
                        LiveChannelsViewModel.State(supported = true, capabilities = LiveCapabilities(true, true, true), channels = channels, selectedId = channels[1].id),
                        onSelect = {}, onWatch = { watched = LiveTarget(it) }, onRefresh = {}, onNavigate = {},
                    )
                }
            }
        }
        val chosen = compose.onNodeWithContentDescription("2.2 Harbor Weather, Watch live")
        chosen.assertIsFocused().performClick()
        assertEquals(channels[1], watched?.channel)
        // Without listings the guide is a list of channels that all play, under the Guide tab.
        compose.onNodeWithText("Channels").assertExists()
        compose.onNode(hasText("Guide") and hasClickAction()).assertExists()
    }

    @Test fun `with listings the hero follows focus down the guide`() {
        val previous = fakeLatencyMs
        fakeLatencyMs = 0
        try {
            showGuide()
            compose.onNodeWithText("Watch 2.2").assertExists()
            press(Key.DirectionDown)
            compose.onNodeWithText("Watch 2.3", substring = true).assertExists()
            // Down keeps to the rows in order, a channel without listings included.
            press(Key.DirectionDown)
            press(Key.DirectionDown)
            press(Key.DirectionDown)
            compose.onNodeWithText("No listings · Plays live").assertExists()
            compose.onNodeWithText("Go to channel").assertExists()
        } finally { fakeLatencyMs = previous }
    }

    /**
     * The guide's cells clear their parts' semantics so each reads as one
     * thing, and their focus state went with them: nothing on the guide said
     * it was in focus, to TalkBack or to a test.
     */
    @Test fun `the guide's cell in focus reads as focused`() {
        val previous = fakeLatencyMs
        fakeLatencyMs = 0
        try {
            showGuide(personal = true)
            // The guide opens on what the chosen channel has on: a programme's cell.
            assertTrue("\"${focusedSpoken()}\" has focus, not 2.2's programme", focusedSpoken().endsWith("Weather Now"))
            // Down the rows to a channel without listings, which is one cell.
            repeat(4) { press(Key.DirectionDown) }
            assertEquals("4.3 Coast Shop, No listings, Watch live", focusedSpoken())
        } finally { fakeLatencyMs = previous }
    }

    /** With channels starred, the guide opens on Favourites, on what one of them has on; the Channels button says so. */
    @Test fun `the guide opens on Favourites when there are some`() {
        val previous = fakeLatencyMs
        fakeLatencyMs = 0
        try {
            showGuide(personal = true, favourites = true)
            compose.onNode(hasText("Favorites") and hasClickAction()).assertExists()
            // 2.2, watched last, isn't a favourite: focus is on 2.1's programme, and ▼ goes down the favourites alone.
            assertTrue("\"${focusedSpoken()}\" is a programme", focusedSpoken().isNotBlank())
            repeat(2) { press(Key.DirectionDown) }
            assertEquals("4.3 Coast Shop, No listings, Watch live", focusedSpoken())
        } finally { fakeLatencyMs = previous }
    }

    /** The guide's map: ▲ from the first channel reaches the tabs, ▼ from them goes back to the programme, OK on what is on watches. */
    @Test fun `the first channel goes up to the Guide tab, and down comes back to the programme`() {
        val previous = fakeLatencyMs
        fakeLatencyMs = 0
        try {
            var watched: LiveChannel? = null
            showGuide(personal = true, onWatch = { watched = it })
            press(Key.DirectionUp)
            assertTrue("\"${focusedSpoken()}\" is 2.1's programme", focusedSpoken().isNotBlank())
            press(Key.DirectionUp)
            compose.onNode(isFocused()).assert(hasText("Guide"))
            // Along the top: the other tabs, then Channels, Today and Go to channel.
            press(Key.DirectionRight)
            compose.onNode(isFocused()).assert(hasText("Reminders"))
            press(Key.DirectionDown)
            assertTrue("\"${focusedSpoken()}\" is back in the grid", focusedSpoken().isNotBlank())
            // OK on what is on now watches the channel.
            press(Key.DirectionCenter)
            assertEquals("2.1", watched?.number)
        } finally { fakeLatencyMs = previous }
    }

    /** OK on a later programme opens its choices, first one focused; a choice applies and the panel stays; Back closes it. */
    @Test fun `OK on a later programme opens its choices, and Back returns to it`() {
        val previous = fakeLatencyMs
        fakeLatencyMs = 0
        try {
            var watched: LiveChannel? = null
            val services = showGuide(personal = true, onWatch = { watched = it }, quiet = true)
            val programme = focusRemindable(services)
            press(Key.DirectionCenter)
            assertEquals("OK on a later programme doesn't tune", null, watched)
            compose.onNode(isFocused() and hasText("Remind me")).assertExists()
            press(Key.DirectionCenter)
            compose.onNode(isFocused() and hasText("Reminder set")).assertExists()
            backInDialog()
            compose.onNodeWithText("Reminder set").assertDoesNotExist()
            assertEquals(programme, focusedSpoken().removeSuffix(", reminder set"))
        } finally { fakeLatencyMs = previous }
    }

    @Test fun `numeric keypad keeps partial numbers inert until an exact channel is explicitly selected`() {
        var watched: LiveTarget? = null
        compose.setContent { TvTheme { ChannelNumberDialog(channels, "", onWatch = { watched = LiveTarget(it) }, onDismiss = {}) } }
        compose.onNode(hasText("2") and hasClickAction()).performClick()
        compose.onNodeWithText("Watch").assertIsNotEnabled()
        assertEquals(null, watched)
        compose.onNode(hasText(".") and hasClickAction()).performClick()
        compose.onNode(hasText("1") and hasClickAction()).performClick()
        compose.onNodeWithText("Watch 2.1").performClick()
        assertEquals(channels.first(), watched?.channel)
    }

    /**
     * The live player's map: it opens on the banner with nothing focused, OK shows the controls on Pause,
     * Go live stays focusable while dimmed, and with the controls hidden ◀ opens On now on the channel
     * playing, ▼ on the one after it, and ▶ (with no listings, no guide) On now too. Nothing tunes until a pick.
     */
    @Test fun `the player opens on the banner, OK shows the controls, and the arrows open On now`() {
        val controller = RecordingController()
        showPlayer(controller)
        compose.onNode(hasText("Pause") and hasClickAction()).assertDoesNotExist()
        compose.onNodeWithText("Channels").assertExists()
        compose.onNodeWithText("Change channel").assertDoesNotExist()
        press(Key.DirectionCenter)
        compose.onNode(hasText("Pause") and hasClickAction()).assertIsFocused()
        press(Key.DirectionRight)
        compose.onNode(hasText("Go live") and hasClickAction()).assertIsFocused()
        press(Key.Back)
        compose.onNode(hasText("Pause") and hasClickAction()).assertDoesNotExist()
        press(Key.DirectionLeft)
        compose.onNodeWithText("Watching").assertExists()
        compose.onNode(isFocused()).assert(hasText(channels.first().name))
        press(Key.DirectionRight)
        compose.onNodeWithText("Watching").assertDoesNotExist()
        press(Key.DirectionDown)
        compose.onNode(isFocused()).assert(hasText(channels[1].name))
        press(Key.Back)
        compose.onNodeWithText("Watching").assertDoesNotExist()
        press(Key.DirectionRight)
        compose.onNode(isFocused()).assert(hasText(channels.first().name))
        press(Key.Back)
        assertEquals(channels.first(), controller.state.value.target?.channel)
        assertEquals("Opening On now tuned nothing", 1, controller.starts)
    }

    @Test fun `Back hides the controls, then leaves without stopping the channel`() {
        val controller = RecordingController()
        var exits = 0
        showPlayer(controller, exit = { exits++ })
        press(Key.DirectionCenter)
        compose.onNode(hasText("Pause") and hasClickAction()).assertExists()
        press(Key.Back)
        compose.onNode(hasText("Pause") and hasClickAction()).assertDoesNotExist()
        press(Key.Back)
        assertEquals(1, exits)
        assertEquals("The Live TV guide shows the channel playing on", 0, controller.stops)
    }

    @Test fun `On now tunes a pick, Last channel comes first, and Stop releases at once`() {
        val controller = RecordingController()
        var exits = 0
        showPlayer(controller, exit = { exits++ })
        press(Key.DirectionCenter)
        compose.onNode(hasText("Channels") and hasClickAction()).performClick()
        compose.onNodeWithText("Watching").assertExists()
        compose.onNodeWithText("Last channel").assertDoesNotExist()
        press(Key.Back)
        compose.onNodeWithText("Watching").assertDoesNotExist()
        press(Key.Back)
        press(Key.DirectionDown)
        assertEquals(channels.first(), controller.state.value.target?.channel)
        press(Key.DirectionCenter)
        assertEquals(channels[1], controller.state.value.target?.channel)
        // Back in On now, the channel just left is first, and focus opens on it: ◀ then OK goes back.
        press(Key.DirectionLeft)
        compose.onNode(isFocused()).assert(hasText("Last channel"))
        press(Key.DirectionDown)
        compose.onNode(isFocused()).assert(hasText(channels.first().name))
        press(Key.DirectionUp)
        press(Key.DirectionCenter)
        assertEquals(channels.first(), controller.state.value.target?.channel)
        native(AndroidKey.KEYCODE_MEDIA_STOP)
        assertEquals(1, controller.stops)
        assertEquals(1, exits)
    }

    @Test fun `the channel keys open On now before or after, and Last goes back to the channel before`() {
        val controller = RecordingController()
        showPlayer(controller)
        native(AndroidKey.KEYCODE_CHANNEL_UP)
        compose.onNode(isFocused()).assert(hasText(channels[1].name))
        assertEquals("Nothing tunes until a channel is picked", channels.first(), controller.state.value.target?.channel)
        press(Key.DirectionCenter)
        assertEquals(channels[1], controller.state.value.target?.channel)
        native(AndroidKey.KEYCODE_CHANNEL_DOWN)
        compose.onNode(isFocused()).assert(hasText(channels.first().name))
        press(Key.Back)
        native(AndroidKey.KEYCODE_LAST_CHANNEL)
        assertEquals("Last goes back one channel", channels.first(), controller.state.value.target?.channel)
        native(AndroidKey.KEYCODE_LAST_CHANNEL)
        assertEquals("and again, back to where it was", channels[1], controller.state.value.target?.channel)
        assertEquals("The first channel, the pick, then Last twice", 4, controller.starts)
        assertEquals(0, controller.stops)
    }

    /**
     * ▶ and Guide open the guide over the picture: the same channel, never
     * tuned again, its picture moved into the guide's corner. Back gives the
     * full picture back, and OK on the channel playing goes full screen.
     */
    @Test fun `the guide opens over the picture, and the channel plays on in its corner`() {
        val previous = fakeLatencyMs
        fakeLatencyMs = 0
        try {
            val services = FakeAppServices(tv = true).also { it.live.favourites = emptySet() }
            val lineup = runBlocking { services.live.channels() }
            val playing = lineup.first()
            val controller = RecordingController()
            showPlayer(controller, lineup = lineup, listings = true, services = services)
            val full = pictureBounds()
            press(Key.DirectionRight)
            compose.onNodeWithContentDescription("Playing: ${playing.number} ${playing.name}", substring = true).assertExists()
            val small = pictureBounds()
            assertTrue("The picture went to the corner: $small in $full", small.width < full.width / 2 && small.right > full.center.x && small.top < full.center.y)
            assertTrue("\"${focusedSpoken()}\" is what the channel playing has on", focusedSpoken().endsWith(", watching"))
            compose.onNodeWithText("The picture").assertExists()
            press(Key.Back)
            compose.onNodeWithContentDescription("Playing: ", substring = true).assertDoesNotExist()
            assertEquals(full, pictureBounds())
            native(AndroidKey.KEYCODE_GUIDE)
            compose.onNodeWithContentDescription("Playing: ", substring = true).assertExists()
            press(Key.DirectionCenter)
            compose.onNodeWithContentDescription("Playing: ", substring = true).assertDoesNotExist()
            assertEquals(full, pictureBounds())
            assertEquals(playing, controller.state.value.target?.channel)
            assertEquals("One channel, tuned once", 1, controller.starts)
            assertEquals(0, controller.stops)
        } finally { fakeLatencyMs = previous }
    }

    /** The Live TV section's guide with a channel playing: its picture in the corner, its programme in focus, and Back's hint says leaving stops it. */
    @Test fun `the Live TV guide shows the channel playing, and Back's hint says leaving stops it`() {
        val previous = fakeLatencyMs
        fakeLatencyMs = 0
        try {
            val services = FakeAppServices(tv = true).also { it.live.favourites = emptySet() }
            val listed = runBlocking { services.live.channels() }
            val controller = RecordingController()
            val holder = LiveWatching({ controller })
            holder.watch(listed.first())
            compose.setContent {
                CompositionLocalProvider(LocalAppServices provides services, LocalLiveTVAvailable provides true, LocalLiveWatching provides holder) {
                    TvTheme {
                        LiveChannelsScreen(
                            LiveChannelsViewModel.State(supported = true, guideLevel = true, capabilities = LiveCapabilities(true, true, true, guide = true), channels = listed, selectedId = "live-2-2"),
                            onSelect = {}, onWatch = {}, onRefresh = {}, onNavigate = {},
                        )
                    }
                }
            }
            compose.waitForIdle()
            compose.onNodeWithContentDescription("Playing: ${listed.first().number} ${listed.first().name}", substring = true).assertExists()
            assertTrue("\"${focusedSpoken()}\" is what the channel playing has on", focusedSpoken().endsWith(", watching"))
            compose.onNodeWithText("Leaves Live TV, and ${listed.first().number} stops").assertExists()
            assertEquals(0, controller.stops)
        } finally { fakeLatencyMs = previous }
    }

    /** While a change tunes, the old picture stays with Still showing, the new banner says Tuning, and Back stays. */
    @Test fun `Back during a change stays on the channel being left`() {
        val controller = RecordingController().also { it.tuning = true }
        var exits = 0
        showPlayer(controller, exit = { exits++ })
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        val from = channels.first()
        compose.onNodeWithText("Still showing ${from.number} ${from.name}").assertExists()
        compose.onNodeWithText("Tuning").assertExists()
        compose.onNodeWithText("Stay on ${from.number}").assertExists()
        press(Key.Back)
        assertEquals(1, controller.stays)
        assertEquals(0, exits)
        assertEquals(from, controller.state.value.target?.channel)
        compose.onNodeWithText("Still showing ${from.number} ${from.name}").assertDoesNotExist()
        compose.onNodeWithText("Tuning").assertDoesNotExist()
    }

    /** A change that failed offers the way back first, then On now, then Try again; Back goes back. */
    @Test fun `a failed change offers the channel it left first, and Back goes back to it`() {
        val controller = RecordingController().also { it.tuning = true }
        var exits = 0
        showPlayer(controller, exit = { exits++ })
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        compose.runOnIdle { controller.failChange("All tuners are in use. Try again when a tuner is free.") }
        val (from, to) = channels[0] to channels[1]
        compose.onNodeWithText("Back to ${from.number} ${from.name}").assertIsFocused()
        press(Key.DirectionRight)
        compose.onNode(hasText("Channels") and hasClickAction()).assertIsFocused()
        press(Key.DirectionRight)
        compose.onNodeWithText("Try ${to.number} again").assertIsFocused()
        // On now from here opens on Last channel, the channel left, marks that channel, and Back returns to the message.
        press(Key.DirectionLeft)
        press(Key.DirectionCenter)
        compose.onNodeWithText("Watching").assertExists()
        compose.onNode(isFocused()).assert(hasText("Last channel"))
        press(Key.Back)
        compose.onNodeWithText("Back to ${from.number} ${from.name}").assertIsFocused()
        press(Key.Back)
        assertEquals(1, controller.stays)
        assertEquals(0, exits)
        assertEquals(from, controller.state.value.target?.channel)
        compose.onNodeWithText("Back to ${from.number} ${from.name}").assertDoesNotExist()
    }

    /** The nav host's channel: Back from the player keeps it playing in the guide's corner; leaving Live TV releases it. */
    @Test fun `Back from the player keeps the channel playing in the guide, and leaving Live TV releases it`() {
        val previousLatency = fakeLatencyMs
        fakeLatencyMs = 0
        val base = quietTvFakes().also { it.live.favourites = emptySet() }
        val controllers = mutableListOf<RecordingController>()
        val services = object : AppServices by base {
            override val livePlayback = LivePlaybackControllerFactory { RecordingController().also(controllers::add) }
        }
        try {
            compose.setContent { CompositionLocalProvider(LocalAppServices provides services) { TvApp() } }
            compose.waitForIdle()
            press(Key.Guide)
            press(Key.DirectionCenter)
            val controller = controllers.single()
            compose.onNodeWithContentDescription("Playing: ", substring = true).assertDoesNotExist()
            compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
            compose.waitForIdle()
            compose.onNodeWithContentDescription("Playing: ", substring = true).assertExists()
            assertEquals(0, controller.stops)
            assertEquals(0, controller.releases)
            // OK on it goes full screen again, as it was.
            press(Key.DirectionCenter)
            compose.onNodeWithContentDescription("Playing: ", substring = true).assertDoesNotExist()
            assertEquals(1, controller.starts)
            compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
            compose.waitForIdle()
            compose.onNodeWithContentDescription("Home").performClick()
            compose.waitForIdle()
            assertEquals(1, controller.releases)
            assertEquals(listOf(controller), controllers)
        } finally { fakeLatencyMs = previousLatency }
    }

    @Test fun `live quality contains four fixed choices and no file playback controls`() {
        val controller = RecordingController()
        showPlayer(controller)
        press(Key.DirectionCenter)
        compose.onNode(hasText("Quality") and hasText("1080p") and hasClickAction()).performClick()
        compose.onNodeWithText("Automatic").assertDoesNotExist()
        compose.onNodeWithText("Original quality").assertDoesNotExist()
        compose.onNode(hasText("360p") and hasText("1 Mbps")).performClick()
        assertEquals(StreamQuality.Low, controller.state.value.quality)
        compose.onNodeWithText("Next episode").assertDoesNotExist()
        compose.onNodeWithText("Skip intro").assertDoesNotExist()
        compose.onNodeWithContentDescription("Cast").assertDoesNotExist()
    }

    /** Quality's menu in Live TV: it opens on the choice in use, says a change starts the channel again, stays open after one, and gives focus back to its control. */
    @Test fun `live quality opens a menu from its control and stays open after a choice`() {
        val controller = RecordingController()
        showPlayer(controller)
        press(Key.DirectionCenter)
        repeat(3) { press(Key.DirectionRight) }
        compose.onNode(isFocused()).assert(hasText("Quality") and hasText("1080p"))
        press(Key.DirectionCenter)
        compose.onNode(isFocused()).assert(hasText("1080p") and hasText("8 Mbps")).assertIsSelected()
        compose.onNodeWithText("Changing quality starts the channel again at live.").assertExists()
        // The controls stay up behind it, with nothing in them to reach or read.
        compose.onNodeWithTag(PLAYER_CONTROLS).assertExists()
        compose.onNode(hasText("Pause") and hasClickAction()).assertDoesNotExist()
        press(Key.DirectionLeft)
        press(Key.DirectionUp)
        compose.onNode(isFocused()).assert(hasText("1080p"))
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        assertEquals(StreamQuality.Hd, controller.state.value.quality)
        compose.onNode(isFocused()).assert(hasText("720p") and hasText("4 Mbps")).assertIsSelected()
        press(Key.Back)
        compose.onNode(hasText("4 Mbps")).assertDoesNotExist()
        compose.onNode(isFocused()).assert(hasText("Quality") and hasText("720p"))
    }

    @Test fun `the Menu key brings the controls up with Quality's menu, and Back takes both away`() {
        val controller = RecordingController()
        showPlayer(controller)
        compose.onNodeWithTag(PLAYER_CONTROLS).assertDoesNotExist()
        press(Key.Menu)
        compose.onNode(isFocused()).assert(hasText("1080p") and hasText("8 Mbps"))
        compose.onNodeWithTag(PLAYER_CONTROLS).assertExists()
        press(Key.Back)
        compose.onNode(hasText("8 Mbps")).assertDoesNotExist()
        compose.onNodeWithTag(PLAYER_CONTROLS).assertDoesNotExist()
        assertEquals("Back closed the menu, not the player", 0, controller.stops)
    }

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test fun `a pause under Quality's menu keeps the controls once the menu closes, and the menu stays where it opened`() {
        val controller = RecordingController()
        showPlayer(controller)
        // With real text, which this needs for its widths, the window starts as a touch screen's, where a button takes no focus.
        compose.runOnUiThread { compose.activity.findViewById<ViewGroup>(android.R.id.content).getChildAt(0).requestFocusFromTouch() }
        fun place() = compose.onNode(isFocused()).fetchSemanticsNode().boundsInRoot
        press(Key.Menu)
        val opened = place()
        // Go live's value under the menu goes from You're live to Behind, which moves Quality.
        native(AndroidKey.KEYCODE_MEDIA_PLAY_PAUSE)
        assertEquals(PlayerStatus.Paused, controller.state.value.status)
        compose.onNode(isFocused()).assert(hasText("1080p") and hasText("8 Mbps"))
        assertEquals(opened, place())
        press(Key.Back)
        compose.onNode(hasText("8 Mbps")).assertDoesNotExist()
        compose.onNodeWithTag(PLAYER_CONTROLS).assertExists()
        compose.onNode(isFocused()).assert(hasText("Quality") and hasText("1080p"))
        press(Key.DirectionCenter)
        assertTrue("the control had moved under it", place().left < opened.left)
    }

    @Test fun `Quality's menu opens over its control where that is now, not where it was when the controls were last up`() {
        val controller = RecordingController()
        showPlayer(controller)
        fun place() = compose.onNode(isFocused()).fetchSemanticsNode().boundsInRoot
        press(Key.Menu)
        val live = place()
        press(Key.Back)
        // It falls behind with the controls away: Go live's value is shorter, so Quality is further to the left.
        compose.runOnIdle { controller.state.value = controller.state.value.copy(atLiveEdge = false) }
        press(Key.Menu)
        val behind = place()
        assertTrue("$behind is to the left of $live", behind.left < live.left)
        press(Key.Back)
        press(Key.DirectionCenter)
        repeat(3) { press(Key.DirectionRight) }
        press(Key.DirectionCenter)
        assertEquals("the same as from the control itself", behind, place())
    }

    @Test fun `the live controls say what each is set to`() {
        val controller = RecordingController()
        showPlayer(controller)
        press(Key.DirectionCenter)
        compose.onNodeWithContentDescription("Pause").assertIsFocused()
        compose.onNode(hasText("Go live") and hasText("You’re live")).assertExists()
        compose.onNode(hasText("Quality") and hasText("1080p")).assertExists()
        press(Key.DirectionCenter)
        compose.onNodeWithContentDescription("Play").assertIsFocused()
        compose.onNode(hasText("Go live") and hasText("You’re live")).assertDoesNotExist()
        press(Key.DirectionRight)
        compose.onNode(isFocused()).assert(hasText("Go live"))
        press(Key.DirectionCenter)
        assertTrue(controller.state.value.atLiveEdge)
    }

    @Test fun `terminal errors retain an actionable retry and Stop still exits`() {
        val controller = RecordingController()
        var exits = 0
        showPlayer(controller, exit = { exits++ })
        compose.runOnIdle { controller.state.value = controller.state.value.copy(status = PlayerStatus.Error, error = "All tuners are in use. Try again when a tuner is free.") }
        compose.onNodeWithText("Try again").assertIsFocused().performClick()
        assertTrue(controller.retries > 0)
        compose.onNode(hasText("Pause") and hasClickAction()).assertIsFocused()
        native(AndroidKey.KEYCODE_MEDIA_STOP)
        assertEquals(1, exits)
    }

    @Test fun `still watching after hidden controls can be answered with Back and controls regain focus`() {
        val controller = RecordingController()
        showPlayer(controller)
        compose.runOnIdle { controller.state.value = controller.state.value.copy(askStillWatching = true) }
        compose.onNodeWithText("Keep watching").assertIsFocused()
        press(Key.Back)
        compose.onNode(hasText("Pause") and hasClickAction()).assertIsFocused()
        assertEquals(false, controller.state.value.askStillWatching)
    }

    @Test fun `still watching Stop remains reachable with an ordinary D-pad`() {
        val controller = RecordingController()
        var exits = 0
        showPlayer(controller, exit = { exits++ })
        compose.runOnIdle { controller.state.value = controller.state.value.copy(askStillWatching = true) }
        compose.onNodeWithText("Keep watching").assertIsFocused()
        press(Key.DirectionRight)
        compose.onNodeWithText("Stop").assertIsFocused()
        assertTrue(controller.state.value.askStillWatching)
        press(Key.DirectionCenter)
        assertEquals(1, controller.stops)
        assertEquals(1, exits)
    }

    @Test fun `unavailable channel dialog restores the scrolled row after current channel is offscreen`() {
        val many = (1..30).map { channels.first().copy(id = "channel-$it", number = "$it.1", name = "Channel $it", available = it != 13, reason = "offline") }
        showPlayer(RecordingController(), lineup = many)
        press(Key.DirectionCenter)
        compose.onNode(hasText("Channels") and hasClickAction()).performClick()
        repeat(12) { press(Key.DirectionDown) }
        compose.onNodeWithText("Channel 13").assertIsFocused()
        press(Key.DirectionCenter)
        compose.onNodeWithText("Back to channels").performClick()
        compose.onNodeWithText("Channel 13").assertIsFocused()
        press(Key.DirectionDown)
        compose.onNodeWithText("Channel 14").assertIsFocused()
    }

    @Test fun `direct account and server changes release live playback and reset navigation to Home`() {
        val previousLatency = fakeLatencyMs
        fakeLatencyMs = 0
        val base = FakeAppServices(tv = true).also { it.live.listings = false }
        val controllers = mutableListOf<RecordingController>()
        val services = object : AppServices by base {
            override val livePlayback = LivePlaybackControllerFactory { RecordingController().also(controllers::add) }
        }
        try {
            compose.setContent { CompositionLocalProvider(LocalAppServices provides services) { TvApp() } }
            compose.onNodeWithContentDescription("Live TV").performClick()
            compose.onNodeWithContentDescription("2.1 HRBR-HD, Watch live").performClick()
            compose.onNodeWithText("No listings for this channel").assertExists()
            compose.runOnIdle { runBlocking { base.auth.signIn("Alex", "password") } }
            // Home again, with focus on its first row's card.
            compose.onNodeWithContentDescription("row 1 of", substring = true, useUnmergedTree = true).assertExists()
            compose.onNode(isFocused()).assertExists()
            assertEquals(1, controllers.single().releases)
            compose.onNodeWithContentDescription("Live TV").performClick()
            compose.onNodeWithContentDescription("2.1 HRBR-HD, Watch live").performClick()
            compose.onNodeWithText("No listings for this channel").assertExists()
            // Another server this TV is signed in to.
            compose.runOnIdle { runBlocking { base.servers.switchTo(Cabin.id) } }
            // Home again, with focus on its first row's card.
            compose.onNodeWithContentDescription("row 1 of", substring = true, useUnmergedTree = true).assertExists()
            compose.onNode(isFocused()).assertExists()
            assertEquals(2, controllers.size)
            assertEquals(1, controllers.last().releases)
        } finally { fakeLatencyMs = previousLatency }
    }

    private fun showPlayer(
        controller: RecordingController,
        exit: () -> Unit = {},
        lineup: List<LiveChannel> = channels,
        listings: Boolean = false,
        services: AppServices = FakeAppServices(tv = true),
    ) {
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) {
                TvTheme { LivePlayerScreen(LiveTarget(lineup.first()), lineup, onExit = exit, onChannels = exit, controller = controller, listings = listings) }
            }
        }
        compose.waitForIdle()
    }

    /** Where the player's picture is drawn. */
    private fun pictureBounds() = compose.onNodeWithTag(LIVE_PICTURE).fetchSemanticsNode().boundsInRoot
    /** The guide with listings, opened on 2.2; [personal] adds favourites and reminders, which make a channel's own cell a place focus goes. */
    /** The guide on the fakes; without [favourites] the person has starred none, so it opens on All channels. */
    private fun showGuide(personal: Boolean = false, onWatch: (LiveChannel) -> Unit = {}, quiet: Boolean = false, favourites: Boolean = false): FakeAppServices {
        val services = if (quiet) quietTvFakes() else FakeAppServices(tv = true)
        if (!favourites) services.live.favourites = emptySet()
        val listed = runBlocking { services.live.channels() }
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services, LocalLiveTVAvailable provides true) {
                TvTheme {
                    LiveChannelsScreen(
                        LiveChannelsViewModel.State(supported = true, guideLevel = true, personalLevel = personal, capabilities = LiveCapabilities(true, true, true, guide = true), channels = listed, selectedId = "live-2-2"),
                        onSelect = {}, onWatch = onWatch, onRefresh = {}, onNavigate = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        return services
    }

    /**
     * ▶ along 2.2's row until focus is on a programme that starts later than
     * the reminder's lead, so Remind me is among its choices whatever the time
     * of day, and returns what that cell says. The fakes' schedule follows the
     * wall clock: the programme one along starts at the next hour, too soon for
     * a reminder in each hour's last five minutes, so a fixed count of presses
     * failed then (CI, 04:56 UTC on 24 November 2026).
     */
    private fun focusRemindable(services: FakeAppServices): String {
        val format = LiveClockFormat(ZoneId.systemDefault(), DateFormat.is24HourFormat(compose.activity), Locale.getDefault())
        val channel = services.live.items.first { it.id == "live-2-2" }
        val now = System.currentTimeMillis()
        val programmes = services.live.schedule.programmes(channel).filter { it.endMs > now && it.startMs < now + 6 * 3_600_000L }
        repeat(6) {
            press(Key.DirectionRight)
            val spoken = focusedSpoken()
            val focused = programmes.firstOrNull { it.spokenName(format) == spoken } ?: error("\"$spoken\" isn't one of 2.2's programmes")
            // A minute to spare for the rest of the test, in which the reminder must still be possible.
            if (focused.canRemind(System.currentTimeMillis() + 60_000L, services.live.leadMinutes)) return spoken
        }
        error("Six presses along 2.2 found no programme far enough ahead for a reminder")
    }

    /** What TalkBack is given for the element in focus. */
    private fun focusedSpoken(): String =
        compose.onNode(isFocused()).fetchSemanticsNode().config.getOrNull(SemanticsProperties.ContentDescription)?.firstOrNull() ?: error("The focused element says nothing")

    /** A remote key, to the panel when one has focus (it has a window of its own), else the screen. */
    private fun press(key: Key) {
        val inDialog = compose.onAllNodes(isFocused() and hasAnyAncestor(isDialog())).fetchSemanticsNodes().isNotEmpty()
        val target = if (inDialog) compose.onNode(isFocused() and hasAnyAncestor(isDialog())) else compose.onAllNodes(isRoot()).onFirst()
        target.performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    /** Back in the open panel, which has a window of its own. */
    private fun backInDialog() {
        val dialog = ShadowDialog.getLatestDialog() as ComponentDialog
        compose.runOnUiThread { dialog.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
    }
    private fun native(code: Int) {
        compose.runOnUiThread {
            compose.activity.dispatchKeyEvent(AndroidKey(AndroidKey.ACTION_DOWN, code))
            compose.activity.dispatchKeyEvent(AndroidKey(AndroidKey.ACTION_UP, code))
        }
        compose.waitForIdle()
    }

    private class RecordingController : LivePlaybackController {
        override val state = MutableStateFlow(LivePlayerState())
        override val player = MutableStateFlow<Player?>(null)
        var starts = 0
        var stops = 0
        var retries = 0
        var releases = 0
        var stays = 0

        /** A change holds while it tunes, over the channel being left, as a real one does, rather than playing at once. */
        var tuning = false

        override fun start(target: LiveTarget) {
            starts++
            val from = state.value.target?.channel?.takeIf { state.value.status in listOf(PlayerStatus.Playing, PlayerStatus.Paused) }
            state.value = if (tuning && from != null && from.id != target.channel.id) {
                LivePlayerState(target, PlayerStatus.Loading, quality = state.value.quality, change = LiveChange(from, moving = true))
            } else playing(target)
        }
        private fun playing(target: LiveTarget) =
            LivePlayerState(target, PlayerStatus.Playing, LiveSession("fake", target.channel, LiveSessionState.Playing, state.value.quality, null), quality = state.value.quality)

        /** The change under way fails, as when every tuner is in use. */
        fun failChange(error: String) {
            state.value = state.value.copy(status = PlayerStatus.Error, error = error, change = state.value.change?.copy(failed = true))
        }
        override fun stay() {
            val from = state.value.change?.from ?: return
            stays++
            state.value = playing(LiveTarget(from))
        }
        override fun play() { state.value = state.value.copy(status = PlayerStatus.Playing) }
        override fun pause() { state.value = state.value.copy(status = PlayerStatus.Paused, atLiveEdge = false) }
        override fun togglePlayPause() = if (state.value.status == PlayerStatus.Paused) play() else pause()
        override fun goLive() { state.value = state.value.copy(status = PlayerStatus.Playing, atLiveEdge = true) }
        override fun selectQuality(quality: StreamQuality) { state.value = state.value.copy(quality = quality) }
        override fun noteUserInput() { state.value = state.value.copy(askStillWatching = false) }
        override fun answerStillWatching(keepWatching: Boolean) { state.value = state.value.copy(askStillWatching = false) }
        override fun retry() { retries++; state.value = state.value.copy(status = PlayerStatus.Playing, error = null, change = null) }
        override fun stop() { stops++; state.value = state.value.copy(status = PlayerStatus.Ended) }
        override fun release() { releases++ }
    }
}
