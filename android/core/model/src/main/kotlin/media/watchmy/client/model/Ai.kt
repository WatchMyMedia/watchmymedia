package media.watchmy.client.model

import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.emptyFlow

/**
 * The level that brought the AI features: a person's own key, Ask the
 * library, Recap, Tonight and questions while watching. Each is off until
 * an admin turns AI on, and then shows only where the server says the
 * person has it ([AiStatus.has]).
 */
const val AI_API_LEVEL = 44

/** The features by the server's names. A name this app doesn't know is never an entry point. */
enum class AiFeature(val wire: String) {
    Match("match"),
    Explain("explain"),
    Ask("ask"),
    Recap("recap"),
    Scene("scene"),
    Tonight("tonight"),
    ;

    companion object {
        fun of(wire: String): AiFeature? = entries.firstOrNull { it.wire == wire }
    }
}

/**
 * Whose key the person's AI features use, as the server names it: [Own]
 * working, [Failing] (their own, refused by the provider), [Server], [NoKey]
 * (AI is on and they have none they may use), [Off] for the server and
 * [NoAccess] for them. A state this app doesn't know is [Off].
 */
enum class AiState(val wire: String) {
    Own("own"),
    Failing("failing"),
    Server("server"),
    NoKey("none"),
    Off("off"),
    NoAccess("noaccess"),
    ;

    companion object {
        fun of(wire: String?): AiState = entries.firstOrNull { it.wire == wire } ?: Off
    }
}

/** One feature for the person: whether they have it, why not, and while a limit holds, until when. */
data class AiFeatureStatus(val feature: String, val available: Boolean, val reason: String? = null, val untilMs: Long? = null)

/** The key in use for the person, never the key itself. */
data class AiKeyInUse(
    val own: Boolean,
    val provider: String,
    val providerName: String,
    val modelName: String,
    /** The model reads pictures; without, questions while watching come from the subtitles alone. */
    val pictures: Boolean = true,
)

/** How much of their monthly share of the server's key the person has used. */
data class AiShare(val usedPercent: Int, val untilMs: Long)

/**
 * What the server says of the person's AI features ([AiRepository.status]).
 * [Off] while AI is off for the server, on servers below [AI_API_LEVEL] and
 * before the first answer: no entry point shows then.
 */
data class AiStatus(
    val state: AiState,
    val features: List<AiFeatureStatus> = emptyList(),
    val key: AiKeyInUse? = null,
    val share: AiShare? = null,
    /** The admin who manages AI on the server, for "Robin hasn’t shared the server’s key with you". */
    val admin: String? = null,
) {
    /** The person has [feature]: its entry point shows. */
    fun has(feature: AiFeature): Boolean = features.any { it.feature == feature.wire && it.available }

    /** Settings shows its AI page: AI is on for the server and for this person. */
    val shown: Boolean get() = state != AiState.Off && state != AiState.NoAccess

    /** The provider the person's calls go to, by name, for "Sends these words to Anthropic". */
    val providerName: String? get() = key?.providerName?.takeIf { it.isNotBlank() }

    companion object {
        val Off = AiStatus(AiState.Off)
    }
}

/** The person's own key as they may see it: where it is from, its model and last four characters. */
data class AiOwnKey(
    val provider: String,
    val providerName: String,
    val model: String,
    val modelName: String,
    val last4: String,
    val addedAtMs: Long?,
    val lastUsedAtMs: Long? = null,
    /** The provider refused it the last time it was used or checked; the features are off until it works. */
    val refused: Boolean = false,
    val refusedAtMs: Long? = null,
    val pictures: Boolean = true,
)

/** The person's own switch for a feature, with what it sends and never sends, in the server's words. */
data class AiSwitch(val feature: String, val on: Boolean, val sends: String, val notSent: String? = null)

