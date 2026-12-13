import Foundation
import Observation
import WMMModel

// The viewers' AI features: Ask the library in search, Recap on a show's
// page and questions while watching. An answer costs a call to the
// provider, so each is asked once: a redraw, a rotation, a fold, a
// reconnect or a return to the screen shows the answer already had. The
// failures come back in the reply and are drawn in place.

/// The language answers are written in: the device's first, as "en" or "pt-BR".
public func aiAnswerLanguage(_ preferred: [String] = Locale.preferredLanguages) -> String? {
    preferred.first
}

// MARK: - Ask the library

/// Ask in search: offered once the words look like a question; the answer is
/// what they were read as (chips that come off) and the library's titles.
@MainActor @Observable
public final class AskModel {
    public enum Phase: Equatable, Sendable {
        case idle
        case asking(String)
        case answered(AskAnswer)
        /// The call itself failed: `gone` when Ask isn't there for the person any more.
        case failed(question: String, gone: Bool, message: String?)
    }

    public private(set) var phase: Phase = .idle
    /// A chip coming off, or a widen, while the library answers.
    public private(set) var refiltering = false
    /// Why taking a chip off failed; the titles stay.
    public private(set) var refilterError: String?

    @ObservationIgnored private let repository: any AIRepository
    @ObservationIgnored private let store: AIStore?
    @ObservationIgnored private let language: String?
    /// Every answer had this visit, by question, so asking the same again costs nothing.
    @ObservationIgnored private var answers: [String: AskAnswer] = [:]
    @ObservationIgnored private var asked = 0
    @ObservationIgnored private let waiting: AIWaiting

    public init(repository: any AIRepository, store: AIStore? = nil, language: String? = aiAnswerLanguage(),
                sleep: @escaping @MainActor (Duration) async throws -> Void = { try await Task.sleep(for: $0) }) {
        self.repository = repository
        self.store = store
        self.language = language
        waiting = AIWaiting(sleep: sleep)
    }

    /// While the question is read: what is happening, and once the wait has
    /// run long, that the model is still working.
    public var waitingLine: String? {
        guard case .asking = phase else { return nil }
        return AIWords.waiting(AIWords.asking, slow: waiting.slow)
    }

    private func show(_ next: Phase) {
        phase = next
        if case .asking = next { waiting.follow(asked) } else { waiting.follow(nil) }
    }

    /// The person has Ask and the words are a question.
    public func offers(_ typed: String) -> Bool {
        (store?.has(.ask) ?? repository.available) && AIWords.offersAsk(typed)
    }

    /// The question asked, while its answer (or its asking) shows.
    public var question: String? {
        switch phase {
        case .idle: nil
        case .asking(let q): q
        case .answered(let a): a.question
        case .failed(let q, _, _): q
        }
    }

    /// The answer shows for `typed`: the field still holds the question.
    public func shows(for typed: String) -> Bool {
        guard let question else { return false }
        return Self.key(question) == Self.key(typed)
    }

    static func key(_ q: String) -> String {
        q.split(whereSeparator: \.isWhitespace).joined(separator: " ").lowercased()
    }

    /// Asks once: a question already answered this visit shows its answer again.
    public func ask(_ typed: String, again: Bool = false) async {
        let question = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !question.isEmpty else { return }
        let key = Self.key(question)
        refilterError = nil
        if !again, let answer = answers[key] {
            show(.answered(answer))
            return
        }
        asked += 1
        let mine = asked
        show(.asking(question))
        do {
            let answer = try await repository.ask(question, language: language)
            guard mine == asked else { return }
            answers[key] = answer
            show(.answered(answer))
        } catch {
            guard mine == asked else { return }
            let gone = await store?.checkUnavailable(error) == true
            show(.failed(question: question, gone: gone, message: gone ? nil : error.displayMessage))
        }
    }

    /// Back to the titles: the field changed. Answers are kept for this visit.
    public func clear() {
        asked += 1
        show(.idle)
        refilterError = nil
        refiltering = false
    }

    /// Takes a chip off: the library is asked again with the rest, not the provider.
    public func remove(_ part: String) async {
        guard case .answered(let answer) = phase, let filter = answer.filter, AskFilter.removable.contains(part) else { return }
        refiltering = true
        refilterError = nil
        defer { refiltering = false }
        let mine = asked
        do {
            var next = try await repository.filter(filter.without(part), question: answer.question, language: language)
            guard mine == asked else { return }
            next.question = answer.question
            answers[Self.key(answer.question)] = next
            show(.answered(next))
        } catch {
            guard mine == asked else { return }
            if await store?.checkUnavailable(error) == true {
                show(.failed(question: answer.question, gone: true, message: nil))
            } else {
                refilterError = AIWords.refilterFailed
            }
        }
    }
}

