import Foundation

// The AI features (API level 44): questions while watching, a show's recap,
// Ask the library in search, and Tonight on Home, on a key an admin or the
// person entered. The server makes every call; the apps send a question and
// draw the answer, and never hold a key past the moment it is sent.
// Everything is off until an admin turns AI on, and an entry point shows
// only when the server says the feature is available to this person.

/// A feature the apps offer, as the server names it. Fix matches and Why a
/// play stuttered are the web's alone, so the apps don't know them.
public enum AIFeature: String, Hashable, Sendable, CaseIterable {
    /// Ask the library, in search.
    case ask
    /// Recap, on a show's page.
    case recap
    /// Questions while watching, at the top of the player.
    case scene
    /// Tonight, a row on Home.
    case tonight
}

/// Whose key the person's calls use, or why there is none (`state` on getAI).
public enum AIState: String, Hashable, Sendable {
    /// Their own key, working.
    case own
    /// Their own key, refused by the provider: the features are off for them until it works.
    case failing
    /// The server's key.
    case server
    /// AI is on and they have no key they may use: Settings offers Add your key.
    case none
    /// AI features are off on this server.
    case off
    /// An admin turned them off for this person.
    case noaccess

    /// One this app doesn't know reads as off.
    public init(server: String) { self = AIState(rawValue: server) ?? .off }

    /// A key is the person's own.
    public var ownKey: Bool { self == .own || self == .failing }
}

/// Whose key a call used, or is in use.
public enum AIKeyOwner: String, Hashable, Sendable {
    case own, server
}

/// One feature for the person: whether its entry point shows, and why not.
public struct AIFeatureStatus: Hashable, Sendable {
    /// As the server names it; one this app doesn't know is skipped.
    public var feature: String
    /// The person has it: show its entry point.
    public var available: Bool
    /// Why it isn't available (off, feature-off, no-access, turned-off, no-key…).
    public var reason: String?
    /// While the key's limit or the person's share is used up: still available, and a question answers with a limit failure.
    public var until: Date?

    public init(feature: String, available: Bool, reason: String? = nil, until: Date? = nil) {
        self.feature = feature
        self.available = available
        self.reason = reason
        self.until = until
    }
}

/// The key in use for the person.
public struct AIKeyInUse: Hashable, Sendable {
    public var whose: AIKeyOwner
    /// anthropic, openai, google or compatible.
    public var provider: String
    /// "Anthropic".
    public var providerName: String
    public var model: String
    /// "Claude Opus 5.5".
    public var modelName: String
    /// The model reads pictures; without, questions while watching come from the subtitles alone.
    public var pictures: Bool

    public init(whose: AIKeyOwner, provider: String, providerName: String, model: String, modelName: String, pictures: Bool) {
        self.whose = whose
        self.provider = provider
        self.providerName = providerName
        self.model = model
        self.modelName = modelName
        self.pictures = pictures
    }
}

/// How much of the person's monthly share of the server's key is used.
public struct AIShare: Hashable, Sendable {
    /// 0 to 100.
    public var usedPercent: Int
    /// When the month turns.
    public var until: Date

    public init(usedPercent: Int, until: Date) {
        self.usedPercent = usedPercent
        self.until = until
    }
}

/// What the signed-in person has (GET /api/ai): each feature, and the key in use.
public struct AIStatus: Hashable, Sendable {
    public var state: AIState
    public var features: [AIFeatureStatus]
    public var key: AIKeyInUse?
    public var share: AIShare?
    /// The admin who manages AI here, to name in words; nil when there is none to name.
    public var admin: String?

    public init(state: AIState, features: [AIFeatureStatus], key: AIKeyInUse? = nil, share: AIShare? = nil, admin: String? = nil) {
        self.state = state
        self.features = features
        self.key = key
        self.share = share
        self.admin = admin
    }

    /// Nothing is on: what an older server, AI off, or nobody signed in reads as.
    public static let off = AIStatus(state: .off, features: [])

    /// The feature's entry, when the server lists it.
    public func status(of feature: AIFeature) -> AIFeatureStatus? {
        features.first { $0.feature == feature.rawValue }
    }

    /// The person has `feature`, so its entry point shows. Never while AI is off.
    public func has(_ feature: AIFeature) -> Bool {
        state != .off && state != .noaccess && status(of: feature)?.available == true
    }
}

