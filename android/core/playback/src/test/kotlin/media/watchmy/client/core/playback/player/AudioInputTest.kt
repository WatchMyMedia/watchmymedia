package media.watchmy.client.core.playback.player

import androidx.annotation.OptIn
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** A FLAC decoder is asked for input buffers as large as the stream's frames: Android's own takes 32 KiB. */
@OptIn(UnstableApi::class)
class AudioInputTest {
    /** Media3's initialization data for FLAC in MP4 or Matroska: "fLaC", then a STREAMINFO block. */
    private fun streamInfo(maxBlock: Int, maxFrame: Int, rate: Int, channels: Int, bits: Int): ByteArray {
        val b = ByteArray(8 + 34)
        "fLaC".toByteArray(Charsets.US_ASCII).copyInto(b)
        b[4] = 0x80.toByte() // the last metadata block, a STREAMINFO
        b[7] = 34
        val s = 8
        b[s] = (maxBlock shr 8).toByte()
        b[s + 1] = maxBlock.toByte()
        b[s + 2] = (maxBlock shr 8).toByte()
        b[s + 3] = maxBlock.toByte()
        b[s + 7] = (maxFrame shr 16).toByte()
        b[s + 8] = (maxFrame shr 8).toByte()
        b[s + 9] = maxFrame.toByte()
        b[s + 10] = (rate shr 12).toByte()
        b[s + 11] = (rate shr 4).toByte()
        b[s + 12] = (((rate and 0xf) shl 4) or ((channels - 1) shl 1) or ((bits - 1) shr 4)).toByte()
        b[s + 13] = (((bits - 1) and 0xf) shl 4).toByte()
        return b
    }

    @Test
    fun `the largest frame comes from STREAMINFO`() {
        // What ffmpeg wrote for 5.1 at 24 bits in 4608-sample frames: the frame a Streamer's decoder refused.
        assertEquals(82_581, flacMaxFrameBytes(listOf(streamInfo(4608, 82_581, 48_000, 6, 24))))
        assertEquals(20_761, flacMaxFrameBytes(listOf(streamInfo(1152, 20_761, 48_000, 6, 24))))
    }

    @Test
    fun `an unknown largest frame is the block uncompressed, with room for headers`() {
        val size = flacMaxFrameBytes(listOf(streamInfo(4608, 0, 48_000, 6, 24)))!!
        assertEquals(4608 * 6 * 3 + 16 * 6 + 64, size)
        assertEquals(4096 * 2 * 2 + 16 * 2 + 64, flacMaxFrameBytes(listOf(streamInfo(4096, 0, 44_100, 2, 16))))
    }

    @Test
    fun `no STREAMINFO, no size`() {
        assertNull(flacMaxFrameBytes(emptyList()))
        assertNull(flacMaxFrameBytes(listOf(ByteArray(12))))
        assertNull(flacMaxFrameBytes(listOf(streamInfo(4608, 82_581, 48_000, 6, 24).copyOf(30))))
        val vorbisComment = streamInfo(4608, 82_581, 48_000, 6, 24).also { it[4] = 4 }
        assertNull(flacMaxFrameBytes(listOf(vorbisComment)))
    }

    @Test
    fun `only FLAC raises the size, and never lowers Media3's`() {
        val flac = Format.Builder().setSampleMimeType(MimeTypes.AUDIO_FLAC).setInitializationData(listOf(streamInfo(4608, 82_581, 48_000, 6, 24))).build()
        val smaller = Format.Builder().setSampleMimeType(MimeTypes.AUDIO_FLAC).setInitializationData(listOf(streamInfo(1152, 20_761, 48_000, 6, 24))).build()
        val eac3 = Format.Builder().setSampleMimeType(MimeTypes.AUDIO_E_AC3).build()
        assertEquals(82_581, audioInputSize(Format.NO_VALUE, listOf(flac)))
        assertEquals("the largest of the stream's formats", 82_581, audioInputSize(Format.NO_VALUE, listOf(smaller, flac)))
        assertEquals(100_000, audioInputSize(100_000, listOf(flac)))
        assertEquals(Format.NO_VALUE, audioInputSize(Format.NO_VALUE, listOf(eac3)))
        assertEquals("FLAC without STREAMINFO", Format.NO_VALUE, audioInputSize(Format.NO_VALUE, listOf(Format.Builder().setSampleMimeType(MimeTypes.AUDIO_FLAC).build())))
    }
}