// MARK: - Recap

/// Recap on a show's page: offered once the person has finished an
/// episode; read (never made) when the page opens, made when pressed, and
/// read again when the server says the show's recap changed.
@MainActor @Observable
public final class RecapModel {
    public private(set) var recap: ShowRecap?
    /// The story so far shows.
    public private(set) var open = false
    /// The recap is being made, by this press or someone else's.
    public var making: Bool { pressing || recap?.state == .making }
    /// The call itself failed (not the provider): its words.
    public private(set) var error: String?

    public let showID: Int
    private var pressing = false
    @ObservationIgnored private let repository: any AIRepository
    @ObservationIgnored private let store: AIStore?
    @ObservationIgnored private let language: String?
    @ObservationIgnored private let now: @MainActor () -> Date
    @ObservationIgnored private var loaded = false
    @ObservationIgnored private let waiting: AIWaiting

    public init(repository: any AIRepository, store: AIStore? = nil, showID: Int, language: String? = aiAnswerLanguage(),
                now: @escaping @MainActor () -> Date = { Date() },
                sleep: @escaping @MainActor (Duration) async throws -> Void = { try await Task.sleep(for: $0) }) {
        self.repository = repository
        self.store = store
        self.showID = showID
        self.language = language
        self.now = now
        waiting = AIWaiting(sleep: sleep)
    }

    /// Counts the wait while it is being made, by this press or someone
    /// else's; closing it while it is made keeps counting, so opening it
    /// again says how long it has been.
    private func followWaiting() {
        waiting.follow(making ? showID : nil)
    }

    private var has: Bool { store?.has(.recap) ?? repository.available }

    /// Recap is beside Resume: the person has it and has finished an episode.
    public var offered: Bool { has && recap?.upTo != nil }

    /// Two weeks since they last watched: Recap is drawn as a button of its own weight.
    public var standsOut: Bool { AIWords.recapStandsOut(recap, now: now()) }

    /// "you last watched 3 weeks ago", for the up-next line; nil until it stands out.
    public var lastWatchedAgo: String? { AIWords.lastWatchedAgo(recap, now: now()) }

    /// Reads the show's recap once (it makes nothing); later calls read only after a change.
    public func load() async {
        guard has, !loaded else { return }
        await read()
    }

    private func read() async {
        do {
            recap = try await repository.recap(showID: showID, language: language)
            loaded = true
            error = nil
        } catch {
            if await store?.checkUnavailable(error) == true { close() }
        }
        followWaiting()
    }

    /// Recap pressed: shows the story so far, made now if it isn't yet.
    public func press() async {
        open = true
        error = nil
        guard let recap, recap.state != .ready, recap.state != .making, !pressing else { return followWaiting() }
        pressing = true
        followWaiting()
        defer {
            pressing = false
            followWaiting()
        }
        do {
            self.recap = try await repository.makeRecap(showID: showID, language: language)
        } catch {
            if await store?.checkUnavailable(error) == true {
                close()
            } else {
                self.error = error.displayMessage
            }
        }
    }

    /// The made-by line's close, or Close on Apple TV.
    public func close() { open = false }

    /// Try again after a failure: makes it again.
    public func tryAgain() async {
        guard let recap else { return }
        var cleared = recap
        cleared.state = .none
        self.recap = cleared
        await press()
    }

    /// Follows recap.changed for this show, and the stream's return, until cancelled.
    public func listen() async {
        for await change in repository.changes() {
            switch change {
            case .recap(let id) where id == showID: await read()
            case .all where loaded: await read()
            case .status:
                // The person's Recap was turned on: read it now.
                if !loaded { await load() }
            default: break
            }
        }
    }

    /// What the open recap draws.
    public enum Shown: Equatable {
        case making(String)
        case story(story: String, lastTime: String?)
        case failed(title: String, body: String)
    }

    public var shown: Shown? {
        guard open, let recap else { return nil }
        if let error { let w = AIWords.recapFailed(nil, message: error); return .failed(title: w.title, body: w.body) }
        switch recap.state {
        case .ready:
            return .story(story: recap.story ?? "", lastTime: recap.lastTime)
        case .failed:
            let w = AIWords.recapFailed(recap.failure)
            return .failed(title: w.title, body: w.body)
        case .none, .making:
            return .making(AIWords.waiting(AIWords.recapMaking(recap.summaries), slow: waiting.slow))
        }
    }
}

