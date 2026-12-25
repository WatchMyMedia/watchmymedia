import Foundation
import WMMModel

/// The AI features on the fakes (API level 44, `-fakesAI <state>`): every
/// name, title and answer is made up, and no key is real. `setup` is whose
/// key the person uses (their own by default); `failure` makes every call
/// that reaches the provider answer with that failure, drawn in place
/// (`-fakesAIFails limit|key-refused|provider|declined`); `tonight` is
/// Home's Tonight row (`-fakesTonight on|offer|stale|off`).
/// `-fakesAIWaits [seconds]` makes a question (about a moment, or to the
/// library) wait 12 s, or that many, before its answer, as a slow model
/// does, so the wait and its "still working" line can be seen.
///
/// A key checks as the boards draw it: one that starts "bad" is refused,
/// "broke" has no credit and "offline" can't be reached; any other works.
/// Asking with "nothing" in the words finds nothing; "unclear" can't be
/// read. A question to the player with "unsure" in it can't tell who is who.
@MainActor
public final class FakeAIRepository: AIRepository {
    public enum Setup: String, CaseIterable, Sendable {
        case own, server, none, failing, noaccess, off
    }

    public var setup: Setup
    public var failure: AIFailure.Reason?
    public var tonightState: TonightState
    /// The next recap made stays making until ``finishRecap(showID:)``.
    public var holdsRecap = false
    /// Recaps run far past a screen, to read on by scrolling.
    public var longRecaps = false
    /// Questions wait unanswered until ``releaseAnswers()``, as a slow model's do.
    public var holdsAnswers = false
    /// How long a question waits before its answer.
    public var answerDelay: Duration?
    /// The next feature call is refused as no longer there for the person.
    public var refusesNext = false
    /// The next call fails with this, as a server that couldn't be reached or refused would.
    public var failsNext: APIError?
    /// Calls made, in order ("status", "ask:…", "makeRecap:100"…), so a test can tell what reached the server.
    public private(set) var calls: [String] = []

    public static let admin = "Robin"
    /// The show the fakes' recaps and Continue watching's first episode are of.
    public static let recapShow = 100

    private let servers: FakeServerRepository?
    private let now: Date
    private var switches: [AIFeature: Bool] = [.scene: true, .recap: true, .ask: true, .tonight: false]
    private var ownKey: AIOwnKey?
    private var recaps: [Int: ShowRecap] = [:]
    private var listeners: [UUID: AsyncStream<AIChange>.Continuation] = [:]
    private var held: [CheckedContinuation<Void, Never>] = []

    public init(servers: FakeServerRepository? = nil, setup: Setup = .own, failure: AIFailure.Reason? = nil, tonight: TonightState = .on, now: Date = .now) {
        self.servers = servers
        self.setup = setup
        self.failure = failure
        tonightState = tonight
        self.now = now
        if tonight == .on || tonight == .stale { switches[.tonight] = true }
        if setup == .own || setup == .failing { ownKey = Self.key(now: now, refused: setup == .failing) }
    }

    /// The setup the launch arguments ask for, nil without `-fakesAI`.
    public static func from(_ arguments: [String], servers: FakeServerRepository?) -> FakeAIRepository? {
        guard let i = arguments.firstIndex(of: "-fakesAI") else { return nil }
        func value(_ name: String) -> String? {
            guard let at = arguments.firstIndex(of: name), arguments.indices.contains(at + 1), !arguments[at + 1].hasPrefix("-") else { return nil }
            return arguments[at + 1]
        }
        let setup = arguments.indices.contains(i + 1) ? Setup(rawValue: arguments[i + 1]) ?? .own : .own
        let fails = value("-fakesAIFails").map(AIFailure.Reason.init(server:))
        let tonight = value("-fakesTonight").map(TonightState.init(server:)) ?? .on
        let fake = FakeAIRepository(servers: servers, setup: setup, failure: fails, tonight: tonight)
        fake.holdsRecap = arguments.contains("-fakesRecapMaking")
        fake.longRecaps = arguments.contains("-fakesRecapLong")
        if arguments.contains("-fakesAIWaits") {
            fake.answerDelay = .seconds(value("-fakesAIWaits").flatMap(Int.init) ?? 12)
        }
        return fake
    }

