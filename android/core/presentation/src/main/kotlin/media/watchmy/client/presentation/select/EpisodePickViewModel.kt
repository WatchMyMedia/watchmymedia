package media.watchmy.client.presentation.select

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.BulkDeleteRepository
import media.watchmy.client.model.DownloadChoice
import media.watchmy.client.model.DownloadRepository
import media.watchmy.client.model.EpisodeDetail
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.MarkedSeveral
import media.watchmy.client.model.Picked
import media.watchmy.client.model.SeasonSummary
import media.watchmy.client.model.SelectWords
import media.watchmy.client.model.Selection
import media.watchmy.client.model.SeveralMark
import media.watchmy.client.model.SeveralWords
import media.watchmy.client.model.ShowDetail
import media.watchmy.client.model.attempt
import media.watchmy.client.model.errorMessage
import media.watchmy.client.model.watched
import media.watchmy.client.presentation.Load

/** What the episodes sheet's parts call. */
interface EpisodePickActions {
    fun close()
    fun selectTab(season: Int)
    fun tick(episode: EpisodeDetail)
    fun toggleSeason()
    fun mark(watched: Boolean, reload: () -> Unit)
    fun removeFromContinue(reload: () -> Unit)
    fun download()
    fun delete()
    fun deleteClosed(started: Boolean)

    /** The episodes going to the delete dialog, by season and number. */
    fun deletingEpisodes(): List<Pair<Int, Int>>
    fun undo(reload: () -> Unit)
    fun messageShown()
}

/** An episode that can be ticked: one in the library, on the page's own server. */
fun EpisodeDetail.pickable(): Boolean = hasFile && where.serverId == null

/**
 * Select episodes…, from a season's menu on a show's page: the season's
 * episodes as a list with tick boxes, the season tabs above it, and the
 * selection lasting across them, so old episodes of several seasons go in
 * one action. Mark watched, Download and More (Remove from Continue
 * watching; Delete…, for admins) act on the page's server; the sheet then
 * closes and the page says what changed, with Undo where nothing left the
 * disk.
 */
