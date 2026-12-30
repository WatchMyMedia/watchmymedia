package media.watchmy.client.fake

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.launch
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.BulkDeleteApp
import media.watchmy.client.model.BulkDeletePlan
import media.watchmy.client.model.BulkDeleteRefused
import media.watchmy.client.model.BulkDeleteRepository
import media.watchmy.client.model.BulkDeleteRun
import media.watchmy.client.model.BulkDeleteWords
import media.watchmy.client.model.BulkKeptTitle
import media.watchmy.client.model.BulkLeftOutTitle
import media.watchmy.client.model.BulkOtherEpisode
import media.watchmy.client.model.MAX_SELECTION
import media.watchmy.client.model.Picked
import media.watchmy.client.model.User

/**
 * Deleting several at once on the fakes, for admins. Movies are Radarr's:
 * those whose ID is even are in Radarr, with a recycling bin kept 7 days;
 * those whose ID ends in 5 are in Radarr 4K, which has none; those whose ID
 * ends in 9 are in Radarr Archive, which doesn't answer, so they're left out;
 * those whose ID ends in 3 Radarr no longer has, so each is left out on its
 * own; the rest aren't managed, so they stay. Episodes are Sonarr's, with a
 * recycling bin, and the first episode picked of a season shares its file
 * with the next one. As the server does, a preview names itself with a check,
 * which a start must send back, used once and good for ten minutes; a start
 * whose check let nothing go starts nothing. The run deletes a title every
 * [stepMs]. [away] stands for a device away from home, where the password is
 * asked for again; the fakes' password is "password".
 */