/// Why a call made no answer: it comes back in the reply, and the screen draws it in place.
public struct AIFailure: Hashable, Sendable {
    /// What went wrong, as the server names it.
    public enum Reason: Hashable, Sendable {
        /// The server's key, or the person's share of it, is used up until ``AIFailure/until``.
        case limit
        /// The provider refused the key in use.
        case keyRefused
        /// The provider failed or didn't answer in time.
        case provider
        /// The provider declined to answer this.
        case declined
        /// One this app doesn't know.
        case other(String)

        public init(server: String) {
            switch server {
            case "limit": self = .limit
            case "key-refused": self = .keyRefused
            case "provider": self = .provider
            case "declined": self = .declined
            default: self = .other(server)
            }
        }
    }

    public var reason: Reason
    /// The server's words: whole sentences, shown as they come.
    public var detail: String?
    public var provider: String?
    /// "Anthropic", for "Anthropic didn't answer".
    public var providerName: String?
    /// A limit's end.
    public var until: Date?
    public var whose: AIKeyOwner?

    public init(reason: Reason, detail: String? = nil, provider: String? = nil, providerName: String? = nil, until: Date? = nil, whose: AIKeyOwner? = nil) {
        self.reason = reason
        self.detail = detail
        self.provider = provider
        self.providerName = providerName
        self.until = until
        self.whose = whose
    }
}

// MARK: - The person's own key and switches

/// The person's own key as their Settings shows it: never the key itself.
public struct AIOwnKey: Hashable, Sendable {
    public var provider: String
    public var providerName: String
    public var model: String
    public var modelName: String
    public var pictures: Bool
    public var forms: Bool
    /// The key's last four characters, all of it ever shown again.
    public var last4: String
    public var addedAt: Date
    public var lastUsedAt: Date?
    /// The provider refused it the last time it was used or checked.
    public var refused: Bool
    public var refusedAt: Date?
    /// refused, no-credit or other.
    public var refusal: String?

    public init(provider: String, providerName: String, model: String, modelName: String, pictures: Bool = true, forms: Bool = true,
                last4: String, addedAt: Date, lastUsedAt: Date? = nil, refused: Bool = false, refusedAt: Date? = nil, refusal: String? = nil) {
        self.provider = provider
        self.providerName = providerName
        self.model = model
        self.modelName = modelName
        self.pictures = pictures
        self.forms = forms
        self.last4 = last4
        self.addedAt = addedAt
        self.lastUsedAt = lastUsedAt
        self.refused = refused
        self.refusedAt = refusedAt
        self.refusal = refusal
    }
}

/// The person's own switch for one feature, and what it sends.
public struct AISwitch: Hashable, Sendable, Identifiable {
    public var feature: String
    public var on: Bool
    /// What it sends, to follow "Sends".
    public var sends: String
    /// What it never sends, to follow "Never".
    public var notSent: String?

    public var id: String { feature }

    public init(feature: String, on: Bool, sends: String, notSent: String? = nil) {
        self.feature = feature
        self.on = on
        self.sends = sends
        self.notSent = notSent
    }
}

/// A month's use of the person's own key, by feature.
public struct AIUse: Hashable, Sendable {
    public struct Row: Hashable, Sendable {
        /// Nil on the total.
        public var feature: String?
        public var times: Int
        public var tokens: Int
        /// About what they cost, from the provider's listed prices; nil when the price isn't known.
        public var costUSD: Double?

        public init(feature: String? = nil, times: Int, tokens: Int, costUSD: Double? = nil) {
            self.feature = feature
            self.times = times
            self.tokens = tokens
            self.costUSD = costUSD
        }
    }

    /// "2026-12".
    public var month: String
    public var features: [Row]
    public var total: Row

    public init(month: String, features: [Row], total: Row) {
        self.month = month
        self.features = features
        self.total = total
    }
}

/// Settings › AI for the signed-in person (GET /api/me/ai).
public struct MyAI: Hashable, Sendable {
    public var status: AIStatus
    /// The person may add a key of their own.
    public var ownKeysAllowed: Bool
    /// An admin lets them use the server's key, and it has one: removing their own returns them to it.
    public var serverKey: Bool
    public var switches: [AISwitch]
    public var ownKey: AIOwnKey?
    /// This month's use of their own key; nil without one.
    public var use: AIUse?

