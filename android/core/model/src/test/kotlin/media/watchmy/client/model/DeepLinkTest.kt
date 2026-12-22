package media.watchmy.client.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Test

class DeepLinkTest {
    @Test fun `parses the app's links`() {
        assertEquals(DeepLink.Play(9101), DeepLink.parse("watchmymedia://play/9101"))
        assertEquals(
            DeepLink.Play(9101, startMs = 60_000, title = "Harbor Lights", subtitle = "S03 E07 · The Long Dark"),
            DeepLink.parse("watchmymedia://play/9101?t=60000&title=Harbor%20Lights&subtitle=S03%20E07%20%C2%B7%20The%20Long%20Dark"),
        )
        assertEquals(DeepLink.Show(100), DeepLink.parse("watchmymedia://shows/100"))
        assertEquals(DeepLink.Show(100, 3), DeepLink.parse("watchmymedia://shows/100?season=3"))
        assertEquals(DeepLink.Show(100, 3, 100035), DeepLink.parse("watchmymedia://shows/100?season=3&episode=100035"))
        assertEquals("a bad episode is ignored", DeepLink.Show(100, 3), DeepLink.parse("watchmymedia://shows/100?season=3&episode=x"))
        assertEquals(DeepLink.Movie(500), DeepLink.parse("WATCHMYMEDIA://movies/500"))
        assertEquals(DeepLink.Movie(500), DeepLink.parse(" WatchMyMedia://movies/500/ "))
        assertEquals(DeepLink.LinkTv("KQ7F2W"), DeepLink.parse("watchmymedia://link?code=KQ7F2W"))
        assertEquals(DeepLink.LinkTv("KQ7 F2W"), DeepLink.parse("watchmymedia://link?code=KQ7%20F2W"))
        assertEquals(DeepLink.LinkTv(null), DeepLink.parse("watchmymedia://link"))
        assertEquals(DeepLink.LinkTv(null), DeepLink.parse("watchmymedia://link?code="))
        // Keys are decoded too (the phone used to decode only values).
        assertEquals(DeepLink.Show(100, 2), DeepLink.parse("watchmymedia://shows/100?%73eason=2"))
        // The phone launcher's shortcuts.
        assertEquals(DeepLink.Search, DeepLink.open("watchmymedia://search", null))
        assertEquals(DeepLink.Downloads, DeepLink.open("watchmymedia://downloads", null))
        assertEquals(DeepLink.LiveGuide, DeepLink.open("watchmymedia://live", null))
    }

    @Test fun `ignores anything else`() {
        assertNull(DeepLink.parse(null))
        assertNull(DeepLink.parse(""))
        assertNull(DeepLink.parse("https://home.example.net/link?code=KQ7F2W"))
        assertNull(DeepLink.parse("watchmymedia://play/abc"))
        assertNull(DeepLink.parse("watchmymedia://shows"))
        assertNull(DeepLink.parse("watchmymedia://settings"))
        assertNull(DeepLink.parse("not a uri at all %%"))
        assertNull(DeepLink.parse("watchmymedia://play/4?t=%zz"))
    }

    @Test fun `a launcher's link names the account it was published for`() {
        assertEquals("viewer-a", DeepLink.launcherAccount("watchmymedia://play/4?source=watch-next&account=viewer-a&title=Fiction"))
        assertEquals("", DeepLink.launcherAccount("watchmymedia://play/4?source=watch-next"))
        assertEquals("", DeepLink.launcherAccount("watchmymedia://play/4?account="))
        assertNull(DeepLink.launcherAccount("watchmymedia://play/4?title=Fiction"))
        assertNull(DeepLink.launcherAccount("https://example.com/?source=watch-next"))
    }

    @Test fun `a play link plays only when a launcher published it for the account signed in`() {
        val launcher = "watchmymedia://play/4?source=watch-next&account=viewer-a&t=60000&title=Fiction&subtitle=S01%20E02"
        assertEquals(DeepLink.Play(4, 60_000, "Fiction", "S01 E02"), DeepLink.open(launcher, "viewer-a"))
        assertNull("another account", DeepLink.open(launcher, "viewer-b"))
        assertNull("no one signed in", DeepLink.open(launcher, null))
        assertNull("a launcher link naming no account", DeepLink.open("watchmymedia://play/4?source=watch-next", "viewer-a"))
        // From a web page, a QR code or another app: the item's page, without its start or titles.
        assertEquals(DeepLink.Details(4), DeepLink.open("watchmymedia://play/4?t=60000&title=Fiction", "viewer-a"))
        assertEquals(DeepLink.Details(4), DeepLink.open("watchmymedia://play/4", null))
        // Every other link opens as it parses.
        assertEquals(DeepLink.Show(100, 3, 100035), DeepLink.open("watchmymedia://shows/100?season=3&episode=100035", null))
        assertEquals(DeepLink.Movie(500), DeepLink.open("watchmymedia://movies/500", "viewer-a"))
        assertEquals(DeepLink.LinkTv("KQ7F2W"), DeepLink.open("watchmymedia://link?code=KQ7F2W", null))
        assertNull(DeepLink.open("https://example.com/play/4", "viewer-a"))
        assertNull(DeepLink.open(null, "viewer-a"))
    }

