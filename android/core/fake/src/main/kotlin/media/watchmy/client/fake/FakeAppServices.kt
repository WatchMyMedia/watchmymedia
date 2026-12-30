package media.watchmy.client.fake

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.flow.combine
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.BrowseRequests
import media.watchmy.client.model.WATCHLISTS_API_LEVEL
import media.watchmy.client.model.ROW_FORMATS_API_LEVEL
import media.watchmy.client.model.CastService
import media.watchmy.client.model.DownloadRepository
import media.watchmy.client.model.RequestBackend
import media.watchmy.client.model.ClientInfo
import media.watchmy.client.model.LivePlaybackControllerFactory
import media.watchmy.client.model.PlaybackController
import media.watchmy.client.model.PlaybackControllerFactory
import media.watchmy.client.model.PlaybackPlan
import media.watchmy.client.model.TRICKPLAY_API_LEVEL

/**
 * All fakes together. [signedIn] false starts at sign-in. [offline] makes the
 * server unreachable from Home, which then shows the downloads (phones only).
 * [cast] has a TV called Living Room TV connected from the start, which plays
 * Live TV ([FakeLiveCastRemote]) and files (phones only). [several] false is
 * a device signed in to the Living room server alone ([FakeServerRepository]).
 */
class FakeAppServices(
    signedIn: Boolean = true,
    tv: Boolean = false,
    seerr: Boolean = false,
    offline: Boolean = false,
    cast: Boolean = false,
    several: Boolean = true,
    /** The person's AI on the server, null for AI off (as on every server below [media.watchmy.client.model.AI_API_LEVEL]). */
    ai: media.watchmy.client.model.AiState? = null,
    /** This device is an Amazon Fire TV, and says so where the data layer has it say so. */
    fireTv: Boolean = false,
    /** Acting on several titles at once, which a server offers from [media.watchmy.client.model.SEVERAL_API_LEVEL]; false is an older server. */
    severalAtOnceOn: Boolean = true,
) : AppServices {
    private val severalAtOnce = { severalAtOnceOn }
    override val servers = FakeServerRepository(signedIn, several)
    override val auth = FakeAuthRepository(signedIn, servers)
    private val arr = FakeArr()
    private val level = { servers.current.value?.server?.apiLevel ?: 0 }
    override val requests = FakeRequestRepository({ auth.user.value }, arr, backend = if (seerr) RequestBackend.Seerr else RequestBackend.Arr, level = level)
    override val follows = FakeFollowsRepository(level)
    override val ai = FakeAiRepository(ai)
    private val rowsData = FakeRowsData(
        requestState = requests::requestState,
        follows = follows,
        watchlistsOn = { level() >= WATCHLISTS_API_LEVEL },
        formatsOn = { level() >= ROW_FORMATS_API_LEVEL },
        tonight = this.ai::tonightNow,
    )
    override val library = FakeLibraryRepository(arr, level, rowsData, user = { auth.user.value?.name }, following = follows::following, servers = servers, several = severalAtOnce).also { it.offline = offline }
    override val rows = FakeRowsRepository(rowsData, level)
    override val watchlists = FakeWatchlistRepository(rowsData, level).also { it.severalAnyway = severalAtOnceOn }
    override val live = FakeLiveRepository(level, { auth.user.value }).also { it.offline = offline }
    override val livePlayback = LivePlaybackControllerFactory {
        val server = servers.current.value?.server?.id
        val user = auth.user.value?.id
        FakeLivePlaybackController(
            quality = preferences.quality.value,
            active = combine(servers.current, auth.user) { current, account ->
                current?.server?.id == server && account?.id == user && user != null
            },
        )
    }
    override val preferences = FakePreferencesRepository(servers.current)
    override val playback = object : PlaybackControllerFactory {
        override fun create(): PlaybackController = FakePlaybackController(
            trickplay = FakeData.trickplay.takeIf { level() >= TRICKPLAY_API_LEVEL },
            // Chapters at any level: the fake servers stand for an older release than the one that sends them, and the fakes builds should show them.
            chapters = FakeData.chapters,
            preferences = preferences,
            soundAndTiming = level() >= media.watchmy.client.model.SOUND_API_LEVEL,
        )

        override suspend fun plans(fileIds: List<Long>): Map<Long, PlaybackPlan> = fileIds.mapNotNull(FakeData::plan).associateBy { it.fileId }

        override suspend fun plansOn(serverId: String?, fileIds: List<Long>): Map<Long, PlaybackPlan> = plans(fileIds)
    }
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    /** Deleting several at once, for admins (Sam on the Living room server); [FakeBulkDeleteRepository.away] asks for the password. */
    override val deletes = FakeBulkDeleteRepository({ auth.user.value }, seerr, scope, severalAtOnce)

    init {
        // Tonight's picks, its offer and the person's AI are Home's Tonight row: Home reads it again, as for ai.changed and tonight.changed.
        scope.launch {
            this@FakeAppServices.ai.changes.collect { c ->
                if (c is media.watchmy.client.model.AiChange.Tonight || c is media.watchmy.client.model.AiChange.Status) {
                    rowsData.changes.tryEmit(media.watchmy.client.model.RowsChange.Layout(media.watchmy.client.model.RowScreens.HOME))
                }
            }
        }
    }

    /** The phone's downloads, Who can download being admins (Alex is a member), each fake server's account with its own. */
    val fakeDownloads = FakeDownloadRepository({ auth.user.value?.isAdmin == true }, scope = scope, stepMs = 1_500, servers = servers).also { d ->
        scope.launch { auth.user.collect { d.refresh() } }
    }
    override val downloads: DownloadRepository = if (tv) DownloadRepository.Unavailable else fakeDownloads

    override val seekThumbnails = FakeSeekThumbnails()

    /** Each fake's own, so one test's See all doesn't reach another's grid. */
    override val browseRequests = BrowseRequests()
    override val copyChoices = media.watchmy.client.model.CopyChoices.InMemory()
    override val gridChoices = media.watchmy.client.model.GridChoices.InMemory()
    override val lastChannels = media.watchmy.client.model.LastChannels.InMemory()
    override val cast: CastService = if (cast && !tv) FakeCastService("Living Room TV", connected = true) else CastService.None
    override val client = ClientInfo(
        deviceId = "fake-device",
        name = if (tv) "Living room TV" else "Sam's Pixel",
        product = if (fireTv) "WatchMyMedia for Fire TV" else if (tv) "WatchMyMedia for Android TV" else "WatchMyMedia for Android",
        platform = if (tv) "androidtv" else "android",
        version = "0.1.0",
        model = if (fireTv) "Fire TV" else if (tv) "Chromecast with Google TV" else "Pixel 9",
    )
}
