import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

/// The AI features' models on the fakes: what each screen shows in each
/// state, and that an answer, which costs a call to the provider, is asked
/// for once.
@MainActor
@Suite(.serialized) struct AIModelsTests {
    init() { FakeLatency.duration = .zero }

    private func store(_ fake: FakeAIRepository) async -> AIStore {
        let store = AIStore(repository: fake)
        await store.refresh()
        return store
    }

    private func gone() -> APIError {
        APIError(status: 403, message: "Off for your account.", problemType: "https://watchmy.media/problems/ai-unavailable")
    }

    private static let never: @MainActor (Duration) async throws -> Void = { _ in try await Task.sleep(for: .seconds(3600)) }

    /// Set by an observation's onChange, which may run off the main actor.
    private final class Changed: @unchecked Sendable {
        private let lock = NSLock()
        private var value = false
        func fire() { lock.withLock { value = true } }
        var fired: Bool { lock.withLock { value } }
    }

    // MARK: The store

    @Test func nothingShowsUntilTheServerHasSaidWhatThePersonHas() async {
        let fake = FakeAIRepository(setup: .own, tonight: .off)
        let store = AIStore(repository: fake)
        #expect(store.status == .off && !store.showsSettings && !store.has(.ask))
        await store.refresh()
        #expect(store.status.state == .own && store.showsSettings)
        #expect(store.has(.scene) && store.has(.recap) && store.has(.ask) && !store.has(.tonight), "Tonight is off until turned on")
        #expect(store.providerName == "Anthropic")
    }

    @Test func aScreenThatReadTheStatusWhileItWasOffHearsWhenItIsRead() async {
        // Search drawn with words already in its field, before the status was read:
        // its Ask offer has to come when the status does.
        let store = AIStore(repository: FakeAIRepository(setup: .own, tonight: .off))
        let changed = Changed()
        withObservationTracking { _ = store.has(.ask) } onChange: { changed.fire() }
        await store.refresh()
        #expect(changed.fired, "the screen is told to draw again")
        #expect(store.has(.ask))
    }

    @Test func anOlderServerOrAnotherServersServicesHaveNoAI() async {
        let store = AIStore(repository: UnavailableAI())
        await store.refresh()
        #expect(store.status == .off && !store.showsSettings)
    }

    @Test func aRefusalSaysTheFeatureIsGoneAndTheStatusIsReadAgain() async {
        let fake = FakeAIRepository(setup: .own)
        let store = await store(fake)
        fake.setup = .noaccess
        #expect(await store.checkUnavailable(gone()))
        #expect(store.status.state == .noaccess && !store.has(.ask))
        #expect(await store.checkUnavailable(APIError(status: 500, message: "x")) == false)
    }

    // MARK: Settings › AI

    @Test func thePageListsTheSwitchesInTheBoardsOrderWithWhatEachSends() async {
        let fake = FakeAIRepository(setup: .own)
        let model = MyAIModel(repository: fake, store: await store(fake))
        await model.load()
        #expect(model.switches.map(\.feature) == ["scene", "recap", "ask", "tonight"])
        #expect(model.showsSwitches && !model.offersAddKey && model.keptOut == nil)
        #expect(model.keyTitle == "Anthropic · Claude Opus 5.5")
        #expect(model.keyLine?.hasPrefix("Ends in ••••7Q2f") == true)
        #expect(model.removeWords(serverName: "Harbour House")?.confirm == "Remove key")
    }

    @Test func aSwitchSavesItselfAndTonightPlacesItsRow() async throws {
        let fake = FakeAIRepository(setup: .own, tonight: .off)
        let model = MyAIModel(repository: fake, store: await store(fake), saveSleep: Self.never)
        await model.load()
        await model.set(.recap, on: false)
        #expect(fake.calls.contains("setSwitches:recap=false"))
        #expect(model.isOn(try #require(model.switches.first { $0.feature == "recap" })) == false)
        #expect(model.saves[.recap].line?.isEmpty == false)

        await model.set(.tonight, on: true)
        #expect(fake.calls.contains("setTonight:true"), "Tonight goes through its own route, which puts the row on Home")
        #expect(model.isOn(try #require(model.switches.first { $0.feature == "tonight" })))
    }

