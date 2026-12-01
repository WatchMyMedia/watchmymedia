import Foundation
import Observation

public enum SegmentKind: String, CaseIterable, Hashable, Sendable {
    case intro, recap, credits, preview, commercial

    /// "Skip Intro", the button's label.
    public var skipLabel: String {
        switch self {
        case .intro: "Skip Intro"
        case .recap: "Skip Recap"
        case .credits: "Skip Credits"
        case .preview: "Skip Preview"
        case .commercial: "Skip Ad"
        }
    }

    /// "Intro", the Settings row, in the web's words.
    public var settingsLabel: String {
        switch self {
        case .intro: "Intro"
        case .recap: "Recap"
        case .credits: "Credits"
        case .preview: "Preview"
        case .commercial: "Ads"
        }
    }

    /// The line under the row: "Opening titles and theme" (the web's `SKIP_KINDS`).
    public var settingsHint: String {
        switch self {
        case .intro: "Opening titles and theme"
        case .recap: "“Previously on…”"
        case .credits: "End credits; the Next Episode card takes over on the last block"
        case .preview: "“Next time on…”"
        case .commercial: "Commercial breaks left in recordings"
        }
    }

    /// What the part is, for the Apple TV's panel beside the focused row:
    /// "The end titles of an episode or a film."
    public var settingsAbout: String {
        switch self {
        case .intro: "The opening titles and theme of an episode."
        case .recap: "The “Previously on…” at the start of an episode."
        case .credits: "The end titles of an episode or a film."
        case .preview: "The “Next time on…” after an episode’s credits."
        case .commercial: "The commercial breaks left in a recording."
        }
    }

    /// "Credits", "Intros": the part in a sentence's subject, as the Saved line says it.
    public var pluralLabel: String {
        switch self {
        case .intro: "Intros"
        case .recap: "Recaps"
        case .credits: "Credits"
        case .preview: "Previews"
        case .commercial: "Ads"
        }
    }
}

/// How a kind of segment is handled: no button, a Skip button, skip after
/// 3 s, or skip at once. The cases are in the web's order, so `allCases`
/// lists them as every Settings page does.
public enum SkipMode: String, CaseIterable, Hashable, Sendable {
    case none, ask, autoDelay = "auto-delay", auto

    /// The web's words.
    public var label: String {
        switch self {
        case .none: "Do nothing"
        case .ask: "Show a Skip button"
        case .autoDelay: "Skip after 3 seconds"
        case .auto: "Skip right away"
        }
    }

    /// The line under the choice in its menu.
    public var line: String {
        switch self {
        case .none: "The part plays through"
        case .ask: "For parts 3 seconds or longer"
        case .autoDelay: "Shows the button, then skips by itself"
        case .auto: "Not for a part you seek into"
        }
    }

    /// What the part now does, in the Saved line: "skip after 3 seconds".
    public var does: String {
        switch self {
        case .none: "play through"
        case .ask: "show a Skip button"
        case .autoDelay: "skip after 3 seconds"
        case .auto: "skip right away"
        }
    }
}

/// Per-user playback settings, kept on the server (GET/PUT /api/me/preferences).
public struct PlaybackPreferences: Hashable, Sendable {
    public var skip: [SegmentKind: SkipMode]
    public var autoplayNext: Bool
    public var subtitles: SubtitlePreferences
    public var audio: AudioPreferences

    public init(skip: [SegmentKind: SkipMode] = PlaybackPreferences.defaultSkip, autoplayNext: Bool = true, subtitles: SubtitlePreferences = SubtitlePreferences(), audio: AudioPreferences = AudioPreferences()) {
        self.skip = skip
        self.autoplayNext = autoplayNext
        self.subtitles = subtitles
        self.audio = audio
    }

    public func skipMode(_ kind: SegmentKind) -> SkipMode {
        skip[kind] ?? Self.defaultSkip[kind] ?? .none
    }

    public static let defaultSkip: [SegmentKind: SkipMode] = [
        .intro: .ask, .recap: .ask, .credits: .ask, .preview: .none, .commercial: .ask,
    ]
}

