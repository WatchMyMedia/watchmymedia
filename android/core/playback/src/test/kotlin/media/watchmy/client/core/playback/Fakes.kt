package media.watchmy.client.core.playback

import androidx.media3.common.Player
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.CancellableContinuation
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Delay
import kotlinx.coroutines.DisposableHandle
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.InternalCoroutinesApi
import kotlinx.coroutines.Runnable
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestCoroutineScheduler
import kotlinx.coroutines.test.TestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import media.watchmy.client.core.playback.player.LoadLog
import media.watchmy.client.core.playback.player.MediaPlayer
import media.watchmy.client.core.playback.player.PlayerFailure
import media.watchmy.client.core.playback.player.PlayerPhase
import media.watchmy.client.core.playback.player.PlayerSource
import media.watchmy.client.core.playback.player.Stalls
import media.watchmy.client.core.playback.player.TextSelection
import media.watchmy.client.core.playback.profile.ProfileProvider
import media.watchmy.client.core.playback.session.MediaSessionHost
import media.watchmy.client.core.playback.watchnext.WatchNext
import media.watchmy.client.core.playback.watchnext.WatchNextEntry
import media.watchmy.client.model.AudioOption
import media.watchmy.client.model.AudioPassthrough
import media.watchmy.client.model.ClientInfo
import media.watchmy.client.model.DecisionRequest
import media.watchmy.client.model.DecisionSubtitle
import media.watchmy.client.model.DevicePlayback
import media.watchmy.client.model.MediaToken
import media.watchmy.client.model.OnlineSubtitles
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.PlayState
import media.watchmy.client.model.PlaybackDecision
import media.watchmy.client.model.PlaybackGateway
import media.watchmy.client.model.PlaybackMode
import media.watchmy.client.model.PlaybackPreferences
import media.watchmy.client.model.PlaybackProfile
import media.watchmy.client.model.PlaybackProgress
import media.watchmy.client.model.PlayerEvent
import media.watchmy.client.model.PlayerUiState
import media.watchmy.client.model.PreferencesRepository
import media.watchmy.client.model.ProgressReply
import media.watchmy.client.model.ProgressReport
import media.watchmy.client.model.SegmentKind
import media.watchmy.client.model.Segment
import media.watchmy.client.model.SkipMode
import media.watchmy.client.model.StreamProtocol
import media.watchmy.client.model.StreamQuality
import media.watchmy.client.model.StreamVideo
import media.watchmy.client.model.SubtitleSize
import media.watchmy.client.model.Trickplay
import media.watchmy.client.model.UpNext

/** Virtual time from the test scheduler. */
@OptIn(ExperimentalCoroutinesApi::class)
class TestClock(private val scheduler: TestCoroutineScheduler) : Clock {
    override fun elapsedMs(): Long = scheduler.currentTime

    override fun wallMs(): Long = WALL_START + scheduler.currentTime

    companion object {
        const val WALL_START = 1_800_000_000_000L
    }
}

class FakeGateway(private val clock: Clock) : PlaybackGateway {
    val decisions = mutableListOf<DecisionRequest>()
    var decide: (DecisionRequest) -> PlaybackDecision = { error("no decision set") }
    val reports = mutableListOf<ProgressReport>()
    var reply: (ProgressReport) -> ProgressReply = { ProgressReply(completed = false, stopMessage = null, newPlayId = null) }
    var tokenLifetimeMs = 6 * 3_600_000L
    var tokens = 0
    val stoppedSessions = mutableListOf<String>()

    /** Set, decisions wait for it: a request still out. */
    var hold: CompletableDeferred<Unit>? = null

    /** Set, decisions come with a media token, as from a level-28 server: "dec1", "dec2"… */
    var tokenWithDecision = false
    var decisionTokens = 0

