package media.watchmy.client.core.data

import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import media.watchmy.client.core.data.TestServer.Companion.json
import media.watchmy.client.core.data.TestServer.Companion.noContent
import media.watchmy.client.core.data.TestServer.Companion.problem
import media.watchmy.client.model.Server
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Restore keys on a phone: the install's one key enrolled after each sign-in
 * with the servers that take one, the list of those servers that backups
 * carry, the sign-ins coming back with the key on a new phone, and the key
 * cleared once no server holds it. Credential Manager is a fake here
 * ([FakeRestoreKeys]); the servers and the generated client are real.
 */
class RestoreKeysTest {
    private val keys = FakeRestoreKeys()
    private val h = Harness(restoreKeys = keys)
    private val second = TestServer()
    private val home = Server("srv-test", "Test server", h.server.baseUrl, "1.3.0", RESTORE_LEVEL)
    private val cabin = Server("srv-cabin", "Cabin server", second.baseUrl, "1.3.0", RESTORE_LEVEL)

    @After
    fun tearDown() {
        h.close()
        second.close()
    }

    private fun takesKeys(server: TestServer) {
        server.always("POST /api/auth/restore-keys/options", json(OPTIONS))
        server.always("POST /api/auth/restore-keys", noContent())
    }

    private fun signIn(server: Server, at: TestServer, token: String) = runBlocking {
        h.services.servers.select(server)
        at.on("POST /api/auth/login", json(TestServer.SIGN_IN.replace("tok-viewer", token)))
        h.services.auth.signIn("viewer", "fixture-viewer-1")
        h.services.awaitIdle()
    }

    private fun listed(): RestoreList? = runBlocking { RestoreListFile(h.restoreList).read() }

    private suspend fun eventually(what: String, check: () -> Boolean) {
        runCatching { withTimeout(5_000) { while (!check()) delay(10) } }
        assertTrue(what, check())
    }

    @Test
    fun `a phone enrols its key after signing in, and lists the server for a new phone`() {
        takesKeys(h.server)
        signIn(home, h.server, "tok-viewer")

        assertEquals("one key made", 1, keys.made)
        assertEquals("asked with the new sign-in", "Bearer tok-viewer", h.server.last("POST /api/auth/restore-keys/options").getHeader("Authorization"))
        val enrolled = h.body(h.server.last("POST /api/auth/restore-keys"))
        assertEquals("cer-1", enrolled["ceremony"]?.jsonPrimitive?.content)
        assertEquals("the key's public key, as SubjectPublicKeyInfo", keys.spki(1), enrolled["publicKey"]?.jsonPrimitive?.content)
        assertEquals(-7, enrolled["publicKeyAlgorithm"]?.jsonPrimitive?.int)
        val credential = enrolled["credential"]!!.jsonObject
        assertEquals("key-1", credential["id"]?.jsonPrimitive?.content)
        assertEquals("signed over the server's challenge", "cd-chal-1", credential["response"]!!.jsonObject["clientDataJSON"]?.jsonPrimitive?.content)
        assertEquals("signed for the rpId the server named", "srv-test", keys.asked.last()["rpId"]?.jsonPrimitive?.content)

        val list = listed()!!
        assertEquals(listOf(RestoreServer("srv-test", "Test server", h.server.baseUrl, "viewer")), list.servers)
        assertEquals(keys.spki(1), list.publicKey)
        val text = h.restoreList.readText()
        assertFalse("no token in what backups carry", text.contains("tok-"))
        assertFalse("nor the session", text.contains("86e0d90b273fc14a"))
    }

    @Test
    fun `a second server enrols the same key rather than making another`() {
        takesKeys(h.server)
        takesKeys(second)
        signIn(home, h.server, "tok-viewer")
        signIn(cabin, second, "tok-cabin")

        assertEquals("a new key would lock the first server out", 1, keys.made)
        assertEquals(keys.spki(1), h.body(second.last("POST /api/auth/restore-keys"))["publicKey"]?.jsonPrimitive?.content)
        assertEquals(listOf("srv-cabin", "srv-test"), listed()!!.servers.map { it.id })
    }

    @Test
    fun `with the admin's switch off, no key is made or listed`() {
        h.server.always("POST /api/auth/restore-keys/options", problem(404, "Restore keys are turned off on this server."))
        signIn(home, h.server, "tok-viewer")

        assertEquals(0, keys.made)
        assertTrue(h.server.requests("POST /api/auth/restore-keys").isEmpty())
        assertNull(listed())
        assertEquals("the sign-in stands", 2L, h.services.auth.user.value?.id)
    }

    @Test
    fun `a server below the level is asked nothing`() {
        takesKeys(h.server)
        signIn(home.copy(apiLevel = RESTORE_LEVEL - 1), h.server, "tok-viewer")

        assertTrue(h.server.requests("POST /api/auth/restore-keys/options").isEmpty())
        assertEquals(0, keys.made)
    }

