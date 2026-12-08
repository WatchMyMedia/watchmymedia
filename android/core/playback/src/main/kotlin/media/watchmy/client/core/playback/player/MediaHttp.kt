package media.watchmy.client.core.playback.player

import java.util.concurrent.TimeUnit
import okhttp3.Dispatcher
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.Response

/** How long a media response may take to start: a VOD segment can wait up to 30 s while the server starts ffmpeg at a new place. */
internal const val MEDIA_FIRST_BYTE_MS = 45_000L

/** How long a media response may go without a byte once its body has started. */
internal const val MEDIA_BODY_GAP_MS = 10_000L

/**
 * The players' HTTP client, made from the app's [shared] one (without the
 * API's sign-in, which media requests don't use: their token is in the URL).
 * It keeps the connection pool, so the first playlist request reuses the
 * connection the decision came over instead of opening its own. It has a
 * dispatcher of its own, so a stream's segments and the API's calls don't
 * queue behind each other, and no response cache. A redirect between http
 * and https is not followed: an https stream sent to http would carry the
 * media token in the clear.
 *
 * Reads wait [firstByteMs] for a response's headers, and [bodyGapMs] between
 * bytes of its body ([BodyGapTimeout]).
 */
fun mediaHttpClient(
    shared: OkHttpClient,
    firstByteMs: Long = MEDIA_FIRST_BYTE_MS,
    bodyGapMs: Long = MEDIA_BODY_GAP_MS,
): OkHttpClient = shared.newBuilder()
    .dispatcher(Dispatcher())
    .cache(null)
    .connectTimeout(15, TimeUnit.SECONDS)
    .readTimeout(firstByteMs, TimeUnit.MILLISECONDS)
    .addNetworkInterceptor(BodyGapTimeout(bodyGapMs))
    .followSslRedirects(false)
    .build()

/**
 * Shortens the read timeout to [millis] once a response's headers have
 * come. The server sends a segment's body straight after its headers, so a
 * body that stops part way has stalled: on 2026-12-07 a Google TV Streamer
 * on wired Ethernet got about a second of a six-second segment the server
 * had already made, waited out the whole read timeout as its buffer ran
 * down, and Automatic quality stepped down for a network with nothing
 * wrong with it. Timing out sooner lets Media3 ask again on a new
 * connection, which came at once. A player that stops reading a direct
 * stream when its buffer is full isn't timed while it doesn't read. OkHttp
 * sets the read timeout again for the next request on the connection.
 */
internal class BodyGapTimeout(private val millis: Long) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val response = chain.proceed(chain.request())
        response.body.source().timeout().timeout(millis, TimeUnit.MILLISECONDS)
        return response
    }
}