    /// Answers the questions held so far, and those asked from now on.
    public func releaseAnswers() {
        holdsAnswers = false
        let waiting = held
        held = []
        for question in waiting { question.resume() }
    }

    /// A question waits as ``holdsAnswers`` and ``answerDelay`` say.
    private func waitAsAModelDoes() async {
        if holdsAnswers { await withCheckedContinuation { held.append($0) } }
        if let answerDelay { try? await Task.sleep(for: answerDelay) }
    }

    static func key(now: Date, refused: Bool, provider: AIProvider = .anthropic, last4: String = "7Q2f", model: String = "Claude Opus 5.5") -> AIOwnKey {
        AIOwnKey(provider: provider.rawValue, providerName: name(provider),
                 model: models(provider).first { $0.name == model }?.id ?? model.lowercased().replacingOccurrences(of: " ", with: "-"),
                 modelName: model, last4: last4, addedAt: now - 9 * 86_400, lastUsedAt: refused ? nil : now - 2 * 3_600,
                 refused: refused, refusedAt: refused ? now - 3 * 3_600 : nil, refusal: refused ? "refused" : nil)
    }

    static func name(_ p: AIProvider) -> String {
        switch p {
        case .anthropic: "Anthropic"
        case .openai: "OpenAI"
        case .google: "Google"
        }
    }

    public var available: Bool {
        guard let servers else { return true }
        return ServerFeatures(apiLevel: servers.current?.server.apiLevel).ai && servers.currentUser != nil
    }

    public var contextID: String? {
        guard let servers else { return "fake:1" }
        guard let current = servers.current, let user = servers.currentUser else { return nil }
        return "\(current.id):\(user.id)"
    }

    private func refuseIfAsked() throws {
        if let failure = failsNext {
            failsNext = nil
            throw failure
        }
        guard refusesNext else { return }
        refusesNext = false
        setup = .noaccess
        throw APIError(status: 403, message: "AI features are off for your account.", problemType: "https://watchmy.media/problems/ai-unavailable")
    }

    private var failed: AIFailure? {
        guard let failure else { return nil }
        let whose: AIKeyOwner = setup == .server ? .server : .own
        let until = Calendar.current.date(byAdding: .day, value: 20, to: now)
        switch failure {
        case .limit: return AIFailure(reason: .limit, providerName: "Anthropic", until: until, whose: whose)
        case .keyRefused: return AIFailure(reason: .keyRefused, providerName: "Anthropic", whose: whose)
        case .provider: return AIFailure(reason: .provider, detail: "Anthropic didn’t answer within 30 seconds.", providerName: "Anthropic", whose: whose)
        case .declined: return AIFailure(reason: .declined, providerName: "Anthropic", whose: whose)
        case .other(let s): return AIFailure(reason: .other(s), detail: "Something went wrong at the provider.", whose: whose)
        }
    }

    // MARK: Status

    private var state: AIState {
        switch setup {
        case .own: .own
        case .server: .server
        case .none: .none
        case .failing: .failing
        case .noaccess: .noaccess
        case .off: .off
        }
    }

    private var keyInUse: AIKeyInUse? {
        switch setup {
        case .own, .failing:
            let k = ownKey ?? Self.key(now: now, refused: setup == .failing)
            return AIKeyInUse(whose: .own, provider: k.provider, providerName: k.providerName, model: k.model, modelName: k.modelName, pictures: k.pictures)
        case .server:
            return AIKeyInUse(whose: .server, provider: "anthropic", providerName: "Anthropic", model: "claude-sonnet-5-5", modelName: "Claude Sonnet 5.5", pictures: true)
        case .none, .noaccess, .off:
            return nil
        }
    }

    private var statusNow: AIStatus {
        guard setup != .off, setup != .noaccess else { return AIStatus(state: state, features: [], admin: Self.admin) }
        let usable = setup == .own || setup == .server
        let features = AIFeature.allCases.map { f in
            let on = switches[f] ?? false
            let reason: String? = !usable ? (setup == .failing ? "key-refused" : "no-key") : on ? nil : "turned-off"
            return AIFeatureStatus(feature: f.rawValue, available: usable && on, reason: reason)
        }
        let share = setup == .server ? AIShare(usedPercent: 18, until: Calendar.current.date(byAdding: .day, value: 20, to: now) ?? now) : nil
        return AIStatus(state: state, features: features, key: keyInUse, share: share, admin: Self.admin)
    }

