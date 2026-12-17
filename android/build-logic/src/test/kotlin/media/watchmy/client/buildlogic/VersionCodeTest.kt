package media.watchmy.client.buildlogic

import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

/** Version codes rise with the tags, pre-releases before their release, and stay inside what Play takes. */
class VersionCodeTest {
    @Test fun `the documented examples`() {
        assertEquals(10200361, versionCodeOf("1.2.3-rc.1"))
        assertEquals(10200399, versionCodeOf("1.2.3"))
        assertEquals(10400099, versionCodeOf("1.4.0"))
    }

    @Test fun `tags in release order give rising codes`() {
        val tags = listOf(
            "0.9.9",
            "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.2", "1.0.0-alpha.29",
            "1.0.0-beta", "1.0.0-beta.1", "1.0.0-beta.29",
            "1.0.0-rc", "1.0.0-rc.1", "1.0.0-rc.2", "1.0.0-rc.29",
            "1.0.0",
            "1.0.1-alpha.1", "1.0.1", "1.0.499",
            "1.1.0-rc.1", "1.1.0", "1.99.499",
            "2.0.0-alpha.1", "2.0.0",
        )
        val codes = tags.map(::versionCodeOf)
        tags.zipWithNext().zip(codes.zipWithNext()).forEach { (versions, pair) ->
            assertTrue("${versions.first} (${pair.first}) should come before ${versions.second} (${pair.second})", pair.first < pair.second)
        }
    }

    @Test fun `a pre-release written with or without its dot is the same`() {
        assertEquals(versionCodeOf("1.2.3-rc.4"), versionCodeOf("1.2.3-rc4"))
        assertEquals(versionCodeOf("1.2.3-beta.0"), versionCodeOf("1.2.3-beta"))
    }

    @Test fun `the largest version stays inside Play's limit`() {
        assertEquals(999_949_999, versionCodeOf("99.99.499"))
        assertEquals(1_999_949_999, tvVersionCodeOf("99.99.499"))
        assertTrue(tvVersionCodeOf("99.99.499") <= MAX_PLAY_VERSION_CODE)
        assertEquals(1, versionCodeOf("0.0.0-alpha.1"))
        assertEquals(0, versionCodeOf("0.0.0-alpha"))
    }

    @Test fun `the TV bundle's code is the app's plus the offset`() {
        assertEquals(1_020_900_199, tvVersionCodeOf("2.9.1"))
        assertEquals(1_030_200_099, tvVersionCodeOf("3.2.0"))
        assertEquals(1_010_200_361, tvVersionCodeOf("1.2.3-rc.1"))
    }

    @Test fun `every later TV bundle updates the TVs that installed the first one`() {
        // The first, 2.9.1's, is on Android TVs from Play at 1020900199, and a TV never updates
        // to a lower code than the one it has.
        listOf("2.9.2", "2.10.0", "3.2.0", "3.2.1", "3.3.0-alpha", "4.0.0").forEach { version ->
            assertTrue(version, tvVersionCodeOf(version) > 1_020_900_199)
        }
    }

    @Test fun `a TV code rises from one release to the next by what the phone's does`() {
        listOf("3.2.0" to "3.2.1", "3.2.1" to "3.3.0", "3.9.0" to "4.0.0-rc.1").forEach { (from, to) ->
            assertEquals("$from to $to", versionCodeOf(to) - versionCodeOf(from), tvVersionCodeOf(to) - tvVersionCodeOf(from))
        }
    }

    @Test fun `TV codes keep the tags' order and sit above their own release's phone code`() {
        val tags = listOf("0.0.0-alpha", "1.0.0-rc.1", "1.0.0", "2.9.1", "2.10.1", "2.10.499", "2.11.0-alpha", "99.99.499")
        val tv = tags.map(::tvVersionCodeOf)
        assertEquals(tv.sorted(), tv)
        tags.forEach { assertTrue(it, tvVersionCodeOf(it) > versionCodeOf(it)) }
    }

    @Test fun `every TV code is above every phone code`() {
        assertTrue(versionCodeOf("99.99.499") < TV_VERSION_CODE_OFFSET)
        assertTrue(tvVersionCodeOf("0.0.0-alpha") > versionCodeOf("99.99.499"))
    }

    @Test fun `out of range parts are refused`() {
        listOf("100.0.0", "1.100.0", "1.0.500", "1.0.1000", "1.0.0-rc.30", "1.0.0-alpha.30").forEach { version ->
            assertThrows(version, IllegalArgumentException::class.java) { versionCodeOf(version) }
            assertThrows(version, IllegalArgumentException::class.java) { tvVersionCodeOf(version) }
        }
    }

    @Test fun `anything but major minor patch is refused`() {
        listOf("1.2", "v1.2.3", "1.2.3-dev", "1.2.3-rc.1-extra", "1.2.3.4", "").forEach { version ->
            assertThrows(version, IllegalStateException::class.java) { versionCodeOf(version) }
        }
    }
}