/// Per-person audio languages, from API level 21: a
/// play starts on the best track in the first of them the file has.
public struct AudioPreferences: Hashable, Sendable {
    /// Ordered BCP 47 tags; empty plays the file's default track.
    public var languages: [String]
    /// Boost dialogue and Reduce loud sounds (API level 35): while either
    /// is on, the server converts the sound of the person's plays (but
    /// downloads) and applies them.
    public var dialogueBoost: SoundLevel
    public var reduceLoudSounds: SoundLevel

    public init(languages: [String] = [], dialogueBoost: SoundLevel = .off, reduceLoudSounds: SoundLevel = .off) {
        self.languages = languages
        self.dialogueBoost = dialogueBoost
        self.reduceLoudSounds = reduceLoudSounds
    }
}

/// Per-person subtitle choices, shared by clients from API level 18.
public struct SubtitlePreferences: Hashable, Sendable {
    public var languages: [String]
    public var mode: SubtitleMode
    /// With ``SubtitleMode/forced``: full subtitles when the audio isn't in
    /// the person's languages (API level 21). A flag beside the mode, so
    /// older apps read and save Forced only and leave it alone.
    public var foreignAudio: Bool
    public var automaticDownload: Bool
    /// How big the subtitles the apps draw are (API level 35); nil until the
    /// person chooses one, which draws as Normal. Kept apart from a chosen
    /// Normal, so a TV with a size of its own can tell "never chose" (and
    /// write its own up once) from "chose Normal".
    public var size: SubtitleSize?

    public init(languages: [String] = [], mode: SubtitleMode = .forced, foreignAudio: Bool = false, automaticDownload: Bool = false, size: SubtitleSize? = nil) {
        self.languages = languages
        self.mode = mode
        self.foreignAudio = foreignAudio
        self.automaticDownload = automaticDownload
        self.size = size
    }

    /// The size subtitles are drawn at: the person's, else Normal.
    public var drawnSize: SubtitleSize { size ?? .normal }

    /// How subtitles start, as the settings pages list it.
    public var choice: SubtitleChoice {
        get {
            switch mode {
            case .off: .off
            case .on: .on
            case .forced: foreignAudio ? .foreign : .forced
            }
        }
        set {
            mode = newValue.mode
            foreignAudio = newValue.foreignAudio
        }
    }
}

public enum SubtitleMode: String, CaseIterable, Hashable, Sendable {
    case off, forced, on
}

/// How subtitles start. ``foreign`` is saved as
/// mode forced with foreignAudio.
public enum SubtitleChoice: String, CaseIterable, Hashable, Sendable {
    case off, forced, foreign, on

    public var label: String {
        switch self {
        case .off: "Off"
        case .forced: "Forced only"
        case .foreign: "When the audio isn’t in my languages"
        case .on: "On"
        }
    }

    /// The Settings row's value: "For foreign audio".
    public var shortLabel: String {
        switch self {
        case .foreign: "For foreign audio"
        default: label
        }
    }

    public var line: String {
        switch self {
        case .off: "Start without subtitles."
        case .forced: "Only parts the file marks as forced, such as a line in another language."
        case .foreign: "Forced only when you follow the audio. Full subtitles when it isn’t in your audio languages."
        case .on: "Always start with a subtitle in your first language that has one."
        }
    }

    public var mode: SubtitleMode {
        switch self {
        case .off: .off
        case .forced, .foreign: .forced
        case .on: .on
        }
    }

    public var foreignAudio: Bool { self == .foreign }

    /// Can start full subtitles, so Automatic download has something to do.
    public var startsSubtitles: Bool { self == .on || self == .foreign }

    /// The choices a server at `apiLevel` keeps: the foreign-audio one from ``audioPreferencesAPILevel``.
    public static func offered(apiLevel: Int?) -> [SubtitleChoice] {
        ServerFeatures(apiLevel: apiLevel).audioLanguages ? allCases : allCases.filter { $0 != .foreign }
    }
}

