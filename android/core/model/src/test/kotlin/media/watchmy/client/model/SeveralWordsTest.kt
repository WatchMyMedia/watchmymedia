package media.watchmy.client.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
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

    private fun app(name: String, kind: BulkDeleteApp.Kind, titles: Int, files: Int, gb: Double, bin: String?, days: Int = 7, unreachable: Int = 0, error: String? = null) =
        BulkDeleteApp(name, kind, titles, files, (gb * 1024 * 1024 * 1024).toLong(), bin, days, unreachable, error)

    /** [movies] and [episodes] as the server counts them: what was ticked and found, [kept] and [leftOut] among them. */
    private fun plan(
        movies: Int = 0,
        episodes: Int = 0,
        apps: List<BulkDeleteApp>,
        other: List<BulkOtherEpisode> = emptyList(),
        kept: List<BulkKeptTitle> = emptyList(),
        leftOut: List<BulkLeftOutTitle> = emptyList(),
        seerr: String? = "Seerr",
    ) = BulkDeletePlan(
        movies = movies, shows = 0, episodes = episodes, recordings = 0, skipped = 0,
        files = apps.sumOf { it.files }, sizeBytes = apps.sumOf { it.sizeBytes }, apps = apps, recordedFiles = 0,
        trailers = 0, otherEpisodes = other, kept = kept, seerr = seerr, running = false,
        titles = if (episodes > 0) 1 else movies - kept.size - leftOut.size, leftOut = leftOut, check = "c-1",
    )

    private fun keptMovies(n: Int) = List(n) { BulkKeptTitle("Kept $it", 100L + it, null) }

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
        assertNull(BulkDeleteWords.kept(p))
    }

    @Test
    fun `the title, the button and the list count only what goes, and what stays counts everything ticked`() {
        val radarr = app("Radarr", BulkDeleteApp.Kind.Radarr, 7, 7, 45.6, "/data/recycle")
        val archive = app("Radarr Archive", BulkDeleteApp.Kind.Radarr, 0, 0, 0.0, "/data/recycle", unreachable = 1, error = "it didn’t answer")
        val p = plan(
            movies = 12, apps = listOf(radarr, archive), kept = keptMovies(3),
            leftOut = listOf(BulkLeftOutTitle("Low Tide", 21, null), BulkLeftOutTitle("Quiet Field", 22, null, app = "Radarr", appId = 1, error = "it no longer has it")),
        )
        assertEquals(7, p.goingMovies)
        assertEquals(12, p.ticked)
        assertFalse(p.nothing)
        assertEquals("Delete 7 movies?", BulkDeleteWords.title(p))
        assertEquals("Delete 7 movies", BulkDeleteWords.button(p))
        assertEquals("The 7 movies", BulkDeleteWords.listHeading(p))
        assertEquals("3 of the 12 aren’t managed by Radarr or Sonarr, so they stay.", BulkDeleteWords.kept(p))
        assertTrue(p.goes(7))
        assertFalse("no app manages it", p.goes(100))
        assertFalse("its Radarr didn't answer", p.goes(21))
        assertFalse("Radarr no longer has it", p.goes(22))
        val one = plan(movies = 3, apps = listOf(app("Radarr", BulkDeleteApp.Kind.Radarr, 1, 1, 6.1, "/data/recycle")), kept = keptMovies(2))
        assertEquals("Delete 1 movie?", BulkDeleteWords.title(one))
        assertEquals("The movie", BulkDeleteWords.listHeading(one))
        assertEquals("2 of the 3 aren’t managed by Radarr or Sonarr, so they stay.", BulkDeleteWords.kept(one))
    }

    @Test
    fun `an app that didn't answer says it can't delete its titles now, and that they stay`() {
        val radarr = app("Radarr", BulkDeleteApp.Kind.Radarr, 4, 4, 26.0, "/data/recycle")
        val two = plan(
            movies = 6, apps = listOf(radarr, app("Radarr 4K", BulkDeleteApp.Kind.Radarr, 0, 0, 0.0, null, unreachable = 2, error = "it didn’t answer")),
            leftOut = listOf(BulkLeftOutTitle("Low Tide", 21, null), BulkLeftOutTitle("Tin Sky", 23, null)),
        )
        assertEquals(listOf("Radarr 4K can’t delete its 2 movies now: it didn’t answer. They’re left out, so they stay."), BulkDeleteWords.leftOut(two))
        assertEquals("The 2 left out", BulkDeleteWords.leftOutHeading(two))
        assertEquals("Delete 4 movies?", BulkDeleteWords.title(two))
        val one = plan(
            movies = 5, apps = listOf(radarr, app("Radarr 4K", BulkDeleteApp.Kind.Radarr, 0, 0, 0.0, null, unreachable = 1, error = "it refused the API key")),
            leftOut = listOf(BulkLeftOutTitle("Low Tide", 21, null)),
        )
        assertEquals(listOf("Radarr 4K can’t delete its movie now: it refused the API key. It’s left out, so it stays."), BulkDeleteWords.leftOut(one))
        assertEquals("The one left out", BulkDeleteWords.leftOutHeading(one))
        // With no reason given, it didn't answer.
        val quiet = one.copy(apps = listOf(radarr, app("Radarr 4K", BulkDeleteApp.Kind.Radarr, 0, 0, 0.0, null, unreachable = 1)))
        assertEquals(listOf("Radarr 4K can’t delete its movie now: it didn’t answer. It’s left out, so it stays."), BulkDeleteWords.leftOut(quiet))
        val episodes = plan(
            episodes = 3, apps = listOf(app("Sonarr", BulkDeleteApp.Kind.Sonarr, 0, 0, 0.0, "/data/recycle", unreachable = 1, error = "it didn’t answer")),
            leftOut = listOf(BulkLeftOutTitle("Harbor Lights", null, 3, episodes = true)),
        )
        assertEquals(listOf("Sonarr can’t delete the episodes it holds now: it didn’t answer. They’re left out, so they stay."), BulkDeleteWords.leftOut(episodes))
        assertEquals(0, episodes.goingEpisodes)
        assertTrue(episodes.nothing)
    }

    @Test
    fun `a title left out on its own says why, and several for one reason are said once`() {
        val radarr = app("Radarr", BulkDeleteApp.Kind.Radarr, 4, 4, 26.0, "/data/recycle")
        val gone = { title: String, id: Long -> BulkLeftOutTitle(title, id, null, app = "Radarr", appId = 1, error = "it no longer has it") }
        val one = plan(movies = 5, apps = listOf(radarr), leftOut = listOf(gone("Quiet Field", 22)))
        assertEquals(listOf("Radarr can’t delete Quiet Field now: it no longer has it. It’s left out, so it stays."), BulkDeleteWords.leftOut(one))
        val two = plan(movies = 6, apps = listOf(radarr), leftOut = listOf(gone("Quiet Field", 22), gone("Tin Sky", 23)))
        assertEquals(listOf("Radarr can’t delete 2 of these now: for each, it no longer has it. They’re left out, so they stay."), BulkDeleteWords.leftOut(two))
        val mixed = plan(
            movies = 7, apps = listOf(radarr, app("Radarr 4K", BulkDeleteApp.Kind.Radarr, 0, 0, 0.0, null, unreachable = 1, error = "it didn’t answer")),
            leftOut = listOf(BulkLeftOutTitle("Low Tide", 21, null), gone("Quiet Field", 22), BulkLeftOutTitle("Tin Sky", 23, null, app = "Radarr", appId = 1, error = "it had an error")),
        )
        assertEquals(
            listOf(
                "Radarr 4K can’t delete its movie now: it didn’t answer. It’s left out, so it stays.",
                "Radarr can’t delete Quiet Field now: it no longer has it. It’s left out, so it stays.",
                "Radarr can’t delete Tin Sky now: it had an error. It’s left out, so it stays.",
            ),
            BulkDeleteWords.leftOut(mixed),
        )
        assertEquals("Delete 4 movies?", BulkDeleteWords.title(mixed))
        val episodes = plan(
            episodes = 3, apps = listOf(app("Sonarr", BulkDeleteApp.Kind.Sonarr, 0, 0, 0.0, "/data/recycle")),
            leftOut = listOf(BulkLeftOutTitle("Harbor Lights", null, 3, episodes = true, app = "Sonarr", appId = 2, error = "it had an error")),
        )
        assertEquals(listOf("Sonarr can’t delete the episodes of Harbor Lights now: it had an error. They’re left out, so they stay."), BulkDeleteWords.leftOut(episodes))
    }

    @Test
    fun `when nothing can go the title says so and asks nothing`() {
        val allKept = plan(movies = 2, apps = emptyList(), kept = keptMovies(2))
        assertTrue(allKept.nothing)
        assertEquals("Can’t delete these 2 movies", BulkDeleteWords.nothingTitle(allKept))
        assertEquals(listOf("They aren’t managed by Radarr or Sonarr, so they stay."), BulkDeleteWords.nothingWhy(allKept))
        val oneKept = plan(movies = 1, apps = emptyList(), kept = keptMovies(1))
        assertEquals("Can’t delete this movie", BulkDeleteWords.nothingTitle(oneKept))
        assertEquals(listOf("It isn’t managed by Radarr or Sonarr, so it stays."), BulkDeleteWords.nothingWhy(oneKept))
        val keptShow = plan(episodes = 3, apps = emptyList(), kept = listOf(BulkKeptTitle("Harbor Lights", null, 3, episodes = true)))
        assertTrue(keptShow.nothing)
        assertEquals("Can’t delete these 3 episodes of Harbor Lights", BulkDeleteWords.nothingTitle(keptShow, "Harbor Lights"))
        assertEquals("a show's episodes count each", listOf("They aren’t managed by Radarr or Sonarr, so they stay."), BulkDeleteWords.nothingWhy(keptShow))
        val oneEpisode = keptShow.copy(episodes = 1)
        assertEquals("Can’t delete this episode of Harbor Lights", BulkDeleteWords.nothingTitle(oneEpisode, "Harbor Lights"))
        val unanswered = plan(
            movies = 3, apps = listOf(app("Radarr 4K", BulkDeleteApp.Kind.Radarr, 0, 0, 0.0, null, unreachable = 2, error = "it didn’t answer")),
            kept = keptMovies(1), leftOut = listOf(BulkLeftOutTitle("Low Tide", 21, null), BulkLeftOutTitle("Tin Sky", 23, null)),
        )
        assertTrue(unanswered.nothing)
        assertEquals("Can’t delete these 3 movies", BulkDeleteWords.nothingTitle(unanswered))
        assertEquals(
            listOf("1 of the 3 isn’t managed by Radarr or Sonarr, so it stays.", "Radarr 4K can’t delete its 2 movies now: it didn’t answer. They’re left out, so they stay."),
            BulkDeleteWords.nothingWhy(unanswered),
        )
    }

    @Test
    fun `Seerr's line says it for one title and them for more`() {
        val one = plan(movies = 3, apps = listOf(app("Radarr", BulkDeleteApp.Kind.Radarr, 1, 1, 6.1, "/data/recycle")), kept = keptMovies(2))
        assertEquals("Seerr is told too, so it stops showing it as available and it can be requested again.", BulkDeleteWords.seerr(one))
        val two = plan(movies = 2, apps = listOf(app("Radarr", BulkDeleteApp.Kind.Radarr, 2, 2, 12.2, "/data/recycle")))
        assertEquals("Seerr is told too, so it stops showing the movies as available and they can be requested again.", BulkDeleteWords.seerr(two))
        assertNull(BulkDeleteWords.seerr(two.copy(seerr = null)))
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
