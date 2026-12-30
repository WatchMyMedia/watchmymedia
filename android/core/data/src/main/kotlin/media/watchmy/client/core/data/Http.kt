package media.watchmy.client.core.data

import media.watchmy.client.model.ServerFeatures
import android.util.Log
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.SerializationException
import media.watchmy.client.core.api.apis.SystemApi
import media.watchmy.client.core.api.infrastructure.ClientError
import media.watchmy.client.core.api.infrastructure.ClientException
import media.watchmy.client.core.api.infrastructure.Serializer
import media.watchmy.client.core.api.infrastructure.ServerError
import media.watchmy.client.core.api.infrastructure.ServerException
import media.watchmy.client.core.api.models.ErrorModel
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.REQUIRED_API_LEVEL
import media.watchmy.client.model.SignedOutException
import media.watchmy.client.model.couldntReach
import media.watchmy.client.model.isOnServer
import media.watchmy.client.model.tooOldNotListed
import okhttp3.Cache
import okhttp3.Call
import okhttp3.HttpUrl
import okhttp3.Interceptor
import okhttp3.MediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.ResponseBody
import okio.Buffer
import okio.BufferedSource
import okio.ForwardingSource
import okio.buffer

/**
 * Who a request is sent as: [token], added only to requests for the server at
 * [baseUrl] (never to other hosts). [onRejected] runs when that server
 * answers 401: an account's clears its sign-in; a cast token's has none.
 */
internal class Credential(val baseUrl: String, val token: String, val onRejected: (() -> Unit)? = null)

/**
 * The HTTP side: one OkHttp client whose interceptor adds the bearer token of
 * the request's [Credential] (its tag, else the current sign-in) to requests
 * for that server, and clears the sign-in when the server answers 401, plus
 * [signedIn] and [call], which turn every failure into [ApiException].
 */
