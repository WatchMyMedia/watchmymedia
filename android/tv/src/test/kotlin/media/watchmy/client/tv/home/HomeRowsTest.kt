package media.watchmy.client.tv.home

import androidx.compose.ui.unit.dp
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.Hero
import media.watchmy.client.model.ItemKind
import media.watchmy.client.model.LibraryTotals
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LiveClockFormat
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.ScreenRow
import media.watchmy.client.model.cardKey
import media.watchmy.client.model.drawn
import media.watchmy.client.tv.components.RemoteKey
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.ZoneOffset
import java.util.Locale

/** Home as rows: which row it opens on, what shows under the focused row, where each row sits, and Back. */
class HomeRowsTest {
    private fun item(id: Long) = ContinueItem(
        ContinueItem.Kind.Movie, "Film $id", null, null, null, null, fileId = id, movieId = id, showId = null, episodeId = null,
        season = null, episode = null, positionMs = 600_000, durationMs = 6_000_000,
    )

    private fun film(id: Long) = BrowseItem(ItemKind.Movie, id, 1, "Film $id", 2025, "", emptyList(), null, null, null, null, false, false, null, false, null, null, 112, null)

    private val cw = ScreenRow("cw", RowStyle.Continue, "Continue watching", continueItems = listOf(item(1), item(2)))
    private val shows = ScreenRow("shows", RowStyle.Poster, "TV Shows · Recently added", items = listOf(film(5), film(6)))
    private val movies = ScreenRow("movies", RowStyle.Wide, "Movies · Recently added", items = listOf(film(7)))
    private val live = ScreenRow("live", RowStyle.Live, "Live TV")
    private val channel = LiveChannel("c1", "s1", "2.1", "Harbour")

    private fun home(vararg rows: ScreenRow) = HomeData(null, emptyList(), emptyList(), emptyList(), emptyList(), emptyList(), LibraryTotals(0, 0, 0, 0, 0), null, null, null, rows = rows.toList())

    @Test
    fun `Home opens on the person's first row, on its first card`() {
        val home = home(cw, shows, movies)
        val pages = homePages(home.rows!!.drawn(live = false))
        assertEquals(HomePage.Row(cw), pages.first())
        assertEquals("cw:1", home.arrangedFirstFocusKey(emptyList()))
    }

    @Test
    fun `with nothing in progress Home opens on the first row there is`() {
        val home = home(cw.copy(continueItems = emptyList()), shows, movies)
        val pages = homePages(home.rows!!.drawn(live = false))
        assertEquals(HomePage.Row(shows), pages.first())
        assertEquals(shows.cardKey(), home.arrangedFirstFocusKey(emptyList()))
    }

    @Test
    fun `rows with nothing in them are not drawn, Live TV without a channel among them`() {
        val empty = ScreenRow("followed", RowStyle.Episode, "New from shows you follow")
        val rows = listOf(cw, empty, live, shows).drawn(live = false)
        assertEquals(listOf(HomePage.Row(cw), HomePage.Row(shows), HomePage.End), homePages(rows))
        assertEquals(listOf(cw, live, shows), listOf(cw, empty, live, shows).drawn(live = true))
        assertEquals("live:c1", home(live, shows).arrangedFirstFocusKey(listOf(channel)))
    }

    @Test
    fun `under the focused row is the next row's slice, under the last the end's line, under the end nothing`() {
        val pages = homePages(listOf(cw, shows, movies))
        assertEquals(UnderRow.Slice(shows), pages.under(0))
        assertEquals(UnderRow.Slice(movies), pages.under(1))
        assertEquals(UnderRow.EndLine, pages.under(2))
        assertEquals(UnderRow.Nothing, pages.under(3))
        assertEquals("one row only: the end's line under it", UnderRow.EndLine, homePages(listOf(movies)).under(0))
    }

    @Test
    fun `a focused row ends at one height, so the next row's name never moves`() {
        val pages = homePages(listOf(cw, shows, movies, live))
        // Wide cards' name at 548, posters' higher at 452, and the next row's name at 944 under either.
        assertEquals(548.dp, nameTop(pages, 0, current = 0))
        assertEquals(944.dp, nameTop(pages, 1, current = 0))
        assertEquals(452.dp, nameTop(pages, 1, current = 1))
        assertEquals(944.dp, nameTop(pages, 2, current = 1))
        assertEquals(548.dp, nameTop(pages, 2, current = 2))
        assertEquals(944.dp, nameTop(pages, 3, current = 2))
        assertEquals("On now as a wide row", 548.dp, nameTop(pages, 3, current = 3))
        // The end moves nothing: the last row stays where it was while the end fades in over it.
        assertEquals(548.dp, nameTop(pages, 3, current = 4))
    }

    @Test
    fun `Back goes to the first row's first card from anywhere else, then leaves`() {
        assertEquals(HomeBack.Leave, homeBack(page = 0, card = 0))
        assertEquals("a later card of the first row", HomeBack.FirstCard, homeBack(page = 0, card = 3))
        assertEquals("a later row", HomeBack.FirstCard, homeBack(page = 2, card = 0))
        assertEquals("the end", HomeBack.FirstCard, homeBack(page = 4, card = 0))
    }

