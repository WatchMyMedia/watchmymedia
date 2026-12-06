package media.watchmy.client.model

import org.junit.Assert.assertEquals
import org.junit.Test

/** The words over a title's panel (the TV's and the tablet's): they follow the row, whichever format it is drawn in. */
class CardKickerTest {
    private val film = BrowseItem(ItemKind.Movie, 5, 1, "Quiet Hours", 2026, "", emptyList(), null, null, null, null, false, false, null, false, null, null, 98, "2026-10-17")
    private val show = BrowseItem(ItemKind.Show, 6, 2, "Harbor Lights", 2024, "", emptyList(), null, null, null, null, false, true, "S03 E07 · added today", false, null, 30, null, null)

    private fun ScreenRow.kicker(index: Int = 0) = cardPanelAt(index, emptyList(), 0, LiveClockFormat())?.kicker

    @Test
    fun `a row of releases says when each came out, as posters or wide cards`() {
        for (style in listOf(RowStyle.Poster, RowStyle.Wide)) {
            val row = ScreenRow(RowIds.RECENTLY_RELEASED, style, "Movies · Recently released", items = listOf(film, film.copy(releaseDate = null)), typeFirst = true)
            assertEquals("Released Oct 17, 2026", row.kicker(0))
            assertEquals("no date: what the row is", "Recently released", row.kicker(1))
        }
    }

    @Test
    fun `a list's titles say their place on the list, as posters or wide cards`() {
        for (style in listOf(RowStyle.Poster, RowStyle.Wide)) {
            val row = ScreenRow("list:7", style, "Movies · Top rated", subtitle = "18 of 50 · From TMDB", items = listOf(film, show), listId = 7, typeFirst = true)
            assertEquals("#2 on the list", row.kicker(1))
        }
    }

    @Test
    fun `any other row says what it is with the card's own line`() {
        val wide = ScreenRow(RowIds.RECENTLY_ADDED_SHOWS, RowStyle.Wide, "TV Shows · Recently added", items = listOf(show, film), typeFirst = true)
        assertEquals("Recently added · S03 E07 · added today", wide.kicker(0))
        assertEquals("a wide row isn't a row of releases", "Recently added · 2026", wide.kicker(1))
        val older = ScreenRow(RowIds.RECENTLY_ADDED_SHOWS, RowStyle.Poster, "Recently added · TV Shows", items = listOf(show))
        assertEquals("an older server's title", "Recently added · S03 E07 · added today", older.kicker(0))
    }
}