    public func status() async throws -> AIStatus {
        calls.append("status")
        return statusNow
    }

    public func mine() async throws -> MyAI {
        calls.append("mine")
        return mineNow
    }

    private var mineNow: MyAI {
        let sends: [AIFeature: (String, String?)] = [
            .scene: ("one picture, the subtitles so far and the cast", nil),
            .recap: ("that show’s episode summaries up to your place", nil),
            .ask: ("your question", "titles or what you watched"),
            .tonight: ("150 titles and the last 30 you finished", nil),
        ]
        let list = setup == .off || setup == .noaccess ? [] : [AIFeature.ask, .recap, .scene, .tonight].map {
            AISwitch(feature: $0.rawValue, on: switches[$0] ?? false, sends: sends[$0]!.0, notSent: sends[$0]!.1)
        }
        return MyAI(status: statusNow, ownKeysAllowed: true, serverKey: setup == .server || setup == .own, switches: list,
                    ownKey: setup == .own || setup == .failing ? ownKey : nil)
    }

    public func setSwitches(_ changes: [String: Bool]) async throws -> MyAI {
        calls.append("setSwitches:" + changes.keys.sorted().map { "\($0)=\(changes[$0]!)" }.joined(separator: ","))
        try refuseIfAsked()
        await FakeLatency.wait()
        for (name, on) in changes { if let f = AIFeature(rawValue: name) { switches[f] = on } }
        notify(.status)
        return mineNow
    }

    public func checkKey(provider: AIProvider, key: String) async throws -> AIKeyCheck {
        calls.append("checkKey:\(provider.rawValue)")
        try refuseIfAsked()
        await FakeLatency.wait()
        let name = Self.name(provider)
        if key.hasPrefix("bad") { return AIKeyCheck(ok: false, problem: "refused", provider: provider.rawValue, providerName: name) }
        if key.hasPrefix("broke") { return AIKeyCheck(ok: false, problem: "no-credit", provider: provider.rawValue, providerName: name) }
        if key.hasPrefix("offline") { return AIKeyCheck(ok: false, problem: "unreachable", provider: provider.rawValue, providerName: name) }
        return AIKeyCheck(ok: true, provider: provider.rawValue, providerName: name, models: Self.models(provider))
    }

    static func models(_ p: AIProvider) -> [AIModelChoice] {
        switch p {
        case .anthropic:
            [AIModelChoice(id: "claude-opus-5-5", name: "Claude Opus 5.5", suggested: true, note: "The most able; costs the most."),
             AIModelChoice(id: "claude-sonnet-5-5", name: "Claude Sonnet 5.5", note: "Quick and able; costs less."),
             AIModelChoice(id: "claude-haiku-5-5", name: "Claude Haiku 5.5", note: "The quickest; costs the least.")]
        case .openai:
            [AIModelChoice(id: "fake-gpt-large", name: "GPT Large", suggested: true), AIModelChoice(id: "fake-gpt-text", name: "GPT Text", pictures: false)]
        case .google:
            [AIModelChoice(id: "fake-gemini-pro", name: "Gemini Pro", suggested: true), AIModelChoice(id: "fake-gemini-lite", name: "Gemini Lite")]
        }
    }

    public func saveKey(provider: AIProvider, key: String, model: String) async throws -> MyAI {
        calls.append("saveKey:\(provider.rawValue):\(model)")
        try refuseIfAsked()
        await FakeLatency.wait()
        let name = Self.models(provider).first { $0.id == model }?.name ?? model
        ownKey = Self.key(now: now, refused: false, provider: provider, last4: String(key.suffix(4)), model: name)
        ownKey?.lastUsedAt = nil
        setup = .own
        notify(.status)
        return mineNow
    }

    public func keyModels() async throws -> [AIModelChoice] {
        calls.append("keyModels")
        try refuseIfAsked()
        await FakeLatency.wait()
        return Self.models(AIProvider(rawValue: ownKey?.provider ?? "anthropic") ?? .anthropic)
    }

    /// Changes the key's model; the key stays as it is.
    public func setModel(_ id: String) async throws -> MyAI {
        calls.append("setModel:\(id)")
        try refuseIfAsked()
        await FakeLatency.wait()
        if let p = AIProvider(rawValue: ownKey?.provider ?? ""), let m = Self.models(p).first(where: { $0.id == id }) {
            ownKey?.model = m.id
            ownKey?.modelName = m.name
            ownKey?.pictures = m.pictures
            notify(.status)
        }
        return mineNow
    }

