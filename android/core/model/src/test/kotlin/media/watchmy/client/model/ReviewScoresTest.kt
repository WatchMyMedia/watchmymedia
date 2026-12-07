package media.watchmy.client.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ReviewScoresTest {
    private val rt = ReviewScore("tomatoes", "RT", "92%", "Rotten Tomatoes, 92 percent")
    private val audience = ReviewScore("popcorn", "RT Audience", "88%", "Rotten Tomatoes audience, 88 percent")
    private val imdb = ReviewScore("imdb", "IMDb", "7.8", "IMDb, 7.8 out of 10")
    private val metacritic = ReviewScore("metacritic", "Metacritic", "73", "Metacritic, 73 out of 100")
    private val letterboxd = ReviewScore("letterboxd", "Letterboxd", "4.1", "Letterboxd, 4.1 out of 5")

    /** The line as it reads, each score whole: the way the screens draw it, a plain space where it may wrap. */
    private fun ScoresLine.words() = scores.joinToString(" ") { "${it.label} ${it.display}" + if (it.dot) " ·" else "" }

    @Test
    fun `the line joins the server's words in its order, a dot after every score but the last`() {
        val line = scoresLine(listOf(rt, audience, imdb, metacritic))!!
        assertEquals("RT 92% · RT Audience 88% · IMDb 7.8 · Metacritic 73", line.words())
        assertEquals(listOf(true, true, true, false), line.scores.map { it.dot })
        assertEquals("the admin's order, not a ranking", "IMDb 7.8 · RT 92%", scoresLine(listOf(imdb, rt))!!.words())
    }

    @Test
    fun `a score is drawn whole with its dot, so a line that wraps ends on a dot and never splits a score`() {
        val five = scoresLine(listOf(rt, audience, imdb, metacritic, letterboxd))!!
        assertEquals(
            listOf(
                ScoresLine.Score("RT", "92%", dot = true),
                ScoresLine.Score("RT Audience", "88%", dot = true),
                ScoresLine.Score("IMDb", "7.8", dot = true),
                ScoresLine.Score("Metacritic", "73", dot = true),
                ScoresLine.Score("Letterboxd", "4.1", dot = false),
            ),
            five.scores,
        )
        assertEquals("one score has no dot", listOf(ScoresLine.Score("IMDb", "7.8", dot = false)), scoresLine(listOf(imdb))!!.scores)
    }

    @Test
    fun `scales stay as the server words them`() {
        val ebert = ReviewScore("rogerebert", "Roger Ebert", "3.5/4", "Roger Ebert, 3.5 out of 4")
        val later = ReviewScore("someday", "Someday", "B+", "Someday, B plus")
        assertEquals("Roger Ebert 3.5/4 · Someday B+", scoresLine(listOf(ebert, later))!!.words())
    }

    @Test
    fun `TalkBack hears each source by its full name, in the line's order`() {
        assertEquals(
            "Rotten Tomatoes, 92 percent; Rotten Tomatoes audience, 88 percent; IMDb, 7.8 out of 10",
            scoresLine(listOf(rt, audience, imdb))!!.spoken,
        )
    }

    @Test
    fun `no scores is no line, and TMDB's star stays in the facts only then`() {
        assertNull(scoresLine(emptyList()))
        assertEquals("7.8", formatRating(7.84, emptyList()))
        assertNull("the scores take the star's place", formatRating(7.84, listOf(imdb)))
        assertNull(formatRating(null, emptyList()))
    }

    @Test
    fun `a page's star is TMDB's score in the server's words, else its rating as before, and none beside review scores`() {
        val tmdb = ReviewScore("tmdb", "TMDB", "7.8", "The Movie Database, 7.8 out of 10")
        assertEquals(TmdbStar("7.8", "The Movie Database, 7.8 out of 10"), tmdbStar(tmdb, 7.84, emptyList()))
        assertEquals("the server's words, not the app's rounding", "7.8", tmdbStar(tmdb, 7.75, emptyList())?.display)
        assertEquals("a server before review scores: the rating, read as the star always was", TmdbStar("7.8", null), tmdbStar(null, 7.84, emptyList()))
        assertNull("neither", tmdbStar(null, null, emptyList()))
        assertNull("a rating of 0 is none", tmdbStar(null, 0.0, emptyList()))
        assertNull("the scores take the star's place", tmdbStar(tmdb, 7.84, listOf(imdb)))
        assertNull("MDBList's TMDB score, when an admin chose it, is in the line", tmdbStar(tmdb, 7.84, listOf(tmdb.copy(display = "7.7"))))
    }

    @Test
    fun `a Home panel shows one score, the lead review score in place of TMDB's star`() {
        fun row(lead: ReviewScore?) = ScreenRow(
            RowIds.RECENTLY_ADDED_MOVIES,
            RowStyle.Poster,
            "Recently added · Movies",
            items = listOf(BrowseItem(ItemKind.Movie, 5, 1, "Dead Reckoning Bay", 2026, "", listOf("Thriller"), 7.8, null, null, "4K", true, false, null, false, null, null, 112, null, leadRating = lead)),
        )
        val led = row(rt).cardPanelAt(0, emptyList(), 0, LiveClockFormat())!!
        assertEquals(listOf(ScoresLine.Score("RT", "92%", dot = false)), led.lead?.scores)
        assertNull(led.rating)

        val starred = row(null).cardPanelAt(0, emptyList(), 0, LiveClockFormat())!!
        assertNull(starred.lead)
        assertEquals("7.8", starred.rating)
    }
}
