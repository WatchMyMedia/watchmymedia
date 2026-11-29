package media.watchmy.client.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PasskeysTest {
    @Test
    fun `passkeys work at an https name, and on localhost over http, as browsers allow`() {
        assertTrue(passkeysWorkAt("https://media.example.com"))
        assertTrue(passkeysWorkAt("https://media.example.com:8443/wmm"))
        assertTrue(passkeysWorkAt("https://machine.tailnet.ts.net"))
        assertTrue(passkeysWorkAt("HTTPS://Media.Example.com"))
        assertTrue(passkeysWorkAt("http://localhost:27587"))
        assertTrue(passkeysWorkAt("http://wmm.localhost:27587"))
    }

    @Test
    fun `not at an address by number, nor over plain http to a name`() {
        assertFalse(passkeysWorkAt("http://192.168.1.20:27587"))
        assertFalse("a passkey can't belong to an IP address, https or not", passkeysWorkAt("https://192.168.1.20:27587"))
        assertFalse(passkeysWorkAt("https://[fd7a:115c::1]:27587"))
        assertFalse(passkeysWorkAt("http://[::1]:27587"))
        assertFalse(passkeysWorkAt("http://nas.local:27587"))
        assertFalse(passkeysWorkAt("http://media.example.com"))
        assertFalse(passkeysWorkAt("http://127.0.0.1:27587"))
        assertFalse(passkeysWorkAt(""))
    }

    @Test
    fun `Account and devices has a Passkeys row from their level, which opens only where they work`() {
        val https = Server("s", "Media", "https://media.example.com", "2.4.0", PASSKEYS_API_LEVEL)
        assertEquals(PasskeysRow.Opens, passkeysRow(https))
        assertEquals("whether anyone has one yet", PasskeysRow.Opens, passkeysRow(https.copy(passkeys = false)))
        assertEquals(PasskeysRow.Unusable, passkeysRow(https.copy(baseUrl = "http://192.168.1.20:27587")))
        assertEquals(PasskeysRow.None, passkeysRow(https.copy(apiLevel = PASSKEYS_API_LEVEL - 1)))
        assertEquals(PasskeysRow.None, passkeysRow(null))
    }

    @Test
    fun `the wait under the code counts its minutes`() {
        assertEquals("Waiting for approval · the code lasts 10 minutes", PasskeyWords.waiting(10))
        assertEquals("Waiting for approval · the code lasts 1 minute", PasskeyWords.waiting(1))
    }
}
