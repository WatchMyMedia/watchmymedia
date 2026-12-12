import Foundation
import Testing
@testable import WMMFeatures
import WMMModel

/// Search settings' index on iPhone and iPad: made from the root, so it
/// finds only what the root and its pages show this person on this server,
/// and what each match opens.
@Suite struct SettingsIndexTests {
    private let gb: Int64 = 1_073_741_824

    private func server(level: Int = ServerFeatures.Level.ai) -> Server {
        Server(id: "s", name: "Living room server", baseURL: URL(string: "https://home.example.net")!, version: "2.5.1", apiLevel: level)
    }

    /// Everything on: an admin on a new server, with downloads, reminders, follows, passkeys and their own AI key.
    private func admin(level: Int = ServerFeatures.Level.ai) -> SettingsHubFacts {
        SettingsHubFacts(
            user: sam, server: server(level: level), device: "iPhone", appVersion: "2.5.1",
            followsAvailable: true, rowsAvailable: true,
            requests: RequestOptions(movies: true, shows: true, manage: true, inbox: 3, inboxAllowed: true),
            downloadsEnabled: true, downloadCount: 7, downloadBytes: 66 * gb,
            remindersAvailable: true, passkeysShown: true, serverSettingsShown: true,
            ai: AIStatus(state: .own, features: AIFeature.allCases.map { AIFeatureStatus(feature: $0.rawValue, available: true) })
        )
    }

    private func member() -> SettingsHubFacts {
        var f = admin()
        f.user = User(id: 2, name: "Robin", isAdmin: false)
        f.requests = RequestOptions(movies: true, shows: true, manage: false, inbox: 0, inboxAllowed: false)
        f.serverSettingsShown = false
        return f
    }

    private func ids(_ index: SettingsIndex) -> [String] { index.groups.flatMap(\.entries).map(\.id) }

    @Test func everyRootRowIsAGroupInTheRootsOrder() {
        for facts in [admin(), member(), admin(level: ServerFeatures.Level.subtitlePreferences)] {
            let index = settingsIndex(facts)
            #expect(index.groups.map(\.row) == settingsHub(facts).flatMap(\.rows))
        }
        #expect(settingsIndex(admin()).groups.map(\.heading) == ["You", "You", "You", "You", "You", "You", "You", "This iPhone", "Server", "Server", "About"])
    }

    @Test func everyAnchorIsInTheIndexOnceAndNothingElseIs() {
        let all = ids(settingsIndex(admin()))
        #expect(Set(all) == Set(SettingsAnchor.all.map(\.rawValue)), "every anchor a page marks is found, and only those")
        #expect(Set(all).count == all.count, "ids are unique")
        for entry in settingsIndex(admin()).groups.flatMap(\.entries) {
            #expect(settingsIndex(admin()).group(entry.destination.rawValue) != nil, "\(entry.id) opens a page the root has")
        }
    }

    @Test func aMemberFindsNoServerSettingsNorTheInboxNorEveryonesDevices() {
        let index = settingsIndex(member())
        #expect(!ids(index).contains(SettingsAnchor.serverSettings.rawValue))
        #expect(!ids(index).contains(SettingsAnchor.everyonesDevices.rawValue))
        #expect(index.group(SettingsDestination.inbox.rawValue) == nil)
        #expect(index.search("libraries").count == 0)
        #expect(settingsIndex(admin()).search("libraries").count == 1)
    }

    @Test func anOlderServersIndexHasNoneOfWhatItLacks() {
        // Level 21: audio languages, but no follows, rows, sound settings, Subtitle size or passkeys.
        var older = admin(level: ServerFeatures.Level.audioLanguages)
        older.followsAvailable = false
        older.rowsAvailable = false
        older.passkeysShown = false
        let index = settingsIndex(older)
        for gone in [SettingsAnchor.sound(.dialogueBoost), .sound(.reduceLoudSounds), .subtitleSize, .passkeys, .newEpisodes] {
            #expect(!ids(index).contains(gone.rawValue), "\(gone.rawValue)")
        }
        #expect(index.group(SettingsDestination.notifications.rawValue) == nil)
        #expect(index.group(SettingsDestination.homeRows.rawValue) == nil)
        #expect(ids(index).contains(SettingsAnchor.audioLanguages.rawValue))
        // Below audio languages the group is Subtitles, with no Audio languages.
        let subtitlesOnly = settingsIndex(admin(level: ServerFeatures.Level.subtitlePreferences))
        #expect(subtitlesOnly.group(SettingsDestination.languages.rawValue)?.row.title == "Subtitles")
        #expect(!ids(subtitlesOnly).contains(SettingsAnchor.audioLanguages.rawValue))
        // Before subtitle preferences there is no group at all.
        #expect(settingsIndex(admin(level: ServerFeatures.Level.subtitlePreferences - 1)).group(SettingsDestination.languages.rawValue) == nil)
    }

