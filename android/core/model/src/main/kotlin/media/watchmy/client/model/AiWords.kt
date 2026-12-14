package media.watchmy.client.model

import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZonedDateTime
import java.time.format.TextStyle
import java.util.Locale

// The words of the AI features, as the web app says them, so every app
// reads alike. What a feature sends and never sends, a failure's detail and
// every answer are the server's words; these are the words around them.

/** A feature's name, as Settings lists it. */
fun aiFeatureName(feature: String): String = when (AiFeature.of(feature)) {
    AiFeature.Match -> "Fix matches"
    AiFeature.Explain -> "Why a play stuttered"
    AiFeature.Ask -> "Ask the library"
    AiFeature.Recap -> "Recap"
    AiFeature.Scene -> "Questions while you watch"
    AiFeature.Tonight -> "Tonight"
    null -> feature
}

/** Where a feature is, as a TV's Settings › AI says it before what it sends. */
fun aiFeatureWhere(feature: String): String? = when (AiFeature.of(feature)) {
    AiFeature.Scene -> "At the top of the player."
    AiFeature.Recap -> "On a show’s page."
    AiFeature.Ask -> "In search."
    AiFeature.Tonight -> "A row on Home."
    else -> null
}

/** The person's switches in the order the boards draw them; features this app doesn't offer left out. */
fun aiSwitchOrder(switches: List<AiSwitch>): List<AiSwitch> {
    val order = listOf(AiFeature.Scene, AiFeature.Recap, AiFeature.Ask, AiFeature.Tonight).map { it.wire }
    return switches.filter { it.feature in order }.sortedBy { order.indexOf(it.feature) }
}

/** "Sends one picture, the subtitles so far and the cast. Never anything about you." */
fun aiSendsLine(sends: String, notSent: String?): String {
    val s = sends.trim().removeSuffix(".")
    val n = notSent?.trim()?.removeSuffix(".")?.takeIf { it.isNotEmpty() }
    return "Sends $s." + (n?.let { " Never $it." } ?: "")
}

/** Tonight's line on a TV's Settings: it starts off. */
const val AI_TONIGHT_STARTS_OFF = "Off until you turn it on."

/** The provider by name, for "Anthropic didn’t answer". */
fun aiProviderWords(name: String?): String = name?.takeIf { it.isNotBlank() } ?: "The AI service"

/** The provider's name for a key, from its code when the server sends none. */
fun aiProviderName(code: String?, name: String? = null): String {
    if (!name.isNullOrBlank()) return name
    return when (code) {
        "anthropic" -> "Anthropic"
        "openai" -> "OpenAI"
        "google" -> "Google"
        "compatible" -> "your own model"
        null, "" -> "the provider"
        else -> code
    }
}

fun aiCapital(s: String): String = s.replaceFirstChar { it.uppercaseChar() }

/** The server's words as a sentence: a capital first and a full stop last. */
fun aiSentence(s: String): String {
    val t = aiCapital(s.trim())
    return if (t.isEmpty() || t.last() in ".!?…") t else "$t."
}

private fun zoned(ms: Long, zone: ZoneId): ZonedDateTime = Instant.ofEpochMilli(ms).atZone(zone)

/** "1 January". */
fun aiDayWords(ms: Long, zone: ZoneId = ZoneId.systemDefault()): String {
    val d = zoned(ms, zone)
    return "${d.dayOfMonth} ${d.month.getDisplayName(TextStyle.FULL, Locale.ENGLISH)}"
}

/** "December". */
fun aiMonthWords(ms: Long, zone: ZoneId = ZoneId.systemDefault()): String =
    zoned(ms, zone).month.getDisplayName(TextStyle.FULL, Locale.ENGLISH)

/** "8:12 PM". */
fun aiClockWords(ms: Long, zone: ZoneId = ZoneId.systemDefault()): String {
    val d = zoned(ms, zone)
    val h = d.hour
    return "${if (h % 12 == 0) 12 else h % 12}:${d.minute.toString().padStart(2, '0')} ${if (h < 12) "AM" else "PM"}"
}

/** "today", "yesterday" or "on 2 December". */
fun aiDayOrDate(ms: Long, nowMs: Long, zone: ZoneId = ZoneId.systemDefault()): String {
    val at = zoned(ms, zone).toLocalDate()
    val today = zoned(nowMs, zone).toLocalDate()
    return when (at) {
        today -> "today"
        today.minusDays(1) -> "yesterday"
        else -> "on ${aiDayWords(ms, zone)}"
    }
}

