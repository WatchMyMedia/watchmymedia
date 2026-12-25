package media.watchmy.client.tv.components

import androidx.activity.ComponentActivity
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.ListOwner
import media.watchmy.client.model.ListShown
import media.watchmy.client.model.ListSort
import media.watchmy.client.model.LiveRepository
import media.watchmy.client.model.MediaList
import media.watchmy.client.model.RecordingPage
import media.watchmy.client.model.RecordingSection
import media.watchmy.client.model.RowScreens
import media.watchmy.client.model.WATCHLIST_KIND
import media.watchmy.client.tv.TvApp
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.tv.live.LiveRecordingsScreenTv
import media.watchmy.client.tv.live.LiveRemindersScreenTv
import media.watchmy.client.tv.quietTvFakes
import media.watchmy.client.tv.watchlists.WatchlistHeader
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.LocalFireTv
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * What the hints call the way to a card's menu: the Menu key on a Fire TV,
 * whose remote has one, and Hold OK on every other TV, and on a Fire TV too
 * where the Menu key does nothing.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class MenuKeyHintsTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var latency = 0L

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    private fun show(fireTv: Boolean, services: AppServices = quietTvFakes(several = false), content: @Composable () -> Unit) {
        compose.setContent { CompositionLocalProvider(LocalAppServices provides services, LocalFireTv provides fireTv) { TvTheme(content = content) } }
        compose.waitForIdle()
    }

    /** The keys TalkBack names on the screen, of the two a menu goes by. */
    private fun named(): List<String> = listOf("Menu", "Hold OK").filter { compose.onAllNodes(hasContentDescription(it), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty() }

    private fun says(words: String) = compose.onAllNodes(hasText(words), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private val hints = listOf(KeyHint(RemoteKey.Ok, "Resume"), KeyHint(RemoteKey.HoldOk, "Go to the movie"))

    @Test fun `a Fire TV's hint names the Menu key, with its picture`() {
        show(fireTv = true) { HintBar(hints) }
        assertEquals(listOf("Menu"), named())
        assertEquals("it is drawn, not written", false, says("Menu") || says("Hold OK"))
        assertEquals(true, says("Go to the movie"))
    }

    @Test fun `any other TV's names holding OK`() {
        show(fireTv = false) { HintBar(hints) }
        assertEquals(listOf("Hold OK"), named())
        assertEquals(true, says("Hold OK"))
    }

    @Test fun `where the Menu key does nothing, a Fire TV's hint keeps holding OK`() {
        show(fireTv = true) { HintBar(listOf(KeyHint(RemoteKey.HoldOk, "Watch 2.1", holdOnly = true), KeyHint(RemoteKey.HoldDeleteLetter, "clears what you typed"))) }
        assertEquals(listOf("Hold OK"), named())
    }

    @Test fun `Home on a Fire TV says the Menu key opens a card's menu`() {
        show(fireTv = true) { TvApp() }
        assertEquals(true, compose.onAllNodes(hasText("or remove it from this row", substring = true), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        assertEquals(listOf("Menu"), named())
    }

    @Test fun `Home on any other TV says holding OK does`() {
        show(fireTv = false) { TvApp() }
        assertEquals(listOf("Hold OK"), named())
    }

    @Test fun `a watchlist's page names the key too`() {
        show(fireTv = true) {
            WatchlistHeader(
                MediaList(1, "Sunday", "all", WATCHLIST_KIND, ListOwner.Me, canEdit = true, screen = RowScreens.HOME, limit = 500, entries = 2, inLibrary = 2), ListShown.entries.first(), ListSort.entries.first(),
                onRename = {}, onDelete = {}, onRemoveWatched = {}, onShow = {}, onSort = {}, hint = "Movie",
            )
        }
        assertEquals(listOf("Menu"), named())
    }

    @Test fun `with no reminders, a Fire TV says to press the Menu key`() {
        show(fireTv = true) { LiveRemindersScreenTv(emptyList(), onNavigate = {}) }
        assertEquals(true, says("No reminders. Press the Menu key on a later program in the guide and choose Remind me."))
    }

    @Test fun `with nothing recorded, a Fire TV names the Menu key`() {
        val fake = quietTvFakes(several = false)
        val services = object : AppServices by fake {
            override val live: LiveRepository = object : LiveRepository by fake.live {
                override suspend fun recordings(section: RecordingSection, cursor: String?) = RecordingPage()
            }
        }
        show(fireTv = true, services) { LiveRecordingsScreenTv(onNavigate = {}, onPlay = {}) }
        assertEquals(true, says("Nothing recorded yet. Record a program from the guide: OK on a later program, or the Menu key on any."))
    }
}
