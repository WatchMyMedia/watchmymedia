package media.watchmy.client.model

// What Search settings finds on the phone and the tablet: every group the
// menu shows, and on each group's page the settings and tasks people look
// for by name, with the page's own words. Rows made of data (a language, a
// device, a followed show), values, the choices inside a dialog and helper
// text are left out. The menu and the index read the same facts
// ([SettingsShown]), so search finds nothing the menu doesn't have.

/**
 * What Settings shows here, from the server and the person: which groups,
 * and which rows on their pages. The phone's overview and the tablet's list
 * are drawn from [groups]; [settingsIndex] follows the same facts.
 */
data class SettingsShown(
    val features: ServerFeatures,
    /** Downloads are allowed here, or some are held. */
    val downloads: Boolean = false,
    /** Downloads are held on this device: Remove all downloads is on their page. */
    val downloadsHeld: Boolean = false,
    /** Requests can be made: Your requests. */
    val requests: Boolean = false,
    /** The person has the Inbox. */
    val inbox: Boolean = false,
    /** An admin, signed in to a server: Server settings. */
    val serverSettings: Boolean = false,
    /** Playback has Live TV reminders. */
    val reminders: Boolean = false,
    /** Account & devices has the Passkeys row. */
    val passkeys: Boolean = false,
    /**
     * The person's AI state; the AI page is there while it is [AiStatus.shown].
     * It is Off on a server below [AI_API_LEVEL], which is never asked, so
     * the state alone decides, as on the TV.
     */
    val ai: AiState = AiState.Off,
) {
    fun has(group: SettingsGroup): Boolean = when (group) {
        SettingsGroup.Languages -> features.subtitlePreferences
        SettingsGroup.Downloads -> downloads
        SettingsGroup.HomeRows -> features.rows
        SettingsGroup.Notifications -> features.follows
        SettingsGroup.Ai -> ai != AiState.Off && ai != AiState.NoAccess
        SettingsGroup.Requests -> requests
        SettingsGroup.Inbox -> inbox
        SettingsGroup.ServerSettings -> serverSettings
        SettingsGroup.Playback, SettingsGroup.Account, SettingsGroup.About -> true
    }

    /** The groups the menu shows, in its order. */
    val groups: List<SettingsGroup> get() = SettingsGroup.entries.filter(::has)

    /** A group's name in the menu: Audio & subtitles is Subtitles on a server without audio languages. */
    fun title(group: SettingsGroup): String =
        if (group == SettingsGroup.Languages && !features.audioLanguages) "Subtitles" else group.title

    /** The sound settings, and Subtitle size kept with the account, are on the page. */
    val sound: Boolean get() = features.sound && features.audioLanguages
}

/**
 * The web app's Server tabs, by name, with each one's address under
 * `/settings`. They are other words for Server settings: an admin who types
 * one is offered Server settings, which then opens the web app on that tab.
 * Not the Inbox, which the app has itself.
 */
val WEB_SERVER_TABS: List<Pair<String, String>> = listOf(
    "General" to "general",
    "Libraries" to "libraries",
    "Lists" to "lists",
    "Live TV" to "live-tv",
    "Users" to "users",
    "Integrations" to "integrations",
    "Plex" to "plex",
    "Watch history" to "history",
    "Transcoding" to "transcoding",
    "Security" to "security",
    "Backups" to "backups",
)

/** The web app's tab a Server settings match was found by ([GroupHit.line]'s word), if any. */
fun webServerTab(hit: GroupHit): String? =
    hit.line?.text?.let { word -> WEB_SERVER_TABS.firstOrNull { it.first == word }?.second }

/** The line under Server settings found by a tab's name: "Libraries is in the web app". */
fun inTheWebApp(tab: String): String = "$tab is in the web app"

/** The field's name and its words before anything is typed. */
const val SEARCH_SETTINGS = "Search settings"

/** Nothing matches: "No settings match “parental”". */
fun noSettingsMatch(typed: String): String = "No settings match “${typed.trim()}”"

