package media.watchmy.client.mobile.components

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import androidx.browser.customtabs.CustomTabColorSchemeParams
import androidx.browser.customtabs.CustomTabsClient
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.ui.graphics.toArgb
import androidx.core.net.toUri
import media.watchmy.client.ui.WmmColors

/**
 * Opens one of the server's own pages (its sign-in, its Account & devices)
 * in a Custom Tab, over the app, so the person stays in it: a Custom Tab is
 * the browser itself, with its passkeys and saved passwords, which a WebView
 * isn't. Without a browser that offers Custom Tabs, it opens in the browser,
 * as links always have. False when nothing on the device opens it.
 */
fun openServerPage(context: Context, url: String): Boolean {
    val uri = url.toUri()
    return try {
        val browser = CustomTabsClient.getPackageName(context, null)
        if (browser == null) {
            context.startActivity(Intent(Intent.ACTION_VIEW, uri).newTaskOutside(context))
        } else {
            val ground = CustomTabColorSchemeParams.Builder().setToolbarColor(WmmColors.Ground.toArgb()).build()
            CustomTabsIntent.Builder()
                .setColorScheme(CustomTabsIntent.COLOR_SCHEME_DARK)
                .setDefaultColorSchemeParams(ground)
                .setShowTitle(true)
                .build()
                .apply { intent.setPackage(browser).newTaskOutside(context) }
                .launchUrl(context, uri)
        }
        true
    } catch (_: ActivityNotFoundException) {
        false
    }
}

/**
 * Brings the app back in front of a Custom Tab it opened: the activity again,
 * which (single task) closes what was opened over it. Android may refuse to
 * while the app isn't in front, and then the page's own Back to the app does it.
 */
fun Activity.comeForward() {
    startActivity(Intent(this, javaClass).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP))
}

/** Outside an activity, a page opens in a task of its own. */
private fun Intent.newTaskOutside(context: Context): Intent = if (context is Activity) this else addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
