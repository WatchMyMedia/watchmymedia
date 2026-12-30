package media.watchmy.client.mobile.navigation

import media.watchmy.client.model.attempt
import media.watchmy.client.model.at
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteScaffold
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteType
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.foundation.border
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import media.watchmy.client.mobile.components.LocalServersButton
import media.watchmy.client.mobile.components.ServersButton
import media.watchmy.client.mobile.servers.ServersPopover
import media.watchmy.client.mobile.servers.ServersSheet
import media.watchmy.client.mobile.settings.ServersPage
import media.watchmy.client.model.accountButtonLabel
import media.watchmy.client.presentation.servers.ServerSwitchViewModel
import media.watchmy.client.presentation.servers.ServersViewModel
import media.watchmy.client.mobile.watchlists.WatchlistMessageHost
import media.watchmy.client.mobile.watchlists.WatchlistPicker
import media.watchmy.client.mobile.watchlists.WatchlistsScreen
import media.watchmy.client.presentation.watchlists.WatchlistViewModel
import media.watchmy.client.ui.LocalWatchlistControls
import media.watchmy.client.ui.rememberWatchlistControls
import media.watchmy.client.ui.TestTags
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.navigation.NavDestination
import androidx.navigation.NavDestination.Companion.hasRoute
import androidx.navigation.NavGraph.Companion.findStartDestination
import androidx.navigation.NavHostController
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.dialog
import androidx.compose.ui.window.DialogProperties
import media.watchmy.client.mobile.rows.ListScreen
import media.watchmy.client.mobile.rows.RowEditorScreen
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import androidx.navigation.toRoute
import kotlinx.coroutines.flow.first
import media.watchmy.client.mobile.components.Avatar
import media.watchmy.client.mobile.components.CastMiniController
import media.watchmy.client.mobile.components.MobileBottomBar
import media.watchmy.client.mobile.select.DeleteRunLine
import media.watchmy.client.mobile.select.LocalSelectFrame
import media.watchmy.client.mobile.select.SelectActionBar
import media.watchmy.client.mobile.select.SelectFrame
import media.watchmy.client.presentation.select.DeleteRunViewModel
import media.watchmy.client.mobile.components.MobileTab
import media.watchmy.client.mobile.detail.MovieScreen
import media.watchmy.client.mobile.detail.ShowPageScreen
import media.watchmy.client.mobile.detail.TrailerScreen
import media.watchmy.client.mobile.downloads.DownloadsScreen
import media.watchmy.client.mobile.home.HomeScreen
import media.watchmy.client.mobile.library.LibraryScreen
import media.watchmy.client.mobile.link.LinkTvScreen
import media.watchmy.client.mobile.live.LiveChannelsScreen
import media.watchmy.client.mobile.live.LiveCastMini
import media.watchmy.client.mobile.live.LivePlayerScreen
import media.watchmy.client.mobile.live.LocalLiveWatching
import media.watchmy.client.mobile.live.LiveRemindersScreen
import media.watchmy.client.mobile.live.LiveSearchScreen
import media.watchmy.client.mobile.live.castMiniLine
import media.watchmy.client.mobile.player.PlayerScreen
import media.watchmy.client.mobile.requests.InboxScreen
import media.watchmy.client.mobile.requests.MyRequestsScreen
import media.watchmy.client.mobile.search.SearchScreen
import media.watchmy.client.mobile.settings.ChangePasswordScreen
import media.watchmy.client.mobile.settings.SettingsScreen
import media.watchmy.client.mobile.settings.rememberSettingsSearch
import media.watchmy.client.model.SettingsGroup
import media.watchmy.client.presentation.settings.SettingsViewModel
import media.watchmy.client.ui.TabletLayout
import androidx.lifecycle.viewmodel.compose.LocalViewModelStoreOwner
import androidx.navigation.NavBackStackEntry
import media.watchmy.client.model.ShowArrival
import media.watchmy.client.model.DeepLink
import media.watchmy.client.model.LibraryType
import media.watchmy.client.model.CastState
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LiveTarget
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.Trailer
import media.watchmy.client.model.isYouTubeKey
import media.watchmy.client.presentation.live.LiveChannelsViewModel
import media.watchmy.client.presentation.live.LiveGuideViewModel
import media.watchmy.client.presentation.live.LiveWatching
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.rememberRequestBadge
import media.watchmy.client.ui.rememberTabletLayout
import media.watchmy.client.ui.LocalLiveChannelsShown
import media.watchmy.client.mobile.components.WithName

fun NavHostController.play(request: PlayRequest) =
    navigate(MobileRoutes.Player(request.fileId, request.startMs, request.title, request.subtitle, request.backdropPath, request.recordingId, request.serverId, request.trailer))

/** Another server's title, opened in place without switching: Back returns to where the person was. */
fun NavHostController.openInPlace(serverId: String, page: DeepLink) {
    when (page) {
        is DeepLink.Movie -> navigate(MobileRoutes.Movie(page.id, serverId))
        is DeepLink.Show -> navigate(MobileRoutes.Show(page.id, page.season, page.episode, serverId))
        is DeepLink.Play -> navigate(MobileRoutes.Player(fileId = page.fileId, startMs = page.startMs, title = page.title.orEmpty(), subtitle = page.subtitle, serverId = serverId))
        else -> Unit
    }
}

/** The route behind each bottom-bar tab. */
private fun MobileTab.route(): Any = when (this) {
    MobileTab.Home -> MobileRoutes.Home
    MobileTab.TvShows -> MobileRoutes.TvShows
    MobileTab.Movies -> MobileRoutes.Movies
    MobileTab.Search -> MobileRoutes.Search
    MobileTab.Downloads -> MobileRoutes.Downloads
    MobileTab.LiveTV -> MobileRoutes.LiveTV
    MobileTab.Settings -> MobileRoutes.Settings
}

