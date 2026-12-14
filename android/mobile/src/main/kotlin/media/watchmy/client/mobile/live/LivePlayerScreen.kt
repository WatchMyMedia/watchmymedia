package media.watchmy.client.mobile.live

import android.annotation.SuppressLint
import android.app.Activity
import android.content.pm.ActivityInfo
import android.provider.Settings
import android.view.OrientationEventListener
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.annotation.OptIn
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.VectorConverter
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.RadioButton
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toAndroidRect
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.zIndex
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.compose.PlayerSurface
import androidx.media3.ui.compose.modifiers.resizeWithContentScale
import androidx.media3.ui.compose.state.rememberPresentationState
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import media.watchmy.client.mobile.components.CastButton
import media.watchmy.client.mobile.components.FilledButton
import media.watchmy.client.mobile.components.GoldTextButton
import media.watchmy.client.mobile.components.TonalButton
import media.watchmy.client.mobile.components.WithName
import media.watchmy.client.mobile.player.AutoHideControls
import media.watchmy.client.mobile.player.ControlsState
import media.watchmy.client.mobile.player.HideSystemBars
import media.watchmy.client.mobile.player.KeepScreenOn
import media.watchmy.client.mobile.player.KeyboardAction
import media.watchmy.client.mobile.player.PipAction
import media.watchmy.client.mobile.player.PlayerShell
import media.watchmy.client.mobile.player.TabletopWide
import media.watchmy.client.mobile.player.foldIn
import media.watchmy.client.mobile.player.rememberWindowFold
import media.watchmy.client.mobile.player.liveKeyboardAction
import media.watchmy.client.mobile.player.pipAspectRatio
import media.watchmy.client.mobile.player.playerControlsInsets
import media.watchmy.client.mobile.player.playerNow
import media.watchmy.client.mobile.player.rememberPictureInPicture
import media.watchmy.client.mobile.settings.rememberReducedMotion
import media.watchmy.client.model.CastState
import media.watchmy.client.model.LIVE_QUALITIES
import media.watchmy.client.model.LIVE_TAKEOVER_DONT_RECORD
import media.watchmy.client.model.LiveChange
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LiveClockFormat
import media.watchmy.client.model.LivePlaybackController
import media.watchmy.client.model.LivePlayerState
import media.watchmy.client.model.LiveSession
import media.watchmy.client.model.LiveTarget
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.StreamQuality
import media.watchmy.client.model.changeFailed
import media.watchmy.client.model.changing
import media.watchmy.client.model.forLiveTV
import media.watchmy.client.model.liveQualityLabel
import media.watchmy.client.model.liveSwitchMessage
import media.watchmy.client.model.liveTVError
import media.watchmy.client.model.onAt
import media.watchmy.client.model.takeoverKey
import media.watchmy.client.model.takeoverMessage
import media.watchmy.client.presentation.live.LiveWatching
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.ShowsLiveChannels
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.ChannelLogo
import media.watchmy.client.ui.components.LiveMark
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.ui.components.rememberLiveClockFormat
import media.watchmy.client.ui.components.rememberLiveNow

/** What lies over the full picture: On now at the side, the guide with the picture in its corner (a phone on its side), or Quality. */
private enum class LiveLayer { None, OnNow, Guide, Quality }

/** What shows under the picture on a phone held upright. */
private enum class LiveBelow { OnNow, Guide }

/** How long casting waits for this phone's tuner to come back before it asks the TV anyway. */
private const val STOP_HERE_MS = 5_000L

/** The picture beside the guide on a phone held on its side. */
private val SmallPictureWidth = 300.dp
private val SmallPictureHeight = 169.dp

/** On now and Quality on the full picture. */
private val SidePanelWidth = 320.dp

/**
 * The live player, drawing the channel Live TV keeps on ([LocalLiveWatching]):
 * on a phone held upright the picture is pinned at the top with On now or the
 * guide under it; on its side, and on a tablet, the full picture with On now,
 * Guide, Last channel and Quality in its bottom row. A channel picked in On now
 * or the guide changes the picture in place. With [listings] the banner and On
 * now say what is on (from [channels]' now and next); a tablet's Guide goes to
 * [onGuide], the Live TV guide, with the channel still playing.
 *
 * With [castable] (the server lets this account cast a channel) the header
 * has the Cast button, and the screen becomes the TV's remote while a
 * channel plays there: connecting a TV stops the play here and starts it on
 * the TV, and Continue on this phone brings it back. [onTv] opens it as the
 * remote, casting [target] unless the TV already plays it.
 */
@Composable
fun LivePlayerScreen(
    target: LiveTarget,
    channels: List<LiveChannel>,
    onExit: () -> Unit,
    modifier: Modifier = Modifier,
    listings: Boolean = false,
    onGuide: () -> Unit = onExit,
    castable: Boolean = false,
    onTv: Boolean = false,
    onRecordings: () -> Unit = onGuide,
    onPlayRecording: (PlayRequest) -> Unit = {},
) {
    // Now and next on the player (banner, On now, picture in picture) follow the polled channel list.
    ShowsLiveChannels()
    val services = LocalAppServices.current
    val watching = rememberLiveWatching()
    var where by rememberSaveable { mutableStateOf(if (onTv && castable) LiveWhere.Tv else LiveWhere.Phone) }
    var here by remember { mutableStateOf(target) }
    // A channel playing in the tablet's guide gives its tuner back before the TV asks for one.
    var handedOver by remember { mutableStateOf(where == LiveWhere.Phone || watching.current.value == null) }
    if (!handedOver) {
        LaunchedEffect(watching) {
            watching.current.value?.let { controller -> withTimeoutOrNull(STOP_HERE_MS) { controller.stopAndRelease() } }
            handedOver = true
        }
    }
    when (where) {
        LiveWhere.Phone -> LocalLivePlayer(
            watching, here, channels, onExit, listings, onGuide, castable,
            onCast = { channel ->
                here = LiveTarget(channel)
                where = LiveWhere.Tv
            },
            onNotLive = { where = LiveWhere.NotLive },
            modifier = modifier,
            onRecordings = onRecordings,
            onPlayRecording = onPlayRecording,
        )
        LiveWhere.Tv, LiveWhere.NotLive -> if (handedOver) {
            LiveRemote(
                target = here, channels = channels, listings = listings, castNow = onTv && where == LiveWhere.Tv,
                onExit = onExit, onGuide = onGuide, modifier = modifier,
                onHere = { channel ->
                    here = LiveTarget(channel)
                    where = LiveWhere.Phone
                },
                quality = { services.preferences.quality.value.forLiveTV(services.cast.live.state.value.automaticAvailable) },
            )
        } else {
            Box(modifier.fillMaxSize().background(WmmColors.Ground))
        }
    }
}

/** Where the channel plays: here, on the TV, or nowhere yet because the TV can't play Live TV. */
internal enum class LiveWhere { Phone, Tv, NotLive }