    @Test func aSwitchThatCouldntSaveSaysWhatItIsStill() async throws {
        let fake = FakeAIRepository(setup: .own)
        let model = MyAIModel(repository: fake, store: await store(fake), saveSleep: Self.never)
        await model.load()
        fake.failsNext = APIError(status: nil, message: "The server couldn’t be reached.")
        await model.set(.ask, on: false)
        guard case .failed(let line) = model.saves[.ask] else { Issue.record("not failed: \(model.saves[.ask])"); return }
        #expect(!line.isEmpty)
        #expect(model.isOn(try #require(model.switches.first { $0.feature == "ask" })), "still on")
    }

    @Test func eachStateDrawsItsOwnPage() async {
        for (setup, shows, adds, kept) in [(FakeAIRepository.Setup.own, true, false, false), (.server, true, true, false), (.none, false, true, false),
                                           (.failing, true, false, false), (.noaccess, false, false, true), (.off, false, false, true)] {
            let fake = FakeAIRepository(setup: setup)
            let model = MyAIModel(repository: fake, store: await store(fake))
            await model.load()
            #expect(model.showsSwitches == shows, "\(setup)")
            #expect(model.offersAddKey == adds, "\(setup)")
            #expect((model.keptOut != nil) == kept, "\(setup)")
            #expect((model.failingBanner != nil) == (setup == .failing), "\(setup)")
        }
    }

    @Test func checkAgainAndRemoveSaySoWhenTheyFail() async {
        let fake = FakeAIRepository(setup: .failing)
        let store = await store(fake)
        let model = MyAIModel(repository: fake, store: store)
        await model.load()
        fake.failsNext = APIError(status: 500, message: "Something went wrong.")
        await model.recheck()
        #expect(model.message != nil && model.state == .failing)
        await model.recheck()
        #expect(model.message == nil && model.state == .own && store.status.state == .own)
        await model.remove()
        #expect(model.state == .server && model.offersAddKey)
    }

    // MARK: Change model

    @Test func changeModelListsTheKeysModelsAndSavesTheOneChosenKeepingTheKey() async throws {
        let fake = FakeAIRepository(setup: .own)
        let store = await store(fake)
        let model = MyAIModel(repository: fake, store: store)
        await model.load()
        #expect(model.offersChangeModel)
        let last4 = model.my?.ownKey?.last4
        await model.openModels()
        #expect(model.modelChoices?.value?.map(\.id) == ["claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"])
        #expect(model.chosenModel == "claude-opus-5-5", "the model in use is chosen")
        model.chosenModel = "claude-sonnet-5-5"
        #expect(model.canSaveModel)
        await model.saveModel()
        #expect(fake.calls.contains("setModel:claude-sonnet-5-5"))
        #expect(model.modelChoices == nil, "the sheet closes")
        #expect(model.my?.ownKey?.modelName == "Claude Sonnet 5.5" && model.my?.ownKey?.last4 == last4, "the key stays")
        #expect(model.keyTitle == "Anthropic · Claude Sonnet 5.5")
        #expect(!fake.calls.contains { $0.hasPrefix("saveKey") || $0.hasPrefix("removeKey") })
    }

    @Test func theModelInUseClosesWithNoCallAndAFailureSaysWhatStillAnswers() async {
        let fake = FakeAIRepository(setup: .own)
        let model = MyAIModel(repository: fake, store: await store(fake))
        await model.load()
        await model.openModels()
        await model.saveModel()
        #expect(model.modelChoices == nil && !fake.calls.contains { $0.hasPrefix("setModel") })

        await model.openModels()
        model.chosenModel = "claude-haiku-5-5"
        fake.failsNext = APIError(status: 500, message: "Something went wrong.")
        await model.saveModel()
        #expect(model.modelError?.title == "Couldn’t change the model")
        #expect(model.modelError?.body == "Claude Opus 5.5 still answers. Something went wrong.")
        #expect(model.modelChoices != nil && !model.modelSaving, "the sheet stays, to try again")
        await model.saveModel()
        #expect(model.modelError == nil && model.my?.ownKey?.modelName == "Claude Haiku 5.5")
    }

