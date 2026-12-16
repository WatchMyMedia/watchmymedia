package media.watchmy.client.fake

import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import media.watchmy.client.model.AiChange
import media.watchmy.client.model.AiFailure
import media.watchmy.client.model.AiFeature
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
import media.watchmy.client.model.AskWiden
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.ItemKind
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
import java.time.LocalDate
import java.time.ZoneId

/**
 * The AI features on the fakes. [initial] is the person's state, null for a
 * server with AI off (what every older server is), which is the default so
 * nothing changes for the screens' other tests. The words of what each
 * feature sends are the server's own. Every title, name and key here is
 * made up; a key the fake takes is any text that starts with "test-", and
 * one that starts with "test-refused" is refused.
 *
 * The knobs make the failures each screen draws in place, and the counters
 * say how many calls a model would have answered, so tests can check that
 * nothing asks twice.
 */
class FakeAiRepository(
    initial: AiState? = null,
    private val latencyMs: () -> Long = { fakeLatencyMs },
    private val clock: () -> Long = System::currentTimeMillis,
) : AiRepository {
    private val stateFlow = MutableStateFlow(AiStatus.Off)
    override val status: StateFlow<AiStatus> = stateFlow.asStateFlow()

    private val changeFlow = MutableSharedFlow<AiChange>(extraBufferCapacity = 8)
    override val changes: Flow<AiChange> = changeFlow

    /** The person's state; null is AI off for the server. Setting it is an ai.changed. */
    var state: AiState? = initial
        set(value) {
            field = value
            stateFlow.value = statusNow()
            changeFlow.tryEmit(AiChange.Status)
        }

    /** Features the person can't use, though the state would give them: refused as ai-unavailable. */
    var withheld: Set<AiFeature> = emptySet()
        set(value) {
            field = value
            stateFlow.value = statusNow()
        }

    private val switches = linkedMapOf(
        AiFeature.Scene.wire to true,
        AiFeature.Recap.wire to true,
        AiFeature.Ask.wire to true,
        AiFeature.Tonight.wire to false,
    )
    private var ownKey: AiOwnKey? = null
    private var tonightAnswered = false
    private var tonightPickedDay: String? = null

    // Knobs: the next calls fail in these ways.
    /** Ask answers Unclear with this failure. */
    var askFailure: AiFailure? = null

    /** The scene's answer fails with this. */
    var sceneFailure: AiFailure? = null

    /** The scene's answer is unsure, with less to go on. */
    var sceneUnsure: Boolean = false

    /** The scene's answer runs far past its panel, ending with [LONG_ANSWER_END]. */
    var sceneLong: Boolean = false

    /** Making a recap fails with this. */
    var recapFailure: AiFailure? = null

    /** The recap runs far past its panel. */
    var recapLong: Boolean = false

    /** A key check answers with this problem (refused, no-credit, unreachable, other). */
    var keyProblem: String? = null

    /** Saving or removing a key fails with this sentence. */
    var keyCallFails: String? = null

    /** Tonight is stale: yesterday's picks, today's couldn't be made. */
    var tonightStale: Boolean = false

    /** How long the scene and recap calls take, past the usual latency: the asking and making states. */
    var modelMs: Long = 600

    // Counters: what reached a model.
    var asks: Int = 0
        private set
    var sceneAsks: Int = 0
        private set
    var recapsMade: Int = 0
        private set

    private val recaps = HashMap<Long, ShowRecap>()

    init {
        if (initial == AiState.Own || initial == AiState.Failing) ownKey = sampleKey(refused = initial == AiState.Failing)
        stateFlow.value = statusNow()
    }

    private fun sampleKey(refused: Boolean = false, provider: AiProvider = AiProvider.Anthropic, model: AiModel = models(provider).first()) = AiOwnKey(
        provider = provider.wire,
        providerName = provider.label,
        model = model.id,
        modelName = model.name,
        last4 = "7Q2f",
        addedAtMs = clock() - 9 * DAY,
        lastUsedAtMs = clock() - 2 * HOUR,
        refused = refused,
        refusedAtMs = if (refused) clock() - 3 * HOUR else null,
        pictures = model.pictures,
    )

    private fun statusNow(): AiStatus {
        val s = state ?: return AiStatus.Off
        if (s == AiState.Off || s == AiState.NoAccess) return AiStatus(s)
        val usable = s == AiState.Own || s == AiState.Server
        val reason = when (s) {
            AiState.Failing -> "key-refused"
            AiState.NoKey -> "no-key"
            else -> null
        }
        val features = listOf(AiFeature.Ask, AiFeature.Recap, AiFeature.Scene, AiFeature.Tonight).map { f ->
            val on = switches[f.wire] != false || f == AiFeature.Tonight
            val available = usable && f !in withheld && on
            AiFeatureStatus(f.wire, available, reason ?: if (!on) "turned-off" else if (f in withheld) "no-access" else null)
        }
        val key = when (s) {
            AiState.Own, AiState.Failing -> ownKey?.let { AiKeyInUse(true, it.provider, it.providerName, it.modelName, it.pictures) }
            AiState.Server -> AiKeyInUse(false, "anthropic", "Anthropic", "Claude Sonnet 5.5", true)
            else -> null
        }
        return AiStatus(
            state = s,
            features = features,
            key = key,
            share = if (s == AiState.Server) AiShare(18, nextMonth()) else null,
            admin = "Robin",
        )
    }

    private fun nextMonth(): Long {
        val zone = ZoneId.systemDefault()
        return LocalDate.now(zone).withDayOfMonth(1).plusMonths(1).atStartOfDay(zone).toInstant().toEpochMilli()
    }

    private suspend fun <T> call(feature: AiFeature? = null, block: () -> T): T {
        latencyMs().takeIf { it > 0 }?.let { delay(it) }
        val s = state
        if (s == null || s == AiState.Off || s == AiState.NoAccess) throw AiUnavailableException(AI_OFF)
        if (feature != null && !stateFlow.value.has(feature)) throw AiUnavailableException("${feature.wire} isn’t available to you on this server.")
        return block()
    }

    override suspend fun refreshStatus(): AiStatus = statusNow().also { stateFlow.value = it }

    override suspend fun my(): MyAi = call { mine() }

    private fun mine(): MyAi {
        val s = state ?: AiState.Off
        return MyAi(
            status = statusNow(),
            ownKey = ownKey,
            ownKeysAllowed = true,
            serverKey = s == AiState.Server || (s == AiState.Own && ownKey?.provider != null && serverKeyToo),
            switches = switches.map { (feature, on) -> AiSwitch(feature, on, SENDS.getValue(feature).first, SENDS.getValue(feature).second) },
        )
    }

    /** The server's key is shared with the person too, so removing their own goes back to it. */
    var serverKeyToo: Boolean = true

    override suspend fun setSwitches(switches: Map<String, Boolean>): MyAi = call {
        switches.forEach { (f, on) -> if (f in this.switches) this.switches[f] = on }
        if (switches[AiFeature.Tonight.wire] != null) tonightAnswered = true
        stateFlow.value = statusNow()
        changeFlow.tryEmit(AiChange.Status)
        mine()
    }

    private fun models(provider: AiProvider): List<AiModel> = when (provider) {
        AiProvider.Anthropic -> listOf(
            AiModel("claude-opus-5-5", "Claude Opus 5.5", suggested = true, note = "The best answers. About 2 cents a question."),
            AiModel("claude-sonnet-5-5", "Claude Sonnet 5.5", note = "Nearly as good, a third of the price."),
            AiModel("claude-haiku-5-5", "Claude Haiku 5.5", note = "Quickest and cheapest; shorter recaps."),
        )
        AiProvider.OpenAi -> listOf(
            AiModel("gpt-test-large", "GPT Test Large", suggested = true, note = "Good answers. About 2 cents a question."),
            AiModel("gpt-test-text", "GPT Test Text", pictures = false, note = "Reads no pictures; cheapest."),
        )
        AiProvider.Google -> listOf(
            AiModel("gemini-test-pro", "Gemini Test Pro", suggested = true, note = "Good answers. About 1 cent a question."),
        )
    }

    override suspend fun checkKey(provider: AiProvider, key: String): AiKeyCheck = call {
        val problem = keyProblem ?: if (!key.trim().startsWith("test-") || key.trim().startsWith("test-refused")) "refused" else null
        if (problem != null) AiKeyCheck(false, provider.wire, provider.label, problem = problem)
        else AiKeyCheck(true, provider.wire, provider.label, models(provider))
    }

    override suspend fun saveKey(provider: AiProvider, key: String, model: String): MyAi = call {
        keyCallFails?.let { throw ApiException(503, it) }
        if (!key.trim().startsWith("test-") || key.trim().startsWith("test-refused")) throw ApiException(422, "${provider.label} refused this key.")
        val m = models(provider).firstOrNull { it.id == model } ?: throw ApiException(422, "That model isn’t one this key can use.")
        ownKey = sampleKey(provider = provider, model = m).copy(last4 = key.trim().takeLast(4), addedAtMs = clock(), lastUsedAtMs = null)
        state = AiState.Own
        mine()
    }

    override suspend fun models(): List<AiModel> = call {
        val key = ownKey ?: throw ApiException(404, "You have no key of your own.")
        models(AiProvider.entries.first { it.wire == key.provider })
    }

    override suspend fun setModel(model: String): MyAi = call {
        val key = ownKey ?: throw ApiException(404, "You have no key of your own.")
        val m = models(AiProvider.entries.first { it.wire == key.provider }).firstOrNull { it.id == model } ?: throw ApiException(422, "That model isn’t one this key can use.")
        ownKey = key.copy(model = m.id, modelName = m.name, pictures = m.pictures)
        stateFlow.value = statusNow()
        mine()
    }

    override suspend fun recheckKey(): MyAi = call {
        val key = ownKey ?: throw ApiException(404, "You have no key of your own.")
        if (keyProblem == null) {
            ownKey = key.copy(refused = false, refusedAtMs = null)
            state = AiState.Own
        }
        mine()
    }

    override suspend fun removeKey(): MyAi = call {
        keyCallFails?.let { throw ApiException(503, it) }
        ownKey = null
        state = if (serverKeyToo) AiState.Server else AiState.NoKey
        mine()
    }

    // --- Ask the library ---

    private val catalogue: List<BrowseItem> get() = FakeData.movies + FakeData.shows

    override suspend fun ask(question: String, language: String?): AskAnswer = call(AiFeature.Ask) {
        asks++
        askFailure?.let { f -> return@call plainMatches(question, f) }
        val words = question.lowercase()
        if ("zzz" in words) return@call plainMatches(question, null)
        val filter = AskFilter(
            kind = when {
                "movie" in words || "film" in words -> "movie"
                "show" in words || "series" in words -> "show"
                else -> null
            },
            genres = GENRES.filter { it.lowercase() in words || (it == "Comedy" && "comed" in words) },
            yearFrom = DECADES.entries.firstOrNull { it.key in words }?.value,
            yearTo = DECADES.entries.firstOrNull { it.key in words }?.value?.plus(9),
            runtimeMax = if ("short" in words) 100 else null,
            watched = if ("haven" in words || "not seen" in words || "unwatched" in words) "none" else null,
            sort = "rating",
        )
        answer(question, filter)
    }

    override suspend fun filter(question: String, filter: AskFilter, language: String?): AskAnswer = call(AiFeature.Ask) { answer(question, filter) }

    private fun plainMatches(question: String, failure: AiFailure?): AskAnswer {
        val items = catalogue.filter { item -> question.split(' ').any { w -> w.length > 2 && item.title.contains(w, ignoreCase = true) } }
        return AskAnswer(question, AskOutcome.Unclear, items = items, total = items.size, failure = failure)
    }

    private fun fits(item: BrowseItem, f: AskFilter): Boolean {
        if (f.kind == "movie" && item.kind != ItemKind.Movie) return false
        if (f.kind == "show" && item.kind != ItemKind.Show) return false
        if (f.genres.isNotEmpty() && f.genres.none { it in item.genres }) return false
        val year = item.year ?: 0
        if (f.yearFrom != null && year < f.yearFrom!!) return false
        if (f.yearTo != null && year > f.yearTo!!) return false
        if (f.runtimeMax != null && (item.runtimeMin ?: Int.MAX_VALUE) > f.runtimeMax!!) return false
        if (f.watched == "none" && item.watched) return false
        return true
    }

    private fun parts(f: AskFilter): List<AskPart> = buildList {
        f.kind?.let { add(AskPart("kind", "Kind", if (it == "movie") "Movies" else "Shows")) }
        if (f.genres.isNotEmpty()) add(AskPart("genres", "Genre", f.genres.joinToString(", ")))
        if (f.yearFrom != null || f.yearTo != null) add(AskPart("years", "Years", "${f.yearFrom ?: "…"} to ${f.yearTo ?: "…"}"))
        f.runtimeMax?.let { add(AskPart("length", "Length", "Under ${it / 60} h ${it % 60}")) }
        if (f.watched == "none") add(AskPart("watched", "", "Not watched by you"))
    }

    private fun answer(question: String, f: AskFilter): AskAnswer {
        val items = catalogue.filter { fits(it, f) }.sortedByDescending { it.rating ?: 0.0 }
        val parts = parts(f)
        if (items.isEmpty()) {
            val widen = parts.mapNotNull { p ->
                val n = catalogue.count { fits(it, without(f, p.part)) }
                if (n > 0) AskWiden(p.part, p.label.ifBlank { p.value }, n) else null
            }.take(2)
            return AskAnswer(question, AskOutcome.Nothing, f, parts, widen = widen, requestable = notInLibrary(question))
        }
        return AskAnswer(question, AskOutcome.Results, f, parts, items.take(60), items.size, requestable = notInLibrary(question))
    }

    private fun without(f: AskFilter, part: String): AskFilter = when (part) {
        "kind" -> f.copy(kind = null)
        "genres" -> f.copy(genres = emptyList())
        "years" -> f.copy(yearFrom = null, yearTo = null)
        "length" -> f.copy(runtimeMin = null, runtimeMax = null)
        "watched" -> f.copy(watched = null)
        else -> f
    }

    private fun notInLibrary(question: String): List<Requestable> =
        if ("lighthouse" in question.lowercase()) listOf(Requestable(MediaType.Movie, 990_001, "The Lighthouse Keeper's Daughter", 1994, "A keeper's daughter runs the light alone for one winter.", null, RequestableState.Requestable))
        else emptyList()

    // --- Recap ---

    private fun place(showId: Long): RecapEpisode? {
        val show = FakeData.shows.firstOrNull { it.id == showId } ?: return null
        val seasons = show.seasonCount ?: 1
        val titles = listOf("Low Water", "The Ferryman", "Markers", "Undertow")
        return RecapEpisode(showId * 1000 + seasons * 10 + 4, seasons, 4, titles[3])
    }

    /** When the person last watched each show: Harbor Lights three weeks ago, the rest yesterday. */
    var lastWatched: (showId: Long) -> Long = { id -> if (id == FakeData.shows.first().id) clock() - 21 * DAY else clock() - DAY }

    override suspend fun recap(showId: Long, language: String?): ShowRecap = call(AiFeature.Recap) {
        val upTo = place(showId) ?: throw ApiException(404, "No such show.")
        recaps[showId] ?: ShowRecap(RecapState.None, summaries = upTo.season * 8 - 4, upTo = upTo, lastWatchedAtMs = lastWatched(showId))
    }

    override suspend fun makeRecap(showId: Long, language: String?): ShowRecap {
        val upTo = call(AiFeature.Recap) { place(showId) ?: throw ApiException(404, "No such show.") }
        recaps[showId]?.takeIf { it.state == RecapState.Ready }?.let { return it }
        delay(modelMs)
        recapsMade++
        val summaries = upTo.season * 8 - 4
        val made = recapFailure?.let { ShowRecap(RecapState.Failed, summaries, upTo, lastWatchedAtMs = lastWatched(showId), failure = it) }
            ?: ShowRecap(
                RecapState.Ready, summaries, upTo,
                story = "The harbour closed in the first storm of the season, and Maren took the ferry out against the harbourmaster’s orders. " +
                    "Someone has been moving the channel markers, and the town’s two families each think it was the other." +
                    (if (recapLong) "\n\n" + LONG_STORY else ""),
                lastTime = "Wren found the logbook in the lantern room, with a page cut out. Maren told no one where the ferry had been that night.",
                lastWatchedAtMs = lastWatched(showId),
            )
        if (made.state == RecapState.Ready) recaps[showId] = made
        changeFlow.tryEmit(AiChange.Recap(showId))
        return made
    }

    // --- Questions while watching ---

    override suspend fun askAboutScene(ask: SceneAsk, language: String?): SceneAnswer {
        call(AiFeature.Scene) {}
        delay(modelMs)
        sceneAsks++
        val pictures = stateFlow.value.key?.pictures != false
        val madeFrom = SceneMadeFrom(
            picture = pictures,
            subtitles = if (sceneUnsure) "none" else "file",
            cast = true,
            summaries = if (ask.question == SceneQuestion.Missed) 6 else 0,
            lessToGoOn = sceneUnsure,
        )
        val cast = listOf(SceneCast("Maren Holt", "Ines Varga"), SceneCast("Harbourmaster", "Tomas Reyes"), SceneCast("Wren", "Adaeze Bell"))
        val frame = fakeArtUrl(FakeData.backdrop("harbour")).takeIf { pictures }
        sceneFailure?.let { f ->
            return SceneAnswer(SceneOutcome.Failed, ask.question, "", ask.positionMs, cast = cast, madeFrom = madeFrom, failure = f)
        }
        if (sceneUnsure) {
            return SceneAnswer(
                SceneOutcome.Unsure, ask.question,
                "I can’t tell who this is from one dark frame. It may be the harbourmaster, who was on the quay in the last scene.",
                ask.positionMs, cast = cast, madeFrom = madeFrom, frameUrl = frame, frameWidth = 1280, frameHeight = 720,
            )
        }
        val people = listOf(
            ScenePerson(
                1, "On the left, at the wheel", "Maren Holt", "Ines Varga", how = "Named in the subtitles a minute before",
                story = "The ferry’s skipper. She took it out in the storm against orders, and has come up to say where she went",
                personId = FakeData.INES_VARGA, box = SceneBox(.12, .2, .3, .7),
            ),
            ScenePerson(
                2, "On the right, in the oilskin", "Harbourmaster", "Tomas Reyes", how = "Matches the cast list and his coat",
                story = "He closed the harbour for the storm, and wants to know who moved the channel markers",
                personId = FakeData.TOMAS_REYES, box = SceneBox(.58, .18, .28, .72),
            ),
        )
        val text = when (ask.question) {
            SceneQuestion.Who -> "Maren and the harbourmaster, on the ferry’s bridge the morning after the storm. She has come to tell him where the ferry went that night, and he has just found the markers moved."
            SceneQuestion.Happened -> "The harbourmaster told Maren the markers were moved last night, and that he knows who did it."
            SceneQuestion.Missed -> "Since the storm: the logbook was found with a page cut out, and Wren saw a light on the north buoy."
            SceneQuestion.Own -> "He means the north buoy: it has been dark since the storm, and he thinks someone put it out."
        } + (if (sceneLong) "\n\n$LONG_STORY $LONG_ANSWER_END" else "")
        return SceneAnswer(
            SceneOutcome.Answer, ask.question, text, ask.positionMs,
            people = if (ask.question == SceneQuestion.Who) people else emptyList(),
            cast = cast, madeFrom = madeFrom, frameUrl = frame, frameWidth = 1280, frameHeight = 720,
        )
    }

    // --- Tonight ---

    private fun today(): String = LocalDate.now().toString()

    /** Tonight as Home and getTonight say it: off, the offer, or the picks. */
    fun tonightNow(): Tonight? {
        if (!stateFlow.value.has(AiFeature.Tonight)) return null
        val on = switches[AiFeature.Tonight.wire] == true
        if (!on) return if (tonightAnswered) Tonight(TonightState.Off) else Tonight(TonightState.Offer, sendsTitles = 150, sendsFinished = 30)
        val day = if (tonightStale) LocalDate.now().minusDays(1).toString() else (tonightPickedDay ?: today())
        val reasons = listOf(
            "A short, funny one for a Friday, and you liked the last two by this crew.",
            "You finished season two last week; this is the one people say pays it off.",
            "Like The Archivist, with a slower start and a better ending.",
            "Under two hours, and it is the lightest thing you haven't seen.",
            "You keep coming back to harbour towns.",
            "A late one for tonight: long, but worth staying up for.",
        )
        val picks = (FakeData.movies.drop(2).take(4) + FakeData.shows.drop(1).take(2)).mapIndexed { i, item -> item.copy(reason = reasons[i % reasons.size]) }
        return Tonight(
            state = if (tonightStale) TonightState.Stale else TonightState.On,
            picks = picks,
            requestable = listOf(
                TonightAsk(
                    "An old favourite of the crew behind Harbor Lights.",
                    Requestable(MediaType.Movie, 990_002, "The Lamplighter", 1987, "A lamplighter keeps one street lit through a strike.", null, RequestableState.Requestable),
                ),
            ),
            day = day,
            evening = true,
            pickedAtMs = clock() - if (tonightStale) DAY else 2 * HOUR,
            failure = if (tonightStale) AiFailure("provider", own = false, providerName = "Anthropic") else null,
            sendsTitles = 150,
            sendsFinished = 30,
        )
    }

    override suspend fun tonight(): Tonight = call(AiFeature.Tonight) { tonightNow() ?: Tonight(TonightState.Off) }

    override suspend fun setTonight(on: Boolean): Tonight = call(AiFeature.Tonight) {
        switches[AiFeature.Tonight.wire] = on
        tonightAnswered = true
        if (on) tonightPickedDay = today()
        stateFlow.value = statusNow()
        changeFlow.tryEmit(AiChange.Tonight)
        tonightNow() ?: Tonight(TonightState.Off)
    }

    companion object {
        /** The last words of a long scene answer ([sceneLong]): reading on with the remote or a finger reaches them. */
        const val LONG_ANSWER_END = "That is why the north buoy matters to both of them now."

        /**
         * What a long answer and a long recap go on with: twenty short
         * paragraphs, more than a panel holds on any screen, even where tests
         * measure text narrower than a device does.
         */
        val LONG_STORY = listOf(
            "Before the storm, the ferry ran twice a day between the harbour and the island.",
            "Maren had skippered it for six years without missing a crossing.",
            "The harbourmaster had warned her twice that season about leaving after dark.",
            "Both times she went anyway, because the island’s doctor was on board.",
            "On the night of the storm the channel markers were found moved half a mile to the east.",
            "Anyone steering by them would have run onto the shoal below the lighthouse.",
            "The harbourmaster believes that was the point: someone wanted a boat on the rocks.",
            "The two families who run the town each blame the other.",
            "The Holts say the Ashdown boatyard wanted the ferry contract back.",
            "The Ashdowns say the Holts were paid to keep the island’s road closed.",
            "Neither family has said where they were that night.",
            "Wren found the lighthouse logbook with the page for that night cut out.",
            "She has told only Maren that she saw a light on the north buoy at the hour the markers moved.",
            "Since then the north buoy has been dark, and the harbourmaster thinks someone put it out.",
            "The ferry has not sailed since; the island is waiting on its post and its medicine.",
            "The council meets on Thursday to decide who runs the crossing next season.",
            "Maren’s brother has offered to take the ferry out himself if she won’t.",
            "The harbourmaster has asked the coastguard to check the buoy’s battery and its chain.",
            "Wren has started keeping a second logbook, hidden under the lantern’s stand.",
            "Nobody has yet asked why the doctor never reached the island that night.",
        ).joinToString("\n\n")

        private const val HOUR = 3_600_000L
        private const val DAY = 24 * HOUR
        private val GENRES = listOf("Comedy", "Drama", "Mystery", "Sci-Fi", "Crime", "Animation", "Thriller")
        private val DECADES = linkedMapOf("80s" to 1980, "90s" to 1990, "2000s" to 2000, "2010s" to 2010, "2020s" to 2020)

        /** What each switch sends and never sends, in the server's words. */
        val SENDS = mapOf(
            AiFeature.Ask.wire to ("your question, and this server's genres and ratings" to "titles or what you watched"),
            AiFeature.Recap.wire to ("that show's episode summaries up to your place" to "anything about you"),
            AiFeature.Scene.wire to ("one frame of the picture, the subtitles up to that moment, the cast and your question" to null),
            AiFeature.Tonight.wire to ("about 150 titles you could watch and the last 30 you finished" to "your name"),
        )
    }
}
