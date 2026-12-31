package media.watchmy.client.tv.live

import android.view.KeyEvent as AndroidKey
import androidx.annotation.OptIn
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.media3.common.C
import androidx.media3.common.util.UnstableApi
import androidx.tv.material3.Text
import kotlinx.coroutines.delay
import media.watchmy.client.model.LIVE_TAKEOVER_DONT_RECORD
import media.watchmy.client.model.LiveCastSender
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LivePlaybackController
import media.watchmy.client.model.LiveTarget
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.RecordingMark
import media.watchmy.client.model.changeFailed
import media.watchmy.client.model.changing
import media.watchmy.client.model.liveSwitchMessage
import media.watchmy.client.model.liveTVError
import media.watchmy.client.model.onAt
import media.watchmy.client.model.takeoverKey
import media.watchmy.client.model.takeoverMessage
import media.watchmy.client.presentation.live.LiveWatching
import media.watchmy.client.presentation.live.OnNow
import media.watchmy.client.presentation.live.editLiveNumber
import media.watchmy.client.presentation.live.nextLiveChannel
import media.watchmy.client.tv.components.HintBar
import media.watchmy.client.tv.components.KeyHint
import media.watchmy.client.tv.components.PointerShield
import media.watchmy.client.tv.components.RemoteKey
import media.watchmy.client.tv.components.SafeX
import media.watchmy.client.tv.components.SafeY
import media.watchmy.client.tv.components.TvClock
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.rememberFocusMemory
import media.watchmy.client.tv.navigation.TvRoutes
import media.watchmy.client.tv.player.ControlAnchor
import media.watchmy.client.tv.player.PickerChoice
import media.watchmy.client.tv.player.PlayerShell
import media.watchmy.client.tv.player.QualityMenu
import media.watchmy.client.tv.player.Revealed
import media.watchmy.client.tv.player.ScreenDim
import media.watchmy.client.tv.player.Shade
import media.watchmy.client.tv.player.Slide
import media.watchmy.client.tv.player.Sliding
import media.watchmy.client.tv.player.VideoShade
import media.watchmy.client.tv.player.rememberPlayerShellState
import media.watchmy.client.tv.player.rememberReveal
import media.watchmy.client.tv.player.rising
import media.watchmy.client.ui.ShowsLiveChannels
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.rememberLiveClockFormat
import media.watchmy.client.ui.components.rememberLiveNow
import media.watchmy.client.ui.components.rememberReducedMotion

/** The player's picture, full screen or in the guide's corner, for tests. */
internal const val LIVE_PICTURE = "live-picture"

/**
 * A dedicated TV live surface: no file timeline, progress or next episode.
 * With [cast] it plays a channel cast to this TV (Cast Connect): no On now,
 * Quality or Guide, which are on the phone, and Stop casting in Guide's place.
 *
 * It opens with the channel's banner and nothing focused, as a player does.
 * With the controls hidden, ▲ ▼ and the channel keys open On now on the
 * channel before or after the one playing, ◀ opens On now, ▶ and Guide
 * open the guide over the picture, and OK shows the controls with focus on
 * Pause. Nothing tunes until a channel is picked. Back hides the controls,
 * then goes back where the person came from: to the Live TV guide, where
 * the channel plays on in its corner, or out of Live TV, which stops it.
 *
 * The channel is the nav host's ([LocalLiveWatching]), so the player only
 * draws it. Given a [controller] (a cast, a test) the player keeps it to
 * itself and releases it as it goes.
 */
