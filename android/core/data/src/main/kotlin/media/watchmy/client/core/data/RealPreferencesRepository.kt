package media.watchmy.client.core.data

import media.watchmy.client.model.ServerFeatures
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import media.watchmy.client.core.api.apis.UsersApi
import media.watchmy.client.core.api.models.Preferences
import media.watchmy.client.core.api.models.UpdateAudioPreferences
import media.watchmy.client.core.api.models.UpdatePreferencesInputBody
import media.watchmy.client.core.api.models.UpdateSubtitlePreferences
import media.watchmy.client.model.AUDIO_LANGUAGES_API_LEVEL
import media.watchmy.client.model.AudioPassthrough
import media.watchmy.client.model.AudioPreferences
import media.watchmy.client.model.DevicePlayback
import media.watchmy.client.model.PlaybackPreferences
import media.watchmy.client.model.PreferencesRepository
import media.watchmy.client.model.SegmentKind
import media.watchmy.client.model.SkipMode
import media.watchmy.client.model.StreamQuality
import media.watchmy.client.model.SubtitleChoice
import media.watchmy.client.model.SubtitleSize
import media.watchmy.client.model.SubtitlePreferences
import media.watchmy.client.model.SubtitleMode
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.SoundLevel
import media.watchmy.client.model.SoundSetting

/**
 * Skip modes, autoplay and the audio and subtitle preferences live on the
 * server, per user (changes show at once and roll back if the server refuses
 * them); the streaming quality and the [device] settings are this device's
 * own. A change sends only the fields it alters: the server turns on
 * subtitles for foreign audio for someone saving their first audio languages
 * only while they have never sent a subtitle mode.
 */
internal class RealPreferencesRepository(private val store: LocalStore, private val http: Http) : PreferencesRepository {
    private val prefs = MutableStateFlow(cachedPreferences())
    override val playback: StateFlow<PlaybackPreferences> = prefs.asStateFlow()

    override val quality: StateFlow<StreamQuality> = store.quality

    override val autoQuality: StateFlow<Boolean> = store.autoQuality

    override val qualityCap: StateFlow<StreamQuality?> = store.qualityCap

    /**
     * Bumped by every change and reset, and by a load sent with no change
     * [unanswered]: a reply applies only if nothing started after its request,
     * so a slow load never undoes a newer change.
     */
    private val generation = AtomicInteger()

    /**
     * The changes still waiting for the server (by generation). A load sent
     * meanwhile may be read before the server makes them, so its reply neither
     * applies nor stops theirs, which carry all the preferences anyway.
     */
    private val unanswered = mutableSetOf<Int>()
    private val writes = Mutex()

    /**
     * One load at a time. Two at once each sent a request, and the one
     * answered first left its reply unused because the other had started
     * after it: it returned with nothing loaded, to a caller (the player,
     * before its first play, beside the load each sign-in starts) that then
     * read the defaults. A load waiting here starts after the one before it
     * has applied its reply, so each returns with what it loaded in place.
     */
    private val loads = Mutex()

    override suspend fun refresh() {
        // A change on its way when the load is asked for keeps the last word,
        // as it does for one still on its way when the load is sent: waiting
        // its turn below must not turn this into a load that undoes it.
        val changing = synchronized(generation) { unanswered.isNotEmpty() }
        loads.withLock { load(changing) }
    }

    private suspend fun load(changing: Boolean) {
        val revision = store.revision
        val mine = synchronized(generation) { if (!changing && unanswered.isEmpty()) generation.incrementAndGet() else null }
        val loaded = http.signedIn { base, client -> UsersApi(base, client).getPreferences() }.toModel()
        // An ignored refresh must not overwrite the offline cache either.
        if (mine != null) cache(revision, loaded, mine)
        if (mine != null) prefs.setIfLatest(mine, loaded)
    }

    override suspend fun setSkip(kind: SegmentKind, mode: SkipMode) = change(
        { it.copy(skip = it.skip + (kind to mode)) },
        UpdatePreferencesInputBody(skip = mapOf(kind.apiValue to mode.apiValue)),
    )

    override suspend fun setAutoplayNext(enabled: Boolean) = change(
        { it.copy(autoplayNext = enabled) },
        UpdatePreferencesInputBody(autoplayNext = enabled),
    )

    override suspend fun setSubtitles(value: SubtitlePreferences) {
        val level = http.apiLevel()
        if (!ServerFeatures(level).subtitlePreferences) throw ApiException(503, "Update the server to use subtitle preferences.")
        val immutable = value.copy(languages = value.languages.toList())
        change({ it.copy(subtitles = immutable) }) { before ->
            subtitlePatch(before.subtitles, immutable, level)?.let { UpdatePreferencesInputBody(subtitles = it) }
        }
    }