    @Test func modelsThatCouldntBeListedSaySoWithTryAgain() async {
        let fake = FakeAIRepository(setup: .own)
        let model = MyAIModel(repository: fake, store: await store(fake))
        await model.load()
        fake.failsNext = APIError(status: nil, message: "The server couldn’t be reached.")
        await model.openModels()
        guard case .failed(let message)? = model.modelChoices else { Issue.record("not failed"); return }
        #expect(message == "Couldn’t list this key’s models. The server couldn’t be reached.")
        #expect(!model.canSaveModel)
        await model.loadModels()
        #expect(model.modelChoices?.value?.isEmpty == false)
        model.closeModels()
        #expect(model.modelChoices == nil)
    }

    @Test func changeModelIsOfferedOnlyForAKeyOfThePersonsOwn() async {
        for (setup, offered) in [(FakeAIRepository.Setup.own, true), (.failing, true), (.server, false), (.none, false)] {
            let fake = FakeAIRepository(setup: setup)
            let model = MyAIModel(repository: fake, store: await store(fake))
            await model.load()
            #expect(model.offersChangeModel == offered, "\(setup)")
        }
    }

    // MARK: Add your key

    @Test func aRefusedKeyIsSaidInPlaceAndNothingIsSaved() async {
        let fake = FakeAIRepository(setup: .none)
        let model = AddKeyModel(repository: fake, serverName: "Harbour House")
        #expect(!model.canCheck)
        model.key = "bad-test-value"
        await model.checkKey()
        #expect(model.problem?.title == "Anthropic refused this key")
        #expect(model.problem?.body == "Nothing was saved. Paste it again, or make a new one in Anthropic’s console." || model.problem?.body.contains("Nothing was saved") == true)
        #expect(model.step == .key && !fake.calls.contains { $0.hasPrefix("saveKey") })
        model.key = "bad-test-value2"
        #expect(model.problem == nil, "typing again clears it")
    }

    @Test func aWorkingKeyChoosesTheSuggestedModelThenSavesAndIsForgotten() async {
        let fake = FakeAIRepository(setup: .none)
        let model = AddKeyModel(repository: fake)
        model.provider = .openai
        model.key = "  test-value-ab12  "
        await model.checkKey()
        #expect(model.step == .model && model.model == "fake-gpt-large")
        #expect(model.flowStep.number == 2)
        model.model = "fake-gpt-text"
        #expect(model.choiceReadsNoPictures)
        model.back()
        #expect(model.step == .key && model.model == nil && model.key == "  test-value-ab12  ")
        await model.checkKey()
        await model.save()
        #expect(model.step == .saved && model.key.isEmpty && !model.hasUnsaved)
        #expect(model.saved?.ownKey?.last4 == "ab12")
        #expect(fake.calls.contains("saveKey:openai:fake-gpt-large"))
    }

    @Test func closingTheTaskThrowsTheKeyAway() {
        let model = AddKeyModel(repository: FakeAIRepository(setup: .none))
        model.key = "test-value"
        #expect(model.hasUnsaved)
        model.discard()
        #expect(model.key.isEmpty && !model.hasUnsaved)
    }

    // MARK: Ask

