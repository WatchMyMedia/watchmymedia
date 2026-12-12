package media.watchmy.client.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Search settings' index on the phone and the tablet: it holds the groups
 * the menu shows and no others, follows the same facts for the rows on each
 * page, and names them as each layout's page does.
 */
class SettingsIndexTest {
    private val newest = ServerFeatures(maxOf(PASSKEYS_API_LEVEL, AI_API_LEVEL))
    private val admin = SettingsShown(
        newest, downloads = true, downloadsHeld = true, requests = true, inbox = true, serverSettings = true, reminders = true, passkeys = true,
        ai = AiState.Own,
    )
    private val member = SettingsShown(newest, downloads = true)

    private fun ids(index: List<SearchGroup>) = index.flatMap { g -> g.items.map { "${g.id}/${it.id}" } }

    @Test
    fun `the index is the menu's groups, in its order`() {
        for (shown in listOf(admin, member, SettingsShown(ServerFeatures(0)))) {
            assertEquals(shown.groups.map { it.name }, settingsIndex(shown, tablet = false, device = "phone").map { it.id })
            assertEquals(shown.groups.map { shown.title(it) }, settingsIndex(shown, tablet = true, device = "tablet").map { it.name })
        }
        assertEquals(SettingsGroup.entries, admin.groups)
    }

    @Test
    fun `a member finds no server settings`() {
        val index = settingsIndex(member, tablet = false, device = "phone")
        assertTrue(index.none { settingsGroupOf(it.id)!!.server })
        assertTrue(searchGroups(index, "libraries").isEmpty)
        assertTrue(searchGroups(index, "inbox").isEmpty)
        val forAdmin = searchGroups(settingsIndex(admin, tablet = false, device = "phone"), "libraries")
        assertEquals(listOf(SettingsGroup.ServerSettings.name), forAdmin.groups.map { it.id })
    }

    @Test
    fun `an older server's index has none of what it lacks`() {
        val old = SettingsShown(ServerFeatures(SUBTITLE_PREFERENCES_API_LEVEL), downloads = true)
        val index = settingsIndex(old, tablet = false, device = "phone")
        assertEquals(listOf("Playback", "Subtitles", "Downloads", "Account & devices", "About"), index.map { it.name })
        val all = ids(index)
        listOf("audio-languages", "boost-dialogue", "reduce-loud-sounds", "subtitle-size", "passkeys", "reminder-time").forEach { anchor ->
            assertTrue("$anchor isn't on an older server's pages", all.none { it.endsWith("/$anchor") })
        }
        assertTrue(searchGroups(index, "home rows").isEmpty)
        assertTrue(searchGroups(index, "notifications").isEmpty)
    }

    @Test
    fun `each row's condition is its page's`() {
        val phone = ids(settingsIndex(admin, tablet = false, device = "phone"))
        assertTrue("Playback/reminder-time" in phone)
        assertTrue("Downloads/remove-downloads" in phone)
        assertTrue("Account/passkeys" in phone)
        assertTrue("Languages/subtitle-size" in phone)
        val bare = ids(settingsIndex(admin.copy(reminders = false, downloadsHeld = false, passkeys = false), tablet = false, device = "phone"))
        assertFalse("Playback/reminder-time" in bare)
        assertFalse("Downloads/remove-downloads" in bare)
        assertFalse("Account/passkeys" in bare)
    }

    @Test
    fun `every group in the menu's enum has a page or opens a screen of its own`() {
        // The groups whose rows open another screen or the web app have nothing to bring into view; the rest each list settings.
        val pages = SettingsGroup.entries - setOf(SettingsGroup.HomeRows, SettingsGroup.Requests, SettingsGroup.Inbox, SettingsGroup.ServerSettings)
        pages.forEach { group -> assertTrue("$group lists its settings", settingsEntries(group, admin, tablet = false, device = "phone").isNotEmpty()) }
        val all = ids(settingsIndex(admin, tablet = true, device = "tablet"))
        assertEquals("no anchor twice in a group", all.size, all.toSet().size)
    }