class FakeBulkDeleteRepository(
    private val user: () -> User?,
    private val seerr: Boolean,
    private val scope: CoroutineScope,
    private val several: () -> Boolean = { true },
    private val stepMs: Long = 1_500,
    private val latencyMs: () -> Long = { fakeLatencyMs },
) : BulkDeleteRepository {
    override val supported: Boolean get() = several() && user()?.isAdmin == true

    /** The device is away from home: the server asks for the password again before a delete. */
    var away: Boolean = false

    private var confirmedUntil = 0L
    private var run: BulkDeleteRun? = null
    private var job: Job? = null
    private val changed = MutableSharedFlow<Unit>(extraBufferCapacity = 8)
    override val changes: Flow<Unit> = changed.asSharedFlow()

    /** The last start's choices, for tests. */
    var lastStart: Triple<Picked, Boolean, Boolean>? = null
        private set

    /** The check the last start sent, for tests. */
    var lastCheck: String? = null
        private set

    private class Check(val picked: Picked, val plan: BulkDeletePlan, val until: Long)

    /** The previews a start may keep to, by check. */
    private val checks = mutableMapOf<String, Check>()
    private var nextCheck = 0

    /** Forgets every check, as a server that restarted does. */
    fun forgetChecks() = checks.clear()

    private suspend fun call() {
        latencyMs().takeIf { it > 0 }?.let { delay(it) }
        if (!supported) throw ApiException(404, BulkDeleteWords.UPDATE_SERVER)
    }

    override suspend fun preview(picked: Picked): BulkDeletePlan {
        call()
        if (picked.size > MAX_SELECTION) throw ApiException(422, "Choose at most $MAX_SELECTION at once.")
        val radarr = picked.movies.filter { it % 2 == 0L }
        val uhd = picked.movies.filter { it % 10 == 5L }
        val archive = picked.movies.filter { it % 10 == 9L }
        val gone = picked.movies.filter { it % 10 == 3L }
        val kept = picked.movies.filter { it !in radarr && it !in uhd && it !in archive && it !in gone }
        val movieSize = 6_500_000_000L
        val episodeSize = 2_400_000_000L
        fun title(id: Long) = FakeData.movies.firstOrNull { it.id == id }?.title ?: "Movie $id"
        val apps = buildList {
            if (radarr.isNotEmpty()) add(BulkDeleteApp("Radarr", BulkDeleteApp.Kind.Radarr, radarr.size, radarr.size, radarr.size * movieSize, "/data/recycle", 7, 0, null))
            if (uhd.isNotEmpty()) add(BulkDeleteApp("Radarr 4K", BulkDeleteApp.Kind.Radarr, uhd.size, uhd.size, uhd.size * movieSize * 2, null, 0, 0, null))
            if (archive.isNotEmpty()) add(BulkDeleteApp("Radarr Archive", BulkDeleteApp.Kind.Radarr, 0, 0, 0, "/data/recycle", 7, archive.size, "it didn’t answer"))
            if (picked.episodes.isNotEmpty() || picked.shows.isNotEmpty()) {
                val files = picked.episodes.size + picked.shows.size * 8
                add(BulkDeleteApp("Sonarr", BulkDeleteApp.Kind.Sonarr, picked.shows.size + if (picked.episodes.isEmpty()) 0 else 1, files, files * episodeSize, "/data/recycle", 7, 0, null))
            }
        }
        // The first episode of a season shares its file with the one after it, when that one wasn't picked.
        val other = picked.episodes.groupBy { it / 10 }.mapNotNull { (_, eps) ->
            val first = eps.min()
            (first + 1).takeIf { it !in picked.episodes && first % 10 < 9 }?.let { BulkOtherEpisode(first / 1000, "", (first % 1000 / 10).toInt(), (it % 10).toInt()) }
        }.take(1)
        val leftOut = archive.map { BulkLeftOutTitle(title(it), it, null) } +
            gone.map { BulkLeftOutTitle(title(it), it, null, app = "Radarr", appId = 1, error = "it no longer has it") }
        val check = "check-${++nextCheck}"
        // As the server counts them: what was ticked and found, what stays among it.
        return BulkDeletePlan(
            movies = picked.movies.size,
            shows = picked.shows.size,
            episodes = picked.episodes.size,
            recordings = 0,
            skipped = 0,
            files = apps.sumOf { it.files },
            sizeBytes = apps.sumOf { it.sizeBytes },
            apps = apps,
            recordedFiles = 0,
            trailers = radarr.size / 3,
            otherEpisodes = other,
            kept = kept.map { BulkKeptTitle(title(it), it, null) },
            seerr = "Seerr".takeIf { seerr },
            running = run?.running == true,
            titles = radarr.size + uhd.size + picked.shows.size + if (picked.episodes.isEmpty()) 0 else 1,
            leftOut = leftOut,
            check = check,
        ).also { checks[check] = Check(picked, it, System.currentTimeMillis() + 10 * 60_000L) }
    }

    override suspend fun needsPassword(): Boolean {
        call()
        return away && confirmedUntil < System.currentTimeMillis()
    }

    override suspend fun confirmPassword(password: String) {
        latencyMs().takeIf { it > 0 }?.let { delay(it) }
        if (password != "password") throw ApiException(401, BulkDeleteWords.WRONG_PASSWORD)
        confirmedUntil = System.currentTimeMillis() + 10 * 60_000L
    }

    override suspend fun start(picked: Picked, check: String?, keep: Boolean, exclude: Boolean): BulkDeleteRun {
        call()
        if (needsPassword()) throw ApiException(403, "Enter your password to continue.")
        if (run?.running == true) throw ApiException(409, BulkDeleteWords.RUNNING)
        lastStart = Triple(picked, keep, exclude)
        lastCheck = check
        // The run keeps to the preview the check names: one of this selection, not used, and not too old.
        val checked = check?.let(checks::get)?.takeIf { it.picked == picked && it.until > System.currentTimeMillis() }
            ?: throw BulkDeleteRefused(BulkDeleteRefused.Why.Unchecked, 428, "These need checking again before they’re deleted. Close this and try again.")
        val plan = checked.plan
        if (plan.nothing) throw BulkDeleteRefused(BulkDeleteRefused.Why.Nothing, 422, BulkDeleteWords.NOTHING_STARTED)
        checks.remove(check)
        val titles = plan.titles
        val started = BulkDeleteRun(
            id = "run-${System.nanoTime()}", state = BulkDeleteRun.State.Running, titles = titles, done = 0,
            // As the server does, the run says from the start what it takes, those no app manages kept from the start; files and size count up.
            movies = plan.goingMovies, shows = plan.goingShows, episodes = plan.goingEpisodes, recordings = plan.recordings, files = 0, sizeBytes = 0, failed = 0, kept = plan.kept.size,
        )
        run = started
        job = scope.launch {
            val perTitleFiles = if (plan.titles == 0) 0 else plan.files / plan.titles
            val perTitleSize = if (plan.titles == 0) 0 else plan.sizeBytes / plan.titles
            for (i in 1..titles) {
                delay(stepMs)
                val now = run ?: return@launch
                if (now.state == BulkDeleteRun.State.Stopping) {
                    run = now.copy(state = BulkDeleteRun.State.Stopped)
                    changed.tryEmit(Unit)
                    return@launch
                }
                run = now.copy(done = i, files = now.files + perTitleFiles, sizeBytes = now.sizeBytes + perTitleSize)
                changed.tryEmit(Unit)
            }
            run = run?.copy(
                state = BulkDeleteRun.State.Finished,
                movies = plan.goingMovies, shows = plan.goingShows, episodes = plan.goingEpisodes,
                files = plan.files, sizeBytes = plan.sizeBytes,
            )
            changed.tryEmit(Unit)
        }
        return started
    }

    override suspend fun current(): BulkDeleteRun? {
        if (!supported) return null
        latencyMs().takeIf { it > 0 }?.let { delay(it) }
        return run
    }

    override suspend fun stop(): BulkDeleteRun? {
        call()
        val now = run?.takeIf { it.running } ?: return null
        return now.copy(state = BulkDeleteRun.State.Stopping).also { run = it; changed.tryEmit(Unit) }
    }
}
