package media.watchmy.client

import android.util.Log
import androidx.activity.ComponentActivity
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.lifecycleScope
import androidx.lifecycle.repeatOnLifecycle
import androidx.window.layout.FoldingFeature
import androidx.window.layout.WindowInfoTracker
import androidx.window.layout.WindowMetricsCalculator
import kotlinx.coroutines.launch

/**
 * Spike only, not for main: logs what WindowInfoTracker tells this activity
 * about the fold (`adb logcat -s WmmSpikeFold`), and the orientation and size
 * the activity is given, so a foldable emulator shows whether the tabletop
 * player gets the posture and the hinge's place as the manifest is today.
 */
internal fun watchFold(activity: ComponentActivity) {
    fun window(why: String) {
        val bounds = WindowMetricsCalculator.getOrCreate().computeCurrentWindowMetrics(activity).bounds
        val c = activity.resources.configuration
        Log.i(
            "WmmSpikeFold",
            "$why window=$bounds sw=${c.smallestScreenWidthDp}dp ${c.screenWidthDp}x${c.screenHeightDp}dp " +
                "orientation=${c.orientation} requested=${activity.requestedOrientation} multiWindow=${activity.isInMultiWindowMode}",
        )
    }
    activity.addOnConfigurationChangedListener { window("config") }
    activity.lifecycleScope.launch {
        activity.repeatOnLifecycle(Lifecycle.State.STARTED) {
            WindowInfoTracker.getOrCreate(activity).windowLayoutInfo(activity).collect { info ->
                window("layout")
                if (info.displayFeatures.isEmpty()) Log.i("WmmSpikeFold", "layout features=none")
                info.displayFeatures.forEach { f ->
                    if (f is FoldingFeature) {
                        Log.i(
                            "WmmSpikeFold",
                            "fold state=${f.state} orientation=${f.orientation} bounds=${f.bounds} " +
                                "separating=${f.isSeparating} occlusion=${f.occlusionType}",
                        )
                    } else {
                        Log.i("WmmSpikeFold", "feature $f")
                    }
                }
            }
        }
    }
}
