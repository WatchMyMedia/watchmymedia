package media.watchmy.client.core.data

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import media.watchmy.client.core.api.apis.AiApi
import media.watchmy.client.core.api.infrastructure.ClientError
import media.watchmy.client.core.api.infrastructure.ClientException
import media.watchmy.client.core.api.infrastructure.Serializer
import media.watchmy.client.core.api.models.AIKeyBody
import media.watchmy.client.core.api.models.AIModelBody
import media.watchmy.client.core.api.models.AskAboutSceneInputBody
import media.watchmy.client.core.api.models.AskLibraryInputBody
import media.watchmy.client.core.api.models.ErrorModel
import media.watchmy.client.core.api.models.FilterLibraryInputBody
import media.watchmy.client.core.api.models.SaveMyAIKeyInputBody
import media.watchmy.client.core.api.models.SetTonightInputBody
import media.watchmy.client.core.api.models.UpdateMyAIInputBody
import media.watchmy.client.model.AiChange
import media.watchmy.client.model.AiFailure
import media.watchmy.client.model.AiFeatureStatus
import media.watchmy.client.model.AiKeyCheck
import media.watchmy.client.model.AiKeyInUse
import media.watchmy.client.model.AiModel
import media.watchmy.client.model.AiOwnKey
import media.watchmy.client.model.AiProvider
import media.watchmy.client.model.AiRepository
import media.watchmy.client.model.AiShare
import media.watchmy.client.model.AiState
import media.watchmy.client.model.AiStatus
import media.watchmy.client.model.AiSwitch
import media.watchmy.client.model.AiUnavailableException
import media.watchmy.client.model.AI_OFF
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.AskAnswer
import media.watchmy.client.model.AskFilter
import media.watchmy.client.model.AskOutcome
import media.watchmy.client.model.AskPart
import media.watchmy.client.model.AskPerson
import media.watchmy.client.model.AskWiden
import media.watchmy.client.model.MediaType
import media.watchmy.client.model.MyAi
import media.watchmy.client.model.RecapEpisode
import media.watchmy.client.model.RecapState
import media.watchmy.client.model.Requestable
import media.watchmy.client.model.RequestableState
import media.watchmy.client.model.SceneAnswer
import media.watchmy.client.model.SceneAsk
import media.watchmy.client.model.SceneBox
import media.watchmy.client.model.SceneCast
import media.watchmy.client.model.SceneMadeFrom
import media.watchmy.client.model.SceneOutcome
import media.watchmy.client.model.ScenePerson
import media.watchmy.client.model.SceneQuestion
import media.watchmy.client.model.ShowRecap
import media.watchmy.client.model.Tonight
import media.watchmy.client.model.TonightAsk
import media.watchmy.client.model.TonightState
import media.watchmy.client.core.api.models.AIFailure as ApiAIFailure
import media.watchmy.client.core.api.models.AIFeatureStatus as ApiAIFeatureStatus
import media.watchmy.client.core.api.models.AIKey as ApiAIKey
import media.watchmy.client.core.api.models.AIKeyCheck as ApiAIKeyCheck
import media.watchmy.client.core.api.models.AIModel as ApiAIModel
import media.watchmy.client.core.api.models.AIShare as ApiAIShare
import media.watchmy.client.core.api.models.AIStatus as ApiAIStatus
import media.watchmy.client.core.api.models.AIStatusKey as ApiAIStatusKey
import media.watchmy.client.core.api.models.AskAnswer as ApiAskAnswer
import media.watchmy.client.core.api.models.AskFilter as ApiAskFilter
import media.watchmy.client.core.api.models.AskPerson as ApiAskPerson
import media.watchmy.client.core.api.models.MyAI as ApiMyAI
import media.watchmy.client.core.api.models.SceneAnswer as ApiSceneAnswer
import media.watchmy.client.core.api.models.ShowRecap as ApiShowRecap
import media.watchmy.client.core.api.models.Tonight as ApiTonight
import media.watchmy.client.core.api.models.TonightAsk as ApiTonightAsk
import media.watchmy.client.core.api.models.TonightRow as ApiTonightRow