/** The tab a destination belongs to, or null where the bottom bar hides (details, Link a TV, the player). */
private fun NavDestination.tab(): MobileTab? = when {
    hasRoute<MobileRoutes.Home>() -> MobileTab.Home
    hasRoute<MobileRoutes.TvShows>() -> MobileTab.TvShows
    hasRoute<MobileRoutes.Movies>() -> MobileTab.Movies
    hasRoute<MobileRoutes.Search>() -> MobileTab.Search
    hasRoute<MobileRoutes.Downloads>() -> MobileTab.Downloads
    hasRoute<MobileRoutes.LiveTV>() -> MobileTab.LiveTV
    hasRoute<MobileRoutes.LiveSearch>() -> MobileTab.LiveTV
    hasRoute<MobileRoutes.LiveRecordings>() -> MobileTab.LiveTV
    hasRoute<MobileRoutes.LiveReminders>() -> MobileTab.LiveTV
    hasRoute<MobileRoutes.Settings>() -> MobileTab.Settings
    // Settings' pages keep the bottom bar; its tasks (Link a TV, Change password) hide it.
    hasRoute<MobileRoutes.SettingsPlayback>() -> MobileTab.Settings
    hasRoute<MobileRoutes.SettingsLanguages>() -> MobileTab.Settings
    hasRoute<MobileRoutes.SettingsDownloads>() -> MobileTab.Settings
    hasRoute<MobileRoutes.SettingsNotifications>() -> MobileTab.Settings
    hasRoute<MobileRoutes.SettingsAccount>() -> MobileTab.Settings
    hasRoute<MobileRoutes.SettingsAbout>() -> MobileTab.Settings
    hasRoute<MobileRoutes.SettingsAi>() -> MobileTab.Settings
    hasRoute<MobileRoutes.AiAddKey>() -> MobileTab.Settings
    hasRoute<MobileRoutes.SettingsServers>() -> MobileTab.Settings
    hasRoute<MobileRoutes.SettingsServer>() -> MobileTab.Settings
    else -> null
}

/** A Settings group's page route; null for the groups that open screens of their own. */
private fun SettingsGroup.route(): Any? = when (this) {
    SettingsGroup.Playback -> MobileRoutes.SettingsPlayback
    SettingsGroup.Languages -> MobileRoutes.SettingsLanguages
    SettingsGroup.Downloads -> MobileRoutes.SettingsDownloads
    SettingsGroup.Notifications -> MobileRoutes.SettingsNotifications
    SettingsGroup.Ai -> MobileRoutes.SettingsAi
    SettingsGroup.Account -> MobileRoutes.SettingsAccount
    SettingsGroup.About -> MobileRoutes.SettingsAbout
    else -> null
}

/**
 * Opens [group]'s page: over the overview on a phone, so Back is Up; beside
 * the list on a tablet ([beside]), in place of the page there, so Back leaves
 * Settings' page rather than walking back through each group opened. A
 * tablet's Settings route is Playback's page.
 */
private fun NavHostController.openSettingsPage(group: SettingsGroup, beside: Boolean) {
    val route = group.route() ?: return
    when {
        !beside -> navigate(route) { launchSingleTop = true }
        group == SettingsGroup.Playback && popBackStack<MobileRoutes.Settings>(inclusive = false) -> Unit
        else -> navigate(route) {
            popUpTo<MobileRoutes.Settings>()
            launchSingleTop = true
        }
    }
}

/**
 * Opens Account & devices' Servers page ([serverId] null) or one server's
 * page, from Settings or from Servers' Manage servers: over the page it was
 * opened from on a phone, so Back is Up; on a tablet the list's page stays
 * the one page under Settings' own, and a server's page goes over the list.
 */
private fun NavHostController.openServersPage(serverId: String?, beside: Boolean) {
    if (serverId != null) return navigate(MobileRoutes.SettingsServer(serverId)) { launchSingleTop = true }
    navigate(MobileRoutes.SettingsServers) {
        if (beside) popUpTo<MobileRoutes.Settings>()
        launchSingleTop = true
    }
}

/** Switches tab the Material way: one copy of each tab, each keeping its own back stack and scroll. */
/** How long a page fades in and out, as on the TV. */
private const val PAGE_FADE_MS = 180

private fun NavHostController.openTab(tab: MobileTab) = navigate(tab.route()) {
    popUpTo(graph.findStartDestination().id) { saveState = true }
    launchSingleTop = true
    // Home is the retained root. Restoring its saved stack would reopen the
    // detail page just popped by a tablet rail tap instead of showing Home.
    restoreState = tab != MobileTab.Home
}

/**
 * [tab]'s own page, for a link to it: not the page last open in the tab,
 * which [openTab] brings back. A shortcut to Live TV opens the guide even
 * when a show page was opened from it before.
 */
private fun NavHostController.openTabRoot(tab: MobileTab) = navigate(tab.route()) {
    popUpTo(graph.findStartDestination().id) { saveState = true }
    launchSingleTop = true
}

/**
 * [tab] as [openTab] leaves it, then back to its own page: a See all opens
 * the library's grid, not a show opened from the tab before, and keeps the
 * grid's model, which takes the row's sort.
 */
private fun NavHostController.openTabPage(tab: MobileTab) {
    openTab(tab)
    popBackStack(tab.route(), inclusive = false)
}

/** Navigates to [route], as a tab switch when it is one of the tabs' routes. */
private fun NavHostController.go(route: Any) {
    if (route is LibraryTab) return openTabPage(if (route.type == LibraryType.Tv) MobileTab.TvShows else MobileTab.Movies)
    val tab = MobileTab.entries.firstOrNull { it.route() == route }
    if (tab != null) openTab(tab) else navigate(route)
}

