package media.watchmy.client.presentation.select

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.BulkDeletePlan
import media.watchmy.client.model.BulkDeleteRepository
import media.watchmy.client.model.DownloadChoice
import media.watchmy.client.model.DownloadRepository
import media.watchmy.client.model.ItemKind
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.MAX_SELECTION
import media.watchmy.client.model.Picked
import media.watchmy.client.model.SelectWords
import media.watchmy.client.model.Selection
import media.watchmy.client.model.SeveralMark
import media.watchmy.client.model.SeveralWords
import media.watchmy.client.model.Watchlist
import media.watchmy.client.model.WatchlistRepository
import media.watchmy.client.model.WatchlistWords
import media.watchmy.client.model.at
import media.watchmy.client.model.attempt
import media.watchmy.client.model.errorMessage
import media.watchmy.client.model.watchlistTitle

/** What a card is called in a grid's selection: its server, kind and id, as the grid keys it. */
fun BrowseItem.selectKey(): String = "${where.serverId}:$kind:$id"

/** A card that can be ticked: a movie or a show, not an unmatched file. */
fun BrowseItem.selectable(): Boolean = kind == ItemKind.Movie || kind == ItemKind.Show

/**
 * A Movies or TV Shows grid's selection, from Select in a card's menu or the
 * screen's ⋮: the titles ticked, the actions the bar offers for them, and
 * each action, after which the mode ends and a message says what changed,
 * with Undo where nothing left the disk. A watched mark goes to every server
 * that has the title, as a single mark does; the other actions act on the
 * server in use, leaving out (and counting) a title only another server has.
 */
