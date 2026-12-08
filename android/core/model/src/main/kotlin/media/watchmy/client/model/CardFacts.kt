package media.watchmy.client.model

import java.time.LocalDate
import java.time.temporal.ChronoUnit
import java.time.format.TextStyle
import java.util.Locale

/*
 * What a card says about a title beyond its name, from servers at
 * [REDESIGN_API_LEVEL]: the same words on the phone, the tablet and the TV,
 * as the Apple apps word them.
 */

/** "4 episodes left"; "Watched" once none are; null when the server doesn't say. */
fun BrowseItem.episodesLeftLine(): String? {
    if (kind != ItemKind.Show) return null
    val left = unwatchedCount ?: return null
    return if (left == 0) "Watched" else plural(left, "episode") + " left"
}

/**
 * When the show's next episode airs: "New episode today", "New episode
 * tomorrow", "New episode Thursday" within the week, else "New episode
 * Dec 3"; null without a date, or for one already past.
 */
fun nextEpisodeLine(iso: String?, today: LocalDate = LocalDate.now()): String? {
    val date = parseDate(iso) ?: return null
    val days = ChronoUnit.DAYS.between(today, date)
    return when {
        days < 0 -> null
        days == 0L -> "New episode today"
        days == 1L -> "New episode tomorrow"
        days in 2..6 -> "New episode " + date.dayOfWeek.getDisplayName(TextStyle.FULL, Locale.ENGLISH)
        else -> "New episode " + monthDay(date)
    }
}

/** "3 seasons", or the episodes left when they are known: what a show's poster says under its title. */
fun BrowseItem.showLine(): String? = episodesLeftLine() ?: seasonCount?.let { plural(it, "season") }

/**
 * What a title's card carries on its picture on the TV. A show's: [left],
 * the episodes it has left, from two up (nothing for one left, so a show of
 * one episode carries none); [watched], the tick, once none are left of
 * episodes it has (a show with no files gets none); and
 * [progress], the share of its episodes watched, while it is started and not
 * finished. It counts episodes, not minutes, so an episode half watched
 * doesn't move it. A server that doesn't count them (below
 * [REDESIGN_API_LEVEL]) gives a show no count and no bar, as a movie has.
 * A movie's: its tick and its place in it, as before.
 */
data class CardMarks(val left: Int? = null, val watched: Boolean = false, val progress: Float? = null, val episodesLeft: Int? = null) {
    /**
     * What TalkBack says for them with the title: "6 episodes left", and
     * "1 episode left" too, which draws no count ([episodesLeft], a show's
     * episodes left whatever is drawn); "Watched"; null for nothing.
     */
    val spoken: String?
        get() = when {
            watched -> "Watched"
            episodesLeft != null && episodesLeft > 0 -> plural(episodesLeft, "episode") + " left"
            else -> null
        }
}

/** This card's [CardMarks]. */
fun BrowseItem.cardMarks(): CardMarks {
    val left = unwatchedCount
    if (kind != ItemKind.Show || left == null) return CardMarks(watched = watched, progress = progress?.takeIf { kind != ItemKind.Show && it > 0f })
    val episodes = episodeCount ?: 0
    val seen = episodes - left
    return CardMarks(
        left = left.takeIf { it >= 2 },
        // A show with no episode files has none left and none watched: no tick.
        watched = left == 0 && episodes > 0,
        progress = if (episodes > 0 && seen > 0 && left > 0) seen.toFloat() / episodes else null,
        episodesLeft = left.takeIf { episodes > 0 },
    )
}

/** "Watched Nov 12": when a title was watched to the end; null when it isn't, or the server doesn't say. */
fun WatchProgress.watchedLine(today: LocalDate = LocalDate.now()): String? {
    if (!completed) return null
    val at = updatedAtMs ?: return null
    val date = java.time.Instant.ofEpochMilli(at).atZone(java.time.ZoneId.systemDefault()).toLocalDate()
    return "Watched " + when (ChronoUnit.DAYS.between(date, today)) {
        0L -> "today"
        1L -> "yesterday"
        else -> if (date.year == today.year) monthDay(date) else formatDate(date.toString())
    }
}

/** "Nov 3, 2026": when a file came into the library, for File details; null when the server doesn't say. */
fun MediaVersion.addedLine(): String? = addedAtMs?.let { formatDate(java.time.Instant.ofEpochMilli(it).atZone(java.time.ZoneId.systemDefault()).toLocalDate().toString()) }
