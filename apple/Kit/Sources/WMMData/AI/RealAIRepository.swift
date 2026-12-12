import Foundation
import WMMAPI
import WMMModel

/// The AI features on the current server as the signed-in person (API level
/// 44). Below that level nothing here is called. A key passes through here
/// once, in the body of the request that checks or saves it, and is kept
/// nowhere: not in a property, a log or a cache.
@MainActor
final class RealAIRepository: AIRepository {
    private let store: LocalStore
    private let events: ServerEvents

    init(store: LocalStore, events: ServerEvents) {
        self.store = store
        self.events = events
    }

    var available: Bool { store.features.ai && store.currentCredential != nil }

    var contextID: String? {
        guard let current = store.current, let user = store.user else { return nil }
        return "\(current.id):\(user.id)"
    }

    func status() async throws -> AIStatus {
        guard available else { return .off }
        return try await store.call { try await $0.getAI().ok.body.json }.domain
    }

    func mine() async throws -> MyAI {
        try await store.call { try await $0.getMyAI().ok.body.json }.domain
    }

    func setSwitches(_ switches: [String: Bool]) async throws -> MyAI {
        let body = Components.Schemas.UpdateMyAIInputBody(switches: .init(additionalProperties: switches))
        let my = try await store.call { try await $0.updateMyAI(body: .json(body)).ok.body.json }.domain
        events.notify(AIChange.status)
        if switches["tonight"] != nil { events.notify(AIChange.tonight) }
        return my
    }

    func checkKey(provider: AIProvider, key: String) async throws -> AIKeyCheck {
        let body = Components.Schemas.AIKeyBody(key: key, provider: .init(provider))
        return try await store.call { try await $0.checkMyAIKey(body: .json(body)).ok.body.json }.domain
    }

    func saveKey(provider: AIProvider, key: String, model: String) async throws -> MyAI {
        let body = Components.Schemas.SaveMyAIKeyInputBody(key: key, model: model, provider: .init(provider))
        let my = try await store.call { try await $0.saveMyAIKey(body: .json(body)).ok.body.json }.domain
        events.notify(AIChange.status)
        return my
    }

    func keyModels() async throws -> [AIModelChoice] {
        try await store.call { try await $0.listMyAIKeyModels().ok.body.json }.models.map(\.domain)
    }

    func setModel(_ id: String) async throws -> MyAI {
        let my = try await store.call { try await $0.setMyAIKeyModel(body: .json(.init(model: id))).ok.body.json }.domain
        events.notify(AIChange.status)
        return my
    }

    func recheckKey() async throws -> MyAI {
        let my = try await store.call { try await $0.recheckMyAIKey().ok.body.json }.domain
        events.notify(AIChange.status)
        return my
    }

    func removeKey() async throws -> MyAI {
        let my = try await store.call { try await $0.removeMyAIKey().ok.body.json }.domain
        events.notify(AIChange.status)
        return my
    }

    func recap(showID: Int, language: String?) async throws -> ShowRecap {
        try await store.call {
            try await $0.getShowRecap(path: .init(id: Int64(showID)), query: .init(language: language)).ok.body.json
        }.domain
    }

    func makeRecap(showID: Int, language: String?) async throws -> ShowRecap {
        try await store.call {
            try await $0.makeShowRecap(path: .init(id: Int64(showID)), query: .init(language: language)).ok.body.json
        }.domain
    }

    func ask(_ question: String, language: String?) async throws -> AskAnswer {
        let body = Components.Schemas.AskLibraryInputBody(language: language, limit: Self.askLimit, question: question)
        return try await store.call { try await $0.askLibrary(body: .json(body)).ok.body.json }.domain
    }

    func filter(_ filter: AskFilter, question: String, language: String?) async throws -> AskAnswer {
        let body = Components.Schemas.FilterLibraryInputBody(filter: .init(filter), language: language, limit: Self.askLimit,
                                                             question: question.isEmpty ? nil : question)
        return try await store.call { try await $0.filterLibrary(body: .json(body)).ok.body.json }.domain
    }

    func tonight() async throws -> Tonight {
        try await store.call { try await $0.getTonight().ok.body.json }.domain
    }

    func setTonight(_ on: Bool) async throws -> Tonight {
        let tonight = try await store.call { try await $0.setTonight(body: .json(.init(on: on))).ok.body.json }.domain
        events.notify(AIChange.tonight)
        return tonight
    }

    func askAboutScene(_ ask: SceneAsk, language: String?) async throws -> SceneAnswer {
        let body = Components.Schemas.AskAboutSceneInputBody(
            episodeId: ask.episodeID.map(Int64.init), language: language, positionMs: Int64(max(0, ask.positionMs)),
            question: .init(ask.question), subtitleLanguage: ask.subtitleLanguage,
            text: ask.question == .own ? ask.text : nil
        )
        return try await store.call {
            try await $0.askAboutScene(path: .init(id: Int64(ask.fileID)), body: .json(body)).ok.body.json
        }.domain
    }

