package media.watchmy.client.core.playback

import android.app.ActivityManager
import android.content.Context
import android.os.Build
import androidx.annotation.OptIn
import androidx.media3.common.util.BitmapLoader
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSource
import media.watchmy.client.core.playback.player.ExoMediaPlayer
import media.watchmy.client.core.playback.player.PlayerOptions
import media.watchmy.client.core.playback.player.mediaHttpClient
import media.watchmy.client.core.playback.profile.DeviceProfileProvider
import media.watchmy.client.core.playback.session.AndroidMediaSessionHost
import media.watchmy.client.core.playback.watchnext.TvPreviewChannel
import media.watchmy.client.core.playback.watchnext.TvWatchNext
import media.watchmy.client.core.playback.watchnext.WatchNext
import media.watchmy.client.core.playback.watchnext.WatchNextLibrary
import media.watchmy.client.model.AudioPassthrough
import media.watchmy.client.model.ClientInfo
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.LivePlaybackController
import media.watchmy.client.model.LivePlaybackControllerFactory
import media.watchmy.client.model.LivePlaybackGateway
import media.watchmy.client.model.PlaybackController
import media.watchmy.client.model.PlaybackControllerFactory
import media.watchmy.client.model.PlaybackGateway
import media.watchmy.client.model.PlaybackPlan
import media.watchmy.client.model.PreferencesRepository
import media.watchmy.client.model.userAgent
import okhttp3.OkHttpClient

/**
 * The app's player: one for the app (build it in `Application.onCreate`,
 * on the main thread) and hand it out as `AppServices.playback`. It holds
 * what outlives a single player screen: the device profile, the Still
 * watching counters, Watch Next (Android TV only) and the media session host (the
 * notification on phones only). Each [create] is one player screen's
 * [RealPlaybackController] on ExoPlayer; call it on the main thread.
 */