/**
 * The AI routes on the server in use, from [media.watchmy.client.model.AI_API_LEVEL].
 * Below it [status] is off and every call fails without asking.
 *
 * [status] is read when the sign-in or the server's level changes (once the
 * app is in front), on ai.changed, after the event stream comes back from a
 * gap, and after a refusal of problem type ai-unavailable, which also makes
 * the screen leave its entry point out. A key goes to the server in the
 * call that saves or checks it and nowhere else: not to storage, a log or
 * an error.
 *
 * Ask's answers are kept for the sign-in by question, so a search shown
 * again (Back from a title, a screen rebuilt) doesn't ask the model again.
 */
internal class RealAiRepository(
    private val store: LocalStore,
    private val http: Http,
    private val events: ServerEvents,
    private val scope: CoroutineScope,
) : AiRepository {
    private val state = MutableStateFlow(AiStatus.Off)
    override val status: StateFlow<AiStatus> = state.asStateFlow()

    private val changeFlow = MutableSharedFlow<AiChange>(extraBufferCapacity = 16, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    override val changes: Flow<AiChange> = changeFlow.asSharedFlow()

    private val asked = object : LinkedHashMap<String, AskAnswer>(8, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, AskAnswer>?) = size > ASKED_KEPT
    }

    init {
        store.onSessionChange {
            state.value = AiStatus.Off
            synchronized(asked) { asked.clear() }
        }
        // A sign-in, or the level read again: whether this server has AI, and what the person has.
        scope.launch {
            events.awaitInFront()
            combine(store.sessionChanges, store.current.map { it?.server?.id to it?.server?.apiLevel }) { revision, level -> revision to level }
                .distinctUntilChanged()
                .collect { runCatching { refreshStatus() } }
        }
        events.onEvent { name ->
            when (name) {
                ServerEvents.AI_CHANGED, ServerEvents.RECONNECTED -> {
                    scope.launch { runCatching { refreshStatus() } }
                    changeFlow.tryEmit(AiChange.Status)
                    if (name == ServerEvents.RECONNECTED) changeFlow.tryEmit(AiChange.Tonight)
                }
                ServerEvents.TONIGHT_CHANGED -> changeFlow.tryEmit(AiChange.Tonight)
            }
        }
        events.onRecap { showId -> changeFlow.tryEmit(AiChange.Recap(showId)) }
    }

    private val supported: Boolean get() = http.features().ai

    /**
     * [block] on the server in use. A refusal of problem type ai-unavailable
     * is [AiUnavailableException], with [status] read again so entry points
     * leave. A call whose reply a model writes ([model]) waits longer for it
     * than other calls do ([Http.MODEL_WAIT_MS]).
     */
    private suspend fun <T> ai(model: Boolean = false, block: suspend (AiApi) -> T): T {
        if (!supported) throw AiUnavailableException(AI_OFF)
        try {
            return http.signedIn { base, client -> block(AiApi(base, if (model) client.waitingOnModel() else client)) }
        } catch (e: ApiException) {
            if (e.status == 403 && unavailable(e)) {
                scope.launch { runCatching { refreshStatus() } }
                throw AiUnavailableException(e.message ?: AI_OFF)
            }
            throw e
        }
    }

    override suspend fun refreshStatus(): AiStatus {
        if (!supported || store.session()?.account == null) {
            state.value = AiStatus.Off
            return AiStatus.Off
        }
        val revision = store.revision
        val read = http.signedIn { base, client -> AiApi(base, client).getAI() }.toModel()
        if (store.revision == revision) state.value = read
        return read
    }

    override suspend fun my(): MyAi = ai { it.getMyAI() }.toModel().also(::keep)

    override suspend fun setSwitches(switches: Map<String, Boolean>): MyAi =
        ai { it.updateMyAI(UpdateMyAIInputBody(switches)) }.toModel().also(::keep)

    override suspend fun checkKey(provider: AiProvider, key: String): AiKeyCheck =
        ai { it.checkMyAIKey(AIKeyBody(key = key, provider = AIKeyBody.Provider.entries.first { p -> p.value == provider.wire })) }.toModel()

    override suspend fun saveKey(provider: AiProvider, key: String, model: String): MyAi =
        ai { it.saveMyAIKey(SaveMyAIKeyInputBody(key = key, model = model, provider = SaveMyAIKeyInputBody.Provider.entries.first { p -> p.value == provider.wire })) }
            .toModel().also(::keep)

    override suspend fun models(): List<AiModel> = ai { it.listMyAIKeyModels() }.models.map { it.toModel() }

    override suspend fun setModel(model: String): MyAi = ai { it.setMyAIKeyModel(AIModelBody(model)) }.toModel().also(::keep)

    override suspend fun recheckKey(): MyAi = ai { it.recheckMyAIKey() }.toModel().also(::keep)

    override suspend fun removeKey(): MyAi = ai { it.removeMyAIKey() }.toModel().also(::keep)

    /** What Settings read is what [status] says too. */
    private fun keep(my: MyAi) {
        state.value = my.status
    }

    override suspend fun ask(question: String, language: String?): AskAnswer {
        val key = "${language.orEmpty()}\n$question"
        synchronized(asked) { asked[key] }?.let { return it }
        val answer = ai(model = true) { it.askLibrary(AskLibraryInputBody(question = question, language = language)) }.toModel()
        // A failed call is shown, and asked again only when the person asks again.
        if (answer.failure == null) synchronized(asked) { asked[key] = answer }
        return answer
    }

    override suspend fun filter(question: String, filter: AskFilter, language: String?): AskAnswer =
        ai { it.filterLibrary(FilterLibraryInputBody(filter = filter.toApi(), question = question, language = language)) }.toModel()

    override suspend fun recap(showId: Long, language: String?): ShowRecap = ai { it.getShowRecap(showId, language) }.toModel()

    override suspend fun makeRecap(showId: Long, language: String?): ShowRecap = ai(model = true) { it.makeShowRecap(showId, language) }.toModel()

    override suspend fun askAboutScene(ask: SceneAsk, language: String?): SceneAnswer {
        val base = store.session()?.server?.baseUrl
        val body = AskAboutSceneInputBody(
            positionMs = ask.positionMs,
            question = AskAboutSceneInputBody.Question.entries.first { it.value == ask.question.wire },
            episodeId = ask.episodeId,
            language = language,
            subtitleLanguage = ask.subtitleLanguage?.takeIf { it.isNotBlank() },
            text = ask.text?.trim()?.takeIf { ask.question == SceneQuestion.Own && it.isNotEmpty() },
        )
        return ai(model = true) { it.askAboutScene(ask.fileId, body) }.toModel(base)
    }

    override suspend fun tonight(): Tonight = ai { it.getTonight() }.toModel()

    override suspend fun setTonight(on: Boolean): Tonight = ai { it.setTonight(SetTonightInputBody(on)) }.toModel()

    companion object {
        private const val ASKED_KEPT = 20
        const val AI_UNAVAILABLE = "https://watchmy.media/problems/ai-unavailable"

        /** The refusal's problem type is ai-unavailable: the person can't use the feature (any more). */
        fun unavailable(e: ApiException): Boolean {
            val body = ((e.cause as? ClientException)?.response as? ClientError<*>)?.body as? String ?: return false
            val type = runCatching { Serializer.kotlinxSerializationJson.decodeFromString(ErrorModel.serializer(), body).type }.getOrNull()
            return type?.toString() == AI_UNAVAILABLE
        }
    }
}