class EpisodePickViewModel(
    private val library: LibraryRepository,
    private val downloads: DownloadRepository = DownloadRepository.Unavailable,
    private val deletes: BulkDeleteRepository = BulkDeleteRepository.Unavailable,
) : ViewModel(), EpisodePickActions {
    data class State(
        val open: Boolean = false,
        val show: ShowDetail? = null,
        /** The season tabs: the show's seasons with episodes in the library. */
        val seasons: List<SeasonSummary> = emptyList(),
        val tab: Int = 1,
        /** Each season's episodes, as read. */
        val episodes: Map<Int, Load<List<EpisodeDetail>>> = emptyMap(),
        val selection: Selection<Long> = Selection(),
        val picked: Map<Long, EpisodeDetail> = emptyMap(),
        val busy: Boolean = false,
        /** Delete… was pressed: the episodes for the delete dialog. */
        val deleting: Picked? = null,
        val message: String? = null,
        val undo: String? = null,
        val downloadsOn: Boolean = false,
        val hideOn: Boolean = false,
        val deleteOn: Boolean = false,
    ) {
        val count: Int get() = selection.size

        /** "14 selected in 2 seasons". */
        val countLabel: String get() = SelectWords.count(count, picked.values.map { it.season }.distinct().size)

        val markUnwatched: Boolean get() = picked.isNotEmpty() && picked.values.all { it.watched }

        val canDownload: Boolean get() = downloadsOn && picked.values.any { it.versions.isNotEmpty() }

        /** Remove from Continue watching, when a ticked episode is partway through. */
        val canRemoveFromContinue: Boolean get() = hideOn && picked.values.any { it.partway() }

        val canDelete: Boolean get() = deleteOn && picked.isNotEmpty()

        val hasMore: Boolean get() = canRemoveFromContinue || canDelete

        /** The tab's episodes that can be ticked. */
        val listed: List<EpisodeDetail> get() = (episodes[tab] as? Load.Ready)?.data.orEmpty()

        /** How many of the tab's are ticked, for "6 of 10". */
        val tickedHere: Int get() = listed.count { it.id in selection }
    }

    private val _state = MutableStateFlow(State())
    val state: StateFlow<State> = _state.asStateFlow()

    /** Opens the sheet on [season] of [show]; [episodes] are that season's, as the page has them. */
    fun open(show: ShowDetail, season: Int, episodes: List<EpisodeDetail>) {
        val seasons = show.seasons.filter { it.availableCount > 0 || it.number == season }
        _state.value = State(
            open = true,
            show = show,
            seasons = seasons,
            tab = season,
            episodes = mapOf(season to Load.Ready(episodes.filter(EpisodeDetail::pickable))),
            downloadsOn = downloads.canDownload.value,
            hideOn = library.features().hideFromContinue,
            deleteOn = deletes.supported,
            message = _state.value.message,
            undo = _state.value.undo,
        )
    }

    /** Cancel, or Back: the sheet closes and nothing is ticked. */
    override fun close() = _state.update { it.copy(open = false, selection = Selection(), picked = emptyMap(), deleting = null) }

    override fun selectTab(season: Int) {
        _state.update { it.copy(tab = season) }
        if (_state.value.episodes[season] is Load.Ready) return
        _state.update { it.copy(episodes = it.episodes + (season to Load.Loading)) }
        val show = _state.value.show ?: return
        viewModelScope.launch {
            attempt { library.season(show.id, season) }
                .onSuccess { s -> _state.update { it.copy(episodes = it.episodes + (season to Load.Ready(s.episodes.filter(EpisodeDetail::pickable)))) } }
                .onFailure { e -> _state.update { it.copy(episodes = it.episodes + (season to Load.Failed(errorMessage(e)))) } }
        }
    }

    override fun tick(episode: EpisodeDetail) = update(episode) { it.tick(episode.id) }

    /** Select all of the tab's season, or, when every one of them is ticked, none of them. */
    override fun toggleSeason() {
        val s = _state.value
        val ids = s.listed.map { it.id }
        if (ids.isEmpty()) return
        if (ids.all { it in s.selection }) {
            var next = s.selection
            ids.forEach { next = next.tick(it) }
            set(next.copy(anchor = s.selection.anchor?.takeIf { it !in ids }))
        } else {
            set(s.selection.selectAll(ids))
        }
    }

    private fun update(episode: EpisodeDetail, change: (Selection<Long>) -> Selection<Long>) {
        if (!episode.pickable()) return
        known[episode.id] = episode
        set(change(_state.value.selection))
    }

    private val known = mutableMapOf<Long, EpisodeDetail>()

    private fun set(next: Selection<Long>) {
        val s = _state.value
        val all = s.episodes.values.flatMap { (it as? Load.Ready)?.data.orEmpty() }.associateBy { it.id } + known.filterKeys { it !in s.picked }
        val full = next.full && !s.selection.full
        _state.update {
            it.copy(
                selection = next,
                picked = next.keys.mapNotNull { id -> (all[id] ?: it.picked[id])?.let { e -> id to e } }.toMap(),
                message = if (full) SelectWords.FULL else it.message,
                undo = if (full) null else it.undo,
            )
        }
    }

    /** Mark watched or Mark unwatched; [reload] reads the page again. */
    override fun mark(watched: Boolean, reload: () -> Unit) {
        val ids = _state.value.selection.keys
        if (ids.isEmpty() || _state.value.busy) return
        finish()
        viewModelScope.launch {
            attempt { library.markSeveral(if (watched) SeveralMark.Watched else SeveralMark.Unwatched, Picked(episodes = ids)) }
                .onSuccess { r -> say(SeveralWords.marked(r.orCount(ids.size), watched), r.undo) }
                .onFailure { say(errorMessage(it)) }
            reload()
        }
    }

    /** Remove from Continue watching: the ticked episodes partway through. */
    override fun removeFromContinue(reload: () -> Unit) {
        val ids = _state.value.picked.values.filter { it.partway() }.map { it.id }
        if (ids.isEmpty() || _state.value.busy) return
        finish()
        viewModelScope.launch {
            attempt { library.markSeveral(SeveralMark.Hide, Picked(episodes = ids)) }
                .onSuccess { r -> say(SeveralWords.removedFromContinue(r.orCount(ids.size)), r.undo) }
                .onFailure { say(errorMessage(it)) }
            reload()
        }
    }

    /** Download: each ticked episode's file not here yet, at the Settings quality, in the order ticked. */
    override fun download() {
        val s = _state.value
        val files = s.selection.keys.mapNotNull { s.picked[it]?.versions?.firstOrNull()?.fileId }
        if (files.isEmpty() || s.busy) return
        finish()
        viewModelScope.launch {
            val held = downloads.downloads.value.map { it.fileId }.toSet()
            val quality = downloads.settings.value.quality
            var started = 0
            var failure: Throwable? = null
            for (file in files.filter { it !in held }) {
                attempt { downloads.download(DownloadChoice(file, quality)) }.onSuccess { started++ }.onFailure { failure = it }
                if (failure != null) break
            }
            say(failure?.let(::errorMessage) ?: SeveralWords.downloading(0, started))
        }
    }

    /** Delete…: the ticked episodes go to the delete dialog; the sheet stays until it is confirmed. */
    override fun delete() {
        val ids = _state.value.selection.keys
        if (ids.isEmpty()) return
        _state.update { it.copy(deleting = Picked(episodes = ids)) }
    }

    /** The delete dialog closed; [started] when it was confirmed, which closes the sheet. */
    override fun deleteClosed(started: Boolean) {
        if (started) finish() else _state.update { it.copy(deleting = null) }
        if (started) _state.update { it.copy(busy = false) }
    }

    /** The ticked episodes as the delete dialog lists them: season and number. */
    override fun deletingEpisodes(): List<Pair<Int, Int>> = _state.value.picked.values.map { it.season to it.number }

    override fun undo(reload: () -> Unit) {
        val token = _state.value.undo ?: return
        _state.update { it.copy(message = null, undo = null) }
        viewModelScope.launch {
            val result = attempt { library.undoMarks(token) }
            reload()
            result.onFailure { e -> _state.update { it.copy(message = if (e is ApiException && e.status == 410) e.message else errorMessage(e)) } }
        }
    }

    override fun messageShown() = _state.update { it.copy(message = null, undo = null) }

    private fun finish() = _state.update { it.copy(open = false, selection = Selection(), picked = emptyMap(), deleting = null, busy = true, message = null, undo = null) }

    private fun say(text: String, undo: String? = null) = _state.update { it.copy(busy = false, message = text, undo = undo) }
}

/** Partway through: started and not finished. */
internal fun EpisodeDetail.partway(): Boolean = watch?.let { !it.completed && it.positionMs > 0 } == true

/** A reply from a server that marks one title a call counts what it was sent. */
private fun MarkedSeveral.orCount(n: Int): MarkedSeveral = if (episodes == 0 && movies == 0 && shows == 0) copy(episodes = n) else this
