import Foundation
import WMMModel

// What Search settings finds on iPhone and iPad: every row of the Settings
// root, and on each row's page the settings and tasks people look for by
// name. It is made from the hub (`settingsHub`), so a row the hub leaves out
// is never found, and each setting carries the same condition its page draws
// it under. Rows made of data (a server, a device, a followed show), values,
// the choices inside a menu and the lines under a setting are left out.

/// A place on a Settings page that a match opens at: the page scrolls to it
/// and rings it for two seconds. Its raw value is the setting's id in the
/// index, the same as the web's anchor where both apps have the setting.
public struct SettingsAnchor: RawRepresentable, Hashable, Sendable {
    public var rawValue: String
    public init(rawValue: String) { self.rawValue = rawValue }
    init(_ rawValue: String) { self.rawValue = rawValue }

    // Playback
    public static let quality = Self("quality")
    public static func skip(_ kind: SegmentKind) -> Self { Self("skip-\(kind.rawValue)") }
    public static let autoplay = Self("autoplay")
    public static let remindMe = Self("reminders")
    public static let reminderList = Self("reminder-list")
    // Audio & subtitles
    public static let audioLanguages = Self("audio-languages")
    public static func sound(_ setting: SoundSetting) -> Self {
        switch setting {
        case .dialogueBoost: Self("boost-dialogue")
        case .reduceLoudSounds: Self("reduce-loud-sounds")
        }
    }
    public static let startSubtitles = Self("start-subtitles")
    public static let subtitleLanguages = Self("subtitle-languages")
    public static let subtitleSize = Self("subtitle-size")
    public static let automaticDownload = Self("automatic-download")
    // Notifications
    public static let newEpisodes = Self("new-episodes")
    public static let showsYouFollow = Self("shows-you-follow")
    // AI
    public static let aiKey = Self("ai-key")
    public static let aiModel = Self("ai-model")
    public static func aiFeature(_ feature: AIFeature) -> Self { Self("ai-\(feature.rawValue)") }
    // Account & devices
    public static let deviceName = Self("device-name")
    public static let password = Self("password")
    public static let passkeys = Self("passkeys")
    public static let devices = Self("devices")
    public static let everyonesDevices = Self("everyones-devices")
    public static let linkTV = Self("link-tv")
    public static let signOut = Self("sign-out")
    // Downloads
    public static let downloadQuality = Self("download-quality")
    public static let wifiOnly = Self("wifi-only")
    public static let removeAllDownloads = Self("remove-all-downloads")
    // Server
    public static let yourServers = Self("your-servers")
    public static let addServer = Self("add-server")
    public static let serverSettings = Self("server-settings")
    // About
    public static let privacyPolicy = Self("privacy-policy")
    public static let diagnostics = Self("diagnostics")

    /// Every anchor a page marks, for the test that holds the index and the pages together.
    public static var all: [Self] {
        [.quality] + SegmentKind.allCases.map(skip) + [.autoplay, .remindMe, .reminderList, .audioLanguages]
            + SoundSetting.allCases.map(sound)
            + [.startSubtitles, .subtitleLanguages, .subtitleSize, .automaticDownload, .newEpisodes, .showsYouFollow, .aiKey, .aiModel]
            + AIFeature.allCases.map(aiFeature)
            + [.deviceName, .password, .passkeys, .devices, .everyonesDevices, .linkTV, .signOut,
               .downloadQuality, .wifiOnly, .removeAllDownloads, .yourServers, .addServer, .serverSettings,
               .privacyPolicy, .diagnostics]
    }
}

/// A setting or task the search can find, on the page its root row opens.
public struct SettingsEntry: Hashable, Sendable, Identifiable {
    public var anchor: SettingsAnchor
    public var destination: SettingsDestination
    public var name: String
    /// The heading it sits under on its page.
    public var heading: String?
    /// What people call it when the app calls it something else.
    public var words: [String]

    public var id: String { anchor.rawValue }

    public init(_ anchor: SettingsAnchor, on destination: SettingsDestination, name: String, heading: String? = nil, words: [String] = []) {
        self.anchor = anchor
        self.destination = destination
        self.name = name
        self.heading = heading
        self.words = words
    }