// --- Mapping ---

private fun String?.orNull(): String? = this?.takeIf { it.isNotBlank() }

internal fun ApiAIFeatureStatus.toModel() = AiFeatureStatus(feature, available, reason.orNull(), epochMs(until))

internal fun ApiAIStatusKey.toModel() = AiKeyInUse(
    own = whose.value == "own",
    provider = provider,
    providerName = providerName,
    modelName = modelName,
    pictures = pictures,
)

internal fun ApiAIShare.toModel(): AiShare? = epochMs(until)?.let { AiShare(usedPercent.toInt().coerceIn(0, 100), it) }

internal fun ApiAIStatus.toModel() = AiStatus(
    state = AiState.of(state),
    features = features.map { it.toModel() },
    key = key?.toModel(),
    share = share?.toModel(),
    admin = admin.orNull(),
)

internal fun ApiAIKey.toModel() = AiOwnKey(
    provider = provider,
    providerName = providerName,
    model = model,
    modelName = modelName,
    last4 = last4,
    addedAtMs = epochMs(addedAt),
    lastUsedAtMs = epochMs(lastUsedAt),
    refused = state.value == "refused",
    refusedAtMs = epochMs(refusedAt),
    pictures = pictures,
)

internal fun ApiMyAI.toModel() = MyAi(
    status = AiStatus(
        state = AiState.of(state),
        features = features.map { it.toModel() },
        key = key?.toModel(),
        share = share?.toModel(),
        admin = admin.orNull(),
    ),
    ownKey = ownKey?.toModel(),
    ownKeysAllowed = ownKeysAllowed,
    serverKey = serverKey,
    switches = switches.map { AiSwitch(it.feature, it.on, it.sends, it.notSent.orNull()) },
)

