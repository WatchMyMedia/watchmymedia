package media.watchmy.client.mobile.player

import media.watchmy.client.mobile.components.KeyboardPaddedByContent
import media.watchmy.client.presentation.player.SceneViewModel
import media.watchmy.client.model.SceneAsk
import media.watchmy.client.model.SceneQuestion
import media.watchmy.client.model.at
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.annotation.OptIn
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toAndroidRect
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.createSavedStateHandle
import androidx.lifecycle.viewmodel.compose.viewModel
import media.watchmy.client.presentation.Load
import media.watchmy.client.presentation.player.PlayerEpisodesViewModel
import media.watchmy.client.presentation.player.PlayerSelection
import media.watchmy.client.presentation.player.PlayerViewModel
import media.watchmy.client.presentation.player.handOver
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.compose.PlayerSurface
import androidx.media3.ui.compose.modifiers.resizeWithContentScale
import androidx.media3.ui.compose.state.rememberPresentationState
import kotlinx.coroutines.delay
import media.watchmy.client.model.CastState
import media.watchmy.client.model.ImageSize
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.PlaybackController
import media.watchmy.client.model.PlayerEvent
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.PlayerUiState
import media.watchmy.client.model.deviceName
import media.watchmy.client.model.tracks
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.TabletLayout
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.Artwork
import media.watchmy.client.ui.components.SubtitleCues
import media.watchmy.client.ui.components.at
import media.watchmy.client.ui.components.playerSubtitleSize
import media.watchmy.client.ui.components.rememberSystemCaptionLook
import media.watchmy.client.ui.rememberTabletLayout
import media.watchmy.client.ui.components.WmmIcons

/**
 * The phone player: landscape, full screen, touch controls over the video,
 * with Skip Intro, the Next Episode card and the picker for audio,
 * subtitles and quality. It renders a [PlaybackController] from the app's
 * services, which does the playing and its rules; this screen only shows
 * its state and passes on what the viewer does.
 *
 * While casting it is the TV's remote instead: the same
 * controls over the backdrop, driving the cast service's remote controller,
 * in any orientation. The play moves across as casting starts (the TV takes
 * over from this position, with these tracks) and ends (it offers to carry on
 * here).
 */
@Composable
fun PlayerScreen(request: PlayRequest, onExit: () -> Unit) {
    val services = LocalAppServices.current
    val castState by services.cast.state.collectAsStateWithLifecycle()
    // Another server's copy plays here: a cast goes as the server in use, which doesn't have this file.
    val castDevice = (castState as? CastState.Connected)?.deviceName.takeIf { request.recordingId == null && request.serverId == null }
    // The play, on this screen's nav entry: where it is now (here or on a TV) and what it is, through a
    // recreated activity or process death (a handover carries the position and tracks).
    val model = viewModel { PlayerViewModel(services.playback, createSavedStateHandle(), request, onTv = castDevice != null) }
    val selection by model.selection.collectAsStateWithLifecycle()
    val remote by model.remote.collectAsStateWithLifecycle()
    CompositionLocalProvider(LocalContentColor provides WmmColors.Text) {
        // The model stays here; its players get its parts (compose-lints: no ViewModel forwarding).
        if (remote) {
            RemotePlayer(selection, model::start, castState, onExit, onPlay = model::select, onContinueHere = model::continueHere)
        } else {
            // The model's, kept through recreation; casting releases it, which reports the play stopped here.
            val controller = remember(model) { model.controller() }
            LocalPlayer(controller, selection, model::start, playingFileId = { model.fileId.value }, castDevice, onExit, onPlay = model::select, onCast = model::castTo)
        }
    }
}

@Composable
private fun LocalPlayer(
    controller: PlaybackController,
    selection: PlayerSelection,
    start: (PlaybackController) -> Unit,
    playingFileId: () -> Long,
    castDevice: String?,
    onExit: () -> Unit,
    onPlay: (PlayRequest) -> Unit,
    onCast: (PlayRequest) -> Unit,
) {
    StartSelectedPlayback(selection, controller, start)
    // A Cast device connected while playing here: the TV carries on.
    LaunchedEffect(castDevice) {
        if (castDevice != null) onCast(handOver(selection.request, playingFileId(), controller.state.value, controller.progress.value.positionMs))
    }
    PlayerContent(controller, selection, onExit, onPlay, remoteDevice = null)
}