/** Settings › AI: what [AiStatus] says, with the person's own key, switches and what they may do. */
data class MyAi(
    val status: AiStatus,
    val ownKey: AiOwnKey? = null,
    /** The person may add a key of their own. */
    val ownKeysAllowed: Boolean = false,
    /** An admin lets the person use the server's key: removing their own returns them to it. */
    val serverKey: Boolean = false,
    val switches: List<AiSwitch> = emptyList(),
)

/** A provider a person's own key may be from. */
enum class AiProvider(val wire: String, val label: String, val models: String) {
    Anthropic("anthropic", "Anthropic", "Claude models."),
    OpenAi("openai", "OpenAI", "GPT models."),
    Google("google", "Google", "Gemini models."),
}

/** A model a key can use. */
data class AiModel(
    val id: String,
    val name: String,
    val suggested: Boolean = false,
    val pictures: Boolean = true,
    val forms: Boolean = true,
    val note: String? = null,
)

/** What the provider said of a key: [ok] with its [models], or why not ([problem]: refused, no-credit, unreachable or other). */
data class AiKeyCheck(
    val ok: Boolean,
    val provider: String,
    val providerName: String,
    val models: List<AiModel> = emptyList(),
    val problem: String? = null,
    val detail: String? = null,
)

/**
 * Why an answer couldn't be made, drawn in place: [reason] limit, key-refused,
 * provider or declined (a plain string; another is a general failure).
 * [detail] is the server's words, whole sentences.
 */
data class AiFailure(
    val reason: String,
    val own: Boolean? = null,
    val providerName: String? = null,
    val untilMs: Long? = null,
    val detail: String? = null,
)

// --- Ask the library ---

/** A person by TMDB's id, as a filter names them. */
data class AskPerson(val personId: Long, val name: String)

/** What a question was read as, in the server's terms; sent back with a part taken off. */
data class AskFilter(
    val kind: String? = null,
    val genres: List<String> = emptyList(),
    val contentRatings: List<String> = emptyList(),
    val people: List<AskPerson> = emptyList(),
    val runtimeMin: Int? = null,
    val runtimeMax: Int? = null,
    val yearFrom: Int? = null,
    val yearTo: Int? = null,
    val watched: String? = null,
    val sort: String? = null,
    val order: String? = null,
    val titles: List<String> = emptyList(),
)

/** One chip: which part of the filter, what it is ([label], empty when [value] says it all) and what it was read as. */
data class AskPart(val part: String, val label: String, val value: String)

/** Nothing fits: taking [part] off finds [total]. */
data class AskWiden(val part: String, val label: String, val total: Int)

enum class AskOutcome {
    /** Titles fit. */
    Results,

    /** Understood, and nothing fits every part: [AskAnswer.widen] says what would. */
    Nothing,

    /** It couldn't be read as a filter ([AskAnswer.failure] when the call failed); the titles are plain title matches. */
    Unclear,
}

data class AskAnswer(
    val question: String,
    val outcome: AskOutcome,
    val filter: AskFilter? = null,
    val parts: List<AskPart> = emptyList(),
    val items: List<BrowseItem> = emptyList(),
    val total: Int = 0,
    val widen: List<AskWiden> = emptyList(),
    /** Titles the question seems to mean that the library lacks, which may be requested. */
    val requestable: List<Requestable> = emptyList(),
    val failure: AiFailure? = null,
)

// --- Recap ---

/** The last episode the person finished: a recap goes up to it and no further. */
data class RecapEpisode(val episodeId: Long, val season: Int, val episode: Int, val title: String)

enum class RecapState { None, Making, Ready, Failed }

data class ShowRecap(
    val state: RecapState,
    /** How many episode summaries it is, or would be, made from. */
    val summaries: Int = 0,
    val upTo: RecapEpisode? = null,
    val story: String? = null,
    /** What happened in [upTo] itself. */
    val lastTime: String? = null,
    val lastWatchedAtMs: Long? = null,
    val failure: AiFailure? = null,
) {
    /** The button shows once the person has finished an episode. */
    val offered: Boolean get() = upTo != null
}

