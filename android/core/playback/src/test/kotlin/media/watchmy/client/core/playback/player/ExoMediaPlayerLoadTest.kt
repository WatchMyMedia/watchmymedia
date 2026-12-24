package media.watchmy.client.core.playback.player

import android.os.Looper
import androidx.media3.common.Timeline
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.test.utils.WebServerDispatcher
import java.time.Duration
import java.util.Locale
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import media.watchmy.client.model.MediaToken
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okhttp3.mockwebserver.SocketPolicy
import okhttp3.OkHttpClient
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * A real ExoMediaPlayer loading a real file over HTTP (Media3's
 * WebServerDispatcher on MockWebServer): the requests go through the app's
 * OkHttp client (Media3's OkHttp data source) with the app's user agent and
 * the renewed media token in place of the URL's, the file is read to its
 * end, and a refusal comes back as its HTTP status. Robolectric has no
 * decoders, so no track is selected and the player ends: the decoder
 * failure itself is covered in ExoMediaPlayerTest.
 */
@androidx.annotation.OptIn(UnstableApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class ExoMediaPlayerLoadTest {
    private val context = RuntimeEnvironment.getApplication()
    private val server = MockWebServer()
    private lateinit var player: ExoMediaPlayer
    private val failures = mutableListOf<PlayerFailure>()

    @Before
    fun setUp() {
        val file = checkNotNull(javaClass.classLoader?.getResourceAsStream("h264-320x240.mp4")).use { it.readBytes() }
        server.dispatcher = WebServerDispatcher.forResources(
            listOf(WebServerDispatcher.Resource.Builder().setPath("/api/files/1/stream").setData(file).supportsRangeRequests(true).build()),
        )
        server.start()
        player = ExoMediaPlayer(context, "WatchMyMedia/test (androidtv; Android 15)", mediaHttpClient(OkHttpClient()))
        player.setListener(object : MediaPlayer.Listener {
            override fun onChanged() = Unit

            override fun onError(failure: PlayerFailure) {
                failures += failure
            }
        })
    }

    @After
    fun tearDown() {
        player.release()
        server.shutdown()
    }

    @Test
    fun `a file loads over the app's client with the renewed token and plays to its end`() {
        val base = server.url("/").toString().trimEnd('/')
        player.updateMediaToken(MediaToken("fresh token", Long.MAX_VALUE, serverUrl = base))
        player.load(source("$base/api/files/1/stream?play=a1&access_token=old"))
        until("the file to end") { player.phase == PlayerPhase.Ended }
        assertTrue(failures.isEmpty())

        val request = checkNotNull(server.takeRequest(5, TimeUnit.SECONDS))
        assertEquals("WatchMyMedia/test (androidtv; Android 15)", request.getHeader("User-Agent"))
        val url = checkNotNull(request.requestUrl)
        assertEquals("/api/files/1/stream", url.encodedPath)
        assertEquals("a1", url.queryParameter("play"))
        assertEquals("The renewed token, not the URL's", listOf("fresh token"), url.queryParameterValues("access_token"))
    }

    @Test
    fun `a refused file comes back as its HTTP status`() {
        val base = server.url("/").toString().trimEnd('/')
        player.load(source("$base/api/files/2/stream?access_token=t"))
        until("the player to fail") { failures.isNotEmpty() }
        val failure = failures.single()
        assertEquals(PlayerFailure.Kind.Http, failure.kind)
        assertEquals(404, failure.httpStatus)
    }

    /**
     * An event playlist as the server serves it:
     * live, with EXT-X-START where the asked-for frame is. Its segments never
     * answer, so the player stays paused on the timeline the playlists give.
     * The app loads it where the asked-for frame is in the session; Media3
     * keeps an explicit start, 0 included, over the playlist's default.
     */
    @Test
    fun `an event playlist keeps counting from the stream's start once its head is trimmed`() {
        val trimmed = AtomicBoolean(false)
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse =
                if (request.requestUrl?.encodedPath?.endsWith("index.m3u8") == true) {
                    MockResponse().setHeader("Content-Type", "application/vnd.apple.mpegurl").setBody(eventPlaylist(if (trimmed.get()) 1 else 0))
                } else {
                    MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)
                }
        }
        val base = server.url("/").toString().trimEnd('/')
        // The session began on the keyframe 6 s before the frame asked for.
        player.load(source("$base/api/playback/s1/index.m3u8", hls = true, live = true, playWhenReady = false, startPositionMs = 6_000))
        val media3 = checkNotNull(player.media3)
        until("the playlist's timeline") { !media3.currentTimeline.isEmpty && !media3.currentTimeline.getWindow(0, Timeline.Window()).isPlaceholder }
        assertEquals("The tag is the window's default", 6_000L, media3.currentTimeline.getWindow(0, Timeline.Window()).defaultPositionMs)
        assertEquals(6_000L, player.positionMs)

        // The server trims the first segment: Media3's window moves on 4 s.
        trimmed.set(true)
        until("the trimmed playlist") { media3.currentPosition == 2_000L }
        assertEquals("Still 6 s into the stream", 6_000L, player.positionMs)
        player.seekTo(10_000)
        until("the seek") { player.positionMs == 10_000L }
        assertEquals(6_000L, media3.currentPosition)
        assertTrue(failures.isEmpty())
    }

    /** Eight 4-second segments from [first], with the tag the server would give for a frame 6 s into the session. */
    private fun eventPlaylist(first: Int): String = buildString {
        append("#EXTM3U\n#EXT-X-VERSION:7\n")
        append(String.format(Locale.ROOT, "#EXT-X-START:TIME-OFFSET=%.3f,PRECISE=YES\n", 6.0 - first * 4.0))
        append("#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:$first\n#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-MAP:URI=\"init.mp4\"\n")
        for (i in first until first + 8) append(String.format(Locale.ROOT, "#EXTINF:4.000000,\nseg%05d.m4s\n", i))
    }

    // --- loads that fail, for the server's log ---

    /** What the player tells of its loads, as the collector takes it: an error already told is no new one until it is got past. */
    private class Told : LoadLog {
        val faults = mutableListOf<PlayerFault>()
        val past = mutableListOf<String>()
        private val open = mutableSetOf<String>()

        override fun loadFailed(fault: PlayerFault): Boolean {
            faults += fault
            return open.add(fault.code)
        }

        override fun gotPast(code: String) {
            past += code
            open -= code
        }
    }

    /** Serves the playlist once [refusals] requests for it were answered with 503. Its segments never answer. */
    private fun busyPlaylist(refusals: Int): () -> Int {
        val asked = AtomicInteger()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = when {
                request.requestUrl?.encodedPath?.endsWith("index.m3u8") != true -> MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)
                asked.incrementAndGet() <= refusals -> MockResponse().setResponseCode(503)
                else -> MockResponse().setHeader("Content-Type", "application/vnd.apple.mpegurl").setBody(eventPlaylist(0))
            }
        }
        return asked::get
    }

    @Test
    fun `each load that fails is told by the code and words of the error the player then stops on`() {
        val told = Told()
        player.watchLoads(told)
        player.load(source(server.url("/api/files/2/stream?access_token=t").toString()))
        until("the player to fail") { failures.isNotEmpty() }
        assertTrue("Every try is", told.faults.size > 1)
        assertEquals(setOf(PlayerFault("ERROR_CODE_IO_BAD_HTTP_STATUS", "HTTP 404")), told.faults.toSet())
        assertEquals(told.faults.first(), failures.single().fault)
        assertEquals(emptyList<String>(), told.past)
    }

    @Test
    fun `a load that comes after all is told as got past once`() {
        val asked = busyPlaylist(refusals = 1)
        val told = Told()
        player.watchLoads(told)
        player.load(source(server.url("/api/playback/s1/index.m3u8").toString(), hls = true, live = true, playWhenReady = false))
        until("the playlist, asked again as an event's is") { asked() >= 4 && told.past.isNotEmpty() }
        assertEquals(listOf(PlayerFault("ERROR_CODE_IO_BAD_HTTP_STATUS", "HTTP 503")), told.faults)
        assertEquals(listOf("ERROR_CODE_IO_BAD_HTTP_STATUS"), told.past)
        assertTrue(failures.isEmpty())
    }

    @Test
    fun `an error told before a report is got past after it, as the reports' answers go on asking`() {
        // The player's third try is a second after its second.
        val asked = busyPlaylist(refusals = 2)
        val told = Told()
        player.watchLoads(told)
        player.load(source(server.url("/api/playback/s1/index.m3u8").toString(), hls = true, live = true, playWhenReady = false))
        until("the refusal") { told.faults.isNotEmpty() }
        assertEquals(emptyList<String>(), told.past)
        player.watchLoads(told)
        until("the playlist, asked again as an event's is") { asked() >= 5 }
        assertEquals(listOf("ERROR_CODE_IO_BAD_HTTP_STATUS"), told.past)
    }

    @Test
    fun `a file that breaks off again further on got past the first time, and one that breaks off where it did hasn't`() {
        val file = checkNotNull(javaClass.classLoader?.getResourceAsStream("h264-320x240.mp4")).use { it.readBytes() }
        // How much of the file each request in turn gets before the connection goes: all of it before the player knows its tracks.
        for ((gets, past) in listOf(listOf(20, 0, 0) to 0, listOf(20, 20, 0) to 1)) {
            val asked = AtomicInteger()
            server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse {
                    val from = request.getHeader("Range")?.substringAfter("bytes=")?.substringBefore("-")?.toInt() ?: 0
                    val some = gets.getOrElse(asked.getAndIncrement()) { file.size }.coerceAtMost(file.size - from)
                    return MockResponse().setResponseCode(if (from > 0) 206 else 200)
                        .setHeader("Accept-Ranges", "bytes")
                        .setHeader("Content-Range", "bytes $from-${file.size - 1}/${file.size}")
                        .setBody(Buffer().write(file, from, some))
                        .setHeader("Content-Length", file.size - from)
                        .apply { if (some < file.size - from) socketPolicy = SocketPolicy.DISCONNECT_AT_END }
                }
            }
            val told = Told()
            player.watchLoads(told)
            player.load(source(server.url("/api/files/1/stream").toString()))
            until("the whole file") { player.phase == PlayerPhase.Ended }
            assertEquals("Each try of $gets", gets.size, told.faults.size)
            assertEquals("Got past in $gets", past, told.past.size)
        }
        assertTrue(failures.isEmpty())
    }

    @Test
    fun `nothing is told of loads while nobody asks, nor of another stream's than the one loaded`() {
        val asked = busyPlaylist(refusals = 1)
        val told = Told()
        player.watchLoads(told)
        player.watchLoads(null)
        player.load(source(server.url("/api/playback/s1/index.m3u8").toString(), hls = true, live = true, playWhenReady = false))
        until("the playlist") { asked() >= 3 }
        assertEquals(emptyList<PlayerFault>(), told.faults)

        // What the player did for the first stream, a refusal and a playlist that came, is still to be heard of.
        busyPlaylist(refusals = Int.MAX_VALUE)
        player.watchLoads(told)
        player.load(source(server.url("/api/playback/s2/index.m3u8").toString(), hls = true, live = true, playWhenReady = false))
        until("the refusal") { told.faults.isNotEmpty() }
        busyPlaylist(refusals = 0)
        player.load(source(server.url("/api/playback/s3/index.m3u8").toString(), hls = true, live = true, playWhenReady = false))
        val exo = checkNotNull(player.media3)
        until("the other playlist") { !exo.currentTimeline.isEmpty && !exo.currentTimeline.getWindow(0, Timeline.Window()).isPlaceholder }
        assertEquals("Its coming gets past nothing", emptyList<String>(), told.past)
    }

    @Test
    fun `scrubbing mode goes on and off as the controller asks, and a load turns it off`() {
        val base = server.url("/").toString().trimEnd('/')
        player.load(source("$base/api/files/1/stream?play=a1", playWhenReady = false))
        val exo = player.media3 as ExoPlayer
        assertTrue(player.canScrub)
        player.setScrubbing(true)
        assertTrue(exo.isScrubbingModeEnabled)
        player.seekTo(1_000)
        assertTrue("Seeks don't end it", exo.isScrubbingModeEnabled)
        player.setScrubbing(false)
        assertFalse(exo.isScrubbingModeEnabled)
        player.setScrubbing(true)
        player.load(source("$base/api/files/1/stream?play=a2", playWhenReady = false))
        assertFalse("A new stream plays", exo.isScrubbingModeEnabled)
    }

    private fun source(url: String, hls: Boolean = false, live: Boolean = false, playWhenReady: Boolean = true, startPositionMs: Long = 0) = PlayerSource(
        url = url, hls = hls, live = live, startPositionMs = startPositionMs, playWhenReady = playWhenReady,
        subtitles = emptyList(), text = TextSelection.Off, audioOrdinal = null, title = "Test card", subtitle = null,
    )

    /** Runs the main looper, moving Robolectric's clock on, until [done]; the player's own threads run meanwhile. */
    private fun until(what: String, done: () -> Boolean) {
        val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(20)
        while (!done()) {
            check(System.nanoTime() < deadline) { "timed out waiting for $what: phase ${player.phase}, ${server.requestCount} requests, failures $failures" }
            shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(10))
            Thread.sleep(2)
        }
    }
}
