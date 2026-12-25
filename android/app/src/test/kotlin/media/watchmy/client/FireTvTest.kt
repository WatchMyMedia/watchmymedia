package media.watchmy.client

import android.app.Application
import android.content.Context
import android.content.ContextWrapper
import android.content.pm.PackageManager
import android.content.res.XmlResourceParser
import android.os.Build
import android.provider.Settings
import media.watchmy.client.model.CastReceiver
import media.watchmy.client.model.CastService
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.ConscryptMode
import org.robolectric.util.ReflectionHelpers

/**
 * The app as it starts on an Amazon Fire TV: which is a TV with the feature
 * Amazon gives it, and no Google Play services. There is no Fire OS to run
 * this on, so the system here is Android's with that feature set.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], application = Application::class)
@ConscryptMode(ConscryptMode.Mode.OFF)
class FireTvTest {
    private val context: Application = RuntimeEnvironment.getApplication()
    private val packages = shadowOf(context.packageManager)
    private val model: String? = Build.MODEL

    @After fun restoreModel() = modelIs(model)

    private fun modelIs(model: String?) = ReflectionHelpers.setStaticField(Build::class.java, "MODEL", model)

    /** This app, started on the device [context] now is. */
    private fun started(): WatchMyMediaApp = WatchMyMediaApp().also { app ->
        ReflectionHelpers.callInstanceMethod<Any>(app, "attachBaseContext", ReflectionHelpers.ClassParameter.from(Context::class.java, object : ContextWrapper(context) {
            override fun getApplicationContext(): Context = app
        }))
        app.onCreate()
    }

    @Test fun `a Fire TV is known by Amazon's feature, whatever else it says it is`() {
        assertFalse(isFireTv(context.packageManager, forced = false))
        packages.setSystemFeature(PackageManager.FEATURE_LEANBACK, true)
        assertFalse("Google TV", isFireTv(context.packageManager, forced = false))
        packages.setSystemFeature("amazon.hardware.fire_tv", true)
        assertTrue(isFireTv(context.packageManager, forced = false))
    }

    @Test fun `on a Fire TV the app starts as a TV, with its own name, no casting and nothing for Android TV's launcher`() {
        packages.setSystemFeature("amazon.hardware.fire_tv", true)
        modelIs("AFTKRT")
        Settings.Global.putString(context.contentResolver, Settings.Global.DEVICE_NAME, null)
        val app = started()
        assertTrue(app.isFireTv)
        assertTrue("the feature alone makes it a TV", app.isTv)
        val client = app.services.client
        assertEquals("Fire TV", client.name)
        assertEquals("Fire TV", client.model)
        assertEquals("androidtv", client.platform)
        assertSame(CastService.None, app.services.cast)
        assertSame(CastReceiver.None, app.services.castReceiver)
        assertNull(app.castConnect)
        assertFalse("Home isn't copied to Watch Next", copiesHome(app))
    }

    @Test fun `on Google TV the app starts as it always did`() {
        packages.setSystemFeature(PackageManager.FEATURE_LEANBACK, true)
        modelIs("Streamer")
        Settings.Global.putString(context.contentResolver, Settings.Global.DEVICE_NAME, null)
        val app = started()
        assertFalse(app.isFireTv)
        assertTrue(app.isTv)
        assertEquals("Streamer", app.services.client.model)
        assertTrue("Home keeps Watch Next", copiesHome(app))
    }

    /** Whether the screens read the library through the one that keeps Watch Next (core:playback's WatchNextLibrary). */
    private fun copiesHome(app: WatchMyMediaApp) = app.services.library.javaClass.simpleName == "WatchNextLibrary"

    /**
     * requiredFeature is what keeps the permission off phones, tablets and
     * other TVs: without the feature, Android takes the app as not asking for it.
     */
    @Test fun `only a Fire TV is asked for nearby devices, never for a location, and only until Android 17's own permission`() {
        // 0x10000 is neverForLocation.
        assertEquals(
            listOf(listOf(FIRE_TV_FEATURE, "36", "0x10000")),
            asked("android.permission.NEARBY_WIFI_DEVICES", "requiredFeature", "maxSdkVersion", "usesPermissionFlags"),
        )
    }

    /**
     * Amazon asks Fire OS apps not to use the microphone permission.
     * requiredNotFeature: with the feature, Android takes the app as not
     * asking for it, and every other TV keeps Search's microphone key.
     */
    @Test fun `a Fire TV isn't asked for the microphone, and every other device still can be`() {
        assertEquals(
            listOf(listOf(FIRE_TV_FEATURE, null)),
            asked("android.permission.RECORD_AUDIO", "requiredNotFeature", "requiredFeature"),
        )
    }

    /** Each time the app's manifest, with its modules' merged in, asks for [permission]: the values of [attributes]. */
    private fun asked(permission: String, vararg attributes: String): List<List<String?>> {
        val parser = context.assets.openXmlResourceParser("AndroidManifest.xml")
        val found = mutableListOf<List<String?>>()
        while (parser.next() != XmlResourceParser.END_DOCUMENT) {
            if (parser.eventType != XmlResourceParser.START_TAG || !parser.name.startsWith("uses-permission")) continue
            fun value(name: String) = parser.getAttributeValue("http://schemas.android.com/apk/res/android", name)
            if (value("name") == permission) found += attributes.map(::value)
        }
        return found
    }
}