@OptIn(UnstableApi::class)
@Composable
private fun LocalLivePlayer(
    watching: LiveWatching,
    target: LiveTarget,
    channels: List<LiveChannel>,
    onExit: () -> Unit,
    listings: Boolean,
    onGuide: () -> Unit,
    castable: Boolean,
    onCast: (LiveChannel) -> Unit,
    onNotLive: () -> Unit,
    modifier: Modifier = Modifier,
    onRecordings: () -> Unit = onGuide,
    onPlayRecording: (PlayRequest) -> Unit = {},
) {
    val services = LocalAppServices.current
    // Live TV's one controller: the guide drew it too, so opening the player never starts the channel again.
    val controller = remember(watching) { watching.controller() }
    val state by controller.state.collectAsStateWithLifecycle()
    val player by controller.player.collectAsStateWithLifecycle()
    val lastId by watching.lastChannelId.collectAsStateWithLifecycle()
    // The channel the player opened on; a channel picked later changes the picture in place.
    LaunchedEffect(watching, target) { watching.watch(target.channel) }
    // A TV connected while this plays: stop here first (the tuners are few), then play it on the TV.
    val castState by services.cast.state.collectAsStateWithLifecycle()
    val remote by services.cast.live.state.collectAsStateWithLifecycle()
    val device = (castState as? CastState.Connected)?.deviceName
    var connectedBefore by remember { mutableStateOf(device) }
    LaunchedEffect(device, remote.receiverLive, castable) {
        if (device == null) connectedBefore = null
        if (!castable || device == null || device == connectedBefore) return@LaunchedEffect
        when (remote.receiverLive) {
            true -> {
                val channel = controller.state.value.target?.channel ?: target.channel
                val quality = controller.state.value.quality
                withTimeoutOrNull(STOP_HERE_MS) { controller.stopAndRelease() }
                services.cast.live.cast(channel, quality)
                onCast(channel)
            }
            false -> onNotLive()
            null -> Unit
        }
    }
    // Live playback keeps a tuner: leaving the app releases it instead of silently keeping a lease. The nav
    // host stops its channel; a player drawn on its own stops here (its entry also stops when Back closes it).
    val shared = LocalLiveWatching.current != null
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { if (!shared) controller.stop() }
    val activity = LocalActivity.current
    val originalOrientation = remember(activity) { activity?.requestedOrientation ?: ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED }
    DisposableEffect(activity, originalOrientation) {
        onDispose { activity?.requestedOrientation = originalOrientation }
    }
    // Full screen and Back turn the screen ahead of the phone; once the phone turns too, rotation follows it again.
    var lockedTo by remember { mutableStateOf<Int?>(null) }
    lockedTo?.let { lock -> ReleaseOnceTurned(activity, lock, originalOrientation, onReleased = { lockedTo = null }) }
    // Back has turned the screen upright: if the window stays on its side (it can't turn), the next Back leaves.
    var askedUpright by remember { mutableStateOf(false) }

    var layer by remember { mutableStateOf(LiveLayer.None) }
    var below by rememberSaveable { mutableStateOf(LiveBelow.OnNow) }
    var unavailable by remember { mutableStateOf<LiveChannel?>(null) }
    var controls by remember { mutableStateOf(ControlsState(lastInputMs = playerNow())) }
    var dismissedTakeover by rememberSaveable { mutableStateOf<String?>(null) }
    var videoBounds by remember { mutableStateOf<android.graphics.Rect?>(null) }
    // A failed change whose message was put away for On now.
    var failedSeen by remember { mutableStateOf<LiveChange?>(null) }
    val now = rememberLiveNow()
    val format = rememberLiveClockFormat()
    // The channel on screen: the one playing, or the one a change is tuning. The list's copy carries what is on.
    val picked = state.target?.channel ?: target.channel
    val shown = channels.firstOrNull { it.id == picked.id } ?: picked
    val changing = state.changing
    val failed = state.changeFailed
    val leaving = state.change?.from?.let { from -> channels.firstOrNull { it.id == from.id } ?: from }
    val tuningId = picked.id.takeIf { changing || state.status == PlayerStatus.Loading }
    val watchingId = picked.id.takeIf { tuningId == null && state.status in LIVE_ON }
    // During a change, and after one failed, Last channel is the channel being left: the way back.
    val last = lastId?.let { watching.lastChannel(channels) }
    val entries = OnNowEntries(last, channels, watchingId, tuningId, listings)

    val config = LocalConfiguration.current
    val tablet = config.smallestScreenWidthDp >= 600

    fun showControls() { controls = controls.shown(playerNow()) }
    fun act(action: LivePlaybackController.() -> Unit) {
        showControls()
        controller.noteUserInput()
        controller.action()
    }
    fun pick(channel: LiveChannel) {
        watching.noteInput()
        if (!channel.available) {
            unavailable = channel
            return
        }
        showControls()
        failedSeen = null
        watching.watch(channel)
    }
    fun pickLast(channel: LiveChannel) {
        watching.noteInput()
        showControls()
        failedSeen = null
        watching.watch(channel)
    }
    fun stay() {
        showControls()
        watching.stay()
    }
    // A phone leaves Live TV with the player; a tablet goes back to where it came from, and the nav host stops the channel if that is outside Live TV.
    fun exit() {
        if (!tablet) watching.leave()
        onExit()
    }

    // Picture in picture, as the file player has: the window plays and pauses, and changes no channel.
    val presentation = player?.let { rememberPresentationState(it) }
    val playing = state.status == PlayerStatus.Playing || state.status == PlayerStatus.Buffering
    val pip = (activity as? ComponentActivity)?.let {
        rememberPictureInPicture(
            it,
            aspect = pipAspectRatio(presentation?.videoSizeDp?.width, presentation?.videoSizeDp?.height),
            sourceRect = videoBounds,
            playing = playing,
            buttons = livePipButtons(playing),
            onAction = { action -> if (action == PipAction.PlayPause) act { togglePlayPause() } },
        )
    }
    val inPip = pip?.active == true
    LaunchedEffect(inPip) {
        if (inPip) {
            layer = LiveLayer.None
            controls = controls.hidden()
        } else {
            showControls()
        }
    }

    // A foldable half open on a table: the picture on the half standing up, the channels on the half lying flat (Tabletop.kt).
    val windowFold = rememberWindowFold()
    var frame by remember { mutableStateOf<androidx.compose.ui.geometry.Rect?>(null) }
    val fold = foldIn(windowFold.across, frame)
    // Use the whole screen, from the tabletop: the full picture until the screen is laid flat or closed.
    var wholeScreen by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(windowFold.halfOpen) {
        if (!windowFold.halfOpen) wholeScreen = false
        // A turn asked for before the fold half opened gives way: a fold half open is never turned to landscape.
        if (windowFold.halfOpen && lockedTo != null) {
            activity?.requestedOrientation = originalOrientation
            lockedTo = null
        }
    }
    val tabletop = fold != null && !wholeScreen && !inPip

    // The window in picture in picture is as wide as the video: the full picture, with no controls.
    val landscape = config.screenWidthDp > config.screenHeightDp || inPip
    // Use the whole screen can't turn a screen half open, so it shows the full picture in the window as it stands.
    val full = !tabletop && (tablet || landscape || (wholeScreen && windowFold.halfOpen))
    // A tablet's Guide leaves for the Live TV guide; it has this one only when laid flat with the guide open below the fold.
    val guideOpen = full && !inPip && layer == LiveLayer.Guide
    LaunchedEffect(landscape) { if (!landscape) askedUpright = false }
    // Turning the phone keeps what was open: On now or the guide on its side opens under the picture upright.
    LaunchedEffect(full) {
        if (!full) {
            when (layer) {
                LiveLayer.OnNow -> below = LiveBelow.OnNow
                LiveLayer.Guide -> below = LiveBelow.Guide
                else -> Unit
            }
            if (layer != LiveLayer.Quality) layer = LiveLayer.None
        }
    }
    // Laid flat or closed from the tabletop: On now or the guide stays open, over the full picture or under the upright one.
    var wasTabletop by remember { mutableStateOf(false) }
    LaunchedEffect(tabletop) {
        if (tabletop == wasTabletop) return@LaunchedEffect
        wasTabletop = tabletop
        if (!tabletop && full && windowFold.across == null && !inPip && layer == LiveLayer.None) {
            layer = if (below == LiveBelow.Guide && listings) LiveLayer.Guide else LiveLayer.OnNow
        }
    }
    fun fullScreen() {
        // A fold half open is never turned: the full picture shows in the window as it stands.
        if (windowFold.halfOpen) {
            wholeScreen = true
            return
        }
        activity ?: return
        activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
        lockedTo = ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
    }
    fun back() {
        when {
            changing -> stay()
            layer != LiveLayer.None -> layer = LiveLayer.None
            wholeScreen && fold != null -> wholeScreen = false
            tablet -> onExit()
            // On its side: upright, still playing. Where the window can't turn (a split screen, a fold half open), Back leaves.
            landscape && !askedUpright && activity != null && !activity.isInMultiWindowMode && !windowFold.halfOpen -> {
                lockUpright(activity)
                lockedTo = ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT
                askedUpright = true
            }
            else -> exit()
        }
    }
    fun tryAgain() {
        if (state.takeoverRecording != null) state.takeoverRecording?.let(onPlayRecording)
        else if (state.reason == "recording") onRecordings()
        else act { this.retry() }
    }

    if ((full || tabletop) && activity != null) HideSystemBars(activity.window)
    KeepScreenOn(state.status in listOf(PlayerStatus.Playing, PlayerStatus.Loading, PlayerStatus.Buffering))
    LaunchedEffect(picked.id, state.status) { showControls() }
    // The file player's auto-hide: 3 s after the last touch while it plays, on the full picture with nothing open over it.
    AutoHideControls(controls, autoHide = full && !inPip && layer == LiveLayer.None && state.status == PlayerStatus.Playing && !changing, reset = picked.id) { controls = controls.hidden() }

    BackHandler(enabled = !inPip) { back() }
    val reduced = rememberReducedMotion()
    val insets = playerControlsInsets.asPaddingValues()
    val statusTop = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
    val direction = LocalLayoutDirection.current
    val stopped = state.status in listOf(PlayerStatus.Error, PlayerStatus.Ended) && failed == null
    val backName = if (changing && leaving != null) "Back, and stay on ${leaving.number}" else "Back"
    PlayerShell(
        keys = ::liveKeyboardAction,
        keysEnabled = !inPip && layer == LiveLayer.None && unavailable == null && !state.askStillWatching,
        onKey = { key ->
            when (key) {
                KeyboardAction.TogglePlayPause -> act { togglePlayPause() }
                // The channel keys open On now; a channel changes only when one is picked there.
                is KeyboardAction.ChannelBy -> {
                    watching.noteInput()
                    if (full) layer = LiveLayer.OnNow else below = LiveBelow.OnNow
                }
                is KeyboardAction.SeekBy -> Unit
            }
        },
        onTouch = {
            watching.noteInput()
            controls = controls.touched(playerNow())
        },
        modifier = modifier.onGloballyPositioned { frame = it.boundsInWindow() },
    ) {
        val start = insets.calculateStartPadding(direction)
        val split = fold?.takeIf { tabletop }
        val goal = when {
            split != null -> PictureBox(0.dp, 0.dp, maxWidth, split.top)
            guideOpen -> PictureBox(start + 16.dp, insets.calculateTopPadding() + 8.dp, SmallPictureWidth, SmallPictureHeight)
            full -> PictureBox(0.dp, 0.dp, maxWidth, maxHeight)
            else -> PictureBox(0.dp, statusTop, maxWidth, maxWidth * 9f / 16f)
        }
        val box = movingPictureBox(goal, layout = listOf(full, split, maxWidth, maxHeight), reduced = reduced)
        // The picture: one place in the composition for every layout, so its surface is never made again.
        Box(
            Modifier.zIndex(if (guideOpen) 1f else 0f).offset(box.left, box.top).size(box.width, box.height)
                .clip(RoundedCornerShape(if (guideOpen) 8.dp else 0.dp)).background(Color.Black),
        ) {
            LiveVideo(
                player,
                presentation?.videoSizeDp,
                Modifier.fillMaxSize().onGloballyPositioned { if (!inPip) it.boundsInWindow().toAndroidRect().takeIf { r -> r != videoBounds }?.let { r -> videoBounds = r } }
                    .pointerInput(controller) { detectTapGestures { controls = controls.toggled(playerNow()) } },
            )
            when {
                inPip -> LivePipOverlay(state, shown, now)
                split != null -> TabletopPicture(shown, leaving, state, onStay = ::stay, onGoLive = { act { goLive() } })
                guideOpen -> SmallPicture(shown, state, now, onFullPicture = { layer = LiveLayer.None })
                full -> if (controls.visible || state.status != PlayerStatus.Playing || changing || layer != LiveLayer.None) {
                    FullControls(
                        shown, leaving, state, last, listings, castable, now, format, backName,
                        banner = listings && layer == LiveLayer.None && (changing || state.status in listOf(PlayerStatus.Playing, PlayerStatus.Paused)),
                        actions = FullActions(
                            onBack = ::back, onPlayPause = { act { togglePlayPause() } }, onGoLive = { act { goLive() } }, onStay = ::stay,
                            onOnNow = { watching.noteInput(); layer = LiveLayer.OnNow },
                            onGuide = if (tablet) onGuide else if (listings) { { watching.noteInput(); layer = LiveLayer.Guide } } else null,
                            onLast = ::pickLast,
                            onQuality = { watching.noteInput(); layer = LiveLayer.Quality },
                        ),
                    )
                }
                else -> UprightControls(
                    shown, leaving, state, castable, backName,
                    pip = if (pip?.supported == true) ({ pip.enter() }) else null,
                    onBack = ::back, onPlayPause = { act { togglePlayPause() } }, onGoLive = { act { goLive() } }, onFullScreen = ::fullScreen, onStay = ::stay,
                )
            }
            if (full && !inPip && !guideOpen && stopped) {
                LiveStopped(state, onRetry = ::tryAgain, onExit = ::exit, modifier = Modifier.fillMaxSize())
            }
            // Over the controls, so its buttons stay reachable while they show.
            state.session?.takeIf { !inPip && !guideOpen && it.takeoverAtMs != null && !it.state.terminal && it.takeoverKey() != dismissedTakeover }?.let { session ->
                RecordingTakeover(session, format, onDismiss = { dismissedTakeover = session.takeoverKey() }, Modifier.align(Alignment.TopCenter).padding(top = 64.dp))
            }
        }
        when {
            inPip -> Unit
            split != null -> LiveTabletopBelow(
                shown, leaving, state, entries, below, listings, watchingId, now, format, backName,
                failed = failed != null && failed != failedSeen, stopped = stopped,
                actions = TabletopLiveActions(
                    onClose = ::back, onPlayPause = { act { togglePlayPause() } }, onQuality = { watching.noteInput(); layer = LiveLayer.Quality },
                    onPip = if (pip?.supported == true) ({ pip.enter() }) else null,
                    onWholeScreen = { watching.noteInput(); wholeScreen = true },
                    onBelow = { watching.noteInput(); below = it },
                    onLast = ::pickLast, onPick = ::pick, onStay = ::stay, onRetry = { failedSeen = null; act { this.retry() } },
                    onTryAgain = ::tryAgain, onExit = ::exit,
                ),
                modifier = Modifier.fillMaxSize().padding(top = split.bottom),
            )
            guideOpen -> Column(Modifier.fillMaxSize().padding(start = start, top = insets.calculateTopPadding(), end = insets.calculateEndPadding(direction))) {
                PlayerGuide(
                    watchingId ?: leaving?.id, onWatch = { channel -> pick(channel); layer = LiveLayer.None }, Modifier.weight(1f), spanMinutes = 120,
                    aside = {
                        Spacer(Modifier.size(SmallPictureWidth, SmallPictureHeight))
                        Row(Modifier.width(SmallPictureWidth).padding(top = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                            Text(pictureLabel(shown, now), color = WmmColors.TextSoft, fontSize = 13.sp, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                            LiveIcon(WmmIcons.Close, "Close the guide", { layer = LiveLayer.None })
                        }
                    },
                    onFullScreen = { layer = LiveLayer.None },
                )
            }
            full -> if (layer == LiveLayer.OnNow || layer == LiveLayer.Quality) {
                Surface(Modifier.align(Alignment.TopEnd).width(SidePanelWidth).fillMaxHeight(), color = WmmColors.Surface) {
                    Box(Modifier.windowInsetsPadding(playerControlsInsets.only(WindowInsetsSides.End + WindowInsetsSides.Vertical))) {
                        if (layer == LiveLayer.OnNow) {
                            OnNowPanel(
                                entries, now, format, onClose = { layer = LiveLayer.None },
                                onGuide = if (!tablet && listings) { { layer = LiveLayer.Guide } } else null,
                                onLast = { channel -> pickLast(channel); layer = LiveLayer.None },
                                onPick = { channel -> pick(channel); layer = LiveLayer.None },
                            )
                        } else {
                            QualityPanel(state, onClose = { layer = LiveLayer.None }, onSelect = { quality -> layer = LiveLayer.None; act { selectQuality(quality) } })
                        }
                    }
                }
            }
            else -> Column(Modifier.fillMaxSize().padding(top = statusTop + maxWidth * 9f / 16f)) {
                if (stopped) {
                    LiveStopped(state, onRetry = ::tryAgain, onExit = ::exit, modifier = Modifier.weight(1f))
                } else {
                    PictureBanner(shown, state, changing, listings, now, format)
                    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        if (listings) BelowSwitch(below, onBelow = { watching.noteInput(); below = it }, Modifier.weight(1f)) else Spacer(Modifier.weight(1f))
                        TonalButton("Quality · ${state.liveQualityLabel()}", { watching.noteInput(); layer = LiveLayer.Quality }, compact = true)
                    }
                    if (listings && below == LiveBelow.Guide) {
                        PlayerGuide(watchingId ?: leaving?.id, onWatch = ::pick, Modifier.weight(1f))
                    } else {
                        LazyColumn(Modifier.weight(1f)) {
                            item("header") {
                                Text(if (listings) "On now · ${format.time(now)}" else "Channels", color = WmmColors.Text, fontWeight = FontWeight.SemiBold, fontSize = 16.sp, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
                            }
                            onNowEntries(entries, now, format, onLast = ::pickLast, onPick = ::pick)
                        }
                    }
                }
            }
        }
    }
    if (!full && layer == LiveLayer.Quality) {
        LiveQualitySheet(state, onClose = { layer = LiveLayer.None }, onSelect = { quality -> layer = LiveLayer.None; act { selectQuality(quality) } })
    }
    // On a tabletop a failed change says so on the half lying flat, under the picture it kept.
    if (!inPip && !tabletop && failed != null && failed != failedSeen && leaving != null) {
        ChangeFailedSheet(
            state, shown, leaving,
            onBack = ::stay,
            onOnNow = {
                failedSeen = failed
                if (full) layer = LiveLayer.OnNow else below = LiveBelow.OnNow
            },
            onRetry = {
                failedSeen = null
                act { this.retry() }
            },
        )
    }
    unavailable?.let { channel ->
        AlertDialog(
            onDismissRequest = { unavailable = null },
            title = { Text("${channel.number} · ${channel.name}") },
            text = { Text(channel.reason?.let(::liveTVError) ?: "This channel is unavailable. Try another channel.") },
            confirmButton = { TextButton(onClick = { unavailable = null }) { Text("Keep watching", color = WmmColors.Accent) } },
        )
    }
    if (state.askStillWatching) {
        AlertDialog(
            onDismissRequest = {},
            title = { Text("Are you still watching?") },
            text = { Text("Keep watching ${shown.number} · ${shown.name}? The tuner will be released if you don’t respond.") },
            confirmButton = { TextButton(onClick = { act { answerStillWatching(true) } }) { Text("Keep watching", color = WmmColors.Accent) } },
            dismissButton = {
                TextButton(onClick = {
                    controller.answerStillWatching(false)
                    exit()
                }) { Text("Stop watching", color = WmmColors.Accent) }
            },
        )
    }
}

/**
 * Back from the full picture turns the screen upright while the phone is
 * still on its side; [ReleaseOnceTurned] hands rotation back to the phone
 * once it is upright too, so turning it again goes full screen.
 */
@SuppressLint("SourceLockedOrientationActivity")
private fun lockUpright(activity: Activity) {
    activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT
}

/**
 * While the screen is turned to [lock] ahead of the phone, waits for the
 * phone to be held that way too, then gives the window back its [original]
 * rotation. With auto-rotate off the screen stays as it was turned until the
 * player goes.
 */
@Composable
private fun ReleaseOnceTurned(activity: Activity?, lock: Int, original: Int, onReleased: () -> Unit) {
    val released by rememberUpdatedState(onReleased)
    DisposableEffect(activity, lock, original) {
        val autoRotate = activity != null && Settings.System.getInt(activity.contentResolver, Settings.System.ACCELEROMETER_ROTATION, 0) == 1
        val listener = activity?.takeIf { autoRotate }?.let { host ->
            object : OrientationEventListener(host) {
                override fun onOrientationChanged(degrees: Int) {
                    if (degrees == ORIENTATION_UNKNOWN) return
                    // Within 25° of upright or on its side, whichever way up.
                    val square = (degrees % 90).let { minOf(it, 90 - it) } < 25
                    val upright = (degrees + 45) % 180 < 90
                    if (square && upright == (lock == ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT)) {
                        host.requestedOrientation = original
                        released()
                    }
                }
            }
        }
        listener?.enable()
        onDispose { listener?.disable() }
    }
}

/** Where the picture sits in the player. */
@Immutable
private data class PictureBox(val left: Dp, val top: Dp, val width: Dp, val height: Dp)

/**
 * The picture's place, which moves to [goal] in one short step as the guide
 * opens and closes on a phone on its side; at once when the [layout] changes
 * (the phone turned, the window resized) or animations are off ([reduced]).
 */
@Composable
private fun movingPictureBox(goal: PictureBox, layout: Any, reduced: Boolean): PictureBox {
    val left = remember { Animatable(goal.left, Dp.VectorConverter) }
    val top = remember { Animatable(goal.top, Dp.VectorConverter) }
    val width = remember { Animatable(goal.width, Dp.VectorConverter) }
    val height = remember { Animatable(goal.height, Dp.VectorConverter) }
    var settled by remember { mutableStateOf(layout) }
    val jump = reduced || settled != layout
    LaunchedEffect(goal, layout, reduced) {
        coroutineScope {
            listOf(left to goal.left, top to goal.top, width to goal.width, height to goal.height).forEach { (value, to) ->
                launch { if (jump) value.snapTo(to) else value.animateTo(to, tween(220)) }
            }
        }
        settled = layout
    }
    return if (jump) goal else PictureBox(left.value, top.value, width.value, height.value)
}

@OptIn(UnstableApi::class)
@Composable
internal fun LiveVideo(player: Player?, videoSize: androidx.compose.ui.geometry.Size?, modifier: Modifier = Modifier) {
    Box(modifier, contentAlignment = Alignment.Center) {
        if (player != null) {
            PlayerSurface(player, Modifier.resizeWithContentScale(ContentScale.Fit, videoSize))
        } else {
            // Fake sessions have no video. Channel identity stays truthful and contains no invented programme.
            Icon(WmmIcons.LiveTv, contentDescription = null, tint = WmmColors.TextFaint.copy(alpha = .25f), modifier = Modifier.size(80.dp))
        }
    }
}

/** What Live TV's tabletop does. */
@Immutable
private class TabletopLiveActions(
    val onClose: () -> Unit,
    val onPlayPause: () -> Unit,
    val onQuality: () -> Unit,
    val onPip: (() -> Unit)?,
    val onWholeScreen: () -> Unit,
    val onBelow: (LiveBelow) -> Unit,
    val onLast: (LiveChannel) -> Unit,
    val onPick: (LiveChannel) -> Unit,
    /** Back to the channel a failed change was leaving. */
    val onStay: () -> Unit,
    /** The failed change again. */
    val onRetry: () -> Unit,
    /** The play stopped (a recording took the tuner, an error): start again. */
    val onTryAgain: () -> Unit,
    val onExit: () -> Unit,
)

/**
 * The picture on the half of a foldable that stands up: nothing over it but
 * Live (or Go live), and during a change Tuning over the dimmed picture with
 * Still showing and Stay.
 */
@Composable
private fun BoxScope.TabletopPicture(channel: LiveChannel, leaving: LiveChannel?, state: LivePlayerState, onStay: () -> Unit, onGoLive: () -> Unit) {
    val changing = state.changing
    if (changing) Box(Modifier.matchParentSize().background(Color.Black.copy(alpha = .45f)))
    if (changing || state.status == PlayerStatus.Loading || state.status == PlayerStatus.Buffering) {
        PictureCentre(channel, state, onPlayPause = {}, modifier = Modifier.align(Alignment.Center))
    }
    Row(
        Modifier.align(Alignment.BottomStart).fillMaxWidth().windowInsetsPadding(playerControlsInsets.only(WindowInsetsSides.Horizontal)).padding(start = 12.dp, end = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (changing && leaving != null) StillShowing(leaving, onStay, Modifier.weight(1f)) else LiveState(state, onGoLive)
    }
}

/**
 * Live TV on the half of a foldable that lies flat, under the picture
 * standing up: Close, the channel with Live or Tuning, Quality, Pause,
 * picture in picture and Use the whole screen; what is on; then On now or
 * the guide, two columns of On now where the half is wide. A change that
 * failed says so here, with the way back and Try again, instead of in a
 * sheet over the picture. A flip phone's narrower half has Quality beside
 * On now and Guide, and no picture in picture.
 */
@Composable
private fun LiveTabletopBelow(
    channel: LiveChannel,
    leaving: LiveChannel?,
    state: LivePlayerState,
    entries: OnNowEntries,
    below: LiveBelow,
    listings: Boolean,
    watchingId: String?,
    now: Long,
    format: LiveClockFormat,
    backName: String,
    failed: Boolean,
    stopped: Boolean,
    actions: TabletopLiveActions,
    modifier: Modifier = Modifier,
) {
    BoxWithConstraints(modifier.background(WmmColors.Ground).windowInsetsPadding(playerControlsInsets.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom))) {
        val wide = maxWidth >= TabletopWide
        val inset = if (wide) 24.dp else 16.dp
        Column(Modifier.fillMaxSize().padding(top = if (wide) 8.dp else 6.dp, bottom = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(
                Modifier.fillMaxWidth().padding(start = inset - 12.dp, end = inset - 12.dp).semantics(mergeDescendants = false) { liveRegion = LiveRegionMode.Polite },
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                LiveIcon(WmmIcons.Expand, backName, actions.onClose)
                if (channel.logo != null) ChannelLogo(channel, Modifier.width(44.dp))
                Text(channel.number, color = WmmColors.Text, fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 20.sp)
                Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text(channel.name, color = WmmColors.Text, fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                    // A flip phone's half has no room for it beside the name; the picture says Live or Go live.
                    if (wide) ChannelState(state)
                }
                if (wide) TonalButton("Quality · ${state.liveQualityLabel()}", actions.onQuality, compact = true)
                if (state.status == PlayerStatus.Playing || state.status == PlayerStatus.Paused) {
                    val paused = state.status == PlayerStatus.Paused
                    LiveIcon(if (paused) WmmIcons.Play else WmmIcons.Pause, if (paused) "Resume live TV" else "Pause live TV", actions.onPlayPause)
                }
                if (wide) actions.onPip?.let { LiveIcon(WmmIcons.PictureInPicture, "Picture in picture", it) }
                LiveIcon(WmmIcons.FullScreen, "Use the whole screen", actions.onWholeScreen)
            }
            val section = Modifier.fillMaxWidth().padding(horizontal = inset)
            when {
                failed && leaving != null -> TabletopChangeFailed(state, channel, leaving, actions, section)
                stopped -> {
                    LiveStopped(state, onRetry = actions.onTryAgain, onExit = actions.onExit, modifier = Modifier.weight(1f).fillMaxWidth())
                    return@Column
                }
                else -> Column(section, verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    // With the guide below, its rows say what is on and its last line the programme chosen: the banner gives them its room.
                    if (!listings) Text("No listings for this channel", color = WmmColors.TextMuted, fontSize = 13.sp)
                    else if (below != LiveBelow.Guide) LiveProgrammeBanner(channel, now, format)
                    LivePauseNote(state)
                    (state.message ?: state.liveSwitchMessage())?.let { Text(it, color = WmmColors.Accent, fontSize = 13.sp) }
                }
            }
            Row(section, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (listings) BelowSwitch(below, actions.onBelow, if (wide) Modifier.widthIn(max = 320.dp) else Modifier.weight(1f))
                else Text("Channels", color = WmmColors.Text, fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
                if (wide) {
                    Spacer(Modifier.weight(1f))
                    if (listings) Text("On now · ${format.time(now)}", color = WmmColors.TextMuted, fontSize = 12.sp, maxLines = 1)
                } else if (listings) {
                    // On now and Guide take the row on a flip phone; Quality keeps an icon that says its setting.
                    LiveIcon(WmmIcons.Quality, "Quality · ${state.liveQualityLabel()}", actions.onQuality)
                } else {
                    Spacer(Modifier.weight(1f))
                    TonalButton("Quality · ${state.liveQualityLabel()}", actions.onQuality, compact = true)
                }
            }
            if (listings && below == LiveBelow.Guide) {
                PlayerGuide(watchingId ?: leaving?.id, onWatch = actions.onPick, Modifier.weight(1f), spanMinutes = if (wide) 120 else 60, compact = true)
            } else if (wide) {
                LazyVerticalGrid(GridCells.Fixed(2), Modifier.weight(1f).padding(horizontal = inset - 12.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    onNowEntries(entries, now, format, onLast = actions.onLast, onPick = actions.onPick, pictureWidth = 76.dp)
                }
            } else {
                LazyColumn(Modifier.weight(1f).padding(horizontal = inset - 12.dp)) {
                    onNowEntries(entries, now, format, onLast = actions.onLast, onPick = actions.onPick, pictureWidth = 76.dp)
                }
            }
        }
    }
}

/** A change that failed, on the tabletop's flat half: why, the way back to the channel it was leaving, and Try again. */
@Composable
private fun TabletopChangeFailed(state: LivePlayerState, channel: LiveChannel, from: LiveChannel, actions: TabletopLiveActions, modifier: Modifier = Modifier) {
    Row(
        modifier.background(WmmColors.Surface2, RoundedCornerShape(14.dp)).padding(horizontal = 14.dp, vertical = 12.dp).semantics(mergeDescendants = false) { liveRegion = LiveRegionMode.Assertive },
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text("Can’t play ${channel.number} ${channel.name}", color = WmmColors.Text, fontSize = 17.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.semantics { heading() })
            Text(state.error ?: liveTVError(state.reason), color = WmmColors.TextSoft, fontSize = 13.sp, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        FilledButton("Back to ${from.number} ${from.name}", actions.onStay)
        TonalButton("Try ${channel.number} again", actions.onRetry)
    }
}

/** The phone's upright picture: Back and picture in picture at the top, Pause in the middle, Live and Full screen at the foot; during a change, Still showing and Stay. */
@Composable
private fun BoxScope.UprightControls(
    channel: LiveChannel,
    leaving: LiveChannel?,
    state: LivePlayerState,
    castable: Boolean,
    backName: String,
    pip: (() -> Unit)?,
    onBack: () -> Unit,
    onPlayPause: () -> Unit,
    onGoLive: () -> Unit,
    onFullScreen: () -> Unit,
    onStay: () -> Unit,
) {
    val changing = state.changing
    Box(Modifier.matchParentSize().background(Color.Black.copy(alpha = if (changing) .55f else .2f)))
    Row(Modifier.align(Alignment.TopStart).fillMaxWidth().padding(4.dp), verticalAlignment = Alignment.CenterVertically) {
        LiveIcon(WmmIcons.Expand, backName, onBack)
        Spacer(Modifier.weight(1f))
        if (castable) CastButton()
        pip?.let { LiveIcon(WmmIcons.PictureInPicture, "Picture in picture", it) }
    }
    PictureCentre(channel, state, onPlayPause, Modifier.align(Alignment.Center))
    Row(Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(start = 12.dp, end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        if (changing && leaving != null) {
            StillShowing(leaving, onStay, Modifier.weight(1f))
        } else {
            LiveState(state, onGoLive)
            Spacer(Modifier.weight(1f))
            LiveIcon(WmmIcons.FullScreen, "Full screen", onFullScreen)
        }
    }
}

/** What the full picture's controls do. */
@Immutable
private class FullActions(
    val onBack: () -> Unit,
    val onPlayPause: () -> Unit,
    val onGoLive: () -> Unit,
    val onStay: () -> Unit,
    val onOnNow: () -> Unit,
    /** The guide over the picture on a phone, the Live TV guide on a tablet; none without listings on a phone. */
    val onGuide: (() -> Unit)?,
    val onLast: (LiveChannel) -> Unit,
    val onQuality: () -> Unit,
)

/**
 * The full picture's controls, on a phone on its side and a tablet: Back and
 * the channel at the top, Pause in the middle, the banner, and On now, Guide,
 * Last channel and Quality in the bottom row. During a change the new
 * channel's banner says Tuning over the dimmed picture, with Still showing
 * and Stay.
 */
@Composable
private fun FullControls(
    channel: LiveChannel,
    leaving: LiveChannel?,
    state: LivePlayerState,
    last: LiveChannel?,
    listings: Boolean,
    castable: Boolean,
    now: Long,
    format: LiveClockFormat,
    backName: String,
    banner: Boolean,
    actions: FullActions,
    modifier: Modifier = Modifier,
) {
    val changing = state.changing
    // Sideways the controls keep clear of the camera cutout and the bars; the video draws under them.
    Column(modifier.fillMaxSize().background(Color.Black.copy(alpha = if (changing) .5f else .25f)).windowInsetsPadding(playerControlsInsets)) {
        Row(Modifier.fillMaxWidth().background(Color.Black.copy(alpha = .35f)).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            LiveIcon(WmmIcons.Back, backName, actions.onBack)
            if (channel.logo != null) ChannelLogo(channel, Modifier.width(36.dp))
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }) {
                    Text("${channel.number} ${channel.name}", color = Color.White, fontWeight = FontWeight.SemiBold, fontSize = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                    ChannelState(state)
                }
                Text(onNowLine(channel, now).takeIf { listings } ?: "No listings for this channel", color = WmmColors.TextSoft, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            if (castable) CastButton()
        }
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
            PictureCentre(channel, state, actions.onPlayPause)
        }
        if (banner) LandscapeBanner(channel, now, format, Modifier.padding(horizontal = 16.dp, vertical = 8.dp).widthIn(max = 560.dp))
        if (state.status == PlayerStatus.Paused) {
            Column(Modifier.fillMaxWidth().background(Color.Black.copy(alpha = .65f)).padding(horizontal = 16.dp, vertical = 4.dp)) { LivePauseNote(state) }
        }
        (state.message ?: state.liveSwitchMessage())?.let {
            Text(it, color = WmmColors.Accent, fontSize = 13.sp, modifier = Modifier.fillMaxWidth().background(Color.Black.copy(alpha = .65f)).padding(horizontal = 16.dp, vertical = 4.dp))
        }
        if (changing && leaving != null) {
            StillShowing(leaving, actions.onStay, Modifier.fillMaxWidth().background(Color.Black.copy(alpha = .65f)).padding(horizontal = 16.dp))
        }
        Row(Modifier.fillMaxWidth().background(Color.Black.copy(alpha = .45f)).padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            LiveState(state, actions.onGoLive)
            TextButton(onClick = actions.onOnNow) { Text("On now", color = Color.White) }
            actions.onGuide?.let { TextButton(onClick = it) { Text("Guide", color = Color.White) } }
            last?.let { previous ->
                TextButton(onClick = { actions.onLast(previous) }, modifier = Modifier.semantics { contentDescription = "Last channel, ${previous.number} ${previous.name}" }) {
                    Text("Last channel ${previous.number}", color = Color.White)
                }
            }
            Spacer(Modifier.weight(1f))
            TextButton(onClick = actions.onQuality) { Text("Quality ${state.liveQualityLabel()}", color = Color.White) }
        }
    }
}

/** The small picture beside the guide on a phone on its side: one stop that goes back to the full picture. */
@Composable
private fun BoxScope.SmallPicture(channel: LiveChannel, state: LivePlayerState, now: Long, onFullPicture: () -> Unit) {
    val on = channel.onAt(now)
    Box(
        Modifier.matchParentSize().clickable(role = Role.Button, onClick = onFullPicture)
            .semantics { contentDescription = "Playing: ${channel.number} ${channel.name}" + (on?.let { ", ${it.title}" } ?: "") + ". Full screen" },
    ) {
        if (state.changing || state.status == PlayerStatus.Loading) {
            Box(Modifier.matchParentSize().background(Color.Black.copy(alpha = .5f)))
            CircularProgressIndicator(Modifier.align(Alignment.Center).size(24.dp), color = WmmColors.Accent, strokeWidth = 2.dp)
        }
        Box(Modifier.align(Alignment.TopStart).padding(8.dp)) { ChannelState(state) }
        Icon(WmmIcons.FullScreen, contentDescription = null, tint = Color.White, modifier = Modifier.align(Alignment.TopEnd).padding(8.dp).size(20.dp))
    }
}

/** The middle of the picture: Pause or Resume, or Tuning while a channel tunes. */
@Composable
private fun PictureCentre(channel: LiveChannel, state: LivePlayerState, onPlayPause: () -> Unit, modifier: Modifier = Modifier) {
    when (state.status) {
        PlayerStatus.Loading, PlayerStatus.Buffering -> Row(modifier.semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            CircularProgressIndicator(Modifier.size(24.dp), color = WmmColors.Accent, strokeWidth = 2.dp)
            Text(if (state.status == PlayerStatus.Loading || state.changing) "Tuning ${channel.number}…" else "Buffering…", color = Color.White, fontWeight = FontWeight.SemiBold)
        }
        PlayerStatus.Playing, PlayerStatus.Paused -> {
            val playName = if (state.status == PlayerStatus.Paused) "Resume live TV" else "Pause live TV"
            WithName(playName, modifier) {
                IconButton(onClick = onPlayPause, modifier = Modifier.size(64.dp), colors = IconButtonDefaults.iconButtonColors(containerColor = Color.White, contentColor = WmmColors.Ground)) {
                    Icon(if (state.status == PlayerStatus.Paused) WmmIcons.Play else WmmIcons.Pause, contentDescription = playName, modifier = Modifier.size(32.dp))
                }
            }
        }
        else -> Unit
    }
}

/** "Still showing 4.1 NFLD" and Stay on 4.1, on the old picture while a change tunes. */
@Composable
private fun StillShowing(leaving: LiveChannel, onStay: () -> Unit, modifier: Modifier = Modifier) {
    Row(modifier, verticalAlignment = Alignment.CenterVertically) {
        Text("Still showing ${leaving.number} ${leaving.name}", color = WmmColors.TextSoft, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
        GoldTextButton("Stay on ${leaving.number}", onStay)
    }
}

/** The Live mark at the live edge, Go live behind it, and Paused. */
@Composable
private fun LiveState(state: LivePlayerState, onGoLive: () -> Unit) {
    if (state.atLiveEdge && state.status == PlayerStatus.Playing) LiveBadge()
    else if (state.status == PlayerStatus.Playing || state.status == PlayerStatus.Paused) TextButton(onClick = onGoLive) { Text("Go live", color = WmmColors.Accent) }
    if (state.status == PlayerStatus.Paused) Text("Paused", color = Color.White, fontSize = 12.sp)
}

/** Beside the channel's name: Live once it plays at the live edge, Tuning while it tunes. */
@Composable
private fun ChannelState(state: LivePlayerState) {
    if (state.changing || state.status == PlayerStatus.Loading) TuningMark()
    else if (state.atLiveEdge && state.status == PlayerStatus.Playing) LiveMark(fontSize = 12.sp, horizontalPadding = 8.dp, verticalPadding = 3.dp, corner = 6.dp)
}

/** The grey mark that stands where Live will be while a channel tunes. */
@Composable
private fun TuningMark(modifier: Modifier = Modifier) {
    Row(
        modifier.background(WmmColors.Surface3, RoundedCornerShape(6.dp)).padding(horizontal = 8.dp, vertical = 3.dp).semantics(mergeDescendants = true) { contentDescription = "Tuning" },
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        CircularProgressIndicator(Modifier.size(10.dp), color = WmmColors.TextSoft, strokeWidth = 1.5.dp)
        Text("TUNING", color = WmmColors.TextSoft, fontSize = 12.sp, fontWeight = FontWeight.Bold)
    }
}

@Composable
private fun LiveBadge(modifier: Modifier = Modifier) {
    LiveMark(modifier.padding(vertical = 12.dp), fontSize = 13.sp, dotSize = 7.dp, horizontalPadding = 8.dp, verticalPadding = 3.dp, corner = 6.dp)
}

@Composable
private fun LiveIcon(icon: ImageVector, description: String, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true) {
    WithName(description, modifier) {
        IconButton(onClick = onClick, enabled = enabled, modifier = Modifier.size(48.dp)) {
            Icon(icon, contentDescription = description, tint = if (enabled) Color.White else WmmColors.TextFaint)
        }
    }
}

/** The On now / Guide switch under the upright picture. */
@Composable
private fun BelowSwitch(below: LiveBelow, onBelow: (LiveBelow) -> Unit, modifier: Modifier = Modifier) {
    SingleChoiceSegmentedButtonRow(modifier) {
        LiveBelow.entries.forEachIndexed { index, option ->
            SegmentedButton(
                selected = below == option, onClick = { onBelow(option) }, shape = SegmentedButtonDefaults.itemShape(index, LiveBelow.entries.size),
                icon = {},
                colors = SegmentedButtonDefaults.colors(
                    activeContainerColor = WmmColors.Accent.copy(alpha = .18f), activeContentColor = WmmColors.Accent, activeBorderColor = WmmColors.TextFaint,
                    inactiveContainerColor = Color.Transparent, inactiveContentColor = WmmColors.TextSoft, inactiveBorderColor = WmmColors.TextFaint,
                ),
            ) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Icon(if (option == LiveBelow.OnNow) WmmIcons.ListView else WmmIcons.Guide, contentDescription = null, modifier = Modifier.size(18.dp))
                    Text(if (option == LiveBelow.OnNow) "On now" else "Guide", fontSize = 14.sp, maxLines = 1)
                }
            }
        }
    }
}

/**
 * The banner under the upright picture: the channel with Live, or Tuning
 * while a change tunes it, then what is on with its picture and Next.
 */
@Composable
private fun PictureBanner(channel: LiveChannel, state: LivePlayerState, changing: Boolean, listings: Boolean, now: Long, format: LiveClockFormat, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 10.dp, bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        // A change says the new channel at once, and Live when its picture arrives.
        Row(Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            if (channel.logo != null) ChannelLogo(channel, Modifier.width(44.dp))
            Text(channel.number, color = WmmColors.Text, fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 20.sp)
            Text(channel.name, color = WmmColors.Text, fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            if (changing || state.status == PlayerStatus.Loading) TuningMark()
            else if (state.atLiveEdge && state.status == PlayerStatus.Playing) LiveMark(fontSize = 12.sp, horizontalPadding = 8.dp, verticalPadding = 3.dp, corner = 6.dp)
        }
        if (listings) LiveProgrammeBanner(channel, now, format) else Text("No listings for this channel", color = WmmColors.TextMuted, fontSize = 13.sp)
        LivePauseNote(state)
        (state.message ?: state.liveSwitchMessage())?.let { Text(it, color = WmmColors.Accent, fontSize = 13.sp) }
    }
}

/** The full picture's card over the video: the channel's logo box beside what is on. */
@Composable
private fun LandscapeBanner(channel: LiveChannel, now: Long, format: LiveClockFormat, modifier: Modifier = Modifier) {
    Row(modifier.background(Color.Black.copy(alpha = .78f), RoundedCornerShape(12.dp)).padding(10.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.width(72.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(2.dp)) {
            if (channel.logo != null) ChannelLogo(channel, Modifier.width(44.dp))
            Text(channel.number, color = WmmColors.Text, fontWeight = FontWeight.Bold, fontSize = 16.sp)
            Text(channel.name, color = WmmColors.TextMuted, fontSize = 10.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        LiveProgrammeBanner(channel, now, format, Modifier.weight(1f), pictureWidth = 112.dp)
    }
}

/** On now at the side of the full picture: Last channel first, then each channel; a phone's Full guide opens the guide over the picture. */
@Composable
private fun OnNowPanel(
    entries: OnNowEntries,
    now: Long,
    format: LiveClockFormat,
    onClose: () -> Unit,
    onGuide: (() -> Unit)?,
    onLast: (LiveChannel) -> Unit,
    onPick: (LiveChannel) -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(modifier.fillMaxSize().padding(vertical = 8.dp)) {
        Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(if (entries.listings) "On now · ${format.time(now)}" else "Channels", color = WmmColors.Text, fontSize = 18.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f).semantics { heading() })
            onGuide?.let { TextButton(onClick = it) { Text("Full guide", color = WmmColors.Accent) } }
            LiveIcon(WmmIcons.Close, "Close On now", onClose)
        }
        LazyColumn { onNowEntries(entries, now, format, onLast, onPick, pictureWidth = 92.dp) }
    }
}

/** Quality at the side of the full picture. */
@Composable
private fun QualityPanel(state: LivePlayerState, onClose: () -> Unit, onSelect: (StreamQuality) -> Unit, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxSize().padding(12.dp)) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text("Quality", color = WmmColors.Text, fontSize = 20.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
            TextButton(onClick = onClose) { Text("Close", color = WmmColors.Accent) }
        }
        LivePauseNote(state)
        LiveQualityOptions(state, onSelect)
    }
}

/**
 * A change that failed: today's reason, then the way back to the channel it
 * was leaving first, On now, and trying the new channel again. Putting the
 * sheet away goes back too.
 */
@kotlin.OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ChangeFailedSheet(state: LivePlayerState, channel: LiveChannel, from: LiveChannel, onBack: () -> Unit, onOnNow: () -> Unit, onRetry: () -> Unit) {
    ModalBottomSheet(onDismissRequest = onBack, containerColor = WmmColors.Surface2) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 24.dp).padding(bottom = 24.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text("Can’t play ${channel.number} ${channel.name}", color = WmmColors.Text, fontSize = 22.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.semantics { heading() })
            Text(state.error ?: liveTVError(state.reason), color = WmmColors.TextSoft, fontSize = 15.sp, lineHeight = 22.sp)
            Spacer(Modifier.height(12.dp))
            FilledButton("Back to ${from.number} ${from.name}", onBack, Modifier.fillMaxWidth(), large = true)
            TonalButton("On now", onOnNow, Modifier.fillMaxWidth(), large = true)
            TonalButton("Try ${channel.number} again", onRetry, Modifier.fillMaxWidth(), large = true)
        }
    }
}

@Composable
internal fun LivePauseNote(state: LivePlayerState, modifier: Modifier = Modifier) {
    if (state.status == PlayerStatus.Paused) {
        val seconds = state.session?.pauseRemainingSeconds ?: 300
        Text("Tuner released in ${seconds / 60}:${(seconds % 60).toString().padStart(2, '0')}. Only the last ${state.session?.bufferSeconds ?: 60} seconds are kept; resume may jump to live.", color = WmmColors.TextMuted, fontSize = 13.sp, modifier = modifier)
    }
}

@Composable
private fun LiveStopped(state: LivePlayerState, onRetry: () -> Unit, onExit: () -> Unit, modifier: Modifier = Modifier) {
    Box(modifier.background(WmmColors.Ground.copy(alpha = .96f)).padding(24.dp), contentAlignment = Alignment.Center) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Text(if (state.reason == "recording") "Stopped for a recording" else if (state.status == PlayerStatus.Error) "Can't play Live TV" else "Live TV stopped", color = WmmColors.Text, fontSize = 20.sp, fontWeight = FontWeight.Bold)
            Text(state.error ?: state.message ?: "The tuner has been released. Start again to watch live.", color = WmmColors.TextMuted)
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                FilledButton(if (state.takeoverRecording != null) "Watch from the start" else if (state.reason == "recording") "Open Recordings" else "Try again", onRetry)
                TonalButton("Back to channels", onExit)
            }
        }
    }
}