internal fun ApiAIModel.toModel() = AiModel(id, name, suggested, pictures, forms, note.orNull())

internal fun ApiAIKeyCheck.toModel() = AiKeyCheck(ok, provider, providerName, models.map { it.toModel() }, problem.orNull(), detail.orNull())

internal fun ApiAIFailure.toModel() = AiFailure(
    reason = reason,
    own = whose?.value?.let { if (it == "own") true else if (it == "server") false else null },
    providerName = providerName.orNull(),
    untilMs = epochMs(until),
    detail = detail.orNull(),
)

internal fun ApiAskFilter.toModel() = AskFilter(
    kind = kind?.value?.takeIf { it != UNKNOWN },
    genres = genres.orEmpty(),
    contentRatings = contentRatings.orEmpty(),
    people = people.orEmpty().map { AskPerson(it.personId, it.name) },
    runtimeMin = runtimeMin?.toInt(),
    runtimeMax = runtimeMax?.toInt(),
    yearFrom = yearFrom?.toInt(),
    yearTo = yearTo?.toInt(),
    watched = watched?.value?.takeIf { it != UNKNOWN },
    sort = sort?.value?.takeIf { it != UNKNOWN },
    order = order?.value?.takeIf { it != UNKNOWN },
    titles = titles.orEmpty(),
)

/** Back to the server's terms; a value its document doesn't list is left out. Empty lists are left out too. */
internal fun AskFilter.toApi() = ApiAskFilter(
    contentRatings = contentRatings.takeIf { it.isNotEmpty() },
    genres = genres.takeIf { it.isNotEmpty() },
    kind = ApiAskFilter.Kind.entries.firstOrNull { it.value == kind && it.value != UNKNOWN },
    order = ApiAskFilter.Order.entries.firstOrNull { it.value == order && it.value != UNKNOWN },
    people = people.takeIf { it.isNotEmpty() }?.map { ApiAskPerson(name = it.name, personId = it.personId) },
    runtimeMax = runtimeMax?.toLong(),
    runtimeMin = runtimeMin?.toLong(),
    sort = ApiAskFilter.Sort.entries.firstOrNull { it.value == sort && it.value != UNKNOWN },
    titles = titles.takeIf { it.isNotEmpty() },
    watched = ApiAskFilter.Watched.entries.firstOrNull { it.value == watched && it.value != UNKNOWN },
    yearFrom = yearFrom?.toLong(),
    yearTo = yearTo?.toLong(),
)

private const val UNKNOWN = "unknown_default_open_api"

internal fun ApiAskAnswer.toModel() = AskAnswer(
    question = question,
    outcome = when (outcome.value) {
        "results" -> AskOutcome.Results
        "none" -> AskOutcome.Nothing
        else -> AskOutcome.Unclear
    },
    filter = filter?.toModel(),
    parts = parts.map { AskPart(it.part, it.label, it.`value`) },
    items = items.mapNotNull { it.toModel() },
    total = total.toInt(),
    widen = widen.map { AskWiden(it.part, it.label, it.total.toInt()) },
    requestable = requestable.mapNotNull { it.toModel() },
    failure = failure?.toModel(),
)

