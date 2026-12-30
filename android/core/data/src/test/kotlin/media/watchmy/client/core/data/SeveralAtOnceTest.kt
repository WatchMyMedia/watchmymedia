package media.watchmy.client.core.data

import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import media.watchmy.client.core.data.TestServer.Companion.json
import media.watchmy.client.core.data.TestServer.Companion.problem
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.BulkDeleteRefused
import media.watchmy.client.model.BulkDeleteWords
import media.watchmy.client.model.Picked
import media.watchmy.client.model.SEVERAL_API_LEVEL
import media.watchmy.client.model.SeveralMark
import media.watchmy.client.model.UNDO_EXPIRED
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

/** Acting on several titles at once, against a server that speaks the contract, and one too old for it. */
class SeveralAtOnceTest {
    private val h = Harness()

    @After
    fun tearDown() = h.close()

    private fun signInAt(level: Int, admin: Boolean = false) = runBlocking {
        h.server.always("GET /api/server", json(SERVER.format(level)))
        h.services.servers.select(h.testServer.copy(apiLevel = level))
        if (admin) h.server.always("GET /api/auth/me", json("""{"id":1,"name":"admin","isAdmin":true}"""))
        h.server.on("POST /api/auth/login", json(if (admin) ADMIN else TestServer.SIGN_IN))
        h.services.auth.signIn(if (admin) "admin" else "viewer", "fixture-viewer-1")
        withTimeout(5_000) { h.services.servers.current.first { it?.server?.apiLevel == level } }
    }

    @Test
    fun `below the level a mark of several goes one title at a time, and deleting several isn't offered`() = runBlocking {
        signInAt(SEVERAL_API_LEVEL - 1, admin = true)
        assertFalse(h.services.library.severalAtOnce)
        assertFalse(h.services.deletes.supported)
        h.server.always("POST /api/watch/movie/7/watched", json("{}"))
        h.server.always("POST /api/watch/movie/9/watched", json("{}"))
        h.services.library.markSeveral(SeveralMark.Watched, Picked(movies = listOf(7, 9)))
        assertTrue(h.server.requests.none { it.requestUrl!!.encodedPath.startsWith("/api/watch/bulk") })
        assertEquals(2, h.server.requests.count { it.requestUrl!!.encodedPath.matches(Regex("/api/watch/movie/\\d+/watched")) })
    }

    @Test
    fun `at the level a mark of several is one call, with an Undo that can run out`() = runBlocking {
        signInAt(SEVERAL_API_LEVEL)
        assertTrue(h.services.library.severalAtOnce)
        h.server.on("POST /api/watch/bulk", json("""{"changed":3,"episodes":0,"movies":2,"shows":1,"skipped":0,"undo":"u-1","undoUntil":"2027-01-01T00:00:00Z"}"""))
        val r = h.services.library.markSeveral(SeveralMark.Watched, Picked(movies = listOf(7, 9), shows = listOf(4)))
        assertEquals("u-1", r.undo)
        assertEquals(2, r.movies)
        val sent = h.server.last("POST /api/watch/bulk").body.readUtf8()
        assertTrue(sent, sent.contains("\"action\":\"watched\"") && sent.contains("\"movies\":[7,9]") && sent.contains("\"shows\":[4]"))
        h.server.on("POST /api/watch/bulk/undo", problem(410, "gone"))
        val late = assertThrows(ApiException::class.java) { runBlocking { h.services.library.undoMarks("u-1") } }
        assertEquals(UNDO_EXPIRED, late.message)
    }

    @Test
    fun `Mark watched up to here asks first how many, then marks`() = runBlocking {
        signInAt(SEVERAL_API_LEVEL)
        h.server.on("POST /api/watch/bulk", json("""{"changed":0,"episodes":16,"movies":0,"shows":0,"skipped":0}"""), json("""{"changed":12,"episodes":16,"movies":0,"shows":0,"skipped":0,"undo":"u-2"}"""))
        assertEquals(16, h.services.library.markThrough(206, preview = true).episodes)
        val first = h.server.requests.first { it.requestUrl!!.encodedPath == "/api/watch/bulk" }.body.readUtf8()
        assertTrue(first, first.contains("\"through\":206") && first.contains("\"preview\":true"))
        assertEquals("u-2", h.services.library.markThrough(206).undo)
    }

    @Test
    fun `an admin's delete asks the server, and a wrong password says so without signing out`() = runBlocking {
        signInAt(SEVERAL_API_LEVEL, admin = true)
        assertTrue(h.services.deletes.supported)
        h.server.on("GET /api/auth/status", json("""{"setupRequired":false,"adminAllowed":true,"onAdminNetwork":false}"""))
        assertTrue(h.services.deletes.needsPassword())
        h.server.on("POST /api/auth/confirm", problem(401, "That password isn’t right."))
        val wrong = assertThrows(ApiException::class.java) { runBlocking { h.services.deletes.confirmPassword("nope") } }
        assertEquals(BulkDeleteWords.WRONG_PASSWORD, wrong.message)
        assertNotNull("still signed in", h.services.auth.user.value)
        h.server.on("POST /api/delete/bulk", problem(409, "busy"))
        val busy = assertThrows(ApiException::class.java) { runBlocking { h.services.deletes.start(Picked(movies = listOf(7)), "chk-0", keep = false, exclude = true) } }
        assertEquals(BulkDeleteWords.RUNNING, busy.message)
        val sent = h.server.last("POST /api/delete/bulk").body.readUtf8()
        assertTrue(sent, sent.contains("\"movies\":[7]") && sent.contains("\"exclude\":true"))
        h.server.on("GET /api/delete/bulk", json(RUN))
        val run = h.services.deletes.current()!!
        assertEquals(14, run.titles)
        assertEquals(6, run.done)
        assertTrue(run.running)
    }

