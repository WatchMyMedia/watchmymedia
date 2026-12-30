import { createRootRouteWithContext, createRoute, createRouter, lazyRouteComponent, redirect, type RouteComponent } from '@tanstack/react-router'
import type { QueryClient } from '@tanstack/react-query'
import { homeQuery, mediaListQuery, movieQuery, personQuery, seasonQuery, showQuery } from './api/queries'
import { Layout } from './Layout'
import { Home } from './pages/Home'
import { LibraryBrowse } from './pages/LibraryBrowse'
import { Movie } from './pages/Movie'
import { Search } from './pages/Search'
import { ShowPage } from './pages/ShowPage'
import { positive, titleKind, validateHistorySearch, validateLogSearch, validatePersonSearch, validatePlexSearch, validateStatsSearch } from './pages/activity/shared'
import { episodeRedirect, validateBrowseSearch, validateEditSearch, validateGuideSearch, validateListSearch, validateNewListSearch, validatePlaySearch, validateSeasonSearch, type BrowseSearch } from './lib/routeSearch'
import { validateSetupSearch } from './lib/setupRules'
import { settingsRedirect } from './lib/settingsRoutes'
import { linkSearch } from './lib/appLink'
import { CONNECT_PATH } from './lib/connectLink'

// Pages most visits never open load on first use, keeping the player's
// hls.js, settings and activity out of the first download. The router
// fetches a page's code when a link to it is hovered or followed.
const LiveTV = lazyRouteComponent(() => import('./pages/LiveTV'), 'LiveTV')
const LiveRecordings = lazyRouteComponent(() => import('./pages/LiveRecordings'), 'LiveRecordings')
const LiveTVLayout = lazyRouteComponent(() => import('./pages/LiveTVLayout'), 'LiveTVLayout')
const LiveTVSettings = lazyRouteComponent(() => import('./pages/settings/LiveTV'), 'LiveTVSettings')
const Player = lazyRouteComponent(() => import('./pages/Player'), 'Player')
const TrailerPage = lazyRouteComponent(() => import('./pages/Trailer'), 'TrailerPage')
const ConnectPage = lazyRouteComponent(() => import('./pages/Connect'), 'ConnectPage')
const PersonPage = lazyRouteComponent(() => import('./pages/Person'), 'Person')
const SettingsLayout = lazyRouteComponent(() => import('./pages/settings/SettingsLayout'), 'SettingsLayout')
const PlaybackSettings = lazyRouteComponent(() => import('./pages/settings/Playback'), 'PlaybackSettings')
const FeaturesSettings = lazyRouteComponent(() => import('./pages/settings/Features'), 'FeaturesSettings')
const SettingsIndex = lazyRouteComponent(() => import('./pages/settings/Features'), 'SettingsIndex')
const AccountSettings = lazyRouteComponent(() => import('./pages/settings/Account'), 'AccountSettings')
const GeneralSettings = lazyRouteComponent(() => import('./pages/settings/General'), 'GeneralSettings')
const LibrariesSettings = lazyRouteComponent(() => import('./pages/settings/Libraries'), 'LibrariesSettings')
const UsersSettings = lazyRouteComponent(() => import('./pages/settings/Users'), 'UsersSettings')
const HistorySettings = lazyRouteComponent(() => import('./pages/settings/History'), 'HistorySettings')
const TranscodingSettings = lazyRouteComponent(() => import('./pages/settings/Transcoding'), 'TranscodingSettings')
const AudioSubtitlesSettings = lazyRouteComponent(() => import('./pages/settings/AudioSubtitles'), 'AudioSubtitlesSettings')
const SecuritySettings = lazyRouteComponent(() => import('./pages/settings/Security'), 'SecuritySettings')
const BackupsSettings = lazyRouteComponent(() => import('./pages/settings/Backups'), 'BackupsSettings')
const PlexSettings = lazyRouteComponent(() => import('./pages/settings/Plex'), 'PlexSettings')
const PlexHistory = lazyRouteComponent(() => import('./pages/activity/PlexHistory'), 'PlexHistory')
const IntegrationsSettings = lazyRouteComponent(() => import('./pages/settings/Integrations'), 'IntegrationsSettings')
const MyRequestsSettings = lazyRouteComponent(() => import('./pages/settings/MyRequests'), 'MyRequestsSettings')
const InboxSettings = lazyRouteComponent(() => import('./pages/settings/Inbox'), 'InboxSettings')
const ListsSettings = lazyRouteComponent(() => import('./pages/settings/Lists'), 'ListsSettings')
const RatingsSettings = lazyRouteComponent(() => import('./pages/settings/Ratings'), 'RatingsSettings')
const AboutSettings = lazyRouteComponent(() => import('./pages/settings/About'), 'AboutSettings')
const MyPlexSettings = lazyRouteComponent(() => import('./pages/settings/MyPlex'), 'MyPlexSettings')
const AiSettings = lazyRouteComponent(() => import('./pages/settings/Ai'), 'AiSettings')
const ServerAiSettings = lazyRouteComponent(() => import('./pages/settings/ServerAi'), 'ServerAiSettings')
const NotificationsSettings = lazyRouteComponent(() => import('./pages/settings/Notifications'), 'NotificationsSettings')
const ListPage = lazyRouteComponent(() => import('./pages/ListPage'), 'ListPage')
const WatchlistsPage = lazyRouteComponent(() => import('./pages/Watchlists'), 'Watchlists')
const MakeListPage = lazyRouteComponent(() => import('./pages/MakeList'), 'MakeListPage')
const EditListPage = lazyRouteComponent(() => import('./pages/MakeList'), 'EditListPage')
const Setup = lazyRouteComponent(() => import('./pages/Setup'), 'Setup')
const LibraryFiles = lazyRouteComponent(() => import('./pages/LibraryFiles'), 'LibraryFiles')
const LinkDevice = lazyRouteComponent(() => import('./pages/Link'), 'LinkDevice')
const ActivityLayout = lazyRouteComponent(() => import('./pages/activity/ActivityLayout'), 'ActivityLayout')
const NowPlaying = lazyRouteComponent(() => import('./pages/activity/NowPlaying'), 'NowPlaying')
const History = lazyRouteComponent(() => import('./pages/activity/History'), 'History')
const Stats = lazyRouteComponent(() => import('./pages/activity/Stats'), 'Stats')
const Title = lazyRouteComponent(() => import('./pages/activity/Title'), 'Title')
const People = lazyRouteComponent(() => import('./pages/activity/People'), 'People')
const Person = lazyRouteComponent(() => import('./pages/activity/Person'), 'Person')
const Devices = lazyRouteComponent(() => import('./pages/activity/Devices'), 'Devices')
const Device = lazyRouteComponent(() => import('./pages/activity/Device'), 'Device')
const Downloads = lazyRouteComponent(() => import('./pages/activity/Downloads'), 'Downloads')
const Viewing = lazyRouteComponent(() => import('./pages/activity/Viewing'), 'Viewing')
const Log = lazyRouteComponent(() => import('./pages/activity/Log'), 'Log')