// --- Questions while watching ---

enum class SceneQuestion(val wire: String) {
    Who("who"),
    Happened("happened"),
    Missed("missed"),
    Own("own"),
}

/** Where someone is on the frame, from 0 to 1. */
data class SceneBox(val x: Double, val y: Double, val width: Double, val height: Double)

/** Someone in the picture, numbered from the left. */
data class ScenePerson(
    val number: Int,
    val description: String,
    val character: String? = null,
    val actor: String? = null,
    val how: String? = null,
    val story: String? = null,
    val personId: Long? = null,
    val box: SceneBox? = null,
    /** Other titles with the actor that the person can see: added by the server, not the model. */
    val alsoIn: List<BrowseItem> = emptyList(),
)

data class SceneCast(val character: String, val actor: String)

/** What was sent to make an answer. */
data class SceneMadeFrom(
    val picture: Boolean,
    /** file, downloaded or none. */
    val subtitles: String,
    val cast: Boolean,
    val summaries: Int,
    val lessToGoOn: Boolean,
    val pictureSubtitles: Boolean = false,
)

enum class SceneOutcome { Answer, Unsure, Failed }

data class SceneAnswer(
    val outcome: SceneOutcome,
    val question: SceneQuestion,
    val text: String,
    /** The moment it answers about, which may be a little before the one asked. */
    val positionMs: Long,
    val people: List<ScenePerson> = emptyList(),
    val cast: List<SceneCast> = emptyList(),
    val madeFrom: SceneMadeFrom = SceneMadeFrom(picture = false, subtitles = "none", cast = false, summaries = 0, lessToGoOn = false),
    /** The frame's address on the server, which the image loader signs in to. */
    val frameUrl: String? = null,
    val frameWidth: Int? = null,
    val frameHeight: Int? = null,
    val failure: AiFailure? = null,
)

/** The question to ask: about [fileId] at [positionMs]; [text] for [SceneQuestion.Own]. */
data class SceneAsk(
    val fileId: Long,
    val positionMs: Long,
    val question: SceneQuestion,
    val text: String? = null,
    val episodeId: Long? = null,
    val subtitleLanguage: String? = null,
)

// --- Tonight ---

enum class TonightState {
    /** The person has it, off: nothing on Home. */
    Off,

    /** Off and the offer not answered: the row offers to turn it on. */
    Offer,
    On,

    /** Today's couldn't be made; the last picks stay, with a line saying so. */
    Stale,
}

/** A title the library lacks, worth asking for, with why. */
data class TonightAsk(val reason: String, val title: Requestable)

/** The person's Tonight row, on Home and from [AiRepository.tonight]. Each pick's reason is its [BrowseItem.reason]. */
data class Tonight(
    val state: TonightState,
    val picks: List<BrowseItem> = emptyList(),
    val requestable: List<TonightAsk> = emptyList(),
    /** The day picked for, "2026-12-11", in the server's time zone. */
    val day: String? = null,
    val evening: Boolean = false,
    val pickedAtMs: Long? = null,
    val failure: AiFailure? = null,
    /** At most how many titles a day's picks are chosen from, and how many finished ones are sent; null from a server that doesn't say. */
    val sendsTitles: Int? = null,
    val sendsFinished: Int? = null,
)

/** What an AI event says to read again. */
sealed interface AiChange {
    /** ai.changed, or the stream came back after a gap: the person's features, keys or switches. */
    data object Status : AiChange

    /** recap.changed: a recap of [showId] was made or couldn't be. */
    data class Recap(val showId: Long) : AiChange

    /** tonight.changed: the person's picks. */
    data object Tonight : AiChange
}

/**
 * The 403 the server answers when the person can't use a feature (any
 * more): the screen drops its entry point, and [AiRepository.status] is
 * read again.
 */
class AiUnavailableException(message: String) : ApiException(403, message)

