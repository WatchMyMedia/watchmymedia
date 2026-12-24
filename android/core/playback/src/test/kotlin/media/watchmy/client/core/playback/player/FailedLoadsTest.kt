package media.watchmy.client.core.playback.player

import android.net.Uri
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSpec
import androidx.media3.datasource.HttpDataSource
import androidx.media3.exoplayer.source.LoadEventInfo
import androidx.media3.exoplayer.source.MediaLoadData
import java.io.IOException
import java.net.SocketTimeoutException
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** What is made of the loads ExoPlayer tells of, in orders a real one gives only now and then (ExoMediaPlayerLoadTest has real ones). */
@OptIn(UnstableApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class FailedLoadsTest {
    /** Each error told anew, and each got past, in order. */
    private val told = mutableListOf<String>()
    private val loads = FailedLoads(object : LoadLog {
        private val open = mutableSetOf<String>()

        override fun loadFailed(fault: PlayerFault): Boolean = open.add(fault.code).also { if (it) told += "failed" }

        override fun gotPast(code: String) {
            if (open.remove(code)) told += "past"
        }
    })

    private val segment = MediaLoadData(C.DATA_TYPE_MEDIA)
    private val playlist = MediaLoadData(C.DATA_TYPE_MANIFEST)

    private fun load(id: Long = LoadEventInfo.getNewId(), bytes: Long = 0): LoadEventInfo {
        val uri = Uri.parse("http://192.0.2.10:27587/api/files/1/stream")
        return LoadEventInfo(id, DataSpec(uri), uri, emptyMap(), 0, 0, bytes)
    }

    private fun fail(info: LoadEventInfo, load: MediaLoadData = segment, error: IOException = IOException(SocketTimeoutException())) = loads.failed(error, info, load)

    @Test
    fun `a load tried again is one error, got past once one of its kind comes`() {
        val info = load()
        repeat(3) { fail(info) }
        loads.came(load(), playlist)
        assertEquals(listOf("failed"), told)
        loads.came(info, segment)
        loads.came(load(), segment)
        assertEquals(listOf("failed", "past"), told)
    }

    @Test
    fun `a load that fails again further on is another error`() {
        val id = LoadEventInfo.getNewId()
        fail(load(id, bytes = 4_000))
        fail(load(id, bytes = 4_000))
        assertEquals(listOf("failed"), told)
        fail(load(id, bytes = 9_000))
        assertEquals(listOf("failed", "past", "failed"), told)
    }

    @Test
    fun `what the stream before still says of its loads isn't of this one`() {
        val old = load()
        val older = load()
        fail(old)
        loads.newStream()
        loads.came(load(), segment)
        assertEquals("Coming gets past nothing of the one before", listOf("failed"), told)
        told.clear()
        fail(older, error = HttpDataSource.InvalidResponseCodeException(503, null, null, emptyMap(), old.dataSpec, ByteArray(0)))
        assertEquals(emptyList<String>(), told)
        fail(load(), playlist, HttpDataSource.InvalidResponseCodeException(503, null, null, emptyMap(), old.dataSpec, ByteArray(0)))
        loads.came(older, playlist)
        assertEquals(listOf("failed"), told)
    }
}