    override suspend fun setAudioLanguages(languages: List<String>): Boolean {
        if (!http.features().audioLanguages) throw ApiException(503, "Update the server to choose audio languages.")
        val list = languages.toList()
        var basedOn: SubtitleChoice? = null
        val saved = change({ it.copy(audio = AudioPreferences(list)) }) { before ->
            basedOn = before.subtitles.choice
            if (before.audio.languages == list) null else UpdatePreferencesInputBody(audio = UpdateAudioPreferences(languages = list))
        } ?: return false
        return basedOn != SubtitleChoice.ForeignAudio && saved.subtitles.choice == SubtitleChoice.ForeignAudio
    }

    override suspend fun setSound(setting: SoundSetting, level: SoundLevel) {
        if (!http.features().sound) throw ApiException(503, "Update the server to change the sound.")
        change({ it.copy(audio = it.audio.with(setting, level)) }) { before ->
            if (before.audio.level(setting) == level) null else UpdatePreferencesInputBody(audio = soundPatch(setting, level))
        }
    }

    /**
     * A TV's own subtitle size, offered once to each person on a server that
     * keeps a size per person: saved for one who has none (the server sends
     * no size), and never again for them on this server, whatever they had.
     */
    override suspend fun moveSubtitleSizeUp(): Boolean {
        val size = store.device.value.subtitleSize
        if (size == SubtitleSize.Normal || !http.features().subtitleSize) return false
        val (session, revision) = store.requestSnapshot()
        val user = session?.account?.userId ?: return false
        if (user in session.server.subtitleSizeOffered) return false
        val access = http.bind(session)
        val saved = access.call { base, client -> UsersApi(base, client).getPreferences() }.subtitles?.propertySize
        val moved = saved == null && run {
            change({ it.copy(subtitles = it.subtitles.copy(size = size)) }) {
                UpdatePreferencesInputBody(subtitles = UpdateSubtitlePreferences(propertySize = size.id))
            }
            true
        }
        store.updateAndSave { current ->
            if (store.revision != revision) current else current.withServer(session.server.id) { it.copy(subtitleSizeOffered = it.subtitleSizeOffered + user) }
        }
        return moved
    }

    override suspend fun setQuality(quality: StreamQuality) {
        store.updateAndSave { it.copy(quality = quality.id) }
    }

    override val device: StateFlow<DevicePlayback> = store.device

    override suspend fun setMobileQuality(quality: StreamQuality?) {
        store.updateAndSave { it.copy(mobileQuality = quality?.id) }
    }

    override suspend fun setMatchFrameRate(enabled: Boolean) {
        store.updateAndSave { it.copy(matchFrameRate = enabled) }
    }

    override suspend fun setAudioPassthrough(mode: AudioPassthrough) {
        store.updateAndSave { it.copy(passthrough = mode.name.takeIf { mode != AudioPassthrough.Auto }) }
    }

    override suspend fun setSubtitleSize(size: SubtitleSize) {
        store.updateAndSave { it.copy(subtitleSize = size.name.takeIf { size != SubtitleSize.Normal }) }
    }

    /** Back to the defaults, for a sign-out or another user. */
    fun reset() {
        synchronized(generation) {
            generation.incrementAndGet()
            unanswered.clear()
            prefs.value = cachedPreferences()
        }
    }

    private suspend fun change(local: (PlaybackPreferences) -> PlaybackPreferences, body: UpdatePreferencesInputBody) {
        change(local) { body }
    }

    /**
     * Shows [local] at once and sends what [body] makes of the preferences it
     * changes (those shown, earlier changes still on their way included), so
     * each request carries only its own fields. Null sends nothing. Returns
     * what the server saved, or null when nothing was sent.
     */
    private suspend fun change(local: (PlaybackPreferences) -> PlaybackPreferences, body: (PlaybackPreferences) -> UpdatePreferencesInputBody?): PlaybackPreferences? {
        // Bind before waiting for a preceding write; queued work must never become another user's request.
        val (session, revision) = store.requestSnapshot()
        val access = http.bind(session)
        val before = prefs.value
        val request = body(before) ?: return null
        val mine = synchronized(generation) { generation.incrementAndGet().also { unanswered += it } }
        prefs.value = local(before)
        try {
            val saved = writes.withLock {
                if (store.revision != revision) throw CancellationException("The signed-in account changed.")
                access.call { base, client -> UsersApi(base, client).updatePreferences(request) }.toModel()
            }
            if (store.revision != revision) throw CancellationException("The signed-in account changed.")
            cache(revision, saved)
            prefs.setIfLatest(mine, saved)
            return saved
        } catch (e: Exception) {
            prefs.setIfLatest(mine, before)
            throw e
        } finally {
            synchronized(generation) { unanswered -= mine }
        }
    }

