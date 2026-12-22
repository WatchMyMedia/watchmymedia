package media.watchmy.client.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ConnectTest {
    @Test fun `an address on the local network is told from one elsewhere, however it was typed`() {
        for (address in listOf(
            "192.168.1.20", "192.168.1.20:8080", "192.168.1.20/web", " http://nas.local:27587 ", "NAS.LOCAL.", "nas", "http://nas/login?next=/x",
            "[fd00::5]:27587", "fd00::5", "10.0.0.4", "172.20.0.4", "https://192.168.1.20",
        )) {
            assertTrue(address, isLocalAddress(address))
            assertTrue(address, isHomeOnlyAddress(address))
        }
        for (address in listOf(
            "tv.example.net", "https://tv.example.net/login", "tv.example.net.", "tv.example.net:8443", "203.0.113.5", "172.32.0.4",
            // The page's address holds another one; its own host is what counts.
            "https://tv.example.net/login?next=http://192.168.1.20", "tv.example.net/login?next=http://192.168.1.20", "", "https://",
        )) {
            assertFalse(address, isLocalAddress(address))
            assertFalse(address, isHomeOnlyAddress(address))
        }
    }

    @Test fun `Tailscale's addresses are not only for home`() {
        for (address in listOf("100.101.102.103", "100.64.0.1", "http://100.64.0.1:27587")) {
            assertFalse(address, isHomeOnlyAddress(address))
            assertFalse("still no reason to warn about http", isNotEncrypted(address))
        }
        assertFalse("beside that range, an ordinary address", isLocalAddress("100.128.0.1"))
    }

    @Test fun `a server used before says who used it and when`() {
        val now = 1_800_000_000_000L
        val server = Server("srv-1", "Harbour House", "https://tv.example.net", "3.3.0", 40)
        assertEquals("Sam · last used 3 days ago", usedBeforeLine(SavedServer(server, "Sam", signedIn = false, now - 3 * 86_400_000L), now))
        assertEquals("Not signed in", usedBeforeLine(SavedServer(server, null, signedIn = false, now), now))
    }
}