/**
 * The signed-in part of the phone app, with the bottom bar on the five
 * top-level screens. Sign-in and the server picker are shown by
 * [media.watchmy.client.mobile.MobileApp] before this. [deepLink] is opened
 * once, then [onDeepLinkHandled] is called.
 *
 * The account button opens Servers here: a sheet on a phone, a popover
 * beside the rail on a tablet. [onAddServer] starts Add a server, which the
 * app shows over these screens. A search result on another server is the
 * app's to open ([onOpenElsewhere]): it switches, and the new server's
 * screens then get [landing], Search with the same words under the title's
 * page, once ([onLandingShown]).
 */
@Composable
fun MobileNavHost(
    onAddServer: () -> Unit,
    onSignedOut: () -> Unit,
    nav: NavHostController = rememberNavController(),
    deepLink: DeepLink? = null,
    onDeepLinkHandled: () -> Unit = {},
    landing: ServerSwitchViewModel.Landing? = null,
    onLandingShown: () -> Unit = {},
    onOpenElsewhere: (serverId: String, query: String, page: DeepLink) -> Unit = { _, _, _ -> },
) {
    val services = LocalAppServices.current
    // The channel Live TV keeps on: one controller while its guide or player is on top, which both draw.
    val liveWatching = remember(services) { LiveWatching.forSignIn(services) }
    DisposableEffect(liveWatching) { onDispose { liveWatching.release() } }
    // Live playback keeps a tuner: leaving the app stops the channel. Here, not on the guide or the player,
    // whose back stack entries stop as well when one opens over the other or Back closes the player.
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { liveWatching.stop() }
    val liveModel = viewModel { LiveChannelsViewModel(services.live, services.servers, services.auth) }
    val live by liveModel.state.collectAsStateWithLifecycle()
    // The channel list is polled only while a screen showing channels is on screen.
    val showChannels = remember(liveModel) { liveModel::showing }
    // With a TV connected that plays Live TV, and a server that lets this account cast, Watch casts.
    val castState by services.cast.state.collectAsStateWithLifecycle()
    val liveCast by services.cast.live.state.collectAsStateWithLifecycle()
    // States, not values: the graph's builder captures them, and a changed capture rebuilds the graph.
    val castDevice by remember { derivedStateOf { (castState as? CastState.Connected)?.deviceName?.takeIf { live.castable && liveCast.receiverLive == true } } }
    val notLiveDevice by remember { derivedStateOf { (castState as? CastState.Connected)?.deviceName?.takeIf { live.castable && liveCast.receiverLive == false } } }
    val watchLive = { channel: LiveChannel ->
        nav.navigate(MobileRoutes.LivePlayer(channel.id, channel.sourceId, channel.number, channel.name, onTv = castDevice != null))
    }
    val openLiveRemote = { channel: LiveChannel ->
        nav.navigate(MobileRoutes.LivePlayer(channel.id, channel.sourceId, channel.number, channel.name, onTv = true))
    }
    // A search result or reminder to show in the guide, once.
    var guideTarget by remember { mutableStateOf<LiveGuideViewModel.Target?>(null) }
    val openInGuide = { target: LiveGuideViewModel.Target ->
        guideTarget = target
        if (!nav.popBackStack<MobileRoutes.LiveTV>(inclusive = false)) nav.openTab(MobileTab.LiveTV)
    }
    val entry by nav.currentBackStackEntryAsState()
    // Leaving Live TV (another section, Recordings, Reminders or Search, another play) stops the channel.
    val inLive = entry?.destination?.let { it.hasRoute<MobileRoutes.LiveTV>() || it.hasRoute<MobileRoutes.LivePlayer>() }
    LaunchedEffect(inLive) { if (inLive == false) liveWatching.leave() }
    val tab = entry?.destination?.tab()
    // Search settings lasts while Settings' pages open and close; leaving Settings for another tab forgets it.
    val settingsSearch = rememberSettingsSearch()
    LaunchedEffect(tab) { if (tab != null && tab != MobileTab.Settings) settingsSearch.forget() }
    val railTab = tab ?: when {
        entry?.destination?.hasRoute<MobileRoutes.Episode>() == true -> MobileTab.TvShows
        entry?.destination?.hasRoute<MobileRoutes.Inbox>() == true -> MobileTab.Settings
        entry?.destination?.hasRoute<MobileRoutes.MyRequests>() == true -> MobileTab.Settings
        entry?.destination?.hasRoute<MobileRoutes.Show>() == true -> MobileTab.TvShows
        entry?.destination?.hasRoute<MobileRoutes.Movie>() == true -> MobileTab.Movies
        entry?.destination?.hasRoute<MobileRoutes.LinkTv>() == true -> MobileTab.Settings
        entry?.destination?.hasRoute<MobileRoutes.ChangePassword>() == true -> MobileTab.Settings
        entry?.destination?.hasRoute<MobileRoutes.ChangePasswordDialog>() == true -> MobileTab.Settings
        entry?.destination?.hasRoute<MobileRoutes.EditRows>() == true -> MobileTab.Home
        entry?.destination?.hasRoute<MobileRoutes.MediaList>() == true -> MobileTab.Home
        else -> null
    }
    val badge by rememberRequestBadge(services.requests)

    // A card, result or link from another server opens its title in place, from that server, without switching.
    media.watchmy.client.ui.ProvideInPlace { serverId, page -> nav.openInPlace(serverId, page) }
    LaunchedEffect(deepLink) {
        fun page(link: DeepLink?) = when (link) {
            is DeepLink.Show -> nav.navigate(MobileRoutes.Show(link.id, link.season, link.episode))
            is DeepLink.Movie -> nav.navigate(MobileRoutes.Movie(link.id))
            else -> Unit
        }
        when (deepLink) {
            null -> return@LaunchedEffect
            is DeepLink.Play -> nav.play(resolvePlayLink(services.library, deepLink.fileId))
            is DeepLink.Details -> page(resolveDetailsLink(services.library, deepLink.fileId))
            is DeepLink.Show, is DeepLink.Movie -> page(deepLink)
            is DeepLink.LinkTv -> nav.navigate(MobileRoutes.LinkTv(deepLink.code))
            // A reminder's Watch: the channel from the list once it is in, else its id alone (the player names it).
            is DeepLink.Live -> {
                // At a cold start the channels may still be on their way.
                val listed = kotlinx.coroutines.withTimeoutOrNull(10_000) {
                    liveModel.state.first { it.channels.any { c -> c.id == deepLink.channelId } || it.error != null || (!it.loading && it.capabilities.enabled && it.channels.isNotEmpty()) }
                }
                val channel = listed?.channels?.firstOrNull { it.id == deepLink.channelId }
                if (channel != null && channel.available) watchLive(channel) else nav.openTabRoot(MobileTab.LiveTV)
            }
            // A link to a tab (the guide link, the launcher's shortcuts) opens the tab's own page.
            DeepLink.LiveGuide -> nav.openTabRoot(MobileTab.LiveTV)
            DeepLink.Search -> nav.openTabRoot(MobileTab.Search)
            DeepLink.Downloads -> nav.openTabRoot(MobileTab.Downloads)
            // The new-episode notification for the shows past the first five.
            DeepLink.Home -> nav.openTabRoot(MobileTab.Home)
            // Asked about above these screens, which a change of server rebuilds: it never gets here.
            is DeepLink.Connect -> Unit
            // Another account here published it: its title opens in place, from that server.
            is DeepLink.OnServer -> when (val p = deepLink.page) {
                is DeepLink.Details -> services.library.at(deepLink.serverId)?.let { attempt { it.filePage(p.fileId) }.getOrNull() }?.let { nav.openInPlace(deepLink.serverId, it) }
                is DeepLink.Play, is DeepLink.Movie, is DeepLink.Show -> nav.openInPlace(deepLink.serverId, p)
                else -> nav.openTabRoot(MobileTab.Home)
            }
        }
        onDeepLinkHandled()
    }

    val openShow = { id: Long -> nav.navigate(MobileRoutes.Show(id)) }
    val openSeason = { id: Long, season: Int -> nav.navigate(MobileRoutes.Show(id, season)) }
    val openEpisode = { id: Long, season: Int, episode: Long -> nav.navigate(MobileRoutes.Episode(id, season, episode)) }
    val openMovie = { id: Long -> nav.navigate(MobileRoutes.Movie(id)) }
    // Saving titles to watchlists, from every page's Watchlist button and cards' menus.
    val watchlistModel = viewModel(key = "watchlists") { WatchlistViewModel(services.watchlists) }
    val watchlist by watchlistModel.state.collectAsStateWithLifecycle()
    val held by watchlistModel.held.collectAsStateWithLifecycle()
    val watchlistControls = rememberWatchlistControls(watchlist.supported, watchlist.watchlists, held, watchlistModel::press)
    // A delete of several on the server: its line above the tabs, wherever the person goes meanwhile.
    val runModel = viewModel(key = "delete-run") { DeleteRunViewModel(services.deletes) }
    val run by runModel.state.collectAsStateWithLifecycle()
    LaunchedEffect(Unit) { runModel.read() }
    val selectFrame = remember(runModel) { SelectFrame(runModel::started) }
    val running = run.run?.running == true
    LaunchedEffect(running) { if (!running && run.run != null) selectFrame.ended() }
    // Servers, the switcher: the account button opens it over whichever screen is up.
    val serversModel = viewModel(key = "servers") { ServersViewModel(services.servers, services.downloads, services.cast) }
    val servers by serversModel.state.collectAsStateWithLifecycle()
    var serversOpen by rememberSaveable { mutableStateOf(false) }
    // A switch that happened, or one that went to a sign-in, closes it; the app then rebuilds these screens.
    LaunchedEffect(serversModel) { serversModel.events.collect { serversOpen = false } }
    val go: (Any) -> Unit = { route ->
        if (route is OpenServers) {
            serversOpen = true
            route.choose?.let(serversModel::choose)
        } else {
            nav.go(route)
        }
    }
    // The words a result on another server was found with, for Search on the server the app switched to.
    var searchWords by rememberSaveable { mutableStateOf<String?>(null) }
    LaunchedEffect(landing) {
        val to = landing ?: return@LaunchedEffect
        // Home, then Search with the words, then the title: Back from the title is Search, and Back from Search is Home.
        searchWords = to.query
        nav.openTabRoot(MobileTab.Search)
        when (val page = to.page) {
            is DeepLink.Show -> nav.navigate(MobileRoutes.Show(page.id, page.season, page.episode))
            is DeepLink.Movie -> nav.navigate(MobileRoutes.Movie(page.id))
            is DeepLink.Play -> nav.play(resolvePlayLink(services.library, page.fileId))
            else -> Unit
        }
        onLandingShown()
    }
    // Reminder time is in Settings › Playback.
    val openReminderTime = {
        go(MobileRoutes.Settings)
        nav.openSettingsPage(SettingsGroup.Playback, beside = layoutIsTablet(nav))
    }

    val user by services.auth.user.collectAsStateWithLifecycle()
    val server by services.servers.current.collectAsStateWithLifecycle()
    // What the account button is called, and the server's name under Home's title where there are several.
    val serverName = server?.server?.name
    val serversButton = remember(user?.name, serverName, servers.several) {
        ServersButton(accountButtonLabel(user?.name, serverName), serverName.takeIf { servers.several }) { serversOpen = true }
    }
    val layout = rememberTabletLayout()
    val adaptive = currentWindowAdaptiveInfoV2()
    val showRail = layout.isTablet && adaptive.windowSizeClass.isWidthAtLeastBreakpoint(600) &&
        entry?.destination?.hasRoute<MobileRoutes.Player>() != true &&
        entry?.destination?.hasRoute<MobileRoutes.LivePlayer>() != true &&
        entry?.destination?.hasRoute<MobileRoutes.Trailer>() != true
    val downloads by services.downloads.enabled.collectAsStateWithLifecycle()
    val tabs = MobileTab.shown(downloads, rail = showRail, liveTV = live.available)
    // The players and the trailer draw under the cutout and the bars on purpose and place their own controls.
    val inPlayer = entry?.destination?.hasRoute<MobileRoutes.Player>() == true || entry?.destination?.hasRoute<MobileRoutes.LivePlayer>() == true ||
        entry?.destination?.hasRoute<MobileRoutes.Trailer>() == true
    // Every other page clears the camera cutout and a side navigation bar (a phone held sideways) here, once,
    // rather than each page: titles sat under the cutout and lists under the bar.
    val sides = if (inPlayer) Modifier else Modifier.windowInsetsPadding(WindowInsets.displayCutout.union(WindowInsets.navigationBars).only(WindowInsetsSides.Horizontal))
    // A keyboard's Ctrl+F, / or Search key opens Search, except in a player.
    val shortcuts = LocalKeyboardShortcuts.current
    val searchAllowed by rememberUpdatedState(!inPlayer)
    DisposableEffect(shortcuts, nav) {
        shortcuts?.onSearch = {
            searchAllowed.also { if (it) nav.openTabRoot(MobileTab.Search) }
        }
        onDispose { shortcuts?.onSearch = null }
    }
    // Tapping the tab already shown takes its page to the top rather than doing nothing.
    val reselect = remember { TabReselect() }
    val selectTab = { t: MobileTab -> if (t == tab) reselect.reselect(t) else nav.openTab(t) }
    CompositionLocalProvider(
        LocalTabReselect provides reselect,
        LocalLiveChannelsShown provides showChannels,
        LocalLiveWatching provides liveWatching,
        LocalServersButton provides serversButton,
        LocalWatchlistControls provides watchlistControls,
        LocalSelectFrame provides selectFrame,
    ) {
        Box(Modifier.fillMaxSize()) {
            NavigationSuiteScaffold(
                layoutType = if (showRail) NavigationSuiteType.NavigationRail else NavigationSuiteType.None,
                containerColor = WmmColors.Ground,
                contentColor = WmmColors.Text,
                navigationSuiteItems = {
                    tabs.forEach { destination ->
                        item(
                            selected = destination == railTab,
                            onClick = { selectTab(destination) },
                            icon = {
                                androidx.compose.material3.BadgedBox(badge = {
                                    if (destination == MobileTab.Settings && (badge.inbox ?: 0) > 0) {
                                        androidx.compose.material3.Badge { Text("${badge.inbox}") }
                                    }
                                }) { Icon(destination.icon, contentDescription = null) }
                            },
                            label = { Text(destination.label) },
                        )
                    }
                },
            ) {
                Column(Modifier.fillMaxSize().then(sides)) {
                    Box(Modifier.weight(1f)) {
                    // The TV's short fades, not Navigation's 700 ms default.
                    NavHost(
                        nav,
                        startDestination = MobileRoutes.Home,
                        modifier = Modifier.fillMaxSize(),
                        enterTransition = { fadeIn(tween(PAGE_FADE_MS)) },
                        exitTransition = { fadeOut(tween(PAGE_FADE_MS)) },
                        popEnterTransition = { fadeIn(tween(PAGE_FADE_MS)) },
                        popExitTransition = { fadeOut(tween(PAGE_FADE_MS)) },
                    ) {
                        composable<MobileRoutes.Home> {
                            HomeScreen(onPlay = nav::play, onOpenShow = openShow, onOpenMovie = openMovie, onNavigate = go, onOpenSeason = openSeason, onOpenEpisode = openEpisode, liveChannels = live.channels.takeIf { live.available }.orEmpty(), onWatchLive = watchLive, liveListings = live.listings)
                        }
                        composable<MobileRoutes.TvShows> {
                            LibraryScreen(type = LibraryType.Tv, onOpenShow = openShow, onOpenMovie = openMovie, onNavigate = go, onPlay = nav::play)
                        }
                        composable<MobileRoutes.Movies> {
                            LibraryScreen(type = LibraryType.Movie, onOpenShow = openShow, onOpenMovie = openMovie, onNavigate = go, onPlay = nav::play)
                        }
                        composable<MobileRoutes.Show> { entry ->
                            val route = entry.toRoute<MobileRoutes.Show>()
                            val arrival = when {
                                route.episode != null -> ShowArrival.Episode(route.episode, route.season)
                                route.season != null -> ShowArrival.Season(route.season)
                                else -> ShowArrival.Show
                            }
                            ShowPage(nav, route.id, arrival, route.serverId)
                        }
                        composable<MobileRoutes.Episode> {
                            val route = it.toRoute<MobileRoutes.Episode>()
                            ShowPage(nav, route.showId, ShowArrival.Episode(route.episodeId, route.season), route.serverId)
                        }
                        composable<MobileRoutes.Movie> {
                            val route = it.toRoute<MobileRoutes.Movie>()
                            MovieScreen(
                                movieId = route.id,
                                serverId = route.serverId,
                                onPlay = nav::play,
                                onBack = { nav.popBackStack() },
                                onOpenSettings = { go(MobileRoutes.Settings) },
                                onOpenTrailer = { t -> nav.navigate(MobileRoutes.Trailer(t.movieId, t.movieTitle, t.trailers.map { it.key }, t.trailers.map { it.name })) },
                                onOpenMovie = openMovie,
                                onOpenShow = openShow,
                            )
                        }
                        composable<MobileRoutes.Downloads> {
                            DownloadsScreen(
                                onPlay = nav::play, onOpenMovie = openMovie, onOpenShow = openShow, onOpenEpisode = openEpisode, onNavigate = go,
                                elsewhere = servers.rows.filter { !it.current && it.downloads != null },
                            )
                        }
                        composable<MobileRoutes.Search> {
                            SearchScreen(
                                onOpenShow = openShow, onOpenMovie = openMovie, onPlay = nav::play, onNavigate = go, onOpenSeason = openSeason, onOpenEpisode = openEpisode,
                                // Another server's result opens in place, from that server; Back returns to Search as it was.
                                words = searchWords, onWordsTaken = { searchWords = null }, onOpenElsewhere = { serverId, _, page -> nav.openInPlace(serverId, page) },
                            )
                        }
                        composable<MobileRoutes.LiveTV> {
                            LiveChannelsScreen(
                                live, user?.name, liveModel::search, liveModel::select, watchLive, liveModel::refresh, onSettings = { go(MobileRoutes.Settings) },
                                onSearchListings = { nav.navigate(MobileRoutes.LiveSearch) },
                                onReminders = { nav.navigate(MobileRoutes.LiveReminders) },
                                onRecordings = { nav.navigate(MobileRoutes.LiveRecordings) },
                                onPlayRecording = nav::play,
                                onReminderTime = openReminderTime,
                                target = guideTarget, onTargetShown = { guideTarget = null },
                                castDevice = castDevice, notLiveDevice = notLiveDevice,
                                // The channel already on, full screen here even with a TV connected.
                                onFullScreen = { channel -> nav.navigate(MobileRoutes.LivePlayer(channel.id, channel.sourceId, channel.number, channel.name)) },
                            )
                        }
                        composable<MobileRoutes.LiveSearch> {
                            LiveSearchScreen(
                                onBack = { nav.popBackStack() }, onWatch = watchLive,
                                onOpen = { hit -> openInGuide(LiveGuideViewModel.Target(hit.channel.id, hit.programme.id, hit.programme.startMs)) },
                                castDevice = castDevice,
                            )
                        }
                    composable<MobileRoutes.LiveRecordings> {
                        media.watchmy.client.mobile.live.LiveRecordingsScreen(live.channels, onBack = { nav.popBackStack() }, onPlay = nav::play)
                    }
                        composable<MobileRoutes.LiveReminders> {
                            LiveRemindersScreen(
                                live.channels, onBack = { nav.popBackStack() },
                                onOpen = { r -> r.channelId?.let { openInGuide(LiveGuideViewModel.Target(it, r.programmeId, r.startMs)) } },
                                onSettings = openReminderTime,
                            )
                        }
                        composable<MobileRoutes.LivePlayer> {
                            val route = it.toRoute<MobileRoutes.LivePlayer>()
                            LivePlayerScreen(
                                LiveTarget(LiveChannel(route.channelId, route.sourceId, route.number, route.name)), channels = live.channels, onExit = { nav.popBackStack() },
                                listings = live.listings, castable = live.castable, onTv = route.onTv,
                                onRecordings = { nav.navigate(MobileRoutes.LiveRecordings) },
                            onPlayRecording = nav::play,
                                onGuide = {
                                    // Back to the guide whether the player was opened from it or from Home.
                                    if (!nav.popBackStack<MobileRoutes.LiveTV>(inclusive = false)) {
                                        nav.popBackStack()
                                        go(MobileRoutes.LiveTV)
                                    }
                                },
                            )
                        }
                        // Settings and a route per group, all on the Settings entry's models.
                        val settings = @Composable { entry: NavBackStackEntry, open: SettingsGroup?, page: ServersPage? ->
                            SettingsRoute(nav, entry) {
                                SettingsScreen(
                                    onAddServer = onAddServer,
                                    servers = page,
                                    onOpenServers = { id -> nav.openServersPage(id, beside = layoutIsTablet(nav)) },
                                    onSignedOut = onSignedOut,
                                    onLinkTv = { nav.navigate(MobileRoutes.LinkTv()) },
                                    onNavigate = go,
                                    open = open,
                                    onOpenPage = nav::openSettingsPage,
                                    onBack = { nav.popBackStack() },
                                    onChangePassword = { dialog -> nav.navigate(if (dialog) MobileRoutes.ChangePasswordDialog else MobileRoutes.ChangePassword) },
                                    onAddAiKey = { dialog -> nav.navigate(if (dialog) MobileRoutes.AiAddKeyDialog else MobileRoutes.AiAddKey) },
                                    onOpenRequests = { nav.navigate(MobileRoutes.MyRequests) }.takeIf { badge.requests },
                                    onOpenInbox = { nav.navigate(MobileRoutes.Inbox) }.takeIf { badge.inbox != null },
                                    inboxCount = badge.inbox ?: 0,
                                    search = settingsSearch,
                                )
                            }
                        }
                        composable<MobileRoutes.Settings> { settings(it, null, null) }
                        composable<MobileRoutes.SettingsPlayback> { settings(it, SettingsGroup.Playback, null) }
                        composable<MobileRoutes.SettingsLanguages> { settings(it, SettingsGroup.Languages, null) }
                        composable<MobileRoutes.SettingsDownloads> { settings(it, SettingsGroup.Downloads, null) }
                        composable<MobileRoutes.SettingsNotifications> { settings(it, SettingsGroup.Notifications, null) }
                        composable<MobileRoutes.SettingsAi> { settings(it, SettingsGroup.Ai, null) }
                        composable<MobileRoutes.SettingsAccount> { settings(it, SettingsGroup.Account, null) }
                        composable<MobileRoutes.SettingsAbout> { settings(it, SettingsGroup.About, null) }
                        // Account & devices' Servers pages, in its place beside the tablet's list.
                        composable<MobileRoutes.SettingsServers> { settings(it, SettingsGroup.Account, ServersPage.List) }
                        composable<MobileRoutes.SettingsServer> { settings(it, SettingsGroup.Account, ServersPage.Server(it.toRoute<MobileRoutes.SettingsServer>().id)) }
                        composable<MobileRoutes.ChangePassword> { ChangePasswordRoute(nav, it, asDialog = false) }
                        // Not put away by a tap beside it: what was typed would go. Back is the screen's.
                        // The window draws under the keyboard and pads for it: on a tablet held sideways the
                        // keyboard takes half the screen, and the surface's middle scrolls with its buttons above it.
                        dialog<MobileRoutes.ChangePasswordDialog>(dialogProperties = DialogProperties(usePlatformDefaultWidth = false, dismissOnClickOutside = false, decorFitsSystemWindows = false)) {
                            Box(Modifier.fillMaxSize().safeDrawingPadding().padding(20.dp), contentAlignment = Alignment.Center) {
                                ChangePasswordRoute(nav, it, asDialog = true)
                            }
                        }
                        composable<MobileRoutes.AiAddKey> { AiAddKeyRoute(nav, it, asDialog = false, onOpenSearch = { nav.popBackStack(); go(MobileRoutes.Search) }) }
                        // Not put away by a tap beside it: a key typed would go. The window pads for the keyboard.
                        dialog<MobileRoutes.AiAddKeyDialog>(dialogProperties = DialogProperties(usePlatformDefaultWidth = false, dismissOnClickOutside = false, decorFitsSystemWindows = false)) {
                            Box(Modifier.fillMaxSize().safeDrawingPadding().padding(20.dp), contentAlignment = Alignment.Center) {
                                AiAddKeyRoute(nav, it, asDialog = true, onOpenSearch = { nav.popBackStack(); go(MobileRoutes.Search) })
                            }
                        }
                        composable<MobileRoutes.EditRows> {
                            val r = it.toRoute<MobileRoutes.EditRows>()
                            RowEditorScreen(r.screen, r.name, onClose = { nav.popBackStack() }, onOpenList = { id -> nav.navigate(MobileRoutes.MediaList(id)) })
                        }
                        dialog<MobileRoutes.EditRowsDialog>(dialogProperties = DialogProperties(usePlatformDefaultWidth = false)) {
                            val r = it.toRoute<MobileRoutes.EditRowsDialog>()
                            Box(Modifier.fillMaxSize().padding(20.dp), contentAlignment = Alignment.Center) {
                                RowEditorScreen(r.screen, r.name, onClose = { nav.popBackStack() }, onOpenList = { id -> nav.popBackStack(); nav.navigate(MobileRoutes.MediaList(id)) }, tablet = true)
                            }
                        }
                        composable<MobileRoutes.MediaList> {
                            val r = it.toRoute<MobileRoutes.MediaList>()
                            ListScreen(r.id, onBack = { nav.popBackStack() }, onOpenShow = openShow, onOpenMovie = openMovie, onPlay = nav::play, type = r.type)
                        }
                        composable<MobileRoutes.MyRequests> { MyRequestsScreen(onBack = { nav.popBackStack() }) }
                        composable<MobileRoutes.Inbox> { InboxScreen(onBack = { nav.popBackStack() }) }
                        composable<MobileRoutes.LinkTv> {
                            LinkTvScreen(initialCode = it.toRoute<MobileRoutes.LinkTv>().code, onDone = { nav.popBackStack() })
                        }
                        composable<MobileRoutes.Trailer> {
                            val r = it.toRoute<MobileRoutes.Trailer>()
                            val trailers = r.keys.zip(r.names) { key, name -> Trailer.YouTube(name, key) }.filter { t -> isYouTubeKey(t.key) }
                            TrailerScreen(movieTitle = r.movieTitle, trailers = trailers, onBack = { nav.popBackStack() })
                        }
                        composable<MobileRoutes.Player> {
                            val r = it.toRoute<MobileRoutes.Player>()
                            PlayerScreen(request = PlayRequest(r.fileId, r.startMs, r.title, r.subtitle, r.backdropPath, recordingId = r.recordingId, serverId = r.serverId, trailer = r.trailer), onExit = { nav.popBackStack() })
                        }
                        composable<MobileRoutes.Watchlists> {
                            WatchlistsScreen(onBack = { nav.popBackStack() }, onOpenList = { id -> nav.navigate(MobileRoutes.MediaList(id)) })
                        }
                    }
                    // "Saved to Watchlist", with Undo, over whichever page saved it.
                    if (!inPlayer) WatchlistMessageHost(watchlist.message, watchlistModel::undo, watchlistModel::messageShown, Modifier.align(Alignment.BottomCenter))
                    }
                    // While casting, the TV's play on every screen but the player itself: a channel's
                    // (Live TV included), or a file's (as before, not on Live TV).
                    if (!inPlayer && castMiniLine(liveCast, liveCast.deviceName.orEmpty()) != null) LiveCastMini(live.channels, onOpen = openLiveRemote)
                    else if (!inPlayer && tab != MobileTab.LiveTV) CastMiniController(onOpen = nav::play)
                    val selecting = selectFrame.bar
                    // With no bar under it (a title's page, the rail), the line keeps clear of the navigation bar itself.
                    val barBelow = !showRail && (selecting != null || tab != null)
                    if (!inPlayer) {
                        run.run?.let { r ->
                            DeleteRunLine(r, run.stopping, onStop = runModel::stop, onDismiss = runModel::dismiss, modifier = if (barBelow) Modifier else Modifier.navigationBarsPadding())
                        }
                    }
                    if (selecting != null && !showRail) SelectActionBar(selecting.first, selecting.second)
                    else if (tab != null && !showRail) MobileBottomBar(tab, onSelect = selectTab, settingsCount = badge.inbox ?: 0, tabs = tabs)
                }
            }
            if (showRail) {
                // The rail has no room for the server's name: it is the button's label, and the first row of Servers.
                WithName(serversButton.label, Modifier.align(Alignment.BottomStart).navigationBarsPadding().padding(start = 16.dp, bottom = 16.dp)) {
                    IconButton(
                        onClick = { serversOpen = true },
                        modifier = Modifier.testTag(TestTags.ACCOUNT).semantics { contentDescription = serversButton.label },
                    ) {
                        // Ringed in gold while its popover is open. The button's own words say who and where.
                        Box((if (serversOpen) Modifier.border(2.dp, WmmColors.Accent, CircleShape).padding(4.dp) else Modifier).clearAndSetSemantics {}) { Avatar(user?.name) }
                    }
                }
            }
            if (serversOpen) {
                val close = {
                    serversOpen = false
                    serversModel.dismissFailure()
                }
                val add = {
                    close()
                    onAddServer()
                }
                val manage = {
                    close()
                    nav.openTab(MobileTab.Settings)
                    // On a phone the page sits over Account & devices, where its row is, so Back is Up.
                    if (!layout.isTablet) nav.openSettingsPage(SettingsGroup.Account, beside = false)
                    nav.openServersPage(null, beside = layout.isTablet)
                }
                val device = if (layout.isTablet) "tablet" else "phone"
                // With Live TV in the bar, Settings has no tab: the account button was its way in, so Servers keeps one.
                val settings = {
                    close()
                    nav.openTab(MobileTab.Settings)
                }.takeIf { MobileTab.Settings !in tabs }
                // Watchlists, above Settings: they can be reached while their rows are empty or hidden.
                val lists = {
                    close()
                    nav.navigate(MobileRoutes.Watchlists)
                }.takeIf { watchlist.supported }
                if (showRail) ServersPopover(servers, serversModel, device, railWidth = RailWidth, onAdd = add, onManage = manage, onDismiss = close, onSettings = settings, onWatchlists = lists)
                else ServersSheet(servers, serversModel, device, onAdd = add, onManage = manage, onDismiss = close, onSettings = settings, onWatchlists = lists)
            }
            watchlist.picker?.let { picker ->
                WatchlistPicker(picker.title, watchlist.checked(held), picker.naming, watchlist.atLimit, watchlist.max, tablet = layout.isTablet, actions = watchlistModel)
            }
        }
    }
}

