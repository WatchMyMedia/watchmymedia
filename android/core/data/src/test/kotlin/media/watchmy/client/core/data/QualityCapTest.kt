package media.watchmy.client.core.data

import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import media.watchmy.client.core.data.TestServer.Companion.json
import media.watchmy.client.model.StreamQuality
import media.watchmy.client.model.VIEWING_LIMITS_API_LEVEL
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/**
 * The person's highest quality, which an admin's viewing limits set: it
 * comes with the sign-in and from auth/me, and every quality read stops there.
 */
class QualityCapTest {
    private val h = Harness()

    @After
    fun tearDown() = h.close()

    private fun signIn(level: Int, maxQuality: String?) = runBlocking {
        h.services.servers.select(h.testServer.copy(apiLevel = level))
        val quality = maxQuality?.let { ""","maxQuality":"$it"""" }.orEmpty()
        h.server.on("POST /api/auth/login", json("""{"id":2,"name":"viewer","isAdmin":false,"sessionId":"86e0d90b273fc14a","token":"tok-viewer"$quality}"""))
        h.server.always("GET /api/auth/me", json("""{"id":2,"name":"viewer","isAdmin":false$quality}"""))
        h.services.auth.signIn("viewer", "fixture-viewer-1")
        h.services.awaitIdle()
    }

    @Test
    fun `the sign-in's highest quality caps the saved quality without changing it`() = runBlocking {
        signIn(VIEWING_LIMITS_API_LEVEL, "720p")
        val preferences = h.services.preferences
        assertEquals(StreamQuality.Hd, preferences.qualityCap.value)
        preferences.setQuality(StreamQuality.Uhd)
        preferences.setMobileQuality(StreamQuality.FullHd)
        assertEquals(StreamQuality.Hd, preferences.quality.value)
        assertEquals(StreamQuality.Hd, preferences.device.value.mobileQuality)
        // Steps under it, Automatic and Original are left as they are.
        preferences.setQuality(StreamQuality.Sd)
        assertEquals(StreamQuality.Sd, preferences.quality.value)
        preferences.setQuality(StreamQuality.Original)
        assertEquals(StreamQuality.Original, preferences.quality.value)
        // What was saved stays, for when the limit is lifted.
        preferences.setQuality(StreamQuality.Uhd)
        h.services.awaitWrites()
        assertEquals("2160", LocalStore.decode(h.dataStore.data.first()).quality)
    }

    @Test
    fun `below the level that sends it, nothing is capped`() = runBlocking {
        signIn(VIEWING_LIMITS_API_LEVEL - 1, "SD")
        h.services.preferences.setQuality(StreamQuality.Uhd)
        assertNull(h.services.preferences.qualityCap.value)
        assertEquals(StreamQuality.Uhd, h.services.preferences.quality.value)
    }
}
