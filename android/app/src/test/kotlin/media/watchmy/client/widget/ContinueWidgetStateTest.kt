package media.watchmy.client.widget

import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.DeepLink
import media.watchmy.client.model.Where
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

/** The widget's titles from Continue watching, how a server out of reach keeps them, and the state as it is kept. */
@RunWith(RobolectricTestRunner::class)
class ContinueWidgetStateTest {
    private fun item(fileId: Long, title: String, next: Boolean = false, where: Where = Where.Here, position: Long = 754_000, duration: Long = 2_494_000) = ContinueItem(
        kind = ContinueItem.Kind.Episode, title = title, subtitle = "The Long Dark", posterPath = null, backdropPath = "/b.jpg", stillPath = null,
        fileId = fileId, movieId = null, showId = 7, episodeId = 70, season = 3, episode = 7,
        positionMs = if (next) 0 else position, durationMs = duration, next = next, where = where,
    )

    private val accounts = mapOf<String?, String?>(null to "viewer-a", "cabin" to "viewer-c")

    @Test fun `titles keep Home's order, at most three, each playing for its own server's account`() {
        val items = listOf(
            item(1, "Harbor Lights"),
            item(2, "Valley Bake-Off", next = true),
            item(3, "The Copper Orchard", where = Where(serverId = "cabin", serverName = "Cabin")),
            item(4, "Fourth"),
        )
        val titles = widgetTitles(items, inUse = "living", accountOf = accounts::get) { "art-${it.fileId}.jpg" }
        assertEquals(listOf("Harbor Lights", "Valley Bake-Off", "The Copper Orchard"), titles.map { it.title })
        assertEquals(DeepLink.Play(1, 754_000, "Harbor Lights", "The Long Dark"), DeepLink.open(titles[0].link, "viewer-a"))
        assertEquals(754_000f / 2_494_000f, titles[0].progress!!, 0.0001f)
        assertEquals("living", titles[0].serverId)
        assertNull("a next episode starts from the beginning, with no bar", titles[1].progress)
        assertEquals(0L, (DeepLink.open(titles[1].link, "viewer-a") as DeepLink.Play).startMs)
        assertEquals("cabin", titles[2].serverId)
        assertEquals("viewer-c", DeepLink.launcherAccount(titles[2].link))
        assertEquals("art-1.jpg", titles[0].art)
        assertEquals("Resume Harbor Lights, S03 E07 · 29 min left", titles[0].spoken)
    }

    @Test fun `a server no one is signed in to here is left out`() {
        val items = listOf(item(1, "Harbor Lights", where = Where(serverId = "den", serverName = "Den")), item(2, "Valley Bake-Off"))
        assertEquals(listOf("Valley Bake-Off"), widgetTitles(items, "living", accounts::get) { null }.map { it.title })
    }

    @Test fun `out of reach, the titles stay dimmed but for servers signed out since`() {
        val titles = widgetTitles(
            listOf(item(1, "Harbor Lights"), item(3, "The Copper Orchard", where = Where(serverId = "cabin", serverName = "Cabin"))),
            "living", accounts::get,
        ) { null }
        val state = WidgetState(WidgetState.Kind.Titles, "viewer-a", DeepLink.widgetHome("viewer-a"), titles)
        val off = state.unreachable("Home server", 1_000, signedIn = setOf("living"))
        assertEquals(WidgetState.Kind.Titles, off.kind)
        assertEquals("Home server", off.unreachable)
        assertEquals(listOf("Harbor Lights"), off.titles.map { it.title })
        val none = state.unreachable("Home server", 1_000, signedIn = emptySet())
        assertEquals(WidgetState.Kind.Nothing, none.kind)
        assertNull(none.unreachable)
    }

    @Test fun `the state reads back as it was written, and anything else reads as nothing`() {
        val titles = widgetTitles(listOf(item(1, "Harbor Lights & Co"), item(2, "Valley \"Bake-Off\"", next = true)), "living", accounts::get) { "art-x.jpg" }
        val state = WidgetState(WidgetState.Kind.Titles, "viewer-a", DeepLink.widgetHome("viewer-a"), titles, unreachable = "Home server", unreachableAtMs = 42)
        assertEquals(state, widgetStateFromJson(state.toJson()))
        assertEquals(WidgetState.SignedOut, widgetStateFromJson(WidgetState.SignedOut.toJson()))
        assertNull(widgetStateFromJson("{"))
        assertNull(widgetStateFromJson("""{"kind":"Somewhere"}"""))
    }
}