    @Test func askIsOfferedForAQuestionAndAskedOnce() async {
        let fake = FakeAIRepository(setup: .own)
        let ask = AskModel(repository: fake, store: await store(fake), language: "en")
        #expect(!ask.offers("harbor lights"), "a title's words are not a question")
        #expect(ask.offers("short comedies from the 90s"))
        await ask.ask("short comedies from the 90s")
        guard case .answered(let answer) = ask.phase else { Issue.record("\(ask.phase)"); return }
        #expect(answer.parts.map(\.label) == ["Kind", "Genre", "Years", "Length", ""])
        #expect(ask.shows(for: "Short  comedies from the 90s"))
        ask.clear()
        await ask.ask("short comedies from the 90s ")
        #expect(fake.calls.filter { $0.hasPrefix("ask:") }.count == 1, "coming back to the same question asks nothing")
    }

    @Test func aChipComesOffThroughTheLibraryNotTheProvider() async {
        let fake = FakeAIRepository(setup: .own)
        let ask = AskModel(repository: fake, store: await store(fake))
        await ask.ask("short comedies from the 90s")
        await ask.remove("years")
        guard case .answered(let answer) = ask.phase else { Issue.record("\(ask.phase)"); return }
        #expect(!answer.parts.contains { $0.part == "years" })
        #expect(answer.question == "short comedies from the 90s")
        #expect(fake.calls.filter { $0.hasPrefix("ask:") }.count == 1 && fake.calls.contains("filter"))
        fake.failsNext = APIError(status: nil, message: "The server couldn’t be reached.")
        await ask.remove("genres")
        #expect(ask.refilterError == AIWords.refilterFailed)
        guard case .answered = ask.phase else { Issue.record("the titles stay"); return }
    }

    @Test func askFailuresAreDrawnInPlace() async {
        let fake = FakeAIRepository(setup: .own)
        let store = await store(fake)
        let ask = AskModel(repository: fake, store: store)
        fake.failsNext = APIError(status: 500, message: "The server had a problem.")
        await ask.ask("short comedies from the 90s")
        #expect(ask.phase == .failed(question: "short comedies from the 90s", gone: false, message: "The server had a problem."))
        fake.refusesNext = true
        await ask.ask("long dramas from the 70s", again: true)
        #expect(ask.phase == .failed(question: "long dramas from the 70s", gone: true, message: nil))
        #expect(!store.has(.ask) && !ask.offers("long dramas from the 70s"), "gone: Ask is no longer offered")
    }

    @Test func aProviderFailureAndAnUnreadQuestionComeBackAsAnswers() async {
        let fake = FakeAIRepository(setup: .own)
        let ask = AskModel(repository: fake, store: await store(fake))
        await ask.ask("an unclear question about things")
        guard case .answered(let unclear) = ask.phase else { Issue.record("\(ask.phase)"); return }
        #expect(unclear.outcome == .unclear)
        await ask.ask("nothing like this at all")
        guard case .answered(let none) = ask.phase else { Issue.record("\(ask.phase)"); return }
        #expect(none.outcome == .none && AIWords.noneWords(none).offers.map(\.label) == ["Any year · 4 movies", "Any length · 2 movies"])
        fake.failure = .limit
        await ask.ask("short comedies from the 80s")
        guard case .answered(let limited) = ask.phase else { Issue.record("\(ask.phase)"); return }
        #expect(limited.failure?.reason == .limit)
    }

    // MARK: Recap

    @Test func recapIsReadNotMadeUntilPressedAndMadeOnce() async {
        let fake = FakeAIRepository(setup: .own)
        let now = Date()
        let recap = RecapModel(repository: fake, store: await store(fake), showID: FakeAIRepository.recapShow, language: "en", now: { now })
        await recap.load()
        #expect(recap.offered && recap.standsOut && recap.lastWatchedAgo == "3 weeks ago")
        #expect(!fake.calls.contains { $0.hasPrefix("makeRecap") } && recap.shown == nil)
        await recap.press()
        guard case .story(let story, let last) = recap.shown else { Issue.record("\(String(describing: recap.shown))"); return }
        #expect(!story.isEmpty && last != nil)
        recap.close()
        #expect(recap.shown == nil)
        await recap.press()
        await recap.load()
        #expect(fake.calls.filter { $0.hasPrefix("makeRecap") }.count == 1, "opening it again, or coming back, asks nothing")
    }

