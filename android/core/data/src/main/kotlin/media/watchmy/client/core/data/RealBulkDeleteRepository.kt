package media.watchmy.client.core.data

import java.time.Instant
import kotlinx.coroutines.flow.Flow
import media.watchmy.client.core.api.apis.AuthApi
import media.watchmy.client.core.api.apis.DeleteApi
import media.watchmy.client.core.api.models.BulkDeleteInputBody
import media.watchmy.client.core.api.models.BulkDeleteSelection
import media.watchmy.client.core.api.models.ConfirmPasswordInputBody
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
import media.watchmy.client.model.Picked
import media.watchmy.client.core.api.models.BulkDeleteApp as ApiBulkDeleteApp
import media.watchmy.client.core.api.models.BulkDeleteLeftOut as ApiBulkDeleteLeftOut
import media.watchmy.client.core.api.models.BulkDeletePreview as ApiBulkDeletePreview
import media.watchmy.client.core.api.models.BulkDeleteRun as ApiBulkDeleteRun
import media.watchmy.client.core.api.models.BulkDeleteTitle as ApiBulkDeleteTitle

/**
 * /api/delete/bulk on the server in use, for admins, from
 * [media.watchmy.client.model.SEVERAL_API_LEVEL]. Away from home the server
 * wants the password again first, which [needsPassword] reads from
 * /api/auth/status and [confirmPassword] gives. A start sends back the
 * check of the preview the dialog shows, and the server deletes only what
 * that preview said goes.
 */
internal class RealBulkDeleteRepository(
    private val store: LocalStore,
    private val http: Http,
    events: ServerEvents,
    private val clock: () -> Long,
) : BulkDeleteRepository {
    override val supported: Boolean get() = http.features().severalAtOnce && store.user.value?.isAdmin == true

    override val changes: Flow<Unit> = events.deleteChanges

    private suspend fun <T> deletes(block: suspend (DeleteApi) -> T): T {
        if (!supported) throw ApiException(404, BulkDeleteWords.UPDATE_SERVER)
        return http.signedIn { base, client -> block(DeleteApi(base, client)) }
    }

    override suspend fun preview(picked: Picked): BulkDeletePlan = deletes { it.previewBulkDelete(picked.selection()) }.toModel()

    override suspend fun needsPassword(): Boolean {
        val status = http.signedIn { base, client -> AuthApi(base, client).getAuthStatus() }
        if (status.onAdminNetwork != false) return false
        val until = status.adminConfirmedUntil?.let { runCatching { Instant.parse(it).toEpochMilli() }.getOrNull() } ?: return true
        return until <= clock()
    }

    override suspend fun confirmPassword(password: String) {
        // A wrong password is a 401 that mustn't sign the person out.
        try {
            http.signedInRefusing401({ it.message.orEmpty().contains("password", ignoreCase = true) }) { base, client ->
                AuthApi(base, client).confirmPassword(ConfirmPasswordInputBody(password))
            }
        } catch (e: ApiException) {
            if (e.status == 401) throw ApiException(401, BulkDeleteWords.WRONG_PASSWORD, e)
            throw e
        }
    }

    override suspend fun start(picked: Picked, check: String?, keep: Boolean, exclude: Boolean): BulkDeleteRun {
        val body = BulkDeleteInputBody(
            movies = picked.movies.ifEmpty { null },
            shows = picked.shows.ifEmpty { null },
            episodes = picked.episodes.ifEmpty { null },
            keep = keep.takeIf { it },
            exclude = exclude.takeIf { it && !keep },
            check = check?.takeIf { it.isNotBlank() },
        )
        try {
            return deletes { it.startBulkDelete(body) }.toModel()
        } catch (e: ApiException) {
            if (e.status == 409) throw ApiException(409, BulkDeleteWords.RUNNING, e)
            // 428 is only ever this refusal; 422 is also a selection too large, which keeps the server's words.
            if (e.status == 428 || Http.problemType(e) == DELETE_UNCHECKED) throw BulkDeleteRefused(BulkDeleteRefused.Why.Unchecked, e.status ?: 428, e.message.orEmpty(), e)
            if (Http.problemType(e) == DELETE_NOTHING) throw BulkDeleteRefused(BulkDeleteRefused.Why.Nothing, e.status ?: 422, BulkDeleteWords.NOTHING_STARTED, e)
            throw e
        }
    }

    override suspend fun current(): BulkDeleteRun? {
        if (!supported) return null
        return try {
            deletes { it.getBulkDelete() }.toModel()
        } catch (e: ApiException) {
            if (e.status == 404) null else throw e
        }
    }

    override suspend fun stop(): BulkDeleteRun? = try {
        deletes { it.stopBulkDelete() }.toModel()
    } catch (e: ApiException) {
        if (e.status == 404) null else throw e
    }

    private companion object {
        const val DELETE_UNCHECKED = "https://watchmy.media/problems/delete-unchecked"
        const val DELETE_NOTHING = "https://watchmy.media/problems/delete-nothing"
    }
}