    private fun MutableStateFlow<PlaybackPreferences>.setIfLatest(expected: Int, value: PlaybackPreferences) {
        synchronized(generation) {
            if (generation.get() == expected) this.value = value
        }
    }

    /** The defaults, with the audio and subtitle preferences last heard for this account, which offline plays use. */
    private fun cachedPreferences(): PlaybackPreferences {
        val session = store.session() ?: return PlaybackPreferences()
        val saved = session.server.subtitlePreferences?.takeIf { it.userId == session.account?.userId && it.baseUrl == session.server.baseUrl }
            ?: return PlaybackPreferences()
        return PlaybackPreferences(
            subtitles = SubtitlePreferences(
                saved.languages, SubtitleMode.entries.firstOrNull { it.id == saved.mode } ?: SubtitleMode.Off, saved.automaticDownload, saved.foreignAudio,
                size = SubtitleSize.byId(saved.size),
            ),
            audio = AudioPreferences(saved.audioLanguages, SoundLevel.byId(saved.dialogueBoost), SoundLevel.byId(saved.reduceLoudSounds)),
        )
    }

    private suspend fun cache(revision: Long, value: PlaybackPreferences, expectedGeneration: Int? = null) {
        val session = store.session() ?: return
        val user = session.account ?: return
        val subtitles = value.subtitles
        store.updateAndSave { current ->
            if (store.revision != revision || (expectedGeneration != null && generation.get() != expectedGeneration)) current else current.withServer(session.server.id) { server ->
                server.copy(subtitlePreferences = StoredSubtitlePreferences(
                    user.userId, server.baseUrl, subtitles.languages, subtitles.mode.id, subtitles.automaticDownload, subtitles.foreignAudio, value.audio.languages,
                    size = subtitles.size.id.takeIf { subtitles.size != SubtitleSize.Normal },
                    dialogueBoost = value.audio.dialogueBoost.id.takeIf { value.audio.dialogueBoost != SoundLevel.Off },
                    reduceLoudSounds = value.audio.reduceLoudSounds.id.takeIf { value.audio.reduceLoudSounds != SoundLevel.Off },
                ))
            }
        }
    }
}

/**
 * The subtitle fields [after] changes from [before], or null for none. A
 * changed choice sends the mode (and, from [AUDIO_LANGUAGES_API_LEVEL],
 * foreignAudio); an unchanged one sends neither, since a mode sent counts as
 * chosen.
 */
internal fun subtitlePatch(before: SubtitlePreferences, after: SubtitlePreferences, apiLevel: Int): UpdateSubtitlePreferences? {
    val features = ServerFeatures(apiLevel)
    val flag = features.audioLanguages
    val choiceChanged = if (flag) before.choice != after.choice else before.mode != after.mode
    val patch = UpdateSubtitlePreferences(
        automaticDownload = after.automaticDownload.takeIf { it != before.automaticDownload },
        foreignAudio = after.foreignAudio.takeIf { flag && choiceChanged },
        languages = after.languages.takeIf { it != before.languages },
        mode = after.mode.id.takeIf { choiceChanged },
        // Older servers refuse a size.
        propertySize = after.size.id.takeIf { features.subtitleSize && it != before.size.id },
    )
    return patch.takeIf { it != UpdateSubtitlePreferences() }
}

/** The one sound field [setting] sends, at [level]; the other stays out of the request. */
internal fun soundPatch(setting: SoundSetting, level: SoundLevel): UpdateAudioPreferences = when (setting) {
    SoundSetting.DialogueBoost -> UpdateAudioPreferences(dialogueBoost = level.id)
    SoundSetting.ReduceLoudSounds -> UpdateAudioPreferences(reduceLoudSounds = level.id)
}

internal fun Preferences.toModel() = PlaybackPreferences(
    skip = PlaybackPreferences.DEFAULT_SKIP + skip.mapNotNull { (k, v) ->
        val kind = segmentKind(k) ?: return@mapNotNull null
        val mode = skipMode(v) ?: return@mapNotNull null
        kind to mode
    },
    autoplayNext = autoplayNext,
    subtitles = subtitles?.let { value -> SubtitlePreferences(
        languages = value.languages,
        mode = SubtitleMode.entries.firstOrNull { it.id == value.mode } ?: SubtitleMode.Off,
        automaticDownload = value.automaticDownload,
        foreignAudio = value.foreignAudio == true,
        size = SubtitleSize.byId(value.propertySize),
    ) } ?: SubtitlePreferences(),
    // Servers before audio languages send none: every file plays its default track.
    // Servers before the sound settings send neither: Off.
    audio = AudioPreferences(audio?.languages.orEmpty(), SoundLevel.byId(audio?.dialogueBoost), SoundLevel.byId(audio?.reduceLoudSounds)),
)
