package media.watchmy.client.model

import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.emptyFlow

// Deleting several titles at once, for admins: what each Radarr and Sonarr
// would do (the preview), the run the server goes through a title at a time
// once confirmed, and the dialog's and the run's words.

/** One Radarr or Sonarr that holds some of what would go. */
data class BulkDeleteApp(
    /** The connection's name: "Radarr 4K". */
    val name: String,
    val kind: Kind,
    /** Movies and shows it holds files of. */
    val titles: Int,
    /** Files it lists and deletes. */
    val files: Int,
    val sizeBytes: Long,
    /** Where it moves what it deletes; null when it deletes for good. */
    val recycleBin: String?,
    /** Days its recycling bin keeps files; 0 when it is never emptied. */
    val recycleDays: Int,
    /** Titles it couldn't be asked about, and why, for the first. */
    val unreachable: Int,
    val error: String?,
) {
    enum class Kind { Radarr, Sonarr }
}

/** An episode a file also holds that wasn't picked: it goes too. */
data class BulkOtherEpisode(val showId: Long, val show: String, val season: Int, val episode: Int)

/** A title no Radarr or Sonarr manages: it stays. */
data class BulkKeptTitle(val title: String, val movieId: Long?, val showId: Long?)

/** What deleting a selection would do, as the server previews it. */
data class BulkDeletePlan(
    val movies: Int,
    val shows: Int,
    val episodes: Int,
    val recordings: Int,
    /** IDs the server left out: not there, named twice, or a recording not finished. */
    val skipped: Int,
    /** Files that go, across every app and the recordings. */
    val files: Int,
    val sizeBytes: Long,
    val apps: List<BulkDeleteApp>,
    /** Files WatchMyMedia recorded, which it deletes itself, not to a recycling bin. */
    val recordedFiles: Int,
    /** The movies' trailer files, which go with them. */
    val trailers: Int,
    val otherEpisodes: List<BulkOtherEpisode>,
    /** Titles no Radarr or Sonarr manages, with no recordings to delete. */
    val kept: List<BulkKeptTitle>,
    /** The Seerr that is told, once a movie or show; null when none is. */
    val seerr: String?,
    /** Another delete of several is running: this one can't start until it ends. */
    val running: Boolean,
    /** Movies, shows and recordings, a show once: what the run counts to. */
    val titles: Int,
) {
    /** Some app removes whole movies or shows, so the dialog asks whether to keep them in it. */
    val offersKeep: Boolean get() = movies > 0 || shows > 0

    /** Nothing an app or WatchMyMedia can delete. */
    val nothing: Boolean get() = files == 0 && apps.none { it.files > 0 } && recordedFiles == 0
}

/** A delete of several the server is going through, or went through. */
data class BulkDeleteRun(
    val id: String,
    val state: State,
    /** Movies, shows and recordings, a show once however many of its episodes go: what [done] counts to. */
    val titles: Int,
    val done: Int,
    val movies: Int,
    val shows: Int,
    val episodes: Int,
    val recordings: Int,
    /** Files deleted so far. */
    val files: Int,
    val sizeBytes: Long,
    /** Titles at least one app couldn't delete. */
    val failed: Int,
    /** Titles no Radarr or Sonarr manages, which stayed. */
    val kept: Int,
) {
    enum class State { Running, Stopping, Finished, Stopped }

    val running: Boolean get() = state == State.Running || state == State.Stopping
}

/**
 * Deleting several titles at once on the server in use, for admins, from
 * [SEVERAL_API_LEVEL]. Methods throw [ApiException]: 403 when the server
 * wants the password again, 409 while another run is going, 422 for more
 * than [MAX_SELECTION].
 */
interface BulkDeleteRepository {
    /** The server deletes several at once, and the person is an admin. */
    val supported: Boolean

    suspend fun preview(picked: Picked): BulkDeletePlan

    /** The server will ask for the password before deleting: the device is away from home, and it wasn't given in the last ten minutes. */
    suspend fun needsPassword(): Boolean

