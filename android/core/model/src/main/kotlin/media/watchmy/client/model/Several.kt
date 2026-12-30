package media.watchmy.client.model

// Acting on several titles at once: marks, watchlists and deletes for a
// selection, and Mark watched up to here. The server does each in one call
// from API level 52 and answers with an Undo where nothing left the disk.

/** The server API level that acts on several titles in one call; below it nothing selects. */
const val SEVERAL_API_LEVEL = 52

/** Titles on one server, by kind: what one call for several takes. */
data class Picked(
    val movies: List<Long> = emptyList(),
    val shows: List<Long> = emptyList(),
    val episodes: List<Long> = emptyList(),
) {
    val size: Int get() = movies.size + shows.size + episodes.size

    fun isEmpty(): Boolean = size == 0

    operator fun plus(other: Picked) = Picked(movies + other.movies, shows + other.shows, episodes + other.episodes)
}

/** What a mark of several does: as Mark watched and Mark unwatched, and as Remove from Continue watching and its undo. */
enum class SeveralMark { Watched, Unwatched, Hide, Unhide }

/**
 * What a mark of several acted on and changed. [undo] puts back exactly
 * what was there, for a minute; null when nothing changed, for a preview,
 * and from a server that marks one title a call.
 */
data class MarkedSeveral(
    val movies: Int,
    val shows: Int,
    val episodes: Int,
    val changed: Int,
    val skipped: Int,
    val undo: String? = null,
)

/** What adding several titles to a watchlist did; [undo] as [MarkedSeveral.undo]. */
data class SavedSeveral(
    val changed: Int,
    val already: Int,
    val didNotFit: Int,
    val skipped: Int,
    val watchlist: Watchlist,
    val undo: String? = null,
)

/** An Undo that came too late: a minute passed, the server restarted, or it was used already. */
const val UNDO_EXPIRED = "It’s too late to undo that."

/**
 * Marks [picked] one title a call, as a server below [SEVERAL_API_LEVEL]
 * takes them, and says what changed: another server's copies, marked as a
 * single mark is. Hide and Unhide leave shows out, as the server does.
 */
suspend fun LibraryRepository.markOneByOne(mark: SeveralMark, picked: Picked): MarkedSeveral {
    var episodes = 0
    when (mark) {
        SeveralMark.Watched, SeveralMark.Unwatched -> {
            val watched = mark == SeveralMark.Watched
            picked.movies.forEach { markWatched(WatchTarget.Movie(it), watched) }
            picked.shows.forEach { markWatched(WatchTarget.Show(it), watched) }
            picked.episodes.forEach { markWatched(WatchTarget.Episode(it), watched); episodes++ }
        }
        SeveralMark.Hide -> {
            picked.movies.forEach { hideFromContinue(ContinueItem.Kind.Movie, it) }
            picked.episodes.forEach { hideFromContinue(ContinueItem.Kind.Episode, it); episodes++ }
        }
        SeveralMark.Unhide -> {
            picked.movies.forEach { showInContinue(ContinueItem.Kind.Movie, it) }
            picked.episodes.forEach { showInContinue(ContinueItem.Kind.Episode, it); episodes++ }
        }
    }
    val hiding = mark == SeveralMark.Hide || mark == SeveralMark.Unhide
    val shows = if (hiding) 0 else picked.shows.size
    return MarkedSeveral(picked.movies.size, shows, episodes, picked.movies.size + shows + episodes, if (hiding) picked.shows.size else 0)
}

/** The words of marks of several, of Mark watched up to here and of the delete's line. */
object SeveralWords {
    const val UP_TO_HERE = "Mark watched up to here"

    /** "This episode and the 15 before it", under Mark watched up to here; null while it is being counted. */
    fun upToHereLine(episodes: Int): String = when {
        episodes <= 1 -> "This episode"
        episodes == 2 -> "This episode and the one before it"
        else -> "This episode and the ${episodes - 1} before it"
    }

    /** A TV's question: "Mark 16 episodes watched?". */
    fun upToHereQuestion(episodes: Int): String = "Mark ${episodesWord(episodes)} watched?"

    /**
     * What Mark watched up to here covers, under a TV's question: "All of
     * Season 1, and Season 2 up to Episode 6. Specials aren't marked."
     */
    fun upToHereCovers(season: Int, episode: Int): String {
        val earlier = when (season) {
            1 -> null
            2 -> "All of Season 1"
            3 -> "All of Seasons 1 and 2"
            else -> "All of Seasons 1 to ${season - 1}"
        }
        val here = "Season $season up to Episode $episode"
        return (if (earlier == null) "$here." else "$earlier, and $here.") + " Specials aren’t marked."
    }

    /** After a mark of several: "16 episodes marked watched". */
    fun marked(m: MarkedSeveral, watched: Boolean): String {
        val what = titlesWord(m.movies, m.shows, m.episodes)
        return "$what marked ${if (watched) "watched" else "unwatched"}"
    }

    /** After Mark watched up to here: "16 episodes marked watched, up to S2 E6". */
    fun markedUpTo(m: MarkedSeveral, season: Int, episode: Int): String = "${episodesWord(m.episodes)} marked watched, up to S$season E$episode"

    /** After Remove from Continue watching: "3 removed from Continue watching". */
    fun removedFromContinue(m: MarkedSeveral): String = "${titlesWord(m.movies, 0, m.episodes)} removed from Continue watching"

    /** After Add to watchlist…: "Added 9 to Weekend", with what didn't go on. */
    fun saved(s: SavedSeveral): String {
        val parts = mutableListOf(
            when {
                s.changed > 0 -> "Added ${SelectWords.number(s.changed)} to ${s.watchlist.name}"
                s.already > 0 -> "Already on ${s.watchlist.name}"
                else -> "Nothing added to ${s.watchlist.name}"
            },
        )
        if (s.changed > 0 && s.already > 0) parts += "${SelectWords.number(s.already)} already there"
        if (s.didNotFit > 0) parts += "${SelectWords.number(s.didNotFit)} didn’t fit: a watchlist holds $MAX_WATCHLIST_TITLES"
        return parts.joinToString(". ") + "."
    }

    /** "Downloading 4 movies", once the app's queue has them. */
    fun downloading(movies: Int, episodes: Int): String = "Downloading ${titlesWord(movies, 0, episodes)}"

    /** Titles another server has only, left out of an action on the server in use: "2 on another server were left out." */
    fun leftOut(n: Int): String = if (n == 1) "1 on another server was left out." else "${SelectWords.number(n)} on another server were left out."

    fun episodesWord(n: Int): String = if (n == 1) "1 episode" else "${SelectWords.number(n)} episodes"

    fun moviesWord(n: Int): String = if (n == 1) "1 movie" else "${SelectWords.number(n)} movies"

    fun showsWord(n: Int): String = if (n == 1) "1 show" else "${SelectWords.number(n)} shows"

    /** "9 movies", "2 shows and 14 episodes": each kind that has some. */
    fun titlesWord(movies: Int, shows: Int, episodes: Int): String {
        val parts = buildList {
            if (movies > 0) add(moviesWord(movies))
            if (shows > 0) add(showsWord(shows))
            if (episodes > 0) add(episodesWord(episodes))
        }
        return when (parts.size) {
            0 -> "Nothing"
            1 -> parts[0]
            else -> parts.dropLast(1).joinToString(", ") + " and " + parts.last()
        }
    }
}
