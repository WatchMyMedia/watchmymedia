package media.watchmy.client.widget

import android.graphics.Bitmap
import java.io.File
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.DeepLink
import media.watchmy.client.model.linkAccount
import media.watchmy.client.model.watchNextAccount
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

/**
 * The widget's refresh on the fakes: Continue watching's titles for the
 * account in use, no server's address kept, a server out of reach kept
 * dimmed, and nothing of an account kept once it signs out or another
 * signs in.
 */
@RunWith(RobolectricTestRunner::class)
class ContinueWidgetRefreshTest {
    @get:Rule val folder = TemporaryFolder()
    private var latency = 0L
    private var placed = true
    private var shown = 0
    private var fetched = 0

    @Before fun noLatency() { latency = fakeLatencyMs; fakeLatencyMs = 0 }
    @After fun restore() { fakeLatencyMs = latency }

    private fun refresh(services: FakeAppServices, store: ContinueWidgetStore, now: Long = 1_000) = ContinueWidgetRefresh(
        services = { services },
        store = store,
        placed = { placed },
        fetchArt = { fetched++; Bitmap.createBitmap(16, 9, Bitmap.Config.ARGB_8888) },
        show = { shown++ },
        now = { now },
    )

    private fun account(s: FakeAppServices) = watchNextAccount(s.servers.current.value?.server, s.auth.user.value)!!

    @Test fun `signed in, it keeps Continue watching's first titles, for the account, with no address`() = runTest {
        val services = FakeAppServices(several = false)
        val store = ContinueWidgetStore(folder.newFolder("w"))
        refresh(services, store).refresh()
        val state = store.read()!!
        val expected = services.library.continueWatching().take(MAX_TITLES).map { it.title }
        assertEquals(WidgetState.Kind.Titles, state.kind)
        assertEquals(expected, state.titles.map { it.title })
        assertEquals(account(services), state.account)
        state.titles.forEach { assertTrue(it.link, DeepLink.open(it.link, account(services)) is DeepLink.Play) }
        assertEquals(DeepLink.Home, DeepLink.open(state.home, account(services)))
        val kept = File(folder.root, "w/${ContinueWidgetStore.STATE}").readText()
        assertFalse("no server address", kept.contains(services.servers.current.value!!.server.baseUrl))
        assertEquals(1, shown)
        assertTrue("pictures kept", state.titles.all { it.art != null && store.hasArt(it.art!!) })

        // A picture kept already isn't fetched again.
        val before = fetched
        refresh(services, store).refresh()
        assertEquals(before, fetched)
    }

    @Test fun `with several servers each title plays for the account of the server whose copy it is`() = runTest {
        val services = FakeAppServices(several = true)
        val store = ContinueWidgetStore(folder.newFolder("w"))
        refresh(services, store).refresh()
        val accounts = services.servers.saved.first().mapNotNull { it.linkAccount() }.toSet()
        val state = store.read()!!
        assertTrue(state.titles.isNotEmpty())
        state.titles.forEach { assertTrue(it.link, DeepLink.launcherAccount(it.link) in accounts) }
    }

    @Test fun `a server out of reach keeps the titles, dimmed under its name`() = runTest {
        val services = FakeAppServices(several = false)
        val store = ContinueWidgetStore(folder.newFolder("w"))
        refresh(services, store).refresh()
        val titles = store.read()!!.titles
        services.library.offline = true
        refresh(services, store, now = 5_000).refresh()
        val state = store.read()!!
        assertEquals(WidgetState.Kind.Titles, state.kind)
        assertEquals(titles, state.titles)
        assertEquals(services.servers.current.value!!.server.name, state.unreachable)
        assertEquals(5_000L, state.unreachableAtMs)

        services.library.offline = false
        refresh(services, store).refresh()
        assertNull("back in reach", store.read()!!.unreachable)
    }

    @Test fun `signing out keeps nothing, and asks to sign in`() = runTest {
        val services = FakeAppServices(several = false)
        val dir = folder.newFolder("w")
        val store = ContinueWidgetStore(dir)
        val widget = refresh(services, store)
        widget.refresh()
        assertTrue(dir.listFiles()!!.any { it.name.startsWith(ContinueWidgetStore.ART_PREFIX) })
        services.auth.signOut()
        widget.signedOut()
        assertEquals(WidgetState.SignedOut, store.read())
        assertEquals(listOf(ContinueWidgetStore.STATE), dir.listFiles()!!.map { it.name })
    }

    @Test fun `another account's titles and pictures go before this one's are kept`() = runTest {
        val services = FakeAppServices(several = false)
        val dir = folder.newFolder("w")
        val store = ContinueWidgetStore(dir)
        File(dir, "art-someone.jpg").writeText("x")
        store.write(WidgetState(WidgetState.Kind.Titles, "someone-else", null, listOf(WidgetTitle("Theirs", "", null, "", "art-someone.jpg", "x", ""))))
        services.library.offline = true
        refresh(services, store).refresh()
        val state = store.read()!!
        assertEquals(account(services), state.account)
        assertEquals("nothing of theirs, even out of reach", WidgetState.Kind.Nothing, state.kind)
        assertFalse(File(dir, "art-someone.jpg").exists())
    }

    @Test fun `with no widget placed it does nothing`() = runTest {
        placed = false
        val services = FakeAppServices(several = false)
        val dir = folder.newFolder("w")
        refresh(services, ContinueWidgetStore(dir)).refresh()
        assertEquals(0, shown)
        assertTrue(dir.listFiles().isNullOrEmpty())
    }

    @Test fun `signed out from the start, it asks to sign in`() = runTest {
        val services = FakeAppServices(signedIn = false, several = false)
        val store = ContinueWidgetStore(folder.newFolder("w"))
        refresh(services, store).refresh()
        assertNotNull(store.read())
        assertEquals(WidgetState.SignedOut, store.read())
    }
}
