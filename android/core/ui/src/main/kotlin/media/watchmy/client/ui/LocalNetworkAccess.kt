package media.watchmy.client.ui

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.SystemClock
import android.provider.Settings
import android.util.Log
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.platform.LocalContext
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LifecycleResumeEffect

/**
 * Android 17's local network access, for the screens that need it. Without
 * it the app can't find servers on this network or reach them at their
 * local address. It is asked only where it is needed and with a line on
 * why, never as the app opens: a server elsewhere is reached without it.
 * Fire OS 16 asks for less, and only to find servers ([blocksAddresses]).
 */
@Stable
class LocalNetworkAccess internal constructor(
    needed: Boolean,
    stopped: Boolean,
    refusals: Int,
    /** Without it a server's local address can't be reached either; false where only finding servers is known to need it. */
    val blocksAddresses: Boolean,
    private val onAsk: () -> Unit,
) {
    /** The permission is missing on a system that asks for it. */
    var needed by mutableStateOf(needed)
        internal set

    /** The system has stopped asking: only its settings can allow it now. */
    var stopped by mutableStateOf(stopped)
        internal set

    /**
     * How many times the system's question was answered no while this screen
     * has been up. Without a word about it, a refusal comes back to the page
     * that asked as if nothing had happened.
     */
    var refusals by mutableIntStateOf(refusals)
        internal set

    /** Asks (the system's question), or opens the app's settings once it has stopped asking. */
    fun ask() = onAsk()
}

/** What asking for local network access came back as. */
enum class LocalNetworkAnswer { Granted, NotNow, Dismissed, Blocked }

/**
 * Reads the system question's result. Android's rationale flag
 * ([rationaleBefore] the request, [rationaleAfter] it) turns true at the
 * first "Don't allow" and false again at the second, after which the system
 * stops asking. Dismissing the question (Back, a tap outside) changes
 * neither, so a refusal with the flag false both times was a dismissal, not
 * an answer.
 */
fun localNetworkAnswer(granted: Boolean, rationaleBefore: Boolean, rationaleAfter: Boolean): LocalNetworkAnswer = when {
    granted -> LocalNetworkAnswer.Granted
    rationaleAfter -> LocalNetworkAnswer.NotNow
    rationaleBefore -> LocalNetworkAnswer.Blocked
    else -> LocalNetworkAnswer.Dismissed
}

/**
 * Whether the system has stopped asking, from an [answer] that came back
 * [afterMs] after asking. Asked by an app it stopped for in an earlier run,
 * it shows nothing and comes back at once, which reads as a dismissal; so
 * does a second ask in a row that goes unanswered.
 */
internal fun stoppedAsking(answer: LocalNetworkAnswer, afterMs: Long, unansweredBefore: Boolean): Boolean =
    answer == LocalNetworkAnswer.Blocked || answer == LocalNetworkAnswer.Dismissed && (afterMs < NO_QUESTION_MS || unansweredBefore)

/** Sooner than anyone can dismiss a question that has to come up first. */
private const val NO_QUESTION_MS = 400L

/** The permission as the system holds it, behind an interface so tests can refuse and allow it. */
interface LanPermission {
    /** The system asks for it, and it isn't granted. */
    val missing: Boolean

    /** The system's word that the person has refused once, so a reason is due. */
    val rationaleDue: Boolean

    /** Whether, while it is [missing], the system also keeps the app from addresses on this network. */
    val blocksAddresses: Boolean get() = true

    /** Asks the system's question; its answer is read when the screen resumes. False when there is no activity to ask from. */
    fun request(): Boolean

    /** Opens the app's page in the system's settings, where the system has one. */
    fun openSettings()
}

/** The permission [rememberLocalNetworkAccess] reads; null for the system's. */
val LocalLanPermission = staticCompositionLocalOf<LanPermission?> { null }

/**
 * A screen's view of local network access. [onAnswer] hears what the
 * system's question came back as, and [onGranted] runs when it is allowed,
 * here or in the settings. The question is asked with the platform's own
 * requestPermissions, and its answer read when the screen resumes after it,
 * so core:ui needs no activity library for it.
 */
