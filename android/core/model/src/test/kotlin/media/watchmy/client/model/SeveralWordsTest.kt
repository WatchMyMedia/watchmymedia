package media.watchmy.client.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** The words of acting on several titles, as people read them. */
class SeveralWordsTest {
    @Test
    fun `mark watched up to here says how many it marks`() {
        assertEquals("This episode and the 15 before it", SeveralWords.upToHereLine(16))
        assertEquals("This episode and the one before it", SeveralWords.upToHereLine(2))
        assertEquals("This episode", SeveralWords.upToHereLine(1))
        assertEquals("Mark 16 episodes watched?", SeveralWords.upToHereQuestion(16))
        assertEquals("All of Season 1, and Season 2 up to Episode 6. Specials aren’t marked.", SeveralWords.upToHereCovers(2, 6))
        assertEquals("Season 1 up to Episode 4. Specials aren’t marked.", SeveralWords.upToHereCovers(1, 4))
        assertEquals("All of Seasons 1 to 4, and Season 5 up to Episode 2. Specials aren’t marked.", SeveralWords.upToHereCovers(5, 2))
        val marked = MarkedSeveral(movies = 0, shows = 0, episodes = 16, changed = 16, skipped = 0, undo = "u")
        assertEquals("16 episodes marked watched, up to S2 E6", SeveralWords.markedUpTo(marked, 2, 6))
        assertEquals("16 episodes marked watched", SeveralWords.marked(marked, watched = true))
    }

    @Test
    fun `titles are counted by kind`() {
        assertEquals("9 movies", SeveralWords.titlesWord(9, 0, 0))
        assertEquals("1 movie and 2 shows", SeveralWords.titlesWord(1, 2, 0))
        assertEquals("1 movie, 2 shows and 3 episodes", SeveralWords.titlesWord(1, 2, 3))
    }

    @Test
    fun `a watchlist says what went on and what didn't fit`() {
        val list = Watchlist(id = 4, name = "Weekend", titles = 500, inLibrary = 400, removeWatched = true)
        assertEquals("Added 9 to Weekend.", SeveralWords.saved(SavedSeveral(9, 0, 0, 0, list)))
        assertEquals("Added 7 to Weekend. 2 already there.", SeveralWords.saved(SavedSeveral(7, 2, 0, 0, list)))
        assertEquals("Added 3 to Weekend. 6 didn’t fit: a watchlist holds 500.", SeveralWords.saved(SavedSeveral(3, 0, 6, 0, list)))
        assertEquals("Already on Weekend.", SeveralWords.saved(SavedSeveral(0, 4, 0, 0, list)))
    }

    private fun app(name: String, kind: BulkDeleteApp.Kind, titles: Int, files: Int, gb: Double, bin: String?, days: Int = 7) =
        BulkDeleteApp(name, kind, titles, files, (gb * 1024 * 1024 * 1024).toLong(), bin, days, 0, null)

    private fun plan(movies: Int = 0, episodes: Int = 0, apps: List<BulkDeleteApp>, other: List<BulkOtherEpisode> = emptyList(), kept: List<BulkKeptTitle> = emptyList(), seerr: String? = "Seerr") =
        BulkDeletePlan(
            movies = movies, shows = 0, episodes = episodes, recordings = 0, skipped = 0,
            files = apps.sumOf { it.files }, sizeBytes = apps.sumOf { it.sizeBytes }, apps = apps, recordedFiles = 0,
            trailers = 0, otherEpisodes = other, kept = kept, seerr = seerr, running = false, titles = if (episodes > 0) 1 else movies,
        )