    override suspend fun decide(request: DecisionRequest): PlaybackDecision {
        decisions += request
        hold?.await()
        val decision = decide.invoke(request)
        if (!tokenWithDecision || decision.mediaToken != null) return decision
        return decision.copy(mediaToken = MediaToken("dec${++decisionTokens}", clock.wallMs() + tokenLifetimeMs, serverUrl = "http://srv"))
    }

    /** Set, a report's answer waits for it: a slow connection. */
    var holdReport: CompletableDeferred<Unit>? = null

    override suspend fun reportProgress(report: ProgressReport): ProgressReply {
        reports += report
        holdReport?.await()
        return reply(report)
    }

    /** Set, token requests fail with it. */
    var tokenError: Exception? = null
    var tokenCalls = 0

    override suspend fun mediaToken(): MediaToken {
        tokenCalls++
        tokenError?.let { throw it }
        return MediaToken("tok${++tokens}", clock.wallMs() + tokenLifetimeMs, serverUrl = "http://srv")
    }

    override suspend fun stopSession(sessionId: String) {
        stoppedSessions += sessionId
    }

    /** What a subtitle search finds; null is a server without a provider. */
    var online: OnlineSubtitles? = null
    val searches = mutableListOf<Long>()
    val downloads = mutableListOf<String>()
    var download: (String) -> String = { error("no download set") }
    val automaticCalls = mutableListOf<String>()
    val automaticCancellations = mutableListOf<String>()
    var automatic: suspend () -> DecisionSubtitle? = { null }
    override suspend fun automaticSubtitle(fileId: Long, playId: String): DecisionSubtitle? {
        automaticCalls += playId
        return automatic()
    }
    override suspend fun cancelAutomaticSubtitle(fileId: Long, playId: String) { automaticCancellations += playId }

    override suspend fun searchSubtitles(fileId: Long): OnlineSubtitles? {
        searches += fileId
        return online
    }

    override suspend fun downloadSubtitle(fileId: Long, resultId: String): String {
        downloads += resultId
        return download(resultId)
    }

    /** Each timing call: "put s3 400", "put s3 400 everyone", "delete s3". */
    val timingCalls = mutableListOf<String>()

    /** Set, the next timing call fails with it. */
    var timingError: Exception? = null

    /** What a Reset gets back: the timing saved for everyone, else 0. */
    var sharedTiming = 0L

    override suspend fun setSubtitleTiming(fileId: Long, trackId: String, timingMs: Long, everyone: Boolean): media.watchmy.client.model.SavedTiming {
        timingCalls += "put $trackId $timingMs" + if (everyone) " everyone" else ""
        timingError?.let { timingError = null; throw it }
        if (everyone) sharedTiming = timingMs
        return media.watchmy.client.model.SavedTiming(timingMs, shared = everyone && timingMs != 0L)
    }

    override suspend fun resetSubtitleTiming(fileId: Long, trackId: String): media.watchmy.client.model.SavedTiming {
        timingCalls += "delete $trackId"
        timingError?.let { timingError = null; throw it }
        return media.watchmy.client.model.SavedTiming(sharedTiming, shared = sharedTiming != 0L)
    }
}

/** True while a task of an [OffMainDispatcher] runs: what the app's IO threads are to the player. */
private val offMain = ThreadLocal.withInitial { false }

/**
 * The controllers' IO dispatcher in tests: [delegate]'s virtual time, with
 * every task it runs marked as off the main thread, so a [FakeMediaPlayer]
 * fails there as ExoPlayer does ("Player is accessed on the wrong thread").
 * With one dispatcher for both, a read of the player inside `withContext(io)`
 * went unnoticed.
 */
@OptIn(ExperimentalCoroutinesApi::class, InternalCoroutinesApi::class)
class OffMainDispatcher(private val delegate: TestDispatcher) : CoroutineDispatcher(), Delay {
    override fun dispatch(context: CoroutineContext, block: Runnable) {
        delegate.dispatch(context, Runnable {
            val was = offMain.get()
            offMain.set(true)
            try {
                block.run()
            } finally {
                offMain.set(was)
            }
        })
    }