/** The navigation rail's width, which the Servers popover opens beside. */
private val RailWidth = 80.dp

/** Whether the window is a tablet's now, for a link into Settings from elsewhere. */
private fun layoutIsTablet(nav: NavHostController): Boolean {
    val configuration = nav.context.resources.configuration
    return TabletLayout.isTablet(configuration.screenWidthDp, configuration.screenHeightDp)
}

/** The Settings route's entry, whose models the overview, every page and Change password share; [entry] if it isn't there. */
private fun NavHostController.settingsEntry(entry: NavBackStackEntry): NavBackStackEntry =
    runCatching { getBackStackEntry<MobileRoutes.Settings>() }.getOrDefault(entry)

/** [content] with the Settings entry's models, so a page and the overview change the same settings. */
@Composable
private fun SettingsRoute(nav: NavHostController, entry: NavBackStackEntry, content: @Composable () -> Unit) {
    val owner = remember(entry) { nav.settingsEntry(entry) }
    CompositionLocalProvider(LocalViewModelStoreOwner provides owner, content = content)
}

/**
 * Change password: when it is changed, closes and tells Settings,
 * whose Account & devices then says how many devices were signed out and
 * lists them again.
 */
@Composable
private fun ChangePasswordRoute(nav: NavHostController, entry: NavBackStackEntry, asDialog: Boolean) {
    val services = LocalAppServices.current
    val owner = remember(entry) { nav.settingsEntry(entry) }
    val settings = viewModel(owner) { SettingsViewModel(services.auth, services.servers, services.preferences) }
    ChangePasswordScreen(
        onClose = { nav.popBackStack() },
        onChanged = { signedOut ->
            settings.passwordChanged(signedOut)
            nav.popBackStack()
        },
        asDialog = asDialog,
    )
}

