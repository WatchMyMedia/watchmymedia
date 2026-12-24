package media.watchmy.client.core.playback.player

import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.ParserException
import androidx.media3.common.PlaybackException
import androidx.media3.common.util.UnstableApi
import androidx.media3.common.util.Util
import androidx.media3.datasource.DataSourceException
import androidx.media3.datasource.HttpDataSource
import androidx.media3.exoplayer.ExoPlaybackException
import androidx.media3.exoplayer.source.LoadEventInfo
import androidx.media3.exoplayer.source.MediaLoadData
import java.io.IOException

/** The error the player stopped on, as the log is told it. */
@OptIn(UnstableApi::class)
internal fun faultOf(error: PlaybackException): PlayerFault {
    val cause = error.cause
    val words = when ((error as? ExoPlaybackException)?.type) {
        ExoPlaybackException.TYPE_RENDERER -> wordsOf(error)
        // "Source error" says nothing; what the load met does.
        ExoPlaybackException.TYPE_SOURCE, null -> if (cause is IOException) wordsOf(cause) else error.message
        else -> error.message
    }
    return PlayerFault(error.errorCodeName, words)
}

/**
 * The renderer that failed, what it was playing and whether the device says
 * it can. Media3's own message has the whole format, and with it the name
 * the file gives the track, which is often the release's or a person's.
 */
@OptIn(UnstableApi::class)
private fun wordsOf(error: ExoPlaybackException): String {
    val format = error.rendererFormat
    return listOfNotNull(
        error.rendererName,
        format?.sampleMimeType,
        format?.codecs,
        format?.takeIf { it.width > 0 && it.height > 0 }?.let { "${it.width}x${it.height}" },
        format?.channelCount?.takeIf { it > 0 }?.let { "$it channels" },
        format?.sampleRate?.takeIf { it > 0 }?.let { "$it Hz" },
        format?.let { "format_supported=${Util.getFormatSupportString(error.rendererFormatSupport)}" },
    ).joinToString()
}

/** A load's error, with the code the player gives when it stops on the same one. */
@OptIn(UnstableApi::class)
internal fun faultOf(error: IOException): PlayerFault = PlayerFault(PlaybackException.getErrorCodeName(codeOf(error)), wordsOf(error))

@OptIn(UnstableApi::class)
private fun codeOf(error: IOException): Int = when {
    error is DataSourceException -> error.reason
    error is ParserException && error.dataType == C.DATA_TYPE_MEDIA ->
        if (error.contentIsMalformed) PlaybackException.ERROR_CODE_PARSING_CONTAINER_MALFORMED else PlaybackException.ERROR_CODE_PARSING_CONTAINER_UNSUPPORTED
    error is ParserException && error.dataType == C.DATA_TYPE_MANIFEST ->
        if (error.contentIsMalformed) PlaybackException.ERROR_CODE_PARSING_MANIFEST_MALFORMED else PlaybackException.ERROR_CODE_PARSING_MANIFEST_UNSUPPORTED
    else -> PlaybackException.ERROR_CODE_IO_UNSPECIFIED
}

/**
 * What a load met: the status, what the parser couldn't read, or the kind of
 * network error by Java's name for it. Not the network error's own message,
 * which has the server's address in it and the device's.
 */
@OptIn(UnstableApi::class)
private fun wordsOf(error: IOException): String? = when (error) {
    is HttpDataSource.InvalidResponseCodeException -> "HTTP ${error.responseCode}"
    // Media3 quotes the playlist's line it couldn't read, and the addresses in it carry the media token.
    is ParserException -> if (error.dataType == C.DATA_TYPE_MANIFEST) error.message?.substringBefore(" in #") else error.message
    else -> {
        val names = generateSequence<Throwable>(error) { it.cause }.map { it.javaClass }.filter { it.name.startsWith("java") }
        // The first that says more than IOException: under a SocketTimeoutException is only the socket that it closed.
        (names.firstOrNull { it != IOException::class.java } ?: names.firstOrNull())?.simpleName
    }
}

/**
 * The loads that failed and may be tried again: [log] is told each, and that
 * it was got past once the next load of its kind came (the next segment after
 * a segment, the next playlist after a playlist). A file the player reads
 * itself is one load to its end, so there it is known only when that fails
 * again further on. Made only while somebody asks. What one stream's loads do
 * says nothing of another's, so a new one starts it over, and the last events
 * of the old one, which come after that, are left out.
 */
@OptIn(UnstableApi::class)
internal class FailedLoads(val log: LoadLog) {
    /** The load an error was on: its number, its kind and how much of it had come. */
    private class Failed(val id: Long, val kind: Pair<Int, Int>, val bytes: Long)

    /** By the error's code. */
    private val loads = HashMap<String, Failed>()

    /** Loads are numbered in the order they begin, a retry as its first try: the stream's begin after this one. */
    private var after = 0L

    fun failed(error: IOException, info: LoadEventInfo, load: MediaLoadData) {
        if (info.loadTaskId < after) return
        val fault = faultOf(error)
        val before = loads[fault.code]
        if (before != null && before.id == info.loadTaskId && before.bytes < info.bytesLoaded) log.gotPast(fault.code)
        if (log.loadFailed(fault)) loads[fault.code] = Failed(info.loadTaskId, load.kind(), info.bytesLoaded)
    }

    fun came(info: LoadEventInfo, load: MediaLoadData) {
        if (loads.isEmpty() || info.loadTaskId < after) return
        val kind = load.kind()
        val past = loads.filterValues { it.kind == kind }.keys
        loads -= past
        past.forEach(log::gotPast)
    }

    fun newStream() {
        loads.clear()
        after = LoadEventInfo.getNewId()
    }

    private fun MediaLoadData.kind() = dataType to trackType
}