/** Lets the router preload the lazy page a route's component renders. */
function rendering(component: RouteComponent, page: { preload?: () => Promise<void> | undefined }): RouteComponent {
  return Object.assign(component, { preload: () => page.preload?.() })
}

type RouterContext = { queryClient: QueryClient }

const rootRoute = createRootRouteWithContext<RouterContext>()({ component: Layout })

// Loaders start a page's data with the navigation (or the hover before it)
// rather than once the page renders. They prefetch without waiting, so the
// page appears at once and shows any error itself.
const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  validateSearch: validateEditSearch,
  loader: ({ context }) => void context.queryClient.prefetchQuery(homeQuery),
  component: function HomeRoute() {
    return <Home search={indexRoute.useSearch()} />
  },
})

// A new view, library or See all's grid options start the page afresh; a new search term doesn't.
const browseKey = (s: BrowseSearch) => JSON.stringify({ ...s, q: undefined, edit: undefined, add: undefined })

const tvRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/tv',
  validateSearch: validateBrowseSearch,
  component: function TVRoute() {
    const search = tvRoute.useSearch()
    return <LibraryBrowse key={browseKey(search)} type="tv" search={search} />
  },
})

const moviesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/movies',
  validateSearch: validateBrowseSearch,
  component: function MoviesRoute() {
    const search = moviesRoute.useSearch()
    return <LibraryBrowse key={browseKey(search)} type="movie" search={search} />
  },
})

