package media.watchmy.client.core.data

import android.content.ContentResolver
import android.content.Context
import android.content.ContextWrapper
import android.os.Build
import android.provider.Settings
import androidx.datastore.preferences.core.edit
import kotlinx.coroutines.runBlocking
import media.watchmy.client.model.Server
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.annotation.ConscryptMode
import org.robolectric.util.ReflectionHelpers

/** The public constructor and helpers on a real (Robolectric) Context: DataStore, NSD and the Keystore fallback. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
// This test exercises the missing Android Keystore fallback, not native TLS.
@ConscryptMode(ConscryptMode.Mode.OFF)
class DataServicesContextTest {
    private val context: Context = RuntimeEnvironment.getApplication()
    private val model: String? = Build.MODEL

    /** The store is the process's one, so what another test kept in it would be this device's too. */
    @Before
    fun freshlyInstalled() = runBlocking<Unit> { DataServices.dataStore(context).edit { it.clear() } }

    @After
    fun restoreModel() = modelIs(model)

    @Test
    fun `clientInfo makes a device ID once and keeps it, and DataServices shares it`() = runBlocking {
        val tv = DataServices.clientInfo(context, tv = true, version = "0.1.0")
        assertEquals(32, tv.deviceId.length)
        assertEquals("androidtv", tv.platform)
        assertEquals("WatchMyMedia for Android TV", tv.product)
        assertTrue(tv.name.isNotBlank())
        assertEquals(tv.deviceId, DataServices.clientInfo(context, tv = true, version = "0.1.0").deviceId)
        val phone = DataServices.clientInfo(context, tv = false, version = "0.1.0")
        assertEquals("android", phone.platform)
        assertEquals(tv.deviceId, phone.deviceId)

        val data = DataServices(context, tv)
        assertEquals(tv.deviceId, data.deviceId)
        assertEquals(tv, data.client)
        assertNull(data.servers.current.value)
        assertNull(data.auth.user.value)
        assertNotNull(data.imageHttpClient)

        data.auth.setDeviceName("Den TV")
        assertEquals("Den TV", data.client.name)
        assertEquals("Den TV", DataServices.clientInfo(context, tv = true, version = "0.1.0").name)

        data.servers.select(Server("s", "S", "http://10.0.2.2:27587", "1", 1))
        assertEquals("s", data.servers.current.value!!.server.id)
    }

    private fun fireTv() = DataServices.clientInfo(context, tv = true, version = "0.1.0", fireTv = true)

    private fun modelIs(model: String?) = ReflectionHelpers.setStaticField(Build::class.java, "MODEL", model)

    private fun settingsNameIs(name: String?) = Settings.Global.putString(context.contentResolver, Settings.Global.DEVICE_NAME, name)

    @Test
    fun `a Fire TV goes by the name it was given, and never by its model's code`() {
        modelIs("AFTKRT")
        settingsNameIs("Kitchen Fire TV Stick")
        val named = fireTv()
        assertEquals("Kitchen Fire TV Stick", named.name)
        assertEquals("Fire TV", named.model)
        assertEquals("WatchMyMedia for Fire TV", named.product)
        assertEquals("what the server and the other apps know this app by", "androidtv", named.platform)
    }

    @Test
    fun `a Fire TV that gives apps no name of its own is called Fire TV`() {
        modelIs("AFTKRT")
        for (nothing in listOf(null, "", "  ", "AFTKRT", "aftkrt ")) {
            settingsNameIs(nothing)
            assertEquals("the setting is \"$nothing\"", "Fire TV", DataServices.defaultDeviceName(context, tv = true, fireTv = true))
        }
        modelIs(null)
        settingsNameIs(null)
        assertEquals("Fire TV", DataServices.defaultDeviceName(context, tv = true, fireTv = true))
        assertEquals("Fire TV", fireTv().model)
    }

    @Test
    fun `a Fire TV whose settings refuse to say is called Fire TV`() {
        val refusing = object : ContextWrapper(context) {
            override fun getContentResolver(): ContentResolver = throw SecurityException("device_name is not readable")
        }
        assertEquals("Fire TV", DataServices.defaultDeviceName(refusing, tv = true, fireTv = true))
    }

    @Test
    fun `the name someone gave the app wins on a Fire TV, and a code an earlier version kept goes`() = runBlocking {
        modelIs("AFTKRT")
        settingsNameIs(null)
        // The app as it was before it knew a Fire TV: the model was its name.
        val before = DataServices.clientInfo(context, tv = true, version = "0.1.0")
        assertEquals("AFTKRT", before.name)
        val now = DataServices.create(context, tv = true, version = "0.2.0", fireTv = true)
        assertEquals("Fire TV", now.client.name)
        assertEquals("the same device to the server", before.deviceId, now.deviceId)

        now.auth.setDeviceName("Den TV")
        settingsNameIs("Kitchen Fire TV Stick")
        assertEquals("Den TV", fireTv().name)
    }

    @Test
    fun `other TVs are named as they always were`() {
        modelIs("Streamer")
        settingsNameIs(null)
        assertEquals("Streamer", DataServices.defaultDeviceName(context, tv = true))
        assertEquals("Streamer", DataServices.clientInfo(context, tv = true, version = "0.1.0").model)
        settingsNameIs("Living room TV")
        assertEquals("Living room TV", DataServices.defaultDeviceName(context, tv = true))
    }

    @Test
    fun `create reads storage once and keeps what it made, as clientInfo and the constructor do`() = runBlocking {
        val first = DataServices.create(context, tv = false, version = "0.1.0")
        assertEquals(32, first.deviceId.length)
        assertEquals("android", first.client.platform)
        first.auth.setDeviceName("Attic phone")

        // A restart: the same device, with what was saved, from the one read.
        val again = DataServices.create(context, tv = false, version = "0.1.0")
        assertEquals(first.deviceId, again.deviceId)
        assertEquals("Attic phone", again.client.name)
        assertEquals(DataServices.clientInfo(context, tv = false, version = "0.1.0"), again.client)
    }

    @Test
    fun `the Keystore sealer falls back to plain where there is no Keystore`() {
        val sealer = KeystoreSealer()
        val sealed = sealer.seal("tok")
        assertEquals("tok", sealer.open(sealed))
        assertNull(sealer.open("k1:not-base64!"))
    }
}