    override fun scheduleResumeAfterDelay(timeMillis: Long, continuation: CancellableContinuation<Unit>) =
        (delegate as Delay).scheduleResumeAfterDelay(timeMillis, continuation)

    override fun invokeOnTimeout(timeMillis: Long, block: Runnable, context: CoroutineContext): DisposableHandle =
        (delegate as Delay).invokeOnTimeout(timeMillis, block, context)
}

/**
 * A player whose position runs with virtual time while it is ready and
 * playing. Tests move it between phases with [buffer], [ready] and [end].
 * Like ExoPlayer it throws when called from an [OffMainDispatcher]'s tasks.
 */
class FakeMediaPlayer(private val clock: Clock) : MediaPlayer {
    override val media3: Player? = null

    /** What ExoPlayer does on a call from another thread than its own. */
    private fun onItsThread() = check(!offMain.get()) { "Player is accessed on the wrong thread" }
    private var listener: MediaPlayer.Listener? = null
    val loads = mutableListOf<PlayerSource>()
    val seeks = mutableListOf<Long>()
    var text: TextSelection = TextSelection.Off
    var audioOrdinal: Int? = null
    var playsAudio: (Int) -> Boolean = { true }
    var bufferAheadMs = 30_000L
    var readyOnLoad = true
    var renderOnReady = true
    /** Allows an initial frame without a frame from a prepared replacement. */
    var renderOnLoad: (Int) -> Boolean = { renderOnReady }
    var failNextLoad: Exception? = null
    var released = false
    var liveSeeks = 0
    val liveTokens = mutableListOf<MediaToken>()
    override var liveOffsetMs: Long? = null
        get() = field.also { onItsThread() }
    override var liveWindowDurationMs: Long? = null
        get() = field.also { onItsThread() }
    override var endedEventDurationMs: Long? = null
        get() = field.also { onItsThread() }
    override fun seekToLiveEdge() { onItsThread(); liveSeeks++; change { anchorPos = 0 } }
    override fun updateMediaToken(token: MediaToken) { liveTokens += token }

    override var phase = PlayerPhase.Idle
        get() = field.also { onItsThread() }
        private set
    override var playWhenReady = false
        get() = field.also { onItsThread() }
        private set
    private var anchorPos = 0L
    private var anchorAt = 0L

    /** A player that doesn't move even when ready: its sound has run out, or playback is held. */
    var frozen = false
        set(value) = change { field = value }

    override val positionMs: Long
        get() = if (phase == PlayerPhase.Ready && playWhenReady && !frozen && !scrubbing) anchorPos + (clock.elapsedMs() - anchorAt) else anchorPos

    override val bufferedPositionMs: Long get() = positionMs + bufferAheadMs

    override var throughputBps: Long? = null
        get() = field.also { onItsThread() }
    override var transfer: media.watchmy.client.core.playback.player.TransferSample? = null
        get() = field.also { onItsThread() }

    /** What the player counted since its last load; tests set it. */
    override var stalls = Stalls()
        get() = field.also { onItsThread() }

    /** The video's frame rate as the player read it; tests set it with [readFrameRate]. */
    override var frameRate: Float? = null
        get() = field.also { onItsThread() }
        private set

    private fun change(block: () -> Unit) {
        onItsThread()
        anchorPos = positionMs
        anchorAt = clock.elapsedMs()
        block()
        listener?.onChanged()
    }

    override fun setListener(listener: MediaPlayer.Listener?) {
        this.listener = listener
    }

    /** Who is told of the loads the player tries again by itself; null while nobody asks. */
    var loadLog: LoadLog? = null
        private set

    /** Who that was as each load began. */
    val loadLogs = mutableListOf<LoadLog?>()

    override fun watchLoads(log: LoadLog?) {
        onItsThread()
        loadLog = log
    }

