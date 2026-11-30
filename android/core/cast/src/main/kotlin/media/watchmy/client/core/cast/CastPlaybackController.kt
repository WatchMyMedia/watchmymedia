package media.watchmy.client.core.cast

import androidx.media3.common.Player
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.AudioOption
import media.watchmy.client.model.CastGateway
import media.watchmy.client.model.ClientInfo
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.PlaybackController
import media.watchmy.client.model.PlaybackProgress
import media.watchmy.client.model.PlayerEvent
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.PlayerUiState
import media.watchmy.client.model.PreferencesRepository
import media.watchmy.client.model.Segment
import media.watchmy.client.model.SkipPrompt
import media.watchmy.client.model.StreamQuality
import media.watchmy.client.model.SubtitleOption
import media.watchmy.client.model.UpNext
import media.watchmy.client.model.UpNextPrompt
import media.watchmy.client.model.audioTrackLabel
import media.watchmy.client.model.subtitleTrackLabel
import media.watchmy.client.model.STOPPED_BY_ADMIN
import media.watchmy.client.model.automaticStepNote
import media.watchmy.client.model.playbackModeOf
import media.watchmy.client.model.segmentKindOf
import media.watchmy.client.model.skipLabel
import media.watchmy.client.model.PlayerSound
import media.watchmy.client.model.ServerFeatures
import media.watchmy.client.model.SoundFailure
import media.watchmy.client.model.SoundLevel
import media.watchmy.client.model.SoundSetting
import media.watchmy.client.model.SubtitleTimingState
import media.watchmy.client.model.TIMING_SETTLE_MS
import media.watchmy.client.model.TrackTiming

/**
 * The TV's play as a remote: the receiver runs the play
 * and its rules (heartbeats, Skip, Next Episode, Still watching); this only
 * turns its MEDIA_STATUS and `state` messages into [PlayerUiState] and the
 * viewer's taps into commands, so the phone's player screen renders it as
 * it renders the local player. One for the app; [attach] and [detach]
 * follow the Cast session.
 *
 * Everything runs on [dispatcher] (the main thread in the app, where the Cast
 * SDK calls back); server calls run on [io].
 */