@Composable
fun LivePlayerScreen(
    target: LiveTarget,
    channels: List<LiveChannel>,
    onExit: () -> Unit,
    onChannels: () -> Unit,
    modifier: Modifier = Modifier,
    onSelect: (LiveChannel) -> Unit = {},
    controller: LivePlaybackController? = null,
    listings: Boolean = false,
    cast: LiveCastSender? = null,
    onRecordings: () -> Unit = onChannels,
    onPlayRecording: (PlayRequest) -> Unit = {},
    extras: Boolean = false,
) {
    // Now and next on the player (banner, On now, the guide) follow the polled channel list.
    ShowsLiveChannels()
    val shared = controller == null && LocalLiveWatching.current != null
    val holder = rememberLiveWatching(controller)
    val held by holder.current.collectAsStateWithLifecycle()
    // The page's channel, once: coming back to this page keeps what plays now, unless nothing does.
    var started by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(holder, target) {
        if (started && holder.current.value != null) return@LaunchedEffect
        started = true
        // Picked again from the guide, the channel already playing goes full screen as it is.
        if (holder.watching()?.id == target.channel.id && holder.current.value?.state?.value?.change == null) return@LaunchedEffect
        holder.watch(target.channel)
    }
    // The nav host stops its channel when the app goes to the background; a player's own stops here.
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { if (!shared) holder.stop() }
    val viewing = held ?: return
    LivePlayerContent(
        holder, viewing, target, channels, LiveExits(onExit, onChannels, onRecordings, onPlayRecording), onSelect, listings, modifier, cast, extras,
    )
}

/** Where the player goes: back, to the Live TV guide, to Recordings, or to a recording. */
private class LiveExits(val exit: () -> Unit, val guide: () -> Unit, val recordings: () -> Unit, val playRecording: (PlayRequest) -> Unit)

private class LiveFocus(val root: FocusRequester) {
    val playPause = FocusRequester()
    val record = FocusRequester()
    val channels = FocusRequester()
    val quality = FocusRequester()
    val panel = FocusRequester()

    /** Where Quality's button is, which its menu opens from. */
    val qualityButton = ControlAnchor()
    val prompt = FocusRequester()

    /** The guide over the picture's first button, and its Go to channel. */
    val guide = FocusRequester()
    val goTo = FocusRequester()
}