/** "this morning", "this afternoon", "this evening", "yesterday" or "on 2 December". */
fun aiPartOfDay(ms: Long, nowMs: Long, zone: ZoneId = ZoneId.systemDefault()): String {
    val at = zoned(ms, zone)
    val today = zoned(nowMs, zone).toLocalDate()
    return when (at.toLocalDate()) {
        today -> if (at.hour < 12) "this morning" else if (at.hour < 18) "this afternoon" else "this evening"
        today.minusDays(1) -> "yesterday"
        else -> "on ${aiDayWords(ms, zone)}"
    }
}

/** Where a failure is drawn, which words its cause takes. */
enum class AiFailureWhere { Answer, Recap, Ask, Tonight }

/**
 * What went wrong, in one sentence: the provider by name, whose key and
 * until when. A provider's failure is the server's own words; one this app
 * doesn't know is too, or a general line.
 */
fun aiFailureCause(f: AiFailure, where: AiFailureWhere, zone: ZoneId = ZoneId.systemDefault()): String {
    val p = aiCapital(aiProviderWords(f.providerName))
    return when (f.reason) {
        "provider" -> f.detail?.takeIf { it.isNotBlank() }?.let(::aiSentence) ?: when (where) {
            AiFailureWhere.Answer -> "$p didn’t reply in time."
            AiFailureWhere.Ask -> "$p didn’t answer in time."
            else -> "$p didn’t answer."
        }
        "key-refused" -> if (f.own == true) "$p refused your key." else "$p refused the key in use."
        "declined" -> "$p declined to answer this."
        "limit" -> when {
            f.own == false && f.untilMs != null -> "The server’s key has reached its limit until ${aiDayWords(f.untilMs, zone)}."
            f.untilMs != null -> "Answers are paused until ${aiDayWords(f.untilMs, zone)}."
            else -> "The key’s limit has been reached."
        }
        else -> f.detail?.takeIf { it.isNotBlank() }?.let(::aiSentence) ?: "It didn’t work."
    }
}

// --- Settings › AI ---

/** The pill beside the page's title. */
fun aiPill(state: AiState): String = when (state) {
    AiState.Own -> "Your key"
    AiState.Failing -> "Your key isn’t working"
    AiState.Server -> "The server’s key"
    AiState.NoKey -> "Not set up"
    AiState.NoAccess -> "Off for you"
    AiState.Off -> "Off on this server"
}

private fun adminOr(admin: String?, lower: Boolean = false): String =
    admin?.takeIf { it.isNotBlank() } ?: if (lower) "this server’s admin" else "This server’s admin"

/** The line under the page's title. [serverName] is the server in use. */
fun aiLede(my: MyAi, serverName: String?, nowMs: Long, zone: ZoneId = ZoneId.systemDefault()): String {
    val p = aiProviderName(my.ownKey?.provider, my.ownKey?.providerName)
    val on = serverName?.takeIf { it.isNotBlank() } ?: "this server"
    return when (my.status.state) {
        AiState.Own -> "The AI features use your own $p key on $on, on every device you sign in on."
        AiState.Failing -> "The AI features use your own $p key on $on. It stopped working " +
            (my.ownKey?.refusedAtMs?.let { aiDayOrDate(it, nowMs, zone) } ?: "recently") + "."
        AiState.Server -> "The AI features work for you on this server’s key. Add a key of your own and yours is used instead."
        AiState.NoKey -> "AI features are on for this server. ${adminOr(my.status.admin)} hasn’t shared the server’s key with you, so they need a key of your own."
        else -> AI_ABOUT
    }
}

/** Settings' line for AI under its name: whose key is in use, or what it needs; null while it isn't shown. */
fun aiSettingsLine(state: AiState): String? = when (state) {
    AiState.Own -> "On · your own key"
    AiState.Server -> "On · the server’s key"
    AiState.Failing -> "Your key isn’t working"
    AiState.NoKey -> "Needs a key of your own"
    AiState.Off, AiState.NoAccess -> null
}

/** A TV's line under AI's title: who it is on for, on whose key. */
fun aiTvLede(my: MyAi, nowMs: Long, zone: ZoneId = ZoneId.systemDefault()): String {
    val p = aiProviderName(my.ownKey?.provider ?: my.status.key?.providerName, my.ownKey?.providerName ?: my.status.key?.providerName)
    return when (my.status.state) {
        AiState.Own -> "On for you, using your own $p key. The same on every device you sign in on."
        AiState.Server -> "On for you, on this server’s key. The same on every device you sign in on."
        AiState.Failing -> aiFailingBanner(my.ownKey, nowMs, zone).let { (t, b) -> "$t. $b" }
        else -> aiLede(my, null, nowMs, zone)
    }
}

const val AI_ABOUT = "Questions about what you are watching, recaps and search in plain words, answered by an AI service of your choosing."