    public init(status: AIStatus, ownKeysAllowed: Bool, serverKey: Bool, switches: [AISwitch], ownKey: AIOwnKey? = nil, use: AIUse? = nil) {
        self.status = status
        self.ownKeysAllowed = ownKeysAllowed
        self.serverKey = serverKey
        self.switches = switches
        self.ownKey = ownKey
        self.use = use
    }

    public var state: AIState { status.state }
}

/// Where a person's own key comes from.
public enum AIProvider: String, Hashable, Sendable, CaseIterable, Identifiable {
    case anthropic, openai, google

    public var id: String { rawValue }
}

/// A model a key can use.
public struct AIModelChoice: Hashable, Sendable, Identifiable {
    /// The provider's name for it: what is sent back.
    public var id: String
    /// As pages show it.
    public var name: String
    /// The one to choose unless the person prefers another.
    public var suggested: Bool
    public var pictures: Bool
    public var forms: Bool
    public var note: String?

    public init(id: String, name: String, suggested: Bool = false, pictures: Bool = true, forms: Bool = true, note: String? = nil) {
        self.id = id
        self.name = name
        self.suggested = suggested
        self.pictures = pictures
        self.forms = forms
        self.note = note
    }
}

/// What the provider said of a key before anything is saved.
public struct AIKeyCheck: Hashable, Sendable {
    public var ok: Bool
    /// When not ok: refused, no-credit, unreachable or other.
    public var problem: String?
    /// The server's words about the problem.
    public var detail: String?
    public var provider: String
    public var providerName: String
    /// The models the key can use, the suggested one first.
    public var models: [AIModelChoice]

    public init(ok: Bool, problem: String? = nil, detail: String? = nil, provider: String, providerName: String, models: [AIModelChoice] = []) {
        self.ok = ok
        self.problem = problem
        self.detail = detail
        self.provider = provider
        self.providerName = providerName
        self.models = models
    }
}

// MARK: - Recap

/// The episode a recap goes up to: the last one the person finished.
public struct RecapEpisode: Hashable, Sendable {
    public var episodeID: Int
    public var season: Int
    public var episode: Int
    public var title: String

    public init(episodeID: Int, season: Int, episode: Int, title: String) {
        self.episodeID = episodeID
        self.season = season
        self.episode = episode
        self.title = title
    }
}

/// A show's recap up to the person's place (GET and POST /api/shows/{id}/recap).
public struct ShowRecap: Hashable, Sendable {
    public enum State: Hashable, Sendable {
        /// Not made yet for this place: Recap offers to make it.
        case none
        /// Someone's request is making it now; recap.changed follows.
        case making
        /// The story and the last episode are here.
        case ready
        /// The last try failed: ``ShowRecap/failure`` says why.
        case failed

        public init(server: String) {
            switch server {
            case "making": self = .making
            case "ready": self = .ready
            case "failed": self = .failed
            default: self = .none
            }
        }
    }

    public var state: State
    /// About 120 words, as plain text.
    public var story: String?
    /// What happened in ``upTo`` itself, about 40 words.
    public var lastTime: String?
    /// Nil when the person has finished no episode: no recap is offered.
    public var upTo: RecapEpisode?
    public var failure: AIFailure?
    /// When the person last watched; the button stands out after two weeks.
    public var lastWatchedAt: Date?
    public var madeAt: Date?
    /// How many episode summaries it is made from.
    public var summaries: Int

    public init(state: State, story: String? = nil, lastTime: String? = nil, upTo: RecapEpisode? = nil, failure: AIFailure? = nil,
                lastWatchedAt: Date? = nil, madeAt: Date? = nil, summaries: Int = 0) {
        self.state = state
        self.story = story
        self.lastTime = lastTime
        self.upTo = upTo
        self.failure = failure
        self.lastWatchedAt = lastWatchedAt
        self.madeAt = madeAt
        self.summaries = summaries
    }
}

// MARK: - Ask the library

/// What a question was read as, sent back with a part taken off (filterLibrary).
/// The parts it doesn't know are kept as they came, so taking one off sends
/// the rest unchanged.
public struct AskFilter: Hashable, Sendable {
    public struct Person: Hashable, Sendable {
        public var personID: Int
        public var name: String
        public init(personID: Int, name: String) {
            self.personID = personID
            self.name = name
        }
    }

