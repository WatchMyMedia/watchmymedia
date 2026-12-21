package media.watchmy.client.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class LocalNetworkAccessTest {
    @Test fun `a dismissed question is not a refusal`() {
        assertEquals(LocalNetworkAnswer.Granted, localNetworkAnswer(granted = true, rationaleBefore = false, rationaleAfter = false))
        // The first "Don't allow" turns the rationale flag on.
        assertEquals(LocalNetworkAnswer.NotNow, localNetworkAnswer(granted = false, rationaleBefore = false, rationaleAfter = true))
        // The second turns it off again, and the system stops asking: settings is the only way.
        assertEquals(LocalNetworkAnswer.Blocked, localNetworkAnswer(granted = false, rationaleBefore = true, rationaleAfter = false))
        // Back or a tap outside changes nothing: asked again next time.
        assertEquals(LocalNetworkAnswer.Dismissed, localNetworkAnswer(granted = false, rationaleBefore = false, rationaleAfter = false))
        assertEquals(LocalNetworkAnswer.NotNow, localNetworkAnswer(granted = false, rationaleBefore = true, rationaleAfter = true))
    }

    @Test fun `asking that shows no question means the system has stopped asking`() {
        assertTrue("refused twice", stoppedAsking(LocalNetworkAnswer.Blocked, afterMs = 5_000, unansweredBefore = false))
        assertTrue("back before a question could be read", stoppedAsking(LocalNetworkAnswer.Dismissed, afterMs = 80, unansweredBefore = false))
        assertTrue("and again, on a slow device", stoppedAsking(LocalNetworkAnswer.Dismissed, afterMs = 900, unansweredBefore = true))
        assertFalse("read and dismissed", stoppedAsking(LocalNetworkAnswer.Dismissed, afterMs = 1_500, unansweredBefore = false))
        assertFalse("refused once", stoppedAsking(LocalNetworkAnswer.NotNow, afterMs = 80, unansweredBefore = true))
        assertFalse(stoppedAsking(LocalNetworkAnswer.Granted, afterMs = 80, unansweredBefore = true))
    }
}