/** The banner while the person's own key is refused. */
fun aiFailingBanner(key: AiOwnKey?, nowMs: Long, zone: ZoneId = ZoneId.systemDefault()): Pair<String, String> {
    val p = aiProviderName(key?.provider, key?.providerName)
    val whenWords = key?.refusedAtMs?.let { " " + aiPartOfDay(it, nowMs, zone) } ?: ""
    return "$p refused your key$whenWords" to
        "The AI features are off for you until it works. The server’s key is not used in its place, and nothing else changed. " +
        "A key is refused when it was deleted at $p or has run out of credit."
}

/** "Anthropic · Claude Opus 5.5". */
fun aiKeyTitle(key: AiOwnKey): String = "${aiCapital(aiProviderName(key.provider, key.providerName))} · ${key.modelName}"

/** "Ends in ••••7Q2f · last used today", or when it was refused. */
fun aiKeyLine(key: AiOwnKey, nowMs: Long, zone: ZoneId = ZoneId.systemDefault()): String {
    val parts = mutableListOf<String>()
    if (key.last4.isNotBlank()) parts += "Ends in ••••${key.last4}"
    parts += when {
        key.refused && key.refusedAtMs != null -> "refused ${aiDayOrDate(key.refusedAtMs, nowMs, zone)}"
        key.lastUsedAtMs != null -> "last used ${aiDayOrDate(key.lastUsedAtMs, nowMs, zone)}"
        else -> "not used yet"
    }
    return aiCapital(parts.joinToString(" · "))
}

/** The provider's initial, drawn as the key's badge. */
fun aiKeyBadge(providerName: String): String = providerName.take(1).uppercase()

/** "This server’s key · Robin pays for it". */
fun aiServerKeyTitle(admin: String?): String = "This server’s key · ${adminOr(admin)} pays for it"

/** "Your share this month: 18% used. At 100% the features pause for you until 1 January." */
fun aiShareLine(share: AiShare, zone: ZoneId = ZoneId.systemDefault()): String =
    "Your share this month: ${share.usedPercent}% used. At 100% the features pause for you until ${aiDayWords(share.untilMs, zone)}."

fun aiOwnKeyInstead(admin: String?): String =
    "With your own key, your questions are paid for by you, have no share to run out, and ${adminOr(admin, lower = true)} no longer sees how much you use."

/** "Who can see your key", as the phone's page says it. */
fun aiWhoSeesYourKey(admin: String?): String {
    val name = admin?.takeIf { it.isNotBlank() }
    return if (name != null) "Nobody, once it is saved: not $name, and not you. $name sees only that you use your own key."
    else "Nobody, once it is saved: not this server’s admin, and not you. The admin sees only that you use your own key."
}

/** The none state's next step. */
const val AI_ADD_KEY_STEP = "About two minutes. You need an API key from Anthropic, OpenAI or Google, which is separate from a chat subscription. You pay them for what you use."

/** What a key turns on, for a person who has none yet: each feature and where it is. */
val AI_WHAT_A_KEY_TURNS_ON: List<Pair<String, String>> = listOf(
    "Ask the library" to "In search: “short comedies from the 90s I haven’t seen”.",
    "Recap" to "On a show’s page: the story so far, up to the episode you reached.",
    "Questions while you watch" to "At the top of the player: who is in this scene, what just happened, what you missed.",
    "Tonight" to "A row on Home with a reason for each pick. Off until you turn it on.",
)

/** Under the switches. */
const val AI_SWITCHES_NOTE = "A switch saves at once and applies on every device you are signed in on."

/** A TV's note: where a key is added. */
const val AI_TV_ADD_KEY_TITLE = "Add, replace or remove a key on the web or your phone"
const val AI_TV_ADD_KEY_BODY = "Open Settings › AI in the phone app, or Settings › You › AI on the web. A key is long, and is never typed or shown on a TV."

/** Remove your key: the dialog's words. */
data class AiRemoveWords(val title: String, val lede: String, val deleted: String, val changes: String, val stays: String, val untouched: String)

fun aiRemoveWords(key: AiOwnKey, serverKey: Boolean, admin: String?, serverName: String?): AiRemoveWords {
    val p = aiProviderName(key.provider, key.providerName)
    return AiRemoveWords(
        title = "Remove your $p key?",
        lede = "The key ${if (key.last4.isNotBlank()) "ending in ••••${key.last4} " else ""}is deleted from ${serverName?.takeIf { it.isNotBlank() } ?: "this server"} at once, on every device.",
        deleted = "the key, from this server. It can’t be brought back here; you would paste it again.",
        changes = if (serverKey) "your questions go back to the server’s key, which ${adminOr(admin, lower = true)} lets you use, within your share of it."
        else "the AI features are off for you until you add a key again.",
        stays = "recaps already made, your Tonight picks, and this month’s use totals.",
        untouched = "the key itself at $p. Delete it there too if nothing else uses it.",
    )
}