    /** Gives the password again; throws with 401 when it's wrong. */
    suspend fun confirmPassword(password: String)

    /** Starts the run; [keep] leaves movies and shows in Radarr and Sonarr unmonitored, [exclude] keeps import lists from adding them again. */
    suspend fun start(picked: Picked, keep: Boolean, exclude: Boolean): BulkDeleteRun

    /** The run going now or the last since the server started; null when none has run. */
    suspend fun current(): BulkDeleteRun?

    /** Stops the run after the title it is on; null when none is running. */
    suspend fun stop(): BulkDeleteRun?

    /** The run moved on or ended (delete.progress and delete.finished), or the events reconnected. */
    val changes: Flow<Unit>

    /** No server, one too old, or not an admin. */
    object Unavailable : BulkDeleteRepository {
        override val supported: Boolean get() = false
        private fun none(): Nothing = throw ApiException(404, BulkDeleteWords.UPDATE_SERVER)
        override suspend fun preview(picked: Picked): BulkDeletePlan = none()
        override suspend fun needsPassword(): Boolean = none()
        override suspend fun confirmPassword(password: String) = none()
        override suspend fun start(picked: Picked, keep: Boolean, exclude: Boolean): BulkDeleteRun = none()
        override suspend fun current(): BulkDeleteRun? = null
        override suspend fun stop(): BulkDeleteRun? = null
        override val changes: Flow<Unit> = emptyFlow()
    }
}

/** The delete dialog's and the run's words. */
object BulkDeleteWords {
    const val UPDATE_SERVER = "Update the server to delete several at once."
    const val AWAY = "You’re away from home, so WatchMyMedia checks it’s you before deleting."
    const val WRONG_PASSWORD = "That password isn’t right."
    const val RUNNING = "Another delete is still going. Try again once it’s done."
    const val KEEP_HEADING_RADARR = "In Radarr"
    const val EXCLUDE = "Don’t add them again from import lists"

    /** "Password for Robin". */
    fun passwordFor(name: String): String = "Password for $name"

    /** "In Radarr", "In Sonarr" or "In Radarr and Sonarr": who holds the whole titles. */
    fun keepHeading(apps: List<BulkDeleteApp>): String = "In ${appNames(apps)}"

    fun removeFrom(apps: List<BulkDeleteApp>): String = "Remove from ${appNames(apps)}"

    fun keepIn(apps: List<BulkDeleteApp>): String = "Keep in ${appNames(apps)}, unmonitored"

    private fun appNames(apps: List<BulkDeleteApp>): String {
        val kinds = apps.map { it.kind }.distinct().sorted()
        return when (kinds) {
            listOf(BulkDeleteApp.Kind.Sonarr) -> "Sonarr"
            listOf(BulkDeleteApp.Kind.Radarr, BulkDeleteApp.Kind.Sonarr) -> "Radarr and Sonarr"
            else -> "Radarr"
        }
    }

    /** "Delete 14 episodes of Harbor Lights?", "Delete 9 movies?". */
    fun title(plan: BulkDeletePlan, show: String? = null): String {
        val what = what(plan)
        return if (show != null && plan.movies == 0 && plan.shows == 0 && plan.recordings == 0) "Delete $what of $show?" else "Delete $what?"
    }

    /** The red button: "Delete 14 episodes". */
    fun button(plan: BulkDeletePlan): String = "Delete ${what(plan)}"

    /** "14 files · 31.4 GB". */
    fun files(plan: BulkDeletePlan): String = "${filesWord(plan.files)} · ${formatBytes(plan.sizeBytes)}"

    /** An app's own line under its name: "7 movies · 45.6 GB". */
    fun appLine(app: BulkDeleteApp): String {
        val what = if (app.kind == BulkDeleteApp.Kind.Radarr) SeveralWords.moviesWord(app.titles) else filesWord(app.files)
        return "$what · ${formatBytes(app.sizeBytes)}"
    }