    public var kind: String?
    public var genres: [String]?
    public var yearFrom: Int?
    public var yearTo: Int?
    public var runtimeMin: Int?
    public var runtimeMax: Int?
    public var contentRatings: [String]?
    public var people: [Person]?
    public var watched: String?
    public var sort: String?
    public var order: String?
    public var titles: [String]?

    public init(kind: String? = nil, genres: [String]? = nil, yearFrom: Int? = nil, yearTo: Int? = nil, runtimeMin: Int? = nil, runtimeMax: Int? = nil,
                contentRatings: [String]? = nil, people: [Person]? = nil, watched: String? = nil, sort: String? = nil, order: String? = nil, titles: [String]? = nil) {
        self.kind = kind
        self.genres = genres
        self.yearFrom = yearFrom
        self.yearTo = yearTo
        self.runtimeMin = runtimeMin
        self.runtimeMax = runtimeMax
        self.contentRatings = contentRatings
        self.people = people
        self.watched = watched
        self.sort = sort
        self.order = order
        self.titles = titles
    }

    /// The parts this app can take off; one it doesn't know stays, drawn with no way to remove it.
    public static let removable: Set<String> = ["kind", "genres", "years", "length", "contentRatings", "people", "watched", "sort", "titles"]

    /// The filter without `part` (years is yearFrom and yearTo, length runtimeMin and runtimeMax).
    public func without(_ part: String) -> AskFilter {
        var next = self
        switch part {
        case "kind": next.kind = nil
        case "genres": next.genres = nil
        case "years": next.yearFrom = nil; next.yearTo = nil
        case "length": next.runtimeMin = nil; next.runtimeMax = nil
        case "contentRatings": next.contentRatings = nil
        case "people": next.people = nil
        case "watched": next.watched = nil
        case "sort": next.sort = nil; next.order = nil
        case "titles": next.titles = nil
        default: break
        }
        return next
    }
}

/// One part of what a question was read as, a chip each.
public struct AskPart: Hashable, Sendable, Identifiable {
    /// kind, genres, years, length, contentRatings, people, watched, sort or titles.
    public var part: String
    /// "Genre"; empty for a part whose value says it all ("Not watched by you").
    public var label: String
    public var value: String

    public var id: String { part }

    public init(part: String, label: String, value: String) {
        self.part = part
        self.label = label
        self.value = value
    }

    /// The chip can come off.
    public var removable: Bool { AskFilter.removable.contains(part) }
}

/// With nothing fitting: a part whose removal finds something, and how much.
public struct AskWiden: Hashable, Sendable {
    public var part: String
    public var label: String
    public var total: Int

    public init(part: String, label: String, total: Int) {
        self.part = part
        self.label = label
        self.total = total
    }
}

/// A question's answer (POST /api/ask and /api/ask/filter).
public struct AskAnswer: Hashable, Sendable {
    public enum Outcome: Hashable, Sendable {
        /// Titles fit.
        case results
        /// It was understood and nothing fits every part: ``AskAnswer/widen`` says what would.
        case none
        /// It couldn't be read as a filter (or the call failed): the titles are plain matches for its words.
        case unclear

        public init(server: String) {
            switch server {
            case "results": self = .results
            case "none": self = .none
            default: self = .unclear
            }
        }
    }

    public var question: String
    public var outcome: Outcome
    public var parts: [AskPart]
    public var filter: AskFilter?
    public var items: [BrowseItem]
    public var total: Int
    public var widen: [AskWiden]
    /// Unclear because the call failed: why.
    public var failure: AIFailure?

    public init(question: String, outcome: Outcome, parts: [AskPart] = [], filter: AskFilter? = nil, items: [BrowseItem] = [], total: Int = 0,
                widen: [AskWiden] = [], failure: AIFailure? = nil) {
        self.question = question
        self.outcome = outcome
        self.parts = parts
        self.filter = filter
        self.items = items
        self.total = total
        self.widen = widen
        self.failure = failure
    }
}

// MARK: - Tonight

