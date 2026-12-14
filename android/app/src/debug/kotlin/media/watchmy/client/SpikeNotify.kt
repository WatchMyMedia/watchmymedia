package media.watchmy.client

import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build
import android.util.Log
import androidx.core.app.NotificationCompat

/**
 * Spike only, debug builds: posts a download-like Live Update (progress style,
 * promotion asked for) on a test channel of the importance asked for, so the
 * lock screen can be compared without touching the real downloads channel.
 *
 *   adb shell am broadcast -n <pkg>/media.watchmy.client.SpikeNotify \
 *     --es channel low|default_quiet|default|high_quiet --ei progress 40 [--ez cancel true]
 */
class SpikeNotify : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val nm = context.getSystemService(NotificationManager::class.java)
        val which = intent.getStringExtra("channel") ?: "low"
        val id = "spike_$which"
        if (intent.getBooleanExtra("cancel", false)) {
            nm.cancel(id.hashCode())
            return
        }
        val importance = when (which) {
            "low" -> NotificationManager.IMPORTANCE_LOW
            "high_quiet" -> NotificationManager.IMPORTANCE_HIGH
            else -> NotificationManager.IMPORTANCE_DEFAULT
        }
        nm.createNotificationChannel(
            NotificationChannel(id, "Spike $which", importance).apply {
                if (which.endsWith("quiet")) {
                    setSound(null, null)
                    enableVibration(false)
                }
            },
        )
        val progress = intent.getIntExtra("progress", 40)
        val n = NotificationCompat.Builder(context, id)
            .setSmallIcon(android.R.drawable.stat_sys_download)
            .setContentTitle("Downloading")
            .setContentText("Lantern Row · S01 E02")
            .setOngoing(true)
            .setShowWhen(false)
            .setOnlyAlertOnce(true)
            .setStyle(NotificationCompat.ProgressStyle().setProgress(progress))
            .setRequestPromotedOngoing(true)
            .setShortCriticalText("$progress%")
            .build()
        val promotable = if (Build.VERSION.SDK_INT >= 36) n.hasPromotableCharacteristics() else false
        val allowed = if (Build.VERSION.SDK_INT >= 36) nm.canPostPromotedNotifications() else false
        val channel = nm.getNotificationChannel(id)
        Log.i(
            "WmmSpikeNotify",
            "post $id importance=${channel.importance} sound=${channel.sound} vibrate=${channel.shouldVibrate()} " +
                "lockscreen=${channel.lockscreenVisibility} promotable=$promotable canPostPromoted=$allowed",
        )
        nm.notify(id.hashCode(), n)
    }
}
