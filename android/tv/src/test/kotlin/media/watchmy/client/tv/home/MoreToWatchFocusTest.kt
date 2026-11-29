package media.watchmy.client.tv.home

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.ItemKind
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.MoreToWatch
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.WatchTarget
import media.watchmy.client.model.moreToWatch
import media.watchmy.client.model.withWatched
import media.watchmy.client.model.withoutContinue
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.tv.components.rememberFocusMemory
import media.watchmy.client.tv.quietTvFakes
import media.watchmy.client.tv.rows.TvRowActions
import media.watchmy.client.ui.LocalAppServices
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * More to watch changing while a card of it has the focus, on Home's first
 * screen with the fakes' arranged Home: Mark watched or Remove from Continue
 * watching on the card, or a quiet reload that makes its title the lead,
 * replaces the card. Focus goes to the card now in its row's place, else the
 * first, rather than nowhere. (HomeFocusTest walks the whole of Home.)
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class MoreToWatchFocusTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val services = quietTvFakes(several = false)
    private val start: HomeData = runBlocking { services.library.arrangedHome() }
    private var home by mutableStateOf(start)

    @Before
    fun show() {
        fakeLatencyMs = 0
        val actions = TvRowActions({}, {}, {}, { _, _, _ -> }, {}, null, {})
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) {
                TvTheme {
                    ArrangedHomeContent(home, services.library, rememberFocusMemory(), actions, emptyList<LiveChannel>(), {}, liveListings = false, onLiveGuide = {}, onEditRows = {})
                }
            }
        }
        compose.waitForIdle()
        assertEquals("Home opens on Resume", "Resume", focusedTexts().first())
    }

    @Test
    fun `a card marked watched gives way to its row's next title, which takes the focus`() {
        val cards = strip(start)
        val at = cards.indexOfFirst { (it.row.style == RowStyle.Poster || it.row.style == RowStyle.Wide) && it.row.items[it.index].kind == ItemKind.Movie }
        assertTrue("the fakes' strip has a movie", at > 0)
        val card = cards[at]
        toCard(at)
        assertEquals(title(card), focusedTexts().first())

        home = home.copy(rows = home.rows!!.withWatched(WatchTarget.Movie(card.row.items[card.index].id), watched = true))
        compose.waitForIdle()
        val now = strip(home).first { it.row.id == card.row.id }
        assertNotEquals("its row gives another title", title(card), title(now))
        assertEquals("the card in its place has the focus", title(now), focusedTexts().first())
    }

    @Test
    fun `a card taken off Continue watching gives way to the next title you were watching, which takes the focus`() {
        val card = strip(start).first()
        assertEquals(RowStyle.Continue, card.row.style)
        toCard(0)
        assertEquals(title(card), focusedTexts().first())

        home = home.withoutContinue(card.row.continueItems[card.index])
        compose.waitForIdle()
        val now = strip(home).first()
        assertEquals(RowStyle.Continue, now.row.style)
        assertNotEquals(title(card), title(now))
        assertEquals(title(now), focusedTexts().first())
    }

    @Test
    fun `a reload that makes the focused card's title the lead puts the focus on the card in its place`() {
        val card = strip(start).first()
        toCard(0)
        // Played elsewhere meanwhile: it is the title most likely to be resumed now, and a quiet reload says so.
        val playing = card.row.continueItems[card.index]
        home = home.copy(rows = home.rows!!.map { r -> if (r.style == RowStyle.Continue) r.copy(continueItems = listOf(playing) + (r.continueItems - playing)) else r })
        compose.waitForIdle()
        assertTrue("it leads now", playing.title in allTexts())
        val now = strip(home).first()
        assertEquals("Continue watching's card is the title that led before", start.rows!!.first { it.style == RowStyle.Continue }.continueItems.first().title, title(now))
        assertEquals(title(now), focusedTexts().first())
    }

    @Test
    fun `a row with nothing left to give puts the focus on the first card`() {
        val cards = strip(start)
        val at = cards.indexOfFirst { it.row.style == RowStyle.Poster && it.row.items.all { i -> i.kind == ItemKind.Movie } }
        assertTrue("the fakes' strip has a row of movies", at > 0)
        val row = cards[at].row
        toCard(at)
        var marked = home.rows!!
        row.items.forEach { marked = marked.withWatched(WatchTarget.Movie(it.id), watched = true) }
        home = home.copy(rows = marked)
        compose.waitForIdle()
        assertTrue("the row gives no card now", strip(home).none { it.row.id == row.id })
        assertEquals(title(strip(home).first()), focusedTexts().first())
    }

    @Test
    fun `a change while the lead has the focus leaves it there`() {
        val card = strip(start).first()
        home = home.withoutContinue(card.row.continueItems[card.index])
        compose.waitForIdle()
        assertEquals("Resume", focusedTexts().first())
    }

    /** More to watch as the screen picks it, from scratch (the screen's own keeps its cards, which these changes leave in place). */
    private fun strip(home: HomeData): List<MoreToWatch> {
        val lead = homeLead(home.hero, home.rows.orEmpty()).lead!!
        return moreToWatch(lead.title, home.rows.orEmpty(), live = false).cards
    }

    private fun title(card: MoreToWatch): String = when (card.row.style) {
        RowStyle.Continue -> card.row.continueItems[card.index].title
        RowStyle.Episode -> card.row.episodes[card.index].showTitle
        else -> card.row.items[card.index].title
    }

    /** From Resume: ▼ into More to watch, then ▶ to its card at [index]. */
    private fun toCard(index: Int) {
        press(Key.DirectionDown)
        repeat(index) { press(Key.DirectionRight) }
    }

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    private fun focusedTexts(): List<String> =
        compose.onNode(isFocused()).fetchSemanticsNode().config.getOrNull(SemanticsProperties.Text)?.map { it.text }?.filter { it.isNotBlank() }.orEmpty()

    private fun allTexts(): List<String> =
        compose.onRoot(useUnmergedTree = true).fetchSemanticsNode().let { root ->
            buildList {
                fun walk(n: androidx.compose.ui.semantics.SemanticsNode) {
                    n.config.getOrNull(SemanticsProperties.Text)?.forEach { add(it.text) }
                    n.children.forEach(::walk)
                }
                walk(root)
            }
        }
}
