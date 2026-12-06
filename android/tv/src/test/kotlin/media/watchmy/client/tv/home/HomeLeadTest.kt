package media.watchmy.client.tv.home

import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.ItemKind
import media.watchmy.client.model.LiveClockFormat
import media.watchmy.client.model.moreToWatch
import media.watchmy.client.model.Hero
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.ScreenRow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.ZoneOffset
import java.util.Locale

/** What Home leads with, the rows that follow it, and More to watch under it. */
class HomeLeadTest {
    private fun item(id: Long) = ContinueItem(
        ContinueItem.Kind.Movie, "Film $id", null, null, null, null, fileId = id, movieId = id, showId = null, episodeId = null,
        season = null, episode = null, positionMs = 600_000, durationMs = 6_000_000,
    )

    private fun film(id: Long) = BrowseItem(ItemKind.Movie, id, 1, "Film $id", 2025, "", emptyList(), null, null, null, null, false, false, null, false, null, null, 112, null)

    private val hero = Hero(Hero.Kind.Movie, "Recently added", "The Salt Road", "2025 · 1 h 52 min", "", null, null, null, 9, null, 90)
    private val added = ScreenRow("added", RowStyle.Wide, "Recently added")

    @Test
    fun `the title most likely to be resumed leads, and Continue watching keeps the rest where it is`() {
        val cw = ScreenRow("cw", RowStyle.Continue, "Continue watching", continueItems = listOf(item(1), item(2), item(3)))
        val (lead, rows) = homeLead(hero, listOf(added, cw))
        assertEquals(HomeLead.Resume(item(1)), lead)
        assertEquals(listOf("added", "cw"), rows.map { it.id })
        assertEquals(listOf(2L, 3L), rows[1].continueItems.map { it.fileId })
        assertEquals(LEAD_RESUME, lead?.key)
    }

    @Test
    fun `Continue watching goes when the title on the card was its only one`() {
        val cw = ScreenRow("cw", RowStyle.Continue, "Continue watching", continueItems = listOf(item(1)))
        val (lead, rows) = homeLead(hero, listOf(cw, added))
        assertEquals(HomeLead.Resume(item(1)), lead)
        assertEquals(listOf("added"), rows.map { it.id })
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

    @Test
    fun `More to watch under the lead starts with Continue watching's next title, and leaves the lead out`() {
        val cw = ScreenRow("cw", RowStyle.Continue, "Continue watching", continueItems = listOf(item(1), item(2)))
        val again = ScreenRow("again", RowStyle.Continue, "Watch again", continueItems = listOf(item(1), item(3)))
        val home = listOf(cw, again)
        // It picks from Home's rows as they came, the lead still first in its own; the lead's title is passed over.
        val lead = homeLead(hero, home).lead!!
        val cards = moreToWatch(lead.title, home, live = false).cards
        assertEquals(listOf("cw" to 1, "again" to 1), cards.map { it.row.id to it.index })
        assertEquals(2L, cards[0].row.continueItems[cards[0].index].fileId)
        assertEquals("strip:cw:cw:2", cards[0].focusKey)
    }

    @Test
    fun `under the server's pick, its title is left out too`() {
        val films = ScreenRow("films", RowStyle.Wide, "Recently released", items = listOf(film(9), film(10)))
        val (lead, rows) = homeLead(hero, listOf(films))
        assertEquals(listOf(1), moreToWatch(lead!!.title, rows, live = false).cards.map { it.index })
    }

    @Test
    fun `with nothing in progress the server's pick leads, and without one Home opens on its rows`() {
        val (lead, rows) = homeLead(hero, listOf(added))
        assertEquals(HomeLead.Pick(hero), lead)
        assertEquals("hero:play", lead?.key)
        assertEquals(listOf(added), rows)

        val (none, same) = homeLead(null, listOf(added))
        assertNull(none)
        assertEquals(listOf(added), same)
    }
}
