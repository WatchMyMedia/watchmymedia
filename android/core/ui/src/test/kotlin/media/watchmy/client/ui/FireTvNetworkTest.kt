package media.watchmy.client.ui

import android.app.Application
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.pm.PermissionInfo
import android.os.Build
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.util.ReflectionHelpers

/**
 * What a screen that looks for servers has to ask first, on an Amazon Fire
 * TV and on every other TV of the same Android. There is no Fire OS to run
 * this on, so the system here is Android 15 made to say it is Android 16.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class FireTvNetworkTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val sdk = Build.VERSION.SDK_INT
    private val packages get() = shadowOf(compose.activity.packageManager)
    private lateinit var access: LocalNetworkAccess

    @After fun restoreSdk() = android(sdk)

    private fun android(sdk: Int) = ReflectionHelpers.setStaticField(Build.VERSION::class.java, "SDK_INT", sdk)

    /** The system knows [NEARBY], and the installed app declares it: the app's manifest asks for it on a Fire TV only. */
    private fun declared() {
        packages.addPermissionInfo(PermissionInfo().apply { name = NEARBY })
        packages.getInternalMutablePackageInfo(compose.activity.packageName).requestedPermissions = arrayOf(NEARBY)
    }

    private fun screen(fireTv: Boolean) {
        compose.setContent { CompositionLocalProvider(LocalFireTv provides fireTv) { access = rememberLocalNetworkAccess() } }
        compose.waitForIdle()
    }

    private fun asked(): List<String>? = shadowOf(compose.activity).lastRequestedPermission?.requestedPermissions?.toList()

    @Test fun `a Fire TV on Fire OS 16 asks to find nearby devices, and only for that`() {
        android(36)
        declared()
        screen(fireTv = true)
        assertTrue(access.needed)
        assertFalse("an address on the network is tried without it", access.blocksAddresses)
        assertNull("nothing is asked until someone looks", asked())
        compose.runOnUiThread { access.ask() }
        assertEquals(listOf(NEARBY), asked())
    }

    @Test fun `allowed, it asks nothing more`() {
        android(36)
        declared()
        shadowOf(compose.activity.application as Application).grantPermissions(NEARBY)
        screen(fireTv = true)
        assertFalse(access.needed)
    }

    @Test fun `any other TV on Android 16, and a Fire TV on older Fire OS, just look`() {
        declared()
        android(36)
        assertFalse(SystemLanPermission(compose.activity, fireTv = false).missing)
        for (older in listOf(28, 30, 34)) {
            android(older)
            assertFalse("API $older", SystemLanPermission(compose.activity, fireTv = true).missing)
        }
    }

    @Test fun `a Fire TV that doesn't know the permission, or an app without it, just looks`() {
        android(36)
        packages.getInternalMutablePackageInfo(compose.activity.packageName).requestedPermissions = arrayOf(NEARBY)
        assertFalse("unknown to the system", SystemLanPermission(compose.activity, fireTv = true).missing)
        packages.addPermissionInfo(PermissionInfo().apply { name = NEARBY })
        assertTrue(SystemLanPermission(compose.activity, fireTv = true).missing)
        packages.getInternalMutablePackageInfo(compose.activity.packageName).requestedPermissions = null
        assertFalse("not declared by the app", SystemLanPermission(compose.activity, fireTv = true).missing)
    }

    @Test fun `opening the settings where there is no page for the app does nothing`() {
        val noSettings = object : android.content.ContextWrapper(compose.activity) {
            var opened: Intent? = null
            override fun startActivity(intent: Intent) {
                opened = intent
                throw ActivityNotFoundException()
            }
        }
        SystemLanPermission(noSettings, fireTv = true).openSettings()
        assertEquals(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, noSettings.opened?.action)
    }

    private companion object {
        const val NEARBY = "android.permission.NEARBY_WIFI_DEVICES"
    }
}