@OptIn(UnstableApi::class)
@Composable
private fun LivePlayerContent(
    holder: LiveWatching,
    controller: LivePlaybackController,
    initial: LiveTarget,
    channels: List<LiveChannel>,
    exits: LiveExits,
    onSelect: (LiveChannel) -> Unit,
    listings: Boolean,
    modifier: Modifier = Modifier,
    cast: LiveCastSender? = null,
    extras: Boolean = false,
) {
    val state by controller.state.collectAsStateWithLifecycle()
    val player by controller.player.collectAsStateWithLifecycle()
    val current = state.target?.channel ?: initial.channel
    // The list's copy carries what is on; the target carries only the channel.
    val shown = channels.firstOrNull { it.id == current.id } ?: current
    val now = rememberLiveNow()
    val format = rememberLiveClockFormat()
    val currentExits by rememberUpdatedState(exits)
    val select by rememberUpdatedState(onSelect)
    // Back, focus, hiding the controls and keeping the screen on: the frame the file player shares.
    val shell = rememberPlayerShellState()
    val focus = remember { LiveFocus(shell.root) }
    val channelMemory = rememberFocusMemory()
    val guideMemory = rememberFocusMemory()
    // The player opens with the banner and nothing focused; OK brings the controls.
    var controls by remember { mutableStateOf(false) }
    var banner by remember { mutableStateOf(true) }
    var panel by remember { mutableStateOf<LivePanel?>(null) }
    // Quality's menu belongs to its button: its key brings the controls up with it, and they go again with it.
    var controlsForQuality by remember { mutableStateOf(false) }
    // The guide over the picture: a layer of the player, under Go to channel when that is opened from it.
    var guide by remember { mutableStateOf(false) }
    var numeric by remember { mutableStateOf("") }
    var channelProblem by remember { mutableStateOf<LiveChannel?>(null) }
    // A recording under way that Record was pressed on: its choices are open.
    var stopping by remember { mutableStateOf<RecordingMark?>(null) }
    val consumed = remember { mutableSetOf<Int>() }
    val terminal = state.status in listOf(PlayerStatus.Error, PlayerStatus.Ended)
    // A change of channel tuning, or one that failed: the channel being left stays the way back.
    val changing = state.changing
    val failed = state.changeFailed
    // The channel being watched (during a change, the one being left), read as the state above changes.
    val watching = holder.watching()?.let { w -> channels.firstOrNull { it.id == w.id } ?: w }
    // The takeover warning never takes focus, like the reminder banner: Hold OK is Don't record it, Back dismisses it.
    val recorder = rememberTvRecordingActions()
    val recording by recorder.state.collectAsStateWithLifecycle()
    var dismissedTakeover by remember { mutableStateOf<String?>(null) }
    val takeover = state.session?.takeIf { cast == null && it.takeoverAtMs != null && !it.state.terminal && !terminal && it.takeoverKey() != dismissedTakeover }
    val takeoverKeys = remember(takeover?.takeoverKey(), takeover?.takeoverCanCancel) {
        BannerKeys(
            onWatch = { takeover?.takeoverRecordingId?.let(recorder::cancel) },
            holdsOk = takeover?.takeoverCanCancel == true,
        )
    }
    // How far behind live a paused or rewound channel is, read from the player while it is.
    var behindMs by remember { mutableStateOf<Long?>(null) }
    LaunchedEffect(player, state.atLiveEdge) {
        val p = player
        if (state.atLiveEdge || p == null) {
            behindMs = null
            return@LaunchedEffect
        }
        while (true) {
            behindMs = p.currentLiveOffset.takeIf { it != C.TIME_UNSET && it > 0 }
            delay(1_000)
        }
    }
    // Where the guide puts the picture, kept once the guide closes so the picture grows back from there.
    var pictureSlot by remember { mutableStateOf<Rect?>(null) }
    var origin by remember { mutableStateOf(Offset.Zero) }
    // One short move each way, none when the TV's animations are off.
    val still = rememberReducedMotion()
    val small by animateFloatAsState(if (guide && pictureSlot != null) 1f else 0f, if (still) snap() else tween(250), label = "picture")
    // What is on, and whether it records: the mark the polled list carries, or the press just made.
    val onNow = shown.onAt(now)
    val mark = onNow?.recording?.takeIf { it.active }
    val recordable = cast == null && onNow != null && recording.canRecord && onNow.endMs > now
    val recordedHere = onNow != null && recording.noticeProgrammeId == onNow.id

    /** What is open over the picture, as the remote's keys and Back see it. */
    fun layer(): LivePanel? = panel ?: LivePanel.Guide.takeIf { guide }
    fun leave(toGuide: Boolean = false) {
        if (!shell.leave()) return
        if (toGuide) currentExits.guide() else currentExits.exit()
    }
    /** Stop, Still watching's Stop and Stop casting: the channel stops, then the player goes. */
    fun stopAndLeave() {
        if (!shell.leave()) return
        holder.stop()
        currentExits.exit()
    }
    fun interact() {
        controller.noteUserInput()
        shell.noteInput()
    }
    fun hideControls() {
        focus.root.requestFocus()
        controls = false
    }
    /** After a prompt is answered: the controls, or the guide when it is open. */
    fun resume() {
        if (guide) shell.wanted = focus.guide else {
            controls = true
            shell.wanted = focus.playPause
        }
    }
    fun openPanel(next: LivePanel) {
        interact()
        controlsForQuality = next == LivePanel.Quality && !controls
        if (controlsForQuality) controls = true
        panel = next
        if (next != LivePanel.Number) shell.wanted = focus.panel
    }
    fun closePanel() {
        val closed = panel
        panel = null
        if (controlsForQuality) controls = false
        controlsForQuality = false
        shell.wanted = when {
            guide -> if (closed == LivePanel.Number) focus.goTo else focus.guide
            !controls -> focus.root
            else -> when (closed) {
                LivePanel.Channels -> focus.channels
                LivePanel.Quality -> focus.quality
                LivePanel.Number, LivePanel.Guide, null -> focus.playPause
            }
        }
    }
    /** On now's channel marked Watching: after a change failed, the one it left, which Back goes to. */
    fun onNowCurrent(): String = failed?.from?.id ?: holder.watching()?.id ?: current.id
    /** On now's Last channel; during a change, and after one failed, the channel being left, which picking stays on. */
    fun onNowLast(): LiveChannel? = holder.lastChannel(channels)
    /**
     * On now, focus on Last channel when there is one, else on the channel
     * being watched; with [step], on the channel before (-1) or after (1) it.
     */
    fun openOnNow(step: Int = 0) {
        val at = onNowCurrent()
        val key = if (step == 0) OnNow(onNowLast(), channels).opening(at) ?: at else {
            val index = channels.indexOfFirst { it.id == at }
            channels.getOrNull(if (index < 0) 0 else (index + step).coerceIn(0, channels.lastIndex))?.id ?: at
        }
        channelMemory.focused(key)
        openPanel(LivePanel.Channels)
    }
    /** A pick: On now, the guide, Go to channel, Last. The channel being watched only goes full screen. */
    fun watch(channel: LiveChannel) {
        if (!channel.available) {
            channelProblem = channel
            return
        }
        interact()
        panel = null
        guide = false
        if (holder.watching()?.id != channel.id || controller.state.value.changing) holder.watch(channel)
        banner = true
        shell.wanted = if (controls) focus.playPause else focus.root
    }
    /** A cast channel's ▲ ▼ and channel keys step at once; its list is on the phone. */
    fun step(direction: Int) { nextLiveChannel(channels, controller.state.value.target?.channel?.id ?: current.id, direction)?.let(::watch) }
    fun showGuide() {
        interact()
        panel = null
        controls = false
        guide = true
        shell.wanted = focus.guide
    }
    fun closeGuide() {
        guide = false
        shell.wanted = if (controls) focus.playPause else focus.root
    }
    /** Guide (the key, ▶, the button): the guide over the picture; On now where there are no listings. */
    fun openGuide() {
        when {
            // A cast channel's guide is on the phone that cast it.
            cast != null -> Unit
            // A change that failed goes back to the channel it left, and the guide opens over it.
            failed != null -> {
                holder.stay()
                if (listings) showGuide() else openOnNow()
            }
            // A channel that stopped goes to the Live TV guide, where another can be chosen.
            terminal -> leave(toGuide = true)
            !listings -> openOnNow()
            else -> showGuide()
        }
    }
    /** Record: this programme from now, once; on one that records, its choices. */
    fun record() {
        interact()
        val on = shown.onAt(now) ?: return
        if (!recordable) return
        val set = on.recording?.takeIf { it.active }
        if (set != null) stopping = set else if (recording.noticeProgrammeId != on.id) recorder.record(on)
    }
    fun back() {
        val action = liveBackAction(layer(), controls, terminal, state.askStillWatching, changing = changing, failed = failed != null)
        interact()
        when (action) {
            LiveBackAction.ClosePanel -> if (panel != null) closePanel() else closeGuide()
            LiveBackAction.KeepWatching -> {
                controller.answerStillWatching(true)
                resume()
            }
            LiveBackAction.HideControls -> hideControls()
            LiveBackAction.Stay -> holder.stay()
            LiveBackAction.Leave -> when {
                cast != null -> stopAndLeave()
                // A channel that stopped goes back to the guide, where another can be chosen.
                terminal -> leave(toGuide = true)
                else -> leave()
            }
        }
    }
    fun perform(action: LiveAction) {
        when (action) {
            LiveAction.Controls -> {
                controls = true
                shell.wanted = focus.playPause
            }
            LiveAction.Channels -> openOnNow()
            LiveAction.ChannelsBefore -> openOnNow(-1)
            LiveAction.ChannelsAfter -> openOnNow(1)
            LiveAction.Quality -> openPanel(LivePanel.Quality)
            LiveAction.NextChannel -> step(1)
            LiveAction.PreviousChannel -> step(-1)
            LiveAction.TogglePause -> controller.togglePlayPause()
            LiveAction.Play -> controller.play()
            LiveAction.Pause -> controller.pause()
            LiveAction.Leave -> stopAndLeave()
            LiveAction.LastChannel -> holder.lastChannel(channels)?.let(::watch)
            LiveAction.Guide -> openGuide()
            LiveAction.Record -> record()
            LiveAction.Pass, LiveAction.Swallow -> Unit
        }
    }

    LaunchedEffect(current.id) { select(current) }
    // The banner comes with every channel, stays while a change tunes, then five seconds.
    LaunchedEffect(current.id, changing) {
        banner = true
        if (changing) return@LaunchedEffect
        delay(5_000)
        banner = false
    }
    LaunchedEffect(state.status, state.askStillWatching) {
        if (terminal || state.askStillWatching) {
            panel = null
            shell.wanted = focus.prompt
        } else if (state.status == PlayerStatus.Paused && !guide) {
            controls = true
            // A pause brings the controls to stay, also under a menu that brought them only for itself.
            controlsForQuality = false
            shell.wanted = focus.playPause
        }
    }
    fun onKey(event: KeyEvent): Boolean {
        val native = event.nativeKeyEvent
        val code = native.keyCode
        if (takeover != null && takeoverKeys.handle(code, event.type == KeyEventType.KeyDown, native.repeatCount)) return true
        if (event.type == KeyEventType.KeyUp) return consumed.remove(code)
        if (event.type != KeyEventType.KeyDown) return false
        val prompt = controller.state.value.askStillWatching
        shell.noteInput()
        if (prompt && code != AndroidKey.KEYCODE_MEDIA_STOP) {
            // Let the remote reach both prompt buttons. noteUserInput itself
            // dismisses this prompt, so only an explicit answer calls it.
            if (code in listOf(AndroidKey.KEYCODE_DPAD_LEFT, AndroidKey.KEYCODE_DPAD_RIGHT, AndroidKey.KEYCODE_DPAD_UP, AndroidKey.KEYCODE_DPAD_DOWN, AndroidKey.KEYCODE_DPAD_CENTER, AndroidKey.KEYCODE_ENTER, AndroidKey.KEYCODE_NUMPAD_ENTER, AndroidKey.KEYCODE_TAB)) return false
            controller.answerStillWatching(true)
            resume()
            consumed += code
            return true
        }
        // Any press counts as being there, moving in On now and the guide included.
        if (native.repeatCount == 0) controller.noteUserInput()
        val char = liveNumberKey(code)
        // A cast channel changes from the phone's list; the TV keeps only ▲ ▼ and the channel keys.
        if (cast == null && char != null && char in '0'..'9' && panel != LivePanel.Number) {
            numeric = editLiveNumber("", char)
            openPanel(LivePanel.Number)
            consumed += code
            return true
        }
        if (panel == LivePanel.Channels && code == AndroidKey.KEYCODE_DPAD_RIGHT) {
            closePanel()
            consumed += code
            return true
        }
        val action = liveKeyAction(code, layer(), controls, terminal, prompt, cast = cast != null)
        if (action == LiveAction.Pass) return false
        consumed += code
        // A held key opens or steps once.
        val once = listOf(LiveAction.NextChannel, LiveAction.PreviousChannel, LiveAction.Channels, LiveAction.ChannelsBefore, LiveAction.ChannelsAfter, LiveAction.Guide)
        if (native.repeatCount == 0 || action !in once) perform(action)
        return true
    }

    PlayerShell(
        shell,
        keepScreenOn = state.status in listOf(PlayerStatus.Loading, PlayerStatus.Buffering, PlayerStatus.Playing),
        autoHide = controls && state.status == PlayerStatus.Playing && !state.askStillWatching && panel == null && !guide,
        onHide = ::hideControls,
        // Back dismisses the takeover warning first, as the reminder banner's does.
        onBack = { if (takeover != null) dismissedTakeover = takeover.takeoverKey() else back() },
        onKey = ::onKey,
        // A prompt can disappear before the controller's asynchronous retry begins.
        // Resolve the requested focus against the surface that is actually composed.
        focusTarget = { wanted ->
            if (wanted != null || !shell.treeHasFocus || shell.rootFocused) when {
                failed != null && panel == LivePanel.Channels -> focus.panel
                terminal || state.askStillWatching -> focus.prompt
                panel != null -> focus.panel
                // The guide keeps its own focus; the player only puts it there as the guide opens or a panel over it closes.
                guide -> wanted?.takeIf { it == focus.guide || it == focus.goTo } ?: focus.guide.takeIf { shell.rootFocused }
                controls -> wanted?.takeIf { it in listOf(focus.playPause, focus.record, focus.channels, focus.quality) } ?: focus.playPause
                else -> focus.root
            } else null
        },
        focusKeys = arrayOf<Any?>(controls, panel, guide, terminal, state.askStillWatching, failed != null),
        // Go to channel, an unavailable channel's message and a recording's choices are dialogs that hold focus themselves.
        arbitrate = panel != LivePanel.Number && channelProblem == null && stopping == null,
        modifier = modifier,
    ) {
        // The guide's ground, under the picture: the picture shows through where the guide puts it.
        Box(Modifier.fillMaxSize().background(if (guide) WmmColors.Ground else Color.Transparent).onGloballyPositioned { origin = it.positionInRoot() })
        // The picture keeps one place in the composition, full screen or in the guide's corner, so it is never made again.
        Box(Modifier.livePicturePlace({ small }, { pictureSlot?.translate(-origin) }).clipToBounds().testTag(LIVE_PICTURE)) {
            player?.let { LiveVideo(it) }
            if (player == null) LiveFakeBackdrop(current)
        }
        // Nothing playing to put in the guide's corner: the guide covers the picture.
        if (guide && watching == null) Box(Modifier.fillMaxSize().background(WmmColors.Ground))
        val playing = !terminal && !state.askStillWatching
        val open = playing && !guide
        // A change tuning: the new channel's banner over the dimmed picture of the one being left.
        val leaving = state.change?.from?.takeIf { changing }
        val onNowOpen = (playing || failed != null) && !guide && panel == LivePanel.Channels
        val choosing = open && panel == LivePanel.Quality
        val clear = open && (panel == null || choosing)
        ScreenDim(if (onNowOpen) TvPalette.Dim.alpha else if (clear && leaving != null) TUNING_DIM else 0f)
        val chrome = clear && (banner || controls || leaving != null)
        val top = rememberReveal(chrome, Slide.Title)
        // For the clock, and what is still showing while another channel tunes.
        Shade(top, VideoShade.Title, Modifier.align(Alignment.TopCenter))
        if (clear && leaving != null) {
            Text(
                "Still showing ${leaving.number} ${leaving.name}", style = TvType.Caption, color = TvPalette.OnVideo,
                modifier = Modifier.padding(start = SafeX, top = SafeY).semantics { liveRegion = LiveRegionMode.Polite },
            )
        }
        val foot = rememberReveal(chrome, Slide.Controls)
        Shade(foot, VideoShade.Live, Modifier.align(Alignment.BottomCenter))
        Revealed(top, Modifier.fillMaxSize()) { Box(Modifier.fillMaxSize()) { TvClock() } }
        Revealed(foot, Modifier.align(Alignment.BottomStart)) {
            LiveChannelBanner(
                state, shown, controls, listings = listings, now = now, format = format, cast = cast, behindMs = behindMs,
                tuning = leaving != null, stayOn = leaving,
            )
        }
        if (open && leaving == null && state.status in listOf(PlayerStatus.Loading, PlayerStatus.Buffering)) LiveTuning(state, current, Modifier.align(Alignment.Center))
        Revealed(rememberReveal(clear && controls, Slide.Controls), Modifier.align(Alignment.BottomCenter)) {
            LiveControls(
                state = state, channels = channels, current = current,
                playFocus = focus.playPause, channelFocus = focus.channels, qualityFocus = focus.quality,
                onToggle = { interact(); controller.togglePlayPause() }, onLive = { interact(); controller.goLive() },
                onPrevious = { step(-1) }, onNext = { step(1) }, onChannels = { openOnNow() },
                onQuality = { openPanel(LivePanel.Quality) },
                onGuide = { if (cast != null) stopAndLeave() else openGuide() }, listings = listings, cast = cast != null,
                record = if (recordable) LiveRecordButton(recording = mark != null || recordedHere, busy = recording.busy, until = onNow?.let { format.time(it.endMs) }, onClick = ::record) else null,
                recordFocus = focus.record, behindMs = behindMs, quality = focus.qualityButton, choosing = choosing,
            )
        }
        if (open) {
            val notice = if (cast != null && state.status == PlayerStatus.Paused) castPausedNote(cast) else state.message ?: state.liveSwitchMessage()
            notice?.let { LiveNotice(it, Modifier.align(Alignment.TopCenter).padding(top = 110.dp)) }
        }
        if (choosing) PointerShield(Modifier.fillMaxSize())
        Sliding(Unit.takeIf { choosing }, Slide.Menu) {
            // Chooses at once and stays open, so another can be tried; the channel starts again under it.
            QualityMenu(
                remember(state.quality, state.automaticAvailable) { liveQualityRows(state.quality, state.automaticAvailable) }, focus.qualityButton, focus.panel,
                onChoose = { choice ->
                    interact()
                    if (choice is PickerChoice.Quality) controller.selectQuality(choice.quality)
                },
                notes = remember(state.automaticAvailable) { liveQualityNotes(state.automaticAvailable) },
            )
        }
        // On now opens from a change that failed too, where a pick replaces it.
        Sliding(Unit.takeIf { onNowOpen }, Slide.PanelLeft) {
            LiveChannelsPanel(
                channels, onNowCurrent(), focus.panel, channelMemory, ::watch,
                // OK on the channel marked Watching closes On now; after a failed change that channel is the way back.
                onClose = { failed?.let { watch(it.from) } ?: closePanel() },
                listings = listings, now = now, format = format, last = onNowLast(),
            )
        }
        if (guide) TvGuideContent(
            selectedId = watching?.id ?: current.id,
            extras = extras,
            memory = guideMemory,
            tabs = emptyList(),
            guideTab = focus.guide,
            onSelect = select,
            onWatch = ::watch,
            onGoTo = {
                numeric = ""
                openPanel(LivePanel.Number)
            },
            onNavigate = { if (it == TvRoutes.LiveRecordings) currentExits.recordings() },
            navigating = false,
            modifier = Modifier.fillMaxSize().padding(start = SafeX, top = SafeY),
            overPicture = true,
            goTo = focus.goTo,
            watchingId = watching?.id,
            backHint = "The picture",
            picture = watching?.let { channel -> { LiveGuidePicture(channel, state, now, onPlaced = { pictureSlot = it }) } },
        )
        val asking = terminal || state.askStillWatching
        val changeFailed = failed?.takeIf { cast == null && !state.askStillWatching }
        val prompt = rememberReveal(if (changeFailed != null) panel == null else asking, Slide.Prompt)
        Revealed(prompt, Modifier.fillMaxSize()) {
            val rise = Modifier.rising(prompt)
            if (changeFailed != null) LiveChangeFailed(
                liveProblem(state, current, state.session?.takeoverTitle), changeFailed.from, current,
                ChangeFailedActions(
                    onBack = { interact(); holder.stay() },
                    onOnNow = { openOnNow() },
                    onRetry = { interact(); controller.retry() },
                ),
                focus.prompt,
                listings = listings,
                rise = rise,
            ) else if (cast != null) CastPrompt(
                state = state, channel = current, sender = cast.name, focus = focus.prompt,
                onKeepWatching = {
                    interact()
                    controller.answerStillWatching(true)
                    resume()
                },
                onRetry = {
                    interact()
                    controller.retry()
                    resume()
                },
                onStop = { stopAndLeave() },
                rise = rise,
            ) else {
                val problem = liveProblem(state, current, state.session?.takeoverTitle)
                LivePlayerProblem(
                    problem, current,
                    onAction = {
                        interact()
                        when (problem.action) {
                            ProblemAction.WatchRecording -> state.takeoverRecording?.let(currentExits.playRecording)
                            ProblemAction.OpenRecordings -> currentExits.recordings()
                            ProblemAction.KeepWatching -> controller.answerStillWatching(true)
                            ProblemAction.Retry -> controller.retry()
                        }
                        resume()
                    },
                    // Still watching's Stop stops; a channel that stopped goes back to the guide.
                    onLeave = { if (state.askStillWatching) stopAndLeave() else leave(toGuide = true) },
                    focus = focus.prompt,
                    rise = rise,
                )
            }
        }
        takeover?.let { session -> TvRecordingTakeover(session, recorder, format, Modifier.align(Alignment.TopCenter).padding(top = 100.dp)) }
        stopping?.let { set ->
            TvLiveMenu(
                title = onNow?.title ?: "Recording", subtitle = "Recording now on ${shown.number}", logo = null,
                items = listOfNotNull(
                    TvMenuItem("Keep recording", media.watchmy.client.ui.components.WmmIcons.Record) { stopping = null },
                    if (set.canCancel) TvMenuItem("Stop recording · keep what’s recorded", media.watchmy.client.ui.components.WmmIcons.Stop) { recorder.cancel(set.id); stopping = null } else null,
                ),
                onDismiss = { stopping = null; shell.wanted = focus.record },
                note = if (set.canCancel) null else "Someone else set this recording, so only they or an admin can stop it.",
            )
        }
        if (panel == LivePanel.Number) ChannelNumberDialog(channels, numeric, ::watch, ::closePanel, onStop = { stopAndLeave() }, onInteraction = ::interact)
        channelProblem?.let { channel -> LiveMessageDialog("${channel.number} · ${channel.name}", liveTVError(channel.reason), onDismiss = { channelProblem = null; shell.wanted = focus.panel }, onStop = { stopAndLeave() }) }
    }
}

