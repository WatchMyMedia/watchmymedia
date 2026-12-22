package media.watchmy.client.core.data

import media.watchmy.client.model.ApiException
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Test

class ServerAddressTest {
    private fun c(s: String) = ServerAddress.candidates(s)

    @Test
    fun `bare addresses get http and the server's port`() {
        assertEquals(listOf("http://192.168.1.20:27587"), c("192.168.1.20"))
        assertEquals(listOf("http://nas.local:27587"), c(" nas.local/ "))
        assertEquals(listOf("http://nas:27587"), c("nas"))
        assertEquals(listOf("http://[fe80::1]:27587"), c("[fe80::1]"))
    }

    @Test
    fun `a typed port or scheme is kept`() {
        assertEquals(listOf("http://192.168.1.20:8080"), c("192.168.1.20:8080"))
        assertEquals(listOf("https://nas.local:8443"), c("https://nas.local:8443"))
        assertEquals(listOf("https://home.example.net"), c("https://home.example.net/"))
        // http without a port: the server's own port first, then 80.
        assertEquals(listOf("http://192.168.1.20:27587", "http://192.168.1.20"), c("http://192.168.1.20"))
    }

    @Test
    fun `a domain name never silently downgrades to http`() {
        assertEquals(listOf("https://home.example.net"), c("home.example.net"))
    }

    /** The same table is in the tests of the apps on the other platforms. */
    @Test
    fun `what people type or paste is tried at the server it names`() {
        val name = listOf("https://tv.example.net")
        val home = listOf("http://192.168.1.20:27587")
        listOf(
            "tv.example.net" to name,
            "Tv.Example.net" to name,
            "tv.example.net." to name,
            "https://tv.example.net" to name,
            "https://tv.example.net/" to name,
            "https://tv.example.net/login" to name,
            "https://tv.example.net/movies/12?x=1#top" to name,
            "tv.example.net/login" to name,
            "  https://tv.example.net \n" to name,
            "https://tv.example.net." to name,
            "http://tv.example.net" to listOf("http://tv.example.net:27587", "http://tv.example.net"),
            "tv.example.net:8443" to listOf("http://tv.example.net:8443"),
            "192.168.1.20" to home,
            "192.168.1.20/web" to home,
            "nas.local" to listOf("http://nas.local:27587"),
        ).forEach { (typed, tried) -> assertEquals("“$typed”", tried, c(typed)) }
    }

    @Test
    fun `a page's address keeps its port, and a query or a dot goes wherever it is`() {
        assertEquals(listOf("https://tv.example.net:8443"), c("https://tv.example.net.:8443/login?next=/movies"))
        assertEquals(listOf("https://tv.example.net"), c("tv.example.net?x=1"))
        assertEquals(listOf("https://tv.example.net"), c("HTTPS://TV.example.net#top"))
        assertEquals("an address inside the address", listOf("https://tv.example.net"), c("tv.example.net/login?next=http://nas.local/web"))
        assertEquals("a path may hold an @", listOf("https://tv.example.net"), c("https://tv.example.net/@sam"))
        assertEquals(listOf("http://nas.local:27587"), c("nas.local."))
        assertEquals("a port not typed yet", listOf("https://tv.example.net"), c("tv.example.net:"))
        assertEquals(listOf("http://[fd00::5]:8080"), c("http://[fd00::5]:8080/web"))
    }

    @Test
    fun `what is no server's address is refused, saying so`() {
        listOf(
            "", "  ", "my server", "https:// tv.example.net", "user:pw@tv.example.net", "sam@tv.example.net", "@tv.example.net",
            "ftp://nas.local", "ftp://nas", "https:/tv.example.net", "https://https://tv.example.net", "https://", "https:///login", "/login", ".",
        ).forEach { typed ->
            val e = assertThrows("“$typed”", ApiException::class.java) { c(typed) }
            assertEquals("That doesn't look like a server address. Try one like tv.example.net.", e.message)
        }
    }

