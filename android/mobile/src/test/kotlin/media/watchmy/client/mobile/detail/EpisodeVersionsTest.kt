package media.watchmy.client.mobile.detail

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.MediaVersion
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.SeasonDetail
import media.watchmy.client.model.ShowArrival
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.TestTags
import media.watchmy.client.ui.WatchMyMediaPhoneTheme
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * An episode with a 4K and a 1080p file on the one server, on the phone
 * and the tablet: Versions lists both under no heading, Play this plays one
 * and keeps it for Play, and the file tags follow it.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class EpisodeVersionsTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var latency = 0L
    private val fakes = FakeAppServices(several = false)
    private val hd = MediaVersion(29335, "Harbor Lights - S03E05 - 1080p.mkv", 1_200_000_000L, "MKV", "h264", 1920, 1080, null, "AAC 5.1", 53 * 60_000L)

    /** Harbor Lights S03E05 with its 1080p file beside the 4K one. */
    private val services = object : AppServices by fakes {
        override val library: LibraryRepository = object : LibraryRepository by fakes.library {
            override suspend fun season(showId: Long, number: Int): SeasonDetail = fakes.library.season(showId, number).let { s ->
                s.copy(episodes = s.episodes.map { e -> if (e.id == 100035L) e.copy(versions = e.versions + hd) else e })
            }
        }
    }
    private val played = mutableListOf<PlayRequest>()

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    @Test fun `Play this plays the version, Play keeps it, and the tags follow it`() = check()

    @Test @Config(qualifiers = "w1280dp-h800dp-land-mdpi")
    fun `the tablet's episode offers the same`() = check()

    private fun check() {
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) {
                WatchMyMediaPhoneTheme { ShowPageScreen(showId = 100, arrival = ShowArrival.Episode(100035, 3), onPlay = { played += it }, onBack = {}) }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("Versions").performScrollTo().assertExists()
        compose.onNodeWithText("4K HDR10 · Play uses this").assertExists()
        compose.onNodeWithText("HEVC").assertExists()
        compose.onNodeWithText("H.264").assertDoesNotExist()

        compose.onAllNodesWithText("Play this")[1].performScrollTo().performClick()
        compose.waitForIdle()
        assertEquals(29335L, played.last().fileId)
        compose.onNodeWithText("1080p · Play uses this").assertExists()
        compose.onNodeWithText("4K HDR10").assertExists()
        compose.onNodeWithText("H.264").assertExists()
        compose.onNodeWithText("HEVC").assertDoesNotExist()

        compose.onNodeWithTag(TestTags.PLAY).performScrollTo().performClick()
        assertEquals("Resume keeps the version picked", 29335L, played.last().fileId)
    }
}
