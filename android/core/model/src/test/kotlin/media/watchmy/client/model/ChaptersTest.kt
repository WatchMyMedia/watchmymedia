package media.watchmy.client.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ChaptersTest {
    private val chapters = listOf(
        Chapter(0, "Previously"),
        Chapter(105_000, "The storm warning"),
        Chapter(545_000),
        Chapter(1_060_000, "The lighthouse"),
    )

    @Test
    fun `chapters are put in order, kept inside the file, one a start, and blank names are none`() {
        val raw = listOf(
            Chapter(545_000, "  "),
            Chapter(0, "Previously"),
            Chapter(105_000),
            Chapter(105_000, " The storm warning "),
            Chapter(-5, "Before"),
            Chapter(3_000_000, "Past the end"),
        )
        assertEquals(listOf(Chapter(0, "Previously"), Chapter(105_000, "The storm warning"), Chapter(545_000, null)), chaptersOf(raw, 3_000_000))
        // Without a length yet, nothing is cut at the end.
        assertEquals(4, chaptersOf(raw, 0).size)
    }

    @Test
    fun `a file with one chapter has none to show`() {
        assertEquals(emptyList<Chapter>(), chaptersOf(listOf(Chapter(0, "Only")), 60_000))
        assertEquals(emptyList<Chapter>(), chaptersOf(listOf(Chapter(0, "Only"), Chapter(0, "Again")), 60_000))
        assertEquals(emptyList<Chapter>(), chaptersOf(emptyList(), 60_000))
    }

    @Test
    fun `the chapter at a position is the last to start at or before it`() {
        assertEquals(0, chapters.indexAt(0))
        assertEquals(0, chapters.indexAt(104_999))
        assertEquals(1, chapters.indexAt(105_000))
        assertEquals(3, chapters.indexAt(2_000_000))
        assertEquals(-1, listOf(Chapter(10_000), Chapter(20_000)).indexAt(5_000))
        assertEquals(545_000L, chapters.endOf(1, 3_000_000))
        assertEquals(3_000_000L, chapters.endOf(3, 3_000_000))
    }

    @Test
    fun `the marks are every start but one at the very beginning`() {
        assertEquals(listOf(105_000L, 545_000L, 1_060_000L), chapters.markStarts())
        assertEquals(listOf(10_000L, 20_000L), listOf(Chapter(10_000), Chapter(20_000)).markStarts())
    }

    @Test
    fun `TalkBack hears the chapter after the time, with its name when it has one`() {
        assertEquals(", chapter 4 of 4, The lighthouse", chapterDescription(chapters, 1_390_000))
        assertEquals(", chapter 3 of 4", chapterDescription(chapters, 600_000))
        assertEquals("", chapterDescription(emptyList(), 600_000))
    }

    @Test
    fun `a held seek stops at the first start it passes or lands on, never the one it is at`() {
        assertEquals(105_000L, chapters.stopBetween(100_000, 110_000))
        assertEquals(105_000L, chapters.stopBetween(95_000, 105_000))
        // Two in one step: the nearer first.
        assertEquals(545_000L, chapters.stopBetween(500_000, 1_100_000))
        // Moving on from a stop.
        assertNull(chapters.stopBetween(105_000, 115_000))
        // Back: the start of the chapter playing first, then the one before it.
        assertEquals(1_060_000L, chapters.stopBetween(1_065_000, 1_055_000))
        assertEquals(545_000L, chapters.stopBetween(1_060_000, 500_000))
        assertNull(chapters.stopBetween(1_060_000, 1_060_000))
        // The very beginning is not a stop: a seek back ends there anyway.
        assertNull(chapters.stopBetween(5_000, 0))
        assertNull(emptyList<Chapter>().stopBetween(0, 10_000))
    }
}
