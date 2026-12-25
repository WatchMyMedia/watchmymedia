package media.watchmy.client.tv.detail

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.net.toUri

/**
 * The YouTube apps a TV may have, the TV's own first. Each is in the app
 * manifest's `<queries>`, without which Android 11 and later say it isn't
 * there.
 *
 * YouTube has to be named, since asking which app takes a watch link isn't
 * enough: a browser takes it, and so may a music app, and a TV with no
 * YouTube then offers a list of them to open it with.
 */
internal val YOUTUBE_APPS = listOf(
    /** On Google TV and Android TV, where it comes with the TV. */
    "com.google.android.youtube.tv",
    /**
     * On a Fire TV, from Amazon's Appstore. No page of Amazon's or
     * YouTube's gives its name; it is the one Home Assistant's Android TV
     * integration knows a Fire TV's YouTube by
     * (https://github.com/JeffLIrion/python-androidtv/blob/master/androidtv/constants.py).
     */
    "com.amazon.firetv.youtube",
    /** The phone's, which some Android TV boxes have in its place. */
    "com.google.android.youtube",
)

/**
 * Where the TV can't show YouTube's player in a WebView
 * ([TrailerWebViews]), it hands YouTube trailers to the YouTube app: an
 * `ACTION_VIEW` of the watch link, which the YouTube app takes, as Jellyfin's
 * Android TV app does. The trailer screen's Open in YouTube uses it too.
 * Naming the [app] opens it at once, with no list to choose from.
 */
private fun watchIntent(url: String, app: String) = Intent(Intent.ACTION_VIEW, url.toUri()).setPackage(app)

/** The YouTube app here that opens [url], or null. */
private fun Context.youTubeAppFor(url: String): String? = YOUTUBE_APPS.firstOrNull { app ->
    val intent = watchIntent(url, app)
    val found = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
        packageManager.resolveActivity(intent, PackageManager.ResolveInfoFlags.of(PackageManager.MATCH_DEFAULT_ONLY.toLong()))
    } else {
        @Suppress("DEPRECATION")
        packageManager.resolveActivity(intent, PackageManager.MATCH_DEFAULT_ONLY)
    }
    found != null
}

/**
 * Whether a YouTube app here opens a watch link; without one (and
 * without a usable WebView) the Trailer button is hidden for YouTube
 * trailers, and the trailer screen has no Open in YouTube.
 */
internal fun Context.canOpenYouTube(): Boolean = youTubeAppFor("https://www.youtube.com/watch?v=WhWc3b3KhnY") != null

/**
 * Opens [url] in the YouTube app; false when there is none, or it could not
 * open it after all. The extras ask the YouTube app to play it full screen
 * and to come back here when it ends, instead of playing another video and
 * leaving people four Backs from the movie page. They are the retired
 * YouTube Android Player API's and undocumented, but both worked on a Google
 * TV Streamer (2026-11-18): YouTube opened its StandalonePlayerActivity and
 * returned to the app by itself at the end. Nobody has tried them on a Fire
 * TV's YouTube; an app that doesn't know them ignores them.
 */
internal fun Context.openYouTube(url: String): Boolean {
    val app = youTubeAppFor(url) ?: return false
    return try {
        startActivity(
            watchIntent(url, app)
                .putExtra(EXTRA_FORCE_FULLSCREEN, true)
                .putExtra(EXTRA_FINISH_ON_ENDED, true),
        )
        true
    } catch (_: ActivityNotFoundException) {
        false
    } catch (_: SecurityException) {
        false
    }
}

/** The YouTube app's extra for playing a watch link full screen (see [openYouTube]). */
internal const val EXTRA_FORCE_FULLSCREEN = "force_fullscreen"

/** The YouTube app's extra for coming back when the video ends (see [openYouTube]). */
internal const val EXTRA_FINISH_ON_ENDED = "finish_on_ended"
