package media.watchmy.client.core.playback.player

import android.content.Context
import android.os.Handler
import androidx.annotation.OptIn
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.Renderer
import androidx.media3.exoplayer.audio.AudioRendererEventListener
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.audio.MediaCodecAudioRenderer
import androidx.media3.exoplayer.mediacodec.MediaCodecAdapter
import androidx.media3.exoplayer.mediacodec.MediaCodecInfo
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector

/**
 * The renderers every play uses: Media3's, with an audio renderer that asks
 * a FLAC decoder for input buffers as large as the stream's frames
 * ([SizedInputAudioRenderer]).
 */
@OptIn(UnstableApi::class)
internal open class PlayerRenderersFactory(context: Context) : DefaultRenderersFactory(context) {
    override fun buildAudioRenderers(
        context: Context,
        extensionRendererMode: Int,
        mediaCodecSelector: MediaCodecSelector,
        enableDecoderFallback: Boolean,
        audioSink: AudioSink,
        eventHandler: Handler,
        eventListener: AudioRendererEventListener,
        out: ArrayList<Renderer>,
    ) {
        val start = out.size
        super.buildAudioRenderers(context, extensionRendererMode, mediaCodecSelector, enableDecoderFallback, audioSink, eventHandler, eventListener, out)
        val i = (start until out.size).firstOrNull { out[it].javaClass == MediaCodecAudioRenderer::class.java } ?: return
        // Made after Media3's, so the sink reports to this one.
        out[i] = SizedInputAudioRenderer(context, codecAdapterFactory, mediaCodecSelector, enableDecoderFallback, eventHandler, eventListener, audioSink)
    }
}

/**
 * Media3 gives a FLAC decoder no input size when the FLAC comes in MP4 (HLS
 * segments included) or Matroska, so the codec keeps its own: Android's
 * software FLAC decoder takes 32 KiB, and Media3 skips a larger frame as a
 * codec error. A Google TV Streamer given 5.1 in 4608-sample frames, which
 * servers before 3.2 sent, lost frames of up to 82 KB in loud scenes and
 * then stopped. Codec2 takes a larger size when one is asked for: this asks
 * for the largest frame the stream's STREAMINFO allows.
 */
@OptIn(UnstableApi::class)
internal class SizedInputAudioRenderer(
    context: Context,
    codecAdapterFactory: MediaCodecAdapter.Factory,
    mediaCodecSelector: MediaCodecSelector,
    enableDecoderFallback: Boolean,
    eventHandler: Handler?,
    eventListener: AudioRendererEventListener?,
    audioSink: AudioSink,
) : MediaCodecAudioRenderer(context, codecAdapterFactory, mediaCodecSelector, enableDecoderFallback, eventHandler, eventListener, audioSink) {
    override fun getCodecMaxInputSize(codecInfo: MediaCodecInfo, format: Format, streamFormats: Array<out Format>): Int =
        audioInputSize(super.getCodecMaxInputSize(codecInfo, format, streamFormats), listOf(format) + streamFormats)
}

/**
 * The input size to ask an audio decoder for: [size] (Media3's, or
 * [Format.NO_VALUE]), raised to the largest FLAC frame [formats] allow.
 */
@OptIn(UnstableApi::class)
internal fun audioInputSize(size: Int, formats: List<Format>): Int {
    val flac = formats.filter { it.sampleMimeType == MimeTypes.AUDIO_FLAC }.mapNotNull { flacMaxFrameBytes(it.initializationData) }.maxOrNull()
    return if (flac == null) size else maxOf(size, flac)
}

/**
 * The most bytes one frame of a FLAC stream takes, from the STREAMINFO in
 * Media3's initialization data ("fLaC", then the metadata blocks, for MP4
 * and Matroska alike): its maximum frame size, or where that is not known
 * (0), the largest block's samples uncompressed with room for the headers.
 * Null without a STREAMINFO. At most 16 MiB.
 */
internal fun flacMaxFrameBytes(initializationData: List<ByteArray>): Int? {
    val d = initializationData.firstOrNull() ?: return null
    if (d.size < 8 + 34 || String(d, 0, 4, Charsets.US_ASCII) != "fLaC" || (d[4].toInt() and 0x7f) != 0) return null
    fun u(i: Int) = d[8 + i].toInt() and 0xff
    val maxBlock = (u(2) shl 8) or u(3)
    val maxFrame = (u(7) shl 16) or (u(8) shl 8) or u(9)
    val channels = ((u(12) shr 1) and 0x7) + 1
    val bits = (((u(12) and 1) shl 4) or (u(13) shr 4)) + 1
    val size = if (maxFrame > 0) maxFrame else maxBlock * channels * ((bits + 7) / 8) + 16 * channels + 64
    return size.coerceIn(0, 16 shl 20).takeIf { it > 0 }
}