const val AI_REMOVE_FAILED_TITLE = "Couldn’t remove your key"
const val AI_REMOVE_FAILED_BODY = "It is still on this server and still in use. Try again."

/** Why a key wasn't taken, from a check's problem: title, words and the retry, if any. */
data class AiKeyProblem(val title: String, val body: String, val retry: String? = null)

fun aiKeyProblem(check: AiKeyCheck, serverName: String?, admin: String?): AiKeyProblem {
    val p = aiProviderName(check.provider, check.providerName)
    return when (check.problem) {
        "refused" -> AiKeyProblem("$p refused this key", "Nothing was saved. It may have been deleted there, or copied with a character missing. Paste it again, or make a new one.")
        "no-credit" -> AiKeyProblem(
            "This key has no credit",
            "Nothing was saved. $p accepts the key but won’t answer until credit is added to its account. Add some there, then check again.",
            "Check again",
        )
        "unreachable" -> AiKeyProblem(
            "Couldn’t reach $p from this server",
            "Nothing was saved. ${serverName?.takeIf { it.isNotBlank() } ?: "The server"} needs the internet for this. Try again in a minute, or ask ${adminOr(admin, lower = true)} whether the server is offline.",
            "Try again",
        )
        else -> AiKeyProblem(
            "Couldn’t check this key",
            check.detail?.takeIf { it.isNotBlank() }?.let { "Nothing was saved. ${aiSentence(it)}" } ?: "Nothing was saved. Try again.",
            "Try again",
        )
    }
}

/** Add your key, step 1's line under the field. */
const val AI_KEY_FIELD_NOTE = "Paste it whole. No page shows it again once it is saved."
const val AI_KEY_BILLING = "A key is billed by use and is separate from a chat subscription. Set a spending limit at the provider: it is the only hard stop."
const val AI_NOTHING_SAVED_YET = "Nothing is saved yet."

/** "Step 1 of 3 · Key · next: Model". */
fun aiAddKeyStep(step: Int): String = when (step) {
    1 -> "Step 1 of 3 · Key · next: Model"
    2 -> "Step 2 of 3 · Model · next: Saved"
    else -> "Step 3 of 3 · Saved"
}

/** What a model can do, as a line: "Reads pictures · Fills in forms". */
fun aiModelCan(model: AiModel): String = listOfNotNull(
    if (model.pictures) "Reads pictures" else "Reads no pictures",
    if (model.forms) "Fills in forms" else null,
).joinToString(" · ")

/** Add your key, step 2's "Turns on". */
fun aiTurnsOn(switches: List<AiSwitch>): String {
    val names = listOf(AiFeature.Ask, AiFeature.Recap, AiFeature.Scene)
        .filter { f -> switches.firstOrNull { it.feature == f.wire }?.on ?: true }
        .map { aiFeatureName(it.wire) }
    val tonight = switches.firstOrNull { it.feature == AiFeature.Tonight.wire }?.on == true
    val first = if (names.isEmpty()) "Nothing until you turn a feature on." else nameList(names) + "."
    return first + if (tonight) " Tonight stays on." else " Tonight stays off until you turn it on."
}

/** "you", "you and Jordan", "Alex, Sam and Jordan". */
fun nameList(names: List<String>): String = when (names.size) {
    0 -> ""
    1 -> names[0]
    else -> names.dropLast(1).joinToString(", ") + " and " + names.last()
}

const val AI_SAVE_FAILED_TITLE = "Couldn’t save your key"
const val AI_SAVE_FAILED_BODY = "Nothing changed: the key in use for you is the same. Your choices are kept on this step."

/** Add your key, saved: the heading, and what changed. */
fun aiSavedTitle(providerName: String): String = "Your $providerName key is in use"

fun aiSavedLede(serverName: String?): String =
    "AI features are on for you on every device signed in to ${serverName?.takeIf { it.isNotBlank() } ?: "this server"}. There is nothing to enter on a TV."

fun aiSavedChanged(modelName: String, switches: List<AiSwitch>, admin: String?): List<String> = listOf(
    "Your questions now use your key and $modelName. The server’s key is no longer used for you.",
    aiTurnsOn(switches),
    "${adminOr(admin)} can see that you use your own key, and nothing more about it.",
)

fun aiSavedNext(providerName: String): List<String> = listOf(
    "Your other apps pick this up by themselves the next time they open.",
    "Set a spending limit at $providerName if you haven’t. It is the only hard stop.",
    "Try it: play something and look at the top of the player, or type a question into search.",
)

// --- Ask the library ---