/** How dark the channel being left is while another tunes. */
private const val TUNING_DIM = 0.55f

/**
 * The warning before a recording takes this tuner.
 * It never takes focus: its keys are read first ([BannerKeys]),
 * Hold OK for Don't record it (whoever set it and admins) and Back to
 * dismiss it. TalkBack reads it out as it appears.
 */
@Composable
private fun TvRecordingTakeover(session: media.watchmy.client.model.LiveSession, recorder: media.watchmy.client.presentation.live.LiveRecordingsViewModel, format: media.watchmy.client.model.LiveClockFormat, modifier: Modifier = Modifier) {
    val state by recorder.state.collectAsStateWithLifecycle()
    val message = session.takeoverMessage(format).orEmpty()
    Column(
        modifier.width(1100.dp).background(Color(0xF2141416), RoundedCornerShape(22.dp)).border(2.dp, WmmColors.Warn, RoundedCornerShape(22.dp)).padding(28.dp)
            .semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Text(message, style = TvType.Body, color = WmmColors.Text)
        Row(horizontalArrangement = Arrangement.spacedBy(28.dp)) {
            HintBar(listOfNotNull(KeyHint(RemoteKey.HoldOk, LIVE_TAKEOVER_DONT_RECORD, holdOnly = true).takeIf { session.takeoverCanCancel }, KeyHint(RemoteKey.Back, "OK")))
        }
        state.error?.let { Text(it, style = TvType.Second, color = TvPalette.Muted) }
    }
}
