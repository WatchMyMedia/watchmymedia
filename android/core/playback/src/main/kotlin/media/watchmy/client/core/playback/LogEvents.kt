package media.watchmy.client.core.playback

import kotlin.math.abs
import media.watchmy.client.core.playback.player.LoadLog
import media.watchmy.client.core.playback.player.PlayerFault
import media.watchmy.client.model.LogEvent
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.StreamQuality

/** How many events the server reads of one report. */
internal const val REPORT_EVENTS = 20

/** How many are held for the next reports: three reports' worth. */
internal const val KEPT_EVENTS = 60

/** Why a quality changed when the person changed it. */
internal const val PICKED = "picked in the player"

/** Why it went back when Automatic's new stream didn't play. */
internal const val NEW_STREAM_FAILED = "the new stream failed"

/** What came of an error: the player tries again by itself, the app loads the stream again, or playback stopped. */
internal enum class AfterError { Retried, Reloaded, Stopped }

/** What one report took with it; [back] puts it back, when the report got no usable answer. */
internal class Told(val events: List<LogEvent>, val back: () -> Unit)

/**
 * What a player tells the server's log while an admin has detailed logging
 * on: six kinds of event, sent with the play's own reports, and nothing of
 * the device. One of these is made for a play when the answer to its report
 * asks ([heard]), and let go when an answer doesn't. Until then a controller
 * holds none, so telling one (`log?.waiting()`) costs nothing.
 *
 * It serves files, recordings and Live TV. The counts of waits and the start
 * time in the reports are taken elsewhere and stay as they are, whether or
 * not events go with them. On the player's thread only, as [position] reads it.
 */