/** Words before search offers Ask: a question, not a title's first word. */
const val ASK_MIN_WORDS = 3

fun offersAsk(typed: String): Boolean = typed.trim().split(Regex("\\s+")).count { it.isNotEmpty() } >= ASK_MIN_WORDS

/** The Ask row's words: "Ask: short comedies…" and where they go. */
fun askRowTitle(typed: String): String = "Ask: ${typed.trim()}"

fun askRowNote(provider: String?): String = "From your library. Sends these words to ${aiProviderWords(provider)}."

/** The TV's Ask row says it a little differently. */
fun askRowNoteTv(provider: String?): String = "Answered from your library. Sends these words to ${aiProviderWords(provider)}."

const val ASK_SEARCH_TITLES = "Search titles for these words"
const val ASK_TYPING_SENDS_NOTHING = "Typing sends nothing. Only Ask does."

private val REMOVABLE_PARTS = setOf("kind", "genres", "years", "length", "contentRatings", "people", "watched", "sort", "titles")

/** A chip whose part this app doesn't know stays, with no way to take it off. */
fun canRemovePart(part: String): Boolean = part in REMOVABLE_PARTS

/** [filter] with one part cleared, to send to [AiRepository.filter]. */
fun AskFilter.without(part: String): AskFilter = when (part) {
    "kind" -> copy(kind = null)
    "genres" -> copy(genres = emptyList())
    "years" -> copy(yearFrom = null, yearTo = null)
    "length" -> copy(runtimeMin = null, runtimeMax = null)
    "contentRatings" -> copy(contentRatings = emptyList())
    "people" -> copy(people = emptyList())
    "watched" -> copy(watched = null)
    "sort" -> copy(sort = null, order = null)
    "titles" -> copy(titles = emptyList())
    else -> this
}

/** "movie", "show" or "title", and their plurals. */
fun askKindNoun(kind: String?, n: Int): String {
    val one = when (kind) {
        "movie" -> "movie"
        "show" -> "show"
        else -> "title"
    }
    return if (n == 1) one else "${one}s"
}

/** The order the titles are in: "highest score first". */
fun askSortWords(filter: AskFilter?): String {
    val sort = filter?.sort ?: "rating"
    val (usual, reverse) = when (sort) {
        "year" -> "newest first" to "oldest first"
        "added" -> "added most recently first" to "added longest ago first"
        "runtime" -> "longest first" to "shortest first"
        "title" -> "A to Z" to "Z to A"
        else -> "highest score first" to "lowest score first"
    }
    val ascending = filter?.order == "asc"
    return if (sort == "title") (if (ascending || filter?.order == null) usual else reverse) else if (ascending) reverse else usual
}

/** "7 movies · highest score first", over the titles. */
fun askResultsNote(a: AskAnswer): String {
    val shown = if (a.items.size < a.total) " · the first ${a.items.size}" else ""
    return "${formatCount(a.total)} ${askKindNoun(a.filter?.kind, a.total)} · ${askSortWords(a.filter)}$shown"
}

const val ASK_IN_LIBRARY = "In your library"
const val ASK_NOT_IN_LIBRARY = "Not in your library"
const val ASK_NOT_IN_LIBRARY_NOTE = "a title your words seem to mean"
const val ASK_READ_AS = "Read as"
const val ASK_MADE_BY = "AI turned your words into these filters."
const val ASK_MADE_BY_PHONE = "The titles come from your library. Tap a filter to take it off."
const val ASK_MADE_BY_TV = "The titles come from your library. Move up to a filter and press OK to take it off."

/** A chip read aloud, and its Remove: "Remove: Genre Comedy". */
fun askPartWords(p: AskPart): String = listOf(p.label, p.value).filter { it.isNotBlank() }.joinToString(" ")

private val COUNT_WORDS = listOf("", "one", "both", "all three", "all four", "all five", "all six", "all seven", "all eight")

/** Nothing fits: the heading, the sentence naming what would, and an offer for each. */
data class AskNothing(val title: String, val body: String, val offers: List<Pair<String, String>>)

fun askNothing(a: AskAnswer): AskNothing {
    val n = a.parts.size
    val all = if (n <= 1) "it" else COUNT_WORDS.getOrNull(n) ?: "all $n"
    fun named(part: String): String {
        val p = a.parts.firstOrNull { it.part == part } ?: return "that part"
        return if (p.label.isNotBlank()) "the ${p.label.lowercase()}" else "“${p.value}”"
    }
    val clauses = a.widen.mapIndexed { i, w ->
        "${if (i == 0) "Without" else "without"} ${named(w.part)} there ${if (w.total == 1) "is" else "are"} ${formatCount(w.total)} ${askKindNoun(a.filter?.kind, w.total)}"
    }
    val body = when {
        clauses.isEmpty() -> "Nothing comes back with one filter off either. Ask in other words, or take filters off above."
        clauses.size == 1 -> clauses[0] + ". Take a filter off above to see them."
        else -> clauses.dropLast(1).joinToString(", ") + ", and " + clauses.last() + ". Take a filter off above to see them."
    }
    return AskNothing(
        "Nothing in your library fits $all",
        body,
        a.widen.map { it.part to "${it.label} · ${formatCount(it.total)} ${askKindNoun(a.filter?.kind, it.total)}" },
    )
}