    /** Set, a seek leaves it buffering until [ready], as ExoPlayer is after one. */
    var buffersOnSeek = false

    override fun load(source: PlayerSource) {
        onItsThread()
        failNextLoad?.let { failure ->
            failNextLoad = null
            throw failure
        }
        loads += source
        loadLogs += loadLog
        scrubbing = false
        text = source.text
        timings.clear()
        source.subtitles.forEach { timings[it.id] = it.timingMs }
        audioOrdinal = source.audioOrdinal
        stalls = Stalls()
        change {
            anchorPos = source.startPositionMs
            playWhenReady = source.playWhenReady
            phase = if (readyOnLoad) PlayerPhase.Ready else PlayerPhase.Buffering
        }
        if (readyOnLoad && renderOnLoad(loads.size)) listener?.onFirstFrame()
    }

    override fun play() = change { playWhenReady = true }

    override fun pause() = change { playWhenReady = false }

    override fun seekTo(positionMs: Long) {
        seeks += positionMs
        change {
            anchorPos = positionMs
            if (phase == PlayerPhase.Ended) phase = PlayerPhase.Ready
            if (buffersOnSeek) phase = PlayerPhase.Buffering
        }
    }

    override var canScrub = true

    /** In Media3's scrubbing mode: as there, playback holds and a load turns it off. */
    var scrubbing = false
        private set

    override fun setScrubbing(on: Boolean) = change { scrubbing = on }

    override fun selectText(selection: TextSelection) {
        onItsThread()
        text = selection
    }

    /** Each side-loaded track's timing, as the controller last set it (or loaded it). */
    val timings = mutableMapOf<String, Long>()

    override fun setSubtitleTiming(id: String, timingMs: Long) {
        onItsThread()
        timings[id] = timingMs
    }

    override fun selectAudio(ordinal: Int): Boolean {
        onItsThread()
        return playsAudio(ordinal).also { if (it) audioOrdinal = ordinal }
    }

    override fun stop() = change { phase = PlayerPhase.Idle }

    override fun release() {
        onItsThread()
        released = true
    }

    fun buffer() = change { phase = PlayerPhase.Buffering }

    fun ready() {
        change { phase = PlayerPhase.Ready }
        if (renderOnReady) listener?.onFirstFrame()
    }

    fun renderFrame() { listener?.onFirstFrame() }

    fun end() = change { phase = PlayerPhase.Ended }

    fun readFrameRate(rate: Float?) = change { frameRate = rate }

    /** ExoPlayer is idle by the time it tells of the error it stopped on; a subtitle it can't load stops nothing. */
    fun fail(failure: PlayerFailure) {
        if (failure.kind != PlayerFailure.Kind.Subtitle) {
            anchorPos = positionMs
            phase = PlayerPhase.Idle
        }
        listener?.onError(failure)
    }

    /** The load's audio ordinal couldn't be selected (ExoMediaPlayer's tracks didn't line up). */
    fun audioUnavailable() {
        listener?.onAudioUnavailable()
    }
}

class FakePreferences(initial: PlaybackPreferences = PlaybackPreferences()) : PreferencesRepository {
    override val playback = MutableStateFlow(initial)
    override val quality = MutableStateFlow(StreamQuality.Original)
    override val autoQuality = MutableStateFlow(true)
    override val qualityCap = MutableStateFlow<StreamQuality?>(null)

    override suspend fun refresh() = Unit

    override suspend fun setSkip(kind: SegmentKind, mode: SkipMode) = playback.update { it.copy(skip = it.skip + (kind to mode)) }

    override suspend fun setAutoplayNext(enabled: Boolean) = playback.update { it.copy(autoplayNext = enabled) }

    override suspend fun setQuality(quality: StreamQuality) {
        this.quality.value = quality
    }

    override val device = MutableStateFlow(DevicePlayback())

    override suspend fun setMobileQuality(quality: StreamQuality?) = device.update { it.copy(mobileQuality = quality) }