@Composable
private fun RemotePlayer(selection: PlayerSelection, start: (PlaybackController) -> Unit, castState: CastState, onExit: () -> Unit, onPlay: (PlayRequest) -> Unit, onContinueHere: (PlayRequest) -> Unit) {
    val request = selection.request
    val cast = LocalAppServices.current.cast
    val controller = cast.remote
    StartSelectedPlayback(selection, controller, start)
    // The device's name and what it plays outlive the session, for the offer to carry on here.
    val device = latest(castState.deviceName) ?: "TV"
    val playing = latest(cast.nowPlaying.collectAsStateWithLifecycle().value) ?: request
    var offer by remember { mutableStateOf<PlayRequest?>(null) }
    val gone = castState !is CastState.Connected && castState !is CastState.Connecting
    LaunchedEffect(gone) {
        offer = if (gone) handOver(playing, playing.fileId, controller.state.value, controller.progress.value.positionMs) else null
    }
    PlayerContent(controller, selection, onExit, onPlay, remoteDevice = device)
    offer?.let { here -> ContinueHereDialog(device, onContinue = { onContinueHere(here) }, onLeave = onExit) }
}


@OptIn(UnstableApi::class)
@Composable
private fun PlayerContent(controller: PlaybackController, selection: PlayerSelection, onExit: () -> Unit, onPlay: (PlayRequest) -> Unit, remoteDevice: String?) {
    val request = selection.request
    val local = remoteDevice == null
    val services = LocalAppServices.current
    val library = LocalAppServices.current.library.let { root -> remember(selection.request.serverId) { root.at(selection.request.serverId) ?: root } }
    val state by controller.state.collectAsStateWithLifecycle()
    // Save for everyone in the player's timing is for admins.
    val admin = LocalAppServices.current.auth.user.collectAsStateWithLifecycle().value?.isAdmin == true
    // Read only by the scrubber and the clocks, through the lambda, so its ticks recompose only them.
    val progress = controller.progress.collectAsStateWithLifecycle()
    val readProgress = { progress.value }
    val tablet = TabletLayout.usesTabletPlayer(rememberTabletLayout().widthDp, LocalConfiguration.current.smallestScreenWidthDp)
    // A foldable's folds: half open on a table, the picture stands on the upper half and the controls lie on the lower (Tabletop.kt).
    val windowFold = rememberWindowFold()
    val episodesModel: PlayerEpisodesViewModel = viewModel { PlayerEpisodesViewModel(library) }
    val episodes by episodesModel.state.collectAsStateWithLifecycle()
    var playingFileId by remember(selection) { mutableLongStateOf(request.fileId) }
    var showEpisodes by remember { mutableStateOf(false) }
    val listsEpisodes = tablet || windowFold.across != null
    LaunchedEffect(listsEpisodes, playingFileId) {
        // The shared episode list (core:presentation): the request first, then the file the play moved on to.
        if (listsEpisodes && request.recordingId == null) {
            if (playingFileId == request.fileId) episodesModel.load(request) else episodesModel.playing(playingFileId)
        }
    }
    val activity = LocalActivity.current as? ComponentActivity
    val exit by rememberUpdatedState(onExit)

    var exited by remember { mutableStateOf(false) }
    // Questions about this moment: the server in use's, for a file played here from it, never a cast, a download played offline, a recording or a trailer.
    val sceneModel: SceneViewModel = viewModel { SceneViewModel(services.ai) }
    val scene by sceneModel.state.collectAsStateWithLifecycle()
    val sceneOffered = scene.available && local && !state.isOffline && request.recordingId == null && request.serverId == null && !request.trailer
    var typingQuestion by remember { mutableStateOf(false) }
    // Folded into their icon, or out beside it (SceneIcon); where they sit, so a press on another control can fold them.
    var sceneIcon by remember(playingFileId, selection) { mutableStateOf(SceneIcon()) }
    val questionsOnPicture = remember { QuestionsArea() }
    val questionsOnTabletop = remember { QuestionsArea() }
    var resumeAfterTyping by remember(playingFileId, selection) { mutableStateOf(false) }
    var controls by remember(playingFileId, selection) { mutableStateOf(ControlsState(lastInputMs = now())) }
    var picker by remember(playingFileId, selection) { mutableStateOf<PickerTab?>(null) }
    var resumeAfterPicker by remember(playingFileId, selection) { mutableStateOf(false) }
    var scrubbing by remember(playingFileId, selection) { mutableStateOf(false) }
    var rotationLocked by remember { mutableStateOf(false) }
    var exitAfterMessage by remember(playingFileId, selection) { mutableStateOf(false) }
    var videoBounds by remember { mutableStateOf<android.graphics.Rect?>(null) }
    // Fit or fill (PlayerFitFill): kept for the rest of the play, and said for a moment on each switch.
    var fill by rememberSaveable { mutableStateOf(false) }
    var fillNote by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(fillNote) {
        if (fillNote != null) {
            delay(FILL_NOTE_MS)
            fillNote = null
        }
    }
    val seek = rememberSeekForFile(playingFileId, selection.generation)
    var ripple by remember(playingFileId, selection) { mutableStateOf<SeekBurst?>(null) }
    var rippleShown by remember(playingFileId, selection) { mutableStateOf(false) }

    fun leave(stop: Boolean) {
        if (exited) return
        exited = true
        // Leaving the remote leaves the TV playing (the mini controller has it).
        if (stop && local) controller.stop()
        exit()
    }

    /** Every touch and choice counts as the viewer being there (Still watching) and keeps the controls up. */
    fun input() {
        controller.noteUserInput()
        controls = controls.touched(now())
    }

    fun act(block: PlaybackController.() -> Unit) {
        input()
        controller.block()
    }

    fun openPicker(tab: PickerTab) {
        input()
        // The phone sheet pauses; tablets keep playing beside their panel.
        resumeAfterPicker = !tablet && state.status == PlayerStatus.Playing
        if (resumeAfterPicker) controller.pause()
        showEpisodes = false
        picker = tab
    }

    /**
     * The field for a question of one's own opens or closes. The picture
     * pauses while it is open, so the question is about the moment it was
     * opened at, and the keyboard covers most of it anyway; × plays on if it
     * was playing.
     */
    fun typeQuestion(on: Boolean) {
        input()
        typingQuestion = on
        sceneIcon = sceneIcon.typing(on, now())
        if (on) {
            resumeAfterTyping = state.status == PlayerStatus.Playing || state.status == PlayerStatus.Buffering
            if (resumeAfterTyping) controller.pause()
        } else {
            if (resumeAfterTyping) controller.play()
            resumeAfterTyping = false
        }
    }

    /** Asks about this moment: the picture pauses, and the answer opens over it. */
    fun askScene(question: SceneQuestion, text: String?) {
        input()
        typingQuestion = false
        resumeAfterTyping = false
        sceneIcon = sceneIcon.folded()
        if (state.status == PlayerStatus.Playing || state.status == PlayerStatus.Buffering) controller.pause()
        val subtitle = state.subtitles.firstOrNull { it.id == state.selectedSubtitle }?.language
        sceneModel.ask(SceneAsk(playingFileId, scene.asked?.positionMs ?: progress.value.positionMs, question, text, subtitleLanguage = subtitle))
        controls = controls.hidden()
    }

    /** The answer put away; [resume] plays on from where it paused. */
    fun closeScene(resume: Boolean) {
        sceneModel.close()
        // The person has just asked: the controls come back with the questions folded.
        sceneIcon = sceneIcon.answered()
        if (resume) controller.play()
        controls = controls.shown(now())
    }

    /** Sound and subtitle timing in the pickers, as the person may change them; [preview] is the phone sheet's paused frame. */
    fun pickerExtras(preview: (@Composable () -> Unit)?) = PickerExtras(
        onSound = { setting, level -> act { setSound(setting, level) } },
        onTiming = { action ->
            act {
                when (action) {
                    is TimingAction.Move -> moveSubtitleTiming(action.deltaMs)
                    TimingAction.Reset -> resetSubtitleTiming()
                    TimingAction.SaveForEveryone -> saveSubtitleTimingForEveryone()
                    TimingAction.Retry -> retrySubtitleTiming()
                }
            }
        },
        admin = admin,
        preview = preview,
    )

    fun closePicker() {
        if (picker == null) return
        picker = null
        if (resumeAfterPicker) controller.play()
        resumeAfterPicker = false
        controls = controls.shown(now())
    }

    LaunchedEffect(controller, selection) {
        controller.events.collect { event ->
            when (event) {
                // An admin's stop shows its message first; OK leaves.
                PlayerEvent.Exit -> if (controller.state.value.stopMessage != null) exitAfterMessage = true else leave(stop = false)
                is PlayerEvent.StartedNext -> {
                    playingFileId = event.fileId
                    closePicker()
                    controls = controls.shown(now())
                }
            }
        }
    }

    val playing = state.status == PlayerStatus.Playing || state.status == PlayerStatus.Buffering
    val player by controller.player.collectAsStateWithLifecycle()
    val presentation = player?.let { rememberPresentationState(it) }
    val pip = activity?.takeIf { local }?.let {
        rememberPictureInPicture(
            it,
            aspect = pipAspectRatio(presentation?.videoSizeDp?.width, presentation?.videoSizeDp?.height),
            sourceRect = videoBounds,
            playing = playing,
            onAction = { action ->
                when (action) {
                    PipAction.Replay -> act { seekBy(-DoubleTapSeek.STEP_MS) }
                    PipAction.PlayPause -> act { togglePlayPause() }
                    PipAction.Forward -> act { seekBy(DoubleTapSeek.STEP_MS) }
                }
            },
        )
    }
    val inPip = pip?.active == true

    // Where the player is in the window, to put the fold's place in its own terms.
    var frame by remember { mutableStateOf<androidx.compose.ui.geometry.Rect?>(null) }
    val fold = foldIn(windowFold.across, frame)
    // Use the whole screen, from the tabletop: the flat layout until the screen is laid flat or closed.
    var wholeScreen by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(windowFold.halfOpen) { if (!windowFold.halfOpen) wholeScreen = false }
    val tabletop = local && fold != null && !wholeScreen && !inPip
    var chosenTab by rememberSaveable { mutableStateOf<TabletopTab?>(null) }
    val tabs = tabletopTabs(episode = episodes.available, offline = state.isOffline)
    // The tab below the fold and the panel beside the picture are one choice, carried across each fold.
    var wasTabletop by remember { mutableStateOf(false) }
    LaunchedEffect(tabletop) {
        if (tabletop == wasTabletop) return@LaunchedEffect
        wasTabletop = tabletop
        if (tabletop) {
            chosenTab = tabFromPanel(picker, showEpisodes, chosenTab)
            showEpisodes = false
            closePicker()
        } else {
            // Laid flat or closed, rather than Use the whole screen or picture in picture.
            if (windowFold.across == null && !inPip) {
                when (val panel = panelFromTab(shownTab(chosenTab, tabs), tablet, episodes.available)) {
                    FlatPanel.Episodes -> showEpisodes = true
                    is FlatPanel.Picker -> picker = panel.tab
                    null -> Unit
                }
            }
            controls = controls.shown(now())
        }
    }

    // While a fold is half open nothing is pinned (LandscapeLock), so the lock isn't offered.
    val rotationLockWorks = rememberRotationLockWorks(activity) && !windowFold.halfOpen
    if (activity != null && local) {
        LandscapeLock(activity, pinned = rotationLocked, halfOpen = windowFold.halfOpen)
        HideSystemBars(activity.window)
        KeyboardPaddedByContent(activity.window)
    }
    if (local) {
        KeepScreenOn(playing || state.status == PlayerStatus.Loading)
        // Leaving the app without picture in picture, or closing the picture-in-picture window, pauses.
        LifecycleEventEffect(Lifecycle.Event.ON_STOP) { controller.pause() }
    }

    LaunchedEffect(inPip) {
        if (inPip) {
            closePicker()
            showEpisodes = false
            controls = controls.hidden()
        } else {
            controls = controls.shown(now())
        }
    }
    LaunchedEffect(inPip, exitAfterMessage) { if (inPip && exitAfterMessage) leave(stop = false) }

    // A remote keeps its controls up.
    // Below the fold the controls cover nothing, so they stay.
    val autoHide = local && !tabletop && ControlsState.autoHides(state.status, scrubbing, picker != null || showEpisodes || typingQuestion || scene.open || sceneIcon.state == SceneIconState.Menu)
    AutoHideControls(controls, autoHide, reset = playingFileId to selection) { controls = controls.hidden() }
    // Out beside their icon, the questions fold by themselves a while after they came out or were last touched.
    LaunchedEffect(sceneIcon) {
        val at = sceneIcon.foldAtMs() ?: return@LaunchedEffect
        delay((at - now()).coerceAtLeast(0))
        sceneIcon = sceneIcon.folded()
    }
    LaunchedEffect(ripple, playingFileId, selection) {
        if (ripple != null) {
            delay(DoubleTapSeek.WINDOW_MS + 300)
            rippleShown = false
        }
    }

    BackHandler(enabled = !inPip) {
        input()
        when {
            scene.open -> closeScene(resume = false)
            picker != null -> closePicker()
            showEpisodes -> showEpisodes = false
            wholeScreen && fold != null -> wholeScreen = false
            state.upNext != null -> controller.watchCredits()
            else -> leave(stop = true)
        }
    }

    PlayerShell(
        keys = ::fileKeyboardAction,
        keysEnabled = !inPip && picker == null && !showEpisodes,
        onKey = { action ->
            when (action) {
                KeyboardAction.TogglePlayPause -> act { togglePlayPause() }
                is KeyboardAction.SeekBy -> act { seekBy(action.deltaMs) }
                is KeyboardAction.ChannelBy -> Unit
            }
        },
        onTouch = ::input,
        modifier = Modifier.onGloballyPositioned { frame = it.boundsInWindow() },
    ) {
        val split = fold?.takeIf { tabletop }
        val portrait = tablet && maxHeight > maxWidth && !inPip && split == null
        val videoHeight = maxWidth * 9 / 16
        val crop = fillCrop(presentation?.videoSizeDp?.width, presentation?.videoSizeDp?.height, maxWidth.value, maxHeight.value)
        val fillOffered = local && !portrait && !inPip && split == null && offersFill(crop)
        val filling = fill && fillOffered
        val setFill = { on: Boolean ->
            if (fillOffered && on != fill) {
                input()
                fill = on
                fillNote = fitFillNote(on, crop ?: 0f)
            }
        }
        val actions = ControlsActions(
            onBack = { leave(stop = true) },
            onTogglePlay = { act { togglePlayPause() } },
            onSeekBy = { act { seekBy(it) } },
            onSeekTo = { act { seekTo(it) } },
            onScrubbing = {
                input()
                scrubbing = it
            },
            onPicker = ::openPicker,
            onPictureInPicture = if (pip?.supported == true) {
                {
                    input()
                    pip.enter()
                }
            } else {
                null
            },
            onToggleRotationLock = {
                input()
                rotationLocked = !rotationLocked
            },
            onPlayNext = { act { playNext() } },
            onEpisodes = if (tablet && (episodes.season is Load.Ready || episodes.season is Load.Failed)) { { input(); showEpisodes = true } } else null,
            onToggleFill = { setFill(!fill) }.takeIf { fillOffered },
            onScrub = controller::scrub,
            onScrubCancel = controller::cancelScrub,
        )
        val sceneActions = SceneActions(
            onResume = { closeScene(resume = true) },
            onClose = { closeScene(resume = false) },
            onAsk = ::askScene,
            onRetry = sceneModel::retry,
        )
        val sceneCalls = SceneIconCalls(
            onAsk = ::askScene,
            onTyping = ::typeQuestion,
            onFold = {
                input()
                sceneIcon = sceneIcon.folded()
            },
            onMenu = { open ->
                input()
                sceneIcon = sceneIcon.menu(open)
            },
            onTouched = { sceneIcon = sceneIcon.touched(now()) },
        )
        Column(Modifier.fillMaxSize()) {
            Box(
                Modifier
                    .fillMaxWidth()
                    .then(
                        when {
                            split != null -> Modifier.height(split.top)
                            portrait -> Modifier.height(videoHeight)
                            else -> Modifier.weight(1f)
                        },
                    )
                    .background(Color.Black)
                    .pressesAround(questionsOnPicture) { sceneIcon = sceneIcon.pressedElsewhere() },
            ) {
                val sceneOpen = scene.open && !inPip
                // On a tabletop the picture carries no controls: they are on the half lying flat.
                val controlsShown = controls.visible && split == null && picker == null && !showEpisodes && state.error == null && !sceneOpen
                // The questions come out whenever the controls appear, and fold as they go. The tabletop's controls stay.
                val questionsShown = if (split != null) !scene.open else controlsShown
                LaunchedEffect(questionsShown, playingFileId, selection) {
                    sceneIcon = if (questionsShown) sceneIcon.controlsShown(now()) else sceneIcon.controlsHidden()
                }
                Box(Modifier.fillMaxSize().padding(end = if (tablet && !portrait && !inPip && (picker != null || showEpisodes || sceneOpen)) 452.dp else 0.dp)) {
                    VideoLayer(
                        player = player,
                        coverSurface = presentation?.coverSurface ?: true,
                        fill = filling,
                        videoSize = presentation?.videoSizeDp,
                        backdropUrl = library.imageUrl(state.backdropPath, ImageSize.W1280),
                        seed = state.title.ifEmpty { request.title },
                        remoteDevice = remoteDevice,
                        // Where the video sits full screen, for the picture-in-picture animation; not the small window's bounds.
                        onBounds = { if (!inPip && it != videoBounds) videoBounds = it },
                    )
                    player?.let {
                        // Above the scrubber while the controls show; small in picture in picture.
                        SubtitleCues(
                            it,
                            fontSize = if (inPip) 10.sp else 18.sp,
                            sidePadding = if (inPip) 8.dp else 48.dp,
                            bottomPadding = when {
                                inPip -> 6.dp
                                controlsShown -> if (portrait) 64.dp else 104.dp
                                else -> 24.dp
                            },
                            topPadding = if (inPip) 6.dp else 24.dp,
                            // The system's caption size and style (Accessibility settings), at the person's size.
                            look = rememberSystemCaptionLook().at(playerSubtitleSize(state.subtitleSize)),
                        )
                    }
                }
                if (inPip) return@Box

                TouchLayer(
                    seek = seek,
                    onTap = { controls = controls.toggled(now()) },
                    onSeek = { delta ->
                        act { seekBy(delta) }
                        ripple = seek.burst
                        rippleShown = true
                    },
                    onPinch = setFill.takeIf { fillOffered },
                )
                val shownRipple = ripple
                androidx.compose.animation.AnimatedVisibility(
                    visible = rippleShown && shownRipple != null,
                    modifier = Modifier.align(if (shownRipple?.zone == SeekZone.Back) Alignment.CenterStart else Alignment.CenterEnd),
                    enter = fadeIn(),
                    exit = fadeOut(),
                ) {
                    shownRipple?.let { SeekRipple(it) }
                }

                androidx.compose.animation.AnimatedVisibility(controlsShown, enter = fadeIn(), exit = fadeOut()) {
                    key(playingFileId, selection) {
                        PlayerControls(
                            state = state,
                            progress = readProgress,
                            remote = !local,
                            portrait = portrait,
                            rotationLocked = rotationLocked,
                            rotationLockWorks = rotationLockWorks,
                            filled = filling,
                            questions = if (sceneOffered) ({ placed -> SceneIcon(sceneIcon.state, sceneCalls, placed.questionsIn(questionsOnPicture)) }) else null,
                            actions = actions,
                        )
                    }
                }
                if ((!controls.visible || split != null) && (state.status == PlayerStatus.Loading || state.status == PlayerStatus.Buffering)) {
                    CircularProgressIndicator(Modifier.align(Alignment.Center).size(56.dp), color = WmmColors.Accent, strokeWidth = 3.dp, trackColor = Color.Transparent)
                }

                // What sits over the picture at a set distance from the controls keeps clear of what they keep
                // clear of. While casting the system bars show and the controls move in by them; a Skip button
                // that didn't sat on the end of the seek bar and the time left.
                val clear = Modifier.windowInsetsPadding(playerControlsInsets)

                // Automatic's note, under the top bar whether or not the controls show.
                val note = latest(state.note)
                androidx.compose.animation.AnimatedVisibility(
                    state.note != null && picker == null && !showEpisodes && state.error == null,
                    Modifier.align(Alignment.TopCenter).then(clear).padding(top = if (split != null) 12.dp else 76.dp, start = 16.dp, end = 16.dp),
                    enter = fadeIn(),
                    exit = fadeOut(),
                ) {
                    note?.let { AutoNote(it) }
                }
                val shownFillNote = latest(fillNote)
                androidx.compose.animation.AnimatedVisibility(
                    fillNote != null && picker == null && !showEpisodes,
                    Modifier.align(Alignment.TopCenter).then(clear).padding(top = (if (state.note != null) 48.dp else 0.dp) + (if (split != null) 12.dp else 76.dp), start = 16.dp, end = 16.dp),
                    enter = fadeIn(),
                    exit = fadeOut(),
                ) {
                    shownFillNote?.let { PlayerNote(it) }
                }

                // On a tabletop the answer opens on the half lying flat, and on a tablet held upright in the room
                // under the picture: both under the picture it is about. Inside the picture's own height it had
                // little room for its words.
                if (sceneOpen && split == null && !portrait) {
                    if (tablet) SceneSide(scene, sceneActions, Modifier.align(Alignment.CenterEnd))
                    else SceneSheet(scene, sceneActions, Modifier.fillMaxSize())
                }
                val upNext = latest(state.upNext)
                // A question's answer has the picture paused under it: the card and Skip wait until it closes.
                val cardShown = state.upNext != null && (!controls.visible || split != null) && picker == null && !showEpisodes && !sceneOpen && state.error == null
                androidx.compose.animation.AnimatedVisibility(cardShown && split == null, Modifier.align(Alignment.BottomStart).then(clear).padding(start = 16.dp, bottom = 20.dp), enter = fadeIn(), exit = fadeOut()) {
                    MiniProgress(readProgress)
                }
                androidx.compose.animation.AnimatedVisibility(
                    cardShown,
                    Modifier.align(Alignment.BottomEnd).then(clear).padding(end = 16.dp, bottom = 16.dp),
                    enter = fadeIn() + slideInHorizontally { it / 3 },
                    exit = fadeOut(),
                ) {
                    upNext?.let {
                        NextEpisodeCard(
                            prompt = it,
                            stillUrl = library.imageUrl(it.next.stillPath, ImageSize.W342),
                            onPlayNow = { act { playNext() } },
                            onWatchCredits = { act { watchCredits() } },
                        )
                    }
                }

                val skip = latest(state.skip)
                val skipBottom by animateDpAsState(if (controls.visible && split == null) { if (portrait) 64.dp else 112.dp } else 24.dp, label = "skipBottom")
                androidx.compose.animation.AnimatedVisibility(
                    // It makes way for a seek thumbnail (PlayerScrub).
                    state.skip != null && picker == null && !showEpisodes && !sceneOpen && !cardShown && state.error == null && !(scrubbing && state.trickplay != null),
                    Modifier.align(Alignment.BottomEnd).then(clear).padding(end = 16.dp, bottom = skipBottom),
                    enter = fadeIn(),
                    exit = fadeOut(),
                ) {
                    skip?.let { SkipButton(it, onSkip = { act { skip() } }) }
                }

                androidx.compose.animation.AnimatedVisibility(picker != null && !tablet, enter = fadeIn(), exit = fadeOut()) {
                    PickerBackdrop(state.title, state.subtitle, paused = state.status == PlayerStatus.Paused)
                }
                state.error?.let { ErrorOverlay(it, onRetry = { act { start(request) } }, onBack = { leave(stop = true) }) }
            }

            if (split != null) {
                Spacer(Modifier.height(split.bottom - split.top))
                key(playingFileId, selection) {
                    TabletopControls(
                        state = state,
                        progress = readProgress,
                        actions = actions,
                        tabs = tabs,
                        tab = shownTab(chosenTab, tabs),
                        onTab = { input(); chosenTab = it },
                        onWholeScreen = { input(); wholeScreen = true },
                        content = { tab, wide, placed ->
                            if (tab == TabletopTab.Episodes) {
                                TabletopEpisodes(episodes, wide, onPlay = { input(); onPlay(it) }, onRetry = episodesModel::retry, playRequest = episodesModel::playRequest, modifier = placed)
                            } else {
                                TabletopTrackOptions(
                                    state.tracks, quality = tab == TabletopTab.Quality, wide = wide,
                                    onAudio = { act { selectAudio(it) } },
                                    onSubtitle = { act { selectSubtitle(it) } },
                                    onDownload = { act { downloadSubtitle(it) } },
                                    onQuality = { act { selectQuality(it) } },
                                    modifier = placed,
                                    extras = pickerExtras(preview = null),
                                )
                            }
                        },
                        modifier = Modifier.weight(1f).fillMaxWidth().pressesAround(questionsOnTabletop) { sceneIcon = sceneIcon.pressedElsewhere() },
                        questions = if (sceneOffered && !scene.open) ({ placed -> SceneIcon(sceneIcon.state, sceneCalls, placed.questionsIn(questionsOnTabletop)) }) else null,
                        answer = if (scene.open) ({ placed -> SceneSheet(scene, sceneActions, placed) }) else null,
                    )
                }
            } else if (portrait && scene.open) {
                SceneSheet(scene, sceneActions, Modifier.weight(1f).fillMaxWidth())
            } else if (portrait) {
                PortraitPlayerDetails(
                    state, episodes, ::openPicker,
                    onPlay = { input(); showEpisodes = false; onPlay(it) },
                    onRetry = episodesModel::retry,
                    playRequest = episodesModel::playRequest,
                    modifier = Modifier.weight(1f).fillMaxWidth(),
                )
            }
        }
        if (!inPip) {
            picker?.let { tab ->
                // The sheet pauses the phone's video: the paused frame's cue shows the timing move.
                val extras = pickerExtras(preview = player?.takeIf { !tablet }?.let { p -> { TimingPreview(p, readProgress().positionMs) } })
                if (tablet) TabletTrackPicker(
                    state.tracks, tab,
                    onAudio = { act { selectAudio(it) } },
                    onSubtitle = { act { selectSubtitle(it) } },
                    onDownload = { act { downloadSubtitle(it) } },
                    onQuality = { act { selectQuality(it) } },
                    onDismiss = ::closePicker,
                    extras = extras,
                ) else TrackPicker(
                    state.tracks, tab,
                    onAudio = { act { selectAudio(it) } },
                    onSubtitle = { act { selectSubtitle(it) } },
                    onDownload = { act { downloadSubtitle(it) } },
                    onQuality = { act { selectQuality(it) } },
                    onDismiss = ::closePicker,
                    extras = extras,
                )
            }
            if (tablet && showEpisodes) PlayerEpisodesPanel(
                episodes,
                onPlay = { input(); showEpisodes = false; onPlay(it) },
                onRetry = episodesModel::retry,
                playRequest = episodesModel::playRequest,
                onDismiss = { showEpisodes = false; controls = controls.shown(now()) },
            )
        }
    }
    if (inPip) return
    if (state.askStillWatching) {
        StillWatchingDialog(state.title, state.subtitle, onAnswer = { keep -> act { answerStillWatching(keep) } })
    }
    state.stopMessage?.let { StopMessageDialog(it, onOk = { leave(stop = false) }) }
}

