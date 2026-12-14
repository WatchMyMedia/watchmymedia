package media.watchmy.client.core.data

import android.util.Log
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject
import media.watchmy.client.core.api.apis.AuthApi
import media.watchmy.client.core.api.apis.SystemApi
import media.watchmy.client.core.api.models.EnrolRestoreKeyInputBody
import media.watchmy.client.core.api.models.RestoreKeySignInInputBody
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.ClientInfo
import media.watchmy.client.model.SavedServer
import media.watchmy.client.model.Server
import media.watchmy.client.model.ServerFeatures
import media.watchmy.client.model.User
import java.io.File
import java.security.SecureRandom
import java.util.Base64

/**
 * The servers that hold this install's restore key, kept where Android's
 * backup and phone-to-phone transfer carry them, so the app on a new phone
 * knows whom to ask. Only what names a server and the account: never a
 * token, the device's ID or anything else from the sign-in.
 */
@Serializable
internal data class RestoreList(
    /** The key's public key (SubjectPublicKeyInfo, base64url), as making it gave it: the next server enrols it with this. */
    val publicKey: String,
    /** Its COSE algorithm. */
    val algorithm: Long,
    val servers: List<RestoreServer> = emptyList(),
)

@Serializable
internal data class RestoreServer(val id: String, val name: String, val address: String, val userName: String)

/** [RestoreList] in its file, written whole, so a backup never takes half of one. */
internal class RestoreListFile(private val file: File) {
    suspend fun read(): RestoreList? = withContext(Dispatchers.IO) {
        if (!file.exists()) return@withContext null
        runCatching { json.decodeFromString(RestoreList.serializer(), file.readText()) }
            .onFailure { Log.w(TAG, "couldn't read the restore key's servers", it) }
            .getOrNull()
    }

    /** Writes [list], or deletes the file for null. */
    suspend fun write(list: RestoreList?) = withContext(Dispatchers.IO) {
        if (list == null) {
            file.delete()
            return@withContext
        }
        file.parentFile?.mkdirs()
        val next = File(file.parentFile, "${file.name}.new")
        next.writeText(json.encodeToString(RestoreList.serializer(), list))
        if (!next.renameTo(file)) {
            next.delete()
            error("couldn't save the restore key's servers")
        }
    }

    private companion object {
        val json = Json { ignoreUnknownKeys = true }
    }
}

/**
 * Restore keys on a phone or tablet: a sign-in that follows the person to a
 * new phone. The install holds one key ([RestoreKeyHolder]) and enrols it,
 * after each sign-in, with every server that takes one (API level 46, with
 * its admin switch on); the servers that hold it go in a [RestoreList] that
 * backups carry. On a new phone with nothing saved, [start] asks each server
 * on that list who it is, and signs in to the ones that still are with the
 * key that came across. A server's sign-in ending here takes it off the list,
 * and the last one to go takes the key with it.
 *
 * Nothing here fails a sign-in or shows anything: what can't be done is left
 * undone, and logged.
 */
