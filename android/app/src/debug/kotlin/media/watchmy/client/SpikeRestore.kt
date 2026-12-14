package media.watchmy.client

import android.app.Activity
import android.os.Bundle
import android.util.Base64
import android.util.Log
import androidx.credentials.ClearCredentialStateRequest
import androidx.credentials.CreateRestoreCredentialRequest
import androidx.credentials.CreateRestoreCredentialResponse
import androidx.credentials.CredentialManager
import androidx.credentials.GetCredentialRequest
import androidx.credentials.GetRestoreCredentialOption
import androidx.credentials.RestoreCredential
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import org.json.JSONArray
import org.json.JSONObject
import java.security.SecureRandom

/**
 * Spike only, debug builds: tries Credential Manager's Restore Credentials
 * with a relying party ID taken from the intent, and logs what Play services
 * answers and the origin its signed reply carries.
 *
 * adb shell am start -n <pkg>/media.watchmy.client.SpikeRestore --es op create --es rp 192.168.1.10 --ez cloud false
 * ops: create, get, clear.
 */
class SpikeRestore : Activity() {
    private val scope = CoroutineScope(Dispatchers.Main)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val op = intent.getStringExtra("op") ?: "create"
        val rp = intent.getStringExtra("rp") ?: "example.com"
        val cloud = intent.getBooleanExtra("cloud", false)
        val manager = CredentialManager.create(this)
        scope.launch {
            try {
                when (op) {
                    "create" -> {
                        val json = creation(rp)
                        val r = manager.createCredential(this@SpikeRestore, CreateRestoreCredentialRequest(json, cloud))
                        val body = (r as CreateRestoreCredentialResponse).responseJson
                        Log.i(TAG, "create rp=$rp cloud=$cloud ok type=${r.type}")
                        logReply(body)
                    }
                    "get" -> {
                        val json = JSONObject()
                            .put("challenge", random(32))
                            .put("allowCredentials", JSONArray())
                            .put("timeout", 60000)
                            .put("userVerification", "required")
                            .put("rpId", rp)
                            .toString()
                        val r = manager.getCredential(this@SpikeRestore, GetCredentialRequest(listOf(GetRestoreCredentialOption(json))))
                        val c = r.credential as RestoreCredential
                        Log.i(TAG, "get rp=$rp ok")
                        logReply(c.authenticationResponseJson)
                    }
                    "clear" -> {
                        manager.clearCredentialState(ClearCredentialStateRequest(ClearCredentialStateRequest.TYPE_CLEAR_RESTORE_CREDENTIAL))
                        Log.i(TAG, "clear ok")
                    }
                }
            } catch (e: Exception) {
                Log.i(TAG, "$op rp=$rp cloud=$cloud failed ${e.javaClass.name}: ${e.message} type=${(e as? androidx.credentials.exceptions.CreateCredentialException)?.type ?: (e as? androidx.credentials.exceptions.GetCredentialException)?.type}")
            }
            finish()
        }
    }

    private fun creation(rp: String): String = JSONObject()
        .put("challenge", random(32))
        .put("rp", JSONObject().put("id", rp).put("name", "Spike"))
        .put("user", JSONObject().put("id", random(16)).put("name", "spike").put("displayName", "spike"))
        .put("pubKeyCredParams", JSONArray().put(JSONObject().put("type", "public-key").put("alg", -7)))
        .put("timeout", 60000)
        .put("attestation", "none")
        .put("excludeCredentials", JSONArray())
        .put("authenticatorSelection", JSONObject().put("residentKey", "required").put("userVerification", "required"))
        .toString()

    private fun logReply(body: String) {
        val o = JSONObject(body)
        Log.i(TAG, "reply keys=${o.keys().asSequence().toList()} id=${o.optString("id").take(16)}…")
        val resp = o.optJSONObject("response") ?: return
        Log.i(TAG, "response keys=${resp.keys().asSequence().toList()}")
        val client = resp.optString("clientDataJSON")
        if (client.isNotEmpty()) {
            Log.i(TAG, "clientDataJSON=" + String(Base64.decode(client, Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING)))
        }
        val auth = resp.optString("authenticatorData")
        if (auth.isNotEmpty()) {
            val b = Base64.decode(auth, Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING)
            Log.i(TAG, "authenticatorData flags=0x%02x rpIdHash=%s".format(b[32].toInt() and 0xff, b.copyOf(32).joinToString("") { "%02x".format(it) }))
        }
    }

    private fun random(n: Int): String {
        val b = ByteArray(n).also { SecureRandom().nextBytes(it) }
        return Base64.encodeToString(b, Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING)
    }

    private companion object {
        const val TAG = "WmmSpikeRestore"
    }
}