    public func recheckKey() async throws -> MyAI {
        calls.append("recheckKey")
        try refuseIfAsked()
        await FakeLatency.wait()
        if setup == .failing {
            setup = .own
            ownKey = Self.key(now: now, refused: false)
        }
        notify(.status)
        return mineNow
    }

    public func removeKey() async throws -> MyAI {
        calls.append("removeKey")
        try refuseIfAsked()
        await FakeLatency.wait()
        ownKey = nil
        setup = .server
        notify(.status)
        return mineNow
    }

    // MARK: Recap

    private func place(_ showID: Int) -> RecapEpisode? {
        switch showID {
        case Self.recapShow: RecapEpisode(episodeID: 100_036, season: 3, episode: 6, title: "Slack Water")
        case 101: RecapEpisode(episodeID: 101_014, season: 1, episode: 4, title: "Episode 4")
        default: nil
        }
    }

    public func recap(showID: Int, language: String?) async throws -> ShowRecap {
        calls.append("recap:\(showID)")
        try refuseIfAsked()
        if let kept = recaps[showID] { return kept }
        return ShowRecap(state: .none, upTo: place(showID), lastWatchedAt: place(showID).map { _ in now - 21 * 86_400 }, summaries: 18)
    }

    public func makeRecap(showID: Int, language: String?) async throws -> ShowRecap {
        calls.append("makeRecap:\(showID)")
        try refuseIfAsked()
        await FakeLatency.wait()
        let upTo = place(showID)
        let last = upTo.map { _ in now - 21 * 86_400 }
        if let failed {
            let recap = ShowRecap(state: .failed, upTo: upTo, failure: failed, lastWatchedAt: last, summaries: 18)
            recaps[showID] = recap
            return recap
        }
        if holdsRecap {
            holdsRecap = false
            let recap = ShowRecap(state: .making, upTo: upTo, lastWatchedAt: last, summaries: 18)
            recaps[showID] = recap
            return recap
        }
        return finished(showID)
    }

    @discardableResult
    private func finished(_ showID: Int) -> ShowRecap {
        let upTo = place(showID)
        let recap = ShowRecap(
            state: .ready,
            story: longRecaps ? Self.longStory : "The harbour has been closed since the storm, and the town blames the pilots. Maren Voss, back from the mainland, finds the channel markers were moved before the storm, not by it. Her brother Tobias keeps the boatyard going on borrowed money and won’t say from whom. The harbourmaster’s ledger goes missing the night Maren asks to see it, and the only witness, an old ferryman, will talk only to her.",
            lastTime: "Maren follows the ferryman to the breakwater at low tide and finds a marker buoy chained under the pier. Tobias sees her there and says nothing.",
            upTo: upTo, lastWatchedAt: upTo.map { _ in now - 21 * 86_400 }, madeAt: now, summaries: 18
        )
        recaps[showID] = recap
        return recap
    }

    /// A recap held as making is made now, and recap.changed says so.
    public func finishRecap(showID: Int) {
        finished(showID)
        notify(.recap(showID: showID))
    }

    // MARK: Ask the library

    private static let readAs: [AskPart] = [
        AskPart(part: "kind", label: "Kind", value: "Movies"),
        AskPart(part: "genres", label: "Genre", value: "Comedy"),
        AskPart(part: "years", label: "Years", value: "1990 to 1999"),
        AskPart(part: "length", label: "Length", value: "Under 1 h 40"),
        AskPart(part: "watched", label: "", value: "Not watched by you"),
    ]

    private static let fullFilter = AskFilter(kind: "movie", genres: ["Comedy"], yearFrom: 1990, yearTo: 1999, runtimeMax: 100, watched: "unwatched", sort: "rating", order: "desc")