    @Test func aShowNotStartedHasNoRecap() async {
        let fake = FakeAIRepository(setup: .own)
        let recap = RecapModel(repository: fake, store: await store(fake), showID: 104)
        await recap.load()
        #expect(!recap.offered)
    }

    @Test func aRecapStillMakingIsReadAgainWhenTheServerSaysItIsReady() async {
        let fake = FakeAIRepository(setup: .own)
        fake.holdsRecap = true
        let recap = RecapModel(repository: fake, store: await store(fake), showID: FakeAIRepository.recapShow)
        await recap.load()
        let listening = Task { await recap.listen() }
        defer { listening.cancel() }
        await recap.press()
        guard case .making = recap.shown else { Issue.record("\(String(describing: recap.shown))"); return }
        await Task.yield()
        fake.finishRecap(showID: FakeAIRepository.recapShow)
        #expect(await eventually(timeout: .seconds(2)) { if case .story = recap.shown { true } else { false } })
    }

    @Test func aRecapThatFailedSaysWhyAndTriesAgain() async {
        let fake = FakeAIRepository(setup: .server, failure: .limit)
        let recap = RecapModel(repository: fake, store: await store(fake), showID: FakeAIRepository.recapShow)
        await recap.load()
        await recap.press()
        guard case .failed(let title, let body) = recap.shown else { Issue.record("\(String(describing: recap.shown))"); return }
        #expect(title == "Couldn’t make the recap" && body.hasPrefix("The server’s key has reached its limit until "))
        fake.failure = nil
        await recap.tryAgain()
        guard case .story = recap.shown else { Issue.record("\(String(describing: recap.shown))"); return }
    }

    // MARK: Questions while watching

    @Test func aQuestionAtAMomentIsAnsweredOnceForThatMoment() async {
        let fake = FakeAIRepository(setup: .own)
        let scene = SceneQuestionsModel(repository: fake, store: await store(fake))
        #expect(scene.offered && scene.readsPictures)
        let ask = SceneAsk(fileID: 5, question: .who, positionMs: 1_420_000)
        await scene.ask(ask)
        guard case .answered(_, let answer) = scene.shown else { Issue.record("\(String(describing: scene.shown))"); return }
        #expect(answer.people.map(\.number) == [1, 2])
        #expect(scene.frameURL(answer) != nil)
        scene.close()
        #expect(scene.shown == nil)
        await scene.ask(ask)
        #expect(fake.calls.filter { $0.hasPrefix("scene:") }.count == 1, "the same question at the same moment is shown again, not asked")
        await scene.ask(SceneAsk(fileID: 5, question: .who, positionMs: 1_500_000))
        #expect(fake.calls.filter { $0.hasPrefix("scene:") }.count == 2, "another moment is another question")
    }

    @Test func anOwnQuestionNeedsWordsAndOthersSendNone() async {
        let fake = FakeAIRepository(setup: .own)
        let scene = SceneQuestionsModel(repository: fake, store: await store(fake))
        await scene.ask(SceneAsk(fileID: 5, question: .own, text: "   ", positionMs: 10))
        #expect(scene.shown == nil && fake.calls.isEmpty == false && !fake.calls.contains { $0.hasPrefix("scene:") })
        await scene.ask(SceneAsk(fileID: 5, question: .own, text: "Is she unsure?", positionMs: 10))
        guard case .answered(_, let answer) = scene.shown else { Issue.record("\(String(describing: scene.shown))"); return }
        #expect(answer.outcome == .unsure && !answer.cast.isEmpty)
    }

