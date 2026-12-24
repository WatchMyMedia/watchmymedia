package media.watchmy.client.core.playback

import androidx.media3.common.Player
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import media.watchmy.client.core.playback.player.MediaPlayer
import media.watchmy.client.core.playback.player.PlayerFailure
import media.watchmy.client.core.playback.player.PlayerPhase
import media.watchmy.client.core.playback.player.PlayerSource
import media.watchmy.client.core.playback.player.TextSelection
import media.watchmy.client.core.playback.session.LiveSessionPlayer
import media.watchmy.client.core.playback.session.MediaSessionHost
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.ClientInfo
import media.watchmy.client.model.LIVE_QUALITIES
import media.watchmy.client.model.LiveCapabilities
import media.watchmy.client.model.LiveChange
import media.watchmy.client.model.LivePlaybackController
import media.watchmy.client.model.LivePlaybackGateway
import media.watchmy.client.model.takeoverDue
import media.watchmy.client.model.takeoverPlayRequest
import media.watchmy.client.model.takeoverRecording
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.LivePlayerState
import media.watchmy.client.model.LiveMeasurement
import media.watchmy.client.model.LivePlaybackState
import media.watchmy.client.model.LiveOutputDirective
import media.watchmy.client.model.LiveSession
import media.watchmy.client.model.LiveSessionState
import media.watchmy.client.model.LiveTarget
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.PlaybackProfile
import media.watchmy.client.model.PreferencesRepository
import media.watchmy.client.model.StreamQuality
import media.watchmy.client.model.forLiveTV
import media.watchmy.client.model.liveTVError

/**
 * One owner-bound Live TV player. It has no file gateway, progress reporter,
 * downloads, Cast, Watch Next or finite playback clock. Starts and stops share
 * one lane: a late start is released before the latest selection can tune.
 *
 * Network calls are intentionally not cancelled when a screen or selection
 * changes: cancelling a POST can hide an allocated tuner. Generation checks
 * keep its response off screen and the same lane cleans it up. A lost reply
 * is resolved with its original idempotency key before any new allocation.
 *
 * A change of channel keeps the old picture on screen until the new channel
 * plays ([LivePlayerState.change]). Where the server can
 * ([LiveCapabilities.changes]) the change is one start naming the session
 * being left, and the server keeps that one playing while the new one tunes
 * when it has a tuner and a conversion free ([LiveSession.replacing]): the
 * player keeps reading it ([kept]) until the new one plays, and the server
 * ends it once the player reads the new one. Otherwise the old session is
 * stopped first and its last frame stays. [stay] goes back to the old channel,
 * during the change or after it failed.
 */