    override suspend fun setMatchFrameRate(enabled: Boolean) = device.update { it.copy(matchFrameRate = enabled) }

    override suspend fun setAudioPassthrough(mode: AudioPassthrough) = device.update { it.copy(audioPassthrough = mode) }

    override suspend fun setSubtitleSize(size: SubtitleSize) = device.update { it.copy(subtitleSize = size) }

    /** Set, the next sound change fails with it, and the level stays. */
    var soundError: Exception? = null

    override suspend fun setSound(setting: media.watchmy.client.model.SoundSetting, level: media.watchmy.client.model.SoundLevel) {
        soundError?.let { soundError = null; throw it }
        playback.update { it.copy(audio = it.audio.with(setting, level)) }
    }
}

class FakeWatchNext : WatchNext {
    val updates = mutableListOf<WatchNextEntry>()
    val removals = mutableListOf<Long>()

    override fun update(entry: WatchNextEntry) {
        updates += entry
    }

    override fun remove(fileId: Long) {
        removals += fileId
    }
}

class FakeVisibility : AppVisibility {
    private var listener: ((Boolean) -> Unit)? = null

    override fun observe(onChange: (visible: Boolean) -> Unit): AutoCloseable {
        listener = onChange
        return AutoCloseable { listener = null }
    }

    fun set(visible: Boolean) = listener?.invoke(visible)
}

val CLIENT = ClientInfo("device-1", "Living room", "WatchMyMedia for Android TV", "androidtv", "0.1.0")

val TV_PROFILE = PlaybackProfile(
    name = "androidtv",
    containers = listOf("mkv", "mp4", "webm", "mpegts"),
    videoCodecs = listOf("h264", "hevc"),
    audioCodecs = listOf("aac", "mp3", "opus", "flac", "vorbis", "ac3", "eac3"),
    maxWidth = 3840,
    maxHeight = 2160,
    hdr = true,
)

const val MIN = 60_000L

val NEXT = UpNext(fileId = 2, episodeId = 12, showId = 100, showTitle = "Harbor Lights", season = 3, episode = 8, title = "Squall Line", stillPath = null)

val ENGLISH = AudioOption(1, "English · EAC3 5.1 (Default)", "en", true)
val COMMENTARY = AudioOption(2, "English · AAC 2.0 · Commentary", "en", false)

/** Its source from the ID, as the server gives them: "s3" embedded, "x0" a sidecar, "d12" downloaded. */
fun textSub(id: String, format: String = "webvtt", url: String? = "http://srv/api/files/1/subtitles/$id.vtt", language: String? = "en") =
    DecisionSubtitle(
        media.watchmy.client.model.SubtitleOption(
            id, "Sub $id", language, false, burnInOnly = format == "image",
            source = when (id.first()) {
                'x' -> media.watchmy.client.model.SubtitleSource.Sidecar
                'd' -> media.watchmy.client.model.SubtitleSource.Online
                else -> media.watchmy.client.model.SubtitleSource.Embedded
            },
        ),
        format, if (format == "image") null else url,
    )