    @Test func aFailedAnswerSaysWhyAndKeepsThePlace() async {
        let fake = FakeAIRepository(setup: .own)
        let scene = SceneQuestionsModel(repository: fake, store: await store(fake))
        fake.failsNext = APIError(status: nil, message: "The server couldn’t be reached.")
        await scene.ask(SceneAsk(fileID: 5, question: .happened, positionMs: 1_420_000))
        guard case .failed(_, let words) = scene.shown else { Issue.record("\(String(describing: scene.shown))"); return }
        #expect(words == "The server couldn’t be reached. Your place is kept at 23:40.")
        fake.failure = .declined
        await scene.ask(SceneAsk(fileID: 5, question: .missed, positionMs: 1_420_000))
        guard case .answered(_, let declined) = scene.shown else { Issue.record("\(String(describing: scene.shown))"); return }
        #expect(declined.outcome == .failed && declined.failure?.reason == .declined)
    }

    // MARK: Waiting on a model

    @Test func aQuestionAboutAMomentSaysItIsStillWorkingAfterEightSeconds() async {
        let fake = FakeAIRepository(setup: .own)
        fake.holdsAnswers = true
        let time = ManualTime()
        let scene = SceneQuestionsModel(repository: fake, store: await store(fake), sleep: { try await time.sleep($0) })
        let asking = Task { await scene.ask(SceneAsk(fileID: 5, question: .who, positionMs: 1_420_000)) }
        await time.settle()
        let doing = AIWords.asking(positionMs: 1_420_000, pictures: true)
        #expect(scene.shown?.waits == true && scene.waitingLine == doing)
        await time.advance(byMs: 7_999)
        #expect(scene.waitingLine == doing, "not before eight seconds")
        await time.advance(byMs: 1)
        #expect(scene.waitingLine == "\(doing) \(AIWords.stillWorking)", "a slow model takes most of a minute: it says it is still working")
        fake.releaseAnswers()
        await asking.value
        guard case .answered = scene.shown else { Issue.record("\(String(describing: scene.shown))"); return }
        #expect(scene.waitingLine == nil)

        // Another question waits from the start; Resume stops the wait and the late answer stays out of sight.
        fake.holdsAnswers = true
        let again = Task { await scene.ask(SceneAsk(fileID: 5, question: .happened, positionMs: 1_420_000)) }
        await time.settle()
        #expect(scene.waitingLine == doing, "a new wait starts from nothing")
        scene.close()
        #expect(scene.waitingLine == nil)
        await time.advance(byMs: 8_000)
        fake.releaseAnswers()
        await again.value
        #expect(scene.shown == nil)
    }

    @Test func askingTheLibrarySaysItIsStillWorkingAfterEightSeconds() async {
        let fake = FakeAIRepository(setup: .own)
        fake.holdsAnswers = true
        let time = ManualTime()
        let ask = AskModel(repository: fake, store: await store(fake), sleep: { try await time.sleep($0) })
        let asking = Task { await ask.ask("short comedies from the 90s") }
        await time.settle()
        #expect(ask.waitingLine == AIWords.asking)
        await time.advance(byMs: 7_999)
        #expect(ask.waitingLine == AIWords.asking)
        await time.advance(byMs: 1)
        #expect(ask.waitingLine == "\(AIWords.asking) \(AIWords.stillWorking)")
        fake.releaseAnswers()
        await asking.value
        guard case .answered = ask.phase else { Issue.record("\(ask.phase)"); return }
        #expect(ask.waitingLine == nil)
    }

    @Test func aRecapBeingMadeSaysItIsStillWorkingAfterEightSecondsAndKeepsCountingWhileClosed() async {
        let fake = FakeAIRepository(setup: .own)
        fake.holdsRecap = true
        let time = ManualTime()
        let recap = RecapModel(repository: fake, store: await store(fake), showID: FakeAIRepository.recapShow, sleep: { try await time.sleep($0) })
        await recap.load()
        let listening = Task { await recap.listen() }
        defer { listening.cancel() }
        await recap.press()
        let making = AIWords.recapMaking(18)
        #expect(recap.shown == .making(making))
        await time.advance(byMs: 5_000)
        recap.close()
        await time.advance(byMs: 2_999)
        await recap.press()
        #expect(recap.shown == .making(making), "opened again: not yet eight seconds")
        await time.advance(byMs: 1)
        #expect(recap.shown == .making("\(making) \(AIWords.stillWorking)"), "eight seconds since it was pressed, closed or not")
        #expect(fake.calls.filter { $0.hasPrefix("makeRecap") }.count == 1)
        fake.finishRecap(showID: FakeAIRepository.recapShow)
        #expect(await eventually(timeout: .seconds(2)) { if case .story = recap.shown { true } else { false } })
    }

