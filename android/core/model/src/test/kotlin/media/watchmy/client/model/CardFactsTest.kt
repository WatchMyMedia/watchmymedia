package media.watchmy.client.model

import java.time.LocalDate
import java.time.ZoneId
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class CardFactsTest {
    private val show = BrowseItem(
        ItemKind.Show, 1, 2, "Harbor Lights", 2022, "", emptyList(), null, null, null, null, false, false, null, false, null, 24, null, null,
    )

    @Test fun `a show says how many episodes are left, or that it is watched`() {
        assertEquals("4 episodes left", show.copy(unwatchedCount = 4).episodesLeftLine())
        assertEquals("1 episode left", show.copy(unwatchedCount = 1).episodesLeftLine())
        assertEquals("Watched", show.copy(unwatchedCount = 0).episodesLeftLine())
        assertNull("an older server doesn't count them", show.episodesLeftLine())
        assertEquals("3 seasons", show.copy(seasonCount = 3).showLine())
    }

    @Test fun `a show's card counts the episodes left from two up, and has a bar once started`() {
        fun marks(left: Int, of: Int) = show.copy(unwatchedCount = left, episodeCount = of).cardMarks()
        assertEquals("not started: the count, no bar", CardMarks(left = 8, episodesLeft = 8), marks(8, 8))
        assertEquals("started: both", CardMarks(left = 4, progress = 0.6f, episodesLeft = 4), marks(4, 10))
        assertEquals("one left: the bar only", CardMarks(progress = 15f / 16, episodesLeft = 1), marks(1, 16))
        assertEquals("a show of one episode: neither", CardMarks(episodesLeft = 1), marks(1, 1))
        assertEquals("all watched: the tick only", CardMarks(watched = true, episodesLeft = 0), marks(0, 24))
        val long = marks(142, 210)
        assertEquals("the number as it is, not 99+", 142, long.left)
        assertEquals(68f / 210, long.progress!!, 0.0001f)
        assertEquals("142 episodes left", long.spoken)
        assertEquals("Watched", marks(0, 24).spoken)
        assertEquals("TalkBack hears one left, though no count is drawn", "1 episode left", marks(1, 1).spoken)
        assertEquals("1 episode left", marks(1, 16).spoken)
    }

    @Test fun `a show with no episode files has no tick, and says nothing`() {
        // The server's count for a show with no files: none left, and the show not watched.
        val empty = show.copy(unwatchedCount = 0, episodeCount = 0, watched = false).cardMarks()
        assertEquals(CardMarks(), empty)
        assertNull(empty.spoken)
    }

    @Test fun `a movie's card has no count, and an older server's show neither count nor bar`() {
        val movie = show.copy(kind = ItemKind.Movie, episodeCount = null, progress = 0.4f)
        assertEquals("a movie: its place in it, no count", CardMarks(progress = 0.4f), movie.cardMarks())
        assertEquals(CardMarks(watched = true), movie.copy(progress = null, watched = true).cardMarks())
        assertEquals("no unwatchedCount: neither", CardMarks(), show.copy(progress = 0.5f).cardMarks())
        assertEquals("its tick stays", CardMarks(watched = true), show.copy(watched = true).cardMarks())
    }

    @Test fun `the next episode reads as a day within the week, else a date`() {
        val monday = LocalDate.of(2026, 11, 23)
        assertEquals("New episode today", nextEpisodeLine("2026-11-23", monday))
        assertEquals("New episode tomorrow", nextEpisodeLine("2026-11-24", monday))
        assertEquals("New episode Thursday", nextEpisodeLine("2026-11-26", monday))
        assertEquals("New episode Dec 3", nextEpisodeLine("2026-12-03", monday))
        assertNull("a date gone by says nothing", nextEpisodeLine("2026-11-20", monday))
        assertNull(nextEpisodeLine(null, monday))
    }

    @Test fun `a watched date says when, and nothing until it is watched`() {
        val today = LocalDate.of(2026, 11, 23)
        fun at(date: LocalDate) = date.atStartOfDay(ZoneId.systemDefault()).toInstant().toEpochMilli() + 3_600_000
        assertEquals("Watched today", WatchProgress(0, 1, true, at(today)).watchedLine(today))
        assertEquals("Watched yesterday", WatchProgress(0, 1, true, at(today.minusDays(1))).watchedLine(today))
        assertEquals("Watched Nov 12", WatchProgress(0, 1, true, at(LocalDate.of(2026, 11, 12))).watchedLine(today))
        assertEquals("Watched Dec 30, 2025", WatchProgress(0, 1, true, at(LocalDate.of(2025, 12, 30))).watchedLine(today))
        assertNull(WatchProgress(10, 100, false, at(today)).watchedLine(today))
        assertNull("a server that doesn't say when", WatchProgress(0, 1, true).watchedLine(today))
    }

    @Test fun `room for recordings is what is free past the reserve, at the rate recordings took`() {
        val hour = 3_600_000L
        val kept = LiveRecording("a", "News", "c", "7.1", "Meadow", 0, 2 * hour, "done", bytes = 8_000_000_000, startedAtMs = 0, endedAtMs = 2 * hour)
        // 4 GB an hour; 600 GB free past a 40 GB reserve is 140 hours.
        assertEquals("Room for about 140 more hours", recordingRoomLine(RecordingPage(listOf(kept), freeBytes = 600_000_000_000, reserveBytes = 40_000_000_000)))
        assertEquals("Room for about 3 more hours", recordingRoomLine(RecordingPage(listOf(kept), freeBytes = 52_000_000_000, reserveBytes = 40_000_000_000)))
        assertEquals("No room for more recordings", recordingRoomLine(RecordingPage(listOf(kept), freeBytes = 30_000_000_000, reserveBytes = 40_000_000_000)))
        // Nothing recorded yet: a broadcast channel's 6 GB an hour.
        assertEquals("Room for about 10 more hours", recordingRoomLine(RecordingPage(freeBytes = 100_000_000_000, reserveBytes = 40_000_000_000)))
        assertNull("an older server says nothing of a reserve", recordingRoomLine(RecordingPage(listOf(kept), freeBytes = 600_000_000_000)))
    }
}