internal fun ApiShowRecap.toModel() = ShowRecap(
    state = when (state.value) {
        "making" -> RecapState.Making
        "ready" -> RecapState.Ready
        "failed" -> RecapState.Failed
        else -> RecapState.None
    },
    summaries = summaries.toInt(),
    upTo = upTo?.let { RecapEpisode(it.episodeId, it.seasonNumber.toInt(), it.episodeNumber.toInt(), it.title) },
    story = story.orNull(),
    lastTime = lastTime.orNull(),
    lastWatchedAtMs = epochMs(lastWatchedAt),
    failure = failure?.toModel(),
)

/** [base] is the server's address, which a frame's path is under: the image loader signs in to it. */
internal fun ApiSceneAnswer.toModel(base: String?) = SceneAnswer(
    outcome = when (outcome.value) {
        "answer" -> SceneOutcome.Answer
        "unsure" -> SceneOutcome.Unsure
        else -> SceneOutcome.Failed
    },
    question = SceneQuestion.entries.firstOrNull { it.wire == question.value } ?: SceneQuestion.Own,
    text = text,
    positionMs = positionMs,
    people = people.map { p ->
        ScenePerson(
            number = p.number.toInt(),
            description = p.description,
            character = p.character.orNull(),
            actor = p.actor.orNull(),
            how = p.how.orNull(),
            story = p.story.orNull(),
            personId = p.personId?.takeIf { it > 0 },
            box = p.box?.let { SceneBox(it.x, it.y, it.width, it.height) },
            alsoIn = p.alsoIn.mapNotNull { it.toModel() },
        )
    },
    cast = cast.map { SceneCast(it.character, it.actor) },
    madeFrom = SceneMadeFrom(
        picture = madeFrom.picture,
        subtitles = madeFrom.subtitles.value.takeIf { it != UNKNOWN } ?: "none",
        cast = madeFrom.cast,
        summaries = madeFrom.summaries.toInt(),
        lessToGoOn = madeFrom.lessToGoOn,
        pictureSubtitles = madeFrom.pictureSubtitles == true,
    ),
    frameUrl = frame.orNull()?.let { path -> if (path.startsWith("/") && base != null) base.trimEnd('/') + path else null },
    frameWidth = frameWidth?.toInt()?.takeIf { it > 0 },
    frameHeight = frameHeight?.toInt()?.takeIf { it > 0 },
    failure = failure?.toModel(),
)

private fun tonightState(value: String) = when (value) {
    "offer" -> TonightState.Offer
    "on" -> TonightState.On
    "stale" -> TonightState.Stale
    else -> TonightState.Off
}

internal fun ApiTonightAsk.toModel(): TonightAsk? {
    val type = when (mediaType.value) {
        "movie" -> MediaType.Movie
        "tv" -> MediaType.Tv
        else -> return null
    }
    val requestable = Requestable(
        mediaType = type,
        tmdbId = tmdbId,
        title = title,
        year = year?.toInt()?.takeIf { it > 0 },
        overview = overview,
        posterPath = posterPath.orNull(),
        state = requestStateOf(state.value) ?: RequestableState.Requested,
        movieId = movieId,
        showId = showId,
        request = request?.toModel(),
        seasons = seasons.orEmpty().mapNotNull { it.toModel() },
    )
    return TonightAsk(reason, requestable)
}

internal fun ApiTonight.toModel() = Tonight(
    state = tonightState(state.value),
    picks = picks.mapNotNull { it.toModel() },
    requestable = requestable.mapNotNull { it.toModel() },
    day = day.orNull(),
    evening = evening == true,
    pickedAtMs = epochMs(pickedAt),
    failure = failure?.toModel(),
    sendsTitles = sendsTitles?.toInt()?.takeIf { it > 0 },
    sendsFinished = sendsFinished?.toInt()?.takeIf { it > 0 },
)

/** Home's row says the same as getTonight, without the picks, which are the row's cards. */
internal fun ApiTonightRow.toModel() = Tonight(
    state = tonightState(state.value),
    requestable = requestable.mapNotNull { it.toModel() },
    day = day.orNull(),
    evening = evening == true,
    pickedAtMs = epochMs(pickedAt),
    failure = failure?.toModel(),
    sendsTitles = sendsTitles?.toInt()?.takeIf { it > 0 },
    sendsFinished = sendsFinished?.toInt()?.takeIf { it > 0 },
)