/** The video, fitted to the screen; the backdrop, dimmed, until there is a picture (and in fakes, which have no video). */
@OptIn(UnstableApi::class)
@Composable
private fun VideoLayer(
    player: Player?,
    coverSurface: Boolean,
    fill: Boolean,
    videoSize: androidx.compose.ui.geometry.Size?,
    backdropUrl: String?,
    seed: String,
    remoteDevice: String?,
    onBounds: (android.graphics.Rect) -> Unit,
) {
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        // The surface goes in as soon as there is a player: the video size and the first
        // frame only arrive once the decoder has somewhere to draw. Until then it fills the
        // screen under the backdrop.
        if (player != null) {
            PlayerSurface(
                player,
                Modifier
                    .resizeWithContentScale(if (fill) ContentScale.Crop else ContentScale.Fit, videoSize)
                    .onGloballyPositioned { onBounds(it.boundsInWindow().toAndroidRect()) },
            )
        }
        if (player == null || coverSurface) {
            Artwork(
                url = backdropUrl,
                seed = seed,
                contentDescription = null,
                modifier = Modifier.fillMaxSize().onGloballyPositioned { if (player == null) onBounds(it.boundsInWindow().toAndroidRect()) },
                overlay = { Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = if (remoteDevice != null) 0.6f else 0.35f))) },
            )
        }
        remoteDevice?.let { PlayingOn(it, Modifier.align(Alignment.Center).padding(bottom = 140.dp)) }
    }
}

