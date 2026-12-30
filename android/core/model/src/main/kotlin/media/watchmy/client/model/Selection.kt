package media.watchmy.client.model

import java.text.NumberFormat
import java.util.Locale

// Selecting several titles on a page, to act on all of them at once: the
// rules a page's selection follows, the same as the web app's and the Apple
// apps'. A selection belongs to the page that drew it; a key is whatever the
// page tells its titles apart by (a card's key, an episode's id).

/** The most one selection holds: what the server takes in one call. */
const val MAX_SELECTION = 500

/**
 * The titles ticked on a page. [keys] are in the order they were ticked,
 * which is the order a range or Select all adds them in. [anchor] is the
 * last title ticked by itself, where a range starts. [full] is set when
 * something more was asked for while it held [MAX_SELECTION].
 */
data class Selection<K>(
    val keys: List<K> = emptyList(),
    val anchor: K? = null,
    val full: Boolean = false,
) {
    val size: Int get() = keys.size

    fun isEmpty(): Boolean = keys.isEmpty()

    operator fun contains(key: K): Boolean = key in keys

    /** Ticks a title, or unticks it. A tick by itself is where the next range starts. */
    fun tick(key: K): Selection<K> {
        if (key in keys) return copy(keys = keys - key, full = false)
        if (keys.size >= MAX_SELECTION) return copy(full = true)
        return Selection(keys + key, anchor = key, full = false)
    }

    /**
     * A Shift-click: everything between the anchor and [key], in the order
     * [listed] has them, both ends included. A range adds; it never unticks,
     * and it leaves the anchor where it was. With no anchor listed it ticks
     * [key], which becomes the anchor.
     */
    fun extendTo(key: K, listed: List<K>): Selection<K> {
        val to = listed.indexOf(key)
        val from = anchor?.let(listed::indexOf) ?: -1
        if (to < 0) return this
        if (from < 0) return if (key in keys) copy(anchor = key) else tick(key)
        // Taken from the anchor's side, so a range cut short by the most keeps the titles nearest it.
        val run = if (from <= to) listed.subList(from, to + 1) else listed.subList(to, from + 1).asReversed()
        return add(run)
    }

    /** Select all: what the page lists, after what was ticked, up to the most a selection holds. */
    fun selectAll(listed: List<K>): Selection<K> = add(listed)

    /** Whether every title [listed] is ticked (or the selection is full), so Select all has nothing left to take. */
    fun allPicked(listed: List<K>): Boolean {
        if (keys.size >= MAX_SELECTION) return true
        val have = keys.toHashSet()
        return listed.all { it in have }
    }

    /**
     * What isn't listed any more isn't selected: a title that a filter, a
     * delete or a scan took out of the list leaves the selection, and the
     * anchor with it. The same selection when nothing left, so a page can
     * call it on every load.
     */
    fun keepListed(listed: Collection<K>): Selection<K> {
        val here = listed as? Set<K> ?: listed.toHashSet()
        val kept = keys.filter { it in here }
        val stays = anchor?.takeIf { it in here }
        if (kept.size == keys.size && stays == anchor) return this
        return Selection(kept, stays, full && kept.size >= MAX_SELECTION)
    }

    private fun add(these: List<K>): Selection<K> {
        val have = keys.toHashSet()
        val out = keys.toMutableList()
        var full = false
        for (k in these) {
            if (k in have) continue
            if (out.size >= MAX_SELECTION) {
                full = true
                break
            }
            have += k
            out += k
        }
        return copy(keys = out, full = full)
    }
}

/** The bar's words while selecting, the same on every app. */
object SelectWords {
    const val SELECT = "Select"
    const val SELECT_ALL = "Select all"
    const val CANCEL = "Cancel"
    const val SELECT_EPISODES = "Select episodes…"
    const val SELECT_EPISODES_TITLE = "Select episodes"
    const val MARK_WATCHED = "Mark watched"
    const val MARK_UNWATCHED = "Mark unwatched"

    /** A phone's bar has room for one word; it reads out as [ADD_TO_WATCHLIST]. */
    const val WATCHLIST = "Watchlist"
    const val ADD_TO_WATCHLIST = "Add to watchlist…"
    const val DOWNLOAD = "Download"
    const val MORE = "More"
    const val REMOVE_FROM_CONTINUE = "Remove from Continue watching"
    const val DELETE = "Delete…"
    const val UNDO = "Undo"
    const val STOP = "Stop"
    const val DISMISS = "Dismiss"

    /** What a tick past the most says. */
    val FULL = "$MAX_SELECTION is the most at once"

    /** "3 selected". */
    fun count(n: Int): String = "${number(n)} selected"

    /** "14 selected in 2 seasons", on a show's page when the selection spans seasons. */
    fun count(n: Int, seasons: Int): String = if (seasons > 1) "${count(n)} in $seasons seasons" else count(n)

    /** "Select all 236": the rest of a grid, beyond what it has loaded, up to the most. */
    fun selectAllOf(total: Int): String = "$SELECT_ALL ${number(total)}"

    /** "Select all of Season 2". */
    fun selectAllOf(seasonName: String): String = "$SELECT_ALL of $seasonName"

    /** "6 of 10", beside a season's box. */
    fun ofSeason(picked: Int, all: Int): String = "$picked of $all"

    /** What TalkBack reads for a card's box: "Select Example Movie, 2018". */
    fun selectTitle(title: String, year: Int?): String = if (year != null) "Select $title, $year" else "Select $title"

    fun number(n: Int): String = NumberFormat.getIntegerInstance(Locale.US).format(n)
}