@OptIn(UnstableApi::class)
class PlaybackEngine(
    context: Context,
    private val gateway: PlaybackGateway,
    private val preferences: PreferencesRepository,
    private val client: ClientInfo,
    private val isTv: Boolean = client.platform == "androidtv",
    /** Names bare play links and looks up the next episode; without it the player goes by the decision alone. */
    library: LibraryRepository? = null,
    watchNextAccount: String? = null,
    /** Wraps the players' HTTP data source; the phone app reads downloads through it. */
    private val playerSources: (DataSource.Factory) -> DataSource.Factory = { it },
    /** Fetches the notification's and lock screen's pictures signed in to the server (the app's image loader). */
    artwork: BitmapLoader? = null,
    /**
     * The app's HTTP client without the API's sign-in, whose connection pool
     * the players share ([mediaHttpClient]); asked for with the first player.
     */
    httpClient: () -> OkHttpClient = ::OkHttpClient,
    /**
     * The player's calls for another registered server's files, as the
     * person signed in there (`DataServices.playbackGatewayOn`); null where
     * no one is signed in there.
     */
    private val gatewayOn: (serverId: String) -> PlaybackGateway? = { null },
    /** The server in use's id, whose files [create] plays. */
    private val inUse: () -> String? = { null },
    /**
     * Whether the launcher shows Android TV's rows, for this to keep Watch
     * Next and the preview channel there. Without them nothing is written: a
     * Fire TV is a TV whose home screen has no use for either.
     */
    launcherRows: Boolean = isTv,
) : PlaybackControllerFactory {
    private val library = library
    private val app = context.applicationContext
    /** What the players and the downloader say they are, as the API's requests do. */
    val userAgent = userAgent(client, Build.VERSION.RELEASE)

    /**
     * This device's profile, rebuilt when the HDMI output or audio route
     * changes, or Audio passthrough. Made with the first player or plan, on
     * the main thread, rather than at the app's start: it registers for audio
     * and display changes.
     */
    val profiles by lazy {
        DeviceProfileProvider(app, isTv, passthroughAllowed = { preferences.device.value.audioPassthrough != AudioPassthrough.Off })
    }

    private val stillWatching = StillWatching(DeviceClock)
    private val watchNext: WatchNext = if (launcherRows) TvWatchNext(app, initialAccount = watchNextAccount) else WatchNext.None
    private val sessions = AndroidMediaSessionHost(app, notification = !isTv, artwork = artwork)
    private val lookups: PlaybackLookups = library?.let(::LibraryLookups) ?: PlaybackLookups.None
    private val network = SystemMeteredNetwork(app)
    private val lowRam = app.getSystemService(ActivityManager::class.java)?.isLowRamDevice == true
    private val playerHttp: OkHttpClient by lazy { mediaHttpClient(httpClient()) }

    override fun create(): PlaybackController = build(gateway, preferences, watchNext.bind(), lookups)

    /**
     * A copy on another server, played without switching: that server's
     * calls and its library's lookups (the next episode is its own), and
     * nothing on this TV's Watch Next row, which is the server in use's.
     * Where no one is signed in there, the play fails with a sentence.
     */
    override fun createOn(serverId: String?): PlaybackController {
        if (serverId == null || serverId == inUse()) return create()
        val other = gatewayOn(serverId) ?: return build(SignedOutGateway, preferences, WatchNext.None, PlaybackLookups.None)
        val lookupsThere = library?.on(serverId)?.let(::LibraryLookups) ?: PlaybackLookups.None
        return build(other, preferences, WatchNext.None, lookupsThere)
    }

    override suspend fun plansOn(serverId: String?, fileIds: List<Long>): Map<Long, PlaybackPlan> {
        if (serverId == null || serverId == inUse()) return plans(fileIds)
        val other = gatewayOn(serverId) ?: return emptyMap()
        return other.plans(profiles.current(), preferences.qualityOn(network), fileIds).associateBy { it.fileId }
    }

    /** Live streams use their own controller and direct HTTP sources, never the offline file cache. */
    fun live(gateway: LivePlaybackGateway): LivePlaybackControllerFactory = live(gateway, preferences)

    /**
     * A live player on [gateway] with [preferences] for its quality: a channel
     * cast to this TV (Cast Connect), which plays as the person who cast it at
     * the quality they picked. This TV's display and audio settings still apply.
     */
    fun liveFor(gateway: LivePlaybackGateway, preferences: PreferencesRepository): LivePlaybackController = live(gateway, preferences).create()

    private fun live(gateway: LivePlaybackGateway, preferences: PreferencesRepository): LivePlaybackControllerFactory = LivePlaybackControllerFactory {
        RealLivePlaybackController(
            gateway = gateway,
            preferences = preferences,
            client = client,
            playerFactory = { ExoMediaPlayer(app, userAgent, playerHttp, PlayerOptions.of(this.preferences.device.value, isTv, lowRam)) },
            sessions = sessions,
            visibility = ProcessVisibility,
            network = network,
            profile = { profiles.current() },
        )
    }

    /** The launcher's preview channel (Recently added), on a TV whose launcher shows it. */
    private val previewChannel: TvPreviewChannel? = if (launcherRows) TvPreviewChannel(app, watchNextAccount) else null

    fun setWatchNextAccount(account: String?) {
        (watchNext as? TvWatchNext)?.selectAccount(account)
        previewChannel?.selectAccount(account)
    }

    /**
     * [library] as the screens should use it: on a TV with a Watch Next row,
     * Home's loads and the marks keep it in step ([WatchNextLibrary]).
     */
    fun screensLibrary(library: LibraryRepository): LibraryRepository =
        if (watchNext is TvWatchNext) WatchNextLibrary(library, watchNext, channel = previewChannel) else library

    /**
     * A player that talks to the server through [gateway] with [preferences]
     * rather than this app's sign-in: a play cast to this TV (Cast Connect),
     * which runs as the person who cast it. It stays out of this TV's Watch
     * Next row and library lookups, which belong to whoever signed the TV in.
     */
    fun createFor(gateway: PlaybackGateway, preferences: PreferencesRepository): PlaybackController =
        build(gateway, preferences, WatchNext.None, PlaybackLookups.None)

    private fun build(gateway: PlaybackGateway, preferences: PreferencesRepository, watchNext: WatchNext, lookups: PlaybackLookups) =
        RealPlaybackController(
            gateway = gateway,
            preferences = preferences,
            client = client,
            profileProvider = profiles,
            // This device's settings, even for a play cast to it, which runs as someone else.
            playerFactory = { ExoMediaPlayer(app, userAgent, playerHttp, PlayerOptions.of(this.preferences.device.value, isTv, lowRam), playerSources) },
            stillWatching = stillWatching,
            watchNext = watchNext,
            sessions = sessions,
            visibility = ProcessVisibility,
            lookups = lookups,
            network = network,
            stopInBackground = isTv,
        )

    /** Plans for this device's profile at the default quality for the network in use. */
    override suspend fun plans(fileIds: List<Long>): Map<Long, PlaybackPlan> =
        gateway.plans(profiles.current(), preferences.qualityOn(network), fileIds).associateBy { it.fileId }
}

/** A play on a server no one is signed in to here any more: it fails at once, saying so, and sends nothing. */
private object SignedOutGateway : PlaybackGateway {
    private fun refuse(): Nothing = throw media.watchmy.client.model.SignedOutException()
    override suspend fun decide(request: media.watchmy.client.model.DecisionRequest): media.watchmy.client.model.PlaybackDecision = refuse()
    override suspend fun reportProgress(report: media.watchmy.client.model.ProgressReport): media.watchmy.client.model.ProgressReply = refuse()
    override suspend fun mediaToken(): media.watchmy.client.model.MediaToken = refuse()
    override suspend fun stopSession(sessionId: String) = Unit
}