/// A change on the Audio & subtitles page: only the fields that change.
/// The server reads a subtitle mode in a save as the person choosing one,
/// and gives someone who saves their first audio language without ever
/// having chosen subtitles for foreign audio, so a
/// save never sends what the person didn't touch.
public struct LanguageChange: Hashable, Sendable {
    public var audioLanguages: [String]?
    public var subtitleLanguages: [String]?
    public var choice: SubtitleChoice?
    public var automaticDownload: Bool?
    public var dialogueBoost: SoundLevel?
    public var reduceLoudSounds: SoundLevel?
    public var subtitleSize: SubtitleSize?

    public init(audioLanguages: [String]? = nil, subtitleLanguages: [String]? = nil, choice: SubtitleChoice? = nil, automaticDownload: Bool? = nil,
                dialogueBoost: SoundLevel? = nil, reduceLoudSounds: SoundLevel? = nil, subtitleSize: SubtitleSize? = nil) {
        self.audioLanguages = audioLanguages
        self.subtitleLanguages = subtitleLanguages
        self.choice = choice
        self.automaticDownload = automaticDownload
        self.dialogueBoost = dialogueBoost
        self.reduceLoudSounds = reduceLoudSounds
        self.subtitleSize = subtitleSize
    }

    /// One sound setting at `level`.
    public init(_ setting: SoundSetting, _ level: SoundLevel) {
        switch setting {
        case .dialogueBoost: self.init(dialogueBoost: level)
        case .reduceLoudSounds: self.init(reduceLoudSounds: level)
        }
    }

    public var isEmpty: Bool {
        audioLanguages == nil && subtitleLanguages == nil && choice == nil && automaticDownload == nil
            && dialogueBoost == nil && reduceLoudSounds == nil && subtitleSize == nil
    }

    /// Needs a server at ``audioPreferencesAPILevel``.
    public var needsAudioLanguages: Bool { audioLanguages != nil || choice == .foreign }

    /// Needs a server at ``ServerFeatures/Level/dialogueAndSubtitles``: older ones reject the fields.
    public var needsDialogueAndSubtitles: Bool { dialogueBoost != nil || reduceLoudSounds != nil || subtitleSize != nil }

    /// The sound setting this change makes, if it is one.
    public var sound: (setting: SoundSetting, level: SoundLevel)? {
        if let dialogueBoost { return (.dialogueBoost, dialogueBoost) }
        if let reduceLoudSounds { return (.reduceLoudSounds, reduceLoudSounds) }
        return nil
    }

    public func apply(to p: inout PlaybackPreferences) {
        if let audioLanguages { p.audio.languages = audioLanguages }
        if let subtitleLanguages { p.subtitles.languages = subtitleLanguages }
        if let choice { p.subtitles.choice = choice }
        if let automaticDownload { p.subtitles.automaticDownload = automaticDownload }
        if let dialogueBoost { p.audio.dialogueBoost = dialogueBoost }
        if let reduceLoudSounds { p.audio.reduceLoudSounds = reduceLoudSounds }
        if let subtitleSize { p.subtitles.size = subtitleSize }
    }
}

/// Streaming quality, remembered per device. The caps narrow the device's
/// profile. Automatic has none: the server picks the step and lowers it when
/// the connection cannot keep up.
public enum StreamQuality: String, CaseIterable, Hashable, Sendable {
    case auto, original, uhd = "2160", fullHD = "1080", hd = "720", sd = "480", low = "360"

    public var label: String {
        switch self {
        case .auto: "Automatic"
        case .original: "Original quality"
        case .uhd: "4K · 20 Mbps"
        case .fullHD: "1080p · 8 Mbps"
        case .hd: "720p · 4 Mbps"
        case .sd: "480p · 2 Mbps"
        case .low: "360p · 1 Mbps"
        }
    }

    /// The picker's two lines: "1080p" and "8 Mbps".
    public var shortLabel: String {
        switch self {
        case .auto: "Automatic"
        case .original: "Original"
        case .uhd: "4K"
        case .fullHD: "1080p"
        case .hd: "720p"
        case .sd: "480p"
        case .low: "360p"
        }
    }

    public var detail: String? {
        switch self {
        case .auto, .original: nil
        case .uhd: "20 Mbps"
        case .fullHD: "8 Mbps"
        case .hd: "4 Mbps"
        case .sd: "2 Mbps"
        case .low: "1 Mbps"
        }
    }