/**
 * Add your key: what the server says once it is saved goes to Settings › AI's
 * model, on the Settings entry, so the page shows the new key as the flow
 * closes. The flow's own model, which holds the key until it is saved, is
 * this route's and goes with it.
 */
@Composable
private fun AiAddKeyRoute(nav: NavHostController, entry: NavBackStackEntry, asDialog: Boolean, onOpenSearch: () -> Unit) {
    val services = LocalAppServices.current
    val owner = remember(entry) { nav.settingsEntry(entry) }
    val ai = viewModel(owner, key = "settings-ai") { media.watchmy.client.presentation.settings.AiSettingsViewModel(services.ai) }
    val settings = viewModel(owner) { SettingsViewModel(services.auth, services.servers, services.preferences) }
    val my by ai.state.collectAsStateWithLifecycle()
    val server by settings.state.collectAsStateWithLifecycle()
    media.watchmy.client.mobile.settings.AiAddKeyScreen(
        my = my.value,
        serverName = server.server?.server?.name,
        onSaved = ai::saved,
        onOpenSearch = onOpenSearch,
        onClose = { nav.popBackStack() },
        asDialog = asDialog,
    )
}

/** The one page for a show, a season or an episode: what goes on top first is [arrival]'s. */
@Composable
private fun ShowPage(nav: NavHostController, showId: Long, arrival: ShowArrival, serverId: String? = null) {
    ShowPageScreen(
        showId = showId,
        arrival = arrival,
        serverId = serverId,
        onPlay = nav::play,
        onBack = { nav.popBackStack() },
        onOpenSettings = { nav.go(MobileRoutes.Settings) },
        onOpenDownloads = { nav.go(MobileRoutes.Downloads) },
        onOpenShow = { id -> nav.navigate(MobileRoutes.Show(id, serverId = serverId)) },
        onOpenMovie = { id -> nav.navigate(MobileRoutes.Movie(id, serverId)) },
    )
}