    private func answer(_ filter: AskFilter, question: String) -> AskAnswer {
        var parts: [AskPart] = []
        if filter.kind != nil { parts.append(Self.readAs[0]) }
        if filter.genres != nil { parts.append(Self.readAs[1]) }
        if filter.yearFrom != nil || filter.yearTo != nil { parts.append(Self.readAs[2]) }
        if filter.runtimeMax != nil || filter.runtimeMin != nil { parts.append(Self.readAs[3]) }
        if filter.watched != nil { parts.append(Self.readAs[4]) }
        // Each part taken off lets two more titles in.
        let count = min(FakeData.movies.count, 7 + (Self.readAs.count - parts.count) * 2)
        let items = Array(FakeData.movies.sorted { ($0.rating ?? 0) > ($1.rating ?? 0) }.prefix(count))
        return AskAnswer(question: question, outcome: .results, parts: parts, filter: filter, items: items, total: items.count)
    }

    public func ask(_ question: String, language: String?) async throws -> AskAnswer {
        calls.append("ask:\(question)")
        try refuseIfAsked()
        await FakeLatency.wait()
        await waitAsAModelDoes()
        let plain = FakeData.movies.filter { movie in question.split(separator: " ").contains { movie.title.localizedCaseInsensitiveContains($0) && $0.count > 3 } }
        if let failed { return AskAnswer(question: question, outcome: .unclear, items: plain, total: plain.count, failure: failed) }
        if question.localizedCaseInsensitiveContains("unclear") { return AskAnswer(question: question, outcome: .unclear, items: plain, total: plain.count) }
        if question.localizedCaseInsensitiveContains("nothing") {
            return AskAnswer(question: question, outcome: .none, parts: Self.readAs, filter: Self.fullFilter, total: 0,
                             widen: [AskWiden(part: "years", label: "Any year", total: 4), AskWiden(part: "length", label: "Any length", total: 2)])
        }
        return answer(Self.fullFilter, question: question)
    }

    public func filter(_ filter: AskFilter, question: String, language: String?) async throws -> AskAnswer {
        calls.append("filter")
        try refuseIfAsked()
        await FakeLatency.wait()
        return answer(filter, question: question)
    }

    // MARK: Tonight

    private static let reasons = [
        "Short and warm, like the comedies you finished this week.",
        "You liked the first season; the second is shorter and sharper.",
        "A slow mystery for a quiet evening, set by the sea.",
        "From the director of two films you finished lately.",
        "Under two hours, and the score is the library’s highest.",
        "Light enough for a Friday, with a cast you know.",
    ]

    public static func picks() -> [BrowseItem] {
        let titles = [FakeData.movies[3], FakeData.shows[1], FakeData.movies[6], FakeData.movies[5], FakeData.shows[5], FakeData.movies[9]]
        return titles.enumerated().map { i, item in
            var pick = item
            pick.reason = reasons[i % reasons.count]
            return pick
        }
    }

    /// The day the picks were made for: today, or yesterday when stale.
    private var tonightInfo: TonightInfo {
        let f = DateFormatter()
        f.calendar = Calendar(identifier: .gregorian)
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "yyyy-MM-dd"
        let stale = tonightState == .stale
        let day = stale ? now - 86_400 : now
        return TonightInfo(state: tonightState, day: tonightState == .offer || tonightState == .off ? nil : f.string(from: day), evening: true,
                           failure: stale ? AIFailure(reason: .provider, detail: "Anthropic didn’t answer in time.", providerName: "Anthropic", whose: .own) : nil,
                           pickedAt: tonightState == .offer || tonightState == .off ? nil : day, sendsTitles: 150, sendsFinished: 30,
                           asks: tonightState == .on || tonightState == .stale ? asks : [])
    }

    /// Worth asking for: the fake requests' catalogue's titles, so Request
    /// opens its sheet on them. One asked for by someone else, one coming in.
    private var asks: [TonightAsk] {
        let alex = RequestState(id: 12, status: .pending, requestedBy: "Alex", mine: false, createdAt: now - 5 * 3600)
        return [
            TonightAsk(title: Requestable(mediaType: .tv, tmdbID: 71_001, title: "Harbourside", year: 2019,
                                          overview: "Two sisters reopen their late mother’s seafront guesthouse.", state: .requestable, seasons: [
                                              RequestableSeason(number: 1, name: "Season 1", episodeCount: 8, state: .missing),
                                              RequestableSeason(number: 2, name: "Season 2", episodeCount: 8, state: .missing),
                                          ]),
                       reason: "Short seasons with the seaside warmth of the shows you finish."),
            TonightAsk(title: Requestable(mediaType: .movie, tmdbID: 72_001, title: "Harbor Ghosts", year: 2024,
                                          overview: "A lighthouse keeper’s daughter hears voices on a silent channel.", state: .requestable),
                       reason: "A slow ghost story, like the last two you finished."),
            TonightAsk(title: Requestable(mediaType: .movie, tmdbID: 72_002, title: "The Harbour Keeper", year: 1987,
                                          overview: "A keeper who never left his rock is asked to leave it.", state: .requested, request: alex),
                       reason: "Quiet and patient, as the films you rate highest are."),
            TonightAsk(title: Requestable(mediaType: .tv, tmdbID: 71_002, title: "Harbor Bells", year: 2016,
                                          overview: "A bell foundry on the estuary casts its last commission.", state: .downloading),
                       reason: "One more small-town drama, coming in already."),
        ]
    }