/** Couldn't turn the question into a search: why, and what the titles below are. */
fun askUnclear(failure: AiFailure?): Pair<String, String> {
    val why = failure?.let { aiFailureCause(it, AiFailureWhere.Ask).removeSuffix(".") } ?: "It couldn’t tell what to look for"
    return "Couldn’t turn that into a search" to "$why, so these are plain title matches for your words. Nothing else changed."
}

const val ASK_AGAIN = "Ask again"

/** While the words are read as a search, as every app says it. */
const val ASK_READING = "Reading your question…"

// --- Recap ---

/** Two weeks since the person last watched: the button stands out, and the page says how long it has been. */
const val RECAP_STANDS_OUT_DAYS = 14

private const val DAY_MS = 24 * 60 * 60 * 1000L

fun recapStandsOut(r: ShowRecap?, nowMs: Long): Boolean {
    val at = r?.lastWatchedAtMs ?: return false
    return r.upTo != null && nowMs - at >= RECAP_STANDS_OUT_DAYS * DAY_MS
}

/** "you last watched 3 weeks ago", once the button stands out. */
fun recapLastWatched(r: ShowRecap?, nowMs: Long): String? {
    if (!recapStandsOut(r, nowMs)) return null
    val days = ((nowMs - r!!.lastWatchedAtMs!!) / DAY_MS).toInt()
    val ago = when {
        days >= 365 -> "over a year ago"
        days >= 60 -> "${days / 30} months ago"
        else -> "${days / 7} weeks ago"
    }
    return "you last watched $ago"
}

const val RECAP_STORY_SO_FAR = "The story so far"

/** "up to Season 3, Episode 6". */
fun recapUpTo(upTo: RecapEpisode?): String = upTo?.let { "up to Season ${it.season}, Episode ${it.episode}" } ?: ""

/** "Last time · Slack Water". */
fun recapLastTimeHeading(upTo: RecapEpisode?): String = upTo?.title?.takeIf { it.isNotBlank() }?.let { "Last time · $it" } ?: "Last time"

/**
 * The line under a recap: the bold part, and the rest. A server may make a
 * recap from more than the episode summaries (the show's own page, the last
 * episode's subtitles), and an older one from the summaries alone, so the
 * words name neither.
 */
fun recapMadeBy(upTo: RecapEpisode?): Pair<String, String> =
    "Made by AI from what the server has of the show up to ${upTo?.let { "S${it.season} E${it.episode}" } ?: "your place"}." to
        "Nothing after your place was sent. It can be wrong."

/** While it is made. A slow model can take most of a minute, so it promises no time. */
fun recapMaking(summaries: Int): String =
    "Reading ${formatCount(summaries)} episode summar${if (summaries == 1) "y" else "ies"}. Made once, the first time anyone asks at this episode."

/** It couldn't be made: why, and that nothing changed. */
fun recapFailed(failure: AiFailure?): Pair<String, String> {
    val why = failure?.let { aiFailureCause(it, AiFailureWhere.Recap) } ?: "It didn’t work."
    return "Couldn’t make the recap" to "$why Nothing was saved, and your place in the show is unchanged."
}

const val RECAP_TRY_AGAIN = "Try again"

/** The TV's panel's main button: "Resume S3 E7". */
fun recapResume(season: Int?, episode: Int?): String =
    if (season != null && episode != null) "Resume S$season E$episode" else "Resume"

// --- Questions while watching ---

/** The three questions, in their order. */
val SCENE_QUESTIONS: List<Pair<SceneQuestion, String>> = listOf(
    SceneQuestion.Who to "Who is in this scene?",
    SceneQuestion.Happened to "What just happened?",
    SceneQuestion.Missed to "What have I missed?",
)

/** The questions' name, and the name of the icon they fold into. */
const val SCENE_ROW_LABEL = "Ask about this moment"

/** The answer's button for a question of one's own. */
const val SCENE_TYPE = "Ask…"

