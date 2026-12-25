package media.watchmy.client.model

/**
 * The words of the first screen, Connect to your server, which the phone,
 * the tablet and the TV share. Most people who meet it were given an
 * address, a user name and a password by whoever runs the server, so it asks
 * for the address, and only looks on this network when they choose to (or
 * when looking asks nothing of them). It uses no networking terms.
 */
object ConnectWords {
    const val TITLE = "Connect to your server"
    const val LINE = "Enter the address you were given by the person who runs it."

    /** The field's name, for TalkBack: on screen the title over it says what it is for. */
    const val ADDRESS = "Server address"
    const val EXAMPLE = "tv.example.net"
    const val CONNECT = "Connect"
    const val CONNECTING = "Connecting…"

    /** The button after [HOME_ONLY], where nothing about the address is likely to be mistyped. */
    const val TRY_AGAIN = "Try again"
    const val NOTHING_TYPED = "Enter the address first."

    /** Under the field while what is typed is a name with http:// before it ([needsHttpsNudge]). */
    const val USE_HTTPS = "Plain http sends your password unencrypted. Use https for a hostname."

    /** Nothing answered at a name. */
    const val NO_ANSWER = "No answer from that address"
    const val NO_ANSWER_BODY = "Check the spelling with the person who runs the server. It may also be switched off."

    /** Nothing answered at an address that only works beside the server ([isHomeOnlyAddress]). */
    const val HOME_ONLY = "That address only works at the server’s home"
    const val HOME_ONLY_BODY = "Numbers like 192.168 are for people on the same Wi-Fi as the server. Ask the person who runs it for the address that works from anywhere."

    /** Servers this device used before, under the field. */
    const val USED_BEFORE = "Used before"

    // On this network: a sheet on the phone and tablet, a screen on the TV.

    const val LOOK_INSTEAD = "Look on this network instead"
    const val ON_THIS_NETWORK = "On this network"
    const val LOOKING = "Looking for servers…"
    const val ONLY_THIS_WIFI = "Only servers on the Wi-Fi you’re using now appear here. For one somewhere else, close this and enter its address."
    const val NONE_FOUND = "No servers on this Wi-Fi"
    const val NONE_FOUND_BODY = "That’s normal if the server is in someone else’s home. Enter the address they gave you."
    const val ENTER_AN_ADDRESS = "Enter an address"
    const val LOOK_AGAIN = "Look again"

    /** Add a server, when every server here is one this device has. */
    const val NO_OTHERS_FOUND = "No other servers on this Wi-Fi"

    // Android 17, and Fire OS 16, ask before an app may look on the local network. It is asked there, and the first time with a line on why.

    const val LET_IT_LOOK = "Let WatchMyMedia look on your Wi-Fi"
    const val LET_IT_LOOK_BODY = "Android asks you to allow this. You don’t need it if you were given an address that works from anywhere."

    /** The same on a Fire TV, which nobody knows as Android. */
    const val LET_IT_LOOK_BODY_FIRE_TV = "Your Fire TV asks you to allow this. You don’t need it if you were given an address that works from anywhere."
    const val CONTINUE = "Continue"

    /** Told no: what that means, and the two ways on. The system can still ask again. */
    const val REFUSED = "WatchMyMedia can’t look on your Wi-Fi"
    const val REFUSED_BODY = "You chose not to allow it. Enter the address instead, or tap Continue to be asked again."

    /** The same on a TV, where a remote chooses. */
    const val TV_REFUSED_BODY = "You chose not to allow it. Enter the address instead, or choose Continue to be asked again."

    /** The system has stopped asking: only its settings can allow it. */
    const val ACCESS_OFF = "Local network access is off"
    const val ACCESS_OFF_BODY = "To look on your Wi-Fi, allow Nearby devices in the app’s settings. You don’t need it if you were given an address that works from anywhere."

    /** On a Fire TV, where nobody has checked that Open settings opens a page: the words say where to go by themselves, with no path to get wrong. */
    const val ACCESS_OFF_BODY_FIRE_TV = "To look on your Wi-Fi, allow nearby devices for WatchMyMedia in your Fire TV’s settings. You don’t need it if you were given an address that works from anywhere."
    const val OPEN_SETTINGS = "Open settings"

    // The sign-in that follows, on the phone and the tablet.

    fun signInTo(serverName: String): String = "Sign in to $serverName"
    const val SIGN_IN_LINE = "Use the username and password you were given."

    /** On a server that checks for a browser before a password sign-in, which an app can't show. */
    const val SIGN_IN_PAGE_LINE = "This server has you sign in on its own page. Use the username and password you were given."
    const val PAGE_SHOWS_CODE = "The page should show this code. If it does, approve it and you’re in."
    const val CONNECTED_TO = "Connected to"
    const val CHANGE = "Change"

    // A link to a server, which the phone and the tablet ask about before anything is sent to it: anyone can send one.

    /** With no one signed in. [address] as [ReadAddress.shown] has it: the server's name isn't known until it is asked. */
    fun connectTo(address: String): String = "Connect to $address?"
    const val LINK_LINE = "You opened a link to this server. Connect if you know who sent it."

    /** Signed in to another server, which stays as it is. */
    fun addServer(address: String): String = "Add $address?"
    fun linkLineAdding(currentServer: String): String =
        "You opened a link to this server. You stay signed in to $currentServer, and can switch between them in Servers."
    const val ADD_SERVER = "Add server"
    const val NOT_NOW = "Not now"

    // The TV's rows.

    const val TV_ENTER_ADDRESS = "Enter its address"
    const val TV_ENTER_ADDRESS_LINE = "Such as tv.example.net"
    const val TV_LOOK = "Look on this network"
    const val TV_LOOK_LINE = "If the server is in this home"
    const val TV_FOUND_LINE = "Pick your server, then sign in with your phone."
    const val TV_ADDRESS_INSTEAD = "Enter an address instead"
    const val TV_ADDRESS_INSTEAD_LINE = "For a server somewhere else"

    /** Beside the rows. The app's own keyboard types with the remote; a phone can only type into the TV's. */
    const val TV_PHONE = "Type on your phone"
    const val TV_PHONE_LINE = "Choose Use the TV’s keyboard, and the Google TV app on a phone can type here in place of the remote."
    const val TV_PHONE_LINE_FIRE_TV = "Choose Use the TV’s keyboard, and the Fire TV app on a phone can type here in place of the remote."
}

/** Why connecting to a server didn't work: [title] over [body], or [body] alone where a sentence says it all. */
data class ConnectProblem(
    val title: String?,
    val body: String,
    /** The system keeps the app from the local network, which is likely why, or may be: the screen offers to allow it. */
    val accessOff: Boolean = false,
)

/** A server used before: "Sam · last used 3 days ago", or that no one has signed in to it here. */
fun usedBeforeLine(server: SavedServer, now: Long): String =
    server.userName?.let { "$it · last used ${formatAgo(server.lastUsedAtMs, now)}" } ?: "Not signed in"

/** Local network access is off, and [label] (an address, or a server's name) is on the local network. */
fun localNetworkOff(label: String, device: String): String =
    "Couldn't reach ${label.trim()}. Local network access is off for WatchMyMedia, so this $device can't reach addresses on your network."