@kotlin.OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun LiveQualitySheet(state: LivePlayerState, onClose: () -> Unit, onSelect: (StreamQuality) -> Unit) {
    ModalBottomSheet(onDismissRequest = onClose, containerColor = WmmColors.Surface2) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 24.dp, vertical = 8.dp)) {
            Text("Quality", color = WmmColors.Text, fontSize = 20.sp, fontWeight = FontWeight.SemiBold)
            LiveQualityOptions(state, onSelect)
        }
    }
}

@Composable
private fun LiveQualityOptions(state: LivePlayerState, onSelect: (StreamQuality) -> Unit) {
    LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        item { Text(if (state.automaticAvailable) "Automatic can adapt without retuning. Choosing another quality starts the channel at live." else "Changing quality starts the channel again at live.", color = WmmColors.TextMuted, fontSize = 13.sp, modifier = Modifier.padding(vertical = 8.dp)) }
        items(LIVE_QUALITIES.filter { it != StreamQuality.Auto || state.automaticAvailable }, key = { it.id }) { option ->
            Surface(onClick = { onSelect(option) }, color = if (state.quality == option) WmmColors.Surface3 else Color.Transparent, shape = RoundedCornerShape(10.dp)) {
                Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    RadioButton(selected = state.quality == option, onClick = null, modifier = Modifier.semantics { contentDescription = option.label })
                    Text(option.label, color = WmmColors.Text, fontSize = 15.sp, modifier = Modifier.padding(start = 12.dp))
                }
            }
        }
        item { Text("On mobile data, the On mobile data setting applies.", color = WmmColors.TextMuted, fontSize = 12.sp, modifier = Modifier.padding(vertical = 12.dp)) }
    }
}

