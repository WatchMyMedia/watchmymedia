package media.watchmy.client.core.playback

import android.content.ContentProvider
import android.content.ContentValues
import android.database.Cursor
import android.database.MatrixCursor
import android.net.Uri
import androidx.tvprovider.media.tv.TvContractCompat
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.TestCoroutineScheduler
import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.LibraryTotals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowContentResolver

/**
 * Watch Next and the preview channel are kept only where the launcher shows
 * them. A Fire TV is a TV in everything else the player does, and nothing
 * there reads or writes Android TV's provider, whether or not it has one.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class LauncherRowsTest {
    private val provider = Launcher().also { ShadowContentResolver.registerProviderInternal(TvContractCompat.AUTHORITY, it) }

    private val partway = ContinueItem(ContinueItem.Kind.Movie, "Dead Reckoning Bay", null, null, "/b.jpg", null, 9002, 500, null, null, null, null, 31 * 60_000L, 103 * 60_000L)
    private val library = object : LibraryRepository by object : StubLibrary() {} {
        override suspend fun home() = HomeData(null, listOf(partway), emptyList(), emptyList(), emptyList(), emptyList(), LibraryTotals(1, 1, 1, 2, 0), null, null, null)
    }

    private fun engine(launcherRows: Boolean?): PlaybackEngine {
        val app = RuntimeEnvironment.getApplication()
        val gateway = FakeGateway(TestClock(TestCoroutineScheduler()))
        return if (launcherRows == null) {
            PlaybackEngine(app, gateway, FakePreferences(), CLIENT, library = library, watchNextAccount = "viewer-a")
        } else {
            PlaybackEngine(app, gateway, FakePreferences(), CLIENT, library = library, watchNextAccount = "viewer-a", launcherRows = launcherRows)
        }
    }

    /** What the app does with the engine on a TV: Home's loads, a mark, and a change of who is signed in. */
    private fun use(engine: PlaybackEngine) = runBlocking {
        engine.screensLibrary(library).home()
        engine.setWatchNextAccount("viewer-b")
        engine.setWatchNextAccount(null)
    }

    @Test fun `without the launcher's rows nothing touches Android TV's provider`() {
        val engine = engine(launcherRows = false)
        assertSame("the screens' library is the server's own", library, engine.screensLibrary(library))
        use(engine)
        Thread.sleep(300)
        assertEquals(0, provider.calls.get())
    }

    @Test fun `a TV keeps them unless told not to`() {
        val engine = engine(launcherRows = null)
        assertNotSame(library, engine.screensLibrary(library))
        use(engine)
        val until = System.currentTimeMillis() + 10_000
        while (provider.calls.get() == 0 && System.currentTimeMillis() < until) Thread.sleep(20)
        assertTrue("Android TV's row is read and written as before", provider.calls.get() > 0)
    }

    private class Launcher : ContentProvider() {
        val calls = AtomicInteger()
        override fun onCreate() = true
        override fun getType(uri: Uri): String? = null
        override fun query(uri: Uri, projection: Array<out String>?, selection: String?, selectionArgs: Array<out String>?, sortOrder: String?): Cursor {
            calls.incrementAndGet()
            return MatrixCursor(projection ?: arrayOf("_id"))
        }
        override fun insert(uri: Uri, values: ContentValues?): Uri {
            calls.incrementAndGet()
            return TvContractCompat.buildWatchNextProgramUri(1)
        }
        override fun update(uri: Uri, values: ContentValues?, selection: String?, selectionArgs: Array<out String>?): Int = calls.incrementAndGet().let { 0 }
        override fun delete(uri: Uri, selection: String?, selectionArgs: Array<out String>?): Int = calls.incrementAndGet().let { 0 }
    }
}
