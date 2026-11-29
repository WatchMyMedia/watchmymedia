package media.watchmy.client.model

// Passkeys. A passkey works only in a browser, and only at an address the
// browser allows one for, so the apps never ask for one themselves: they sign
// in through the server's own page, with the pairing code they already have,
// and that page takes a passkey or the password.

/** The level that brought `ServerInfo.passkeys`: whether someone has a passkey for the address asked. */
const val PASSKEYS_API_LEVEL = 36

/**
 * Whether a browser can use a passkey at [baseUrl]: https at a name, or http
 * on localhost, as browsers allow. Never at an IP address, which a passkey
 * can't belong to, nor over plain http anywhere else, nor at an address with
 * a user name in it or without a scheme. Reads the text only, as
 * [isOnServer] does ([origin]).
 */
fun passkeysWorkAt(baseUrl: String): Boolean {
    val at = origin(baseUrl.trim()) ?: return false
    // A name may end in the root's dot. An IPv6 address keeps its colons; an IPv4 address is all digits and dots.
    val host = at.host.trimEnd('.')
    if (host.isEmpty() || ':' in host || host.all { it.isDigit() || it == '.' }) return false
    val local = host == "localhost" || host.endsWith(".localhost")
    return at.scheme == "https" || (at.scheme == "http" && local)
}

/*
 * The two places passkeys show, each gated here: Sign in with a passkey on
 * the sign-in screen, and the Passkeys row in Settings › Account & devices.
 */

/**
 * Whether sign-in offers the server's page for a passkey: the server says
 * someone has one for this address, which only servers at
 * [PASSKEYS_API_LEVEL] can say, it has accounts to sign in to, and a browser
 * can use one at this address ([passkeysWorkAt]). Over plain http to a name
 * the server may still say so (someone has one at its https name), and the
 * page couldn't take it.
 */
fun offersPasskeys(server: Server?): Boolean =
    server != null && ServerFeatures(server.apiLevel).passkeys && server.passkeys && !server.setupRequired && passkeysWorkAt(server.baseUrl)

/** Settings › Account & devices' Passkeys row, which opens the server's own Account & devices page. */
enum class PasskeysRow {
    /** A server below [PASSKEYS_API_LEVEL], or with passkeys turned off: no row. */
    None,

    /** It opens the page, where passkeys are added and removed. */
    Opens,

    /** It says why passkeys don't work at this address, and can't be tapped. */
    Unusable,
}

/**
 * The Passkeys row for [server]: none until the server says passkeys are on
 * ([on], `GET /api/auth/status`'s `passkeysOn`; null until it has said), as
 * an admin can turn them off.
 */
fun passkeysRow(server: Server?, on: Boolean?): PasskeysRow = when {
    server == null || !ServerFeatures(server.apiLevel).passkeys || on != true -> PasskeysRow.None
    passkeysWorkAt(server.baseUrl) -> PasskeysRow.Opens
    else -> PasskeysRow.Unusable
}

/** The words the phone and the tablet use for passkeys, and their code panel's. */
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

    /** The code panel on a server that checks for a browser first, which the person didn't choose: "Approve this phone with a code instead." */
    fun codeBody(device: String) = "This server checks for a browser before a password sign-in, which the app can't show. Approve this $device with a code instead."

    const val GETTING_CODE = "Getting a code…"

    /** Under the code there: where to approve it, as "192.168.1.20:27587/link" ([displayAddress]). */
    fun openWhere(address: String, device: String) = "Open $address where you're signed in and enter the code. This $device signs in by itself."

    const val OPEN_LINK_PAGE = "Open the link page"

    /** Nothing on the device opens a web page. */
    fun noBrowser(address: String) = "No browser here opens it. Open $address where you're signed in."

    const val CODE_ACCEPTED = "Code accepted. Signing in…"
    const val CODE_RAN_OUT = "The code ran out."
    const val NO_CODE = "Couldn't get a code."
    const val TRY_AGAIN = "Try again"

    /** Settings › Account & devices' row, which opens the server's Account & devices page. */
    const val ROW = "Passkeys"
    const val ROW_LINE = "Add or remove them on the server’s page"
    /** What a tap on the row does, for TalkBack. */
    const val ROW_ACTION = "Open the server’s page"

    /** The row at an address passkeys don't work at, which can't be tapped. */
    const val ROW_UNUSABLE = "Passkeys work when this server is opened at an https:// address by name."
}