    /**
     * What one app does: "Sonarr deletes the 14 files and stops monitoring
     * the episodes, so they aren’t downloaded again. They go to Sonarr’s
     * recycling bin (/data/recycle), which is emptied after 7 days."
     */
    fun appDoes(app: BulkDeleteApp, plan: BulkDeletePlan, keep: Boolean): String {
        val episodesOnly = app.kind == BulkDeleteApp.Kind.Sonarr && plan.shows == 0
        // One movie, show or file is "it"; more are "them".
        val one = (if (episodesOnly || keep) app.files else app.titles) == 1
        if (app.recycleBin == null && !episodesOnly) return "${app.name} deletes ${if (one) "it" else "them"} for good: it has no recycling bin set."
        val does = when {
            episodesOnly -> "${app.name} deletes ${theFiles(app.files)} and stops monitoring the episodes, so they aren’t downloaded again."
            keep -> "${app.name} deletes ${theFiles(app.files)}."
            app.kind == BulkDeleteApp.Kind.Radarr ->
                "${app.name} deletes the ${if (app.titles == 1) "movie’s folder" else "${SelectWords.number(app.titles)} movies’ folders"}."
            else -> "${app.name} deletes the ${if (app.titles == 1) "show’s folder" else "${SelectWords.number(app.titles)} shows’ folders"}."
        }
        if (app.recycleBin == null) return "$does ${if (one) "It’s" else "They’re"} deleted for good: it has no recycling bin set."
        val emptied = if (app.recycleDays > 0) ", which is emptied after ${app.recycleDays} day${if (app.recycleDays == 1) "" else "s"}" else ""
        return "$does ${if (one) "It goes" else "They go"} to ${app.name}’s recycling bin (${app.recycleBin})$emptied."
    }

    /** "One file also holds Season 2 Episode 7, which isn’t selected. It goes too." */
    fun otherEpisodes(plan: BulkDeletePlan, severalShows: Boolean = false): String? {
        val eps = plan.otherEpisodes
        if (eps.isEmpty()) return null
        fun name(e: BulkOtherEpisode) = (if (severalShows) "${e.show} " else "") + "Season ${e.season} Episode ${e.episode}"
        val list = if (eps.size == 1) name(eps[0]) else eps.dropLast(1).joinToString(", ") { name(it) } + " and " + name(eps.last())
        return if (eps.size == 1) "One file also holds $list, which isn’t selected. It goes too."
        else "Files also hold $list, which aren’t selected. They go too."
    }

    /** "3 of the 12 aren’t managed by Radarr or Sonarr, so they stay." */
    fun kept(plan: BulkDeletePlan, selected: Int): String? {
        val n = plan.kept.size
        if (n == 0) return null
        return if (n == selected) "${if (n == 1) "It isn’t" else "They aren’t"} managed by Radarr or Sonarr, so ${if (n == 1) "it stays" else "they stay"}."
        else "${SelectWords.number(n)} of the ${SelectWords.number(selected)} ${if (n == 1) "isn’t" else "aren’t"} managed by Radarr or Sonarr, so ${if (n == 1) "it stays" else "they stay"}."
    }

    /** "Couldn’t reach Sonarr 4K: timeout. It can’t delete until it answers.", one for each app that didn't answer. */
    fun unreachable(plan: BulkDeletePlan): List<String> =
        plan.apps.filter { it.unreachable > 0 || it.error != null }.map { a ->
            "Couldn’t reach ${a.name}${a.error?.let { ": $it" } ?: ""}. It can’t delete until it answers."
        }

    /** What the recordings do: WatchMyMedia deletes them itself. */
    fun recordings(plan: BulkDeletePlan): String? =
        if (plan.recordedFiles == 0) null
        else "WatchMyMedia deletes the ${if (plan.recordings == 1) "recording" else "${SelectWords.number(plan.recordings)} recordings"} itself. This can’t be undone."

    /** "Their 3 trailer files go too." */
    fun trailers(plan: BulkDeletePlan): String? = when (plan.trailers) {
        0 -> null
        1 -> "Its trailer file goes too."
        else -> "Their ${SelectWords.number(plan.trailers)} trailer files go too."
    }

