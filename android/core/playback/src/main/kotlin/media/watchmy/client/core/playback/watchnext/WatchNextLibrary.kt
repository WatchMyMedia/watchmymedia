package media.watchmy.client.core.playback.watchnext

import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.WatchTarget
import media.watchmy.client.model.attempt
import media.watchmy.client.model.continueRow
import media.watchmy.client.model.playRequest

/**
 * [library] as a TV's screens use it, keeping the launcher's Watch Next row
 * in step with the server: each Home load (at start, Try again, and after
 * every watch.changed, which Home reloads on) brings the row's entries in
 * line with the server's Continue watching, partway, next and new, and a mark takes
 * the item's entries off at once. [now] dates entries the row didn't have,
 * newest first. Each Home load also fills the app's preview channel
 * ([channel], Recently added) on the launcher.
 */
class WatchNextLibrary(
    private val library: LibraryRepository,
    private val watchNext: WatchNext,
    private val now: () -> Long = System::currentTimeMillis,
    private val channel: TvPreviewChannel? = null,
) : LibraryRepository by library {
    override suspend fun home(): HomeData {
        // Bound before the call: a reply for someone who has since signed out changes nothing.
        val row = watchNext.bind()
        val recent = channel?.bind()
        return library.home().also { home ->
            row.syncWith(home.continueWatching)
            recent?.invoke(home)
        }
    }

    /**
     * The same for Home in the person's order. Without a Continue row (hidden,
     * or nothing partway) the row follows Continue watching asked for alone,
     * so hiding the row on Home doesn't empty the launcher's.
     */
    override suspend fun arrangedHome(): HomeData {
        val row = watchNext.bind()
        val recent = channel?.bind()
        return library.arrangedHome().also { home ->
            recent?.invoke(home)
            // A failure there leaves the row as it is; Home itself loaded.
            (home.continueRow ?: attempt { library.continueWatching() }.getOrNull())?.let { row.syncWith(it) }
        }
    }

    private fun WatchNext.syncWith(items: List<ContinueItem>) {
        val at = now()
        sync(items.mapIndexed { i, item -> item.toEntry(engagedAtMs = at - i) }, offersNext = library.features().nextUp)
    }

    override suspend fun setWatched(kind: ContinueItem.Kind, id: Long, watched: Boolean) {
        val row = watchNext.bind()
        library.setWatched(kind, id, watched)
        row.removeMarked(if (kind == ContinueItem.Kind.Movie) WatchTarget.Movie(id) else WatchTarget.Episode(id))
    }

    override suspend fun setSeasonWatched(showId: Long, season: Int, watched: Boolean) {
        val row = watchNext.bind()
        library.setSeasonWatched(showId, season, watched)
        row.removeMarked(WatchTarget.Season(showId, season))
    }

    /** Off Continue watching is off the launcher's row too. */
    override suspend fun hideFromContinue(kind: ContinueItem.Kind, id: Long) {
        val row = watchNext.bind()
        library.hideFromContinue(kind, id)
        row.removeMarked(if (kind == ContinueItem.Kind.Movie) WatchTarget.Movie(id) else WatchTarget.Episode(id))
    }

    /** The server in use is this library, so its marks keep the row in step; another server's is its own. */
    override fun on(serverId: String?): LibraryRepository? = library.on(serverId)?.let { if (it === library) this else it }

    override suspend fun setShowWatched(showId: Long, watched: Boolean) {
        val row = watchNext.bind()
        library.setShowWatched(showId, watched)
        row.removeMarked(WatchTarget.Show(showId))
    }
}

/** A Continue watching card as the row shows it, named as the player names it when it plays. */
internal fun ContinueItem.toEntry(engagedAtMs: Long): WatchNextEntry {
    val request = playRequest()
    val movie = kind == ContinueItem.Kind.Movie
    return WatchNextEntry(
        fileId = fileId,
        title = request.title,
        subtitle = request.subtitle,
        episode = !movie,
        positionMs = positionMs,
        durationMs = durationMs,
        engagedAtMs = engagedAtMs,
        next = next,
        isNew = isNew,
        itemId = if (movie) movieId else episodeId,
        showId = showId,
        season = season,
        artPath = stillPath ?: backdropPath,
    )
}