    var searchItem: SettingsSearchItem { SettingsSearchItem(id: id, name: name, heading: heading, words: words) }
}

/// A tab of the web app's Server settings: its name, and the address under /settings that opens it.
public struct WebSettingsTab: Hashable, Sendable {
    public var name: String
    public var path: String
}

/// A root row and the settings its page holds for this person.
public struct SettingsIndexGroup: Hashable, Sendable, Identifiable {
    public var row: SettingsHubRow
    /// The heading the row sits under on the root ("You", "Server").
    public var heading: String
    public var words: [String]
    public var entries: [SettingsEntry]

    public var id: String { row.destination.rawValue }
}

/// Search settings' index for one person on one server: ``settingsIndex(_:)``.
public struct SettingsIndex: Hashable, Sendable {
    public var groups: [SettingsIndexGroup]

    /// The web app's Server tabs, in the web's order, which are other words
    /// for Open Server settings: "libraries" finds it, and it opens there.
    /// Not the Inbox, which is the app's own.
    public static let webServerTabs: [WebSettingsTab] = [
        .init(name: "General", path: "general"), .init(name: "Libraries", path: "libraries"),
        .init(name: "Lists", path: "lists"), .init(name: "Live TV", path: "live-tv"),
        .init(name: "Users", path: "users"), .init(name: "Integrations", path: "integrations"),
        .init(name: "Plex", path: "plex"), .init(name: "Watch history", path: "history"),
        .init(name: "Transcoding", path: "transcoding"), .init(name: "Security", path: "security"),
        .init(name: "Backups", path: "backups"),
    ]

    public func search(_ typed: String) -> SettingsSearchResult {
        SettingsSearch.search(groups.map { group in
            SettingsSearchGroup(id: group.id, name: group.row.title, words: group.words, items: group.entries.map(\.searchItem))
        }, typed: typed)
    }

    public func group(_ id: String) -> SettingsIndexGroup? { groups.first { $0.id == id } }

    public func entry(_ id: String) -> SettingsEntry? {
        groups.lazy.flatMap(\.entries).first { $0.id == id }
    }
}

/// Other words for a whole group, for when what is typed is what the page is about.
private func groupWords(_ destination: SettingsDestination) -> [String] {
    switch destination {
    case .languages: ["captions", "CC", "language", "dub"]
    case .downloads: ["offline"]
    case .inbox: ["approve", "problems", "reports"]
    case .about: ["version", "update"]
    case .ai: ["Anthropic", "OpenAI", "Google", "Claude", "ChatGPT", "Gemini", "API key", "recap"]
    case .playback, .notifications, .homeRows, .account, .requests, .server: []
    }
}

/// The index for what the root shows: its rows in order, each with the
/// settings its page draws for this person on this server.
public func settingsIndex(_ f: SettingsHubFacts) -> SettingsIndex {
    SettingsIndex(groups: settingsHub(f).flatMap { group in
        group.rows.map { row in
            SettingsIndexGroup(row: row, heading: group.title, words: groupWords(row.destination), entries: settingsEntries(row.destination, f))
        }
    })
}

