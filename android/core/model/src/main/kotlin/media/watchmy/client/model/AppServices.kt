package media.watchmy.client.model

/**
 * Everything the screens use, provided by the app (real implementations) or
 * by core:fake (previews, tests and work before the data layer is wired).
 */
interface AppServices {
    val servers: ServerRepository
    val auth: AuthRepository
    val library: LibraryRepository
    val preferences: PreferencesRepository
    val playback: PlaybackControllerFactory
    val client: ClientInfo

    /** Live channel browsing and playback use their own contracts, separate from files. */
    val live: LiveRepository get() = LiveRepository.Unavailable
    val livePlayback: LivePlaybackControllerFactory get() = LivePlaybackControllerFactory.Unavailable

    /** Each server's Last channel for the person signed in, kept on this device. */
    val lastChannels: LastChannels get() = LastChannels.None

    /** Arranging rows and reading lists; [RowsRepository.Unavailable] where there are none. */
    val rows: RowsRepository get() = RowsRepository.Unavailable

    /** Following shows and their new episodes; [FollowsRepository.Unavailable] where there is none. */
    val follows: FollowsRepository get() = FollowsRepository.Unavailable

    /** The person's watchlists; [WatchlistRepository.Unavailable] where there are none. */
    val watchlists: WatchlistRepository get() = WatchlistRepository.Unavailable

    /** Deleting several titles at once, for admins; [BulkDeleteRepository.Unavailable] where it can't. */
    val deletes: BulkDeleteRepository get() = BulkDeleteRepository.Unavailable

    /** Requests and problem reports; [RequestRepository.Unavailable] where there are none. */
    val requests: RequestRepository get() = RequestRepository.Unavailable

    /** The AI features; [AiRepository.Unavailable] where there are none. */
    val ai: AiRepository get() = AiRepository.Unavailable

    /** Casting from this phone to a TV; [CastService.None] where there is none. */
    val cast: CastService get() = CastService.None

    /** Plays cast to this TV app; [CastReceiver.None] on phones. */
    val castReceiver: CastReceiver get() = CastReceiver.None

    /** Downloads to watch offline on phones and tablets; [DownloadRepository.Unavailable] on the TV. */
    val downloads: DownloadRepository get() = DownloadRepository.Unavailable

    /** The players' seek thumbnails' pictures; [SeekThumbnails.None] where there are none. */
    val seekThumbnails: SeekThumbnails get() = SeekThumbnails.None

    /** How the app has fared on this device, for Settings; [Diagnostics.None] on the fakes. */
    val diagnostics: Diagnostics get() = Diagnostics.None

    /**
     * A row's See all on its way to a library's grid.
     * The app has one set of services, so it shares one; the fakes keep
     * their own, so tests don't hand requests to each other.
     */
    val browseRequests: BrowseRequests get() = AppBrowseRequests

    /** Which server's copy Play uses for each title on several servers, kept on this device. */
    val copyChoices: CopyChoices get() = CopyChoices.None

    /** Each library's sort and filters, kept on this device (the TV's Movies and TV Shows). */
    val gridChoices: GridChoices get() = GridChoices.None
}

private val AppBrowseRequests = BrowseRequests()
