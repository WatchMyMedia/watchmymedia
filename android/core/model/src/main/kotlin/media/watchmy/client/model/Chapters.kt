package media.watchmy.client.model

/**
 * The level whose decisions carry a file's chapters ([PlaybackDecision.chapters]),
 * on a play and on a download's details.
 */
const val CHAPTERS_API_LEVEL = 45

/**
 * Where one of a file's chapters starts, in the file's time, and its name
 * when the file gives it a real one: the server sends none for "Chapter 03",
 * a time or a bare number, and the scrubber then draws the mark alone.
 */
data class Chapter(val startMs: Long, val name: String? = null)

/**
 * [raw] as the scrubber uses it: earliest first, inside the file's
 * [durationMs] (when known), one chapter a start, and a blank name as none.
 * A file with fewer than two chapters has none to show, as the server says.
 */
fun chaptersOf(raw: List<Chapter>, durationMs: Long): List<Chapter> {
    val kept = raw
        .filter { it.startMs >= 0 && (durationMs <= 0 || it.startMs < durationMs) }
        .sortedBy { it.startMs }
        .groupBy { it.startMs }
        .map { (start, same) -> Chapter(start, same.firstNotNullOfOrNull { c -> c.name?.trim()?.takeIf { it.isNotEmpty() } }) }
    return if (kept.size < 2) emptyList() else kept
}

/** The chapter playing at [positionMs]: the last to start at or before it, or -1 before the first. */
fun List<Chapter>.indexAt(positionMs: Long): Int = indexOfLast { it.startMs <= positionMs }

/** Where chapter [index] ends: the next one's start, or the file's end. */
fun List<Chapter>.endOf(index: Int, durationMs: Long): Long = getOrNull(index + 1)?.startMs ?: durationMs

/** Where the scrubber marks a chapter: each start but one at the very beginning, which the track's own start shows. */
fun List<Chapter>.markStarts(): List<Long> = mapNotNull { c -> c.startMs.takeIf { it > 0 } }

/**
 * What the scrubber adds for TalkBack after the time: ", chapter 4 of 8,
 * The lighthouse", or without the name for a chapter that has none; empty
 * for a file without chapters, or before the first one starts.
 */
fun chapterDescription(chapters: List<Chapter>, positionMs: Long): String {
    val i = chapters.indexAt(positionMs)
    if (i < 0) return ""
    val name = chapters[i].name?.let { ", $it" }.orEmpty()
    return ", chapter ${i + 1} of ${chapters.size}$name"
}

/**
 * The chapter start a held seek from [fromMs] to [toMs] passes or lands on,
 * the nearest to [fromMs]: where it stops for a moment. [fromMs] itself is
 * never one, so a seek that stopped there moves on; nor is a start at the
 * very beginning, where a seek back stops anyway.
 */
fun List<Chapter>.stopBetween(fromMs: Long, toMs: Long): Long? = when {
    toMs > fromMs -> firstOrNull { it.startMs in (fromMs + 1)..toMs }?.startMs
    toMs < fromMs -> lastOrNull { it.startMs in toMs until fromMs && it.startMs > 0 }?.startMs
    else -> null
}