    @Test func remindersDownloadsAndRemoveAllFollowWhatThePagesDraw() {
        var f = admin()
        f.remindersAvailable = false
        f.downloadCount = 0
        let index = settingsIndex(f)
        #expect(!ids(index).contains(SettingsAnchor.remindMe.rawValue))
        #expect(!ids(index).contains(SettingsAnchor.removeAllDownloads.rawValue), "Remove all downloads shows only with downloads")
        #expect(ids(index).contains(SettingsAnchor.wifiOnly.rawValue))
        f.downloadsEnabled = false
        #expect(settingsIndex(f).group(SettingsDestination.downloads.rawValue) == nil)
    }

    @Test func aPageThatSaysWhyItIsntOfferedHoldsNoSettings() {
        // The root shows Downloads on a server too old for them; its page says so, with no settings to open at.
        var f = admin(level: ServerFeatures.Level.offline - 1)
        f.followsAvailable = false
        f.rowsAvailable = false
        let index = settingsIndex(f)
        #expect(index.group(SettingsDestination.downloads.rawValue)?.entries == [])
        #expect(index.matches("wifi", serverSettingsOpen: true).count == 0)
        #expect(index.matches("downloads", serverSettingsOpen: true).groups.map(\.row.title) == ["Downloads"], "the row itself is still found")
    }

    @Test func subFindsTheSubtitleSettingsUnderTheirGroupInThePagesOrder() {
        let found = settingsIndex(admin()).matches("sub", serverSettingsOpen: true)
        #expect(found.groups.map(\.row.title) == ["Audio & subtitles"])
        #expect(found.groups.first?.matched == true)
        #expect(found.groups.first?.settings.map(\.entry.name) == ["Starting subtitles", "Subtitle languages", "Subtitle size", "Automatic download"])
        // Its name doesn't hold the word, so the heading that does is its second line.
        #expect(found.groups.first?.settings.last?.line == MarkedText(text: "Online subtitles", marks: [7..<10]))
        #expect(found.count == 5)
        #expect(SettingsSearchWords.count(found.count) == "5 results")
    }

    @Test func downFindsSettingsInSeveralGroups() {
        let found = settingsIndex(admin()).matches("down", serverSettingsOpen: true)
        #expect(found.groups.map(\.row.title) == ["Audio & subtitles", "Downloads"])
        #expect(found.groups[0].settings.map(\.entry.name) == ["Automatic download"])
        #expect(found.groups[0].matched == false)
        #expect(found.groups[1].matched == true)
        #expect(found.groups[1].settings.map(\.entry.name) == ["Quality", "Wi-Fi only", "Remove all downloads"])
        #expect(found.groups[1].settings.first?.line == MarkedText(text: "Download settings", marks: [0..<4]))
        #expect(found.groups[1].settings.first?.target == .setting(.downloads, .downloadQuality))
    }

    @Test func aWebTabsNameFindsServerSettingsWhichOpenAtThatTab() throws {
        let found = settingsIndex(admin()).matches("libraries", serverSettingsOpen: true)
        let match = try #require(found.groups.first?.settings.first)
        #expect(found.groups.map(\.row.title) == ["Server"])
        #expect(match.entry.name == "Open Server settings")
        #expect(match.line == MarkedText(text: "Libraries is in the web app", marks: [0..<9]))
        #expect(match.opensWebApp)
        let tab = try #require({ if case .webSettings(let tab) = match.target { tab } else { nil } }())
        #expect(serverSettingsURL(server(), tab: tab).absoluteString == "https://home.example.net/settings/libraries")
        // Two words: Live TV.
        let live = settingsIndex(admin()).matches("live tv", serverSettingsOpen: true).groups
        #expect(live.map(\.row.title) == ["Playback", "Server"], "Live TV reminders on Playback, and the web's Live TV")
        #expect(live.last?.settings.first?.target == .webSettings(tab: WebSettingsTab(name: "Live TV", path: "live-tv")))
        // Found by its own name, it opens the web app's Settings.
        let own = settingsIndex(admin()).matches("server settings", serverSettingsOpen: true).groups.last?.settings.first
        #expect(own?.target == .webSettings(tab: nil))
        #expect(serverSettingsURL(server(), tab: nil).absoluteString == "https://home.example.net/settings")
        // Kept out from here: the Server page, at the row that says why.
        let kept = settingsIndex(admin()).matches("libraries", serverSettingsOpen: false).groups.first?.settings.first
        #expect(kept?.target == .setting(.server, .serverSettings))
        #expect(kept?.line == MarkedText(text: "Libraries", marks: [0..<9]))
        #expect(kept?.opensWebApp == false)
    }

