package media.watchmy.client.model

import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import java.time.temporal.TemporalAccessor
import java.util.Locale
import kotlin.math.roundToLong

/** "S03 E07". */
fun episodeCode(season: Int, episode: Int): String = String.format(Locale.ROOT, "S%02d E%02d", season, episode)

// TMDB names an episode "Episode 3" until it has a title of its own. A line
// that already gives the number would then say it twice ("S03 E03 ·
// Episode 3"), so lines that put a title beside its number take it from here.
private val NUMBERED = Regex("""episode\s+0*(\d+)""", RegexOption.IGNORE_CASE)

/**
 * The episode's own title: "" when it has none, or when it only says
 * "Episode N" for its own [number]. "Episode 27" on S02 E03 stays, as it
 * says something the number doesn't.
 */
fun ownEpisodeTitle(title: String?, number: Int?): String {
    val t = title?.trim().orEmpty()
    val n = NUMBERED.matchEntire(t)?.groupValues?.get(1)?.toIntOrNull()
    return if (n != null && n == number) "" else t
}

/** "S03 E07 · The Long Dark"; "S03 E07" while the episode has no title of its own. */
fun episodeCodeTitle(season: Int, episode: Int, title: String?): String =
    listOf(episodeCode(season, episode), ownEpisodeTitle(title, episode)).filter { it.isNotEmpty() }.joinToString(" · ")

/** "7. The Long Dark" with ". " as the [separator]; "Episode 7" while the episode has no title of its own. */
fun numberedEpisodeTitle(number: Int, title: String?, separator: String): String =
    ownEpisodeTitle(title, number).ifEmpty { null }?.let { "$number$separator$it" } ?: "Episode $number"

/**
 * A Continue watching subtitle, "S03E07 The Long Dark" as the server sends
 * it, without the title when it only says "Episode N" for its own [episode]:
 * "S03E03" for the server's "S03E03 Episode 3".
 */
fun continueSubtitle(subtitle: String?, episode: Int?): String? {
    val code = subtitle?.let { LEADING_CODE.find(it) } ?: return subtitle
    return if (ownEpisodeTitle(subtitle.substring(code.range.last + 1), episode).isEmpty()) code.groupValues[1] else subtitle
}

private val LEADING_CODE = Regex("""^\s*(S\d+\s*E\d+)\s*[·:–-]?\s*""", RegexOption.IGNORE_CASE)

/** "1:02:03" or "52:10" for a player clock. */
fun formatClock(ms: Long): String {
    val total = (ms.coerceAtLeast(0) / 1000)
    val h = total / 3600
    val m = total / 60 % 60
    val s = total % 60
    return if (h > 0) String.format(Locale.ROOT, "%d:%02d:%02d", h, m, s) else String.format(Locale.ROOT, "%d:%02d", m, s)
}

/** "1 h 12 min" or "23 min". */
fun formatDuration(ms: Long): String {
    val minutes = (ms.coerceAtLeast(0) / 60_000.0).roundToLong()
    val h = minutes / 60
    val m = minutes % 60
    return when {
        h > 0 && m > 0 -> "$h h $m min"
        h > 0 -> "$h h"
        else -> "$m min"
    }
}

/** "23 min left". */
fun formatRemaining(ms: Long): String = "${formatDuration(ms)} left"

/** "18.4 TB", "740 GB". */
fun formatBytes(bytes: Long): String {
    if (bytes < 1024) return "$bytes B"
    val units = listOf("KB", "MB", "GB", "TB", "PB")
    var v = bytes.toDouble()
    var i = -1
    while (v >= 1024 && i < units.lastIndex) {
        v /= 1024
        i++
    }
    return if (v >= 100) String.format(Locale.ROOT, "%.0f %s", v, units[i]) else String.format(Locale.ROOT, "%.1f %s", v, units[i])
}

/** "just now", "12 min ago", "3 h ago", "yesterday", "4 days ago", "2 weeks ago". */
fun formatAgo(thenMs: Long, nowMs: Long = System.currentTimeMillis()): String {
    val diff = (nowMs - thenMs).coerceAtLeast(0) / 1000
    return when {
        diff < 60 -> "just now"
        diff < 3600 -> "${diff / 60} min ago"
        diff < 86_400 -> "${diff / 3600} h ago"
        diff < 2 * 86_400 -> "yesterday"
        diff < 14 * 86_400 -> "${diff / 86_400} days ago"
        diff < 60 * 86_400 -> "${diff / (7 * 86_400)} weeks ago"
        else -> "${diff / (30 * 86_400)} months ago"
    }
}

/*
 * Dates and counts sit in the app's English sentences ("Aired Oct 21"), so
 * they are written in English whatever the device's language, with the
 * formatters made once.
 */