    @Test
    fun `a row that goes while it shows hands over to the row that moves up into its place`() {
        val before = homePages(listOf(cw, shows, movies)).map { it.key }
        val after = homePages(listOf(shows, movies)).map { it.key }
        assertEquals("the same row where it still is", 1, homePageAt(after, before[2], 2))
        assertEquals("Continue watching gone: the next row", 0, homePageAt(after, before[0], 0))
        assertEquals("the last row gone: the end", 2, homePageAt(homePages(listOf(cw, shows)).map { it.key }, before[2], 2))
        assertEquals("nothing shown yet: the first", 0, homePageAt(after, null, 0))
    }

    @Test
    fun `the keys line says what OK and Hold OK do on Continue watching`() {
        val episode = ContinueItem(
            ContinueItem.Kind.Episode, "Saltmarsh", "S02E04 Drift", null, null, null, fileId = 1, movieId = null, showId = 2, episodeId = 3,
            season = 2, episode = 4, positionMs = 600_000, durationMs = 3_000_000,
        )
        assertEquals(listOf(RemoteKey.Ok to "Resume", RemoteKey.HoldOk to "Go to the episode, or remove it from this row"), continueKeys(episode, canRemove = true).map { it.key to it.does })
        assertEquals("Go to the show, or remove it from this row", continueKeys(episode.copy(next = true, positionMs = 0), canRemove = true)[1].does)
        assertEquals("Play", continueKeys(episode.copy(next = true, positionMs = 0), canRemove = true)[0].does)
        assertEquals("Go to the movie, or remove it from this row", continueKeys(item(1), canRemove = true)[1].does)
        assertEquals("an older server can't remove it", "Go to the movie", continueKeys(item(1), canRemove = false)[1].does)
    }

    @Test
    fun `the keys line shows on On now's channels and Continue watching, not on Live TV without listings`() {
        val channels = listOf(channel)
        assertEquals(LiveKeys, homeKeys(live, 0, channels, listings = true, canRemove = true))
        assertEquals("the Full guide card opens a page", emptyList<Any>(), homeKeys(live, 1, channels, listings = true, canRemove = true))
        assertEquals("Watch a channel: no listings, nothing to record", emptyList<Any>(), homeKeys(live, 0, channels, listings = false, canRemove = true))
        assertEquals("Resume", homeKeys(cw, 0, channels, listings = true, canRemove = true).first().does)
        assertEquals("OK opens the page", emptyList<Any>(), homeKeys(shows, 0, channels, listings = true, canRemove = true))
    }

    @Test
    fun `with no row to draw Home is empty, whatever the hero`() {
        val hero = Hero(Hero.Kind.Movie, "New · Movies", "Film 9", "2025", "", null, null, null, 9, null, 9)
        val emptyRows = home(cw.copy(continueItems = emptyList()), shows.copy(items = emptyList()), live).copy(hero = hero)
        assertTrue("a hero, but no rows", emptyRows.nothingToDraw(emptyList()))
        assertFalse("Live TV's row, with a channel to watch", emptyRows.nothingToDraw(listOf(channel)))
        assertFalse(home(cw).copy(hero = hero).nothingToDraw(emptyList()))
        assertFalse("an older server's fixed Home shows its hero", emptyRows.copy(rows = null).nothingToDraw(emptyList()))
    }

    @Test
    fun `the card names the episode once, whichever way the code is written`() {
        assertEquals("Open Late", episodeName("S02E01 Open Late"))
        assertEquals("Drift", episodeName("S02 E04 · Drift"))
        assertEquals("The Long Dark", episodeName("The Long Dark"))
        assertNull(episodeName("S02E01"))
        assertNull(episodeName(null))
    }

    @Test
    fun `the card says an untitled episode's number once`() {
        val format = LiveClockFormat(ZoneOffset.UTC, twentyFourHour = false, locale = Locale.US)
        val episode = ContinueItem(
            ContinueItem.Kind.Episode, "Saltmarsh", "S03E03 Episode 3", null, null, null, fileId = 1, movieId = null, showId = 2, episodeId = 3,
            season = 3, episode = 3, positionMs = 600_000, durationMs = 3_000_000,
        )
        assertEquals("S03 E03", continueFocus(episode, 0, format).episode)
        assertEquals("S03 E03 · Open Late", continueFocus(episode.copy(subtitle = "S03E03 Open Late"), 0, format).episode)
    }

    @Test
    fun `the next episode of a show says Next, its length and when it would end, with no progress`() {
        val format = LiveClockFormat(ZoneOffset.UTC, twentyFourHour = false, locale = Locale.US)
        val next = ContinueItem(
            ContinueItem.Kind.Episode, "Harbor Lights", "S03E04 The Breakwater", null, null, null, fileId = 1, movieId = null, showId = 2, episodeId = 3,
            season = 3, episode = 4, positionMs = 0, durationMs = 42 * 60_000L, next = true,
        )
        val focus = continueFocus(next, 0, format)
        assertEquals("Continue watching · Next", focus.kicker)
        assertEquals("S03 E04 · The Breakwater", focus.episode)
        assertEquals(listOf("42 min", "ends 12:42 AM"), focus.facts.map { it.text })
        assertNull("not started: no bar", focus.progress)
        assertNull(focus.progressLabel)
        assertEquals("Continue watching · New", continueFocus(next.copy(isNew = true), 0, format).kicker)
        assertEquals("no length, no end", emptyList<String>(), continueFocus(next.copy(durationMs = 0), 0, format).facts.map { it.text })
        val partway = continueFocus(next.copy(next = false, positionMs = 21 * 60_000L), 0, format)
        assertEquals("Continue watching", partway.kicker)
        assertEquals(0.5f, partway.progress)
    }
}
