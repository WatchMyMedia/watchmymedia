package media.watchmy.client.core.playback.player

import java.io.File
import java.net.SocketTimeoutException
import java.util.concurrent.TimeUnit
import okhttp3.Cache
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class MediaHttpTest {
    private val server = MockWebServer()

    @After
    fun tearDown() = server.shutdown()

    @Test
    fun `the players share the app's connections but not its queue or cache`() {
        val shared = OkHttpClient.Builder().cache(Cache(File(System.getProperty("java.io.tmpdir"), "wmm-media-http-test"), 1_000_000)).build()
        val media = mediaHttpClient(shared)
        assertSame("one connection pool", shared.connectionPool, media.connectionPool)
        assertNotSame("segments don't queue the API's calls", shared.dispatcher, media.dispatcher)
        assertNull("media is never cached", media.cache)
        assertFalse("no redirect between http and https", media.followSslRedirects)
        assertEquals(15_000, media.connectTimeoutMillis)
        assertEquals("a response may take 45 s to start", 45_000, media.readTimeoutMillis)
        assertTrue("then 10 s between bytes", media.networkInterceptors.any { it is BodyGapTimeout })
    }

    // The server sends a kilobyte every 2 s: never the 5 s a response may
    // take to start, always more than the 300 ms allowed between bytes.
    // Media3 reads a SocketTimeoutException as a network timeout and asks
    // again.
    @Test
    fun `a body that stops part way fails after the gap, not the first-byte wait`() {
        server.enqueue(MockResponse().setBody(Buffer().write(ByteArray(3 * 1024))).throttleBody(1024, 2, TimeUnit.SECONDS))
        val media = mediaHttpClient(OkHttpClient(), firstByteMs = 5_000, bodyGapMs = 300)
        val started = System.nanoTime()
        media.newCall(Request(server.url("/api/playback/abc/seg00012.m4s"))).execute().use { response ->
            assertEquals(200, response.code)
            assertThrows(SocketTimeoutException::class.java) { response.body.bytes() }
        }
        val tookMs = (System.nanoTime() - started) / 1_000_000
        assertTrue("timed out after $tookMs ms, want well under the 4 s the whole body takes", tookMs < 1_500)
    }

    @Test
    fun `a response may take longer than the gap to start`() {
        server.enqueue(MockResponse().setBody("segment").setHeadersDelay(1, TimeUnit.SECONDS))
        val media = mediaHttpClient(OkHttpClient(), firstByteMs = 5_000, bodyGapMs = 300)
        media.newCall(Request(server.url("/api/playback/abc/seg00012.m4s"))).execute().use { response ->
            assertEquals("segment", response.body.string())
        }
    }

    @Test
    fun `the next request on the connection gets the first-byte wait again`() {
        server.enqueue(MockResponse().setBody("first"))
        server.enqueue(MockResponse().setBody("second").setHeadersDelay(1, TimeUnit.SECONDS))
        val media = mediaHttpClient(OkHttpClient(), firstByteMs = 5_000, bodyGapMs = 300)
        for (name in listOf("first", "second")) {
            media.newCall(Request(server.url("/api/playback/abc/$name"))).execute().use { response ->
                assertEquals(name, response.body.string())
            }
        }
        server.takeRequest()
        assertEquals("the same connection", 1, server.takeRequest().sequenceNumber)
    }
}