    @Test fun `a launcher's link names the registered server whose account it was published for`() {
        fun saved(id: String, userId: Long?, signedIn: Boolean = userId != null) =
            SavedServer(Server(id, "$id server", "http://$id.local:27587", "1.0.0", 30), "Sam", signedIn, 0, userId)
        val living = saved("living", 1)
        val cabin = saved("cabin", 1)
        val den = saved("den", null)
        val all = listOf(living, cabin, den)
        assertNotEquals("the same person's id on two servers is two accounts", living.linkAccount(), cabin.linkAccount())
        assertNull("no one signed in there, so no account", den.linkAccount())
        assertNull(saved("left", 1, signedIn = false).linkAccount())

        val forCabin = DeepLink.newEpisode(showId = 700, season = 2, episodeId = 700023, account = cabin.linkAccount()!!)
        assertEquals(cabin, DeepLink.serverFor(forCabin, all))
        assertEquals(living, DeepLink.serverFor(DeepLink.live("5.1", living.linkAccount()!!), all))
        assertEquals(living, DeepLink.serverFor("watchmymedia://play/4?source=watch-next&account=${living.linkAccount()}", all))
        assertNull("an account that isn't on this device", DeepLink.serverFor(DeepLink.home("someone-else"), all))
        assertNull("a launcher link naming no account", DeepLink.serverFor("watchmymedia://play/4?source=watch-next", all))
        assertNull("a link from anywhere else names none", DeepLink.serverFor("watchmymedia://movies/500", all))
        assertNull(DeepLink.serverFor(null, all))
    }

    @Test fun `the widget's links play and open Home only for the account they name`() {
        val play = DeepLink.widgetPlay(9101, 754_000, "Harbor Lights", "S03 E07 · 29 min left", "viewer-a")
        assertEquals(
            DeepLink.Play(9101, startMs = 754_000, title = "Harbor Lights", subtitle = "S03 E07 · 29 min left"),
            DeepLink.open(play, "viewer-a"),
        )
        assertNull("another account opens nothing", DeepLink.open(play, "viewer-b"))
        assertNull("no one signed in opens nothing", DeepLink.open(play, null))
        assertEquals(DeepLink.Play(4, startMs = 0, title = "A & B"), DeepLink.open(DeepLink.widgetPlay(4, 0, "A & B", null, "viewer-a"), "viewer-a"))
        assertEquals(DeepLink.Home, DeepLink.open(DeepLink.widgetHome("viewer-a"), "viewer-a"))
        assertNull(DeepLink.open(DeepLink.widgetHome("viewer-a"), "viewer-b"))
        assertEquals("viewer-a", DeepLink.launcherAccount(DeepLink.widgetHome("viewer-a")))
    }

    @Test fun `a link to a server carries its address and maybe a user name`() {
        assertEquals(
            DeepLink.Connect("https://tv.harbourhouse.example", "Riley"),
            DeepLink.parse("watchmymedia://connect?address=https%3A%2F%2Ftv.harbourhouse.example&name=Riley"),
        )
        assertEquals("written by hand", DeepLink.Connect("tv.harbourhouse.example"), DeepLink.parse("watchmymedia://connect?address=tv.harbourhouse.example"))
        assertEquals(DeepLink.Connect("http://192.168.1.20:27587", "Zoë Ng"), DeepLink.parse("WatchMyMedia://Connect/?name=Zo%C3%AB%20Ng&address=http%3A%2F%2F192.168.1.20%3A27587"))
        assertEquals("what it doesn't know is ignored", DeepLink.Connect("tv.example.net", "Riley"), DeepLink.parse("watchmymedia://connect?address=tv.example.net&password=hunter2&code=KQ7F2W&name=Riley&play=1#x"))
        // Another app's link inside is only an address, for the address rules to refuse.
        assertEquals(DeepLink.Connect("watchmymedia://link?code=KQ7F2W"), DeepLink.parse("watchmymedia://connect?address=watchmymedia%3A%2F%2Flink%3Fcode%3DKQ7F2W"))
        for (none in listOf("watchmymedia://connect", "watchmymedia://connect?name=Riley", "watchmymedia://connect?address=", "watchmymedia://connect?address=%zz", "https://tv.example.net/connect?address=tv.example.net")) {
            assertNull(none, DeepLink.parse(none))
        }
    }

    @Test fun `a link's user name is text alone, and no longer than a name can be`() {
        fun name(encoded: String) = (DeepLink.parse("watchmymedia://connect?address=tv.example.net&name=$encoded") as DeepLink.Connect).name
        for (empty in listOf("", "%20", "%0A%09", "%E2%80%AE", "%00")) assertNull("“$empty”", name(empty))
        assertEquals("Riley", name("%20%0ARi%00ley%0D%0A"))
        assertEquals("nothing that turns the words around", "Riley", name("%E2%80%AERiley%E2%80%AC"))
        assertEquals("Anna-Lena O'Shea", name("Anna-Lena%20O%27Shea"))
        assertEquals("a".repeat(64), name("a".repeat(65)))
        assertEquals("cut, and trimmed again", "a".repeat(63), name("a".repeat(63) + "%20%20b"))
        assertEquals("a picture is one character, never half of one", "\uD83C\uDFAC".repeat(64), name("%F0%9F%8E%AC".repeat(70)))
    }

    @Test fun `a link to a server is no account's, whatever is written in it`() {
        val living = SavedServer(Server("living", "Living", "http://living.local:27587", "1.0.0", 30), "Sam", signedIn = false, 0, 1)
        val cabin = living.copy(server = living.server.copy(id = "cabin"), signedIn = true)
        for (start in listOf("watchmymedia://connect", "watchmymedia://CONNECT/", "watchmymedia:/connect", "watchmymedia:///connect")) {
            val link = "$start?address=tv.example.net&source=watch-next&account=${cabin.linkAccount()}"
            assertEquals(link, DeepLink.Connect("tv.example.net"), DeepLink.parse(link))
            assertNull(link, DeepLink.launcherAccount(link))
            assertNull(link, DeepLink.serverFor(link, listOf(living, cabin)))
            assertNull(link, DeepLink.elsewhere(link, listOf(living, cabin), "living"))
        }
        assertNull(DeepLink.launcherAccount("watchmymedia://connect?account=${cabin.linkAccount()}"))
    }
}