    func frameURL(_ path: String) -> URL? {
        guard let base = store.current?.server.baseURL, path.hasPrefix("/api/") else { return nil }
        return URL(string: base.absoluteString + path)
    }

    func changes() -> AsyncStream<AIChange> {
        events.aiChanges()
    }

    /// How many titles Ask shows at once, as the web asks for.
    static let askLimit: Int64 = 24
}

// MARK: - From the generated types

extension Components.Schemas.AIFailure {
    var domain: AIFailure {
        AIFailure(reason: .init(server: reason), detail: Mapping.nonBlank(detail), provider: Mapping.nonBlank(provider),
                  providerName: Mapping.nonBlank(providerName), until: until, whose: whose.flatMap { AIKeyOwner(rawValue: $0.rawValue) })
    }
}

extension Components.Schemas.AIFeatureStatus {
    var domain: AIFeatureStatus {
        AIFeatureStatus(feature: feature, available: available, reason: Mapping.nonBlank(reason), until: until)
    }
}

extension Components.Schemas.AIStatusKey {
    var domain: AIKeyInUse? {
        guard let owner = AIKeyOwner(rawValue: whose.rawValue) else { return nil }
        return AIKeyInUse(whose: owner, provider: provider, providerName: providerName, model: model, modelName: modelName, pictures: pictures)
    }
}

extension Components.Schemas.AIShare {
    var domain: AIShare { AIShare(usedPercent: Int(usedPercent), until: until) }
}

extension Components.Schemas.AIStatus {
    var domain: AIStatus {
        AIStatus(state: AIState(server: state), features: features.map(\.domain), key: key?.domain, share: share?.domain, admin: Mapping.nonBlank(admin))
    }
}

extension Components.Schemas.AIKey {
    var domain: AIOwnKey {
        AIOwnKey(provider: provider, providerName: providerName, model: model, modelName: modelName, pictures: pictures, forms: forms,
                 last4: last4, addedAt: addedAt, lastUsedAt: lastUsedAt, refused: state.rawValue == "refused", refusedAt: refusedAt,
                 refusal: Mapping.nonBlank(refusal))
    }
}

extension Components.Schemas.AIUseRow {
    var domain: AIUse.Row {
        AIUse.Row(feature: Mapping.nonBlank(feature), times: Int(times), tokens: Int(tokens), costUSD: costUsd)
    }
}

extension Components.Schemas.MyAI {
    var domain: MyAI {
        MyAI(
            status: AIStatus(state: AIState(server: state), features: features.map(\.domain), key: key?.domain, share: share?.domain, admin: Mapping.nonBlank(admin)),
            ownKeysAllowed: ownKeysAllowed, serverKey: serverKey,
            switches: switches.map { AISwitch(feature: $0.feature, on: $0.on, sends: $0.sends, notSent: Mapping.nonBlank($0.notSent)) },
            ownKey: ownKey?.domain,
            use: use.map { AIUse(month: $0.month, features: $0.features.map(\.domain), total: $0.total.domain) }
        )
    }
}

extension Components.Schemas.AIModel {
    var domain: AIModelChoice {
        AIModelChoice(id: id, name: name, suggested: suggested, pictures: pictures, forms: forms, note: Mapping.nonBlank(note))
    }
}

extension Components.Schemas.AIKeyCheck {
    var domain: AIKeyCheck {
        AIKeyCheck(ok: ok, problem: Mapping.nonBlank(problem), detail: Mapping.nonBlank(detail), provider: provider,
                   providerName: providerName, models: models.map(\.domain))
    }
}

extension Components.Schemas.AIKeyBody.ProviderPayload {
    init(_ provider: AIProvider) {
        switch provider {
        case .anthropic: self = .anthropic
        case .openai: self = .openai
        case .google: self = .google
        }
    }
}

extension Components.Schemas.SaveMyAIKeyInputBody.ProviderPayload {
    init(_ provider: AIProvider) {
        switch provider {
        case .anthropic: self = .anthropic
        case .openai: self = .openai
        case .google: self = .google
        }
    }
}

extension Components.Schemas.ShowRecap {
    var domain: ShowRecap {
        ShowRecap(
            state: .init(server: state.rawValue), story: Mapping.nonBlank(story), lastTime: Mapping.nonBlank(lastTime),
            upTo: upTo.map { RecapEpisode(episodeID: Int($0.episodeId), season: Int($0.seasonNumber), episode: Int($0.episodeNumber), title: $0.title) },
            failure: failure?.domain, lastWatchedAt: lastWatchedAt, madeAt: madeAt, summaries: Int(summaries)
        )
    }
}

extension Components.Schemas.AskFilter {
    var domain: AskFilter {
        AskFilter(
            kind: kind?.rawValue, genres: genres, yearFrom: yearFrom.map(Int.init), yearTo: yearTo.map(Int.init),
            runtimeMin: runtimeMin.map(Int.init), runtimeMax: runtimeMax.map(Int.init), contentRatings: contentRatings,
            people: people?.map { AskFilter.Person(personID: Int($0.personId), name: $0.name) },
            watched: watched?.rawValue, sort: sort?.rawValue, order: order?.rawValue, titles: titles
        )
    }

