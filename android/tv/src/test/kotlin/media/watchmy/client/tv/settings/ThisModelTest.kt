package media.watchmy.client.tv.settings

import org.junit.Assert.assertEquals
import org.junit.Test

/** What Settings calls the TV it runs on. */
class ThisModelTest {
    @Test fun `a Fire TV is one in words, with Amazon's code beside it for whoever reads a report`() {
        assertEquals("Fire TV (AFTKRT)", thisModel(fireTv = true, model = "AFTKRT"))
        for (nothing in listOf(null, "", " ")) assertEquals("Fire TV", thisModel(fireTv = true, model = nothing))
    }

    @Test fun `any other TV goes by its model`() {
        assertEquals("Google TV Streamer", thisModel(fireTv = false, model = "Google TV Streamer"))
    }
}
