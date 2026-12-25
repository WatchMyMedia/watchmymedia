package media.watchmy.client

import android.content.pm.PackageManager

/** The system feature every Fire TV has, which Amazon's documentation says to tell one by. */
internal const val FIRE_TV_FEATURE = "amazon.hardware.fire_tv"

/**
 * True on an Amazon Fire TV that runs Fire OS: Android with no Google Play
 * services, a home screen of Amazon's own and a Menu key on the remote.
 * [forced] is a debug build's stand-in for one, since there is no emulator of
 * Fire OS (-PforceFireTv=true in build.gradle.kts); release builds can't be
 * told to.
 */
internal fun isFireTv(packages: PackageManager, forced: Boolean = BuildConfig.FORCE_FIRE_TV): Boolean =
    forced || packages.hasSystemFeature(FIRE_TV_FEATURE)
