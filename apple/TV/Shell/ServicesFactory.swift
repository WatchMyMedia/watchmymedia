import Foundation
import WMMData
#if DEBUG
import WMMFakes
#endif
import WMMModel
import WMMPlayback

/// Builds the services the Apple TV app runs on, as the iPhone app's
/// factory does: `-fakes` runs on the mockups' library with no server (any
/// name, password `password`; pairing signs in by itself after a few
/// seconds), `-fakesSignedOut` starts at sign-in and `-fakesNoServer` at
/// Connect to your server, with servers used before; `-fakesFirstLaunch` at
/// the same with none, as on a new Apple TV. `-fakesLookedBefore` is an
/// Apple TV that has looked on its network, so servers show by themselves;
/// `-fakesNoServersFound` leaves nothing to find, `-localNetworkDenied` is
/// local network access refused, and `-fakesSlowConnect` makes connecting
/// take a few seconds. `-fakesLiveTV` and `-fakesLiveGuide` (with its
/// `-fakesLiveGuideStale`, `-fakesLiveGuideTMDB` and
/// `-fakesLiveGuideNoPictures`) as on iPhone.
/// `-fakesAudioLanguages` makes the server take audio languages (API level
/// 21); followed by a list ("es,en") the person has saved those, with
/// subtitles for foreign audio, as the server sets them. `-fakesRows` puts
/// the server at API level 22, with arranged rows and lists.
/// `-fakesFollows` puts it at API level 29: the bell on a show's page,
/// Settings › Notifications' list and Home's New from shows you follow.
/// `-fakesDialogue` puts it at API level 35: Boost dialogue and Reduce loud
/// sounds, Subtitle size, and subtitle timing in the player.
/// `-fakesNextUp` puts it at API level 40: Continue watching offers the
/// next episode of two shows, one of them new.
/// `-fakesRowFormats` puts it at API level 41: each row of titles shows
/// posters or wide cards as chosen in Edit rows, and Home's titles lead with
/// what the row holds ("Movies · Recently added").
/// `-fakesRatings` gives some titles review scores as a server with ratings
/// on sends them (API level 43, ``FakeRatings``): a line of them under a
/// movie's or show's facts, and the lead score on iPad Home's panels.
/// `-fakesMissingBackdrops <n>` takes the backdrop from the nth card (3 by
/// default) of each row of titles, leaving a poster drawn in code, and every
/// picture from the card two after it.
/// `-fakesHome pick` leaves nothing in progress, so Home opens on the first
/// row there is; `-fakesHome long` gives the title in progress a long name;
/// `-fakesHome loading` keeps Home loading.
/// `-fakesRedesign` puts it at API level 34: the cast as people who open
/// their titles, a card's counts, the library's totals and rating filter,
/// and Remove from Continue watching (`-fakesServers` does too).
/// `-fakesRelated` puts it at API level 30: movie
/// and show pages end in their collection and More like this.
/// `-fakesProfiles` gives the Apple TV profiles (`FakeProfilesRepository`):
/// with `-fakesNoServer`, a profile's first open; `-fakesProfileSwitched`
/// greets the account as after a switch; `-fakesProfilesCabinDown` leaves
/// Cabin server not answering.
/// `-fakesServers` signs Sam in to three servers: Living room server (in
/// use), Cabin server, with a small library of its own, and Den server,
/// which doesn't answer. `-fakesSlowServer` makes Cabin server take a few
/// seconds to answer a search from another server. `-fakesLateContinue`
/// holds Cabin server's Continue watching back until a UI test posts
/// ``LateContinue/name``.
@MainActor
enum ServicesFactory {
    static func make(arguments: [String]) -> AppServices {
        #if DEBUG
        if let services = fakes(arguments) { return services }
        #endif
        let data = DataServices.live()
        let profile = DeviceProfileProvider(tv: true)
        let playback = PlaybackEngine(
            gateway: APIPlaybackGateway(api: { try data.api() }, apiLevel: { data.apiLevel }),
            preferences: data.preferences,
            client: { data.client },
            // Asks for the output's audio channels at every request.
            profile: profile,
            library: data.library,
            // Now Playing's picture. No `servers`: the AirPlay restart is the sender's, never the TV's.
            images: data.images,
            viewerIsAdmin: { data.auth.user?.isAdmin == true },
            qualityCap: { data.qualityCap }
        )
        let services = data.makeAppServices(playback: playback, livePlayback: LivePlaybackEngine(repository: data.liveTV, profile: profile, userAgent: APIPlaybackGateway.userAgent))
        // Another server signed in to, for one card: a title opened in place, a copy played from there.
        services.makeScoped = { serverID in
            let library = data.library(serverID: serverID)
            let playback = PlaybackEngine(
                gateway: APIPlaybackGateway(api: { try data.api(serverID: serverID) }, apiLevel: { data.apiLevel(serverID: serverID) }),
                preferences: data.preferences, client: { data.client }, profile: profile, library: library, images: data.images,
                qualityCap: { data.qualityCap(serverID: serverID) }
            )
            return data.makeScopedServices(serverID: serverID, library: library, playback: playback)
        }
        return services
    }

