package media.watchmy.client.model

import media.watchmy.client.model.DownloadQuality.P1080
import media.watchmy.client.model.DownloadQuality.P480
import media.watchmy.client.model.DownloadQuality.P720
import media.watchmy.client.model.StreamQuality.Auto
import media.watchmy.client.model.StreamQuality.FullHd
import media.watchmy.client.model.StreamQuality.Hd
import media.watchmy.client.model.StreamQuality.Low
import media.watchmy.client.model.StreamQuality.Original
import media.watchmy.client.model.StreamQuality.Sd
import media.watchmy.client.model.StreamQuality.Uhd
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** The person's highest quality, as an admin's viewing limits set it, and what each picker then offers. */
class QualityCapTest {
    @Test
    fun `the server's words name the step at their height`() {
        assertEquals(StreamQuality.Uhd, StreamQuality.capOf("4K"))
        assertEquals(StreamQuality.FullHd, StreamQuality.capOf("1080p"))
        assertEquals(StreamQuality.Hd, StreamQuality.capOf("720p"))
        assertEquals(StreamQuality.Sd, StreamQuality.capOf("SD"))
        // Absent is any; a word this app doesn't know is left to the server, which caps the play anyway.
        assertNull(StreamQuality.capOf(null))
        assertNull(StreamQuality.capOf("8K"))
    }

    @Test
    fun `the player's menu stops at the cap, with Automatic and Original kept`() {
        assertEquals(StreamQuality.entries.toList(), StreamQuality.offered(auto = true, cap = Uhd))
        assertEquals(listOf(Auto, Original, FullHd, Hd, Sd, Low), StreamQuality.offered(auto = true, cap = FullHd))
        assertEquals(listOf(Original, Hd, Sd, Low), StreamQuality.offered(auto = false, cap = Hd))
        assertEquals(listOf(Auto, Original, Sd, Low), StreamQuality.offered(auto = true, cap = Sd))
        assertEquals(StreamQuality.offered(auto = false), StreamQuality.offered(auto = false, cap = null))
    }

    @Test
    fun `a step above the cap reads as the cap`() {
        assertEquals(StreamQuality.Hd, StreamQuality.Uhd.within(StreamQuality.Hd))
        assertEquals(StreamQuality.Sd, StreamQuality.FullHd.within(StreamQuality.Sd))
        assertEquals(StreamQuality.Low, StreamQuality.Low.within(StreamQuality.Sd))
        assertEquals(StreamQuality.Hd, StreamQuality.Hd.within(StreamQuality.Hd))
        assertEquals(StreamQuality.Auto, StreamQuality.Auto.within(StreamQuality.Sd))
        assertEquals(StreamQuality.Original, StreamQuality.Original.within(StreamQuality.Sd))
        assertEquals(StreamQuality.Uhd, StreamQuality.Uhd.within(null))
    }

    @Test
    fun `downloads offer nothing above the cap`() {
        val all = DownloadQuality.entries.toList()
        assertEquals(all, DownloadQuality.offered(Uhd))
        assertEquals(all, DownloadQuality.offered(FullHd))
        assertEquals(listOf(DownloadQuality.Original, P720, P480), DownloadQuality.offered(Hd))
        assertEquals(listOf(DownloadQuality.Original, P480), DownloadQuality.offered(Sd))
        assertEquals(all, DownloadQuality.offered(null))
        assertEquals(P720, P1080.within(Hd))
        assertEquals(P480, P1080.within(Sd))
        assertEquals(DownloadQuality.Original, DownloadQuality.Original.within(Sd))
    }

    @Test
    fun `the download sheet leaves out the server's options above the cap`() {
        fun option(q: DownloadQuality) = DownloadOption(q, PlaybackMode.Transcode, StreamProtocol.Hls, 1_000, estimated = true)
        val plan = DownloadPlan(7, 60_000, DownloadQuality.entries.map(::option), emptyList(), emptyList())
        assertEquals(listOf(DownloadQuality.Original, DownloadQuality.P480), plan.within(StreamQuality.Sd).options.map { it.quality })
        assertSame(plan, plan.within(null))
    }

    @Test
    fun `servers say the person's quality from level 38`() {
        assertEquals(38, VIEWING_LIMITS_API_LEVEL)
        assertTrue(ServerFeatures(VIEWING_LIMITS_API_LEVEL).qualityCap)
        assertFalse(ServerFeatures(VIEWING_LIMITS_API_LEVEL - 1).qualityCap)
    }
}