/** Under it: what search looks at, and words to try. */
const val NO_SETTINGS_MATCH_HELP = "Search looks at the names of settings and the headings they sit under. Try another word, such as subtitles or password."

/** Over Server settings when nothing matches, for admins: what they typed may be in the web app. */
const val SERVER_SETTING_POINTER = "Looking for a server setting?"

/** The Server settings row under [SERVER_SETTING_POINTER]. */
fun serverSettingsPointerLine(serverName: String): String =
    "Libraries, people, Live TV and the rest. Opens $serverName’s web app in your browser."

/** A match read with its place: "Subtitle size, in Audio & subtitles". */
fun matchSpoken(name: String, group: String): String = "$name, in $group"

/** Other words for the sound settings. */
private val SOUND_WORDS = listOf("loud", "night", "volume", "dialogue")

/** Other words for a whole group, for when what is typed is what the group is about. */
private fun groupWords(group: SettingsGroup): List<String> = when (group) {
    SettingsGroup.Languages -> listOf("captions", "CC", "language", "dub")
    SettingsGroup.Downloads -> listOf("offline")
    SettingsGroup.HomeRows -> listOf("edit Home")
    SettingsGroup.Notifications -> listOf("alerts", "follow")
    SettingsGroup.Ai -> listOf("API key", "Anthropic", "OpenAI", "Gemini", "Claude", "model")
    SettingsGroup.Requests -> listOf("Seerr", "ask for")
    SettingsGroup.About -> listOf("version", "update")
    SettingsGroup.Inbox -> listOf("approve", "problems", "reports")
    SettingsGroup.ServerSettings -> WEB_SERVER_TABS.map { it.first }
    else -> emptyList()
}

/**
 * The settings and tasks on [group]'s page that are there, as the page names
 * them: [tablet] is the page beside the list (its skip rows are "Skip intro"
 * and it has no Server heading), [device] the page's word for this device
 * ("phone", "tablet"). Each id is where the page opens.
 */
