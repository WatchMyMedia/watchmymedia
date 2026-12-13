package media.watchmy.client.core.data

import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import media.watchmy.client.core.data.TestServer.Companion.json
import media.watchmy.client.model.AI_API_LEVEL
import media.watchmy.client.model.AskFilter
import media.watchmy.client.model.SceneAsk
import media.watchmy.client.model.SceneQuestion
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Test
import java.util.concurrent.ConcurrentHashMap

/**
 * The calls a model answers (Ask, making a recap, a question about the
 * scene) wait [Http.MODEL_WAIT_MS] for their reply: the server gives a model
 * two minutes, and the app's usual read timeout cut slow answers off. Every
 * other call keeps the client's own. Read from the request as it goes out,
 * so no test waits two minutes.
 */
class AiWaitTest {
    /** Each route's read timeout as its request left, by "METHOD /path". */
    private val waits = ConcurrentHashMap<String, Int>()

    private val h = Harness(
        httpClient = OkHttpClient.Builder()
            .addNetworkInterceptor { chain ->
                val r = chain.request()
                waits["${r.method} ${r.url.encodedPath}"] = chain.readTimeoutMillis()
                chain.proceed(r)
            }
            .build(),
    )

    @After
    fun tearDown() = h.close()

    private fun signIn() = runBlocking {
        h.server.always("GET /api/server", json(SERVER.format(AI_API_LEVEL)))
        h.services.servers.select(h.testServer.copy(apiLevel = AI_API_LEVEL))
        h.server.on("POST /api/auth/login", json(TestServer.SIGN_IN))
        h.services.auth.signIn("viewer", "fixture-viewer-1")
        withTimeout(5_000) { h.services.servers.current.first { it?.server?.apiLevel == AI_API_LEVEL } }
    }

    @Test
    fun `a model's answers are waited for longer, and nothing else is`() = runBlocking {
        signIn()
        val ai = h.services.ai
        // Every route answers 404 here: only how long each request was given matters.
        runCatching { ai.ask("short comedies from the 90s", null) }
        runCatching { ai.makeRecap(11, null) }
        runCatching { ai.askAboutScene(SceneAsk(fileId = 42, positionMs = 1_420_000, question = SceneQuestion.Who), null) }
        runCatching { ai.recap(11, null) }
        runCatching { ai.filter("short comedies from the 90s", AskFilter(kind = "movie"), null) }
        runCatching { ai.refreshStatus() }

        val usual = OkHttpClient().readTimeoutMillis
        assertEquals(130_000L, Http.MODEL_WAIT_MS)
        assertEquals(Http.MODEL_WAIT_MS.toInt(), waits["POST /api/ask"])
        assertEquals(Http.MODEL_WAIT_MS.toInt(), waits["POST /api/shows/11/recap"])
        assertEquals(Http.MODEL_WAIT_MS.toInt(), waits["POST /api/files/42/questions"])
        assertEquals("reading a kept recap asks no model", usual, waits["GET /api/shows/11/recap"])
        assertEquals("taking a filter off asks no model", usual, waits["POST /api/ask/filter"])
        assertEquals(usual, waits["GET /api/ai"])
        assertEquals(usual, waits["GET /api/auth/me"])
    }

    private companion object {
        const val SERVER = """{"id":"srv-test","name":"Test server","version":"3.1.0","apiLevel":%d,"setupRequired":false,"turnstile":false}"""
    }
}