    @Test
    fun `AI is a group only where the person has it, and its rows follow whose key is in use`() {
        assertFalse("AI off", SettingsGroup.Ai in member.groups)
        assertFalse("no access", SettingsGroup.Ai in member.copy(ai = AiState.NoAccess).groups)
        assertFalse("a server older than AI, whose state is Off", SettingsGroup.Ai in SettingsShown(ServerFeatures(AI_API_LEVEL - 1)).groups)
        fun rows(state: AiState) = settingsEntries(SettingsGroup.Ai, admin.copy(ai = state), tablet = false, device = "phone").map { it.id }
        assertEquals(listOf("ai-key", "ai-model", "ai-remove", "ai-scene", "ai-recap", "ai-ask", "ai-tonight"), rows(AiState.Own))
        assertEquals(listOf("ai-add-key", "ai-scene", "ai-recap", "ai-ask", "ai-tonight"), rows(AiState.Server))
        assertEquals(listOf("ai-add-key"), rows(AiState.NoKey))
        val index = settingsIndex(admin, tablet = false, device = "phone")
        fun found(typed: String) = searchGroups(index, typed).groups.flatMap { g -> listOfNotNull(g.id.takeIf { g.matched }) + g.items.map { "${g.id}/${it.id}" } }
        assertTrue("Ai/ai-key" in found("API key"))
        assertTrue("Ai" in found("anthropic"))
        assertTrue("Ai/ai-model" in found("model"))
        assertTrue("Ai/ai-ask" in found("ask"))
    }

    @Test
    fun `each layout names a setting as its page does`() {
        val phone = searchGroups(settingsIndex(admin, tablet = false, device = "phone"), "intro").groups.single()
        assertEquals("Intro", phone.items.single().name.text)
        val tablet = searchGroups(settingsIndex(admin, tablet = true, device = "tablet"), "intro").groups.single()
        assertEquals("Skip intro", tablet.items.single().name.text)
        // "On this phone" on a phone's page, "On this tablet" on a tablet's.
        assertEquals(onThisDevice("tablet"), searchGroups(settingsIndex(admin, tablet = true, device = "tablet"), "tablet").groups.first().items.first().line?.text)
    }

    @Test
    fun `typing finds a setting under its group, and the group is shown as its parent`() {
        val result = searchGroups(settingsIndex(admin, tablet = false, device = "phone"), "sub")
        val languages = result.groups.first { it.id == SettingsGroup.Languages.name }
        assertTrue(languages.matched)
        assertEquals(
            listOf("start-subtitles", "subtitle-languages", "subtitle-size", "automatic-download"),
            languages.items.map { it.id },
        )
        // Automatic download is found by its heading, which becomes its second line.
        assertEquals("Online subtitles", languages.items.last().line?.text)
        val down = searchGroups(settingsIndex(admin, tablet = false, device = "phone"), "down")
        assertEquals(listOf("Languages", "Downloads"), down.groups.map { it.id })
    }

    @Test
    fun `a web app's tab is another word for Server settings, which then opens that tab`() {
        val index = settingsIndex(admin, tablet = false, device = "phone")
        val hit = searchGroups(index, "transcod").groups.single()
        assertEquals(SettingsGroup.ServerSettings.name, hit.id)
        assertEquals("transcoding", webServerTab(hit))
        assertEquals("Transcoding is in the web app", inTheWebApp(hit.line!!.text))
        assertEquals("history", webServerTab(searchGroups(index, "watch history").groups.single()))
        // Found by its own name, it opens Settings as it always has.
        val byName = searchGroups(index, "server settings").groups.single()
        assertNull(webServerTab(byName))
        assertEquals("https://wmm.example/settings", serverSettingsUrl("https://wmm.example/"))
        assertEquals("https://wmm.example/settings/live-tv", serverSettingsUrl("https://wmm.example/", "live-tv"))
    }

    @Test
    fun `the other words in the plan find what they name`() {
        val index = settingsIndex(admin, tablet = false, device = "phone")
        fun found(typed: String) = searchGroups(index, typed).groups.flatMap { g -> listOfNotNull(g.id.takeIf { g.matched }) + g.items.map { "${g.id}/${it.id}" } }
        assertTrue("Playback/quality" in found("4K"))
        assertTrue("Playback/quality" in found("resolution"))
        assertTrue("Languages" in found("captions"))
        assertTrue("Languages/audio-languages" in found("dub"))
        assertTrue("Languages/boost-dialogue" in found("loud"))
        assertTrue("Playback/autoplay" in found("binge"))
        assertTrue("Downloads/wifi-only" in found("wifi"))
        assertTrue("Account/sign-out" in found("log out"))
        assertTrue("Account/device-name" in found("rename"))
        assertTrue("Account/link-tv" in found("QR"))
        assertTrue("About" in found("version"))
        assertTrue("Languages/automatic-download" in found("OpenSubtitles"))
        assertTrue(searchGroups(index, "parental").isEmpty)
    }
}