/// The settings on a root row's page, in the page's order (the phone's
/// single column), under the conditions the page draws them. A page that
/// says why it isn't offered (a server too old for downloads) holds none.
func settingsEntries(_ destination: SettingsDestination, _ f: SettingsHubFacts) -> [SettingsEntry] {
    guard keptOutReason(destination, server: f.server, requests: f.requests, downloadsEnabled: f.downloadsEnabled) == nil else { return [] }
    let features = f.features
    func on(_ anchor: SettingsAnchor, _ name: String, heading: String? = nil, words: [String] = []) -> SettingsEntry {
        SettingsEntry(anchor, on: destination, name: name, heading: heading, words: words)
    }
    switch destination {
    case .playback:
        var entries = [on(.quality, SettingsWords.quality, heading: SettingsWords.qualityHeading(device: f.device),
                          words: ["4K", "1080p", "resolution", "bitrate", "data"])]
        entries += SegmentKind.allCases.map { on(.skip($0), $0.settingsLabel, heading: SettingsWords.skipping) }
        entries.append(on(.autoplay, SettingsWords.nextEpisodeTitle, heading: SettingsWords.nextEpisode, words: ["autoplay", "binge"]))
        if f.remindersAvailable {
            entries.append(on(.remindMe, SettingsWords.remindMe, heading: SettingsWords.liveTVReminders))
            entries.append(on(.reminderList, SettingsWords.reminders, heading: SettingsWords.liveTVReminders))
        }
        return entries
    case .languages:
        var entries: [SettingsEntry] = []
        if features.audioLanguages { entries.append(on(.audioLanguages, SettingsWords.audioLanguages, words: ["dub", "language"])) }
        if features.dialogueAndSubtitles {
            entries += SoundSetting.allCases.map { on(.sound($0), $0.title, heading: SoundWords.heading, words: ["loud", "night", "volume", "dialogue"]) }
        }
        entries.append(on(.startSubtitles, SettingsWords.startingSubtitles, words: ["captions", "CC", "forced"]))
        entries.append(on(.subtitleLanguages, SettingsWords.subtitleLanguages, words: ["captions", "CC"]))
        if features.dialogueAndSubtitles {
            entries.append(on(.subtitleSize, SubtitleSizeWords.title, words: ["captions", "CC", "text size", "font"]))
        }
        entries.append(on(.automaticDownload, SettingsWords.automaticDownload, heading: SettingsWords.onlineSubtitles,
                          words: ["OpenSubtitles", "subtitle download"]))
        return entries
    case .notifications:
        return [
            on(.newEpisodes, NewEpisodeWords.switchTitle, heading: NewEpisodeWords.onThisDevice(f.device), words: ["alerts", "push"]),
            on(.showsYouFollow, NewEpisodeWords.followedTitle),
        ]
    case .ai:
        // As the page draws them: the key while one is in use or can be added, the switches while a key is in use.
        var entries: [SettingsEntry] = []
        switch f.ai.state {
        case .own, .failing, .server, .none:
            entries.append(on(.aiKey, AISettingsWords.yourAIKey, words: ["API key", "Anthropic", "OpenAI", "Google", "Claude", "ChatGPT", "Gemini", "model"]))
        case .off, .noaccess:
            break
        }
        // Change model, beside Replace key: a key of the person's own.
        if f.ai.state == .own || f.ai.state == .failing {
            entries.append(on(.aiModel, AISettingsWords.changeModel, heading: AISettingsWords.yourKey, words: ["Claude", "GPT", "Gemini", "Opus", "Sonnet"]))
        }
        if [.own, .failing, .server].contains(f.ai.state) {
            let words: [AIFeature: [String]] = [.scene: ["who is in this scene", "player"], .recap: ["story so far"], .ask: ["search in plain words"], .tonight: ["picks", "Home row"]]
            for feature in [AIFeature.scene, .recap, .ask, .tonight] {
                entries.append(on(.aiFeature(feature), AIWords.name(feature), heading: AISettingsWords.whatYouCanUse, words: words[feature] ?? []))
            }
        }
        return entries
    case .account:
        var entries = [
            on(.deviceName, SettingsWords.name, heading: SettingsWords.thisDevice(f.device), words: ["rename", "device name"]),
            on(.password, SettingsWords.changePassword, heading: f.passkeysShown ? PasskeyWords.passwordHeading : SettingsWords.password),
        ]
        if f.passkeysShown { entries.append(on(.passkeys, PasskeyWords.title, heading: PasskeyWords.passwordHeading)) }
        if f.user?.isAdmin == true {
            entries.append(on(.everyonesDevices, SettingsWords.everyonesDevices, heading: SettingsWords.signedInDevices))
        }
        entries.append(on(.devices, SettingsWords.signedInDevices, words: ["sign out", "log out", "logout", "sessions"]))
        entries.append(on(.linkTV, SettingsWords.linkATV, words: ["QR", "pair", "code"]))
        entries.append(on(.signOut, SettingsWords.signOutOfThis(f.device), words: ["log out", "logout"]))
        return entries
    case .downloads:
        var entries = [
            on(.downloadQuality, SettingsWords.quality, heading: SettingsWords.downloadSettings),
            on(.wifiOnly, SettingsWords.wifiOnly, heading: SettingsWords.downloadSettings, words: ["wifi", "cellular", "mobile data"]),
        ]
        if f.downloadCount > 0 {
            entries.append(on(.removeAllDownloads, SettingsWords.removeAllDownloadsTitle, heading: SettingsWords.downloadSettings, words: ["delete"]))
        }
        return entries
    case .server:
        var entries = [
            on(.yourServers, ServersWords.yourServers, words: ["switch"]),
            on(.addServer, ServersWords.add, heading: ServersWords.yourServers),
        ]
        if f.serverSettingsShown {
            entries.append(on(.serverSettings, SettingsWords.openServerSettings, heading: SettingsWords.serverSettings,
                              words: SettingsIndex.webServerTabs.map(\.name)))
        }
        return entries
    case .about:
        return [
            on(.privacyPolicy, SettingsWords.privacyPolicy),
            on(.diagnostics, SettingsWords.diagnostics, heading: SettingsWords.help, words: ["bug report", "logs"]),
        ]
    case .homeRows, .requests, .inbox:
        return []
    }
}