class CastPlaybackController(
    private val gateway: CastGateway,
    private val preferences: PreferencesRepository,
    /** This phone, named in LOAD as who cast. */
    private val client: () -> ClientInfo,
    private val elapsedMs: () -> Long = { System.nanoTime() / 1_000_000 },
    dispatcher: CoroutineDispatcher = Dispatchers.Main,
    private val io: CoroutineDispatcher = Dispatchers.IO,
) : PlaybackController {
    private val scope = CoroutineScope(SupervisorJob() + dispatcher)

    private val _state = MutableStateFlow(PlayerUiState())
    override val state: StateFlow<PlayerUiState> = _state.asStateFlow()

    private val _progress = MutableStateFlow(PlaybackProgress())
    override val progress: StateFlow<PlaybackProgress> = _progress.asStateFlow()

    private val _events = MutableSharedFlow<PlayerEvent>(extraBufferCapacity = 8)
    override val events: Flow<PlayerEvent> = _events.asSharedFlow()

    override val player: StateFlow<Player?> = MutableStateFlow<Player?>(null).asStateFlow()

    private val _nowPlaying = MutableStateFlow<PlayRequest?>(null)

    /** What the TV is playing, as a request that reopens it; null when nothing is. */
    val nowPlaying: StateFlow<PlayRequest?> = _nowPlaying.asStateFlow()

    private var link: SharedLink? = null
    private var request: PlayRequest? = null
    private var remote: StateMessage? = null
    private var status: ReceiverStatus? = null
    private var loading = false
    private var error: String? = null
    private var loadJob: Job? = null

    /** A seek not yet reflected in MEDIA_STATUS: the scrubber shows it meanwhile. */
    private var pendingSeek: Long? = null

    /** Automatic's switch note while it shows, and what clears it. */
    private var note: String? = null
    private var noteJob: Job? = null

    /** A sound row whose change is saved and with the TV, until it plays on with it ([soundJob]). */
    private var soundBusy: SoundSetting? = null
    private var soundWanted: SoundLevel? = null
    private var soundFailure: SoundFailure? = null
    private var soundJob: Job? = null

    /** The TV's tracks' timings as moved from here, by file and track; the TV's own say until then. */
    private val timings = HashMap<Pair<Long, String>, TrackTiming>()
    private var timingSave: Job? = null
    private var timingRetry: (() -> Unit)? = null

    private val features: ServerFeatures get() = ServerFeatures(gateway.apiLevel())

    private val listener = object : SharedLink.Listener {
        override fun onStatus(status: ReceiverStatus) = onReceiverStatus(status)

        override fun onState(state: StateMessage) = onReceiverState(state)
    }

    /** A Cast session started or resumed, as this remote's alone. */
    fun attach(link: ReceiverLink) = attach(SharedLink(link, elapsedMs))

    /**
     * A Cast session started or resumed, shared with the live remote. What
     * the last session's receiver said goes, as the live remote's does: the
     * TV now may be another, playing something else.
     */
    internal fun attach(link: SharedLink) {
        if (this.link === link) return
        this.link?.stopListening(listener)
        this.link = link
        loadJob?.cancel()
        loading = false
        error = null
        pendingSeek = null
        clearNote()
        remote = null
        status = link.status
        link.state?.let(::onReceiverState)
        link.listen(listener)
        render()
    }

    /** The session ended: the last state stays (for "Continue on this phone"), and nothing is playing. */
    fun detach() {
        loadJob?.cancel()
        loading = false
        link?.stopListening(listener)
        link = null
        _nowPlaying.value = null
        render()
    }

    val connected: Boolean get() = link != null

    // --- commands ---

    override fun start(request: PlayRequest) {
        val l = link ?: run {
            error = "Not connected to a TV."
            render()
            return
        }
        // Already on the TV: open the remote on it rather than starting again.
        if (request.startMs == null && currentFileId() == request.fileId && remote?.phase != StateMessage.ENDED) {
            this.request = merged(request)
            _nowPlaying.value = this.request
            render()
            return
        }
        this.request = request
        remote = null
        status = null
        error = null
        pendingSeek = null
        loading = true
        _nowPlaying.value = request
        render()
        loadJob?.cancel()
        loadJob = scope.launch {
            try {
                val base = l.loadData(gateway, io, client().name)
                if (link !== l) return@launch
                val data = base.copy(
                    fileId = request.fileId,
                    startMs = request.startMs,
                    audioIndex = request.audioIndex,
                    subtitleId = request.subtitleId,
                    subtitleMode = request.subtitleMode.id,
                    quality = preferences.quality.value.id,
                    // The TV draws the person's size, as this phone would.
                    subtitleSize = preferences.playback.value.subtitles.size.id.takeIf { features.subtitleSize },
                )
                l.load(LoadRequest(request.fileId, request.title, request.subtitle, data))
                loading = false
                render()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                loading = false
                error = (e as? ApiException)?.message?.let { "Couldn't cast: $it" } ?: "Couldn't cast to the TV."
                render()
            }
        }
    }

    override fun play() {
        noteUserInput()
        link?.play()
    }

    override fun pause() {
        noteUserInput()
        link?.pause()
    }

    override fun togglePlayPause() {
        when (_state.value.status) {
            PlayerStatus.Playing, PlayerStatus.Buffering -> pause()
            else -> play()
        }
    }

    override fun seekTo(positionMs: Long) {
        val target = positionMs.coerceIn(0, _state.value.durationMs.takeIf { it > 0 } ?: Long.MAX_VALUE)
        pendingSeek = target
        send(CastCommand.Seek(target))
        render()
    }

    override fun seekBy(deltaMs: Long) = seekTo(position() + deltaMs)

    override fun skip() = send(CastCommand.Skip)

    override fun playNext() = send(CastCommand.PlayNext)

    override fun watchCredits() = send(CastCommand.WatchCredits)

    override fun answerStillWatching(keepWatching: Boolean) = send(CastCommand.StillWatching(keepWatching))

    override fun selectAudio(index: Int) = send(CastCommand.Audio(index))

    override fun selectSubtitle(id: String?) = send(CastCommand.Subtitle(id))

    override fun selectQuality(quality: StreamQuality) {
        send(CastCommand.Quality(quality.id))
        // Remembered on this phone, as for its own player.
        scope.launch { runCatching { preferences.setQuality(quality) } }
    }

    /**
     * Saves the person's sound setting here, then has the TV decide again at
     * its position. The row is busy until the TV plays on (or a while has
     * passed), and keeps the old level when the save fails.
     */
    override fun setSound(setting: SoundSetting, level: SoundLevel) {
        noteUserInput()
        if (!features.sound || soundBusy != null || currentFileId() == null) return
        val still = preferences.playback.value.audio.level(setting)
        if (still == level && soundFailure?.setting != setting) return
        soundBusy = setting
        soundWanted = level
        soundFailure = null
        render()
        soundJob?.cancel()
        soundJob = scope.launch {
            try {
                preferences.setSound(setting, level)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                soundBusy = null
                soundFailure = SoundFailure(setting, level, still)
                render()
                return@launch
            }
            send(CastCommand.Sound)
            delay(SOUND_SETTLE_MS)
            soundBusy = null
            render()
        }
    }

    override fun moveSubtitleTiming(deltaMs: Long) {
        noteUserInput()
        val key = timingKey() ?: return
        val before = timing(key)
        val after = before.moved(deltaMs)
        if (after.ms == before.ms) return
        timings[key] = after
        timingRetry = null
        // The TV moves its cues now; this phone saves it once the presses stop.
        send(CastCommand.SubtitleTiming(after.ms))
        timingSave?.cancel()
        timingSave = scope.launch {
            delay(TIMING_SETTLE_MS)
            saveTiming(key)
        }
        render()
    }

    override fun resetSubtitleTiming() {
        noteUserInput()
        val key = timingKey() ?: return
        if (!timing(key).canReset) return
        timingSave?.cancel()
        timingCall(key, retry = ::resetSubtitleTiming) { it.reset(gateway.resetSubtitleTiming(key.first, key.second)) }
    }

    override fun saveSubtitleTimingForEveryone() {
        noteUserInput()
        val key = timingKey() ?: return
        timingSave?.cancel()
        timingCall(key, retry = ::saveSubtitleTimingForEveryone) { it.savedForEveryone(gateway.setSubtitleTiming(key.first, key.second, it.ms, everyone = true)) }
    }

    override fun retrySubtitleTiming() {
        val retry = timingRetry ?: return
        timingRetry = null
        retry()
    }

    /** The file and subtitle track on the TV now, where the server saves timings. */
    private fun timingKey(): Pair<Long, String>? {
        if (!features.subtitleTiming) return null
        val file = currentFileId() ?: return null
        val track = remote?.selectedSubtitle ?: return null
        return file to track
    }

    /** [key]'s timing: as moved here, else as the TV says. */
    private fun timing(key: Pair<Long, String>): TrackTiming = timings[key] ?: run {
        val info = remote?.subtitles?.firstOrNull { it.id == key.second }
        TrackTiming.of(info?.timingMs ?: 0, info?.timingShared == true)
    }

    private suspend fun saveTiming(key: Pair<Long, String>) {
        val sent = timings[key] ?: return
        try {
            val reply = withContext(io) { gateway.setSubtitleTiming(key.first, key.second, sent.ms) }
            timings[key]?.takeIf { it.ms == sent.ms }?.let { timings[key] = it.saved(reply) }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            timings[key] = (timings[key] ?: sent).copy(failed = true)
            timingRetry = { scope.launch { saveTiming(key) } }
        }
        render()
    }

    private fun timingCall(key: Pair<Long, String>, retry: () -> Unit, call: suspend (TrackTiming) -> TrackTiming) {
        val before = timing(key)
        timingRetry = null
        scope.launch {
            try {
                val after = withContext(io) { call(before) }
                timings[key] = after
                if (after.ms != before.ms) send(CastCommand.SubtitleTiming(after.ms))
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                timings[key] = before.copy(failed = true)
                timingRetry = retry
            }
            render()
        }
    }

    /** Throttled ([SharedLink.noteInput]): the player screen calls this on every touch. */
    override fun noteUserInput() {
        link?.noteInput()
    }

    /** Stops the TV's play; leaving the remote screen does not call this. */
    override fun stop() {
        link?.stop()
    }

    /** One remote for the app: the cast service owns it, so a screen's release does nothing. */
    override fun release() {}

    private fun send(command: CastCommand) {
        link?.command(command)
    }

    // --- the receiver's side ---

    private fun onReceiverStatus(s: ReceiverStatus) {
        val before = status
        status = s
        if (pendingSeek != null && before != null && s.positionMs != before.positionMs) pendingSeek = null
        if (s.phase == ReceiverPhase.Idle && s.idleReason == IdleReason.Finished && before?.phase != ReceiverPhase.Idle && remote?.nextEpisode == null) {
            _events.tryEmit(PlayerEvent.Exit)
        }
        render()
    }

    private fun onReceiverState(m: StateMessage) {
        // A Live TV channel is the live remote's (LiveCastController): no file is on the TV.
        if (m.live != null) {
            remote = null
            request = null
            loading = false
            _nowPlaying.value = null
            render()
            return
        }
        val before = remote
        remote = m
        loading = false
        noteStepChange(before, m)
        if (m.phase == StateMessage.IDLE) _nowPlaying.value = null
        val fileId = m.fileId
        if (fileId != null && m.phase != StateMessage.IDLE) {
            val current = request
            val next = if (current?.fileId == fileId) merged(current) else PlayRequest(fileId, title = m.title.orEmpty(), subtitle = m.subtitle, backdropPath = current?.backdropPath)
            request = next
            _nowPlaying.value = next
            if (before?.fileId != null && before.fileId != fileId) {
                pendingSeek = null
                _events.tryEmit(PlayerEvent.StartedNext(fileId))
            }
        }
        if (m.phase != before?.phase && (m.phase == StateMessage.ENDED || m.phase == StateMessage.STOPPED)) {
            _events.tryEmit(PlayerEvent.Exit)
        }
        render()
    }

    /** Reflect the receiver's Automatic step change on the phone for a few seconds. */
    private fun noteStepChange(before: StateMessage?, m: StateMessage) {
        if (before == null || m.quality != StreamQuality.Auto.id || before.fileId != m.fileId) return
        val was = StreamQuality.byId(before.autoStep) ?: return
        val now = StreamQuality.byId(m.autoStep) ?: return
        if (now == was) return
        note = automaticStepNote(was, now)
        noteJob?.cancel()
        noteJob = scope.launch {
            delay(NOTE_MS)
            note = null
            render()
        }
    }

    private fun clearNote() {
        noteJob?.cancel()
        note = null
    }

    private fun merged(r: PlayRequest): PlayRequest {
        val m = remote ?: return r
        return r.copy(title = m.title?.takeIf { it.isNotBlank() } ?: r.title, subtitle = m.subtitle ?: r.subtitle)
    }

    private fun currentFileId(): Long? = remote?.fileId?.takeIf { remote?.phase != StateMessage.IDLE } ?: status?.fileId

    /** The file position now. */
    private fun position(): Long {
        pendingSeek?.let { return it }
        val s = status ?: return request?.startMs ?: 0
        return (remote?.offsetMs ?: 0) + s.positionMs
    }

    private fun render() {
        val r = remote
        val s = status
        val req = request
        val durationMs = r?.durationMs?.takeIf { it > 0 } ?: s?.durationMs ?: 0
        val quality = StreamQuality.byId(r?.quality) ?: preferences.quality.value
        val segments = r?.segments.orEmpty().mapNotNull { it.toModel() }
        val shownError = error ?: r?.error?.takeIf { r.phase == StateMessage.ERROR }
        val status = when {
            shownError != null -> PlayerStatus.Error
            loading -> PlayerStatus.Loading
            r?.phase == StateMessage.ENDED -> PlayerStatus.Ended
            r?.phase == StateMessage.LOADING -> PlayerStatus.Loading
            s == null -> PlayerStatus.Loading
            else -> when (s.phase) {
                ReceiverPhase.Playing -> PlayerStatus.Playing
                ReceiverPhase.Paused -> PlayerStatus.Paused
                ReceiverPhase.Buffering -> PlayerStatus.Buffering
                ReceiverPhase.Loading -> PlayerStatus.Loading
                ReceiverPhase.Idle -> when (s.idleReason) {
                    IdleReason.Finished -> PlayerStatus.Ended
                    IdleReason.Error -> PlayerStatus.Error
                    else -> if (r?.phase == StateMessage.PLAYING) PlayerStatus.Paused else PlayerStatus.Loading
                }
            }
        }
        _progress.value = PlaybackProgress(position().coerceIn(0, durationMs.takeIf { it > 0 } ?: Long.MAX_VALUE), durationMs)
        _state.value = PlayerUiState(
            status = status,
            title = r?.title?.takeIf { it.isNotBlank() } ?: req?.title.orEmpty(),
            subtitle = r?.subtitle ?: req?.subtitle,
            backdropPath = req?.backdropPath,
            durationMs = durationMs,
            segments = segments,
            skip = r?.skip?.let { skip -> skipPrompt(skip, segments) },
            nextEpisode = r?.nextEpisode?.toModel(),
            upNext = r?.upNext?.let { UpNextPrompt(it.toModel(), countdownMs = it.secondsLeft?.let { sec -> sec * 1000L }) },
            askStillWatching = r?.stillWatching == true,
            audio = r?.audio.orEmpty().map { it.toModel() },
            selectedAudio = r?.selectedAudio,
            subtitles = r?.subtitles.orEmpty().map { it.toModel() },
            selectedSubtitle = r?.selectedSubtitle,
            quality = quality,
            qualities = StreamQuality.offered(preferences.autoQuality.value, preferences.qualityCap.value),
            autoStep = StreamQuality.byId(r?.autoStep)?.takeIf { quality == StreamQuality.Auto && it != StreamQuality.Auto },
            mode = playbackModeOf(r?.mode),
            note = note,
            sound = if (features.sound && r?.fileId != null) {
                val busy = soundBusy
                val wanted = soundWanted
                val audio = preferences.playback.value.audio.let { if (busy != null && wanted != null) it.with(busy, wanted) else it }
                PlayerSound(audio.dialogueBoost, audio.reduceLoudSounds, busy = busy, failed = soundFailure)
            } else null,
            timing = timingKey()?.let { key ->
                val t = timing(key)
                val info = r?.subtitles?.firstOrNull { it.id == key.second }
                SubtitleTimingState(
                    trackId = key.second, ms = t.ms, shared = t.shared, own = t.own, canReset = t.canReset, resetsToShared = t.resetsToShared,
                    savedForEveryone = t.savedForEveryone, burnedIn = info?.burnInOnly == true || info?.format == "image", saveFailed = t.failed,
                )
            },
            stopMessage = r?.stopMessage?.takeIf { r.phase == StateMessage.STOPPED }
                ?: if (r?.phase == StateMessage.STOPPED) STOPPED_BY_ADMIN else null,
            error = shownError ?: if (status == PlayerStatus.Error) "The TV couldn't play this." else null,
        )
    }

    companion object {
        /** Input reaches the receiver at most this often. */
        const val INPUT_EVERY_MS = 5_000L

        /** How long Automatic's switch note shows. */
        const val NOTE_MS = 5_000L

        /** A sound row stays busy this long after the TV was told: about the time it takes to decide and play on. */
        const val SOUND_SETTLE_MS = 3_000L

        private fun SegmentInfo.toModel() = segmentKindOf(kind)?.let { Segment(it, startMs, endMs, final == true) }

        private fun skipPrompt(skip: SkipInfo, segments: List<Segment>): SkipPrompt? {
            val kind = segmentKindOf(skip.kind) ?: return null
            val segment = segments.firstOrNull { it.kind == kind && it.endMs == skip.endMs } ?: Segment(kind, 0, skip.endMs)
            return SkipPrompt(segment, skipLabel(kind), autoProgress = null)
        }

        private fun UpNextInfo.toModel() = UpNext(
            fileId = fileId,
            episodeId = 0,
            showId = 0,
            showTitle = showTitle,
            season = seasonNumber,
            episode = episodeNumber,
            title = title,
            stillPath = stillPathOf(stillUrl),
        )

        /**
         * The artwork path in an image URL (".../api/images/w300/abc.jpg?access_token=…" → "/abc.jpg"),
         * so the screens size it as they do the server's own paths.
         */
        internal fun stillPathOf(url: String?): String? {
            val path = url?.substringBefore('?') ?: return null
            val at = path.indexOf("/api/images/").takeIf { it >= 0 } ?: return null
            val rest = path.substring(at + "/api/images/".length)
            return rest.substringAfter('/', "").takeIf { it.isNotBlank() }?.let { "/$it" }
        }

        // A receiver that names tracks itself (the TV app) sends the label as the title, with no codec.
        private fun AudioInfo.toModel() = AudioOption(
            index = index,
            label = if (codec.isBlank()) title ?: language ?: "Track ${index + 1}" else audioTrackLabel(language, codec, channels, title, default),
            language = language,
            isDefault = default,
        )

        private fun SubtitleInfo.toModel() = SubtitleOption(
            id = id,
            label = subtitleTrackLabel(language, title, forced == true),
            language = language,
            forced = forced == true,
            burnInOnly = burnInOnly == true || format == "image",
            format = if (format == "ass") "ASS" else null,
        )
    }
}