internal class LogEvents(
    private val clock: Clock,
    /** When the play's first picture came, if it has, by [Clock.elapsedMs]. */
    shownAt: Long? = null,
    /** How long that took from asking for the play; null when playback waited for the viewer meanwhile. */
    tookMs: Long? = null,
    /** What the player does as this is made. */
    status: PlayerStatus = PlayerStatus.Playing,
    /** Where the picture is in the title, ms; null in a channel, which has no such place. */
    private val position: () -> Long? = { null },
) : LoadLog {
    /** An event held, and when it happened. */
    private class Kept(var at: Long, var event: LogEvent)

    private var kept = mutableListOf<Kept>()
    private var showing = shownAt != null

    /** The picture stood still already when this was made. Since when isn't known, so that wait isn't told. */
    private var standing = showing && status in WAITING

    /** Set by [playing], which is called several times a second, until something else is told. */
    private var moving = false

    /** The person has it paused, or it is over: the picture is meant to stand still. */
    private var resting = status == PlayerStatus.Paused
    private var waitSince: Long? = null
    private var waitAt: Long? = null
    private var waitJumped = false

    /** During a wait: since when the player says it plays, though its position hasn't moved yet. */
    private var readyAt: Long? = null

    /** The last jump, until the picture moves again. */
    private var jumpedAt: Long? = null

    /** The errors told that nobody is known to have got past, by code: each is told once and not for every try. */
    private val tried = LinkedHashMap<String, Kept>()

    /** The one the app loads the stream again for. */
    private var reloading: Kept? = null

    /** The sound and the subtitles as last seen. */
    private val tracks = HashMap<LogEvent.Track, Any?>()

    /** Set by an answer that asks, so the next report brings events; a report that failed clears it ([heard]). */
    var asked = false

    init {
        if (shownAt != null && clock.elapsedMs() - shownAt < FRESH_MS) started(tookMs, shownAt)
    }

    private fun keep(event: LogEvent, at: Long = clock.elapsedMs()): Kept {
        val one = Kept(at, event)
        // Full, the newest is left out: what came first says what caused the rest.
        if (kept.size < KEPT_EVENTS) kept += one
        return one
    }

    private fun started(tookMs: Long?, at: Long = clock.elapsedMs()) {
        if (tookMs != null && tookMs > 0) keep(LogEvent(LogEvent.Kind.Started, tookMs = tookMs), at)
    }

    /**
     * The play's first picture is up, [tookMs] after it was asked for; null
     * when that wasn't timed. While the player's [status] is that it still
     * loads, the picture stands still.
     */
    fun showed(tookMs: Long?, status: PlayerStatus) {
        if (showing) return
        showing = true
        started(tookMs)
        movedPast(tried.values)
        sees(status)
    }

    /**
     * What the player does now, told as often as the controller looks. With
     * [moved] false it says it plays and its position stands where it
     * stopped, which may be one more moment of the same wait.
     */
    fun sees(status: PlayerStatus, moved: Boolean = true) = when (status) {
        PlayerStatus.Playing -> playing(moved)
        in WAITING -> waiting()
        // Under an error's message nobody waits; the error itself is told by who handled it.
        else -> paused()
    }

    private fun playing(moved: Boolean) {
        if (moving || !showing) return
        if (!moved) {
            if (readyAt == null) readyAt = clock.elapsedMs()
            return
        }
        moving = true
        resting = false
        // It stood still by itself and moves: what was wrong here was got past. After a jump or a pause only a stream loaded
        // again is known to be; any other error stays as it was told, and the same one from here on is another.
        val stood = (waitSince != null || standing) && jumpedAt == null
        movedPast(if (stood) tried.values else tried.values.filter { it === reloading })
        endWait()
        jumpedAt = null
    }

    /** The picture stands still, waiting for more; again while it already does is the same wait. A player only waits when it means to play. */
    fun waiting() {
        resting = false
        beginWait()
    }

    private fun beginWait() {
        moving = false
        readyAt = null
        if (!showing || standing || waitSince != null) return
        val now = clock.elapsedMs()
        waitSince = now
        waitAt = place()
        waitJumped = jumpedAt.let { it != null && now - it < AFTER_JUMP_MS }
    }

    /** The person paused, or playback is over: so is a wait. */
    fun paused() {
        moving = false
        resting = true
        endWait()
    }

    private fun endWait() {
        val since = waitSince
        val until = readyAt ?: clock.elapsedMs()
        waitSince = null
        readyAt = null
        standing = false
        if (since == null || until - since < WAIT_MS) return
        keep(LogEvent(LogEvent.Kind.Waited, tookMs = until - since, positionMs = waitAt, afterJump = true.takeIf { waitJumped }), until)
    }

    /** To another place, by the person or the app; in a channel with neither, back to live. */
    fun jumped(fromMs: Long? = null, toMs: Long? = null) {
        val now = clock.elapsedMs()
        val again = kept.lastOrNull()?.takeIf { it.event.kind == LogEvent.Kind.Jumped && now - it.at < JUMP_MS }
        val from = (again?.event?.positionMs ?: fromMs)?.coerceAtLeast(0)
        val to = toMs?.coerceAtLeast(0)
        when {
            from == null || to == null -> if (again == null) keep(LogEvent(LogEvent.Kind.Jumped), now)
            // Presses this close together are one jump, and one that ends where it began is none.
            abs(to - from) < JUMP_MS -> if (again == null) return else kept -= again
            again == null -> keep(LogEvent(LogEvent.Kind.Jumped, positionMs = from, toMs = to), now)
            else -> {
                again.at = now
                again.event = again.event.copy(toMs = to)
            }
        }
        moving = false
        // A wait for where the last jump went goes on as one for where this one goes; one that began by itself stays where it was.
        if (waitJumped) waitAt = to
        // That is no getting past an error, and the same one where it went is another.
        tried.clear()
        jumpedAt = now
    }

    /** Nothing when either isn't known, or they are the same. */
    fun quality(from: StreamQuality?, to: StreamQuality?, why: String? = null) {
        if (from == null || to == null || from == to) return
        keep(LogEvent(LogEvent.Kind.Quality, from = from.shortLabel, to = to.shortLabel, why = why?.takeIf { it.isNotBlank() }))
    }

    /**
     * The sound or subtitles as they are, [id] null for no subtitles: told
     * when that isn't what it was, whoever changed it. A track with no
     * [label] isn't listed yet, and is told once it is.
     */
    fun track(track: LogEvent.Track, id: Any?, label: String?) {
        if (id != null && label.isNullOrBlank()) return
        if (track in tracks && tracks[track] != id) keep(LogEvent(LogEvent.Kind.Track, track = track, to = label ?: OFF))
        tracks[track] = id
    }

    /**
     * An error the player reported; null (one the app found itself) is none.
     * Tried again, it is told without `recovered` and only once, until it is
     * known to be got past ([gotPast], or the picture moves). Returns whether
     * it is a new one.
     */
    fun error(fault: PlayerFault?, then: AfterError): Boolean {
        if (fault == null) return false
        val code = fault.code.take(CODE_CHARS)
        val event = LogEvent(LogEvent.Kind.Error, code = code, message = fault.words?.takeIf { it.isNotBlank() }?.let(::cut), positionMs = place())
        val before = tried[code]
        if (then == AfterError.Stopped) {
            tried -= code
            stopOn(event, before)
            return true
        }
        val error = before ?: keep(event)
        tried[code] = error
        // The player's own tries leave the picture as it is; the app's take it away, which is a wait unless the person has it paused.
        if (then == AfterError.Reloaded) {
            reloading = error
            if (!resting) beginWait()
        }
        return before == null
    }

    override fun loadFailed(fault: PlayerFault): Boolean = error(fault, AfterError.Retried)

    override fun gotPast(code: String) {
        tried.remove(code.take(CODE_CHARS))?.recovered()
    }

    /** The picture moves on: past [errors], and with nothing left to get past. */
    private fun movedPast(errors: Collection<Kept>) {
        errors.forEach { it.recovered() }
        tried.clear()
        reloading = null
    }

    private fun Kept.recovered() {
        event = event.copy(recovered = true)
    }

    /** The app gave up and says so: a wait is over, and playback stopped on the error it was loading the stream again after. */
    fun gaveUp() = stopOn(reloading?.event, reloading)

    private fun stopOn(event: LogEvent?, told: Kept?) {
        moving = false
        endWait()
        reloading = null
        // Not sent yet as one tried again, it is told as this alone.
        if (told != null) kept -= told
        if (event != null) keep(event.copy(recovered = false))
    }

    /** What the next report takes, oldest first; null after one that failed. [last]: the play's last report, which ends a wait. */
    fun take(last: Boolean = false): Told? {
        if (last) endWait()
        if (!asked) return null
        val now = clock.elapsedMs()
        // A jump just made waits for the next report, as the next press may be part of it.
        val growing = !last && kept.lastOrNull().let { it != null && it.event.kind == LogEvent.Kind.Jumped && now - it.at < JUMP_MS }
        val sent = kept.take(minOf(REPORT_EVENTS, if (growing) kept.size - 1 else kept.size))
        kept = kept.drop(sent.size).toMutableList()
        return Told(sent.map { it.event.copy(agoMs = now - it.at) }) {
            // Reports can overlap, so the first to fail may not have taken the oldest.
            kept = (sent + kept).sortedBy { it.at }.take(KEPT_EVENTS).toMutableList()
        }
    }

    /** For the channel that directly follows this one, while the server asks: a new one, with nothing of this one's. [shownAt]: when its picture came, if it is already up. */
    fun next(shownAt: Long? = null): LogEvents = LogEvents(clock, shownAt, position = position).also { it.asked = asked }

    private fun place(): Long? = position()?.coerceAtLeast(0)

    private companion object {
        /** A first picture can be up while the rest still loads. */
        val WAITING = setOf(PlayerStatus.Loading, PlayerStatus.Buffering)

        const val OFF = "off"

        /** A picture that stands still for less isn't told as a wait. */
        const val WAIT_MS = 500L

        /** Jumps this close together are one, as held keys and quick presses are; and one no longer than this goes nowhere. */
        const val JUMP_MS = 1_000L

        /** A wait this soon after a jump is for where it went, unless the picture has moved since. */
        const val AFTER_JUMP_MS = 10_000L

        /** A first picture up to this old is still told when the server first asks: reports come up to 10 s apart. */
        const val FRESH_MS = 15_000L

        const val CODE_CHARS = 100

        /** The player's words are sent up to here, cut between words: the server cleans them whole and keeps 200. */
        const val WORDS_CHARS = 500

        fun cut(words: String): String {
            if (words.length <= WORDS_CHARS) return words
            val space = words.lastIndexOf(' ', WORDS_CHARS)
            return words.take(if (space > 0) space else WORDS_CHARS)
        }
    }
}

/**
 * What a player tells after a report's answer: [log] as it was, one from
 * [make] when the server has just asked, or null when it doesn't want any.
 *
 * With no usable answer ([asks] null) what the report took is kept, and the
 * next report goes without events: a server that was put back to a version
 * that refuses them then answers it, and asks no more.
 */
internal inline fun heard(log: LogEvents?, asks: Boolean?, told: Told?, make: () -> LogEvents): LogEvents? {
    if (asks == null) {
        told?.back?.invoke()
        log?.asked = false
        return log
    }
    return if (asks) (log ?: make()).also { it.asked = true } else null
}