    // MARK: Tonight on Home

    @Test func tonightIsARowAfterContinueWatchingWithAReasonOnEachCard() async throws {
        let services = AppServices.fake(rows: true, ai: .own)
        let model = HomeModel(library: services.library, auth: services.auth, navigator: Navigator(), rows: services.rows, ai: services.ai)
        await model.retry()
        let rows = try #require(model.state.value?.rows).filter { !$0.isEmpty }
        let at = try #require(rows.firstIndex { $0.isTonight })
        #expect(rows[at - 1].id == "continue")
        #expect(rows[at].items.allSatisfy { $0.reason?.isEmpty == false })
        #expect(rows[at].tonight?.state == .on)
    }

    @Test func notNowTakesTheOfferAwayAndTurnOnPlacesTheRow() async throws {
        let services = AppServices.fake(rows: true, ai: .own)
        let fake = try #require(services.ai as? FakeAIRepository)
        fake.tonightState = .offer
        let model = HomeModel(library: services.library, auth: services.auth, navigator: Navigator(), rows: services.rows, ai: services.ai)
        await model.retry()
        let offer = try #require(model.state.value?.rows?.first { $0.isTonightOffer })
        #expect(model.showsTonightOffer(offer))
        await model.answerTonight(false)
        #expect(fake.calls.contains("setTonight:false"))
        #expect(model.state.value?.rows?.contains { $0.isTonight } == false)

        fake.tonightState = .offer
        await model.retry()
        await model.answerTonight(true)
        #expect(model.state.value?.rows?.first { $0.isTonight }?.tonight?.state == .on)
    }

    @Test func turningTonightOnThatFailsSaysNothingChanged() async throws {
        let services = AppServices.fake(rows: true, ai: .own)
        let fake = try #require(services.ai as? FakeAIRepository)
        fake.tonightState = .offer
        let model = HomeModel(library: services.library, auth: services.auth, navigator: Navigator(), rows: services.rows, ai: services.ai)
        await model.retry()
        fake.failsNext = APIError(status: nil, message: "The server couldn’t be reached.")
        await model.answerTonight(true)
        #expect(model.tonightError == AIWords.tonightAnswerFailed)
        let offer = try #require(model.state.value?.rows?.first { $0.isTonightOffer })
        #expect(model.showsTonightOffer(offer), "the offer stays")
    }

    @Test func tonightsCardsSayWhyAndItsLineSaysWhenThePicksAreFor() throws {
        var pick = BrowseItem(kind: .movie, id: 500, libraryID: 1, title: "Tin Sky")
        pick.reason = "Short and light after a long week."
        var utc = Calendar(identifier: .gregorian)
        utc.timeZone = TimeZone(identifier: "UTC")!
        let friday = ISO8601DateFormatter().date(from: "2026-12-11T18:00:00Z")!
        let row = ScreenRow(id: "tonight", style: .wide, title: "Tonight", subtitle: "the server's line", items: [pick],
                            tonight: TonightInfo(state: .on, day: "2026-12-11", evening: true, pickedAt: friday))
        #expect(row.wideCardLine(pick) == "Short and light after a long week.")
        #expect(row.headingLine(now: friday, calendar: utc) == "for Friday evening · picked today")
        let plain = ScreenRow(id: "recentlyAddedMovies", style: .wide, title: "Movies · Recently added", subtitle: "12 new", items: [pick])
        #expect(plain.wideCardLine(pick) != pick.reason)
        #expect(plain.headingLine(now: friday, calendar: utc) == "12 new")
    }