/// Tonight's state for the person.
public enum TonightState: String, Hashable, Sendable {
    /// They have Tonight and it is off: nothing is drawn on Home.
    case off
    /// It is off and they haven't answered the offer: Home offers to turn it on.
    case offer
    /// The picks.
    case on
    /// Today's picks couldn't be made, and the last ones are kept.
    case stale

    public init(server: String) { self = TonightState(rawValue: server) ?? .off }
}

/// What Home's Tonight row (``ScreenRow/tonight``) and getTonight say beside the picks.
public struct TonightInfo: Hashable, Sendable {
    public var state: TonightState
    /// "2026-12-11": the day the picks were made for, in the server's time zone.
    public var day: String?
    public var evening: Bool
    /// Stale: why today's picks couldn't be made.
    public var failure: AIFailure?
    public var pickedAt: Date?
    /// The most titles a day's picks are chosen from; nil from a server that doesn't say.
    public var sendsTitles: Int?
    /// The most titles finished lately sent with them.
    public var sendsFinished: Int?
    /// Worth asking for: up to four titles the library lacks, found on
    /// TMDB, with where each request stands. Empty unless requests are on
    /// for the person; never one in the library or asked for by them.
    public var asks: [TonightAsk]

    public init(state: TonightState, day: String? = nil, evening: Bool = false, failure: AIFailure? = nil, pickedAt: Date? = nil,
                sendsTitles: Int? = nil, sendsFinished: Int? = nil, asks: [TonightAsk] = []) {
        self.state = state
        self.day = day
        self.evening = evening
        self.failure = failure
        self.pickedAt = pickedAt
        self.sendsTitles = sendsTitles
        self.sendsFinished = sendsFinished
        self.asks = asks
    }
}

/// One of Tonight's titles worth asking for: TMDB's, through the server,
/// with why it was suggested.
public struct TonightAsk: Hashable, Sendable, Identifiable {
    public var title: Requestable
    /// Why it was suggested, at most 14 words. Made by AI.
    public var reason: String

    public init(title: Requestable, reason: String) {
        self.title = title
        self.reason = reason
    }

    public var id: String { title.id }
}

/// The person's Tonight (GET and PUT /api/me/tonight).
public struct Tonight: Hashable, Sendable {
    public var info: TonightInfo
    /// About twelve, each with its reason (``BrowseItem/reason``).
    public var picks: [BrowseItem]

    public init(info: TonightInfo, picks: [BrowseItem] = []) {
        self.info = info
        self.picks = picks
    }
}

// MARK: - Questions while watching

/// The questions the player offers; `own` is one typed or spoken.
public enum SceneQuestion: String, Hashable, Sendable, CaseIterable {
    case who, happened, missed, own

    /// The three asked with a press.
    public static let offered: [SceneQuestion] = [.who, .happened, .missed]
}

/// Where a person is on the frame, as fractions of it, when the model said.
public struct SceneBox: Hashable, Sendable {
    public var x: Double
    public var y: Double
    public var width: Double
    public var height: Double

    public init(x: Double, y: Double, width: Double, height: Double) {
        self.x = x
        self.y = y
        self.width = width
        self.height = height
    }
}

/// Someone in the shot.
public struct ScenePerson: Hashable, Sendable, Identifiable {
    /// 1, 2, 3 from the left: drawn on the frame and beside their lines.
    public var number: Int
    /// Who they are in the shot, by what they wear and do.
    public var description: String
    /// The character, when the dialogue or the scene supports it.
    public var character: String?
    /// Who plays them, from the cast list once the character is known.
    public var actor: String?
    /// How it knows who this is.
    public var how: String?
    /// The character's story so far, up to the moment.
    public var story: String?
    public var box: SceneBox?

    public var id: Int { number }

    public init(number: Int, description: String, character: String? = nil, actor: String? = nil, how: String? = nil, story: String? = nil, box: SceneBox? = nil) {
        self.number = number
        self.description = description
        self.character = character
        self.actor = actor
        self.how = how
        self.story = story
        self.box = box
    }
}

/// Who is in the film or episode, when it can't tell which is which.
public struct SceneCast: Hashable, Sendable {
    public var character: String
    public var actor: String

    public init(character: String, actor: String) {
        self.character = character
        self.actor = actor
    }
}

/// What was sent to make an answer.
public struct SceneMadeFrom: Hashable, Sendable {
    public enum Subtitles: String, Hashable, Sendable {
        case file, downloaded, none
    }