// MARK: - Opening a match

/// What a match opens.
public enum SettingsSearchTarget: Hashable, Sendable {
    /// The page, at a setting.
    case setting(SettingsDestination, SettingsAnchor)
    /// The web app's Server settings, at one of its tabs when that is what matched.
    case webSettings(tab: WebSettingsTab?)
}

/// A match as the menu draws it while filtering: its row with the typed
/// letters marked, and its settings under it.
public struct SettingsSearchGroupMatch: Hashable, Sendable, Identifiable {
    public var row: SettingsHubRow
    public var name: MarkedText
    public var line: MarkedText?
    public var matched: Bool
    public var settings: [SettingsSearchMatch]
    public var id: SettingsDestination { row.destination }
}

public struct SettingsSearchMatch: Hashable, Sendable, Identifiable {
    public var entry: SettingsEntry
    public var name: MarkedText
    /// The heading or other word that matched when the name doesn't hold every word;
    /// for Server settings found by a web tab's name, "Libraries is in the web app".
    public var line: MarkedText?
    public var target: SettingsSearchTarget
    /// It leaves the app: drawn with the open-in-browser mark rather than a chevron.
    public var opensWebApp: Bool { if case .webSettings = target { true } else { false } }
    public var id: String { entry.id }
}

extension SettingsIndex {
    /// The matches for what is typed, ready to draw, with what each opens.
    /// `serverSettingsOpen` is whether Server settings open from here (an
    /// admin the server lets in); kept out, the match opens the Server page at
    /// the row that says why.
    public func matches(_ typed: String, serverSettingsOpen: Bool) -> (groups: [SettingsSearchGroupMatch], count: Int) {
        let result = search(typed)
        let groups = result.groups.compactMap { hit -> SettingsSearchGroupMatch? in
            guard let group = group(hit.id) else { return nil }
            let settings = hit.items.compactMap { item -> SettingsSearchMatch? in
                guard let entry = entry(item.id) else { return nil }
                var line = item.line
                var target = SettingsSearchTarget.setting(entry.destination, entry.anchor)
                if entry.anchor == .serverSettings, serverSettingsOpen {
                    var tab: WebSettingsTab?
                    if case .word(let at)? = item.lineSource, Self.webServerTabs.indices.contains(at), let found = line {
                        tab = Self.webServerTabs[at]
                        line = MarkedText(text: SettingsSearchWords.inWebApp(found.text), marks: found.marks)
                    }
                    target = .webSettings(tab: tab)
                }
                return SettingsSearchMatch(entry: entry, name: item.name, line: line, target: target)
            }
            return SettingsSearchGroupMatch(row: group.row, name: hit.name, line: hit.line, matched: hit.matched, settings: settings)
        }
        return (groups, result.count)
    }
}

/// Where Server settings open in the web app: its Settings, or one of its tabs.
public func serverSettingsURL(_ server: Server, tab: WebSettingsTab?) -> URL {
    guard let tab else { return serverSettingsURL(server) }
    return serverSettingsURL(server).appending(path: tab.path)
}