// Settings: each tab is its own route. Wide screens show Setup & features to
// an admin on /settings itself, and Playback to anyone else; phones list the
// tabs there. /admin was its old address.
const adminRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin',
  beforeLoad: () => {
    throw redirect({ to: '/settings', replace: true })
  },
})
// Pages and tasks under a tab share the tab's
// component, which reads the rest of the address; one that names no page goes
// to the tab's hub.
function settingsSubpageGuard({ location }: { location: { pathname: string } }) {
  const to = settingsRedirect(location.pathname)
  if (to) throw redirect({ href: to, replace: true })
}
const settingsRoute = createRoute({ getParentRoute: () => rootRoute, path: '/settings', component: SettingsLayout })
// Settings itself opens on Setup & features for an admin, on Playback for anyone else.
const settingsIndexRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/', component: SettingsIndex })
const settingsFeaturesRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/features', component: FeaturesSettings })
const settingsFeaturesSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/features/$', beforeLoad: settingsSubpageGuard, component: FeaturesSettings })
const settingsPlaybackRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/playback', component: PlaybackSettings })
const settingsAccountRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/account', component: AccountSettings })
const settingsAccountSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/account/$', beforeLoad: settingsSubpageGuard, component: AccountSettings })
const settingsGeneralRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/general', component: GeneralSettings })
const settingsGeneralSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/general/$', beforeLoad: settingsSubpageGuard, component: GeneralSettings })
const settingsLiveTVRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/live-tv', component: LiveTVSettings })
const settingsLiveTVSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/live-tv/$', beforeLoad: settingsSubpageGuard, component: LiveTVSettings })
const settingsLibrariesRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/libraries', component: LibrariesSettings })
const settingsLibrariesSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/libraries/$', beforeLoad: settingsSubpageGuard, component: LibrariesSettings })
const settingsUsersRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/users', component: UsersSettings })
const settingsUsersSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/users/$', beforeLoad: settingsSubpageGuard, component: UsersSettings })
const settingsHistoryRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/history', component: HistorySettings })
const settingsHistorySubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/history/$', beforeLoad: settingsSubpageGuard, component: HistorySettings })
const settingsTranscodingRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/transcoding', component: TranscodingSettings })
const settingsTranscodingSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/transcoding/$', beforeLoad: settingsSubpageGuard, component: TranscodingSettings })
const settingsSubtitlesRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/subtitles', component: AudioSubtitlesSettings })
const settingsSubtitlesSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/subtitles/$', beforeLoad: settingsSubpageGuard, component: AudioSubtitlesSettings })
const settingsNotificationsRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/notifications', component: NotificationsSettings })
const settingsSignInRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/sign-in', beforeLoad: () => { throw redirect({ to: '/settings/security', replace: true }) } })
const settingsSecurityRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/security', component: SecuritySettings })
const settingsSecuritySubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/security/$', beforeLoad: settingsSubpageGuard, component: SecuritySettings })
const settingsBackupsRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/backups', component: BackupsSettings })
const settingsBackupsSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/backups/$', beforeLoad: settingsSubpageGuard, component: BackupsSettings })
const settingsIntegrationsRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/integrations', component: IntegrationsSettings })
const settingsIntegrationsSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/integrations/$', beforeLoad: settingsSubpageGuard, component: IntegrationsSettings })
const settingsPlexRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/plex', component: PlexSettings })
const settingsPlexSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/plex/$', beforeLoad: settingsSubpageGuard, component: PlexSettings })
const settingsRequestsRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/requests', component: MyRequestsSettings })
const settingsInboxRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/inbox', component: InboxSettings })
const settingsListsRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/lists', component: ListsSettings })
const settingsRatingsRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/ratings', component: RatingsSettings })
const settingsRatingsSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/ratings/$', beforeLoad: settingsSubpageGuard, component: RatingsSettings })
const settingsAboutRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/about', component: AboutSettings })
const settingsMyPlexRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/plex-sending', component: MyPlexSettings })
const settingsAiRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/ai', component: AiSettings })
const settingsAiSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/ai/$', beforeLoad: settingsSubpageGuard, component: AiSettings })
const settingsServerAiRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/server-ai', component: ServerAiSettings })
const settingsServerAiSubRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/server-ai/$', beforeLoad: settingsSubpageGuard, component: ServerAiSettings })
const settingsUnknownRoute = createRoute({ getParentRoute: () => settingsRoute, path: '/$', beforeLoad: settingsSubpageGuard })
const setupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/setup',
  validateSearch: validateSetupSearch,
  component: rendering(function SetupRoute() {
    return <Setup step={setupRoute.useSearch().step} />
  }, Setup),
})

const searchRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/search',
  // ask: the words were sent as a question (Ask the library), not searched in titles.
  validateSearch: (s: Record<string, unknown>): { q?: string; ask?: true } => ({
    q: typeof s.q === 'string' && s.q ? s.q : undefined,
    ask: s.ask === true || s.ask === 1 || s.ask === '1' || s.ask === 'true' ? true : undefined,
  }),
  component: function SearchRoute() {
    const { q, ask } = searchRoute.useSearch()
    return <Search q={q ?? ''} ask={!!ask} />
  },
})

// A list's See all page: every title in order, the missing ones dimmed. A
// watchlist's takes the type and sort it shows.
const listRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/lists/$listId',
  validateSearch: validateListSearch,
  loader: ({ context, params }) => void context.queryClient.prefetchQuery(mediaListQuery(Number(params.listId))),
  component: rendering(function ListRoute() {
    const { listId } = listRoute.useParams()
    return <ListPage key={listId} listId={Number(listId)} search={listRoute.useSearch()} />
  }, ListPage),
})

// The person's watchlists, from the account menu.
const watchlistsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/watchlists',
  component: WatchlistsPage,
})

// Make a list: from Add a row, or Settings › Lists for the household.
const newListRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/lists/new',
  validateSearch: validateNewListSearch,
  component: rendering(function NewListRoute() {
    const { screen, back } = newListRoute.useSearch()
    return <MakeListPage key={screen} screen={screen} back={back} />
  }, MakeListPage),
})
const editListRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/lists/$listId/edit',
  loader: ({ context, params }) => void context.queryClient.prefetchQuery(mediaListQuery(Number(params.listId))),
  component: rendering(function EditListRoute() {
    const { listId } = editListRoute.useParams()
    return <EditListPage key={listId} listId={Number(listId)} />
  }, EditListPage),
})

const libraryFilesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/libraries/$libraryId/files',
  component: rendering(function LibraryFilesRoute() {
    const { libraryId } = libraryFilesRoute.useParams()
    return <LibraryFiles libraryId={Number(libraryId)} />
  }, LibraryFiles),
})

const movieRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/movies/$movieId',
  loader: ({ context, params }) => void context.queryClient.prefetchQuery(movieQuery(Number(params.movieId))),
  component: function MovieRoute() {
    const { movieId } = movieRoute.useParams()
    return <Movie movieId={Number(movieId)} />
  },
})

// A person from a title's cast: their movies and shows in the library.
const personRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/people/$personId',
  loader: ({ context, params }) => void context.queryClient.prefetchQuery(personQuery(Number(params.personId))),
  component: rendering(function PersonRoute() {
    const { personId } = personRoute.useParams()
    return <PersonPage personId={Number(personId)} />
  }, PersonPage),
})