internal class Http(
    /** The shared client: its connection pool and dispatcher. Asked for only when a client is first used, which [warm] does off the main thread. */
    base: () -> OkHttpClient,
    private val store: LocalStore,
    private val userAgent: String,
    cache: Cache? = null,
    private val network: NetworkMonitor = NetworkMonitor.Always,
    /** Where a question to a server runs ([askFirst]): whoever asked can be cancelled without it. */
    private val scope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.IO),
) {
    constructor(base: OkHttpClient, store: LocalStore, userAgent: String) : this({ base }, store, userAgent)

    /**
     * No client follows a redirect between http and https: one to http would
     * send on in the clear what was meant to be encrypted, and the app's own
     * calls are never redirected that way (a probe handles an upgrade itself).
     * Building the first client sets up TLS, tens of milliseconds, so none is
     * built until it is used.
     */
    private val plain: OkHttpClient by lazy { base().newBuilder().followSslRedirects(false).addInterceptor(::userAgent).addInterceptor(::modelWait).build() }

    /** Public probes and sign-in never inherit the current account's token. */
    val publicClient: OkHttpClient by lazy { plain.newBuilder().addInterceptor(ReplyLimit()).addInterceptor(::reachable).build() }

    /**
     * Signed requests without the HTTP cache: images (the image loader keeps
     * its own) and the event stream. A request goes as its [Credential] tag
     * ([calls]), or else as the current sign-in.
     */
    val signedClient: OkHttpClient by lazy { publicClient.newBuilder().addInterceptor(::authorize).build() }

    /**
     * Media for the player and the downloader:
     * the shared pool and dispatcher, so the first playlist request
     * reuses the API's connection. No token (media URLs carry theirs), no
     * reply limit (files are gigabytes), no cache, and the player's timeouts:
     * 15 s to connect, 45 s between reads, none on the whole call.
     */
    val mediaClient: OkHttpClient by lazy {
        plain.newBuilder()
            .connectTimeout(15, TimeUnit.SECONDS)
            .readTimeout(45, TimeUnit.SECONDS)
            .callTimeout(0, TimeUnit.SECONDS)
            .build()
    }

    /** Builds the clients now, on the caller's thread: the data layer calls it on an IO thread at start. */
    fun warm() {
        client
        mediaClient
    }

    /**
     * API calls, signed as [signedClient] is, with [cache]:
     * the server gives library reads a weak ETag and answers 304
     * while it still matches, so a quiet reload costs a few hundred bytes.
     * Only replies with an ETag are kept, and each is asked again before
     * it is used ([revalidated]).
     */
    val client: OkHttpClient by lazy { signedClient.newBuilder().cache(cache).addNetworkInterceptor(::revalidated).build() }

    /**
     * Signing in and pairing follow no redirects at all: a 307 or 308 would
     * send the password, or the pairing secret that collects the token, on
     * to wherever it points.
     */
    val authClient: OkHttpClient by lazy { publicClient.newBuilder().followRedirects(false).build() }

    /**
     * Looking up an address someone typed: give up quickly. A redirect is
     * not followed but reported ([RedirectException]), for the probe to
     * follow the ones that stay on the same host.
     */
    val probeClient: OkHttpClient by lazy {
        publicClient.newBuilder()
            .followRedirects(false)
            .addInterceptor(::reportRedirect)
            .connectTimeout(4, TimeUnit.SECONDS)
            .readTimeout(8, TimeUnit.SECONDS)
            .callTimeout(10, TimeUnit.SECONDS)
            .build()
    }

    /** The event stream: the server pings every 15 s, so silence for longer means the connection is gone. */
    val streamClient: OkHttpClient by lazy {
        signedClient.newBuilder()
            .readTimeout(45, TimeUnit.SECONDS)
            .callTimeout(0, TimeUnit.SECONDS)
            .build()
    }

    /**
     * Calls on [on] (the API client unless said) sent as [credential],
     * whoever is signed in now: a sign-in captured earlier, an offline
     * download's owner, a cast token, or a session being signed out. Each
     * request carries the credential as its tag, so one client serves them
     * all and [authorize] handles their 401s in one place.
     */
    fun calls(credential: Credential, on: OkHttpClient = client): Call.Factory = Call.Factory { request ->
        on.newCall(request.newBuilder().tag(Credential::class.java, credential).build())
    }

    /** [token] as the account it signs in on [server]: a 401 clears that sign-in, unless it has been replaced. Made only here, for a server in use or one that has said which server it is. */
    private fun accountCredential(server: StoredServer, token: String) = Credential(server.baseUrl, token) { store.tokenRejected(server.id, token) }

    /**
     * Calls on [on] as [token]'s account on [server], for what can't go
     * through a [ServerAccess] (the event stream, on its own client). Like
     * one, it asks first when [server] isn't the one in use ([askFirst]).
     */
    suspend fun accountCalls(server: StoredServer, token: String, on: OkHttpClient = client): Call.Factory {
        askFirst(server)
        return calls(accountCredential(server, token), on)
    }

    /** Runs [block] with the current server's base URL as the signed-in user. */
    suspend fun <T> signedIn(block: suspend (baseUrl: String, client: Call.Factory) -> T): T {
        val (session, revision) = store.requestSnapshot()
        val result = bind(session).call(block)
        if (store.revision != revision) throw CancellationException("The signed-in account changed.")
        return result
    }

    /**
     * [signedIn] for a call whose 401 may be a refusal rather than a sign-in
     * that has ended: changing the password with a wrong current one. The
     * credential clears nothing on its own; a 401 that [isRefusal] reads as
     * the call's own refusal is thrown as an [ApiException] with status 401,
     * and any other 401 clears the sign-in as [signedIn] would.
     */
    suspend fun <T> signedInRefusing401(isRefusal: (ApiException) -> Boolean, block: suspend (baseUrl: String, client: Call.Factory) -> T): T {
        val (session, revision) = store.requestSnapshot()
        val account = session?.account ?: throw SignedOutException()
        askFirst(session.server)
        val token = call(signedIn = true) { withContext(Dispatchers.IO) { store.tokenForRequest(session.server.id, account) } }
            ?: throw SignedOutException()
        val calls = calls(Credential(session.server.baseUrl, token))
        val result = try {
            call(signedIn = false) { block(session.server.baseUrl, calls) }
        } catch (e: ApiException) {
            if (e.status == 401 && !isRefusal(e)) {
                store.tokenRejected(session.server.id, token)
                throw SignedOutException()
            }
            throw e
        }
        if (store.revision != revision) throw CancellationException("The signed-in account changed.")
        return result
    }

    /** Capture before suspension; playback keeps this access through its final stop report. */
    fun bind(): ServerAccess = bind(store.requestSnapshot().first)

    /** The current server's API level as last read; 0 before one is chosen. */
    fun apiLevel(): Int = store.session()?.server?.apiLevel ?: 0

    /** What the current server offers, by its level as last read. */
    fun features(): ServerFeatures = ServerFeatures(apiLevel())

    /**
     * Access to the saved server [serverId] as [userId], whether or not it is
     * the current one (an offline download's account, a search of every
     * server); null once that account is no longer signed in there. Used
     * for a server that isn't the one in use, it asks first ([askFirst]);
     * [keepAnswer] keeps what the server says, for a search's visit.
     */
    fun bindTo(serverId: String, userId: Long, keepAnswer: Boolean = false): ServerAccess? {
        val server = store.value.servers.firstOrNull { it.id == serverId } ?: return null
        val account = server.account?.takeIf { it.userId == userId } ?: return null
        return bind(Session(server, account), keepAnswer)
    }

    /**
     * What kept servers, other than the one in use, said when asked which
     * server they are: each one's id, the address that was asked, the
     * network the device was on, and whether it was the server remembered.
     * A kept address is only an address: `192.168.1.20` on another network
     * is someone else's machine. An answer stands only on the network it
     * was given on, and only for one piece of work: a visit to Search, or
     * the removal of a server.
     */
    private val answers = java.util.concurrent.ConcurrentHashMap<String, Answer>()

    private data class Answer(val baseUrl: String, val network: Long?, val itself: Boolean)

    /** The questions out now, one a server and address: everyone who asks waits for the same answer, and learns the network it was asked on. */
    private val asking = HashMap<String, Deferred<Result<Long?>>>()

    /** The network the device is on now, as [NetworkMonitor] names it. */
    fun networkNow(): Long? = network.network.value

    /** What [server] said at the address kept, when it stands: on the network the device is still on. */
    private fun answer(server: StoredServer): Answer? = answers[server.id]?.takeIf { it.baseUrl == server.baseUrl && it.network == networkNow() }

    /** [server], which isn't the one in use, has said at the address kept, on the network the device is still on, that it is the server remembered. */
    fun answered(server: StoredServer): Boolean = answer(server)?.itself == true

    /** Keeps that [server], asked now, didn't say it is the server remembered: until [forgetAnswers], nothing asks it again and nothing is sent. */
    fun noteNoAnswer(server: StoredServer) {
        answers[server.id] = Answer(server.baseUrl, networkNow(), itself = false)
    }

    /** Forgets what [serverId] said, or with none what every server said: each is asked again before its sign-in next goes to it. */
    fun forgetAnswers(serverId: String? = null) {
        if (serverId == null) answers.clear() else answers.remove(serverId)
    }

    /**
     * Before a sign-in goes to a kept server that isn't the one in use: asks
     * its address, with no sign-in, which server it is (`GET /api/server`),
     * and returns only when it is the one remembered. Before there were
     * several servers the app sent only the sign-in of the server in use;
     * now a search, a report on a download, the end of a session and
     * anything still running after a switch send another server's, on
     * whatever network the device is on.
     *
     * Every [ServerAccess] this class makes calls it ([bind]), and so does
     * the end of a session ([RealServerRepository.signOutQuietly]), so no
     * caller has to remember to. The server in use is not asked: its
     * sign-in goes to it as it always has.
     *
     * Nothing at the address, or another server there, throws as a server
     * that can't be reached, and no sign-in is sent. One that is the same
     * server but too old for this app throws too, after its level is kept.
     * What the server says of itself (name, version, level) is kept as a
     * switch keeps it.
     *
     * [keep] keeps the answer ([answered]) for the work that asked: a visit
     * to Search, so typing asks once, or a removal, so its reports and its
     * sign-out ask once between them. Anything else asks each time: it runs
     * in the background, hours apart and on any network, with nothing to
     * say when an answer has grown old.
     *
     * The question runs in [scope]: a keystroke cancels the search that
     * asked, not the question, and whoever asks next waits for the same one.
     */
    suspend fun askFirst(server: StoredServer, keep: Boolean = false) {
        if (server.id == store.value.currentId) return
        answer(server)?.let { kept ->
            if (kept.itself) return
            throw ApiException(null, "${couldntReach(server.name)}.")
        }
        val key = "${server.id} ${server.baseUrl}"
        val question = synchronized(asking) {
            asking[key] ?: scope.async { runCatching { ask(server) } }.also { out ->
                asking[key] = out
                out.invokeOnCompletion { synchronized(asking) { if (asking[key] === out) asking.remove(key) } }
            }
        }
        val askedOn = question.await().getOrThrow()
        // The answer is for the network it was asked on: a device that moved while it waited sends nothing.
        if (askedOn != networkNow()) throw ApiException(null, "${couldntReach(server.name)}.")
        if (keep) answers[server.id] = Answer(server.baseUrl, askedOn, itself = true)
    }

    /** Asks [server] which server it is; returns the network it was asked on when it is the one remembered and new enough. */
    private suspend fun ask(server: StoredServer): Long? {
        val askedOn = networkNow()
        val info = withTimeoutOrNull(ASK_MS) {
            try {
                call(signedIn = false) { SystemApi(server.baseUrl, probeClient).getServer() }
            } catch (_: ApiException) {
                null
            }
        }
        // Nothing there, or another server at the address it had: its sign-in is not sent.
        if (info == null || info.id != server.id) throw ApiException(null, "${couldntReach(server.name)}.")
        val level = info.apiLevel.toInt()
        store.update { s ->
            s.withServer(server.id) {
                val same = it.name == info.name && it.version == info.version && it.apiLevel == level
                if (same || it.baseUrl != server.baseUrl) it else it.copy(name = info.name, version = info.version, apiLevel = level)
            }
        }
        if (level < REQUIRED_API_LEVEL) throw ApiException(null, tooOldNotListed(info.name))
        return askedOn
    }

    /**
     * Bind an already captured atomic identity/revision snapshot (Live TV).
     * Whoever holds the access, and however long, each call asks first when
     * its server is not, or is no longer, the one in use ([askFirst]): a
     * player's last report after a switch, a setting still being saved.
     */
    internal fun bind(session: Session?, keepAnswer: Boolean = false): ServerAccess {
        return object : ServerAccess {
            override suspend fun <T> call(block: suspend (baseUrl: String, client: Call.Factory) -> T): T {
                val account = session?.account ?: throw SignedOutException()
                askFirst(session.server, keepAnswer)
                val token = Http.call(signedIn = true) { withContext(Dispatchers.IO) { store.tokenForRequest(session.server.id, account) } }
                    ?: throw SignedOutException()
                val calls = calls(accountCredential(session.server, token))
                return Http.call(signedIn = true) { block(session.server.baseUrl, calls) }
            }

            // The bound server's level as refreshed since, which the start-up check may still change.
            override fun apiLevel(): Int {
                val server = session?.server ?: return 0
                return store.value.servers.firstOrNull { it.id == server.id }?.apiLevel ?: server.apiLevel
            }
        }
    }

    /**
     * What the cache may keep, whatever a reply says: a 200 GET with an ETag,
     * to be checked every time (no-cache), and nothing else (no-store). The
     * server's ETag hashes the body, which depends on who asks, so a reply
     * kept for one account comes back for another only when the server
     * answers 304 to them: when their body is the same. A reply that called
     * itself fresh for an hour would otherwise be used for anyone, unasked.
     */
    private fun revalidated(chain: Interceptor.Chain): Response {
        val response = chain.proceed(chain.request())
        if (chain.request().method != "GET") return response
        val keep = response.code == 304 || response.code == 200 && response.header("ETag") != null
        return response.newBuilder().header("Cache-Control", if (keep) "no-cache" else "no-store").removeHeader("Expires").build()
    }

    /**
     * Away from the server's network, a call to it waited out the 10 s
     * connect timeout before the offline Home could show.
     * With no network at all a call fails at
     * once (this device itself still answers); an address on the local
     * network, which answers within milliseconds when it is there, gets
     * [PRIVATE_CONNECT_MS] to connect.
     */
    private fun reachable(chain: Interceptor.Chain): Response {
        val request = chain.request()
        val host = request.url.host
        if (!network.available && !isLoopbackHost(host)) throw NoNetworkException()
        if (isPrivateHost(host) && chain.connectTimeoutMillis() > PRIVATE_CONNECT_MS) {
            return chain.withConnectTimeout(PRIVATE_CONNECT_MS, TimeUnit.MILLISECONDS).proceed(request)
        }
        return chain.proceed(request)
    }

    private fun reportRedirect(chain: Interceptor.Chain): Response {
        val response = chain.proceed(chain.request())
        if (!response.isRedirect) return response
        val location = response.header("Location")?.let { response.request.url.resolve(it) }
        response.close()
        throw RedirectException(location)
    }

    private fun userAgent(chain: Interceptor.Chain): Response {
        val request = chain.request()
        if (request.header("User-Agent") != null) return chain.proceed(request)
        return chain.proceed(request.newBuilder().header("User-Agent", userAgent).build())
    }

    /**
     * A call that waits on a model ([waitingOnModel]) waits up to
     * [MODEL_WAIT_MS] for the reply, where every other request keeps the
     * client's read timeout. The server sends nothing until the model has
     * answered, and a slow one takes most of a minute: at the 30 s the API
     * calls have, the app gave up on answers the server was still writing.
     */
    private fun modelWait(chain: Interceptor.Chain): Response {
        val request = chain.request()
        if (request.tag(ModelWait::class.java) == null) return chain.proceed(request)
        return chain.withReadTimeout(MODEL_WAIT_MS.toInt(), TimeUnit.MILLISECONDS).proceed(request)
    }

    /**
     * The one place a token is added and a 401 handled. A request tagged with
     * a [Credential] goes as that and nothing else; an untagged one (an image)
     * as the sign-in of the server it is for. Either way only to its server,
     * and never to the sign-in call itself.
     */
    private fun authorize(chain: Interceptor.Chain): Response {
        val request = chain.request()
        if (request.header(AUTHORIZATION) != null || request.url.encodedPath.endsWith(LOGIN_PATH)) return chain.proceed(request)
        val credential = request.tag(Credential::class.java) ?: current(request) ?: return chain.proceed(request)
        if (!owns(credential.baseUrl, request.url)) return chain.proceed(request)
        val response = chain.proceed(request.newBuilder().header(AUTHORIZATION, "Bearer ${credential.token}").build())
        if (response.code == 401) credential.onRejected?.invoke()
        return response
    }

    /**
     * The sign-in of the server an untagged [request] is for: the one in
     * use, or another kept server that is signed in and has [answered] (a
     * picture from a search of every server). A server's token is opened
     * only for a request to its own address, and goes nowhere else; one that
     * hasn't just said who it is gets the request with no sign-in.
     */
    private fun current(request: Request): Credential? {
        val stored = store.value
        val server = stored.current?.takeIf { owns(it.baseUrl, request.url) }
            ?: stored.servers.firstOrNull { it.account != null && owns(it.baseUrl, request.url) && answered(it) }
            ?: return null
        val account = server.account ?: return null
        val token = store.tokenForRequest(server.id, account) ?: return null
        return accountCredential(server, token)
    }

    companion object {
        const val AUTHORIZATION = "Authorization"
        private const val TAG = "WatchMyMedia"

        /**
         * How long a call that waits on a model waits for its reply: the
         * server gives a model two minutes, and this a little more, so the
         * server's own answer, or its word that the model failed, comes
         * first.
         */
        const val MODEL_WAIT_MS = 130_000L

        /** How long a server gets to say which server it is ([askFirst]). */
        const val ASK_MS = 5_000L

        /** How long an address on the local network gets to connect ([reachable]). */
        const val PRIVATE_CONNECT_MS = 3_000
        private const val LOGIN_PATH = "/api/auth/login"

        /** True when [url] is on the server at [baseUrl] (same origin, under its path): [isOnServer], which the player uses for media URLs too. */
        fun owns(baseUrl: String, url: HttpUrl): Boolean = isOnServer(baseUrl, url.toString())

        /**
         * Runs an API call and turns what can go wrong into [ApiException]:
         * the server's message for a refused request, [SignedOutException] for
         * 401 when [signedIn], and a plain sentence for network trouble or a
         * reply it doesn't understand.
         *
         * [block] is the generated call alone; the caller maps its reply
         * outside. The generated client fails with NullPointerException,
         * ClassCastException and IllegalStateException on replies and
         * addresses it can't use, so those are caught here, and a mistake in
         * the app's own mapping inside [block] would have read as "That server
         * address is not valid". A reply it
         * doesn't understand is logged with its cause.
         */
        suspend fun <T> call(signedIn: Boolean, block: suspend () -> T): T = try {
            block()
        } catch (e: CancellationException) {
            throw e
        } catch (e: ApiException) {
            throw e
        } catch (e: ClientException) {
            if (signedIn && e.statusCode == 401) throw SignedOutException()
            throw ApiException(e.statusCode, detail((e.response as? ClientError<*>)?.body) ?: clientMessage(e.statusCode), e)
        } catch (e: ServerException) {
            throw ApiException(e.statusCode, detail((e.response as? ServerError<*>)?.body) ?: "The server had a problem (${e.statusCode}). Try again.", e)
        } catch (e: TokenUnavailableException) {
            throw ApiException(null, "Couldn't read this device's saved sign-in. Try again.", e)
        } catch (e: ReplyTooLargeException) {
            throw notUnderstood(e, "The server sent a reply this app doesn't understand.")
        } catch (e: IOException) {
            throw ApiException(null, "Couldn't reach the server. Check the connection and try again.", e)
        } catch (e: SerializationException) {
            throw notUnderstood(e, "The server sent a reply this app doesn't understand. Update the app or the server.")
        } catch (e: UnsupportedOperationException) {
            // The generated client met a reply that is not JSON: not a WatchMyMedia server, or a proxy's error page.
            throw notUnderstood(e, "The server sent a reply this app doesn't understand.")
        } catch (e: NullPointerException) {
            // A success with no body: the generated client casts its null to the reply's type.
            throw notUnderstood(e, "The server sent a reply this app doesn't understand.")
        } catch (e: ClassCastException) {
            throw notUnderstood(e, "The server sent a reply this app doesn't understand.")
        } catch (e: IllegalStateException) {
            // The generated client's "baseUrl is invalid."
            throw ApiException(null, "That server address is not valid.", e)
        }

        /** [message] for a reply the app can't read, with its cause logged, which the sentence alone would hide. */
        private fun notUnderstood(e: Exception, message: String): ApiException {
            Log.w(TAG, "a reply this app doesn't understand", e)
            return ApiException(null, message, e)
        }

        /** The problem type of the server's refusal behind [e], as https://watchmy.media/problems/delete-unchecked; null for none. */
        fun problemType(e: ApiException): String? {
            val body = ((e.cause as? ClientException)?.response as? ClientError<*>)?.body as? String ?: return null
            return runCatching { Serializer.kotlinxSerializationJson.decodeFromString(ErrorModel.serializer(), body).type }.getOrNull()?.toString()
        }

        /** The `detail` of the server's problem+json body, as a sentence. */
        fun detail(body: Any?): String? {
            val text = body as? String ?: return null
            val model = runCatching { Serializer.kotlinxSerializationJson.decodeFromString(ErrorModel.serializer(), text) }.getOrNull()
            return model?.detail?.takeIf { it.isNotBlank() }?.let(::sentence)
        }

        private fun clientMessage(status: Int) = when (status) {
            401 -> "Sign in required."
            403 -> "Not allowed."
            404 -> "Not found."
            429 -> "Too many attempts. Wait a while and try again."
            else -> "The server refused the request ($status)."
        }

        /** "invalid name or password" → "Invalid name or password." */
        fun sentence(s: String): String {
            val t = s.trim().replaceFirstChar { it.uppercaseChar() }
            return if (t.endsWith('.') || t.endsWith('!') || t.endsWith('?')) t else "$t."
        }
    }
}

