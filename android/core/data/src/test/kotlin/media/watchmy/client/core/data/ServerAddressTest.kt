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
}