    /// One frame was sent.
    public var picture: Bool
    public var subtitles: Subtitles
    public var cast: Bool
    /// Summaries of earlier episodes.
    public var summaries: Int
    /// No subtitles to read: the answer had less to go on.
    public var lessToGoOn: Bool
    /// The file's subtitles are pictures, which can't be read as text.
    public var pictureSubtitles: Bool

    public init(picture: Bool = true, subtitles: Subtitles = .file, cast: Bool = true, summaries: Int = 0, lessToGoOn: Bool = false, pictureSubtitles: Bool = false) {
        self.picture = picture
        self.subtitles = subtitles
        self.cast = cast
        self.summaries = summaries
        self.lessToGoOn = lessToGoOn
        self.pictureSubtitles = pictureSubtitles
    }
}

/// An answer about a moment (POST /api/files/{id}/questions).
public struct SceneAnswer: Hashable, Sendable {
    public enum Outcome: Hashable, Sendable {
        case answer
        /// It can't tell: ``SceneAnswer/text`` says so and ``SceneAnswer/cast`` lists who is in it.
        case unsure
        /// Nothing was made: ``SceneAnswer/failure`` says why.
        case failed

        public init(server: String) {
            switch server {
            case "answer": self = .answer
            case "unsure": self = .unsure
            default: self = .failed
            }
        }
    }

    public var outcome: Outcome
    public var question: SceneQuestion
    /// The moment it answers about, where the frame was taken.
    public var positionMs: Int
    /// The answer, as plain text.
    public var text: String
    public var people: [ScenePerson]
    public var cast: [SceneCast]
    public var madeFrom: SceneMadeFrom
    /// The frame's path on the server, to draw the people's numbers on; nil when no picture was used.
    public var frame: String?
    public var frameWidth: Int?
    public var frameHeight: Int?
    public var failure: AIFailure?

    public init(outcome: Outcome, question: SceneQuestion, positionMs: Int, text: String = "", people: [ScenePerson] = [], cast: [SceneCast] = [],
                madeFrom: SceneMadeFrom = SceneMadeFrom(), frame: String? = nil, frameWidth: Int? = nil, frameHeight: Int? = nil, failure: AIFailure? = nil) {
        self.outcome = outcome
        self.question = question
        self.positionMs = positionMs
        self.text = text
        self.people = people
        self.cast = cast
        self.madeFrom = madeFrom
        self.frame = frame
        self.frameWidth = frameWidth
        self.frameHeight = frameHeight
        self.failure = failure
    }
}

/// A question about a moment, as the player asks it.
public struct SceneAsk: Hashable, Sendable {
    public var fileID: Int
    public var question: SceneQuestion
    /// `own`: the words.
    public var text: String?
    public var positionMs: Int
    /// The episode being watched, for a file that holds more than one.
    public var episodeID: Int?
    /// The subtitles showing, when some are.
    public var subtitleLanguage: String?

    public init(fileID: Int, question: SceneQuestion, text: String? = nil, positionMs: Int, episodeID: Int? = nil, subtitleLanguage: String? = nil) {
        self.fileID = fileID
        self.question = question
        self.text = text
        self.positionMs = positionMs
        self.episodeID = episodeID
        self.subtitleLanguage = subtitleLanguage
    }
}

// MARK: - The repository

/// What changed in the person's AI, by the server's event.
public enum AIChange: Hashable, Sendable {
    /// ai.changed: a key, a switch or the server's AI changed: read the status again.
    case status
    /// recap.changed: that show's recap was made, failed or reported.
    case recap(showID: Int)
    /// tonight.changed: new picks, or Tonight turned on or off.
    case tonight
    /// The event stream came back and some may have been missed.
    case all
}

/// The AI features on the server in use, as the signed-in person (API level
/// 44). Below that level nothing here is called and no entry point shows.
/// Methods throw ``APIError``; a feature the person can't use is a 403 whose
/// ``APIError/aiUnavailable`` is true, and the status is read again. A call
/// that failed at the provider is not thrown: it comes back as a failure in
/// the reply.
@MainActor
public protocol AIRepository: AnyObject {
    /// Signed in to a server at API level 44.
    var available: Bool { get }
    /// The server and person signed in, "<server id>:<user id>"; nil when nobody is.
    var contextID: String? { get }

