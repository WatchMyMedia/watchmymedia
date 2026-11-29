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
    fun `read as the server picker reads an address, with no user name, a name that may end in a dot, and a scheme`() {
        assertFalse("a user name where the host is", passkeysWorkAt("https://sam@media.example.com"))
        assertFalse("localhost is only the user name here", passkeysWorkAt("http://localhost@media.example.com"))
        assertFalse(passkeysWorkAt("https://localhost:secret@192.168.1.20"))
        assertTrue("the root's dot", passkeysWorkAt("https://media.example.com."))
        assertTrue(passkeysWorkAt("http://localhost.:27587"))
        assertFalse("an address by number, with a dot after", passkeysWorkAt("https://192.168.1.20.:27587"))
        assertFalse("a name that starts with localhost isn't on this device", passkeysWorkAt("http://localhost.evil.com:27587"))
        assertTrue("over https it is a name like any other", passkeysWorkAt("https://localhost.evil.com"))
        assertFalse("a name that starts with digits, over http", passkeysWorkAt("http://1.2.3.4.example"))
        assertTrue("is still a name over https", passkeysWorkAt("https://1.2.3.4.example"))
        assertFalse("no scheme", passkeysWorkAt("media.example.com"))
        assertFalse("no scheme, so localhost reads as one", passkeysWorkAt("localhost:27587"))
        assertFalse(passkeysWorkAt("ftp://media.example.com"))
        assertFalse("a backslash where the host ends", passkeysWorkAt("https://media.example.com\\@evil.example"))
    }

    @Test
    fun `sign-in offers the server's page where the server has passkeys here and a browser can use one`() {
        val media = Server("srv-media", "Media", "https://media.example.com", "2.4.0", PASSKEYS_API_LEVEL, passkeys = true)
        assertTrue(offersPasskeys(media))
        assertFalse("no passkey here", offersPasskeys(media.copy(passkeys = false)))
        assertFalse("a server below their level can't say", offersPasskeys(media.copy(apiLevel = PASSKEYS_API_LEVEL - 1)))
        assertFalse("its first account is made on its page first", offersPasskeys(media.copy(setupRequired = true)))
        assertFalse(offersPasskeys(null))
        // Someone has one at its https name, and this device reaches it over plain http to that name: the page can't take it.
        assertFalse("not over plain http to a name", offersPasskeys(media.copy(baseUrl = "http://media.example.com:27587")))
        assertFalse("nor at an address by number", offersPasskeys(media.copy(baseUrl = "https://192.168.1.20:27587")))
        assertTrue("on this device, over http", offersPasskeys(media.copy(baseUrl = "http://localhost:27587")))
    }

    @Test
    fun `Account and devices has a Passkeys row while the server has them on, which opens only where they work`() {
        val https = Server("s", "Media", "https://media.example.com", "2.4.0", PASSKEYS_API_LEVEL)
        assertEquals(PasskeysRow.Opens, passkeysRow(https, on = true))
        assertEquals("whether anyone has one yet", PasskeysRow.Opens, passkeysRow(https.copy(passkeys = false), on = true))
        assertEquals(PasskeysRow.Unusable, passkeysRow(https.copy(baseUrl = "http://192.168.1.20:27587"), on = true))
        assertEquals("an admin turned them off", PasskeysRow.None, passkeysRow(https, on = false))
        assertEquals("until the server has said", PasskeysRow.None, passkeysRow(https, on = null))
        assertEquals(PasskeysRow.None, passkeysRow(https.copy(apiLevel = PASSKEYS_API_LEVEL - 1), on = true))
        assertEquals(PasskeysRow.None, passkeysRow(null, on = true))
    }

    @Test
    fun `the wait under the code counts its minutes`() {
        assertEquals("Waiting for approval · the code lasts 10 minutes", PasskeyWords.waiting(10))
        assertEquals("Waiting for approval · the code lasts 1 minute", PasskeyWords.waiting(1))
    }
}