    /// Someone whose Live TV is withheld (their own Live TV an admin turned
    /// off, or the household's setting) finds no Live TV setting: Settings'
    /// reminders follow Live TV's extras (`extras.available`), which aren't
    /// offered to them.
    @Test func someoneWithoutLiveTVFindsNoLiveTVSetting() {
        func facts(_ capabilities: LiveTVCapabilities) -> SettingsHubFacts {
            var f = member()
            f.remindersAvailable = capabilities.extrasAvailable
            return f
        }
        let withheld = LiveTVCapabilities(enabled: true, allowed: false, playback: true, guide: true, extras: true)
        #expect(withheld.withheld)
        let index = settingsIndex(facts(withheld))
        for typed in ["live tv", "live", "reminders", "remind me"] {
            #expect(index.matches(typed, serverSettingsOpen: false).count == 0, "\(typed)")
        }
        #expect(!ids(index).contains(SettingsAnchor.remindMe.rawValue))
        let allowed = settingsIndex(facts(LiveTVCapabilities(enabled: true, allowed: true, playback: true, guide: true, extras: true)))
        #expect(allowed.matches("live tv", serverSettingsOpen: false).groups.map(\.row.title) == ["Playback"])
    }

    @Test func otherWordsFindWhatTheAppCallsSomethingElse() {
        let index = settingsIndex(admin())
        func names(_ typed: String) -> [String] { index.matches(typed, serverSettingsOpen: true).groups.flatMap(\.settings).map(\.entry.name) }
        #expect(names("4k") == ["Quality"])
        #expect(names("captions") == ["Starting subtitles", "Subtitle languages", "Subtitle size"])
        #expect(names("binge") == ["Play the next episode by itself"])
        #expect(names("wifi") == ["Wi-Fi only"])
        #expect(names("logout") == ["Signed-in devices", "Sign out of this iPhone"])
        #expect(names("rename") == ["Name"])
        #expect(names("qr") == ["Link a TV"])
        #expect(names("night") == ["Boost dialogue", "Reduce loud sounds", "Tonight"], "late-night listening, and AI's Tonight by its name")
        #expect(index.matches("version", serverSettingsOpen: true).groups.map(\.row.title) == ["About WatchMyMedia"])
        #expect(index.matches("parental", serverSettingsOpen: true).count == 0)
    }

    @Test func aiIsFoundOnlyWhileTheFeaturesAreOnForTheServer() {
        let on = settingsIndex(admin())
        #expect(on.group(SettingsDestination.ai.rawValue)?.row.value == "Your key")
        #expect(on.search("anthropic").count >= 1)
        #expect(ids(on).contains(SettingsAnchor.aiFeature(.tonight).rawValue))
        // Off for the server, or a server older than AI: no row, nothing found.
        var off = admin()
        off.ai = .off
        #expect(settingsIndex(off).group(SettingsDestination.ai.rawValue) == nil)
        #expect(settingsIndex(off).search("anthropic").count == 0)
        var older = admin(level: ServerFeatures.Level.liveChange)
        older.ai = admin().ai
        #expect(settingsIndex(older).group(SettingsDestination.ai.rawValue) == nil)
        // A key of the person's own: Change model beside it; the server's key has none.
        #expect(on.search("change model").groups.flatMap(\.items).first?.id == SettingsAnchor.aiModel.rawValue)
        var server = admin()
        server.ai = AIStatus(state: .server, features: admin().ai.features)
        #expect(!ids(settingsIndex(server)).contains(SettingsAnchor.aiModel.rawValue))
        // No key yet: the key's place only, no switches.
        var none = admin()
        none.ai = AIStatus(state: .none, features: [])
        #expect(ids(settingsIndex(none)).filter { $0.hasPrefix("ai-") } == [SettingsAnchor.aiKey.rawValue])
        // Turned off for the person: the page says why, and holds nothing to find.
        var noaccess = admin()
        noaccess.ai = AIStatus(state: .noaccess, features: [])
        #expect(settingsIndex(noaccess).group(SettingsDestination.ai.rawValue)?.entries.isEmpty == true)
    }
}