    /// GET /api/ai.
    func status() async throws -> AIStatus
    /// GET /api/me/ai.
    func mine() async throws -> MyAI
    /// PUT /api/me/ai: the switches to change, by feature.
    func setSwitches(_ switches: [String: Bool]) async throws -> MyAI
    /// POST /api/me/ai/key/check: the key goes to the server and is kept nowhere here.
    func checkKey(provider: AIProvider, key: String) async throws -> AIKeyCheck
    /// PUT /api/me/ai/key.
    func saveKey(provider: AIProvider, key: String, model: String) async throws -> MyAI
    /// GET /api/me/ai/key/models.
    func keyModels() async throws -> [AIModelChoice]
    /// PUT /api/me/ai/key/model.
    func setModel(_ id: String) async throws -> MyAI
    /// POST /api/me/ai/key/recheck.
    func recheckKey() async throws -> MyAI
    /// DELETE /api/me/ai/key.
    func removeKey() async throws -> MyAI

    /// GET /api/shows/{id}/recap: makes nothing.
    func recap(showID: Int, language: String?) async throws -> ShowRecap
    /// POST /api/shows/{id}/recap: makes it, a call to the provider.
    func makeRecap(showID: Int, language: String?) async throws -> ShowRecap

    /// POST /api/ask: a call to the provider.
    func ask(_ question: String, language: String?) async throws -> AskAnswer
    /// POST /api/ask/filter: an answer's filter with a part taken off, no call to the provider.
    func filter(_ filter: AskFilter, question: String, language: String?) async throws -> AskAnswer

    /// GET /api/me/tonight.
    func tonight() async throws -> Tonight
    /// PUT /api/me/tonight: on, or off (Not now).
    func setTonight(_ on: Bool) async throws -> Tonight

    /// POST /api/files/{id}/questions: a call to the provider.
    func askAboutScene(_ ask: SceneAsk, language: String?) async throws -> SceneAnswer
    /// The answer's frame on the server in use, loaded by the image loader with the sign-in.
    func frameURL(_ path: String) -> URL?

    /// The server's AI events, and a reconnect.
    func changes() -> AsyncStream<AIChange>
}

extension APIError {
    /// The problem type a refusal named (the end of its address), when it named one.
    public var aiUnavailable: Bool { status == 403 && problemType?.hasSuffix("/ai-unavailable") == true }
}

/// No AI: below API level 44, on the fakes that predate it, and for another server's services.
@MainActor
public final class UnavailableAI: AIRepository {
    public init() {}
    public var available: Bool { false }
    public var contextID: String? { nil }
    private func refuse<T>() throws -> T { throw APIError(status: 404, message: "This server has no AI features.") }
    public func status() async throws -> AIStatus { .off }
    public func mine() async throws -> MyAI { try refuse() }
    public func setSwitches(_ switches: [String: Bool]) async throws -> MyAI { try refuse() }
    public func checkKey(provider: AIProvider, key: String) async throws -> AIKeyCheck { try refuse() }
    public func saveKey(provider: AIProvider, key: String, model: String) async throws -> MyAI { try refuse() }
    public func keyModels() async throws -> [AIModelChoice] { try refuse() }
    public func setModel(_ id: String) async throws -> MyAI { try refuse() }
    public func recheckKey() async throws -> MyAI { try refuse() }
    public func removeKey() async throws -> MyAI { try refuse() }
    public func recap(showID: Int, language: String?) async throws -> ShowRecap { try refuse() }
    public func makeRecap(showID: Int, language: String?) async throws -> ShowRecap { try refuse() }
    public func ask(_ question: String, language: String?) async throws -> AskAnswer { try refuse() }
    public func filter(_ filter: AskFilter, question: String, language: String?) async throws -> AskAnswer { try refuse() }
    public func tonight() async throws -> Tonight { try refuse() }
    public func setTonight(_ on: Bool) async throws -> Tonight { try refuse() }
    public func askAboutScene(_ ask: SceneAsk, language: String?) async throws -> SceneAnswer { try refuse() }
    public func frameURL(_ path: String) -> URL? { nil }
    public func changes() -> AsyncStream<AIChange> { AsyncStream { $0.finish() } }
}