fun settingsEntries(group: SettingsGroup, shown: SettingsShown, tablet: Boolean, device: String): List<SearchItem> {
    val here = onThisDevice(device)
    return when (group) {
        SettingsGroup.Playback -> buildList {
            add(SearchItem(SettingsAnchor.QUALITY, "Default quality", here, listOf("4K", "1080p", "resolution", "bitrate", "data")))
            add(SearchItem(SettingsAnchor.MOBILE_QUALITY, "On mobile data", here, listOf("cellular", "wifi")))
            add(SearchItem(SettingsAnchor.AUTOPLAY, "Autoplay next episode", ON_EVERY_DEVICE, listOf("binge", "Play the next episode by itself")))
            SKIP_KINDS.forEach { kind ->
                add(
                    if (tablet) SearchItem(SettingsAnchor.skip(kind), kind.skipRowLabel, ON_EVERY_DEVICE)
                    else SearchItem(SettingsAnchor.skip(kind), kind.settingsLabel, "Skipping"),
                )
            }
            if (shown.reminders) {
                add(SearchItem(SettingsAnchor.REMINDER_TIME, "Reminder time", LIVE_TV_REMINDERS, listOf("Remind me")))
                add(SearchItem(SettingsAnchor.REMINDER_NOTIFICATIONS, "Notifications", LIVE_TV_REMINDERS))
            }
        }
        SettingsGroup.Languages -> buildList {
            if (shown.features.audioLanguages) add(SearchItem(SettingsAnchor.AUDIO_LANGUAGES, "Audio languages", words = listOf("dub")))
            if (shown.sound) {
                add(SearchItem(SettingsAnchor.BOOST_DIALOGUE, SoundSetting.DialogueBoost.label, SOUND_HEADING, SOUND_WORDS))
                add(SearchItem(SettingsAnchor.REDUCE_LOUD_SOUNDS, SoundSetting.ReduceLoudSounds.label, SOUND_HEADING, SOUND_WORDS))
            }
            add(SearchItem(SettingsAnchor.START_SUBTITLES, "When a video starts", "Start subtitles", listOf("captions", "CC", "forced")))
            add(SearchItem(SettingsAnchor.SUBTITLE_LANGUAGES, "Subtitle languages", words = listOf("captions", "CC")))
            if (shown.sound) add(SearchItem(SettingsAnchor.SUBTITLE_SIZE, "Subtitle size", words = listOf("captions", "CC", "text size", "font")))
            add(SearchItem(SettingsAnchor.AUTOMATIC_SUBTITLES, "Automatic download", "Online subtitles", listOf("OpenSubtitles", "subtitle download")))
        }
        SettingsGroup.Downloads -> buildList {
            add(SearchItem(SettingsAnchor.DOWNLOAD_QUALITY, "Quality", here, listOf("download quality")))
            add(SearchItem(SettingsAnchor.WIFI_ONLY, "Wi-Fi only", here, listOf("wifi", "cellular", "mobile data")))
            add(SearchItem(SettingsAnchor.SPACE_USED, "Space used", here, listOf("storage")))
            if (shown.downloadsHeld) add(SearchItem(SettingsAnchor.REMOVE_DOWNLOADS, "Remove all downloads…", words = listOf("delete")))
        }
        SettingsGroup.Notifications -> listOf(
            SearchItem(SettingsAnchor.NEW_EPISODES, NEW_EPISODES_SWITCH, here, listOf("alerts", "push")),
            SearchItem(SettingsAnchor.NEW_EPISODES_NOTIFICATIONS, "Notifications", here),
            SearchItem(SettingsAnchor.FOLLOWING, SHOWS_YOU_FOLLOW),
        )
        SettingsGroup.Account -> buildList {
            add(SearchItem(SettingsAnchor.PASSWORD, "Change password"))
            if (shown.passkeys) add(SearchItem(SettingsAnchor.PASSKEYS, PasskeyWords.ROW))
            add(SearchItem(SettingsAnchor.DEVICE_NAME, "Device name", "This $device", listOf("rename")))
            add(SearchItem(SettingsAnchor.DEVICES, "Signed-in devices", words = listOf("sessions")))
            add(SearchItem(SettingsAnchor.LINK_TV, "Link a TV", "Signed-in devices", listOf("QR", "pair", "code")))
            add(SearchItem(SettingsAnchor.SERVERS, SERVERS, if (tablet) null else "Server", listOf("switch server", "add a server")))
            add(SearchItem(SettingsAnchor.SIGN_OUT, "Sign out of this $device…", words = listOf("log out", "logout")))
        }
        SettingsGroup.Ai -> buildList {
            when (shown.ai) {
                AiState.Own, AiState.Failing -> {
                    add(SearchItem(SettingsAnchor.AI_KEY, AI_REPLACE_KEY, AI_YOUR_KEY, listOf("API key")))
                    add(SearchItem(SettingsAnchor.AI_MODEL, AI_CHANGE_MODEL, AI_YOUR_KEY))
                    add(SearchItem(SettingsAnchor.AI_REMOVE, "$AI_REMOVE_KEY…", AI_YOUR_KEY, listOf("delete")))
                }
                AiState.Server -> add(SearchItem(SettingsAnchor.AI_ADD_KEY, AI_USE_OWN_KEY, words = listOf("API key", "add a key")))
                AiState.NoKey -> add(SearchItem(SettingsAnchor.AI_ADD_KEY, AI_ADD_KEY, words = listOf("API key")))
                else -> {}
            }
            if (shown.ai == AiState.Own || shown.ai == AiState.Server || shown.ai == AiState.Failing) {
                AI_SWITCHES.forEach { (feature, name) -> add(SearchItem(SettingsAnchor.aiSwitch(feature), name, AI_WHAT_YOU_CAN_USE)) }
            }
        }
        SettingsGroup.About -> listOf(
            SearchItem(SettingsAnchor.PRIVACY, "Privacy policy"),
            SearchItem(SettingsAnchor.DIAGNOSTICS, "Copy diagnostics", words = listOf("bug report", "logs")),
            SearchItem(SettingsAnchor.LICENCES, "Open-source licenses", words = listOf("licences")),
        )
        // Their rows open screens of their own, or the web app.
        SettingsGroup.HomeRows, SettingsGroup.Requests, SettingsGroup.Inbox, SettingsGroup.ServerSettings -> emptyList()
    }
}