private val MONTH_DAY: DateTimeFormatter = DateTimeFormatter.ofPattern("MMM d", Locale.ENGLISH)
private val FULL_DATE: DateTimeFormatter = DateTimeFormatter.ofPattern("MMM d, yyyy", Locale.ENGLISH)

/** An ISO date ("2026-10-28", or the start of a date-time) as a [LocalDate]; null when it is not one. */
fun parseDate(iso: String?): LocalDate? =
    iso?.takeIf { it.length >= 10 }?.let { runCatching { LocalDate.parse(it.take(10)) }.getOrNull() }

/** "Oct 17, 2026". */
fun formatDate(iso: String?): String? = parseDate(iso)?.format(FULL_DATE)

/** "Nov 4". */
fun monthDay(iso: String?): String? = parseDate(iso)?.format(MONTH_DAY)

/** [date] as "Oct 12", in English. */
fun monthDay(date: TemporalAccessor): String = MONTH_DAY.format(date)

/**
 * A day relative to [today]: "today", "yesterday", "3 days ago" in the last
 * week, otherwise "Oct 21" (with the year when it is not this year). Future
 * days read the same way: "Nov 4".
 */
fun formatDay(iso: String?, today: LocalDate = LocalDate.now()): String? {
    val date = parseDate(iso) ?: return null
    val days = ChronoUnit.DAYS.between(date, today)
    return when {
        days == 0L -> "today"
        days == 1L -> "yesterday"
        days in 2..6 -> "$days days ago"
        date.year == today.year -> date.format(MONTH_DAY)
        else -> date.format(FULL_DATE)
    }
}

/** "Aired yesterday", "Aired Oct 21" or "Airs Nov 4"; null without a date. */
fun airedLabel(iso: String?, today: LocalDate = LocalDate.now()): String? {
    val date = parseDate(iso) ?: return null
    val day = formatDay(iso, today) ?: return null
    return if (date.isAfter(today)) "Airs $day" else "Aired $day"
}

/** "3,418". */
fun formatCount(n: Int): String = String.format(Locale.US, "%,d", n)

/** "1 season", "3 seasons", "3,418 episodes". */
fun plural(n: Int, one: String, many: String = one + "s"): String = "${formatCount(n)} ${if (n == 1) one else many}"

/** "8.1", which the screens draw after a star; null for no rating. */
fun formatRating(rating: Double?): String? = rating?.takeIf { it > 0 }?.let { String.format(Locale.ROOT, "%.1f", it) }

/**
 * TMDB's [rating] where a title's facts show a score: only while it has
 * none of the review scores the server chose ([reviews]), which take its
 * place ([scoresLine]).
 */
fun formatRating(rating: Double?, reviews: List<ReviewScore>): String? = if (reviews.isEmpty()) formatRating(rating) else null

/**
 * The star in a movie's or show's facts, TMDB's score: only while the title
 * has none of the review scores the admin chose ([reviews]), which take its
 * place ([scoresLine]). Worded by the server ([tmdb], from the level review
 * scores came in): its number after the star, its words for TalkBack. A
 * server before that sends only [rating], drawn and read as the star always
 * was. Null with neither.
 */
fun tmdbStar(tmdb: ReviewScore?, rating: Double?, reviews: List<ReviewScore>): TmdbStar? = when {
    reviews.isNotEmpty() -> null
    tmdb != null -> TmdbStar(tmdb.display, tmdb.spoken)
    else -> formatRating(rating)?.let { TmdbStar(it) }
}

/** TMDB's score after a title's star ([tmdbStar]). */
data class TmdbStar(
    /** "7.8", drawn after the star. */
    val display: String,
    /** "The Movie Database, 7.8 out of 10" for TalkBack; null where the server doesn't word it, and the star reads as it always has. */
    val spoken: String? = null,
)

/**
 * Review scores as a line of their own: "RT 92% · RT Audience 88% · IMDb
 * 7.8 · Metacritic 73". The server words each score and the app only joins
 * them, in the order sent. Each score is drawn whole, its label then its
 * number, with the dot after it, so a line that wraps ends on a dot and
 * never splits a score. Null for no scores, where the facts keep TMDB's
 * star ([tmdbStar]).
 */
fun scoresLine(reviews: List<ReviewScore>): ScoresLine? = reviews.takeIf { it.isNotEmpty() }?.let { all ->
    ScoresLine(
        all.mapIndexed { i, r -> ScoresLine.Score(r.label, r.display, dot = i < all.lastIndex) },
        spoken = all.joinToString("; ") { it.spoken },
    )
}

/** A line of review scores ([scoresLine]). */
data class ScoresLine(
    val scores: List<Score>,
    /** The line as TalkBack reads it: "Rotten Tomatoes, 92 percent; IMDb, 7.8 out of 10". */
    val spoken: String,
) {
    /** "RT" and "92%", drawn together and never split, with a [dot] after them for all but the last score. */
    data class Score(val label: String, val display: String, val dot: Boolean)
}