    /// Home's Tonight row, after Continue watching: the picks, or the offer; nil when off or AI isn't there.
    public func homeRow() -> ScreenRow? {
        guard available, setup == .own || setup == .server else { return nil }
        switch tonightState {
        case .off: return nil
        case .offer: return ScreenRow(id: "tonight", style: .offer, title: "Tonight", tonight: tonightInfo)
        case .on, .stale:
            return ScreenRow(id: "list:9200", style: .wide, title: "Tonight", subtitle: "Picked by AI from 150 titles you could watch and the last 30 you finished",
                             items: Self.picks(), source: RowSource(kind: "tonight", name: "AI"), listID: 9200, tonight: tonightInfo)
        }
    }

    public func tonight() async throws -> Tonight {
        calls.append("tonight")
        return Tonight(info: tonightInfo, picks: tonightState == .on || tonightState == .stale ? Self.picks() : [])
    }

    public func setTonight(_ on: Bool) async throws -> Tonight {
        calls.append("setTonight:\(on)")
        try refuseIfAsked()
        await FakeLatency.wait()
        switches[.tonight] = on
        tonightState = on ? .on : .off
        notify(.tonight)
        notify(.status)
        return try await tonight()
    }

    // MARK: Questions while watching

    public func askAboutScene(_ ask: SceneAsk, language: String?) async throws -> SceneAnswer {
        calls.append("scene:\(ask.question.rawValue):\(ask.positionMs)")
        try refuseIfAsked()
        await FakeLatency.wait()
        await waitAsAModelDoes()
        let frame = FakeBackdrops.path(for: "Harbor Lights")
        if let failed { return SceneAnswer(outcome: .failed, question: ask.question, positionMs: ask.positionMs, failure: failed) }
        let cast = [SceneCast(character: "Maren Voss", actor: "Ines Calder"), SceneCast(character: "Tobias Voss", actor: "Okon Bassey")]
        if ask.text?.localizedCaseInsensitiveContains("unsure") == true {
            return SceneAnswer(outcome: .unsure, question: ask.question, positionMs: ask.positionMs,
                               text: "It can’t tell who is who in this shot: the faces are turned away.", cast: cast, frame: frame, frameWidth: 1280, frameHeight: 720)
        }
        if ask.text?.localizedCaseInsensitiveContains("long") == true {
            return SceneAnswer(outcome: .answer, question: ask.question, positionMs: ask.positionMs, text: Self.longAnswer,
                               madeFrom: SceneMadeFrom(summaries: 4), frame: frame, frameWidth: 1280, frameHeight: 720)
        }
        switch ask.question {
        case .who:
            return SceneAnswer(
                outcome: .answer, question: .who, positionMs: ask.positionMs,
                text: "Maren is checking her father’s logbook against the tide tables when Tobias comes in from the quay. They haven’t been alone since she found the markers moved.",
                people: [
                    ScenePerson(number: 1, description: "In the yellow oilskin", character: "Maren Voss", actor: "Ines Calder",
                                how: "Tobias named her a moment ago.",
                                story: "The harbour pilot. She found two channel markers moved and hasn’t reported it, and is here to work out who was on the water that night.",
                                box: SceneBox(x: 0.12, y: 0.2, width: 0.25, height: 0.7)),
                    ScenePerson(number: 2, description: "By the door with the radio", character: "Tobias Voss", actor: "Okon Bassey",
                                how: "Named at 22:51.", story: "Her brother, who signed for a delivery he won’t explain. He wants answers.",
                                box: SceneBox(x: 0.58, y: 0.25, width: 0.22, height: 0.65)),
                ],
                frame: frame, frameWidth: 1280, frameHeight: 720
            )
        case .happened:
            return SceneAnswer(outcome: .answer, question: .happened, positionMs: ask.positionMs,
                               text: "Maren has just found the marker buoy chained under the pier. Tobias arrived as she was pulling it up, and neither of them has said anything yet.",
                               frame: frame, frameWidth: 1280, frameHeight: 720)
        case .missed:
            return SceneAnswer(outcome: .answer, question: .missed, positionMs: ask.positionMs,
                               text: "Since the storm: the harbourmaster’s ledger went missing, the ferryman agreed to talk only to Maren, and tonight he led her to the breakwater.",
                               madeFrom: SceneMadeFrom(summaries: 2), frame: frame, frameWidth: 1280, frameHeight: 720)
        case .own:
            return SceneAnswer(outcome: .answer, question: .own, positionMs: ask.positionMs,
                               text: "The lamp is the ferryman’s: Maren took it from his hut in the last scene.", frame: frame, frameWidth: 1280, frameHeight: 720)
        }
    }