    @Test
    fun `a TV, which has no key, asks nothing`() {
        val tv = Harness()
        try {
            takesKeys(tv.server)
            runBlocking {
                tv.services.servers.select(home.copy(baseUrl = tv.server.baseUrl))
                tv.server.on("POST /api/auth/login", json(TestServer.SIGN_IN))
                tv.services.auth.signIn("viewer", "fixture-viewer-1")
                tv.services.awaitIdle()
            }
            assertTrue(tv.server.requests("POST /api/auth/restore-keys/options").isEmpty())
        } finally {
            tv.close()
        }
    }

    @Test
    fun `a server signed in before it took keys is enrolled at the next start`() {
        // Signed in while the server's switch was off (or before this app took keys).
        signIn(home, h.server, "tok-viewer")
        assertNull(listed())

        takesKeys(h.server)
        h.reopen()
        runBlocking { h.services.awaitIdle() }
        assertEquals("Bearer tok-viewer", h.server.last("POST /api/auth/restore-keys").getHeader("Authorization"))
        assertEquals(listOf("srv-test"), listed()!!.servers.map { it.id })

        h.server.requests.clear()
        h.reopen()
        runBlocking { h.services.awaitIdle() }
        assertTrue("listed: not asked again", h.server.requests("POST /api/auth/restore-keys/options").isEmpty())
    }

    @Test
    fun `a list that names a key this install no longer holds gets a new key, enrolled again`() = runBlocking {
        // The list came from before, but the key here was made again outside the app.
        RestoreListFile(h.restoreList).write(RestoreList("spki-old", -7, listOf(RestoreServer("srv-test", "Test server", h.server.baseUrl, "viewer"))))
        keys.key = "key-other"
        h.server.always("POST /api/auth/restore-keys/options", json(OPTIONS))
        h.server.on("POST /api/auth/restore-keys", problem(422, "That isn't the key enrolled."), noContent())
        signIn(home, h.server, "tok-viewer")

        val tries = h.server.requests("POST /api/auth/restore-keys").map { h.body(it)["publicKey"]?.jsonPrimitive?.content }
        assertEquals(listOf("spki-old", keys.spki(1)), tries)
        assertEquals(keys.spki(1), listed()!!.publicKey)
    }

    // On a new phone.

    /** A new phone: the list and the key came across, and nothing else did. */
    private fun newPhone(vararg servers: RestoreServer, keyCameAcross: Boolean = true) {
        runBlocking { RestoreListFile(h.restoreList).write(RestoreList("spki-1", -7, servers.toList())) }
        keys.key = if (keyCameAcross) "key-1" else null
        h.reopen()
        runBlocking { h.services.awaitIdle() }
    }

    private fun answersRestore(server: TestServer, info: String, token: String = "tok-restored") {
        server.always("GET /api/server", json(info))
        server.always("POST /api/auth/restore-key/options", json(OPTIONS))
        server.on("POST /api/auth/restore-key/login", json(TestServer.SIGN_IN.replace("tok-viewer", token)))
    }

    private val homeListed get() = RestoreServer("srv-test", "Test server", h.server.baseUrl, "viewer")

    @Test
    fun `on a new phone the listed servers sign in again with the key, the first in use`() {
        answersRestore(h.server, INFO)
        answersRestore(second, CABIN_INFO, token = "tok-cabin")
        newPhone(homeListed, RestoreServer("srv-cabin", "Cabin server", second.baseUrl, "viewer"))

        val servers = h.services.servers
        assertEquals("srv-test", servers.current.value?.server?.id)
        assertEquals(2L, h.services.auth.user.value?.id)
        assertEquals(listOf("srv-test", "srv-cabin"), runBlocking { servers.saved.first() }.map { it.server.id })
        assertTrue(runBlocking { servers.saved.first() }.all { it.signedIn })
        assertNull("who it is asked with no sign-in", h.server.last("GET /api/server").getHeader("Authorization"))
        assertNull(h.server.last("POST /api/auth/restore-key/options").getHeader("Authorization"))
        val login = h.body(h.server.last("POST /api/auth/restore-key/login"))
        assertEquals("cer-1", login["ceremony"]?.jsonPrimitive?.content)
        assertEquals("key-1", login["credential"]!!.jsonObject["id"]?.jsonPrimitive?.content)
        assertEquals("as this device", "dev-1", login["client"]!!.jsonObject["deviceId"]?.jsonPrimitive?.content)
        assertEquals("the key stays listed for the phone after", 2, listed()!!.servers.size)
        assertEquals(0, keys.cleared)
    }

    @Test
    fun `a stranger at a listed address is asked nothing more`() {
        answersRestore(h.server, INFO.replace("srv-test", "srv-someone-else"))
        newPhone(homeListed)

        assertTrue(h.server.requests("POST /api/auth/restore-key/options").isEmpty())
        assertTrue(runBlocking { h.services.servers.saved.first() }.isEmpty())
        assertNull("no server held the key: nothing left to restore", listed())
        assertEquals(1, keys.cleared)
    }

