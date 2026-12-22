import Foundation
import UIKit
import WMMData
import WMMDownloads
#if DEBUG
import WMMFakes
#endif
import WMMModel
import WMMPlayback

/// Builds the services the app runs on. `-fakes` runs on the mockups'
/// library with no server (any name, password `password`), as Sam’s iPhone or,
/// on an iPad, Sam’s iPad; `-fakesSignedOut` starts at sign-in and
/// `-fakesNoServer` at Connect to your server. `-fakesMember` signs in as Alex, a
/// member whose requests wait for an admin. `-fakesLiveTV` adds Live TV's
/// channels without listings; `-fakesLiveGuide` adds them with the guide
/// boards' listings, and `-fakesLiveGuideStale`, `-fakesLiveGuideTMDB` and
/// `-fakesLiveGuideNoPictures` pick the boards' Tweaks. `-fakesTrailerKeys a,b`
/// gives the fake movies those YouTube trailers. The fakes' downloads
/// are `FakeDownloadRepository`'s: one movie downloaded, one episode coming
/// and one removed from the server.
/// `-fakesAudioLanguages` makes the server take audio languages (API level
/// 21); followed by a list ("es,en") the person has saved those, with
/// subtitles for foreign audio, as the server sets them. `-fakesRows` puts
/// the server at API level 22: Home and the library screens come arranged,
/// with list rows and list pages. `-fakesFollows` puts it at
/// API level 29: Notify me on a show's page, Settings › Notifications with
/// three shows followed and one that left the library, Home's New from shows
/// you follow, and a second new-episode check that finds two shows' arrivals.
/// `-fakesManyNewEpisodes` makes it seven shows.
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
/// `-fakesPasskeys` puts it at API level 36, reached at
/// https://media.example.com where someone has a passkey: sign-in offers
/// Sign in with a passkey, and Account & devices has its Passkeys row;
/// `-fakesPasskeys http` keeps its http address, where the row says why it
/// can't be used. `-fakesPairingHolds` leaves a pairing code waiting rather
/// than approving it after a few seconds, for a screenshot of the code.
/// `-fakesRedesign` puts it at API level 34: the cast as people who open
/// their titles, a card's counts, the library's totals and rating filter,
/// and Remove from Continue watching (`-fakesServers` does too).
/// `-fakesRelated` puts it at API level 30: movie and show pages end in their
/// collection and More like this. `-fakesServers` signs Sam in on three
/// servers: Living room server (in use), Cabin server, with a small library
/// of its own, and Den server, which doesn't answer; `-fakesSlowServer`
/// makes Cabin server take a few seconds to answer a search from another server.
@MainActor
enum ServicesFactory {
    static func make(arguments: [String]) -> AppServices {
        #if DEBUG
        if let services = fakes(arguments) { return services }
        #endif
        let data = DataServices.live()
        // A sign-in that ends takes with it what the in-app Safari kept of the server's pages.
        data.onSignInEnded { InAppSafari.forgetWebsiteData() }
        let profile = DeviceProfileProvider()
        let device = UIDevice.current.userInterfaceIdiom == .pad ? "iPad" : "iPhone"
        // Downloads: made at launch so the background sessions reconnect.
        let downloads = DownloadServices.live(
            gateway: data.offline, online: APIPlaybackGateway(api: { try data.api() }, apiLevel: { data.apiLevel }),
            client: { data.client }, profile: { profile.current() }, deviceKind: device
        )
        let playback = PlaybackEngine(
            gateway: downloads.playback,
            preferences: data.preferences,
            client: { data.client },
            profile: profile,
            library: data.library,
            images: data.images,
            servers: data.servers,
            viewerIsAdmin: { data.auth.user?.isAdmin == true },
            qualityCap: { data.qualityCap }
        )
        let services = data.makeAppServices(
            playback: playback, livePlayback: LivePlaybackEngine(repository: data.liveTV, profile: profile, userAgent: APIPlaybackGateway.userAgent), downloads: downloads.repository
        )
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
            client: UIDevice.current.userInterfaceIdiom == .pad ? .fakePad : .fakePhone,
            admin: !member,
            seerr: arguments.contains("-fakesSeerr"),
            seerrLinked: !arguments.contains("-fakesSeerrUnlinked"),
            liveTV: arguments.contains("-fakesLiveTV") || arguments.contains("-fakesLiveAutomatic"),
            liveGuide: FakeLiveGuide.from(arguments),
            downloads: true,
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
        if arguments.contains("-fakesSlowServer") {
            (services.library as? FakeLibraryRepository)?.otherServerDelay = .milliseconds(2500)
            // Den server doesn't answer within the time a server is given: screens say they are still asking, then that it didn't.
            (services.library as? FakeLibraryRepository)?.denWaits = .seconds(6)
        }
        (services.library as? FakeLibraryRepository)?.firstRun = FakeFirstRunState.from(arguments)
        if let i = arguments.firstIndex(of: "-fakesPasskeys") {
            let http = arguments.indices.contains(i + 1) && arguments[i + 1] == "http"
            (services.servers as? FakeServerRepository)?.offerPasskeys(atHTTPS: !http)
        }
        if let servers = services.servers as? FakeServerRepository {
            if firstLaunch { servers.forgetEverything() }
            if arguments.contains("-fakesSlowConnect") { servers.connectWaits = .seconds(6) }
            servers.lookedOnNetwork = arguments.contains("-fakesLookedBefore")
            servers.findsServers = !arguments.contains("-fakesNoServersFound")
            servers.localNetworkDenied = arguments.contains("-localNetworkDenied")
        }
        if arguments.contains("-fakesPairingHolds") { (services.auth as? FakeAuthRepository)?.pairingApproval = .seconds(3600) }
        if let i = arguments.firstIndex(of: "-fakesAudioLanguages"), arguments.indices.contains(i + 1), !arguments[i + 1].hasPrefix("-") {
            (services.preferences as? FakePreferencesRepository)?.seedLanguages(arguments[i + 1].split(separator: ",").map(String.init))
        }
        (services.library as? FakeLibraryRepository)?.offline = arguments.contains("-fakesOffline")
        (services.rows as? FakeRowsRepository)?.twoMovieLibraries = arguments.contains("-fakesTwoMovieLibraries")
        (services.follows as? FakeFollowsRepository)?.manyShows = arguments.contains("-fakesManyNewEpisodes")
        if arguments.contains("-fakesOneWatchlist") { (services.watchlists as? FakeWatchlistsRepository)?.keepOnlyFirst() }
        if let i = arguments.firstIndex(of: "-fakesTrailerKeys"), arguments.indices.contains(i + 1) {
            (services.library as? FakeLibraryRepository)?.trailerKeys = arguments[i + 1].split(separator: ",").map(String.init)
        }
        return services
    }
    #endif
}