/**
 * Stops reading a reply past [maxBytes]: the generated client reads replies
 * whole into memory (JSON, and error pages as text), so a broken or hostile
 * server could otherwise fill it. 16 MB is far past the largest page the
 * server sends (1,000 items). Images and the event stream are streamed and
 * keep their own limits.
 */
internal class ReplyLimit(private val maxBytes: Long = MAX_REPLY_BYTES) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val response = chain.proceed(chain.request())
        val type = response.body.contentType()
        if (type?.type == "image" || chain.request().header("Accept") == EVENT_STREAM || "${type?.type}/${type?.subtype}" == EVENT_STREAM) return response
        if (response.body.contentLength() > maxBytes) {
            response.close()
            throw ReplyTooLargeException(maxBytes)
        }
        return response.newBuilder().body(LimitedBody(response.body, maxBytes)).build()
    }

    private class LimitedBody(private val body: ResponseBody, private val maxBytes: Long) : ResponseBody() {
        private val limited: BufferedSource by lazy {
            object : ForwardingSource(body.source()) {
                private var total = 0L

                override fun read(sink: Buffer, byteCount: Long): Long {
                    val read = super.read(sink, byteCount)
                    if (read > 0) {
                        total += read
                        if (total > maxBytes) throw ReplyTooLargeException(maxBytes)
                    }
                    return read
                }
            }.buffer()
        }

        override fun contentType(): MediaType? = body.contentType()

        override fun contentLength(): Long = body.contentLength()

        override fun source(): BufferedSource = limited

        override fun close() = body.close()
    }

    companion object {
        const val MAX_REPLY_BYTES = 16L shl 20
        private const val EVENT_STREAM = "text/event-stream"
    }
}

/** A reply ran past [ReplyLimit]'s limit. */
internal class ReplyTooLargeException(limit: Long) : IOException("the reply is over $limit bytes")

/** A probe was answered with a redirect to [location] (null when it named none or one that can't be read). */
internal class RedirectException(val location: HttpUrl?) : IOException("redirected to $location")

/** The server has no such call (it is older than this app): 404 or 405. */
internal fun ApiException.unknownRoute() = status == 404 || status == 405

/** Marks a request that waits on a model, for [Http]'s longer wait. */
internal object ModelWait

/** These calls wait on a model: each may wait [Http.MODEL_WAIT_MS] for its reply. */
internal fun Call.Factory.waitingOnModel(): Call.Factory = Call.Factory { request ->
    newCall(request.newBuilder().tag(ModelWait::class.java, ModelWait).build())
}