    @Test
    fun `a delete sends back its preview's check, and says what an app that didn't answer leaves out`() = runBlocking {
        signInAt(SEVERAL_API_LEVEL, admin = true)
        val picked = Picked(movies = listOf(7, 9, 11, 12))
        h.server.on("POST /api/delete/bulk/preview", json(PREVIEW))
        val plan = h.services.deletes.preview(picked)
        assertEquals("chk-1", plan.check)
        assertEquals(listOf("Low Tide", "Quiet Field"), plan.leftOut.map { it.title })
        assertEquals("everything ticked", 4, plan.ticked)
        assertEquals("not what no app manages, nor what is left out", 1, plan.goingMovies)
        assertEquals("Delete 1 movie?", BulkDeleteWords.title(plan))
        assertEquals("1 of the 4 isn’t managed by Radarr or Sonarr, so it stays.", BulkDeleteWords.kept(plan))
        assertEquals(
            listOf(
                "Radarr 4K can’t delete its movie now: it didn’t answer. It’s left out, so it stays.",
                "Radarr can’t delete Quiet Field now: it no longer has it. It’s left out, so it stays.",
            ),
            BulkDeleteWords.leftOut(plan),
        )
        h.server.on("POST /api/delete/bulk", json(RUN, 201))
        h.services.deletes.start(picked, plan.check, keep = false, exclude = false)
        val sent = h.server.last("POST /api/delete/bulk").body.readUtf8()
        assertTrue(sent, sent.contains("\"check\":\"chk-1\"") && sent.contains("\"movies\":[7,9,11,12]"))
    }

    @Test
    fun `a start the server has no check for, or that lets nothing go, is refused as such`() = runBlocking {
        signInAt(SEVERAL_API_LEVEL, admin = true)
        val picked = Picked(movies = listOf(7))
        h.server.on("POST /api/delete/bulk", refusal(428, "delete-unchecked", "These need checking again before they’re deleted. Close this and try again."))
        val unchecked = assertThrows(BulkDeleteRefused::class.java) { runBlocking { h.services.deletes.start(picked, "chk-old", keep = false, exclude = false) } }
        assertEquals(BulkDeleteRefused.Why.Unchecked, unchecked.why)
        h.server.on("POST /api/delete/bulk", refusal(422, "delete-nothing", "None of these can be deleted now, so nothing was started."))
        val nothing = assertThrows(BulkDeleteRefused::class.java) { runBlocking { h.services.deletes.start(picked, "chk-2", keep = false, exclude = false) } }
        assertEquals(BulkDeleteRefused.Why.Nothing, nothing.why)
        assertEquals(BulkDeleteWords.NOTHING_STARTED, nothing.message)
        // Another 422 keeps the server's words.
        h.server.on("POST /api/delete/bulk", refusal(422, "selection-too-large", "Choose at most 500 at once."))
        val large = assertThrows(ApiException::class.java) { runBlocking { h.services.deletes.start(picked, "chk-3", keep = false, exclude = false) } }
        assertFalse(large is BulkDeleteRefused)
        assertEquals("Choose at most 500 at once.", large.message)
        // No check at all: the field isn't sent.
        h.server.on("POST /api/delete/bulk", refusal(428, "delete-unchecked", "These need checking again before they’re deleted. Close this and try again."))
        assertThrows(BulkDeleteRefused::class.java) { runBlocking { h.services.deletes.start(picked, null, keep = false, exclude = false) } }
        val sent = h.server.last("POST /api/delete/bulk").body.readUtf8()
        assertFalse(sent, sent.contains("check"))
    }

    private fun refusal(status: Int, type: String, detail: String) =
        json("""{"type":"https://watchmy.media/problems/$type","title":"Error","status":$status,"detail":"$detail"}""", status).setHeader("Content-Type", "application/problem+json")

    private companion object {
        const val SERVER = """{"id":"srv-test","name":"Test server","version":"3.6.0","apiLevel":%d,"setupRequired":false,"turnstile":false}"""
        const val ADMIN = """{"id":1,"name":"admin","isAdmin":true,"sessionId":"16e0d90b273fc14a","token":"tok-admin","expiresAt":"2027-10-29T17:09:01Z"}"""
        const val PREVIEW = """{"movies":4,"shows":0,"episodes":0,"recordings":0,"skipped":0,"files":1,"size":6500000000,"apps":[""" +
            """{"connectionId":1,"connection":"Radarr","kind":"radarr","titles":1,"files":1,"size":6500000000,"extra":0,"recycleBin":"/data/recycle","recycleDays":7},""" +
            """{"connectionId":2,"connection":"Radarr 4K","kind":"radarr","titles":0,"files":0,"size":0,"extra":0,"unreachable":1,"error":"it didn’t answer"}],""" +
            """"recordedFiles":0,"recordedSize":0,"trailers":0,"otherEpisodes":[],"keptFiles":0,"kept":[{"type":"movie","id":9,"title":"Tin Sky"}],""" +
            """"leftOut":[{"type":"movie","id":11,"title":"Low Tide"},{"type":"movie","id":12,"title":"Quiet Field","connectionId":1,"connection":"Radarr","error":"it no longer has it"}],""" +
            """"choices":{"keep":false,"exclude":false},"running":false,"maxSelection":500,"selectedTitles":1,"check":"chk-1"}"""
        const val RUN = """{"id":"r-1","by":"admin","state":"running","titles":14,"done":6,"movies":6,"shows":0,"episodes":0,"recordings":0,"files":6,"size":39000000000,"failed":0,"kept":0,"items":[],"startedAt":"2027-01-01T00:00:00Z"}"""
    }
}