// MARK: - Questions while watching

/// The questions at the top of the player and their answer. Asking pauses
/// the picture (the screen does); each answer is kept for its moment and
/// question, so asking again at the same moment, a redraw or a rotation
/// shows it without a call.
@MainActor @Observable
public final class SceneQuestionsModel {
    public enum Shown: Equatable, Sendable {
        case asking(SceneAsk)
        case answered(SceneAsk, SceneAnswer)
        /// The call itself failed; the words say so and that the place is kept.
        case failed(SceneAsk, String)

        public var ask: SceneAsk {
            switch self {
            case .asking(let a), .answered(let a, _), .failed(let a, _): a
            }
        }

        /// The answer is still awaited.
        public var waits: Bool {
            if case .asking = self { true } else { false }
        }
    }

    /// The answer's sheet or panel, while it is open.
    public private(set) var shown: Shown?
    /// The question asked last: focus goes back to it when its answer closes.
    public private(set) var lastQuestion: SceneQuestion?

    @ObservationIgnored private let repository: any AIRepository
    @ObservationIgnored private let store: AIStore?
    @ObservationIgnored private let language: String?
    @ObservationIgnored private var answers: [SceneAsk: SceneAnswer] = [:]
    @ObservationIgnored private var asked = 0
    @ObservationIgnored private let waiting: AIWaiting

    public init(repository: any AIRepository, store: AIStore? = nil, language: String? = aiAnswerLanguage(),
                sleep: @escaping @MainActor (Duration) async throws -> Void = { try await Task.sleep(for: $0) }) {
        self.repository = repository
        self.store = store
        self.language = language
        waiting = AIWaiting(sleep: sleep)
    }

    /// While the answer is awaited: what is being read (a model that reads
    /// no pictures isn't sent the frame), and once the wait has run long,
    /// that the model is still working.
    public var waitingLine: String? {
        guard case .asking(let ask) = shown else { return nil }
        return AIWords.waiting(AIWords.asking(positionMs: ask.positionMs, pictures: readsPictures), slow: waiting.slow)
    }

    private func show(_ next: Shown?) {
        shown = next
        waiting.follow(next?.waits == true ? asked : nil)
    }

    /// The row shows: the person has questions while watching.
    public var offered: Bool { store?.has(.scene) ?? repository.available }

    /// The model in use reads pictures, so the frame is sent.
    public var readsPictures: Bool { store?.status.key?.pictures ?? true }

    /// Asks about the moment; one already answered there shows again.
    public func ask(_ ask: SceneAsk) async {
        var ask = ask
        if ask.question == .own {
            ask.text = ask.text?.trimmingCharacters(in: .whitespacesAndNewlines)
            guard let text = ask.text, !text.isEmpty else { return }
        } else {
            ask.text = nil
        }
        lastQuestion = ask.question
        if let answer = answers[ask] {
            show(.answered(ask, answer))
            return
        }
        asked += 1
        let mine = asked
        show(.asking(ask))
        do {
            let answer = try await repository.askAboutScene(ask, language: language)
            answers[ask] = answer
            guard mine == asked else { return }
            show(.answered(ask, answer))
        } catch {
            guard mine == asked else { return }
            if await store?.checkUnavailable(error) == true {
                show(nil)
            } else {
                show(.failed(ask, AIWords.sceneFailed(nil, positionMs: ask.positionMs, message: error.displayMessage)))
            }
        }
    }

    /// Resume or Close: the answer goes; it is kept for its moment. An
    /// answer still awaited is kept when it comes, and the wait stops.
    public func close() {
        asked += 1
        show(nil)
    }

    /// The frame to draw the people's numbers on, signed for the server in use.
    public func frameURL(_ answer: SceneAnswer) -> URL? { answer.frame.flatMap(repository.frameURL) }
}

// MARK: - Tonight on Home

extension ScreenRow {
    /// Tonight's offer to turn it on: no cards, two buttons.
    public var isTonightOffer: Bool { style == .offer && tonight?.state == .offer }

    /// The line under the heading: Tonight's "for Friday evening · picked
    /// today" (or why today's picks are missing), else the row's own.
    public func headingLine(now: Date, calendar: Calendar = .current) -> String? {
        guard let tonight, tonight.state == .on || tonight.state == .stale else { return subtitle }
        let note = AIWords.tonightNote(tonight, now: now, calendar: calendar)
        return note.isEmpty ? subtitle : note
    }
}