    @Test
    fun `a probe follows a redirect only on the same host, and never down to http`() {
        fun r(base: String, location: String) = ServerAddress.redirectedBase(base, location.toHttpUrl())
        assertEquals("https://home.example.net", r("http://home.example.net", "https://home.example.net/api/server"))
        assertEquals("https://home.example.net:8443/wmm", r("http://home.example.net", "https://home.example.net:8443/wmm/api/server?x=1"))
        assertEquals("http://nas.local:27587/wmm", r("http://nas.local:27587", "http://nas.local:27587/wmm/api/server"))
        assertNull("down to http", r("https://home.example.net", "http://home.example.net/api/server"))
        assertNull("another host", r("http://home.example.net", "https://evil.example/api/server"))
        assertNull("a user name", r("http://home.example.net", "https://me@home.example.net/api/server"))
        assertNull("not the server's info", r("http://home.example.net", "https://home.example.net/login"))
        assertNull(ServerAddress.redirectedBase("http://home.example.net", null))
    }

    @Test
    fun `an address is read as it will be tried, with nothing in it but the server`() {
        fun read(s: String) = ServerAddress.read(s)?.let { listOf(it.shown, it.typed) }
        fun same(s: String) = listOf(s, s)
        assertEquals(same("tv.example.net"), read("https://tv.example.net"))
        assertEquals(same("tv.example.net"), read("tv.example.net"))
        assertEquals("only the server, not what else was in it", same("tv.example.net"), read("https://TV.example.net/login?token=abc123#top"))
        assertEquals(same("192.168.1.20:27587"), read("http://192.168.1.20:27587"))
        assertEquals(same("192.168.1.20:27587"), read("192.168.1.20"))
        assertEquals(same("[fd00::5]:8080"), read("http://[fd00::5]:8080/web"))
        // The https:// is left out of what is shown, and kept where typing it again without would mean http.
        assertEquals(listOf("tv.example.net:8443", "https://tv.example.net:8443"), read("https://tv.example.net:8443"))
        assertEquals(listOf("nas.local", "https://nas.local"), read("https://nas.local"))
        // Tried at two ports, so it names neither.
        assertEquals(listOf("nas.local", "http://nas.local"), read("http://nas.local"))
        assertEquals("a name that reads like another is shown for what it is", same("xn--80ak6aa92e.example"), read("https://\u0430\u0440\u0440\u04cf\u0435.example"))
        for (refused in listOf("", "tv example", "sam@tv.example.net", "https://tv.example.net@evil.example", "ftp://nas.local", "watchmymedia://link?code=KQ7F2W", "javascript:alert(1)", "tv.example.net:99999", "a".repeat(400) + ".example")) {
            assertNull("“$refused”", ServerAddress.read(refused))
        }
    }

    @Test
    fun `plain http beyond this network keeps its http in view`() {
        fun read(s: String) = ServerAddress.read(s)!!
        for (open in listOf("http://tv.example.net", "http://tv.example.net:8080", "http://203.0.113.5:27587")) {
            assertEquals(open, read(open).shown)
            assertEquals(true, read(open).notEncrypted)
        }
        assertEquals("a port without a scheme is http", "http://tv.example.net:8443", read("tv.example.net:8443").shown)
        for (kept in listOf("https://tv.example.net", "http://192.168.1.20:27587", "http://nas.local", "nas")) assertEquals(kept, false, read(kept).notEncrypted)
    }

    @Test
    fun `an address typed again as it was read is tried in the same places`() {
        listOf(
            "tv.example.net", "https://tv.example.net/login", "https://tv.example.net:8443", "tv.example.net:8443", "http://tv.example.net", "http://tv.example.net:80",
            "http://tv.example.net:27587", "192.168.1.20", "http://192.168.1.20", "http://192.168.1.20:80", "https://192.168.1.20", "nas", "http://nas", "https://nas.local", "[fe80::1]", "https://[fe80::1]:8443",
        ).forEach { given -> assertEquals("“$given”", c(given), c(ServerAddress.read(given)!!.typed)) }
    }
}