class RealLivePlaybackController(
    gateway: LivePlaybackGateway,
    private val preferences: PreferencesRepository,
    private val client: ClientInfo,
    private val playerFactory: () -> MediaPlayer,
    private val sessions: MediaSessionHost = MediaSessionHost.None,
    private val visibility: AppVisibility = AppVisibility.AlwaysVisible,
    private val network: MeteredNetwork = MeteredNetwork.Never,
    private val clock: Clock = DeviceClock,
    dispatcher: CoroutineDispatcher = Dispatchers.Main,
    private val io: CoroutineDispatcher = Dispatchers.IO,
    private val requestId: () -> String = { UUID.randomUUID().toString() },
    private val profile: () -> PlaybackProfile = { PlaybackProfile("Android Live TV", listOf("mpegts"), listOf("h264"), listOf("aac"), maxHeight = 1080) },
) : LivePlaybackController {
    private val gateway = gateway.bind()
    private val job = SupervisorJob()
    private val scope = CoroutineScope(job + dispatcher)
    private val lane = Mutex()
    private val choice = QualityChoice(preferences, network)
    private val mutableState = MutableStateFlow(LivePlayerState(quality = choice.current().forLiveTV()))
    override val state = mutableState.asStateFlow()
    private val host = PlayerHost(scope, playerFactory, sessions, visibility, clock)
    private val media: MediaPlayer? get() = host.media
    override val player: StateFlow<Player?> = host.player
    private var generation = 0L
    private var released = false
    private var foreground = true
    private var selected: LiveTarget? = null
    private var quality = choice.current().forLiveTV()
    /** Ownership is retained after a failed DELETE, even though the video is detached. */
    private var owned: LiveSession? = null
    /**
     * The last view that named a recording taking this tuner. Kept past its
     * time, when the server stops sending it, so a stream that ends then is
     * put down to the recording rather than a lost signal.
     */
    private var takeover: LiveSession? = null
    private var unresolved: PendingStart? = null
    private var loadedSession: String? = null
    private var loadedUrl: String? = null

    /**
     * The session a change is leaving while the server keeps it playing: the
     * player still shows it, and nothing is loaded for the new one yet. The
     * server ends it once the player reads the new one; [end] stops it.
     */
    private var kept: LiveSession? = null
    private var keptUrl: String? = null
    /** A kept session the server ended for a change after all (it had no room), which [stay] must tune again. */
    private var endedForChange: String? = null

    /** Automatic's output switches; what a failed one goes back to is the URL before it. */
    private val switch = OutputSwitch<String>(keepFallbackUntilReported = false)
    private var pollJob: Job? = null
    /** A status read the server holds until the channel plays ([LiveCapabilities.statusWaits]), and its session. */
    private var statusJob: Job? = null
    private var statusSession: String? = null
    /** The last stop's DELETE, which [stopAndRelease] waits for. */
    private var releaseJob: Job? = null
    private var lastPollAt = 0L
    private var lastBeatAt = 0L
    private val tokens = MediaTokenClock(clock)

    /** The server's Live TV capabilities as last read, and when; a channel change uses them rather than asking again. */
    private var capabilities: LiveCapabilities? = null
    private var capabilitiesAt = 0L
    private var capabilitiesJob: Job? = null
    private var interaction = 0L
    private var sentInteraction = 0L
    private var lastInputAt = clock.elapsedMs()
    private var pauseAt: Long? = null
    private var paused = false
    private var lastReportedPause = false
    private var sessionReceivedAt = 0L
    private var tuningAt = 0L
    private var firstReady = false

    /** What the player tells the server's log of the session on [state], while the answers to its heartbeats ask for it. */
    private var log: LogEvents? = null

    /** When that session's first picture came, and how long after the channel was picked; the first load it can come from is [firstLoad]. */
    private var shownAt: Long? = null
    private var tookMs: Long? = null
    private var firstLoad = 0

    /** The last events of a session that failed are on their way, and its stop waits for them: done once they are sent, or [LAST_BEAT_MS] later. */
    private var telling: Job? = null
    private var behindWindowRecoveries = 0

    private data class PendingStart(val target: LiveTarget, val quality: StreamQuality, val id: String, val profile: PlaybackProfile)

    private val accountJob = scope.launch {
        gateway.active.collect { current ->
            if (!current && !released) end("Live TV stopped because the server or signed-in account changed.")
        }
    }

    override fun start(target: LiveTarget) {
        if (released || !foreground) return
        if (!gateway.isCurrent) {
            end("Live TV stopped because the server or signed-in account changed.")
            return
        }
        if (selected?.channel?.id == target.channel.id && state.value.status in listOf(PlayerStatus.Loading, PlayerStatus.Playing, PlayerStatus.Paused, PlayerStatus.Buffering)) return
        val before = state.value
        // The channel being left: the one a change under way is leaving, or the one whose picture is up.
        val from = before.change?.from
            ?: before.target?.channel?.takeIf { firstReady && before.status in listOf(PlayerStatus.Playing, PlayerStatus.Paused, PlayerStatus.Buffering) }
        // Where the server keeps the old channel playing through a change, its picture keeps moving until the new one plays.
        val overlap = kept != null || capabilities?.changes == true && owned != null && loadedSession == owned?.id && owned?.state == LiveSessionState.Playing
        // Nothing waits for what the channel being left has still to tell.
        followOn(before.session)
        selected = target
        if (!choice.picked) quality = choice.current().forLiveTV()
        noteUserInput()
        paused = false
        pauseAt = null
        behindWindowRecoveries = 0
        tuningAt = clock.elapsedMs()
        firstReady = false
        takeover = null
        switch.reset()
        val currentGeneration = ++generation
        if (overlap) {
            if (kept == null) {
                kept = owned
                keptUrl = loadedUrl
            }
            loadedSession = null
            loadedUrl = null
        } else detachMedia()
        watchLoads()
        val change = from?.takeIf { it.id != target.channel.id }?.let { LiveChange(it, moving = overlap) }
        mutableState.value = LivePlayerState(target = target, quality = quality, automaticAvailable = before.automaticAvailable, change = change)
        ensurePlayer()
        startTicker()
        val nextId = requestId()
        scope.launch {
            lane.withLock {
                if (!current(currentGeneration)) return@withLock
                try {
                    val capabilities = capabilitiesForStart()
                    if (!current(currentGeneration)) return@withLock
                    val chosen = choice.current().forLiveTV(capabilities.automatic)
                    quality = chosen
                    mutableState.update { it.copy(quality = chosen, automaticAvailable = capabilities.automatic) }
                    val requested = PendingStart(target, chosen, nextId, profile())
                    // A change is one start naming the session being left, where the server can.
                    val leaving = owned?.takeIf { capabilities.changes && unresolved == null }
                    if (leaving == null) {
                        // The old session is stopped first, so its picture can't stay.
                        dropKept()
                        // An ambiguous retry of the same channel reuses its request ID.
                        val pending = unresolved
                        if (pending?.target != target || pending.quality != chosen) releaseOwned()
                    }
                    if (!current(currentGeneration)) return@withLock
                    val keeping = kept?.id
                    val session = if (leaving != null) allocateChange(requested, leaving) else allocate(unresolved ?: requested)
                    if (leaving != null) {
                        // The server had no room to keep the old channel and ended it first: its picture is the last frame.
                        if (keeping != null && session.replacing != keeping) {
                            endedForChange = keeping
                            dropKept()
                        }
                        // A later pick replaces this session in turn, Stay and a stop end it: each runs next in the lane.
                        if (!current(currentGeneration)) return@withLock
                    } else if (!current(currentGeneration)) {
                        releaseOwned()
                        return@withLock
                    }
                    accept(session, currentGeneration)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    if (current(currentGeneration)) {
                        fail(message(e), reasonOf(e))
                        val keep = kept
                        if (keep == null) {
                            if (owned != null) runCatching { releaseOwned() }
                        } else {
                            // A refused change leaves the session it named as it was: never stop the one still on screen.
                            // A lost reply is settled by whatever comes next, which resolves it with its request ID.
                            if (owned != null && owned?.id != keep.id && unresolved == null) runCatching { releaseOwned() }
                            settleChange(keep)
                        }
                    }
                }
            }
        }
    }

    override fun play() {
        if (released) return
        noteUserInput()
        if (state.value.status in listOf(PlayerStatus.Error, PlayerStatus.Ended)) { retry(); return }
        val session = state.value.session ?: return
        if (session.state != LiveSessionState.Playing) return
        val held = pauseAt?.let { clock.elapsedMs() - it } ?: 0
        val window = media?.liveWindowDurationMs
        val position = media?.positionMs ?: 0
        if (held >= session.bufferSeconds * 1_000L || window != null && position !in 0..window) {
            log?.jumped()
            media?.seekToLiveEdge()
            mutableState.update { it.copy(message = "Your pause passed the buffer. Resuming at live.", atLiveEdge = true) }
        }
        paused = false
        pauseAt = null
        media?.play()
        poll(forceHeartbeat = true)
        refresh()
    }

    override fun pause() {
        if (released || state.value.session?.state != LiveSessionState.Playing) return
        noteUserInput()
        if (switch.pending != null) rejectOutput(state.value.session!!)
        if (!paused) pauseAt = clock.elapsedMs()
        paused = true
        media?.pause()
        poll(forceHeartbeat = true)
        refresh()
    }

    override fun togglePlayPause() {
        if (paused || state.value.status in listOf(PlayerStatus.Error, PlayerStatus.Ended)) play() else pause()
    }

    override fun goLive() {
        if (released) return
        if (state.value.status in listOf(PlayerStatus.Error, PlayerStatus.Ended)) { retry(); return }
        noteUserInput()
        log?.jumped()
        media?.seekToLiveEdge()
        paused = false
        pauseAt = null
        media?.play()
        mutableState.update { it.copy(atLiveEdge = true, message = "Playing live.") }
        poll(forceHeartbeat = true)
        refresh()
    }

    override fun selectQuality(quality: StreamQuality) {
        if (released || quality !in LIVE_QUALITIES || quality == this.quality || quality == StreamQuality.Auto && !state.value.automaticAvailable) return
        val before = this.quality
        this.quality = quality
        // Saved as ordinary playback saves it: the Default or the On mobile data quality.
        choice.pick(quality, scope)
        val target = selected
        selected = null
        mutableState.update { it.copy(quality = quality) }
        if (target != null) start(target)
        // Another quality is another session of the same channel, whose first event this is.
        log?.quality(before, quality, PICKED)
    }

    override fun noteUserInput() {
        if (released) return
        interaction++
        lastInputAt = clock.elapsedMs()
        mutableState.update { it.copy(askStillWatching = false) }
    }

    override fun answerStillWatching(keepWatching: Boolean) {
        if (keepWatching) {
            noteUserInput()
            poll(forceHeartbeat = true)
        } else stop()
    }

    override fun retry() {
        val target = selected ?: state.value.target ?: return
        selected = null
        start(target)
    }

    override fun stay() {
        if (released) return
        val before = state.value
        val change = before.change ?: return
        if (!change.failed && before.status !in listOf(PlayerStatus.Loading, PlayerStatus.Buffering)) return
        noteUserInput()
        val keep = kept
        if (keep == null || keep.channel.id != change.from.id) {
            // Its picture is a last frame: tune it again.
            selected = null
            start(LiveTarget(change.from))
            return
        }
        // Still playing: show it again at once, and end the one that was tuning.
        val currentGeneration = ++generation
        // Its picture never went, so there is no first one to time.
        followOn(before.session, shownAt = clock.elapsedMs())
        selected = LiveTarget(keep.channel)
        kept = null
        loadedSession = keep.id
        loadedUrl = keptUrl
        keptUrl = null
        firstReady = true
        watchLoads()
        switch.reset()
        mutableState.value = LivePlayerState(
            target = LiveTarget(change.from), status = PlayerStatus.Buffering, session = keep,
            quality = keep.quality, automaticAvailable = before.automaticAvailable,
        )
        media?.play()
        ensurePlayer()
        startTicker()
        scope.launch {
            lane.withLock {
                val tuning = owned?.takeIf { it.id != keep.id }
                if (unresolved != null) {
                    // A start whose reply was lost: settle it with its own request ID, then stop it.
                    owned = null
                    runCatching { releaseOwned() }
                } else if (tuning != null) runCatching { withContext(io) { gateway.stop(tuning.id) } }
                owned = keep
                if (endedForChange == keep.id) {
                    // The server ended it for the change after all: tune it again.
                    endedForChange = null
                    owned = null
                    if (current(currentGeneration)) {
                        selected = null
                        start(LiveTarget(change.from))
                    }
                } else if (current(currentGeneration)) refresh()
            }
        }
    }

    override fun stop() { if (!released) end(null) }

    override suspend fun stopAndRelease() {
        stop()
        releaseJob?.join()
    }

    override fun release() {
        if (released) return
        end(null)
        released = true
        accountJob.cancel()
        host.release()
        // Already queued network work drains, including a late POST's DELETE.
        job.complete()
    }

    /**
     * The capabilities a start goes by: read once, then held, and read again
     * in the background once older than [CAPABILITIES_FRESH_MS], so a
     * channel change never waits for them. A failed read is not kept.
     */
    private suspend fun capabilitiesForStart(): LiveCapabilities {
        val held = capabilities ?: return readCapabilities() ?: LiveCapabilities()
        if (clock.elapsedMs() - capabilitiesAt >= CAPABILITIES_FRESH_MS && capabilitiesJob?.isActive != true) {
            capabilitiesJob = scope.launch {
                val fresh = readCapabilities() ?: return@launch
                if (!released) mutableState.update { it.copy(automaticAvailable = fresh.automatic) }
            }
        }
        return held
    }

    private suspend fun readCapabilities(): LiveCapabilities? = try {
        withContext(io) { gateway.liveCapabilities() }.also {
            capabilities = it
            capabilitiesAt = clock.elapsedMs()
        }
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        null
    }

    private fun current(value: Long): Boolean = !released && generation == value && gateway.isCurrent

    private fun playing(value: Long, id: String): Boolean = current(value) && state.value.session?.id == id &&
        state.value.status !in listOf(PlayerStatus.Error, PlayerStatus.Ended)

    private suspend fun allocate(request: PendingStart): LiveSession {
        try {
            val session = withContext(io) { gateway.startNegotiated(request.target, request.quality, request.id, client, request.profile) }
            unresolved = null
            owned = session
            return session
        } catch (e: Exception) {
            // Only a definite 4xx refusal means no allocation. Http.call maps
            // transport failures to ApiException(null); proxy 5xx/408 and a
            // decoding failure can likewise hide a successful allocation.
            val status = (e as? ApiException)?.status
            if (status == null || status !in 400..499 || status == 408) unresolved = request
            throw e
        }
    }

    /** A change in one request, leaving [leaving]; on success the new session is [owned], and [leaving] is the server's to end. */
    private suspend fun allocateChange(request: PendingStart, leaving: LiveSession): LiveSession {
        try {
            val session = withContext(io) { gateway.change(request.target, request.quality, request.id, client, request.profile, leaving.id) }
            unresolved = null
            owned = session
            return session
        } catch (e: Exception) {
            val status = (e as? ApiException)?.status
            if (status == null || status !in 400..499 || status == 408) unresolved = request
            throw e
        }
    }

    /**
     * The new channel of a change failed and was let go: the one being left
     * ([keep]) plays on if the server kept it, and is owned again for Back to it
     * or the next change; otherwise its picture is the last frame. Called only in [lane].
     */
    private suspend fun settleChange(keep: LiveSession) {
        val alive = try {
            withContext(io) { gateway.status(keep.id) }.state == LiveSessionState.Playing
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            false
        }
        // Stayed, picked again or stopped meanwhile.
        if (kept?.id != keep.id) return
        if (alive) owned = keep else {
            if (owned?.id == keep.id) owned = null
            dropKept()
        }
    }

    /** The session a change was leaving won't play on: its picture stays as the last frame. */
    private fun dropKept() {
        kept ?: return
        kept = null
        keptUrl = null
        if (loadedSession == null) media?.stop()
        mutableState.update { s -> s.copy(change = s.change?.copy(moving = false)) }
    }

    /** Called only in [lane]. A failed stop retains ownership and blocks new starts. */
    private suspend fun releaseOwned() {
        // A failure is told of before its session ends.
        telling?.join()
        val before = owned
        if (unresolved != null && gateway.isCurrent) allocate(unresolved!!)
        // A change whose reply was lost resolves to its new session: the one it named goes too.
        if (before != null && before.id != owned?.id) withContext(io) { gateway.stop(before.id) }
        val session = owned ?: return
        withContext(io) { gateway.stop(session.id) }
        owned = null
    }

    private fun end(reason: String?, code: String? = null) {
        val currentGeneration = ++generation
        tellFailure(state.value.session, failed = reason != null)
        selected = null
        paused = false
        pauseAt = null
        switch.reset()
        val keep = kept
        kept = null
        keptUrl = null
        detachMedia()
        host.stopTicker()
        mutableState.update { it.copy(
            status = PlayerStatus.Ended, session = null, askStillWatching = false, error = reason, reason = code, takeoverRecording = null,
            // A change that couldn't finish still offers the channel it left, now as a tune.
            change = if (reason != null) it.change?.copy(failed = true, moving = false) else null,
        ) }
        releaseJob = scope.launch {
            lane.withLock {
                // The session a change was leaving goes too, unless it is the one owned again.
                if (keep != null && keep.id != owned?.id) runCatching { withContext(io) { gateway.stop(keep.id) } }
                try { releaseOwned() } catch (e: Exception) {
                    if (e is CancellationException) throw e
                    if (!released && currentGeneration == generation) {
                        mutableState.update { it.copy(message = "The server could not confirm the stop. It will release this tuner when its lease expires.") }
                    }
                }
            }
        }
    }

    private fun fail(error: String, reason: String? = null, takeoverRecording: PlayRequest? = null) {
        tellFailure(state.value.session, failed = true)
        switch.reset()
        // The channel a change is leaving keeps playing under the message, if the server kept it.
        if (kept == null) detachMedia() else {
            loadedSession = null
            loadedUrl = null
        }
        host.stopTicker()
        mutableState.update { it.copy(
            status = PlayerStatus.Error, session = null, askStillWatching = false, error = error, reason = reason, takeoverRecording = takeoverRecording,
            change = it.change?.copy(failed = true, moving = kept != null),
        ) }
    }

    private suspend fun accept(session: LiveSession, currentGeneration: Long) {
        if (!current(currentGeneration)) return
        owned = session
        sessionReceivedAt = clock.elapsedMs()
        rememberTakeover(session)
        if (session.state.terminal) {
            val recording = session.takeoverPlayRequest() ?: takeover?.takeIf { session.reason == "recording" && it.id == session.id }?.takeoverRecording()
            fail(liveTVError(session.reason), session.reason, recording)
            // Stopping/unknown may still own resources. DELETE joins cleanup.
            releaseOwned()
            kept?.let { settleChange(it) }
            return
        }
        state.value.session?.takeIf { it.id == session.id }?.let { log?.quality(it.actualQuality, session.actualQuality) }
        mutableState.update { it.copy(session = session, error = null) }
        if (session.state == LiveSessionState.Playing && loadedSession != session.id) {
            val url = session.url ?: throw IllegalStateException("The server did not provide the live stream.")
            ensureToken()
            if (!current(currentGeneration)) return
            loadedSession = session.id
            loadedUrl = url
            // The new channel replaces the one a change was leaving: the server ends that one once this one is read.
            kept = null
            keptUrl = null
            // Before its stream is loaded, so what the last one still says of its loads isn't taken for this one's.
            watchLoads()
            host.load(liveSource(session, url))
        }
        if (session.state == LiveSessionState.Playing && session.automatic && !paused) prepareOutput(session)
        refresh()
    }

    private fun liveSource(session: LiveSession, url: String) = PlayerSource(
        url = url, hls = true, live = true, startPositionMs = 0, playWhenReady = !paused,
        subtitles = emptyList(), text = TextSelection.Off, audioOrdinal = null,
        title = "${session.channel.number} · ${session.channel.name}", subtitle = "Live TV", atLiveEdge = true,
    )

    /** Reloads a prepared output of the same logical viewer. Only the first
     * rendered frame may promote it; a failed load reports the generation. */
    private fun prepareOutput(session: LiveSession) {
        val directive: LiveOutputDirective = session.directive ?: return
        if (switch.pending != null || !switch.take(directive.generation, floor = session.outputGeneration)) return
        if (directive.url.isBlank()) {
            switch.failed(directive.generation)
            poll(forceHeartbeat = true)
            return
        }
        val previous = loadedUrl ?: session.url ?: return
        switch.begin(directive.generation, previous, host.loads + 1)
        loadedUrl = directive.url
        try { host.load(liveSource(session, directive.url)) }
        catch (_: Exception) { rejectOutput(session) }
    }

    private fun rejectOutput(session: LiveSession) {
        val previous = switch.reject()?.fallback ?: return
        loadedUrl = previous
        mutableState.update { it.copy(message = "Keeping the current Live TV quality after a switch failed.") }
        try { host.load(liveSource(session, previous)) }
        catch (_: Exception) { end("The Live TV output could not be restored. Try the channel again.") }
        poll(forceHeartbeat = true)
    }

    private fun rememberTakeover(session: LiveSession) {
        if (session.takeoverAtMs != null && session.takeoverRecording() != null) takeover = session
        // Withdrawn before its time: Don't record it, or another viewer gives way instead.
        else if (!session.state.terminal && (takeover?.id != session.id || takeover?.takeoverDue(clock.wallMs()) != true)) takeover = null
    }

    /** The recording that has taken this tuner, once its time has come. */
    private fun dueTakeover(): PlayRequest? =
        takeover?.takeIf { it.id == owned?.id && it.takeoverDue(clock.wallMs()) }?.takeoverRecording()

    /** Once the server stops the session its playlist and segments go, and the player fails or ends: that is the takeover. */
    private fun endForRecording(recording: PlayRequest) {
        fail(liveTVError("recording"), "recording", recording)
        releaseJob = scope.launch {
            lane.withLock {
                try { releaseOwned() } catch (e: Exception) { if (e is CancellationException) throw e }
            }
        }
    }

    /** Puts a media token on the stream's requests: the one held while it is fresh, else a new one. */
    private suspend fun ensureToken() {
        val token = tokens.fresh() ?: withContext(io) { gateway.mediaToken() }.also {
            if (!gateway.isCurrent || released) return
            tokens.accept(it)
        }
        media?.updateMediaToken(token)
    }

    private fun startTicker() {
        host.startTicker {
            refresh()
            poll()
        }
    }

    /** Status while tuning, heartbeats every ten seconds and immediately after controls. */
    private fun poll(forceHeartbeat: Boolean = false) {
        val session = state.value.session ?: return
        val currentGeneration = generation
        if (!playing(currentGeneration, session.id)) return
        val now = clock.elapsedMs()
        val tuning = session.state == LiveSessionState.Starting && now - lastPollAt >= STATUS_MS
        val waits = capabilities?.statusWaits == true
        if (tuning && waits) awaitStatus(session, currentGeneration)
        if (pollJob?.isActive == true) return
        val beat = forceHeartbeat || paused != lastReportedPause || interaction != sentInteraction ||
            switch.accepted != null || switch.failed != null || now - lastBeatAt >= HEARTBEAT_MS
        val status = tuning && !waits
        val renew = loadedSession != null && tokens.due
        if (!beat && !status && !renew) return
        pollJob = scope.launch {
            lane.withLock {
                if (!playing(currentGeneration, session.id)) return@withLock
                // Taken as the heartbeat goes out, at any quality; a status read brings nothing and asks nothing.
                val told = if (beat) log?.take() else null
                try {
                    // Capture after waiting for the lane: pause/input may have changed.
                    val reportedInput = interaction
                    val reportedPause = paused
                    val accepted = switch.accepted
                    val failed = switch.failed
                    // Measured here, on the player's thread: ExoPlayer throws when read from IO.
                    val measurement = if (beat && session.automatic) liveMeasurement(reportedPause) else null
                    val updated = withContext(io) {
                        if (beat) gateway.heartbeat(session.id, reportedPause, reportedInput != sentInteraction, measurement, told?.events)
                        else gateway.status(session.id)
                    }
                    lastPollAt = clock.elapsedMs()
                    if (beat) {
                        sentInteraction = reportedInput
                        lastReportedPause = reportedPause
                        lastBeatAt = clock.elapsedMs()
                        switch.reported(accepted, failed)
                    }
                    if (!playing(currentGeneration, session.id)) return@withLock
                    require(updated.id == session.id) { "The server returned a different Live TV session." }
                    if (beat) onAnswer(updated.wantsEvents, told)
                    accept(updated, currentGeneration)
                    if (renew && playing(currentGeneration, session.id)) ensureToken()
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    // Once another channel follows, this one's session is gone: failing then is no refusal of events.
                    if (beat && playing(currentGeneration, session.id)) onAnswer(null, told)
                    lostControl(e, session, currentGeneration)
                }
            }
        }
    }

    /** A heartbeat's answer: what it says of the events the player tells ([heard]); null when none came that can be read. */
    private fun onAnswer(wantsEvents: Boolean?, told: Told?) {
        log = heard(log, wantsEvents, told) {
            LogEvents(clock, shownAt, tookMs, state.value.status)
        }
        watchLoads()
    }

    /** The player's own tries go to the log only while the stream it loads is the session's: not the one a change is leaving. */
    private fun watchLoads() {
        media?.watchLoads(log?.takeIf { loadedSession != null })
    }

    /** The session's first picture is up: its first frame, or, for a channel that has none, the player playing. */
    private fun showed() {
        if (shownAt != null) return
        val now = clock.elapsedMs()
        shownAt = now
        tookMs = now - tuningAt
        log?.showed(tookMs, state.value.status)
    }

    /** [left]'s events that no other heartbeat will bring, with one of their own; null when there are none. */
    private fun lastBeat(left: LiveSession?): Job? {
        val told = left?.let { log?.take(last = true) }?.events?.takeIf { it.isNotEmpty() } ?: return null
        val pause = paused
        return scope.launch { runCatching { withContext(io) { gateway.heartbeat(left.id, pause, interacted = false, events = told) } } }
    }

    /**
     * Another session follows [left] at once, and is asked for its events as
     * that was; before the server has answered with one ([left] null), what
     * is held is the next one's. [shownAt]: when its picture came, if that is
     * already up.
     */
    private fun followOn(left: LiveSession?, shownAt: Long? = null) {
        lastBeat(left)
        if (left != null || shownAt != null) log = log?.next(shownAt)
        this.shownAt = shownAt
        tookMs = null
        firstLoad = host.loads + 1
    }

    /**
     * The session ends and none follows it: the next one begins not asked. One
     * that [failed] tells of it first, and its stop waits for that. When the
     * viewer leaves or the app closes the tuner is given back at once.
     */
    private fun tellFailure(left: LiveSession?, failed: Boolean) {
        if (failed && gateway.isCurrent) {
            log?.gaveUp()
            lastBeat(left)?.let { beat -> telling = scope.launch { withTimeoutOrNull(LAST_BEAT_MS) { beat.join() } } }
        } else telling?.cancel()
        log = null
        watchLoads()
    }

    /**
     * Asks a server that waits ([LiveCapabilities.statusWaits]) for the
     * tuning session's status, which it holds until the channel plays, fails
     * or stops, or [STATUS_WAIT_MS] passes. Asked outside [lane], so
     * heartbeats, controls and a stop never queue behind it; its answer is
     * taken in the lane, as the poll's is. A still-starting answer is asked
     * again at the next tick. Another session's read is dropped here, never
     * from inside itself, where its own failure may still be releasing the
     * tuner; its answer would be dropped anyway, by [playing].
     */
    private fun awaitStatus(session: LiveSession, currentGeneration: Long) {
        if (statusJob?.isActive == true && statusSession == session.id) return
        statusJob?.cancel()
        statusSession = session.id
        statusJob = scope.launch {
            val updated = try {
                withContext(io) { gateway.awaitStatus(session.id, STATUS_WAIT_MS) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                lastPollAt = clock.elapsedMs()
                lane.withLock { lostControl(e, session, currentGeneration) }
                return@launch
            }
            lastPollAt = clock.elapsedMs()
            lane.withLock {
                if (!playing(currentGeneration, session.id)) return@withLock
                try {
                    require(updated.id == session.id) { "The server returned a different Live TV session." }
                    accept(updated, currentGeneration)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    lostControl(e, session, currentGeneration)
                }
            }
        }
    }

    /** A control call failed: the session ends. Called only in [lane]. */
    private suspend fun lostControl(e: Exception, session: LiveSession, currentGeneration: Long) {
        if (!playing(currentGeneration, session.id)) return
        val recording = dueTakeover()
        if (recording != null) fail(liveTVError("recording"), "recording", recording) else fail(message(e), reasonOf(e))
        // Stop media immediately so requests cannot indefinitely renew
        // a tuner while the control connection is broken.
        runCatching { releaseOwned() }
        kept?.let { settleChange(it) }
    }

    /** Automatic's measurement for a heartbeat, as [measure] takes it for files too. Main thread only, as the player is. */
    private fun liveMeasurement(paused: Boolean): LiveMeasurement {
        val p = media
        val m = measure(p, p?.let { (it.bufferedPositionMs - it.positionMs).coerceAtLeast(0) }, switch)
        return LiveMeasurement(
            state = if (paused) LivePlaybackState.Paused else if (p?.phase == PlayerPhase.Ready) LivePlaybackState.Playing else LivePlaybackState.Buffering,
            bufferedMs = m.bufferedMs,
            throughputBps = m.transfer?.bps, throughputAgeMs = m.transfer?.ageMs,
            stalls = m.stalls?.count?.toLong(), switchGeneration = m.switchGeneration, switchFailedGeneration = m.switchFailedGeneration,
        )
    }

    private fun refresh() {
        val session = owned?.takeIf { it.id == state.value.session?.id } ?: return
        if (released || !gateway.isCurrent || session.state.terminal) return
        val now = clock.elapsedMs()
        val p = media
        if (loadedSession != null && p?.phase == PlayerPhase.Ready) {
            firstReady = true
            showed()
        }
        // The server can have segments ready while this device is still
        // waiting for its first playable media. Bound both halves of startup.
        if (!firstReady && now - tuningAt >= TUNE_TIMEOUT_MS) {
            val keep = kept
            if (keep == null) end("Tuning took too long. Try again, or choose another channel.") else {
                // The channel being left may still play: let the new one go and offer it.
                val currentGeneration = ++generation
                fail("Tuning took too long. Try again, or choose another channel.")
                scope.launch {
                    lane.withLock {
                        if (generation != currentGeneration) return@withLock
                        if (owned?.id != keep.id) runCatching { releaseOwned() }
                        settleChange(keep)
                    }
                }
            }
            return
        }
        if (loadedSession != null && p != null) {
            // Audio focus/headset/system pause counts too, without pretending it
            // was viewer input (which must not extend unattended viewing).
            if (paused != !p.playWhenReady) {
                paused = !p.playWhenReady
                pauseAt = if (paused) now else null
            }
        }
        val idle = now - lastInputAt
        if (idle >= STILL_WATCHING_MS + STILL_WATCHING_GRACE_MS) { end(liveTVError("inactive"), "inactive"); return }
        val pausedFor = pauseAt?.let { now - it } ?: 0
        val serverRemaining = if (session.paused) session.pauseRemainingSeconds - ((now - sessionReceivedAt) / 1_000).toInt() else 300
        val remaining = minOf(serverRemaining, (300 - pausedFor / 1_000).toInt()).coerceAtLeast(0)
        if (paused && remaining == 0) { end(liveTVError("pause_expired"), "pause_expired"); return }
        val status = when {
            session.state == LiveSessionState.Starting -> PlayerStatus.Loading
            // The picture is still the channel a change is leaving.
            loadedSession == null && kept != null -> PlayerStatus.Loading
            paused -> PlayerStatus.Paused
            p?.phase == PlayerPhase.Ready -> PlayerStatus.Playing
            else -> PlayerStatus.Buffering
        }
        if (p?.phase == PlayerPhase.Ended && loadedSession != null) {
            dueTakeover()?.let { endForRecording(it); return }
            end(liveTVError("signal_lost"), "signal_lost"); return
        }
        log?.sees(status)
        mutableState.update { it.copy(
            status = status,
            session = session.copy(pauseRemainingSeconds = remaining),
            atLiveEdge = !paused && (p?.liveOffsetMs ?: 0) <= LIVE_EDGE_TOLERANCE_MS,
            askStillWatching = idle >= STILL_WATCHING_MS,
            // The new channel's picture is up: the change is over.
            change = it.change.takeIf { status == PlayerStatus.Loading || status == PlayerStatus.Buffering && !firstReady },
        ) }
    }

    private fun ensurePlayer() {
        host.ensure(playerEvents) { LiveSessionPlayer(it, this) }
        host.followVisibility { visible ->
            foreground = visible
            if (!visible && !released) end(null)
        }
    }

    /** The player's callbacks, posted by [host]. */
    private val playerEvents = object : PlayerHost.Events {
        override fun onChanged() = refresh()

        override fun onError(failure: PlayerFailure) {
            if (released) return
            // The channel a change is leaving stopped before the new one played: keep its last frame and tune on.
            if (kept != null && loadedSession == null) {
                dropKept()
                return
            }
            val session = state.value.session
            if (session == null) return
            if (switch.pending != null) {
                log?.error(failure.fault, AfterError.Reloaded)
                rejectOutput(session)
                return
            }
            if (failure.kind == PlayerFailure.Kind.BehindLiveWindow && behindWindowRecoveries++ < 2) {
                log?.error(failure.fault, AfterError.Reloaded)
                log?.jumped()
                media?.seekToLiveEdge()
                if (!paused) media?.play()
                mutableState.update { it.copy(message = "The buffer expired. Returning to live.") }
            } else {
                // Its playlist and segments went with the tuner: that is no error of the player's.
                dueTakeover()?.let { endForRecording(it); return }
                log?.error(failure.fault, AfterError.Stopped)
                end(when (failure.kind) {
                    PlayerFailure.Kind.Network -> "The connection to the server was lost. Try again when it is reachable."
                    PlayerFailure.Kind.Http -> if (failure.httpStatus in listOf(401, 403)) liveTVError("access_revoked") else liveTVError("signal_lost")
                    PlayerFailure.Kind.Decoder, PlayerFailure.Kind.Audio -> "This broadcast could not play on this device. Try a lower quality."
                    else -> liveTVError("signal_lost")
                })
            }
        }

        override fun onFirstFrame(load: Int) {
            if (released) return
            if (load >= firstLoad) showed()
            // The frame names its load, taken when it rendered: the first source can render
            // before a directive's source loads, and must not acknowledge that one.
            if (state.value.session?.automatic != true) return
            switch.frame(load) ?: return
            mutableState.update { it.copy(message = null) }
            poll(forceHeartbeat = true)
        }
    }

    private fun detachMedia() {
        loadedSession = null
        loadedUrl = null
        media?.stop()
    }

    /** The server's reason in a refusal (tuners_busy…), which ApiException carries as its message. */
    private fun reasonOf(error: Exception): String? = (error as? ApiException)?.message?.takeIf { REASON.matches(it) }

    private fun message(error: Exception): String =
        (error as? ApiException)?.message?.let(::liveTVError)
            ?: "The connection to the server was lost. Try again when it is reachable."

    private companion object {
        val REASON = Regex("^[a-z_]+$")
        /** While the server tunes, its status is asked at every tick (one call at a time), unless the server waits. */
        const val STATUS_MS = PlayerHost.TICK_MS
        /** How long a server that waits holds a status read: its most, and inside the API client's 30 s read timeout. */
        const val STATUS_WAIT_MS = 10_000L
        const val CAPABILITIES_FRESH_MS = 5 * 60_000L
        const val TUNE_TIMEOUT_MS = 35_000L
        const val HEARTBEAT_MS = 10_000L
        /** How long a session that failed waits to be given back while its last events go out. */
        const val LAST_BEAT_MS = 1_000L
        const val LIVE_EDGE_TOLERANCE_MS = 10_000L
        const val STILL_WATCHING_MS = 4 * 60 * 60_000L
        const val STILL_WATCHING_GRACE_MS = 60_000L
    }
}