/** The phone's and tablet's way to a question of one's own, beside the three and in the icon's menu. */
const val SCENE_ASK_ELSE = "Ask something else…"
const val SCENE_TYPE_LABEL = "Type a question"
const val SCENE_TYPE_PLACEHOLDER = "Ask something else…"
const val SCENE_ASK_SOMETHING_ELSE = "Ask something else"

/** The answer's heading: the question as asked. */
fun sceneHeading(question: SceneQuestion, text: String?): String =
    if (question == SceneQuestion.Own) text?.trim()?.takeIf { it.isNotEmpty() } ?: "Your question"
    else SCENE_QUESTIONS.first { it.first == question }.second

/** How long a wait on a model runs before it says it is still working. */
const val AI_SLOW_AFTER_MS = 8_000L

/** Added to what is being read once a wait has run long: a small or busy model can take most of a minute. */
const val AI_STILL_WORKING = "Still working. Some models take up to a minute."

/** What a wait says: what is being read, and once it has run [AI_SLOW_AFTER_MS], that it is still working. */
fun aiWaitingLine(line: String, slow: Boolean): String = if (slow) "$line $AI_STILL_WORKING" else line

/** While it waits; a model that reads no pictures isn't sent the frame. */
fun sceneAsking(positionMs: Long, pictures: Boolean = true): String =
    "${if (pictures) "Looking at this picture, the subtitles" else "Reading the subtitles"} up to ${formatClock(positionMs)} and the cast. Paused while you wait."

/** "from this picture, the subtitles up to 23:40 and the cast. Nothing after this moment was sent. It can be wrong." */
fun sceneMadeFrom(a: SceneAnswer): String {
    val m = a.madeFrom
    val parts = buildList {
        if (m.picture) add("this picture")
        if (m.subtitles != "none") add("the subtitles up to ${formatClock(a.positionMs)}")
        if (m.summaries > 0) add(if (m.summaries == 1) "the last episode’s summary" else "${m.summaries} earlier episodes’ summaries")
        if (m.cast) add("the cast")
    }
    val from = if (parts.isEmpty()) "what the server knows of the title" else nameList(parts)
    return "from $from. Nothing after this moment was sent. It can be wrong."
}

const val SCENE_MADE_BY = "Made by AI"

/** The note when the answer had less to go on, or null when it had all it asks for. */
fun sceneLessToGoOn(m: SceneMadeFrom): Pair<String, String>? = when {
    !m.picture -> "Made without the picture" to
        "The model in use reads no pictures, so this answer comes from ${if (m.subtitles == "none") "" else "the subtitles, "}the cast and earlier episode summaries only."
    m.lessToGoOn || m.subtitles == "none" -> "Less to go on for this file" to
        if (m.pictureSubtitles) "Its subtitles are pictures, which can’t be read as text, so this answer comes from the frame and earlier episode summaries only."
        else "It has no subtitles to read as text, so this answer comes from the frame and earlier episode summaries only."
    else -> null
}

const val SCENE_IN_EPISODE = "In this episode"
const val SCENE_ALSO_IN_LIBRARY = "Also in your library"

/** "Ines Calder as Maren Voss · Okon Bassey as Tobias Voss". */
fun sceneCastLine(cast: List<SceneCast>): String = cast.joinToString(" · ") { "${it.actor} as ${it.character}" }

/**
 * A person's story: who they are and why they are in the scene now, drawn
 * first under their name. Someone who asks who is in a scene can see what
 * the people look like; what they have lost is why this one is here.
 */
fun scenePersonStory(p: ScenePerson): String? = p.story?.trim()?.takeIf { it.isNotEmpty() }?.let(::aiSentence)

/**
 * What picks a person out in the shot, and how the answer knows who they
 * are: drawn after their story, smaller and grey.
 */
fun scenePersonHow(p: ScenePerson): String {
    val d = p.description.trim().removeSuffix(".")
    val how = p.how?.trim()?.takeIf { it.isNotEmpty() }?.let(::aiSentence)
    return listOfNotNull(d.takeIf { it.isNotEmpty() }?.let(::aiSentence), how).joinToString(" ")
}

/** A person's name line: the character, else who they are in the shot; the actor beside it. */
fun scenePersonName(p: ScenePerson): String = p.character?.takeIf { it.isNotBlank() } ?: "Person ${p.number}"

/** When answers wait for the limit: the heading, why, and what to do. */
fun sceneLimit(f: AiFailure, nowMs: Long, zone: ZoneId = ZoneId.systemDefault()): Triple<String, String, String> = Triple(
    f.untilMs?.let { "Answers are paused until ${aiDayWords(it, zone)}" } ?: "Answers are paused for now",
    "You have used your share of this server’s key for ${aiMonthWords(nowMs, zone)}. Nothing was sent for this question.",
    "With a key of your own there is no share to run out. Add one in Settings › AI in the phone app, or Settings › You › AI on the web.",
)