// A movie's YouTube trailer, full screen like the player.
// A trailer file plays in the player instead.
const trailerRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/movies/$movieId/trailer',
  loader: ({ context, params }) => void context.queryClient.prefetchQuery(movieQuery(Number(params.movieId))),
  component: rendering(function TrailerRoute() {
    const { movieId } = trailerRoute.useParams()
    return <TrailerPage key={movieId} movieId={Number(movieId)} />
  }, TrailerPage),
})

// The one show page: the show's, a season's and an
// episode's addresses draw the same page, and only the episode on top
// differs. Keyed by show, so another show starts afresh; within a show the
// page keeps its place as the address moves between episodes.
const showRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/shows/$showId',
  loader: ({ context, params }) => void context.queryClient.prefetchQuery(showQuery(Number(params.showId))),
  component: function ShowRoute() {
    const { showId } = showRoute.useParams()
    return <ShowPage key={showId} showId={Number(showId)} />
  },
})

// ?episode= (an episode opened in place, before episodes had pages) and
// ?at= (the episode a Home card outlined) go to the episode's address.
const seasonRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/shows/$showId/seasons/$number',
  validateSearch: validateSeasonSearch,
  beforeLoad: ({ params, search }) => {
    const to = episodeRedirect(params, search)
    if (to) throw redirect({ ...to, replace: true })
  },
  loader: ({ context, params }) => {
    void context.queryClient.prefetchQuery(showQuery(Number(params.showId)))
    void context.queryClient.prefetchQuery(seasonQuery(Number(params.showId), Number(params.number)))
  },
  component: function SeasonRoute() {
    const { showId, number } = seasonRoute.useParams()
    return <ShowPage key={showId} showId={Number(showId)} season={Number(number)} />
  },
})

// The show page with this episode on top.
const episodeRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/shows/$showId/seasons/$number/episodes/$episodeId',
  loader: ({ context, params }) => {
    void context.queryClient.prefetchQuery(showQuery(Number(params.showId)))
    void context.queryClient.prefetchQuery(seasonQuery(Number(params.showId), Number(params.number)))
  },
  component: function EpisodeRoute() {
    const { showId, number, episodeId } = episodeRoute.useParams()
    return <ShowPage key={showId} showId={Number(showId)} season={Number(number)} episodeId={Number(episodeId)} />
  },
})

// The guide and the whole picture share one layout, which owns the channel
// playing: moving between them keeps it, and leaving both stops it.
const liveLayoutRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'live',
  component: LiveTVLayout,
})
const liveTVRoute = createRoute({
  getParentRoute: () => liveLayoutRoute,
  path: '/live-tv',
  validateSearch: validateGuideSearch,
  // Preloaded, the guide's page never suspends the layout and the picture it keeps playing.
  component: rendering(function LiveTVRoute() {
    return <LiveTV open={liveTVRoute.useSearch()} />
  }, LiveTV),
})
const liveRecordingsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/live-tv/recordings',
  component: LiveRecordings,
})
const recordingPlayerRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/live-tv/recordings/$recordingId/watch',
  validateSearch: validatePlaySearch,
  component: rendering(function RecordingPlayerRoute() {
    const { recordingId } = recordingPlayerRoute.useParams()
    // Whoever was taken over may not be able to see Recordings: each link says where Back goes.
    const { start, title, back } = recordingPlayerRoute.useSearch()
    return <Player key={recordingId} fileId={0} recordingId={recordingId} start={start} title={title} back={back ?? '/live-tv'} />
  }, Player),
})
// The layout draws the picture for this address.
const livePlayerRoute = createRoute({
  getParentRoute: () => liveLayoutRoute,
  path: '/live-tv/watch/$channelId',
  component: () => null,
})

const playRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/play/$fileId',
  validateSearch: validatePlaySearch,
  component: rendering(function PlayRoute() {
    const { fileId } = playRoute.useParams()
    const { start, title, back, trailer, audio, subtitle } = playRoute.useSearch()
    // Keyed by file so moving to the next episode starts with fresh player state.
    return <Player key={fileId} fileId={Number(fileId)} start={start} title={title} back={back} trailer={trailer} audio={audio} subtitle={subtitle} />
  }, Player),
})

// Approving a pairing code; a TV's QR code and the phone apps open
// /link?code=..., and the apps add &from=app for their own sign-in.
const linkRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/link',
  validateSearch: linkSearch,
  component: rendering(function LinkRoute() {
    const { code, from } = linkRoute.useSearch()
    return <LinkDevice key={code ?? ''} code={code} from={from} />
  }, LinkDevice),
})

// The link an admin sends someone they added. Layout draws it on its own, signed in or not.
const connectRoute = createRoute({ getParentRoute: () => rootRoute, path: CONNECT_PATH, component: ConnectPage })

// Activity: each tab is its own route, with its filters in the URL.
const activityRoute = createRoute({ getParentRoute: () => rootRoute, path: '/activity', component: ActivityLayout })
const nowPlayingRoute = createRoute({ getParentRoute: () => activityRoute, path: '/', component: NowPlaying })
const historyRoute = createRoute({
  getParentRoute: () => activityRoute,
  path: '/history',
  validateSearch: validateHistorySearch,
  component: rendering(function HistoryRoute() {
    return <History search={historyRoute.useSearch()} />
  }, History),
})
const plexHistoryRoute = createRoute({
  getParentRoute: () => activityRoute,
  path: '/plex-history',
  validateSearch: validatePlexSearch,
  component: rendering(function PlexHistoryRoute() {
    return <PlexHistory search={plexHistoryRoute.useSearch()} />
  }, PlexHistory),
})
const statsRoute = createRoute({
  getParentRoute: () => activityRoute,
  path: '/stats',
  validateSearch: validateStatsSearch,
  component: rendering(function StatsRoute() {
    return <Stats search={statsRoute.useSearch()} />
  }, Stats),
})
// One of the library's titles, a page inside Stats. Its address keeps the list it was opened from.
const activityTitleRoute = createRoute({
  getParentRoute: () => activityRoute,
  path: '/stats/titles/$kind/$id',
  validateSearch: validateStatsSearch,
  component: rendering(function ActivityTitleRoute() {
    const { kind, id } = activityTitleRoute.useParams()
    return <Title key={`${kind}/${id}`} kind={titleKind(kind)} id={positive(id)} search={activityTitleRoute.useSearch()} />
  }, Title),
})
const activityUsersRoute = createRoute({ getParentRoute: () => activityRoute, path: '/users', component: People })
const activityDevicesRoute = createRoute({ getParentRoute: () => activityRoute, path: '/devices', component: Devices })
const activityDownloadsRoute = createRoute({
  getParentRoute: () => activityRoute,
  path: '/downloads',
  validateSearch: validatePersonSearch,
  component: rendering(function ActivityDownloadsRoute() {
    return <Downloads search={activityDownloadsRoute.useSearch()} />
  }, Downloads),
})
const activityLogRoute = createRoute({
  getParentRoute: () => activityRoute,
  path: '/log',
  validateSearch: validateLogSearch,
  component: rendering(function ActivityLogRoute() {
    return <Log search={activityLogRoute.useSearch()} />
  }, Log),
})
// One viewing, a page inside History; with one of its sittings after it, that sitting's log lines are open.
const viewingRoute = createRoute({
  getParentRoute: () => activityRoute,
  path: '/history/$groupId',
  component: rendering(function ViewingRoute() {
    const { groupId } = viewingRoute.useParams()
    return <Viewing key={groupId} groupId={positive(groupId)} />
  }, Viewing),
})
const viewingLogRoute = createRoute({
  getParentRoute: () => activityRoute,
  path: '/history/$groupId/$playId',
  component: rendering(function ViewingLogRoute() {
    const { groupId, playId } = viewingLogRoute.useParams()
    return <Viewing key={`${groupId}/${playId}`} groupId={positive(groupId)} playId={positive(playId)} />
  }, Viewing),
})
const activityUserRoute = createRoute({
  getParentRoute: () => activityRoute,
  path: '/users/$userId',
  component: rendering(function ActivityUserRoute() {
    const { userId } = activityUserRoute.useParams()
    return <Person key={userId} userId={positive(userId)} />
  }, Person),
})
const activityDeviceRoute = createRoute({
  getParentRoute: () => activityRoute,
  path: '/devices/$deviceId',
  component: rendering(function ActivityDeviceRoute() {
    const { deviceId } = activityDeviceRoute.useParams()
    return <Device key={deviceId} deviceId={positive(deviceId)} />
  }, Device),
})

