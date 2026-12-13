import Foundation
import Testing
@testable import WMMData
import WMMModel

/// The AI features (API level 44), from replies shaped as api/openapi.json has them.
@Suite(.timeLimit(.minutes(1))) @MainActor struct AIRepositoryTests {
    let h = Harness()
    var ai: any AIRepository { h.services.ai }

    private func ready(level: Int = ServerFeatures.Level.ai) async throws {
        _ = try await h.signIn()
        var server = h.testServer
        server.apiLevel = level
        try await h.services.servers.select(server)
    }

    static let ownStatus = """
        { "state": "own", "admin": "Robin",
          "features": [ { "feature": "ask", "available": true }, { "feature": "recap", "available": true },
                        { "feature": "scene", "available": true }, { "feature": "tonight", "available": false, "reason": "turned-off" } ],
          "key": { "whose": "own", "provider": "anthropic", "providerName": "Anthropic", "model": "claude-opus-5-5", "modelName": "Claude Opus 5.5", "pictures": true } }
        """

    static let mine = """
        { "state": "own", "features": [ { "feature": "ask", "available": true } ], "ownKeysAllowed": true, "serverKey": true,
          "switches": [ { "feature": "ask", "on": true, "sends": "your question", "notSent": "titles or what you watched" },
                        { "feature": "tonight", "on": false, "sends": "150 titles and the last 30 you finished" } ],
          "ownKey": { "provider": "anthropic", "providerName": "Anthropic", "model": "claude-opus-5-5", "modelName": "Claude Opus 5.5",
                      "pictures": true, "forms": true, "last4": "7Q2f", "addedAt": "2026-12-01T10:00:00Z", "lastUsedAt": "2026-12-12T08:00:00Z", "state": "working" } }
        """

    static let movie = """
        { "kind": "movie", "id": 21, "libraryId": 1, "title": "Paper Moons", "year": 1994, "overview": "", "genres": ["Comedy"], "hdr": false,
          "addedAt": "2026-10-28T10:00:00Z", "isNew": false, "totalSize": 2000, "watched": false, "reason": "Short and warm. " }
        """

    @Test func belowLevel44NothingIsAskedAndAIIsOff() async throws {
        try await ready(level: ServerFeatures.Level.liveChange)
        #expect(!ai.available)
        #expect(try await ai.status() == .off)
        #expect(h.router.requests("GET /api/ai").isEmpty)
    }

    @Test func theStatusSaysWhichFeaturesThePersonHasAndWhoseKey() async throws {
        try await ready()
        #expect(ai.available)
        h.router.on("GET /api/ai", .json(Self.ownStatus))
        let status = try await ai.status()
        #expect(status.state == .own)
        #expect(status.has(.ask) && status.has(.scene) && !status.has(.tonight))
        #expect(status.status(of: .tonight)?.reason == "turned-off")
        #expect(status.key == AIKeyInUse(whose: .own, provider: "anthropic", providerName: "Anthropic", model: "claude-opus-5-5", modelName: "Claude Opus 5.5", pictures: true))
        #expect(status.admin == "Robin")
    }

    @Test func aFeatureNoLongerThereIsARefusalNamedSo() async throws {
        try await ready()
        h.router.on("POST /api/ask", .json(#"{"type":"https://watchmy.media/problems/ai-unavailable","title":"Forbidden","status":403,"detail":"Ask the library is off for your account."}"#, status: 403))
        let refusal = await #expect(throws: APIError.self) { try await ai.ask("short comedies from the nineties", language: "en") }
        #expect(refusal?.aiUnavailable == true)
        #expect(refusal?.message == "Ask the library is off for your account.")
        // Any other 403 is not.
        h.router.on("POST /api/ask", .problem(403, "Admins only."))
        let other = await #expect(throws: APIError.self) { try await ai.ask("short comedies from the nineties", language: "en") }
        #expect(other?.aiUnavailable == false)
    }

    @Test func myAIReadsTheSwitchesAndTheKeyButNeverTheKeyItself() async throws {
        try await ready()
        h.router.on("GET /api/me/ai", .json(Self.mine))
        let my = try await ai.mine()
        #expect(my.state == .own && my.ownKeysAllowed && my.serverKey)
        #expect(my.switches.map(\.feature) == ["ask", "tonight"])
        #expect(my.switches[0].notSent == "titles or what you watched")
        #expect(my.ownKey?.last4 == "7Q2f" && my.ownKey?.refused == false)

        // The key goes once, in the body of the check, and the reply carries none.
        h.router.on("POST /api/me/ai/key/check", .json(#"{ "ok": true, "provider": "openai", "providerName": "OpenAI", "models": [ { "id": "m1", "name": "Model One", "suggested": true, "pictures": false, "forms": true } ] }"#))
        let check = try await ai.checkKey(provider: .openai, key: "test-not-a-key-1234")
        #expect(check.ok && check.models.map(\.name) == ["Model One"] && check.models[0].pictures == false)
        let sent = try h.body(try h.router.last("POST /api/me/ai/key/check"))
        #expect(sent["provider"] as? String == "openai" && sent["key"] as? String == "test-not-a-key-1234")
    }

    @Test func turningASwitchSendsOnlyThatSwitchAndSaysSo() async throws {
        try await ready()
        let changes = ai.changes()
        h.router.on("PUT /api/me/ai", .json(Self.mine))
        _ = try await ai.setSwitches(["recap": false])
        let sent = try h.body(try h.router.last("PUT /api/me/ai"))
        #expect((sent["switches"] as? [String: Bool]) == ["recap": false])
        var heard: AIChange?
        for await change in changes { heard = change; break }
        #expect(heard == .status)
    }

    @Test func aRecapIsReadWithoutMakingItAndMadeOnlyWhenAsked() async throws {
        try await ready()
        h.router.on("GET /api/shows/100/recap", .json(#"{ "state": "none", "summaries": 6, "upTo": { "episodeId": 7, "seasonNumber": 3, "episodeNumber": 6, "title": "Slack Water" }, "lastWatchedAt": "2026-11-20T21:00:00Z" }"#))
        let recap = try await ai.recap(showID: 100, language: "en-GB")
        #expect(recap.state == .none && recap.summaries == 6)
        #expect(recap.upTo == RecapEpisode(episodeID: 7, season: 3, episode: 6, title: "Slack Water"))
        #expect(query(try h.router.last("GET /api/shows/100/recap"))["language"] == "en-GB")
        #expect(h.router.requests("POST /api/shows/100/recap").isEmpty)

        h.router.on("POST /api/shows/100/recap", .json(#"{ "state": "failed", "summaries": 6, "failure": { "reason": "limit", "providerName": "Anthropic", "until": "2027-01-01T00:00:00Z", "whose": "server" } }"#))
        let failed = try await ai.makeRecap(showID: 100, language: nil)
        #expect(failed.state == .failed)
        #expect(failed.failure?.reason == .limit && failed.failure?.whose == .server && failed.failure?.until != nil)
    }

    @Test func askSendsTheQuestionAndReadsWhatItWasReadAs() async throws {
        try await ready()
        h.router.on("POST /api/ask", .json("""
            { "question": "short comedies from the 90s", "outcome": "results",
              "parts": [ { "part": "genres", "label": "Genre", "value": "Comedy" }, { "part": "years", "label": "Years", "value": "1990 to 1999" } ],
              "filter": { "genres": ["Comedy"], "yearFrom": 1990, "yearTo": 1999 },
              "items": [\(Self.movie)], "total": 1, "widen": [], "requestable": [] }
            """))
        let answer = try await ai.ask("short comedies from the 90s", language: "en")
        #expect(answer.outcome == .results && answer.total == 1)
        #expect(answer.parts.map(\.label) == ["Genre", "Years"])
        #expect(answer.filter?.yearFrom == 1990 && answer.filter?.genres == ["Comedy"])
        #expect(answer.items.map(\.title) == ["Paper Moons"])
        let sent = try h.body(try h.router.last("POST /api/ask"))
        #expect(sent["question"] as? String == "short comedies from the 90s" && sent["limit"] as? Int == 24)

        // Taking a part off asks the library, not the provider.
        h.router.on("POST /api/ask/filter", .json(#"{ "question": "short comedies from the 90s", "outcome": "results", "parts": [], "items": [], "total": 0, "widen": [], "requestable": [] }"#))
        _ = try await ai.filter(answer.filter!.without("years"), question: answer.question, language: "en")
        let filter = try h.body(try h.router.last("POST /api/ask/filter"))
        let sentFilter = try #require(filter["filter"] as? [String: Any])
        #expect(sentFilter["yearFrom"] == nil && sentFilter["genres"] as? [String] == ["Comedy"])
    }

    @Test func tonightIsARowOnHomeWithItsReasons() async throws {
        try await ready()
        h.router.on("GET /api/home", .json("""
            { "continueWatching": [], "recentlyAddedShows": [], "recentlyAired": [], "recentlyAddedMovies": [], "recentlyReleased": [],
              "totals": { "movies": 1, "shows": 0, "episodes": 0, "files": 1, "totalSize": 1 },
              "rows": [
                { "id": "tonight", "style": "offer", "title": "Tonight", "tonight": { "state": "offer", "requestable": [], "sendsTitles": 150, "sendsFinished": 30 } },
                { "id": "list:9", "style": "wide", "title": "Tonight", "items": [\(Self.movie)], "listId": 9, "source": { "kind": "tonight", "name": "AI" },
                  "tonight": { "state": "stale", "day": "2026-12-11", "evening": true, "failure": { "reason": "provider", "detail": "Anthropic didn’t answer." },
                    "requestable": [
                      { "reason": "Four short seasons, warm.", "mediaType": "tv", "tmdbId": 71001, "title": "Harbourside", "year": 2019, "overview": "", "state": "requestable",
                        "seasons": [ { "number": 1, "name": "Season 1", "episodeCount": 8, "state": "missing" } ] },
                      { "reason": "Quiet and patient.", "mediaType": "movie", "tmdbId": 72002, "title": "The Harbour Keeper", "overview": "", "state": "requested",
                        "request": { "id": 12, "status": "pending", "requestedBy": "Alex", "mine": false, "seasons": [], "createdAt": "2026-12-11T09:00:00Z" } },
                      { "reason": "From a later server.", "mediaType": "movie", "tmdbId": 72003, "title": "Low Water", "overview": "", "state": "archived" }
                    ] } },
                { "id": "offer-later", "style": "offer", "title": "An offer of a later server" }
              ] }
            """))
        let home = try await h.services.library.home()
        let rows = try #require(home.rows).filter { !$0.isEmpty }
        #expect(rows.map(\.id) == ["tonight", "list:9"], "an offer the app doesn't know is left out")
        #expect(rows[0].style == .offer && rows[0].tonight?.state == .offer && rows[0].tonight?.sendsTitles == 150)
        #expect(rows[1].isTonight && rows[1].tonight?.state == .stale)
        #expect(rows[1].tonight?.failure?.detail == "Anthropic didn’t answer.")
        #expect(rows[1].items.first?.reason == "Short and warm.", "a pick's reason is its words, trimmed")
        let asks = try #require(rows[1].tonight?.asks)
        #expect(asks.map(\.title.title) == ["Harbourside", "The Harbour Keeper"], "a state the app doesn't know is left out")
        #expect(asks[0].reason == "Four short seasons, warm." && asks[0].title.mediaType == .tv && asks[0].title.seasons.count == 1)
        #expect(asks[1].title.state == .requested && asks[1].title.request?.requestedBy == "Alex" && asks[1].title.request?.mine == false)
        #expect(rows[0].tonight?.asks.isEmpty == true)
    }

    /// A slow model takes most of the server's two minutes; the app's usual
    /// limit gave up first and threw the answer away.
    @Test func callsThatWaitOnAModelWaitPastTheServersTwoMinutesAndNoOtherDoes() async throws {
        #expect(ModelCalls.timeLimit == 130 && ModelCalls.usualLimit == 30)
        let cache = URLCache(memoryCapacity: 0, diskCapacity: 0)
        let usual = DataServices.apiConfiguration(cache: cache, timeLimit: ModelCalls.usualLimit)
        let models = DataServices.apiConfiguration(cache: cache, timeLimit: ModelCalls.timeLimit)
        #expect(usual.timeoutIntervalForRequest == 30 && models.timeoutIntervalForRequest == 130)
        #expect(usual.urlCache === cache && models.urlCache === cache, "the same cache, so a sign-out empties both")
        #expect(!usual.waitsForConnectivity && !models.waitsForConnectivity)

        h.modelSession = Router.stubSession(marked: "models")
        h.reopen()
        try await ready()
        h.router.on("POST /api/files/5/questions", .json(#"{ "outcome": "answer", "question": "who", "positionMs": 1420000, "text": "On the pier.", "people": [], "cast": [], "madeFrom": { "picture": true, "subtitles": "file", "cast": true, "summaries": 0, "lessToGoOn": false } }"#))
        h.router.on("POST /api/ask", .json(#"{ "question": "short comedies", "outcome": "results", "parts": [], "items": [], "total": 0, "widen": [], "requestable": [] }"#))
        h.router.on("POST /api/ask/filter", .json(#"{ "question": "short comedies", "outcome": "results", "parts": [], "items": [], "total": 0, "widen": [], "requestable": [] }"#))
        h.router.on("GET /api/shows/100/recap", .json(#"{ "state": "none", "summaries": 6 }"#))
        h.router.on("POST /api/shows/100/recap", .json(#"{ "state": "making", "summaries": 6 }"#))

        _ = try await ai.askAboutScene(SceneAsk(fileID: 5, question: .who, positionMs: 1_420_000), language: nil)
        let answer = try await ai.ask("short comedies", language: nil)
        _ = try await ai.filter(answer.filter ?? AskFilter(), question: answer.question, language: nil)
        _ = try await ai.recap(showID: 100, language: nil)
        _ = try await ai.makeRecap(showID: 100, language: nil)

        func session(_ route: String) throws -> String? { try h.router.last(route).value(forHTTPHeaderField: "X-Test-Session") }
        #expect(try session("POST /api/files/5/questions") == "models")
        #expect(try session("POST /api/ask") == "models")
        #expect(try session("POST /api/shows/100/recap") == "models")
        #expect(try session("POST /api/ask/filter") == nil, "taking a chip off asks the library, not a model")
        #expect(try session("GET /api/shows/100/recap") == nil, "reading a recap makes nothing")
        #expect(try h.router.last("POST /api/ask").value(forHTTPHeaderField: "Authorization") != nil, "the sign-in goes on them as on any call")
    }

    @Test func aQuestionAboutAMomentSendsWhereAndReadsWhoIsInIt() async throws {
        try await ready()
        h.router.on("POST /api/files/5/questions", .json("""
            { "outcome": "answer", "question": "who", "positionMs": 1420000, "text": "Two people on the pier.",
              "people": [ { "number": 1, "description": "The woman in the yellow coat", "character": "Maren Voss", "actor": "Ines Calder", "alsoIn": [],
                            "box": { "x": 0.1, "y": 0.2, "width": 0.3, "height": 0.6 } } ],
              "cast": [ { "character": "Maren Voss", "actor": "Ines Calder" } ],
              "madeFrom": { "picture": true, "subtitles": "file", "cast": true, "summaries": 0, "lessToGoOn": false },
              "frame": "/api/files/5/frames/1420000.jpg", "frameWidth": 1280, "frameHeight": 720 }
            """))
        let answer = try await ai.askAboutScene(SceneAsk(fileID: 5, question: .who, text: "ignored", positionMs: 1_420_000, episodeID: 7, subtitleLanguage: "en"), language: "en")
        #expect(answer.outcome == .answer && answer.people.first?.character == "Maren Voss")
        #expect(answer.people.first?.box == SceneBox(x: 0.1, y: 0.2, width: 0.3, height: 0.6))
        #expect(answer.madeFrom.subtitles == .file)
        let sent = try h.body(try h.router.last("POST /api/files/5/questions"))
        #expect(sent["question"] as? String == "who" && sent["positionMs"] as? Int == 1_420_000 && sent["episodeId"] as? Int == 7)
        #expect(sent["text"] == nil, "only an own question sends words")
        let frame = try #require(answer.frame.flatMap(ai.frameURL))
        #expect(frame.absoluteString == h.testServer.baseURL.absoluteString + "/api/files/5/frames/1420000.jpg")
        #expect(ai.frameURL("https://elsewhere.example/frame.jpg") == nil, "only the server's own path")
    }
}
