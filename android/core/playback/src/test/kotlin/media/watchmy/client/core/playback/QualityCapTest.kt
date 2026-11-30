package media.watchmy.client.core.playback

import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.StreamQuality
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Test

/** A person an admin limited to a highest quality: the player's menu stops there, and nothing above it is asked for. */
class QualityCapTest {
    private val h = Harness(quality = StreamQuality.Uhd)

    @After
    fun tearDown() = h.release()

    private val request = PlayRequest(1, null, "Harbor Lights", "S03 E07 · The Long Dark")

    @Test
    fun theMenuStopsAtTheCapAndASavedStepAboveItPlaysAtIt() {
        h.prefs.qualityCap.value = StreamQuality.Hd
        h.start(request, decision())
        val asked = h.gateway.decisions.single()
        assertEquals(StreamQuality.Hd, asked.quality)
        assertEquals(720, asked.profile.maxHeight)
        assertEquals(StreamQuality.Hd, h.state.quality)
        assertEquals(listOf(StreamQuality.Auto, StreamQuality.Original, StreamQuality.Hd, StreamQuality.Sd, StreamQuality.Low), h.state.qualities)
    }

    @Test
    fun aStepAboveTheCapPickedElsewherePlaysAtTheCap() {
        h.prefs.qualityCap.value = StreamQuality.Sd
        h.start(request, decision())
        // A Cast Connect sender's pick, which the menu here never offers.
        h.controller.selectQuality(StreamQuality.FullHd)
        h.run()
        assertEquals(StreamQuality.Sd, h.gateway.decisions.last().quality)
        assertEquals(StreamQuality.Sd, h.state.quality)
    }

    @Test
    fun withoutACapEveryStepIsOffered() {
        h.start(request, decision())
        assertEquals(StreamQuality.Uhd, h.gateway.decisions.single().quality)
        assertEquals(StreamQuality.entries.toList(), h.state.qualities)
    }
}
