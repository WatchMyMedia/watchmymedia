package media.watchmy.client.tv.home

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onRoot
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.RowIds
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.ScreenRow
import media.watchmy.client.model.ServerTag
import media.watchmy.client.model.Where
import media.watchmy.client.model.drawn
import media.watchmy.client.model.mergedWith
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.tv.components.rememberFocusMemory
import media.watchmy.client.tv.quietTvFakes
import media.watchmy.client.tv.rows.TvRowActions
import media.watchmy.client.ui.LocalAppServices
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
 * Home keeps the rows the server sends empty, so another server's titles can
 * fill them: a row empty here and filled from another server is drawn, in
 * its place; one empty on every server is not drawn, not counted in the
 * place TalkBack hears, and not named under the row before it.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class HomeEmptyRowsTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val services = quietTvFakes(several = false)
    private val full: HomeData = runBlocking { services.library.arrangedHome() }
    private val cabin = ServerTag("srv-cabin", "Cabin server")

    @Before fun noLatency() {
        fakeLatencyMs = 0
    }

    private fun show(home: HomeData) {
        val actions = TvRowActions({}, {}, {}, { _, _, _ -> }, {}, null, {})
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) {
                TvTheme {
                    ArrangedHomeContent(home, services.library, rememberFocusMemory(), actions, emptyList(), {}, liveListings = false, onLiveGuide = {}, onEditRows = {})
                }
            }
        }
        compose.waitForIdle()
    }

    @Test
    fun `a row empty on every server is not drawn, counted or named under the row before it`() {
        val rows = full.rows!!
        val empty = ScreenRow(RowIds.FOLLOWED, RowStyle.Episode, "New from shows you follow")
        // Right after Continue watching, so its name would be under Continue watching.
        val home = full.copy(rows = rows.take(1) + empty + rows.drop(1))
        show(home)
        val drawn = home.rows!!.drawn(live = false)
        assertFalse(empty in drawn)
        assertTrue("counted among the rows drawn", compose.onAllNodesWithContentDescription("row 1 of ${drawn.size}", substring = true, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        assertFalse("not named under Continue watching", descriptions().any { "New from shows you follow" in it })
        assertFalse(texts().any { "New from shows you follow" in it })
    }

    @Test
    fun `a row empty on this server and filled from another server's is drawn in its place`() {
        val rows = full.rows!!
        val continuing = rows.first { it.style == RowStyle.Continue }
        // Nothing in progress here; the Cabin server has a title partway, which Home asks it for.
        val here = full.copy(rows = rows.map { if (it === continuing) it.copy(continueItems = emptyList()) else it })
        val partway = continuing.continueItems[1].copy(where = Where.Here)
        val theirs = full.copy(rows = null, continueWatching = listOf(partway))
        val home = here.mergedWith(listOf(cabin to theirs), inOrder = true)
        show(home)
        assertTrue("Cabin's title in progress is Continue watching's", partway.title in texts())
        assertTrue("and what OK does on it", "Resume" in texts())
        assertEquals("srv-cabin", home.rows!!.first { it.style == RowStyle.Continue }.continueItems.single().where.serverId)
    }

    /** Every content description on screen: the next row's name is one. */
    private fun descriptions(): List<String> = buildList {
        fun walk(n: SemanticsNode) {
            n.config.getOrNull(SemanticsProperties.ContentDescription)?.let(::addAll)
            n.children.forEach(::walk)
        }
        walk(compose.onRoot(useUnmergedTree = true).fetchSemanticsNode())
    }

    /** Every text on screen, including the rows composed beside the one showing. */
    private fun texts(): List<String> = buildList {
        fun walk(n: SemanticsNode) {
            n.config.getOrNull(SemanticsProperties.Text)?.forEach { add(it.text) }
            n.children.forEach(::walk)
        }
        walk(compose.onRoot(useUnmergedTree = true).fetchSemanticsNode())
    }
}