/**
 * The AI features on the server in use. Every call goes to the server,
 * which talks to the provider; no key is kept on this device. Below
 * [AI_API_LEVEL] [status] is [AiStatus.Off] and every call fails without
 * asking.
 */
interface AiRepository {
    /** What the person has, as last read; [AiStatus.Off] until read, and while AI is off. */
    val status: StateFlow<AiStatus>

    /** Reads [status] again. */
    suspend fun refreshStatus(): AiStatus

    val changes: Flow<AiChange>

    suspend fun my(): MyAi

    /** Turns the person's switches; the others stay. */
    suspend fun setSwitches(switches: Map<String, Boolean>): MyAi

    /** Asks the provider which models [key] can use; saves nothing. */
    suspend fun checkKey(provider: AiProvider, key: String): AiKeyCheck

    /** Keeps [key] for the person's questions with [model]; no reply carries it again. */
    suspend fun saveKey(provider: AiProvider, key: String, model: String): MyAi

    /** The models the saved key can use, for Change model. */
    suspend fun models(): List<AiModel>

    suspend fun setModel(model: String): MyAi

    /** After a refusal: asks the provider again. */
    suspend fun recheckKey(): MyAi

    suspend fun removeKey(): MyAi

    /** Reads [question] as a filter on a model and answers with the library's titles. Costs a call. */
    suspend fun ask(question: String, language: String?): AskAnswer

    /** The titles that fit [filter]; calls no model. */
    suspend fun filter(question: String, filter: AskFilter, language: String?): AskAnswer

    /** The recap kept for the person's place, or what there is to make; makes nothing. */
    suspend fun recap(showId: Long, language: String?): ShowRecap

    /** Makes the recap, or returns the one kept. Costs a call the first time at a place. */
    suspend fun makeRecap(showId: Long, language: String?): ShowRecap

    /** Asks about a moment of a file. Costs a call. */
    suspend fun askAboutScene(ask: SceneAsk, language: String?): SceneAnswer

    suspend fun tonight(): Tonight

    /** Turns Tonight on, or answers its offer with Not now. */
    suspend fun setTonight(on: Boolean): Tonight

    /** No server, or one below [AI_API_LEVEL]: nothing shows. */
    object Unavailable : AiRepository {
        override val status: StateFlow<AiStatus> = MutableStateFlow(AiStatus.Off).asStateFlow()
        override suspend fun refreshStatus(): AiStatus = AiStatus.Off
        override val changes: Flow<AiChange> = emptyFlow()
        override suspend fun my(): MyAi = throw unavailable()
        override suspend fun setSwitches(switches: Map<String, Boolean>): MyAi = throw unavailable()
        override suspend fun checkKey(provider: AiProvider, key: String): AiKeyCheck = throw unavailable()
        override suspend fun saveKey(provider: AiProvider, key: String, model: String): MyAi = throw unavailable()
        override suspend fun models(): List<AiModel> = throw unavailable()
        override suspend fun setModel(model: String): MyAi = throw unavailable()
        override suspend fun recheckKey(): MyAi = throw unavailable()
        override suspend fun removeKey(): MyAi = throw unavailable()
        override suspend fun ask(question: String, language: String?): AskAnswer = throw unavailable()
        override suspend fun filter(question: String, filter: AskFilter, language: String?): AskAnswer = throw unavailable()
        override suspend fun recap(showId: Long, language: String?): ShowRecap = throw unavailable()
        override suspend fun makeRecap(showId: Long, language: String?): ShowRecap = throw unavailable()
        override suspend fun askAboutScene(ask: SceneAsk, language: String?): SceneAnswer = throw unavailable()
        override suspend fun tonight(): Tonight = throw unavailable()
        override suspend fun setTonight(on: Boolean): Tonight = throw unavailable()

        private fun unavailable() = AiUnavailableException(AI_OFF)
    }
}

/** What a call says when AI isn't on the server in use. */
const val AI_OFF = "AI features are off on this server."