/**
 * The warning before a recording takes this tuner:
 * OK hides it, and Don't record it is for whoever set the
 * recording and admins. TalkBack reads it out as it appears.
 */
@Composable
internal fun RecordingTakeover(session: LiveSession, format: LiveClockFormat, onDismiss: () -> Unit, modifier: Modifier = Modifier) {
    val recorder = rememberRecordingActions()
    val state by recorder.state.collectAsStateWithLifecycle()
    val message = session.takeoverMessage(format).orEmpty()
    Column(
        modifier.padding(horizontal = 16.dp).widthIn(max = 560.dp).background(WmmColors.Surface2, RoundedCornerShape(12.dp)).padding(start = 14.dp, end = 6.dp, top = 12.dp, bottom = 4.dp)
            .semantics { liveRegion = LiveRegionMode.Polite },
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        Text(message, color = WmmColors.Text, fontSize = 14.sp)
        Row(Modifier.align(Alignment.End)) {
            if (session.takeoverCanCancel) TextButton(onClick = { session.takeoverRecordingId?.let(recorder::cancel) }, enabled = !state.busy) { Text(LIVE_TAKEOVER_DONT_RECORD, color = WmmColors.Accent) }
            TextButton(onClick = onDismiss) { Text("OK", color = WmmColors.Accent) }
        }
        state.error?.let { Text(it, color = WmmColors.Error, fontSize = 12.sp, modifier = Modifier.padding(bottom = 8.dp)) }
    }
}
