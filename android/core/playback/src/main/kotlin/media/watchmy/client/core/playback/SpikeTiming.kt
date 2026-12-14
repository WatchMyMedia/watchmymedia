package media.watchmy.client.core.playback

import android.os.SystemClock
import android.util.Log

/**
 * Spike only, not for main: marks on the way from "next episode" to its first
 * frame, read from logcat (`adb logcat -s WmmSpike`) to measure the cold start.
 */
internal object SpikeTiming {
    private var startedAt = 0L

    fun start(what: String) {
        startedAt = SystemClock.elapsedRealtime()
        Log.i("WmmSpike", "start $what at=$startedAt")
    }

    fun mark(what: String) {
        val now = SystemClock.elapsedRealtime()
        Log.i("WmmSpike", "mark $what +${if (startedAt == 0L) -1 else now - startedAt} at=$now")
    }
}