/**
 * Search settings' index for the phone or the tablet ([tablet]): a group per
 * row in the menu, in its order, each with the settings on its page. Each
 * group's id is its [SettingsGroup]'s name.
 */
fun settingsIndex(shown: SettingsShown, tablet: Boolean, device: String): List<SearchGroup> =
    shown.groups.map { group ->
        SearchGroup(group.name, shown.title(group), groupWords(group), settingsEntries(group, shown, tablet, device))
    }

/** The group a match's id names. */
fun settingsGroupOf(id: String): SettingsGroup? = SettingsGroup.entries.firstOrNull { it.name == id }

/** Where a match opens on its page: the setting's row, or the task's button. */
object SettingsAnchor {
    const val QUALITY = "quality"
    const val MOBILE_QUALITY = "mobile-quality"
    const val AUTOPLAY = "autoplay"
    fun skip(kind: SegmentKind) = "skip-" + kind.name.lowercase()
    const val REMINDER_TIME = "reminder-time"
    const val REMINDER_NOTIFICATIONS = "reminder-notifications"
    const val AUDIO_LANGUAGES = "audio-languages"
    const val BOOST_DIALOGUE = "boost-dialogue"
    const val REDUCE_LOUD_SOUNDS = "reduce-loud-sounds"
    const val START_SUBTITLES = "start-subtitles"
    const val SUBTITLE_LANGUAGES = "subtitle-languages"
    const val SUBTITLE_SIZE = "subtitle-size"
    const val AUTOMATIC_SUBTITLES = "automatic-download"
    const val DOWNLOAD_QUALITY = "download-quality"
    const val WIFI_ONLY = "wifi-only"
    const val SPACE_USED = "space-used"
    const val REMOVE_DOWNLOADS = "remove-downloads"
    const val NEW_EPISODES = "new-episodes"
    const val NEW_EPISODES_NOTIFICATIONS = "new-episodes-notifications"
    const val FOLLOWING = "shows-you-follow"
    const val PASSWORD = "password"
    const val PASSKEYS = "passkeys"
    const val DEVICE_NAME = "device-name"
    const val DEVICES = "devices"
    const val LINK_TV = "link-tv"
    const val SERVERS = "servers"
    const val SIGN_OUT = "sign-out"
    const val AI_KEY = "ai-key"
    const val AI_MODEL = "ai-model"
    const val AI_REMOVE = "ai-remove"
    const val AI_ADD_KEY = "ai-add-key"
    fun aiSwitch(feature: AiFeature) = "ai-" + feature.wire
    const val PRIVACY = "privacy"
    const val DIAGNOSTICS = "diagnostics"
    const val LICENCES = "licences"
}

/** Playback's heading over Reminder time. */
const val LIVE_TV_REMINDERS = "Live TV reminders"

/** Settings › AI's headings and buttons, as its page and Search settings say them. */
const val AI_YOUR_KEY = "Your key"
const val AI_REPLACE_KEY = "Replace key"
const val AI_REMOVE_KEY = "Remove key"
const val AI_CHANGE_MODEL = "Change model"
const val AI_ADD_KEY = "Add your key"
const val AI_USE_OWN_KEY = "Use your own key instead"
const val AI_WHAT_YOU_CAN_USE = "What you can use"
const val AI_WHO_SEES_KEY = "Who can see your key"
const val AI_CHECK_AGAIN = "Check it again"

/** The person's switches as the page lists them, in its order. */
val AI_SWITCHES: List<Pair<AiFeature, String>> = listOf(AiFeature.Scene, AiFeature.Recap, AiFeature.Ask, AiFeature.Tonight).map { it to aiFeatureName(it.wire) }