@Composable
fun rememberLocalNetworkAccess(onAnswer: (LocalNetworkAnswer) -> Unit = {}, onGranted: () -> Unit = {}): LocalNetworkAccess {
    val context = LocalContext.current
    val given = LocalLanPermission.current
    val fireTv = LocalFireTv.current
    val permission = remember(context, given, fireTv) { given ?: SystemLanPermission(context, fireTv) }
    val answered by rememberUpdatedState(onAnswer)
    val granted by rememberUpdatedState(onGranted)
    var stopped by rememberSaveable { mutableStateOf(false) }
    var refusals by rememberSaveable { mutableIntStateOf(0) }
    var unanswered by rememberSaveable { mutableStateOf(false) }
    // The question that is up: when it was asked, and the rationale flag before it. The next resume reads its answer.
    var askedAt by remember { mutableStateOf<Long?>(null) }
    var rationaleBefore by remember { mutableStateOf(false) }
    lateinit var access: LocalNetworkAccess
    access = remember(permission) {
        LocalNetworkAccess(permission.missing, stopped, refusals, permission.blocksAddresses) {
            rationaleBefore = permission.rationaleDue
            if (access.stopped || !permission.request()) permission.openSettings() else askedAt = SystemClock.elapsedRealtime()
        }
    }
    LifecycleResumeEffect(permission) {
        val missing = permission.missing
        val was = access.needed
        access.needed = missing
        askedAt?.let { at ->
            askedAt = null
            val answer = localNetworkAnswer(!missing, rationaleBefore, permission.rationaleDue)
            stopped = missing && stoppedAsking(answer, SystemClock.elapsedRealtime() - at, unanswered)
            access.stopped = stopped
            if (answer == LocalNetworkAnswer.NotNow || answer == LocalNetworkAnswer.Blocked) refusals++
            access.refusals = refusals
            unanswered = answer == LocalNetworkAnswer.Dismissed
            answered(if (stopped) LocalNetworkAnswer.Blocked else answer)
        }
        if (was && !missing) granted()
        onPauseOrDispose { }
    }
    return access
}

/** The permission Android 17 asks local network access with. */
private const val ACCESS_LOCAL_NETWORK = "android.permission.ACCESS_LOCAL_NETWORK"

/** The permission Amazon asks for on Fire OS 16 before an app may look for devices on the network. */
private const val NEARBY_WIFI_DEVICES = "android.permission.NEARBY_WIFI_DEVICES"

/** Android 17, the first to keep an app from the local network until it is allowed there. */
private const val ANDROID_17 = 37

/** Android 16, which Fire OS 16 is. */
private const val ANDROID_16 = 36

/** The request's code; the answer is read on resume, not from it. */
private const val REQUEST_CODE = 0x4C4E

/**
 * What an app must have been allowed on Android [sdk] before it may look
 * for servers on this network; null where it may just look. Android 17 asks
 * everywhere. Before that only a [fireTv] does, on Fire OS 16: Amazon says
 * NsdManager finds nothing there without it, which Android 16 itself doesn't
 * ask of an app. Fire OS 14 and older ask nothing.
 */
internal fun lanPermissionName(sdk: Int, fireTv: Boolean): String? = when {
    sdk >= ANDROID_17 -> ACCESS_LOCAL_NETWORK
    sdk == ANDROID_16 && fireTv -> NEARBY_WIFI_DEVICES
    else -> null
}

/** Whether this device and app still need local network access allowed: Android 17 and later, until it is. */
fun needsLocalNetworkAccess(context: Context): Boolean =
    Build.VERSION.SDK_INT >= ANDROID_17 && ContextCompat.checkSelfPermission(context, ACCESS_LOCAL_NETWORK) != PackageManager.PERMISSION_GRANTED

/** The system's own, by [lanPermissionName]. */
internal class SystemLanPermission(private val context: Context, fireTv: Boolean) : LanPermission {
    private val name: String? = lanPermissionName(Build.VERSION.SDK_INT, fireTv)?.takeIf { it != NEARBY_WIFI_DEVICES || canBeAsked(it) }

    /** Android 17 keeps the app from the network altogether. Of Fire OS 16 Amazon says only that finding devices stops. */
    override val blocksAddresses: Boolean get() = name != NEARBY_WIFI_DEVICES

    override val missing: Boolean get() = name != null && ContextCompat.checkSelfPermission(context, name) != PackageManager.PERMISSION_GRANTED

    override val rationaleDue: Boolean get() = name != null && context.findActivity()?.shouldShowRequestPermissionRationale(name) == true

    override fun request(): Boolean {
        val activity = context.findActivity()
        if (activity == null || name == null) return false
        activity.requestPermissions(arrayOf(name), REQUEST_CODE)
        return true
    }

    /** Nothing opens where the system has no such page, which nobody has checked on a Fire TV; what the screen says of the settings still stands. */
    override fun openSettings() {
        try {
            context.startActivity(
                Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            )
        } catch (e: ActivityNotFoundException) {
            Log.w(TAG, "No settings page for the app", e)
        } catch (e: SecurityException) {
            Log.w(TAG, "The app's settings page can't be opened", e)
        }
    }

    /**
     * Whether the system knows [permission] and the installed app declares
     * it. Asked for one that isn't there, the system says no without a
     * question, and looking would stop behind an answer nobody could change:
     * without it the app looks as it does on any other TV.
     */
    private fun canBeAsked(permission: String): Boolean = try {
        val packages = context.packageManager
        packages.getPermissionInfo(permission, 0)
        packages.getPackageInfo(context.packageName, PackageManager.GET_PERMISSIONS).requestedPermissions.orEmpty().contains(permission)
    } catch (_: PackageManager.NameNotFoundException) {
        false
    }

    private companion object {
        const val TAG = "WatchMyMedia"
    }
}

private tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}