    public func frameURL(_ path: String) -> URL? { FakeBackdrops.url(path, size: .w1280) }

    /// An answer far longer than any panel, for a question with "long" in it,
    /// so its end is reached only by scrolling. Its last sentence names itself.
    public static let longAnswer = """
        Since the storm the harbour has stayed closed, and most of the town blames the pilots for it. Maren Voss came back from the mainland for her father’s funeral and stayed when she found his logbook: the last entries put two of the channel markers in places they had never been.

        She took the logbook to the harbourmaster, who told her the storm had moved the markers and that the matter was closed. That night his ledger went missing from the office, and the only person seen on the quay was the old ferryman, who now refuses to speak to anyone but Maren.

        Tobias, her brother, has kept the boatyard going on borrowed money since their father died. He signed for a delivery the week before the storm and won’t say what it was or who sent it. When Maren asked, he left the room, and he has not been home since before dawn.

        Tonight the ferryman led Maren to the breakwater at low tide. Under the pier she found one of the missing marker buoys, chained to the piles with a new padlock. The chain is the kind the boatyard sells, and the padlock still has its price label from the chandlery in town.

        She was pulling the buoy up when Tobias came down the steps with a torch. Neither of them has said anything yet. He is looking at the chain; she is looking at him. Behind them the ferryman has gone, and the tide has turned.

        That is where the scene stands: the end of the answer.
        """

    /// A recap far longer than a screen, for `-fakesRecapLong`. Its last sentence names itself.
    static let longStory = """
        The harbour has been closed since the storm, and the town blames the pilots. Maren Voss, back from the mainland for her father’s funeral, finds his logbook and in it two channel markers placed where they had never been. The harbourmaster tells her the storm moved them and that the matter is closed.

        Her brother Tobias keeps the boatyard going on borrowed money and won’t say from whom. A delivery he signed for the week before the storm is in none of the yard’s books. When Maren asks about it, he changes the subject, and later he tells her to go back to the mainland.

        The harbourmaster’s ledger goes missing the night Maren asks to see it. The only person seen on the quay that night is an old ferryman, who has worked the crossing for forty years and who now talks only to her. He tells her the markers were moved before the storm, not by it, and that he saw a boat without lights that night.

        Maren takes her father’s logbook to the coastguard on the mainland, who says it proves nothing without the ledger. On the ferry back she meets a surveyor who has been asking the same questions for the insurers, and who has heard that the harbour is to be sold once it is declared unsafe.

        At the inquest the pilots are blamed again, and one of them, an old friend of her father’s, loses his license. Maren speaks for him and is told to sit down. Tobias is not there, and the boatyard is shut for the day.

        That is the story so far: the end of the recap.
        """

    // MARK: Events

    public func changes() -> AsyncStream<AIChange> {
        AsyncStream { continuation in
            let id = UUID()
            listeners[id] = continuation
            continuation.onTermination = { [weak self] _ in Task { @MainActor in self?.listeners[id] = nil } }
        }
    }

    /// Tells listeners what changed, as the server's events do.
    public func notify(_ change: AIChange) {
        for listener in listeners.values { listener.yield(change) }
    }
}