/** A 50 minute file in a VOD playlist unless told otherwise. */
fun decision(
    playId: String = "a1",
    sessionId: String? = "s1",
    protocol: StreamProtocol = StreamProtocol.Hls,
    vod: Boolean = true,
    url: String = if (protocol == StreamProtocol.File) "http://srv/api/files/1/stream?play=$playId" else "http://srv/api/playback/$sessionId/master.m3u8",
    startMs: Long = 0,
    durationMs: Long = 50 * MIN,
    resumeMs: Long = 0,
    segments: List<Segment> = emptyList(),
    creditsMs: Long = 0,
    watchedAtMs: Long = 46 * MIN,
    upNextMs: Long = 0,
    next: UpNext? = null,
    subtitles: List<DecisionSubtitle> = emptyList(),
    burnInSubtitleId: String? = null,
    audio: List<AudioOption> = listOf(ENGLISH, COMMENTARY),
    selectedAudio: Int? = 1,
    mode: PlaybackMode = if (protocol == StreamProtocol.File) PlaybackMode.Direct else PlaybackMode.Remux,
    video: StreamVideo? = null,
    autoStep: StreamQuality? = null,
    bitrate: Long = 0,
    trickplay: Trickplay? = null,
) = PlaybackDecision(
    mode = mode,
    reasons = emptyList(),
    protocol = protocol,
    vod = vod,
    url = url,
    mimeType = if (protocol == StreamProtocol.Hls) "application/vnd.apple.mpegurl" else "video/x-matroska",
    playId = playId,
    sessionId = if (protocol == StreamProtocol.File) null else sessionId,
    durationMs = durationMs,
    startMs = startMs,
    resumeMs = resumeMs,
    audio = audio,
    selectedAudio = selectedAudio,
    subtitles = subtitles,
    burnInSubtitleId = burnInSubtitleId,
    segments = segments,
    creditsMs = creditsMs,
    watchedAtMs = watchedAtMs,
    upNextMs = upNextMs,
    next = next,
    video = video,
    autoStep = autoStep,
    bitrate = bitrate,
    trickplay = trickplay,
)

/** A controller on fakes and virtual time. */
@OptIn(ExperimentalCoroutinesApi::class)
class Harness(
    preferences: PlaybackPreferences = PlaybackPreferences(),
    lookups: PlaybackLookups = PlaybackLookups.None,
    profileProvider: ProfileProvider = ProfileProvider { TV_PROFILE },
    quality: StreamQuality = StreamQuality.Original,
    stopInBackground: Boolean = false,
) {
    val scheduler = TestCoroutineScheduler()
    private val dispatcher = StandardTestDispatcher(scheduler)
    private val io = OffMainDispatcher(StandardTestDispatcher(scheduler))
    val scope = TestScope(dispatcher)
    val clock = TestClock(scheduler)
    val gateway = FakeGateway(clock)
    val prefs = FakePreferences(preferences).also { it.quality.value = quality }
    val player = FakeMediaPlayer(clock)
    val watchNext = FakeWatchNext()
    val visibility = FakeVisibility()
    val stillWatching = StillWatching(clock)

    /** On mobile data (a metered network). */
    var metered = false
    val controller = RealPlaybackController(
        gateway = gateway,
        preferences = prefs,
        client = CLIENT,
        profileProvider = profileProvider,
        playerFactory = { player },
        stillWatching = stillWatching,
        watchNext = watchNext,
        sessions = MediaSessionHost.None,
        visibility = visibility,
        lookups = lookups,
        network = { metered },
        clock = clock,
        dispatcher = dispatcher,
        io = io,
        stopInBackground = stopInBackground,
    )
    val events = mutableListOf<PlayerEvent>()

    init {
        scope.backgroundScope.launch { controller.events.collect { events += it } }
        scope.runCurrent()
    }

    val state: PlayerUiState get() = controller.state.value

    val progress: PlaybackProgress get() = controller.progress.value

    val states: List<PlayState> get() = gateway.reports.map { it.state }

    fun run() = scope.runCurrent()

    fun advance(ms: Long) {
        scope.advanceTimeBy(ms)
        scope.runCurrent()
    }

    /** Starts [request] with every decision request answered by [answer]. */
    fun start(request: PlayRequest = PlayRequest(1, null, "Harbor Lights", "S03 E07 · The Long Dark"), answer: (DecisionRequest) -> PlaybackDecision) {
        gateway.decide = answer
        controller.start(request)
        run()
    }

    fun start(request: PlayRequest = PlayRequest(1, null, "Harbor Lights", "S03 E07 · The Long Dark"), d: PlaybackDecision) = start(request) { d }

    fun release() {
        controller.release()
        run()
    }
}