    #if DEBUG
    /// The fakes, when the arguments ask for them. Debug builds only:
    /// a Release build ignores `-fakes…` and doesn't link WMMFakes.
    private static func fakes(_ arguments: [String]) -> AppServices? {
        let member = arguments.contains("-fakesMember")
        let firstLaunch = arguments.contains("-fakesFirstLaunch"), noServer = firstLaunch || arguments.contains("-fakesNoServer")
        guard arguments.contains("-fakes") || member || arguments.contains("-fakesSignedOut") || noServer else { return nil }
        let services = AppServices.fake(
            signedIn: !arguments.contains("-fakesSignedOut") && !noServer,
            chosen: !noServer,
            client: .fakeAppleTV,
            admin: !member,
            seerr: arguments.contains("-fakesSeerr"),
            seerrLinked: !arguments.contains("-fakesSeerrUnlinked"),
            liveTV: arguments.contains("-fakesLiveTV") || arguments.contains("-fakesLiveAutomatic"),
            liveGuide: FakeLiveGuide.from(arguments),
            apiLevel: arguments.contains("-fakesLiveAutomatic") ? liveAutomaticAPILevel : arguments.contains("-fakesAudioLanguages") ? audioPreferencesAPILevel : arguments.contains("-fakesLiveRecordings") ? liveRecordingAPILevel : arguments.contains("-fakesSubtitlePreferences") ? subtitlePreferencesAPILevel : nil,
            recordings: arguments.contains("-fakesLiveRecordings"),
            liveAutomatic: arguments.contains("-fakesLiveAutomatic"),
            rows: arguments.contains("-fakesRows"),
            follows: arguments.contains("-fakesFollows"),
            related: arguments.contains("-fakesRelated"),
            watchlists: arguments.contains("-fakesWatchlists"),
            several: arguments.contains("-fakesServers"),
            redesign: arguments.contains("-fakesRedesign") || arguments.contains("-fakesServers"),
            dialogue: arguments.contains("-fakesDialogue"),
            nextUp: arguments.contains("-fakesNextUp"),
            rowFormats: arguments.contains("-fakesRowFormats")
        )
        if let i = arguments.firstIndex(of: "-fakesMissingBackdrops") {
            let place = arguments.indices.contains(i + 1) ? Int(arguments[i + 1]) : nil
            (services.rows as? FakeRowsRepository)?.missingBackdrop = place ?? 3
        }
        (services.library as? FakeLibraryRepository)?.firstRun = FakeFirstRunState.from(arguments)
        // The server in use doesn't answer at all: Home's Can't reach.
        if arguments.contains("-fakesUnreachable") { (services.library as? FakeLibraryRepository)?.offline = true }
        (services.library as? FakeLibraryRepository)?.homeShape = FakeHomeShape.from(arguments)
        if arguments.contains("-fakesSlowServer") {
            (services.library as? FakeLibraryRepository)?.otherServerDelay = .milliseconds(2500)
            // Den server doesn't answer within the time a server is given: screens say they are still asking, then that it didn't.
            (services.library as? FakeLibraryRepository)?.denWaits = .seconds(6)
        }
        if arguments.contains("-fakesLateContinue"), let library = services.library as? FakeLibraryRepository {
            library.holdsCabinsContinue = true
            LateContinue.listen { library.releaseCabinsContinue() }
        }
        if let servers = services.servers as? FakeServerRepository {
            if firstLaunch { servers.forgetEverything() }
            if arguments.contains("-fakesSlowConnect") { servers.connectWaits = .seconds(6) }
            servers.lookedOnNetwork = arguments.contains("-fakesLookedBefore")
            servers.findsServers = !arguments.contains("-fakesNoServersFound")
            servers.localNetworkDenied = arguments.contains("-localNetworkDenied")
        }
        // An Apple TV's profiles: Sam, Robin and Juniper on Living room server and Sam on Cabin server,
        // signed in by the box's other profiles. With -fakesNoServer, this profile's first open.
        if arguments.contains("-fakesProfiles"), let servers = services.servers as? FakeServerRepository {
            let profiles = FakeProfilesRepository(servers: servers, switched: arguments.contains("-fakesProfileSwitched"))
            profiles.cabinDown = arguments.contains("-fakesProfilesCabinDown")
            services.profiles = profiles
        }
        if arguments.contains("-fakesOneWatchlist") { (services.watchlists as? FakeWatchlistsRepository)?.keepOnlyFirst() }
        if let i = arguments.firstIndex(of: "-fakesAudioLanguages"), arguments.indices.contains(i + 1), !arguments[i + 1].hasPrefix("-") {
            (services.preferences as? FakePreferencesRepository)?.seedLanguages(arguments[i + 1].split(separator: ",").map(String.init))
        }
        return services
    }
    #endif
}

#if DEBUG
/// How a UI test lets Cabin server's Continue watching arrive on the fakes
/// (`-fakesLateContinue`): it posts a Darwin notification, which reaches
/// the app without a press or a focus move, at the moment the test chooses
/// (`TVUITests/HomeScreensTests.swift`).
@MainActor
enum LateContinue {
    /// The notification's name; the UI tests post the same string.
    static let name = "media.watchmy.client.fakes.lateContinue"
    private static var release: (@MainActor () -> Void)?

    static func listen(_ release: @escaping @MainActor () -> Void) {
        self.release = release
        CFNotificationCenterAddObserver(CFNotificationCenterGetDarwinNotifyCenter(), nil, { _, _, _, _, _ in
            Task { @MainActor in LateContinue.release?() }
        }, name as CFString, nil, .deliverImmediately)
    }
}
#endif
