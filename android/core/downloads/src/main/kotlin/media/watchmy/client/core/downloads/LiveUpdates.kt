package media.watchmy.client.core.downloads

import android.app.Notification
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build
import androidx.core.app.NotificationChannelCompat
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat

/**
 * Which download's notification asks to be a Live Update, shown in the
 * status bar's chip and on the lock screen as it goes (Android 16 and
 * later). Google keeps Live Updates for something a person started and is
 * following as it happens, so only a download the person set going
 * themselves (made it, resumed it or tried it again) less than [FRESH_MS]
 * before it began to run asks, and only for that run. One that waited its
 * turn behind another, one the app resumed on its own after a restart or
 * once Wi-Fi was back, and one whose Live Update the person swiped away
 * show their progress in the shade as any other notification does.
 *
 * Called on the main thread, as the download service builds its
 * notification.
 */
internal class LiveUpdates(private val now: () -> Long = System::currentTimeMillis) {
    /** The download whose run asked to be a Live Update, while it is the one running. */
    private var run: String? = null
    private val dismissed = HashSet<String>()

    /**
     * Whether the notification for [running] (the download running, null for
     * none) asks to be a Live Update. [startedAtMs] is when the person last set
     * it going; [allowed] is whether Android lets the app post Live Updates.
     */
    fun promote(running: String?, startedAtMs: Long?, allowed: Boolean): Boolean {
        // A run that stopped (paused, waiting for Wi-Fi, done) ends its Live Update; the next run has to be fresh.
        if (running != run) run = null
        if (running == null || !allowed || running in dismissed) return false
        if (run == running) return true
        val age = startedAtMs?.let { now() - it } ?: return false
        if (age !in 0..FRESH_MS) return false
        run = running
        return true
    }

    /** The person swiped [id]'s Live Update away: it is never asked for again for that download. */
    fun dismissed(id: String) {
        dismissed += id
        if (run == id) run = null
    }

    companion object {
        /** How recently the person must have set a download going for its run to be a Live Update. */
        const val FRESH_MS = 60_000L
    }
}

/**
 * Media3's progress notification ([base]) in Android 16's progress style,
 * with the same words: its title ("Downloading"), the download's [title]
 * under it and its progress on the style's bar. With [promote] it asks to
 * be a Live Update, with the percentage in the status bar's chip, and
 * [onDismiss] says when the person swipes it away. Below Android 16, and
 * while there is no progress to show (waiting for Wi-Fi, removing), it is
 * [base] as Media3 made it.
 *
 * A Live Update goes on [RUNNING_CHANNEL], whose default importance puts it
 * on the lock screen in full: the downloads channel is of low importance,
 * and Android shows a low channel's notifications there as an icon at most.
 * Everything else stays on the downloads channel. On a lock screen that
 * hides what notifications say, the [publicVersion] shows instead: Media3's
 * "Downloading" and how far it is, without the title.
 */
internal fun liveDownloadNotification(context: Context, base: Notification, title: String?, promote: Boolean, onDismiss: PendingIntent?): Notification {
    if (Build.VERSION.SDK_INT < 36) return base
    val extras = base.extras
    val max = extras.getInt(Notification.EXTRA_PROGRESS_MAX)
    if (max <= 0) return base
    val indeterminate = extras.getBoolean(Notification.EXTRA_PROGRESS_INDETERMINATE)
    val percent = (extras.getInt(Notification.EXTRA_PROGRESS) * 100 / max).coerceIn(0, 100)
    val channel = if (promote) RUNNING_CHANNEL.also { runningChannel(context) } else base.channelId
    fun progress(text: String?) = NotificationCompat.Builder(context, channel)
        .setSmallIcon(R.drawable.ic_stat_download)
        .setContentTitle(extras.getCharSequence(Notification.EXTRA_TITLE))
        .setContentText(text)
        .setContentIntent(base.contentIntent)
        .setOngoing(true)
        .setShowWhen(false)
        .setOnlyAlertOnce(true)
        .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
        .setStyle(NotificationCompat.ProgressStyle().setProgress(percent).setProgressIndeterminate(indeterminate))
        .setRequestPromotedOngoing(promote)
        // At most seven characters show in the chip; without a percentage it shows the icon alone.
        .setShortCriticalText(if (promote && !indeterminate) "$percent%" else null)
    return progress(title)
        .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
        .setPublicVersion(progress(if (indeterminate) null else "$percent%").build())
        .apply { if (promote) setDeleteIntent(onDismiss) }
        .build()
}

/**
 * The channel of the download running as a Live Update, and of nothing
 * else: of default importance, so the lock screen shows it in full, and
 * made with no sound and no vibration. It is a channel of its own because
 * an app can't raise the importance of a channel it has made, and because
 * a default channel shows all it carries on the lock screen, where waiting
 * for Wi-Fi, done and failed don't belong. Settings someone gave the
 * downloads channel don't carry over to it.
 */
internal const val RUNNING_CHANNEL = "download-running"

/** Makes [RUNNING_CHANNEL] if it isn't there yet; one made already keeps what the person set. */
private fun runningChannel(context: Context) {
    val manager = NotificationManagerCompat.from(context)
    if (manager.getNotificationChannelCompat(RUNNING_CHANNEL) != null) return
    manager.createNotificationChannel(
        NotificationChannelCompat.Builder(RUNNING_CHANNEL, NotificationManagerCompat.IMPORTANCE_DEFAULT)
            .setName(context.getString(R.string.download_running_channel))
            .setDescription(context.getString(R.string.download_running_channel_description))
            .setSound(null, null)
            .setVibrationEnabled(false)
            .setShowBadge(false)
            .build(),
    )
}

/** Hears that the person swiped a download's Live Update away ([LiveUpdates.dismissed]); not exported. */
class LiveUpdateDismissed : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val id = intent.getStringExtra(EXTRA_ID) ?: return
        (context.applicationContext as? OfflineDownloads.Host)?.offlineDownloads?.liveUpdateDismissed(id)
    }

    internal companion object {
        const val EXTRA_ID = "media.watchmy.client.core.downloads.DOWNLOAD_ID"

        fun intent(context: Context, id: String): PendingIntent = PendingIntent.getBroadcast(
            context,
            id.hashCode(),
            Intent(context, LiveUpdateDismissed::class.java).putExtra(EXTRA_ID, id),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
    }
}
