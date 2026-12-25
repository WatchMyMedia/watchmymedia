package media.watchmy.client.core.cast

import android.content.Context
import android.content.ContextWrapper
import android.content.pm.PackageManager
import android.os.Bundle
import com.google.android.gms.common.ConnectionResult
import com.google.android.gms.common.GoogleApiAvailability
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** Fire OS, and some boxes, have no Google Play services: the app asks once, and never touches the Cast SDK there. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class NoPlayServicesTest {
    private val app: Context = RuntimeEnvironment.getApplication()

    @Test fun `without Google Play services there is no casting`() {
        // What the Cast library adds to the app's manifest, which this module's tests run without.
        shadowOf(app.packageManager).getInternalMutablePackageInfo(app.packageName).applicationInfo!!.metaData =
            Bundle().apply { putInt("com.google.android.gms.version", GoogleApiAvailability.GOOGLE_PLAY_SERVICES_VERSION_CODE) }
        assertNotEquals("the check answers, and says no", ConnectionResult.SUCCESS, GoogleApiAvailability.getInstance().isGooglePlayServicesAvailable(app))
        assertFalse(RealCastService.isSupported(app))
    }

    @Test fun `a check that fails is a no, not a crash`() {
        val broken = object : ContextWrapper(app) {
            override fun getApplicationContext(): Context = this
            override fun getPackageManager(): PackageManager = throw IllegalStateException("half a Play services")
        }
        assertFalse(RealCastService.isSupported(broken))
    }
}