const val SCENE_FAILED_TITLE = "Couldn’t get an answer"

/** When no answer came: why, and that the place is kept. */
fun sceneFailed(f: AiFailure?, positionMs: Long, error: String? = null): String {
    val cause = f?.let { aiFailureCause(it, AiFailureWhere.Answer) } ?: error?.let(::aiSentence) ?: "Something went wrong."
    return "$cause Your place is kept at ${formatClock(positionMs)}."
}

/** "Resume at 23:40". */
fun sceneResume(positionMs: Long): String = "Resume at ${formatClock(positionMs)}"

/** "Paused at 23:40". */
fun scenePausedAt(positionMs: Long): String = "Paused at ${formatClock(positionMs)}"

/** The other two questions, offered under an answer. */
fun sceneOtherQuestions(asked: SceneQuestion): List<Pair<SceneQuestion, String>> = SCENE_QUESTIONS.filter { it.first != asked }.take(2)

// --- Tonight ---

const val TONIGHT = "Tonight"
const val TONIGHT_EYEBROW = "Tonight · picked for you by AI"

private fun localDay(day: String): LocalDate? = runCatching { LocalDate.parse(day) }.getOrNull()

private fun weekday(d: LocalDate): String = d.dayOfWeek.getDisplayName(TextStyle.FULL, Locale.ENGLISH)

/** Beside the heading: "for Friday evening · picked today", or why today's are missing. */
fun tonightNote(t: Tonight, nowMs: Long, zone: ZoneId = ZoneId.systemDefault()): String {
    val today = zoned(nowMs, zone).toLocalDate()
    if (t.state == TonightState.Offer) return "not turned on"
    val day = t.day?.let(::localDay)
    if (t.state == TonightState.Stale) {
        val whose = when {
            day == today.minusDays(1) -> "yesterday’s picks"
            day != null -> "the picks for ${weekday(day)}"
            else -> "the last picks"
        }
        val again = if (t.failure?.reason == "limit" && t.failure.untilMs != null) "will be tried again on ${aiDayWords(t.failure.untilMs, zone)}" else "will be tried again tomorrow"
        return "$whose · today’s couldn’t be made, and $again"
    }
    val forWhen = day?.let { "for ${weekday(it)}${if (t.evening) " evening" else ""}" }
    val picked = t.pickedAtMs?.let {
        when (zoned(it, zone).toLocalDate()) {
            today -> "picked today"
            today.minusDays(1) -> "picked yesterday"
            else -> "picked on ${aiDayWords(it, zone)}"
        }
    }
    return listOfNotNull(forWhen, picked).joinToString(" · ")
}

/** The TV's line beside the row's name: "for Friday evening · from what you could watch and what you finished". */
fun tonightNoteTv(t: Tonight, nowMs: Long, zone: ZoneId = ZoneId.systemDefault()): String {
    if (t.state == TonightState.Stale) return tonightNote(t, nowMs, zone)
    val forWhen = t.day?.let(::localDay)?.let { "for ${weekday(it)}${if (t.evening) " evening" else ""}" }
    return listOfNotNull(forWhen, "from what you could watch and what you finished").joinToString(" · ")
}

private fun titlesWords(t: Tonight?): String = t?.sendsTitles?.let { "up to $it titles you could watch" } ?: "titles you could watch"

private fun finishedWords(t: Tonight?): String = t?.sendsFinished?.let { "the last $it you finished" } ?: "what you finished lately"

/** Under the picks: the bold part, and the rest. */
fun tonightMadeBy(t: Tonight?): Pair<String, String> =
    "Picked by AI from ${titlesWords(t)}" to "and ${finishedWords(t)}. The reasons are its own words."

/** The offer to turn Tonight on: what it sends, and to whom, on whose key. */
fun tonightOffer(status: AiStatus, t: Tonight?): Pair<String, String> {
    val p = aiProviderWords(status.key?.providerName)
    val whose = when {
        status.key?.own == true -> "on your own key"
        !status.admin.isNullOrBlank() -> "on ${status.admin}’s key"
        else -> "on the server’s key"
    }
    return "Get picks for tonight, with a reason for each" to
        "Once a day, on a day you open Home. It sends ${titlesWords(t)} and ${finishedWords(t)} to $p, $whose. Never your name."
}

const val TONIGHT_TURN_ON = "Turn on Tonight"
const val TONIGHT_NOT_NOW = "Not now"
const val WORTH_ASKING_TITLE = "Worth asking for"
const val WORTH_ASKING_NOTE = "not in your library · looked up on TMDB"
const val WORTH_ASKING_FOOT = "A model knows nothing released after it was trained, so these lean older than TMDB’s own lists."
