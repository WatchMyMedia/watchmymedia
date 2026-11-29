package media.watchmy.client.model

import java.util.Locale

// Passkeys. A passkey works only in a browser, and only at an address the
// browser allows one for, so the apps never ask for one themselves: they sign
// in through the server's own page, with the pairing code they already have,
// and that page takes a passkey or the password.

/** The level that brought `ServerInfo.passkeys`: whether someone has a passkey for the address asked. */
const val PASSKEYS_API_LEVEL = 36

/**
 * Whether a browser can use a passkey at [baseUrl]: https at a name, or http
 * on localhost, as browsers allow. Never at an IP address, which a passkey
 * can't belong to, nor over plain http anywhere else. Reads the text only.
 */
fun passkeysWorkAt(baseUrl: String): Boolean {
    val url = baseUrl.trim().lowercase(Locale.ROOT)
    val scheme = url.substringBefore("://", missingDelimiterValue = "")
    val authority = url.substringAfter("://").substringBefore('/').substringBefore('?').substringBefore('#').substringAfterLast('@')
    // An IPv6 address is in brackets, and an IPv4 address is all digits and dots.
    if (authority.startsWith('[')) return false
    val host = authority.substringBefore(':').trimEnd('.')
    if (host.isEmpty() || host.all { it.isDigit() || it == '.' }) return false
    val local = host == "localhost" || host.endsWith(".localhost")
    return scheme == "https" || (scheme == "http" && local)
}

/** Settings › Account & devices' Passkeys row, which opens the server's own Account & devices page. */
enum class PasskeysRow {
    /** A server below [PASSKEYS_API_LEVEL]: no row. */
    None,

    /** It opens the page, where passkeys are added and removed. */
    Opens,

    /** It says why passkeys don't work at this address, and can't be tapped. */
    Unusable,
}

/** The Passkeys row for [server]. */
fun passkeysRow(server: Server?): PasskeysRow = when {
    server == null || !ServerFeatures(server.apiLevel).passkeys -> PasskeysRow.None
    passkeysWorkAt(server.baseUrl) -> PasskeysRow.Opens
    else -> PasskeysRow.Unusable
}

/** The words the phone and the tablet use for passkeys. */
object PasskeyWords {
    const val SIGN_IN = "Sign in with a passkey"

    /** Under [SIGN_IN]: "Approve this phone there." */
    fun signInCaption(device: String) = "Opens this server’s sign-in page, where your passkey works. Approve this $device there."

    /** The code panel the button leads to. */
    const val PAGE_TITLE = "Sign in on the server’s page"

    fun pageBody(device: String) = "Sign in on the page that opens, with a passkey or your password. Check that it shows this code, then approve. This $device signs in by itself."

    const val OPEN_PAGE = "Open the sign-in page"

    /** Under the code while the page is out: "Waiting for approval · the code lasts 10 minutes". */
    fun waiting(minutes: Long) = "Waiting for approval · the code lasts ${plural(minutes.toInt(), "minute")}"

    const val NEW_CODE = "Get a new code"
    const val USE_PASSWORD = "Use a password instead"

    /** The last line of the code panel on a server that checks for a browser first. */
    const val PROTECTED_NOTE = "If the page asks you to sign in, a passkey or your password works there."

    /** Settings › Account & devices' row, which opens the server's Account & devices page. */
    const val ROW = "Passkeys"
    const val ROW_LINE = "Add or remove them on the server’s page"
    /** What a tap on the row does, for TalkBack. */
    const val ROW_ACTION = "Open the server’s page"

    /** The row at an address passkeys don't work at, which can't be tapped. */
    const val ROW_UNUSABLE = "Passkeys work when this server is opened at an https:// address by name."
}
