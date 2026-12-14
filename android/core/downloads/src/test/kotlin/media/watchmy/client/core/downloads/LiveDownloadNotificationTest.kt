package media.watchmy.client.core.downloads

import android.app.Notification
import android.app.PendingIntent
import android.content.Intent
import androidx.core.app.NotificationCompat
import androidx.media3.common.C
import androidx.core.net.toUri
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.offline.Download
import androidx.media3.exoplayer.offline.DownloadNotificationHelper
import androidx.media3.exoplayer.offline.DownloadProgress
import androidx.media3.exoplayer.offline.DownloadRequest
import androidx.media3.exoplayer.scheduler.Requirements
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** The downloads' notification restyled from Media3's on Android 16 and later, and left as it was below. */
@androidx.annotation.OptIn(UnstableApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class LiveDownloadNotificationTest {
    private val context = RuntimeEnvironment.getApplication()
    private val helper = DownloadNotificationHelper(context, OfflineDownloads.CHANNEL)
    private val dismiss = PendingIntent.getBroadcast(context, 1, Intent("dismissed"), PendingIntent.FLAG_IMMUTABLE)

    private fun download(state: Int, percent: Float, bytes: Long): Download {
        val progress = DownloadProgress().apply {
            bytesDownloaded = bytes
            percentDownloaded = percent
        }
        val request = DownloadRequest.Builder("d1", "https://server.test/offline/d1".toUri()).build()
        return Download(request, state, 0, 0, 0, Download.STOP_REASON_NONE, Download.FAILURE_REASON_NONE, progress)
    }

    /** The progress style as the system reads it back from the posted notification. */
    private fun style(n: Notification) = Notification.Builder.recoverBuilder(context, n).style as Notification.ProgressStyle

    private fun base(vararg downloads: Download, notMet: Int = 0): Notification =
        helper.buildProgressNotification(context, R.drawable.ic_stat_download, null, "Dead Reckoning Bay", downloads.toList(), notMet)

    @Test
    fun `a running download is drawn in the progress style, with Media3's words`() {
        val n = liveDownloadNotification(context, base(download(Download.STATE_DOWNLOADING, 42.4f, 1_000)), "Dead Reckoning Bay", promote = false, dismiss)
        assertEquals(Notification.ProgressStyle::class.java.name, n.extras.getString(Notification.EXTRA_TEMPLATE))
        assertEquals("Downloading", n.extras.getCharSequence(Notification.EXTRA_TITLE).toString())
        assertEquals("Dead Reckoning Bay", n.extras.getCharSequence(Notification.EXTRA_TEXT).toString())
        assertEquals(42, style(n).progress)
        assertFalse(style(n).isProgressIndeterminate)
        assertEquals(OfflineDownloads.CHANNEL, n.channelId)
        assertTrue("Ongoing, as the service's notification is", n.flags and Notification.FLAG_ONGOING_EVENT != 0)
        assertFalse(NotificationCompat.isRequestPromotedOngoing(n))
        assertNull(n.shortCriticalText)
        assertNull("Only a Live Update hears its dismissal", n.deleteIntent)
    }

    @Test
    fun `a promoted one asks to be a Live Update, with its percentage for the chip`() {
        val n = liveDownloadNotification(context, base(download(Download.STATE_DOWNLOADING, 42.4f, 1_000)), "Dead Reckoning Bay", promote = true, dismiss)
        assertTrue(NotificationCompat.isRequestPromotedOngoing(n))
        assertTrue("Meets the system's rules for promotion", n.hasPromotableCharacteristics())
        assertEquals("42%", n.shortCriticalText)
        assertSame(dismiss, n.deleteIntent)
    }

    @Test
    fun `a download of no known length shows an indeterminate bar and no percentage`() {
        // Bytes have come, but not how many there will be: Media3 calls that indeterminate.
        val n = liveDownloadNotification(context, base(download(Download.STATE_DOWNLOADING, C.PERCENTAGE_UNSET.toFloat(), 1_000)), "Dead Reckoning Bay", promote = true, dismiss)
        assertTrue(style(n).isProgressIndeterminate)
        assertNull("The chip shows the icon alone", n.shortCriticalText)
    }

    @Test
    fun `waiting for Wi-Fi has no progress to show and stays as Media3 made it`() {
        val waiting = base(download(Download.STATE_QUEUED, 0f, 0), notMet = Requirements.NETWORK_UNMETERED)
        assertSame(waiting, liveDownloadNotification(context, waiting, "Dead Reckoning Bay", promote = true, dismiss))
    }

    @Test
    @Config(sdk = [35])
    fun `below Android 16 the notification is Media3's, unchanged`() {
        val n = base(download(Download.STATE_DOWNLOADING, 42.4f, 1_000))
        assertSame(n, liveDownloadNotification(context, n, "Dead Reckoning Bay", promote = true, dismiss))
    }
}