internal class RestoreKeys(
    private val holder: RestoreKeyHolder,
    private val list: RestoreListFile,
    private val store: LocalStore,
    private val http: Http,
    private val auth: RealAuthRepository,
    private val client: () -> ClientInfo,
    private val scope: CoroutineScope,
    /** Returns once the app is in front: a start in the background asks no server anything. */
    private val inFront: suspend () -> Unit,
    /** Waits before an enrolment tries again; tests pass one that doesn't. */
    private val pause: suspend (ms: Long) -> Unit = { delay(it) },
) {
    private val lock = Mutex()
    private val jobs = mutableListOf<Job>()

    /**
     * Restores the sign-ins on a new phone, enrols the key with servers
     * signed in before this app took keys (or while a server's switch was
     * off), then follows sign-ins as they end.
     */
    fun start() {
        val restoring = track {
            if (store.value.servers.isEmpty() && list.read()?.servers?.isNotEmpty() == true) {
                inFront()
                lock.withLock { restore() }
            }
        }
        track {
            restoring.join()
            if (unlisted().isEmpty()) return@track
            inFront()
            lock.withLock {
                for (server in unlisted()) {
                    val token = server.account?.let { store.tokenOrNull(it) } ?: continue
                    try {
                        enrol(server.id, token)
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        Log.w(TAG, "restore key: ${e.message}", e)
                    }
                }
            }
        }
        scope.launch {
            restoring.join()
            watch()
        }
    }

    /** Servers signed in here that take a key and aren't on the list. */
    private suspend fun unlisted(): List<StoredServer> {
        val listed = list.read()?.servers.orEmpty().map { it.id }.toSet()
        return store.value.servers.filter { it.account != null && ServerFeatures(it.apiLevel).restoreKeys && it.id !in listed }
    }

    /** After a sign-in to [serverId] with [token]: enrols the key there, when it takes one. */
    fun signedIn(serverId: String, token: String) = track { lock.withLock { enrol(serverId, token) } }

    /** Returns once the work started so far has finished, for tests. */
    suspend fun awaitIdle() {
        while (true) {
            val running = synchronized(jobs) { jobs.filter { it.isActive } }
            if (running.isEmpty()) return
            running.forEach { it.join() }
        }
    }

    private fun track(block: suspend () -> Unit): Job {
        val job = scope.launch {
            try {
                block()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                Log.w(TAG, "restore key: ${e.message}", e)
            }
        }
        synchronized(jobs) {
            jobs.removeAll { !it.isActive }
            jobs += job
        }
        return job
    }

    // Enrolment.

    private suspend fun enrol(serverId: String, token: String, retried: Boolean = false, freshKey: Boolean = false) {
        val server = store.value.servers.firstOrNull { it.id == serverId } ?: return
        if (!ServerFeatures(server.apiLevel).restoreKeys) return
        val userName = server.account?.userName ?: return
        val api = AuthApi(server.baseUrl, http.accountCalls(server, token))
        val options = try {
            Http.call(signedIn = false) { api.startRestoreKeyEnrolment() }
        } catch (e: ApiException) {
            // 404: the admin's switch is off. 403: not a device's sign-in.
            if (e.status == 404 || e.status == 403) return
            throw e
        }
        val request = JsonObject(options.publicKey).toString()
        val kept = if (freshKey) null else list.read()
        val keptReply = kept?.let { holder.sign(request) }
        // No key yet, or the list names one this install no longer holds: make one.
        val made = kept == null || keptReply == null
        val key = if (made) make(server.id) else kept!!
        val reply = if (made) holder.sign(request) ?: error("the key just made doesn't sign") else keptReply!!
        try {
            Http.call(signedIn = false) {
                api.enrolRestoreKey(EnrolRestoreKeyInputBody(options.ceremony, Json.parseToJsonElement(reply).jsonObject, key.publicKey, key.algorithm))
            }
        } catch (e: ApiException) {
            when {
                retried -> throw e
                // The key here isn't the one the list names (made again outside the app): make one and enrol that.
                e.status == 422 && !made -> return enrol(serverId, token, retried = true, freshKey = true)
                // Another account here held the key: the sign-in this one replaced, whose sign-out is on its way.
                e.status == 409 -> {
                    pause(RETRY_MS)
                    return enrol(serverId, token, retried = true)
                }
                else -> throw e
            }
        }
        val entry = RestoreServer(server.id, server.name, server.baseUrl, userName)
        list.write(key.copy(servers = listOf(entry) + key.servers.filter { it.id != server.id }))
        // A new key replaced the one the other servers on the list held: enrol it there too.
        if (made) reenrol(previous = lastReplaced, except = server.id)
    }

    /** The servers the key replaced by [make] was enrolled with. */
    private var lastReplaced: List<RestoreServer> = emptyList()

    /** Makes the install's key, replacing any, and a list for it with no server yet. */
    private suspend fun make(rpId: String): RestoreList {
        lastReplaced = list.read()?.servers.orEmpty()
        val reply = Json.parseToJsonElement(holder.create(creationOptions(rpId))).jsonObject
        val response = reply["response"]?.jsonObject ?: error("the new key's reply has no response")
        val made = RestoreList(
            publicKey = RestoreKeyPublicKey.spki(response["publicKey"]?.jsonPrimitive?.content ?: error("the new key's reply has no public key")),
            algorithm = response["publicKeyAlgorithm"]?.jsonPrimitive?.long ?: error("the new key's reply has no algorithm"),
        )
        list.write(made)
        return made
    }

    private suspend fun reenrol(previous: List<RestoreServer>, except: String) {
        for (old in previous) {
            if (old.id == except) continue
            val server = store.value.servers.firstOrNull { it.id == old.id } ?: continue
            val token = server.account?.let { store.tokenOrNull(it) } ?: continue
            runCatching { enrol(server.id, token, retried = true) }.onFailure { if (it is CancellationException) throw it }
        }
    }

    // Restoring on a new phone.

    private suspend fun restore() {
        val kept = list.read() ?: return
        val back = mutableListOf<RestoreServer>()
        var unreachable = false
        for (entry in kept.servers) {
            when (signInWith(entry)) {
                Outcome.SignedIn -> back += entry
                Outcome.Unreachable -> unreachable = true
                Outcome.Refused -> Unit
                Outcome.NoKey -> {
                    // The key didn't come across: the list is no use without it.
                    list.write(null)
                    return
                }
            }
        }
        when {
            back.isNotEmpty() -> list.write(kept.copy(servers = back))
            // Try again at the next start, while nothing else is saved.
            unreachable -> Unit
            else -> forget()
        }
    }

    private enum class Outcome { SignedIn, Refused, Unreachable, NoKey }

    private suspend fun signInWith(entry: RestoreServer): Outcome {
        if (store.value.servers.any { it.id == entry.id && it.account != null }) return Outcome.SignedIn
        val info = try {
            Http.call(signedIn = false) { SystemApi(entry.address, http.probeClient).getServer() }
        } catch (e: ApiException) {
            return Outcome.Unreachable
        }
        // Someone else at the address, or a server that takes no key now: ask it nothing more.
        if (info.id != entry.id) return Outcome.Refused
        if (!ServerFeatures(info.apiLevel.toInt()).restoreKeys || info.restoreKeys != true) return Outcome.Refused
        val api = AuthApi(entry.address, http.authClient)
        return try {
            val options = Http.call(signedIn = false) { api.startRestoreKeySignIn() }
            val reply = holder.sign(JsonObject(options.publicKey).toString()) ?: return Outcome.NoKey
            val signIn = Http.call(signedIn = false) {
                api.restoreKeySignIn(RestoreKeySignInInputBody(options.ceremony, client().toApi(), Json.parseToJsonElement(reply).jsonObject))
            }
            val token = signIn.token ?: return Outcome.Refused
            val server = Server(info.id, info.name, entry.address, info.version, info.apiLevel.toInt(), info.setupRequired, info.turnstile, info.passkeys == true)
            auth.adopt(server, User(signIn.id, signIn.name, signIn.isAdmin), signIn.sessionId, token, signIn.maxQuality)
            Outcome.SignedIn
        } catch (e: ApiException) {
            val status = e.status
            if (status == null || status >= 500 || status == 429) Outcome.Unreachable else Outcome.Refused
        }
    }

    // Sign-ins that end.

    private suspend fun watch() {
        var held = signedInIds(store.saved.value)
        store.saved.collect { saved ->
            val now = signedInIds(saved)
            val gone = held - now
            held = now
            if (gone.isNotEmpty()) lock.withLock { drop(gone) }
        }
    }

    private fun signedInIds(saved: List<SavedServer>) = saved.filter { it.signedIn }.map { it.server.id }.toSet()

    /** The servers whose sign-in ended here no longer hold the key (they drop it themselves). */
    private suspend fun drop(gone: Set<String>) {
        val kept = list.read() ?: return
        val left = kept.servers.filter { it.id !in gone }
        if (left.size == kept.servers.size) return
        if (left.isEmpty()) forget() else list.write(kept.copy(servers = left))
    }

    /** No server holds the key now: clear it, so a new phone doesn't bring back one that opens nothing. */
    private suspend fun forget() {
        list.write(null)
        try {
            holder.clear()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            Log.w(TAG, "couldn't clear the restore key", e)
        }
    }

    companion object {
        /** How long an enrolment waits for the sign-in it replaced to end before trying again. */
        private const val RETRY_MS = 3_000L

        /**
         * WebAuthn's creation options for the install's key. The servers
         * check the key by its replies to their own challenges, not by what
         * making it says, so the challenge and user are random and [rpId] is
         * a label: the key signs for whichever server asks.
         */
        internal fun creationOptions(rpId: String): String = buildJsonObject {
            put("challenge", random(32))
            putJsonObject("rp") {
                put("id", rpId)
                put("name", "WatchMyMedia")
            }
            putJsonObject("user") {
                put("id", random(16))
                put("name", "WatchMyMedia")
                put("displayName", "WatchMyMedia")
            }
            putJsonArray("pubKeyCredParams") {
                for (alg in listOf(-7, -257)) addJsonObject {
                    put("type", "public-key")
                    put("alg", alg)
                }
            }
            put("timeout", 60_000)
            put("attestation", "none")
            putJsonArray("excludeCredentials") {}
            putJsonObject("authenticatorSelection") {
                put("residentKey", "required")
                put("userVerification", "required")
            }
        }.toString()

        private fun random(bytes: Int): String =
            Base64.getUrlEncoder().withoutPadding().encodeToString(ByteArray(bytes).also { SecureRandom().nextBytes(it) })
    }
}

/** The data layer's log tag, as [Http] uses. */
private const val TAG = "WatchMyMedia"
