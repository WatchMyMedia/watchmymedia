package media.watchmy.client.core.data

import media.watchmy.client.model.ApiException
import media.watchmy.client.model.ReadAddress
import media.watchmy.client.model.displayAddress
import media.watchmy.client.model.isNotEncrypted
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/** Turns what someone typed into the base URLs to try, in order. */
internal object ServerAddress {
    const val DEFAULT_PORT = 27587
    private const val PROBE_PATH = "/api/server"

    private val IPV4 = Regex("""^\d{1,3}(\.\d{1,3}){3}$""")
    private val PORT = Regex(""":\d{1,5}$""")
    private val SCHEME = Regex("""^([A-Za-z][A-Za-z0-9+.-]*)://""")

    /** One dot at the end of the host, before a port if there is one. */
    private val TRAILING_DOT = Regex("""\.(?=(:\d{1,5})?$)""")

    /**
     * "192.168.1.20" and "nas.local" mean the server's own port over http.
     * A port or scheme typed is kept. A domain name without either is tried
     * over https (a reverse proxy); HTTP requires an explicit choice.
     *
     * People paste what they have, often a page's address out of a browser
     * ("https://tv.example.net/login"). A server is never under a path, so
     * only its host and port count: the path, query and fragment are
     * dropped, and so is a dot after the host.
     */
    fun candidates(input: String): List<String> {
        val text = input.trim()
        if (text.isEmpty() || text.any { it.isWhitespace() }) throw invalid()
        // Only at the start: a page's address may hold another one in its query.
        val scheme = SCHEME.find(text)?.groupValues?.get(1)
        val rest = if (scheme != null) text.substringAfter("://") else text
        val authority = rest.substring(0, rest.indexOfAny(charArrayOf('/', '\\', '?', '#')).let { if (it < 0) rest.length else it })
        // "https:/tv.example.net" and "https://https://…" leave a scheme where the host goes, which would read as a host named "https".
        val schemeAsHost = authority.endsWith(':') && authority.length < rest.length
        if ('@' in authority || schemeAsHost) throw invalid()
        val url = "${scheme ?: "http"}://${authority.replace(TRAILING_DOT, "")}".toHttpUrlOrNull() ?: throw invalid()
        val portGiven = PORT.containsMatchIn(authority)
        return when {
            portGiven -> listOf(url)
            url.scheme == "https" -> listOf(url)
            scheme != null -> listOf(url.withPort(DEFAULT_PORT), url)
            isDomain(url.host) -> listOf(url.newBuilder().scheme("https").port(443).build())
            else -> listOf(url.withPort(DEFAULT_PORT))
        }.map(::normalise).distinct()
    }

    /** How [input] is shown and typed again, for a question about it before anything is sent there; null for what [candidates] refuses. */
    fun read(input: String): ReadAddress? {
        val tried = triedFor(input) ?: return null
        // The last: an http:// address without a port is tried at the server's port and then at 80, and names neither.
        val url = tried.last()
        val notEncrypted = isNotEncrypted(url)
        val shown = if (notEncrypted) url else displayAddress(url)
        // Without its https:// an address with a port would be tried over http, and a web address drops the :80 it was given.
        val typed = listOf(shown, url, "$url:80").firstOrNull { triedFor(it) == tried } ?: url
        return ReadAddress(shown = shown, typed = typed, notEncrypted = notEncrypted)
    }

    private fun triedFor(input: String): List<String>? = try {
        candidates(input)
    } catch (_: ApiException) {
        null
    }

    /** The base URL as servers are remembered: no query, no trailing slash. */
    fun normalise(url: HttpUrl): String = url.newBuilder().query(null).fragment(null).build().toString().trimEnd('/')

    /**
     * Where a probe of [base] answered with a redirect to [location] looks
     * next: the same host, over the same scheme or upgraded to https (never
     * down to http), at the base the location's /api/server names. Null for
     * any other redirect, which the probe doesn't follow, so an address
     * typed as http://home.example.net is remembered as the https one its
     * proxy points to.
     */
    fun redirectedBase(base: String, location: HttpUrl?): String? {
        val from = base.toHttpUrlOrNull() ?: return null
        val to = location ?: return null
        if (to.host != from.host || to.username.isNotEmpty() || to.password.isNotEmpty()) return null
        if (to.scheme != from.scheme && !(from.scheme == "http" && to.scheme == "https")) return null
        val path = to.encodedPath
        if (!path.endsWith(PROBE_PATH)) return null
        return normalise(to.newBuilder().encodedPath(path.removeSuffix(PROBE_PATH).ifEmpty { "/" }).build())
    }

    fun sameEndpoint(a: String, b: String): Boolean {
        val left = a.toHttpUrlOrNull() ?: return false
        val right = b.toHttpUrlOrNull() ?: return false
        return normalise(left) == normalise(right)
    }

    private fun HttpUrl.withPort(port: Int) = newBuilder().port(port).build()

    /** A name with dots that is not an address or an mDNS name: probably reached through a proxy. */
    private fun isDomain(host: String) = '.' in host && !host.endsWith(".local") && !IPV4.matches(host) && ':' !in host

    private fun invalid() = ApiException(null, "That doesn't look like a server address. Try one like tv.example.net.")
}