    public var maxWidth: Int? {
        switch self {
        case .auto, .original: nil
        case .uhd: 3840
        case .fullHD: 1920
        case .hd: 1280
        case .sd: 854
        case .low: 640
        }
    }

    public var maxHeight: Int? {
        switch self {
        case .auto, .original: nil
        case .uhd: 2160
        case .fullHD: 1080
        case .hd: 720
        case .sd: 480
        case .low: 360
        }
    }

    /// Bits per second.
    public var maxBitrate: Int? {
        switch self {
        case .auto, .original: nil
        case .uhd: 20_000_000
        case .fullHD: 8_000_000
        case .hd: 4_000_000
        case .sd: 2_000_000
        case .low: 1_000_000
        }
    }

    /// The lowest step, where Automatic stops lowering.
    public static let lowest = StreamQuality.low

    /// What a server at `apiLevel` can be asked for: Automatic only from
    /// ``autoQualityAPILevel``, and no step above `cap`, the person's highest
    /// quality (``cap(of:apiLevel:)``); nil is a server not known.
    public static func offered(apiLevel: Int?, cap: StreamQuality? = nil) -> [StreamQuality] {
        allCases.filter { (supportsAuto(apiLevel) || $0 != .auto) && $0.within(cap) == $0 }
    }

    /// The highest step an admin lets someone play, from their account's
    /// `maxQuality` ("4K", "1080p", "720p", "SD") on a server at `apiLevel`;
    /// nil for any, below ``ServerFeatures/qualityCap``, and for a value this
    /// app doesn't know, since the server caps a play anyway.
    public static func cap(of maxQuality: String?, apiLevel: Int?) -> StreamQuality? {
        guard ServerFeatures(apiLevel: apiLevel).qualityCap else { return nil }
        return switch maxQuality {
        case "4K": .uhd
        case "1080p": .fullHD
        case "720p": .hd
        case "SD": .sd
        default: nil
        }
    }

    /// This quality for someone who may play nothing above `cap`: a step above
    /// it is `cap` itself. Automatic and Original stay, as the server keeps
    /// them within the person's quality.
    public func within(_ cap: StreamQuality?) -> StreamQuality {
        guard let cap, let most = cap.maxHeight, let height = maxHeight, height > most else { return self }
        return cap
    }

    /// This quality as a server at `apiLevel` plays it: a saved Automatic is
    /// Original on a server that cannot pick the step.
    public func playable(apiLevel: Int?) -> StreamQuality {
        self == .auto && !Self.supportsAuto(apiLevel) ? .original : self
    }

    private static func supportsAuto(_ apiLevel: Int?) -> Bool { ServerFeatures(apiLevel: apiLevel).automaticQuality }
}

@MainActor
public protocol PreferencesRepository: AnyObject, Observable {
    /// The signed-in user's playback settings; defaults until loaded.
    var playback: PlaybackPreferences { get }

    /// Loads the settings from the server. Throws ``APIError``.
    func refresh() async throws

    func setSkip(_ kind: SegmentKind, mode: SkipMode) async throws

    func setAutoplayNext(_ enabled: Bool) async throws

    /// Saves an Audio & subtitles change. The reply can turn on more than
    /// was sent (the foreign-audio choice), so read ``playback`` after.
    func setLanguages(_ change: LanguageChange) async throws

    /// This device's streaming quality (kept on the device).
    var quality: StreamQuality { get }

    func setQuality(_ quality: StreamQuality)

    /// Whether a show's page lists its missing episodes too (Show missing),
    /// remembered per show on this device.
    func showsMissing(showID: Int) -> Bool

    func setShowsMissing(_ on: Bool, showID: Int)
}

extension PreferencesRepository {
    public func setLanguages(_ change: LanguageChange) async throws {
        throw APIError(status: nil, message: "This server doesn’t support subtitle preferences yet.")
    }
    /// Remembers nothing: Show missing starts off.
    public func showsMissing(showID: Int) -> Bool { false }

    public func setShowsMissing(_ on: Bool, showID: Int) {}
}