    @Test func tonightListsTitlesWorthAskingForAndOneAskedForHereReadsRequested() async throws {
        let services = AppServices.fake(rows: true, ai: .own)
        let model = HomeModel(library: services.library, auth: services.auth, navigator: Navigator(), rows: services.rows, ai: services.ai,
                              requests: services.requests)
        await model.retry()
        let row = try #require(model.state.value?.rows?.first { $0.isTonight })
        let asks = model.worthAsking(row)
        #expect(asks.map(\.title.title) == ["Harbourside", "Harbor Ghosts", "The Harbour Keeper", "Harbor Bells"])
        #expect(asks.allSatisfy { !$0.reason.isEmpty })
        #expect(asks.map { model.canRequest($0.title) } == [true, true, false, false], "only those not asked for yet offer Request")

        let ghosts = asks[1].title
        model.openRequest(ghosts)
        let sheet = try #require(model.requestSheet)
        #expect(sheet.tmdbID == 72_001 && sheet.mediaType == .movie)
        await sheet.loadOnce()
        await sheet.send()
        #expect(sheet.sent != nil)
        model.requestSheetClosed(sheet)
        let after = model.worthAsking(row)
        #expect(after[1].title.state == .requested && !model.canRequest(after[1].title))
        #expect(after[0].title.state == .requestable, "the others stay as they were")
    }

    @Test func aSheetClosedWithoutSendingChangesNothing() async throws {
        let services = AppServices.fake(rows: true, ai: .own)
        let model = HomeModel(library: services.library, auth: services.auth, navigator: Navigator(), rows: services.rows, ai: services.ai,
                              requests: services.requests)
        await model.retry()
        let row = try #require(model.state.value?.rows?.first { $0.isTonight })
        model.openRequest(model.worthAsking(row)[0].title)
        let sheet = try #require(model.requestSheet)
        model.requestSheetClosed(sheet)
        #expect(model.worthAsking(row)[0].title.state == .requestable)
    }

    @Test func withoutRequestsOrBeforeItIsOnTonightListsNothingWorthAskingFor() async throws {
        let services = AppServices.fake(rows: true, ai: .own)
        // Apple TV makes Home without requests.
        let tv = HomeModel(library: services.library, auth: services.auth, navigator: Navigator(), rows: services.rows, ai: services.ai)
        await tv.retry()
        let row = try #require(tv.state.value?.rows?.first { $0.isTonight })
        #expect(!row.tonight!.asks.isEmpty && tv.worthAsking(row).isEmpty)

        let fake = try #require(services.ai as? FakeAIRepository)
        fake.tonightState = .offer
        let phone = HomeModel(library: services.library, auth: services.auth, navigator: Navigator(), rows: services.rows, ai: services.ai,
                              requests: services.requests)
        await phone.retry()
        let offer = try #require(phone.state.value?.rows?.first { $0.isTonightOffer })
        #expect(phone.worthAsking(offer).isEmpty)
    }

    @Test func theOfferIsLeftOutOnceAnswered() async throws {
        let services = AppServices.fake(rows: true, ai: .own)
        let fake = try #require(services.ai as? FakeAIRepository)
        fake.tonightState = .offer
        let model = HomeModel(library: services.library, auth: services.auth, navigator: Navigator(), rows: services.rows, ai: services.ai)
        await model.retry()
        let home = try #require(model.state.value)
        #expect(home.drawnRows(liveTV: true).contains { $0.isTonightOffer })
        #expect(!home.drawnRows(liveTV: true, offers: false).contains { $0.isTonightOffer })
    }

    @Test func withoutAINoRowIsAdded() async throws {
        let services = AppServices.fake(rows: true)
        let model = HomeModel(library: services.library, auth: services.auth, navigator: Navigator(), rows: services.rows, ai: services.ai)
        await model.retry()
        #expect(model.state.value?.rows?.contains { $0.isTonight } == false)
        #expect(!services.ai.available)
    }
}