private fun Picked.selection() = BulkDeleteSelection(
    movies = movies.ifEmpty { null },
    shows = shows.ifEmpty { null },
    episodes = episodes.ifEmpty { null },
)

internal fun ApiBulkDeletePreview.toModel() = BulkDeletePlan(
    movies = movies.toInt(),
    shows = shows.toInt(),
    episodes = episodes.toInt(),
    recordings = recordings.toInt(),
    skipped = skipped.toInt(),
    files = files.toInt(),
    sizeBytes = propertySize,
    apps = apps.map { it.toModel() },
    recordedFiles = recordedFiles.toInt(),
    trailers = trailers.toInt(),
    otherEpisodes = otherEpisodes.map { BulkOtherEpisode(it.showId, it.show, it.season.toInt(), it.episode.toInt()) },
    kept = kept.map { it.toModel() },
    seerr = seerr?.takeIf { it.isNotBlank() },
    running = running,
    titles = selectedTitles.toInt(),
    leftOut = leftOut.orEmpty().filter { it.type != ApiBulkDeleteLeftOut.Type.unknown_default_open_api }.map { it.toModel() },
    check = check?.takeIf { it.isNotBlank() },
)

private fun ApiBulkDeleteApp.toModel() = BulkDeleteApp(
    name = connection,
    kind = if (kind == ApiBulkDeleteApp.Kind.sonarr) BulkDeleteApp.Kind.Sonarr else BulkDeleteApp.Kind.Radarr,
    titles = titles.toInt(),
    files = files.toInt(),
    sizeBytes = propertySize,
    recycleBin = recycleBin?.takeIf { it.isNotBlank() },
    recycleDays = (recycleDays ?: 0).toInt(),
    unreachable = (unreachable ?: 0).toInt(),
    error = error?.takeIf { it.isNotBlank() },
)

private fun ApiBulkDeleteTitle.toModel() = BulkKeptTitle(
    title = title,
    movieId = id.takeIf { type == ApiBulkDeleteTitle.Type.movie },
    showId = id.takeIf { type == ApiBulkDeleteTitle.Type.show || type == ApiBulkDeleteTitle.Type.episodes },
    episodes = type == ApiBulkDeleteTitle.Type.episodes,
)

private fun ApiBulkDeleteLeftOut.toModel() = BulkLeftOutTitle(
    title = title,
    movieId = id.takeIf { type == ApiBulkDeleteLeftOut.Type.movie },
    showId = id.takeIf { type == ApiBulkDeleteLeftOut.Type.show || type == ApiBulkDeleteLeftOut.Type.episodes },
    episodes = type == ApiBulkDeleteLeftOut.Type.episodes,
    app = connection?.takeIf { it.isNotBlank() },
    appId = connectionId,
    error = error?.takeIf { it.isNotBlank() },
)

internal fun ApiBulkDeleteRun.toModel() = BulkDeleteRun(
    id = id,
    state = when (state) {
        ApiBulkDeleteRun.State.running -> BulkDeleteRun.State.Running
        ApiBulkDeleteRun.State.stopping -> BulkDeleteRun.State.Stopping
        ApiBulkDeleteRun.State.stopped -> BulkDeleteRun.State.Stopped
        else -> BulkDeleteRun.State.Finished
    },
    titles = titles.toInt(),
    done = done.toInt(),
    movies = movies.toInt(),
    shows = shows.toInt(),
    episodes = episodes.toInt(),
    recordings = recordings.toInt(),
    files = files.toInt(),
    sizeBytes = propertySize,
    failed = failed.toInt(),
    kept = kept.toInt(),
)
