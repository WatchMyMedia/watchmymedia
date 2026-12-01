package media.watchmy.client.core.data

import app.cash.turbine.test
import java.util.concurrent.TimeUnit
import kotlin.time.Duration.Companion.seconds
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import media.watchmy.client.core.data.TestServer.Companion.json
import media.watchmy.client.model.LibraryChange
import media.watchmy.client.model.StreamQuality
import media.watchmy.client.model.VIEWING_LIMITS_API_LEVEL
import okhttp3.mockwebserver.MockResponse
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/**
 * The person's highest quality, which an admin's viewing limits set: it
 * comes with the sign-in and from auth/me, every quality read stops there,
 * and saving the limits (library.changed for every library) reads it again.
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

    @Test
    fun `saved limits read the account again, and every page reloads`() = runBlocking {
        signIn(VIEWING_LIMITS_API_LEVEL, "4K")
        assertEquals(StreamQuality.Uhd, h.services.preferences.qualityCap.value)
        // The admin lowers it to SD and saves: the server tells the person's apps. Later they lift it.
        h.server.always("GET /api/auth/me", json("""{"id":2,"name":"viewer","isAdmin":false,"maxQuality":"SD"}"""))
        h.server.on(
            "GET /api/events",
            stream("event: ping\ndata: {}\n\nevent: library.changed\ndata: {\"libraryId\":0}\n\n"),
            stream("event: ping\ndata: {}\n\nevent: library.changed\ndata: {}\n\n").setHeadersDelay(1, TimeUnit.SECONDS),
        )
        h.services.library.libraryChanges.test(timeout = 10.seconds) {
            assertEquals(LibraryChange.Everything, awaitItem())
            withTimeout(5_000) { h.services.preferences.qualityCap.first { it == StreamQuality.Sd } }
            h.server.always("GET /api/auth/me", json("""{"id":2,"name":"viewer","isAdmin":false}"""))
            assertEquals(LibraryChange.Everything, awaitItem())
            cancelAndIgnoreRemainingEvents()
        }
        withTimeout(5_000) { h.services.preferences.qualityCap.first { it == null } }
        assertNull(h.services.preferences.qualityCap.value)
    }

    @Test
    fun `a library's own change reads nothing of the account`() = runBlocking {
        signIn(VIEWING_LIMITS_API_LEVEL, "1080p")
        val asked = h.server.requests("GET /api/auth/me").size
        h.server.on("GET /api/events", stream("event: ping\ndata: {}\n\nevent: library.changed\ndata: {\"libraryId\":3}\n\n"))
        h.services.library.libraryChanges.test(timeout = 5.seconds) {
            assertEquals(LibraryChange(libraries = setOf(3)), awaitItem())
            cancelAndIgnoreRemainingEvents()
        }
        delay(200)
        assertEquals(asked, h.server.requests("GET /api/auth/me").size)
    }

    private fun stream(body: String) = MockResponse().setHeader("Content-Type", "text/event-stream").setBody(body)
}