    init(_ f: AskFilter) {
        self.init(
            contentRatings: f.contentRatings, genres: f.genres, kind: f.kind.flatMap(KindPayload.init(rawValue:)),
            order: f.order.flatMap(OrderPayload.init(rawValue:)),
            people: f.people?.map { Components.Schemas.AskPerson(name: $0.name, personId: Int64($0.personID)) },
            runtimeMax: f.runtimeMax.map(Int64.init), runtimeMin: f.runtimeMin.map(Int64.init),
            sort: f.sort.flatMap(SortPayload.init(rawValue:)), titles: f.titles,
            watched: f.watched.flatMap(WatchedPayload.init(rawValue:)),
            yearFrom: f.yearFrom.map(Int64.init), yearTo: f.yearTo.map(Int64.init)
        )
    }
}

extension Components.Schemas.AskAnswer {
    var domain: AskAnswer {
        AskAnswer(
            question: question, outcome: .init(server: outcome.rawValue),
            parts: parts.map { AskPart(part: $0.part, label: $0.label, value: $0.value) },
            filter: filter?.domain, items: items.compactMap(\.model), total: Int(total),
            widen: widen.map { AskWiden(part: $0.part, label: $0.label, total: Int($0.total)) },
            failure: failure?.domain
        )
    }
}

extension Components.Schemas.TonightRow {
    var domain: TonightInfo {
        TonightInfo(state: .init(server: state.rawValue), day: Mapping.nonBlank(day), evening: evening ?? false, failure: failure?.domain,
                    pickedAt: pickedAt, sendsTitles: Mapping.positive(sendsTitles), sendsFinished: Mapping.positive(sendsFinished),
                    asks: requestable.compactMap(\.model))
    }
}

extension Components.Schemas.Tonight {
    var domain: Tonight {
        Tonight(
            info: TonightInfo(state: .init(server: state.rawValue), day: Mapping.nonBlank(day), evening: evening ?? false, failure: failure?.domain,
                              pickedAt: pickedAt, sendsTitles: Mapping.positive(sendsTitles), sendsFinished: Mapping.positive(sendsFinished),
                              asks: requestable.compactMap(\.model)),
            picks: picks.compactMap(\.model)
        )
    }
}

extension Components.Schemas.TonightAsk {
    /// Nil for a state or kind this app doesn't know, or a request it can't read.
    var model: TonightAsk? {
        guard let state = Requestable.State(rawValue: state.rawValue), let type = MediaType(rawValue: mediaType.rawValue),
              request == nil || request?.model != nil, !title.isEmpty else { return nil }
        let title = Requestable(
            mediaType: type, tmdbID: Int(tmdbId), title: title, year: Mapping.positive(year),
            overview: overview, posterPath: Mapping.nonBlank(posterPath), state: state,
            movieID: Mapping.positive(movieId), showID: Mapping.positive(showId), request: request.flatMap(\.model),
            seasons: (seasons ?? []).compactMap(\.model)
        )
        return TonightAsk(title: title, reason: reason)
    }
}

extension Components.Schemas.AskAboutSceneInputBody.QuestionPayload {
    init(_ question: SceneQuestion) {
        switch question {
        case .who: self = .who
        case .happened: self = .happened
        case .missed: self = .missed
        case .own: self = .own
        }
    }
}

extension Components.Schemas.SceneAnswer {
    var domain: SceneAnswer {
        SceneAnswer(
            outcome: .init(server: outcome.rawValue), question: SceneQuestion(rawValue: question.rawValue) ?? .own,
            positionMs: Int(positionMs), text: text,
            people: people.map {
                ScenePerson(number: Int($0.number), description: $0.description, character: Mapping.nonBlank($0.character),
                            actor: Mapping.nonBlank($0.actor), how: Mapping.nonBlank($0.how), story: Mapping.nonBlank($0.story),
                            box: $0.box.map { SceneBox(x: $0.x, y: $0.y, width: $0.width, height: $0.height) })
            },
            cast: cast.map { SceneCast(character: $0.character, actor: $0.actor) },
            madeFrom: SceneMadeFrom(
                picture: madeFrom.picture, subtitles: SceneMadeFrom.Subtitles(rawValue: madeFrom.subtitles.rawValue) ?? .none,
                cast: madeFrom.cast, summaries: Int(madeFrom.summaries), lessToGoOn: madeFrom.lessToGoOn,
                pictureSubtitles: madeFrom.pictureSubtitles ?? false
            ),
            frame: Mapping.nonBlank(frame), frameWidth: Mapping.positive(frameWidth), frameHeight: Mapping.positive(frameHeight),
            failure: failure?.domain
        )
    }
}
