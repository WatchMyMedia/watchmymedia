package media.watchmy.client.core.data

import android.content.Context
import androidx.credentials.ClearCredentialStateRequest
import androidx.credentials.CreateRestoreCredentialRequest
import androidx.credentials.CreateRestoreCredentialResponse
import androidx.credentials.CredentialManager
import androidx.credentials.GetCredentialRequest
import androidx.credentials.GetRestoreCredentialOption
import androidx.credentials.RestoreCredential
import androidx.credentials.exceptions.NoCredentialException
import androidx.credentials.exceptions.restorecredential.E2eeUnavailableException

/**
 * This install's restore key, which Android's Credential Manager keeps and
 * carries to a new phone; the app never sees the private key. An install
 * holds one: making another replaces it, and every server that held the old
 * one stops taking it. [RestoreKeys] decides when each call is made.
 */
internal interface RestoreKeyHolder {
    /** Makes this install's key from WebAuthn's creation options, replacing any it held; the reply, as JSON. */
    suspend fun create(optionsJson: String): String

    /** The key's reply to WebAuthn's request options (an assertion), as JSON; null when this install holds no key. */
    suspend fun sign(optionsJson: String): String?

    /** Forgets the key, here and in what the next backup carries. */
    suspend fun clear()
}

/**
 * [RestoreKeyHolder] through Credential Manager and Google Play services.
 * None of its calls shows anything, so the application's context does.
 */
internal class CredentialRestoreKeys(context: Context) : RestoreKeyHolder {
    private val context = context.applicationContext
    private val manager by lazy { CredentialManager.create(this.context) }

    override suspend fun create(optionsJson: String): String {
        val reply = try {
            manager.createCredential(context, CreateRestoreCredentialRequest(optionsJson, isCloudBackupEnabled = true))
        } catch (e: E2eeUnavailableException) {
            // No screen lock or no Google account: no end-to-end encrypted cloud
            // backup, so the key moves only in a phone-to-phone transfer.
            manager.createCredential(context, CreateRestoreCredentialRequest(optionsJson, isCloudBackupEnabled = false))
        }
        return (reply as CreateRestoreCredentialResponse).responseJson
    }

    override suspend fun sign(optionsJson: String): String? = try {
        val reply = manager.getCredential(context, GetCredentialRequest(listOf(GetRestoreCredentialOption(optionsJson))))
        (reply.credential as? RestoreCredential)?.authenticationResponseJson
    } catch (e: NoCredentialException) {
        null
    }

    override suspend fun clear() {
        manager.clearCredentialState(ClearCredentialStateRequest(ClearCredentialStateRequest.TYPE_CLEAR_RESTORE_CREDENTIAL))
    }
}