    @Test
    fun `a server whose admin turned the keys off is asked nothing more`() {
        answersRestore(h.server, INFO.replace(",\"restoreKeys\":true", ""))
        newPhone(homeListed)

        assertTrue(h.server.requests("POST /api/auth/restore-key/options").isEmpty())
        assertTrue(runBlocking { h.services.servers.saved.first() }.isEmpty())
    }

    @Test
    fun `without the key, the list is dropped and nothing is sent`() {
        answersRestore(h.server, INFO)
        newPhone(homeListed, keyCameAcross = false)

        assertTrue(h.server.requests("POST /api/auth/restore-key/login").isEmpty())
        assertTrue(runBlocking { h.services.servers.saved.first() }.isEmpty())
        assertNull(listed())
    }

    @Test
    fun `a server that can't be reached is tried again at the next start`() {
        h.server.always("GET /api/server", problem(503, "Starting up."))
        newPhone(homeListed)

        assertTrue(runBlocking { h.services.servers.saved.first() }.isEmpty())
        assertEquals("kept for the next try", listOf("srv-test"), listed()!!.servers.map { it.id })
        assertEquals(0, keys.cleared)
    }

    @Test
    fun `a refused key takes the server off the list, and the key with the last one`() {
        h.server.always("GET /api/server", json(INFO))
        h.server.always("POST /api/auth/restore-key/options", json(OPTIONS))
        h.server.always("POST /api/auth/restore-key/login", problem(401, "This restore key isn't known here."))
        newPhone(homeListed)

        assertTrue(runBlocking { h.services.servers.saved.first() }.isEmpty())
        assertNull(listed())
        assertEquals(1, keys.cleared)
    }

    // Sign-ins that end.

    @Test
    fun `signing out of one listed server takes it off, and the last takes the key`() = runBlocking {
        takesKeys(h.server)
        takesKeys(second)
        signIn(home, h.server, "tok-viewer")
        signIn(cabin, second, "tok-cabin")
        second.always("POST /api/auth/logout", noContent())
        h.server.always("POST /api/auth/logout", noContent())

        h.services.auth.signOut()
        eventually("the Cabin server is off the list") { listed()?.servers?.map { it.id } == listOf("srv-test") }
        assertEquals(0, keys.cleared)

        // The sign-out moved to the server still signed in.
        assertEquals("srv-test", h.services.servers.current.value?.server?.id)
        h.services.auth.signOut()
        eventually("the key is cleared") { keys.cleared == 1 }
        assertNull(listed())
    }

    private companion object {
        const val RESTORE_LEVEL = 46
        const val OPTIONS = """{"ceremony":"cer-1","publicKey":{"challenge":"chal-1","rpId":"srv-test","timeout":300000,"userVerification":"discouraged","allowCredentials":[]}}"""
        const val INFO = """{"id":"srv-test","name":"Test server","version":"1.3.0","apiLevel":46,"setupRequired":false,"turnstile":false,"restoreKeys":true}"""
        const val CABIN_INFO = """{"id":"srv-cabin","name":"Cabin server","version":"1.3.0","apiLevel":46,"setupRequired":false,"turnstile":false,"restoreKeys":true}"""
    }
}

/**
 * Credential Manager's restore key, as the tests need it: one key at a time,
 * a reply that names the key and the challenge it signed, and a count of
 * what was made and cleared.
 */
internal class FakeRestoreKeys : RestoreKeyHolder {
    @Volatile var key: String? = null
    @Volatile var made = 0
    @Volatile var cleared = 0
    val asked = mutableListOf<kotlinx.serialization.json.JsonObject>()
    private val made_ = mutableMapOf<Int, String>()

    /** The [n]th key's public key as SubjectPublicKeyInfo, base64url, as the servers take it. */
    fun spki(n: Int): String = made_.getValue(n)

    /** As Play services answers: the public key as a COSE key. */
    override suspend fun create(optionsJson: String): String {
        made++
        key = "key-$made"
        val pair = CoseKeys.ecPair()
        made_[made] = CoseKeys.b64(pair.public.encoded)
        return """{"id":"$key","rawId":"$key","type":"public-key","response":{"clientDataJSON":"cd","attestationObject":"ao","publicKey":"${CoseKeys.b64(CoseKeys.ec2(pair.public as java.security.interfaces.ECPublicKey))}","publicKeyAlgorithm":-7}}"""
    }

    override suspend fun sign(optionsJson: String): String? {
        val k = key ?: return null
        val options = Json.parseToJsonElement(optionsJson).jsonObject
        synchronized(asked) { asked += options }
        val challenge = options["challenge"]?.jsonPrimitive?.content
        return """{"id":"$k","rawId":"$k","type":"public-key","response":{"clientDataJSON":"cd-$challenge","authenticatorData":"ad","signature":"sig"}}"""
    }

    override suspend fun clear() {
        cleared++
        key = null
    }
}