class SelectViewModel(
    private val library: LibraryRepository,
    private val watchlists: WatchlistRepository = WatchlistRepository.Unavailable,
    private val downloads: DownloadRepository = DownloadRepository.Unavailable,
    private val deletes: BulkDeleteRepository = BulkDeleteRepository.Unavailable,
) : ViewModel() {
    /** What Undo puts back: each server's token for a mark, or a watchlist's. */
    sealed interface Undo {
        data class Marks(val tokens: List<Pair<String?, String>>) : Undo
        data class Saved(val token: String) : Undo
    }

    data class State(
        val selecting: Boolean = false,
        val selection: Selection<String> = Selection(),
        /** The ticked cards by key, as the grid last listed them. */
        val picked: Map<String, BrowseItem> = emptyMap(),
        /** An action is going. */
        val busy: Boolean = false,
        /** The person's watchlists, while Add to watchlist… asks which. */
        val choosing: List<Watchlist>? = null,
        /** Delete… was pressed: the movies on the server in use, for the delete dialog. */
        val deleting: Picked? = null,
        val message: String? = null,
        val undo: Undo? = null,
        /** The offers below, read from the repositories when the mode starts. */
        val watchlistsOn: Boolean = false,
        val downloadsOn: Boolean = false,
        val hideOn: Boolean = false,
        val deleteOn: Boolean = false,
    ) {
        val count: Int get() = selection.size

        private val items: Collection<BrowseItem> get() = picked.values

        /** Mark unwatched, when everything ticked is watched; Mark watched otherwise. */
        val markUnwatched: Boolean get() = items.isNotEmpty() && items.all { it.watched }

        /** Add to watchlist…, when something ticked has the TMDB match a watchlist keeps. */
        val canWatchlist: Boolean get() = watchlistsOn && items.any { it.watchlistTitle() != null }

        /** Download, for movies on the server in use. */
        val canDownload: Boolean get() = downloadsOn && items.any { it.kind == ItemKind.Movie && it.here() != null }

        /** Remove from Continue watching, when a ticked movie is partway through. */
        val canRemoveFromContinue: Boolean get() = hideOn && items.any { it.kind == ItemKind.Movie && it.progress != null && it.here() != null }

        /** Delete…, for admins, for movies on the server in use: phones and tablets don't delete shows. */
        val canDelete: Boolean get() = deleteOn && items.any { it.kind == ItemKind.Movie && it.here() != null }

        /** More has something in it. */
        val hasMore: Boolean get() = canRemoveFromContinue || canDelete

        /** The ticked movies Delete… takes: those on the server in use. */
        val deletable: List<BrowseItem> get() = items.filter { it.kind == ItemKind.Movie && it.here() != null }

        /** Of the movies Delete… takes, those [plan] says go: not those no app manages, nor those an app that didn't answer holds. All of them before it's known. */
        fun deleting(plan: BulkDeletePlan?): List<BrowseItem> = if (plan == null) deletable else deletable.filter { m -> m.here()?.let(plan::goes) != false }

        /** Ticked movies only on other servers, which Delete… leaves out and says so. */
        val deleteLeftOut: Int get() = items.count { it.kind == ItemKind.Movie && it.here() == null }
    }

    private val _state = MutableStateFlow(State())
    val state: StateFlow<State> = _state.asStateFlow()

    /** Select: the mode, with [first] ticked when it came from a card's menu. */
    fun start(first: BrowseItem? = null) {
        _state.update {
            State(
                selecting = true,
                selection = if (first != null && first.selectable()) Selection<String>().tick(first.selectKey()) else Selection(),
                picked = if (first != null && first.selectable()) mapOf(first.selectKey() to first) else emptyMap(),
                watchlistsOn = watchlists.supported && library.severalAtOnce,
                downloadsOn = downloads.canDownload.value,
                hideOn = library.features().hideFromContinue,
                deleteOn = deletes.supported,
                message = it.message,
                undo = it.undo,
            )
        }
    }

    /** Cancel, or Back: the mode ends and nothing is ticked. */
    fun cancel() = _state.update { it.copy(selecting = false, selection = Selection(), picked = emptyMap(), choosing = null, deleting = null) }

    /** A press on a card while selecting: ticks it, or unticks it. */
    fun tick(item: BrowseItem) {
        if (!item.selectable()) return
        update { it.tick(item.selectKey()) }
    }

    /** Shift and a press: everything between the last card ticked by itself and [item], in the grid's order. */
    fun range(item: BrowseItem, listed: List<BrowseItem>) {
        if (!item.selectable()) return
        update { it.extendTo(item.selectKey(), listed.filter(BrowseItem::selectable).map(BrowseItem::selectKey)) }
    }

    /** Select all: what the grid has listed. */
    fun selectAll(listed: List<BrowseItem>) = update { it.selectAll(listed.filter(BrowseItem::selectable).map(BrowseItem::selectKey)) }

    /**
     * The grid's list changed: what it no longer lists leaves the selection,
     * and the ticked cards take the grid's latest data (a mark, a progress).
     */
    fun listed(items: List<BrowseItem>) {
        listing = items.associateBy(BrowseItem::selectKey)
        val s = _state.value
        if (!s.selecting) return
        val kept = s.selection.keepListed(listing.keys)
        val picked = kept.keys.mapNotNull { k -> listing[k]?.let { k to it } }.toMap()
        if (kept === s.selection && picked == s.picked) return
        _state.update { it.copy(selection = kept, picked = picked) }
    }

    private var listing: Map<String, BrowseItem> = emptyMap()

    private fun update(change: (Selection<String>) -> Selection<String>) {
        val s = _state.value
        if (!s.selecting) return
        val next = change(s.selection)
        val full = next.full && !s.selection.full
        _state.update {
            it.copy(
                selection = next,
                picked = next.keys.mapNotNull { k -> (listing[k] ?: it.picked[k])?.let { item -> k to item } }.toMap(),
                message = if (full) SelectWords.FULL else it.message,
                undo = if (full) null else it.undo,
            )
        }
    }

    /**
     * Mark watched or Mark unwatched, on every server that has each title;
     * [marked] shows the ticks on the grid at once.
     */
    fun mark(watched: Boolean, marked: (keys: Set<String>, watched: Boolean) -> Unit = { _, _ -> }) {
        val s = _state.value
        val items = s.picked.values.toList()
        if (items.isEmpty() || s.busy) return
        val byServer = linkedMapOf<String?, Picked>()
        for (item in items) {
            val copies = (listOf(item.where.serverId to item.id) + item.where.copies.map { it.serverId to it.id }).distinctBy { it.first }
            for ((server, id) in copies) {
                val now = byServer[server] ?: Picked()
                byServer[server] = if (item.kind == ItemKind.Movie) now.copy(movies = now.movies + id) else now.copy(shows = now.shows + id)
            }
        }
        val keys = s.picked.keys.toSet()
        finish(busy = true)
        marked(keys, watched)
        viewModelScope.launch {
            val tokens = mutableListOf<Pair<String?, String>>()
            var failure: Throwable? = null
            for ((server, picked) in byServer) {
                attempt { library.at(server)?.markSeveral(if (watched) SeveralMark.Watched else SeveralMark.Unwatched, picked) }
                    .onSuccess { r -> r?.undo?.let { tokens += server to it } }
                    .onFailure { if (failure == null) failure = it }
            }
            val movies = items.count { it.kind == ItemKind.Movie }
            val shows = items.count { it.kind == ItemKind.Show }
            val done = media.watchmy.client.model.MarkedSeveral(movies, shows, 0, movies + shows, 0)
            val text = failure?.let(::errorMessage) ?: SeveralWords.marked(done, watched)
            if (failure != null) marked(keys, !watched)
            say(text, Undo.Marks(tokens).takeIf { tokens.isNotEmpty() && failure == null })
        }
    }

    /** Remove from Continue watching: the ticked movies partway through, on the server in use. */
    fun removeFromContinue() {
        val s = _state.value
        val movies = s.picked.values.filter { it.kind == ItemKind.Movie && it.progress != null }.mapNotNull { it.here() }
        if (movies.isEmpty() || s.busy) return
        val elsewhere = s.picked.values.count { it.kind == ItemKind.Movie && it.progress != null && it.here() == null }
        finish(busy = true)
        viewModelScope.launch {
            attempt { library.markSeveral(SeveralMark.Hide, Picked(movies = movies)) }
                .onSuccess { r ->
                    say(listOfNotNull(SeveralWords.removedFromContinue(r), elsewhere.takeIf { it > 0 }?.let(SeveralWords::leftOut)).joinToString(". "), r.undo?.let { Undo.Marks(listOf(null to it)) })
                }
                .onFailure { say(errorMessage(it)) }
        }
    }

    /**
     * Add to watchlist…: straight to the person's only watchlist (Watchlist,
     * made now, when they have none), or the list of them to choose from.
     */
    fun addToWatchlist() {
        val s = _state.value
        if (s.picked.isEmpty() || s.busy) return
        _state.update { it.copy(busy = true) }
        viewModelScope.launch {
            attempt { watchlists.refresh() }
                .onSuccess { all ->
                    when (all.size) {
                        0 -> attempt { watchlists.create(WatchlistWords.FIRST) }.onSuccess { saveTo(it.id) }.onFailure { e -> _state.update { it.copy(busy = false, message = errorMessage(e)) } }
                        1 -> saveTo(all.single().id)
                        else -> _state.update { it.copy(busy = false, choosing = all) }
                    }
                }
                .onFailure { e -> _state.update { it.copy(busy = false, message = errorMessage(e)) } }
        }
    }

    /** The watchlist chooser closed without a choice. */
    fun stopChoosing() = _state.update { it.copy(choosing = null) }

    /** Saves the ticked titles to watchlist [id], in the order ticked. */
    fun saveTo(id: Long) {
        val s = _state.value
        val titles = s.selection.keys.mapNotNull { s.picked[it]?.watchlistTitle() }
        if (titles.isEmpty()) return
        val unmatched = s.picked.size - titles.size
        finish(busy = true)
        viewModelScope.launch {
            attempt { watchlists.saveSeveral(id, titles) }
                .onSuccess { r ->
                    val skipped = (unmatched + r.skipped).takeIf { it > 0 }?.let { "${SelectWords.number(it)} without a match ${if (it == 1) "was" else "were"} left out." }
                    say(listOfNotNull(SeveralWords.saved(r), skipped).joinToString(" "), r.undo?.let(Undo::Saved))
                }
                .onFailure { say(errorMessage(it)) }
        }
    }

    /** Download: each ticked movie on the server in use, at the Settings quality, after those already here. */
    fun download() {
        val s = _state.value
        val movies = s.picked.values.filter { it.kind == ItemKind.Movie }.mapNotNull { it.here() }
        if (movies.isEmpty() || s.busy) return
        val elsewhere = s.picked.values.count { it.kind == ItemKind.Movie && it.here() == null }
        finish(busy = true)
        viewModelScope.launch {
            val held = downloads.downloads.value.map { it.fileId }.toSet()
            val quality = downloads.settings.value.quality
            var started = 0
            var failure: Throwable? = null
            for (id in movies) {
                val file = attempt { library.movie(id).versions.firstOrNull()?.fileId }.getOrElse { failure = it; null } ?: continue
                if (file in held) continue
                attempt { downloads.download(DownloadChoice(file, quality)) }.onSuccess { started++ }.onFailure { failure = it }
                if (failure != null) break
            }
            val text = failure?.let(::errorMessage) ?: listOfNotNull(SeveralWords.downloading(started, 0), elsewhere.takeIf { it > 0 }?.let(SeveralWords::leftOut)).joinToString(". ")
            say(text)
        }
    }

    /** Delete…: the ticked movies on the server in use go to the delete dialog; the mode stays until it is confirmed. */
    fun delete() {
        val s = _state.value
        val movies = s.picked.values.filter { it.kind == ItemKind.Movie }.mapNotNull { it.here() }
        if (movies.isEmpty()) return
        _state.update { it.copy(deleting = Picked(movies = movies)) }
    }

    /** The delete dialog closed; [started] when it was confirmed, which ends the mode. */
    fun deleteClosed(started: Boolean) {
        if (started) finish(busy = false) else _state.update { it.copy(deleting = null) }
    }

    /** Undo on the message: puts back what the last action changed. */
    fun undo(reload: () -> Unit = {}) {
        val undo = _state.value.undo ?: return
        _state.update { it.copy(message = null, undo = null) }
        viewModelScope.launch {
            val result = attempt {
                when (undo) {
                    is Undo.Marks -> undo.tokens.forEach { (server, token) -> library.at(server)?.undoMarks(token) }
                    is Undo.Saved -> watchlists.undoSaved(undo.token)
                }
            }
            reload()
            result.onFailure { e -> _state.update { it.copy(message = if (e is ApiException && e.status == 410) e.message else errorMessage(e)) } }
        }
    }

    fun messageShown() = _state.update { it.copy(message = null, undo = null) }

    /** The mode ends: an action was taken. */
    private fun finish(busy: Boolean) = _state.update { it.copy(selecting = false, selection = Selection(), picked = emptyMap(), choosing = null, deleting = null, busy = busy, message = null, undo = null) }

    private fun say(text: String, undo: Undo? = null) = _state.update { it.copy(busy = false, message = text, undo = undo) }
}

/** The card's id on the server in use: its own, or its copy's there; null when only another server has it. */
internal fun BrowseItem.here(): Long? = if (where.serverId == null) id else where.copies.firstOrNull { it.serverId == null }?.id

/** The most a grid's Select all loads: what a selection holds. */
const val SELECT_ALL_UP_TO = MAX_SELECTION
