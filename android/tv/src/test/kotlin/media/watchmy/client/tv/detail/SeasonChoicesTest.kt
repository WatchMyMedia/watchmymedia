package media.watchmy.client.tv.detail

import media.watchmy.client.model.SeasonMissing
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** What Hold OK on a season tab offers, and what the hint says it does. */
class SeasonChoicesTest {
    private fun bar(
        number: Int = 1,
        canMark: Boolean = true,
        watched: Boolean = true,
        actions: SeasonMissing? = null,
        shown: Int = number,
        settled: Boolean = true,
    ) = SeasonBar(number, emptyList(), oneSeason = false, showMissing = actions != null, summary = null, canMark = canMark, watched = watched, acting = false, actions = actions, shown = shown, settled = settled)

    @Test fun `the season on screen offers Mark, named for it`() {
        val b = bar()
        assertEquals(listOf(SeasonChoice.Mark), b.choices(1))
        assertEquals("Mark Season 1 unwatched", b.label(SeasonChoice.Mark))
        assertEquals("Mark Season 1 unwatched", b.holdHint(1))
        assertEquals("Mark Season 1 watched", bar(watched = false).label(SeasonChoice.Mark))
    }

    @Test fun `a tab whose season isn't on screen yet offers nothing, since the buttons act on the one on screen`() {
        // Season 2 chosen, Season 1 still on screen until Season 2 is in.
        val b = bar(number = 2, shown = 1, settled = false)
        assertEquals(emptyList<SeasonChoice>(), b.choices(2))
        assertEquals(emptyList<SeasonChoice>(), b.choices(1))
        assertNull(b.holdHint(2))
    }

    @Test fun `another tab than the season on screen offers nothing`() {
        assertEquals(emptyList<SeasonChoice>(), bar(number = 2).choices(1))
    }

    @Test fun `with missing episodes shown, the season's Request, Search now and Monitor follow Mark`() {
        val b = bar(number = 4, watched = false, actions = SeasonMissing(request = true, requested = false, search = true, monitor = true))
        assertEquals(SeasonChoice.entries, b.choices(4))
        assertEquals(listOf("Mark Season 4 watched", "Request season 4", "Search now", "Monitor"), b.choices(4).map(b::label))
        assertEquals("More for Season 4", b.holdHint(4))
    }

    @Test fun `a season with nothing on disk and nothing to ask for offers nothing`() {
        val b = bar(canMark = false, actions = SeasonMissing(request = false, requested = true, search = false, monitor = false))
        assertEquals(emptyList<SeasonChoice>(), b.choices(1))
        assertNull(b.holdHint(1))
    }
}