    /** What Seerr is told, by what goes. */
    fun seerr(plan: BulkDeletePlan): String? {
        val seerr = plan.seerr ?: return null
        return if (plan.movies == 0 && plan.shows == 0) {
            "$seerr is told once for the show: it clears its record of the show and rebuilds it from Sonarr, which loses its request history for the show."
        } else {
            val them = if (plan.shows == 0) "the movies" else if (plan.movies == 0) "the shows" else "them"
            "$seerr is told too, so it stops showing $them as available and they can be requested again."
        }
    }

    /** The disclosure's heading: "The 14 episodes", "The 9 movies". */
    fun listHeading(plan: BulkDeletePlan): String = "The ${what(plan)}"

    /**
     * The episodes grouped by season as the disclosure lists them:
     * "Season 1 · Episodes 1–8", "Season 2 · Episodes 1, 3 and 6".
     */
    fun episodeRuns(episodes: List<Pair<Int, Int>>, seasonName: (Int) -> String = { if (it == 0) "Specials" else "Season $it" }): List<String> =
        episodes.groupBy({ it.first }, { it.second }).toSortedMap().map { (season, numbers) ->
            val sorted = numbers.distinct().sorted()
            val runs = mutableListOf<String>()
            var start = sorted.first()
            var last = start
            for (n in sorted.drop(1) + Int.MIN_VALUE) {
                if (n == last + 1) {
                    last = n
                    continue
                }
                runs += if (start == last) "$start" else "$start–$last"
                start = n
                last = n
            }
            val word = if (sorted.size == 1) "Episode" else "Episodes"
            val list = if (runs.size == 1) runs[0] else runs.dropLast(1).joinToString(", ") + " and " + runs.last()
            "${seasonName(season)} · $word $list"
        }

    /** The run's line above the tabs: "Deleting 6 of 14…", or what it is deleting while it has one title. */
    fun running(run: BulkDeleteRun): String = when {
        run.state == BulkDeleteRun.State.Stopping -> "Stopping after this one…"
        run.titles > 1 -> "Deleting ${SelectWords.number(run.done)} of ${SelectWords.number(run.titles)}…"
        else -> runWhat(run).takeIf { it != "Nothing" }?.let { "Deleting $it…" } ?: "Deleting…"
    }

    /** Once it ends: "Deleted 14 episodes, 31.4 GB.", with what was stopped, failed or stayed. */
    fun finished(run: BulkDeleteRun): String {
        val parts = mutableListOf<String>()
        parts += if (run.files == 0) "Nothing was deleted." else "Deleted ${runWhat(run)}, ${formatBytes(run.sizeBytes)}."
        if (run.state == BulkDeleteRun.State.Stopped) parts += "Stopped after ${SelectWords.number(run.done)} of ${SelectWords.number(run.titles)}."
        if (run.failed > 0) parts += "${SelectWords.number(run.failed)} couldn’t be deleted."
        if (run.kept > 0) parts += "${SelectWords.number(run.kept)} stayed."
        return parts.joinToString(" ")
    }

    private fun runWhat(run: BulkDeleteRun): String =
        SeveralWords.titlesWord(run.movies, run.shows, run.episodes).let { if (run.recordings > 0) listOf(it, recordingsWord(run.recordings)).filter { w -> w != "Nothing" }.joinToString(" and ") else it }

    private fun what(plan: BulkDeletePlan): String {
        val base = SeveralWords.titlesWord(plan.movies, plan.shows, plan.episodes)
        return if (plan.recordings > 0) listOf(base, recordingsWord(plan.recordings)).filter { it != "Nothing" }.joinToString(" and ") else base
    }

    private fun recordingsWord(n: Int) = if (n == 1) "1 recording" else "${SelectWords.number(n)} recordings"

    private fun filesWord(n: Int) = if (n == 1) "1 file" else "${SelectWords.number(n)} files"

    private fun theFiles(n: Int) = if (n == 1) "the file" else "the ${SelectWords.number(n)} files"
}