/** Where the video would be while casting: which TV has it. */
@Composable
private fun PlayingOn(device: String, modifier: Modifier = Modifier) {
    Row(modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Icon(WmmIcons.Cast, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.size(20.dp))
        Text("Playing on $device", style = PlayerType.Subtitle.copy(color = WmmColors.Text), maxLines = 1)
    }
}

/**
 * Taps on the video: a tap shows or hides the controls; a double tap on the
 * left or right seeks (see [DoubleTapSeek]), and further taps on that side
 * keep seeking without waiting for a double tap. A tap in the middle, where
 * a double tap doesn't seek, shows or hides the controls at once rather
 * than after the double-tap wait; a quick second
 * tap there is taken as part of it. Pinching out fills the screen with the
 * picture and pinching in fits it ([onPinch]: true to fill).
 */
@Composable
internal fun TouchLayer(seek: DoubleTapSeek, onTap: () -> Unit, onSeek: (Long) -> Unit, modifier: Modifier = Modifier, onPinch: ((Boolean) -> Unit)? = null) {
    val tap by rememberUpdatedState(onTap)
    val seekBy by rememberUpdatedState(onSeek)
    val pinch by rememberUpdatedState(onPinch)
    key(seek) {
        Box(
            modifier.fillMaxSize().pointerInput(Unit) {
                // Two fingers only, so a tap or a one-finger drag is left to the taps below.
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false)
                    var zoom = 1f
                    do {
                        val event = awaitPointerEvent()
                        if (event.changes.count { it.pressed } >= 2) {
                            zoom *= event.calculateZoom()
                            event.changes.forEach { if (it.positionChanged()) it.consume() }
                        }
                    } while (event.changes.any { it.pressed })
                    when {
                        zoom > PINCH_FILL -> pinch?.invoke(true)
                        zoom < 1 / PINCH_FILL -> pinch?.invoke(false)
                    }
                }
            }.pointerInput(seek) {
                awaitEachGesture {
                    awaitFirstDown()
                    val up = waitForUpOrCancellation() ?: return@awaitEachGesture
                    val width = size.width.toFloat()
                    seek.onTap(up.position.x, width, up.uptimeMillis)?.let {
                        seekBy(it)
                        return@awaitEachGesture
                    }
                    if (seekZone(up.position.x, width) == SeekZone.None) {
                        tap()
                        withTimeoutOrNull(viewConfiguration.doubleTapTimeoutMillis) { awaitFirstDown() }?.let { waitForUpOrCancellation() }
                        return@awaitEachGesture
                    }
                    val second = withTimeoutOrNull(viewConfiguration.doubleTapTimeoutMillis) { awaitFirstDown() }
                    if (second == null) {
                        tap()
                        return@awaitEachGesture
                    }
                    waitForUpOrCancellation()
                    val delta = seek.onDoubleTap(second.position.x, width, second.uptimeMillis)
                    if (delta != null) seekBy(delta) else tap()
                }
            },
        )
    }
}

/** How long the note after switching between fit and fill shows. */
private const val FILL_NOTE_MS = 2_500L

/** How far two fingers pinch, out or in, before the picture fills the screen or fits it. */
private const val PINCH_FILL = 1.15f

private class Last<T>(var value: T?)

/** [value], or the last non-null one, so content can fade out after its value is gone. */
@Composable
private fun <T : Any> latest(value: T?): T? {
    val last = remember { Last<T>(null) }
    if (value != null) last.value = value
    return value ?: last.value
}

private fun now() = playerNow()