const routeTree = rootRoute.addChildren([
  indexRoute,
  tvRoute,
  moviesRoute,
  adminRoute,
  settingsRoute.addChildren([
    settingsIndexRoute,
    settingsFeaturesRoute,
    settingsFeaturesSubRoute,
    settingsPlaybackRoute,
    settingsAccountRoute,
    settingsGeneralRoute,
    settingsLibrariesRoute,
    settingsLiveTVRoute,
    settingsUsersRoute,
    settingsIntegrationsRoute,
    settingsPlexRoute,
    settingsRequestsRoute,
    settingsInboxRoute,
    settingsListsRoute,
    settingsRatingsRoute,
    settingsRatingsSubRoute,
    settingsAboutRoute,
    settingsMyPlexRoute,
    settingsAiRoute,
    settingsAiSubRoute,
    settingsServerAiRoute,
    settingsServerAiSubRoute,
    settingsHistoryRoute,
    settingsHistorySubRoute,
    settingsTranscodingRoute,
    settingsSubtitlesRoute,
    settingsSignInRoute,
    settingsSecurityRoute,
    settingsBackupsRoute,
    settingsAccountSubRoute,
    settingsGeneralSubRoute,
    settingsLiveTVSubRoute,
    settingsLibrariesSubRoute,
    settingsUsersSubRoute,
    settingsTranscodingSubRoute,
    settingsSubtitlesSubRoute,
    settingsNotificationsRoute,
    settingsSecuritySubRoute,
    settingsBackupsSubRoute,
    settingsIntegrationsSubRoute,
    settingsPlexSubRoute,
    settingsUnknownRoute,
  ]),
  setupRoute,
  searchRoute,
  listRoute,
  watchlistsRoute,
  newListRoute,
  editListRoute,
  libraryFilesRoute,
  movieRoute,
  personRoute,
  trailerRoute,
  showRoute,
  seasonRoute,
  episodeRoute,
  playRoute,
  liveLayoutRoute.addChildren([liveTVRoute, livePlayerRoute]),
  liveRecordingsRoute,
  recordingPlayerRoute,
  linkRoute,
  connectRoute,
  activityRoute.addChildren([nowPlayingRoute, historyRoute, viewingRoute, viewingLogRoute, plexHistoryRoute, statsRoute, activityTitleRoute, activityUsersRoute, activityUserRoute, activityDevicesRoute, activityDeviceRoute, activityDownloadsRoute, activityLogRoute]),
])

// The query cache decides what is fresh, so the router runs loaders on
// every preload rather than keeping its own copy (TanStack's advice when
// the two are used together). main.tsx provides the query client.
export const router = createRouter({
  routeTree,
  context: { queryClient: undefined! },
  defaultPreload: 'intent',
  defaultPreloadStaleTime: 0,
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
  /** Carried to the page a navigation lands on: the show page says which episode of the season was just deleted, and which one it shows instead. */
  interface HistoryState {
    deleted?: { title: string; season: number; which?: 'next' | 'previous' }
    /** Live TV: the view this one was opened from, so its way back is the browser's Back. */
    liveFrom?: 'guide' | 'picture'
    /** The sign-in card: the name to fill in, from the link someone was sent. */
    signInAs?: string
  }
}