    @Test
    fun `the delete dialog for episodes reads as drawn`() {
        val sonarr = app("Sonarr", BulkDeleteApp.Kind.Sonarr, 1, 14, 31.4, "/data/recycle")
        val p = plan(episodes = 14, apps = listOf(sonarr), other = listOf(BulkOtherEpisode(3, "Harbor Lights", 2, 7)))
        assertEquals("Delete 14 episodes of Harbor Lights?", BulkDeleteWords.title(p, "Harbor Lights"))
        assertEquals("14 files · 31.4 GB", BulkDeleteWords.files(p))
        assertEquals(
            "Sonarr deletes the 14 files and stops monitoring the episodes, so they aren’t downloaded again. They go to Sonarr’s recycling bin (/data/recycle), which is emptied after 7 days.",
            BulkDeleteWords.appDoes(sonarr, p, keep = false),
        )
        assertEquals("One file also holds Season 2 Episode 7, which isn’t selected. It goes too.", BulkDeleteWords.otherEpisodes(p))
        assertEquals(
            "Seerr is told once for the show: it clears its record of the show and rebuilds it from Sonarr, which loses its request history for the show.",
            BulkDeleteWords.seerr(p),
        )
        assertEquals("Delete 14 episodes", BulkDeleteWords.button(p))
        assertEquals(listOf("Season 1 · Episodes 1–8", "Season 2 · Episodes 1–6"), BulkDeleteWords.episodeRuns((1..8).map { 1 to it } + (1..6).map { 2 to it }))
        assertEquals(listOf("Season 3 · Episodes 1, 3–4 and 9"), BulkDeleteWords.episodeRuns(listOf(3 to 4, 3 to 1, 3 to 9, 3 to 3)))
    }

    @Test
    fun `the delete dialog for movies reads as drawn`() {
        val radarr = app("Radarr", BulkDeleteApp.Kind.Radarr, 7, 7, 45.6, "/data/recycle")
        val uhd = app("Radarr 4K", BulkDeleteApp.Kind.Radarr, 2, 2, 15.6, null)
        val p = plan(movies = 9, apps = listOf(radarr, uhd))
        assertEquals("Delete 9 movies?", BulkDeleteWords.title(p))
        assertEquals("7 movies · 45.6 GB", BulkDeleteWords.appLine(radarr))
        assertEquals("Radarr deletes the 7 movies’ folders. They go to Radarr’s recycling bin (/data/recycle), which is emptied after 7 days.", BulkDeleteWords.appDoes(radarr, p, keep = false))
        assertEquals("Radarr deletes the 7 files. They go to Radarr’s recycling bin (/data/recycle), which is emptied after 7 days.", BulkDeleteWords.appDoes(radarr, p, keep = true))
        assertEquals("Radarr 4K deletes them for good: it has no recycling bin set.", BulkDeleteWords.appDoes(uhd, p, keep = false))
        val oneUhd = app("Radarr 4K", BulkDeleteApp.Kind.Radarr, 1, 1, 12.1, null)
        val oneRadarr = app("Radarr", BulkDeleteApp.Kind.Radarr, 1, 1, 6.1, "/data/recycle")
        assertEquals("Radarr 4K deletes it for good: it has no recycling bin set.", BulkDeleteWords.appDoes(oneUhd, p, keep = false))
        assertEquals("Radarr deletes the movie’s folder. It goes to Radarr’s recycling bin (/data/recycle), which is emptied after 7 days.", BulkDeleteWords.appDoes(oneRadarr, p, keep = false))
        assertEquals("Seerr is told too, so it stops showing the movies as available and they can be requested again.", BulkDeleteWords.seerr(p))
        assertEquals("In Radarr", BulkDeleteWords.keepHeading(p.apps))
        assertEquals("Remove from Radarr", BulkDeleteWords.removeFrom(p.apps))
        assertEquals("Keep in Radarr, unmonitored", BulkDeleteWords.keepIn(p.apps))
        val stays = p.copy(kept = List(3) { BulkKeptTitle("Kept $it", it.toLong(), null) })
        assertEquals("3 of the 12 aren’t managed by Radarr or Sonarr, so they stay.", BulkDeleteWords.kept(stays, 12))
        assertNull(BulkDeleteWords.kept(p, 9))
    }

    @Test
    fun `the run's line`() {
        val run = BulkDeleteRun("r", BulkDeleteRun.State.Running, titles = 14, done = 6, movies = 14, shows = 0, episodes = 0, recordings = 0, files = 6, sizeBytes = 0, failed = 0, kept = 0)
        assertEquals("Deleting 6 of 14…", BulkDeleteWords.running(run))
        val one = run.copy(titles = 1, done = 0, movies = 0, shows = 0, episodes = 14)
        assertEquals("Deleting 14 episodes…", BulkDeleteWords.running(one))
        assertEquals("Deleting…", BulkDeleteWords.running(one.copy(episodes = 0)))
        val done = one.copy(state = BulkDeleteRun.State.Finished, done = 1, files = 14, sizeBytes = (31.4 * 1024 * 1024 * 1024).toLong())
        assertEquals("Deleted 14 episodes, 31.4 GB.", BulkDeleteWords.finished(done))
    }
}
