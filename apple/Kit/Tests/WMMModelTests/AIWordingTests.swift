import Foundation
import Testing
import WMMModel

/// The AI features' words, as the web app and the boards word them.
@Suite struct AIWordingTests {
    private var utc: Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(identifier: "UTC")!
        return c
    }

    private func at(_ s: String) -> Date { ISO8601DateFormatter().date(from: s)! }

    /// Saturday 12 December 2026, mid-morning.
    private var saturday: Date { at("2026-12-12T10:00:00Z") }

    @Test func theSwitchesGoInTheBoardsOrder() {
        let sent = ["ask", "tonight", "recap", "scene", "later"].map { AISwitch(feature: $0, on: true, sends: "x") }
        #expect(AIWords.switchOrder(sent).map(\.feature) == ["scene", "recap", "ask", "tonight"])
        #expect(AIWords.sendsLine("your question", notSent: "titles or what you watched.") == "Sends your question. Never titles or what you watched.")
        #expect(AIWords.tvSwitchLine(.tonight, sends: "150 titles and the last 30 you finished", notSent: nil, on: false)
            == "A row on Home. Sends 150 titles and the last 30 you finished. Off until you turn it on.")
        #expect(AIWords.tvSwitchLine(.ask, sends: "your question", notSent: "titles or what you watched", on: true)
            == "In search. Sends your question, never titles or what you watched.")
    }

    @Test func aFailureSaysWhyInOneSentence() {
        #expect(AIWords.failureCause(AIFailure(reason: .provider, detail: "anthropic timed out after 30 seconds", providerName: "Anthropic"), where: .answer)
            == "Anthropic timed out after 30 seconds.", "the server's detail, as it comes, made a sentence")
        #expect(AIWords.failureCause(AIFailure(reason: .provider, providerName: "Anthropic"), where: .answer) == "Anthropic didn’t reply in time.")
        #expect(AIWords.failureCause(AIFailure(reason: .keyRefused, providerName: "OpenAI", whose: .own), where: .recap) == "OpenAI refused your key.")
        #expect(AIWords.failureCause(AIFailure(reason: .declined), where: .answer) == "The AI service declined to answer this.")
        #expect(AIWords.failureCause(AIFailure(reason: .limit, until: at("2027-01-01T00:00:00Z"), whose: .server), where: .recap, calendar: utc)
            == "The server’s key has reached its limit until 1 January.")
    }

    @Test func askIsOfferedForAQuestionNotATitle() {
        #expect(!AIWords.offersAsk("harbor lights"))
        #expect(AIWords.offersAsk("short comedies from the 90s"))
        let row = AIWords.askRow(" short comedies from the 90s I haven’t seen ", provider: "Anthropic")
        #expect(row.title == "Ask: short comedies from the 90s I haven’t seen")
        #expect(row.note == "Answered from your library. Sends these words to Anthropic.")
        #expect(AIWords.askMadeBy(tv: false).rest.hasSuffix("Tap a filter to take it off."))
        #expect(AIWords.askMadeBy(tv: true).rest.hasSuffix("Move up to a filter and press OK to take it off."))
        let answer = AskAnswer(question: "q", outcome: .results, filter: AskFilter(kind: "movie", sort: "rating", order: "desc"), total: 7)
        #expect(AIWords.resultsNote(answer) == "7 movies · highest score first")
        #expect(AIWords.removeChip(AskPart(part: "watched", label: "", value: "Not watched by you")) == "Remove: Not watched by you")
    }

    @Test func aQuestionThatCouldntBeReadSaysWhatTheTitlesUnderItAre() {
        #expect(AIWords.unclearWords(nil, matches: 3).body
            == "It couldn’t tell what to look for, so these are plain title matches for your words. Nothing else changed.")
        #expect(AIWords.unclearWords(nil, matches: 0).body
            == "It couldn’t tell what to look for, and no title has these words. Nothing else changed.", "with none, it points at nothing")
    }

    @Test func recapSaysWhereItStopsAndThatNothingLaterWasSent() {
        let place = RecapEpisode(episodeID: 7, season: 3, episode: 6, title: "Slack Water")
        #expect(AIWords.upTo(place) == "up to Season 3, Episode 6")
        #expect(AIWords.upTo(place, capitalised: true) == "Up to Season 3, Episode 6")
        #expect(AIWords.lastTime(place) == "Last time · Slack Water")
        #expect(AIWords.lastTime(RecapEpisode(episodeID: 7, season: 3, episode: 6, title: "Episode 6")) == "Last time", "a numbered title is no title")
        let made = AIWords.recapMadeBy(place)
        #expect(made.bold + " " + made.rest == "Made by AI from what the server has of the show up to S3 E6. Nothing after your place was sent. It can be wrong.",
                "a recap is made from more than the episode summaries")
        #expect(AIWords.recapMaking(18) == "Reading 18 episode summaries. Made once, the first time anyone asks at this episode.",
                "a slow model takes most of a minute, so it promises no time")
        let recap = ShowRecap(state: .none, upTo: place, lastWatchedAt: saturday.addingTimeInterval(-21 * 86_400), summaries: 18)
        #expect(AIWords.recapStandsOut(recap, now: saturday) && AIWords.lastWatchedAgo(recap, now: saturday) == "3 weeks ago")
        let recent = ShowRecap(state: .none, upTo: place, lastWatchedAt: saturday.addingTimeInterval(-2 * 86_400), summaries: 18)
        #expect(!AIWords.recapStandsOut(recent, now: saturday) && AIWords.lastWatchedAgo(recent, now: saturday) == nil)
    }

    @Test func anAnswerSaysWhatItWasMadeFrom() {
        let answer = SceneAnswer(outcome: .answer, question: .who, positionMs: 1_420_000)
        let made = AIWords.madeFrom(answer)
        #expect(made.bold == "Made by AI")
        #expect(made.rest == "from this picture, the subtitles up to 23:40 and the cast. Nothing after this moment was sent. It can be wrong.")
        #expect(AIWords.lessToGoOn(answer.madeFrom) == nil)
        #expect(AIWords.lessToGoOn(SceneMadeFrom(picture: false))?.title == "Made without the picture")
        #expect(AIWords.resumeAt(1_420_000) == "Resume at 23:40" && AIWords.pausedAt(1_420_000) == "Paused at 23:40")
        #expect(AIWords.otherQuestions(.who) == [.happened, .missed])
        #expect(AIWords.question(.own, text: "  ") == "Your question")
        let person = ScenePerson(number: 1, description: "The woman in the yellow coat.", character: "Maren Voss", actor: "Ines Calder", how: "she is called Maren")
        #expect(AIWords.personName(person) == "Maren Voss · Ines Calder")
        #expect(AIWords.personHow(person) == "The woman in the yellow coat. She is called Maren.")
    }

    @Test func aPersonIsWhoTheyAreInTheStoryFirstThenWhatPicksThemOut() {
        let person = ScenePerson(number: 1, description: "In the yellow oilskin", character: "Maren Voss", actor: "Ines Calder",
                                 how: "Tobias named her a moment ago.",
                                 story: "  The harbour pilot, here to work out who was on the water that night.  ")
        #expect(AIWords.personLines(person) == [
            .story("The harbour pilot, here to work out who was on the water that night."),
            .identifies("In the yellow oilskin. Tobias named her a moment ago."),
        ], "why they are in the scene leads; what they look like and how it knows comes after")

        let noStory = ScenePerson(number: 2, description: "By the door with the radio.", character: "Tobias Voss", how: "named at 22:51", story: " ")
        #expect(AIWords.personLines(noStory) == [.identifies("By the door with the radio. Named at 22:51.")],
                "an answer from an older server, or one without a story, shows what picks them out alone")
        let bare = ScenePerson(number: 3, description: "", story: "Her brother.")
        #expect(AIWords.personLines(bare) == [.story("Her brother.")], "nothing to pick them out by draws no empty line")

        let answer = SceneAnswer(outcome: .answer, question: .who, positionMs: 1_420_000,
                                 text: "  Maren is checking the logbook when Tobias comes in.\n", people: [person])
        #expect(AIWords.sceneText(answer) == "Maren is checking the logbook when Tobias comes in.", "what is happening comes before the people")
        #expect(AIWords.sceneText(SceneAnswer(outcome: .answer, question: .who, positionMs: 0, text: " ")) == nil)
    }

    @Test func aLongWaitSaysTheModelIsStillWorking() {
        let doing = AIWords.asking(positionMs: 1_420_000, pictures: true)
        #expect(AIWords.waiting(doing, slow: false) == doing)
        #expect(AIWords.waiting(doing, slow: true)
            == "Looking at this frame, the subtitles up to 23:40 and the cast. Paused while you wait. Still working. Some models take up to a minute.")
        #expect(AIWords.slowAfter == .seconds(8))
    }

    @Test func theServersShareRunsOutWithAWayOnAndYourOwnKeyHasNone() {
        let share = AIWords.limitWords(AIFailure(reason: .limit, until: at("2027-01-01T00:00:00Z"), whose: .server), now: saturday, calendar: utc)
        #expect(share.title == "Answers are paused until 1 January")
        #expect(share.body == "You have used your share of this server’s key for December. Nothing was sent for this question.")
        #expect(share.own != nil)
        let own = AIWords.limitWords(AIFailure(reason: .limit, providerName: "Anthropic", until: at("2027-01-01T00:00:00Z"), whose: .own), now: saturday, calendar: utc)
        #expect(own.own == nil)
        #expect(AIWords.sceneFailed(AIFailure(reason: .declined, providerName: "Anthropic"), positionMs: 1_420_000)
            == "Anthropic declined to answer this. Your place is kept at 23:40.")
    }

    @Test func tonightSaysWhenItsPicksAreFor() {
        let on = TonightInfo(state: .on, day: "2026-12-11", evening: true, pickedAt: at("2026-12-11T09:00:00Z"), sendsTitles: 150, sendsFinished: 30)
        #expect(AIWords.tonightNote(on, now: at("2026-12-11T18:00:00Z"), calendar: utc) == "for Friday evening · picked today")
        let stale = TonightInfo(state: .stale, day: "2026-12-11", failure: AIFailure(reason: .provider))
        #expect(AIWords.tonightNote(stale, now: saturday, calendar: utc) == "yesterday’s picks · today’s couldn’t be made, and will be tried again tomorrow")
        #expect(AIWords.tonightNote(TonightInfo(state: .offer), now: saturday, calendar: utc) == "not turned on")
        let made = AIWords.tonightMadeBy(on)
        #expect(made.bold + " " + made.rest == "Picked by AI from up to 150 titles you could watch and the last 30 you finished. The reasons are its own words.")
        let status = AIStatus(state: .server, features: [], key: AIKeyInUse(whose: .server, provider: "anthropic", providerName: "Anthropic", model: "m", modelName: "M", pictures: true), admin: "Robin")
        let offer = AIWords.tonightOffer(status, on)
        #expect(offer.title == "Get picks for tonight, with a reason for each")
        #expect(offer.body == "Once a day, on a day you open Home. It sends up to 150 titles you could watch and the last 30 you finished to Anthropic, on Robin’s key. Never your name.")
    }

    @Test func worthAskingForSaysWhatEachTitleIsAndWhereItsRequestStands() {
        let show = Requestable(mediaType: .tv, tmdbID: 1, title: "Harbourside", year: 2019, state: .requestable, seasons: [
            RequestableSeason(number: 0, name: "Specials", episodeCount: 2, state: .missing),
            RequestableSeason(number: 1, name: "Season 1", episodeCount: 8, state: .missing),
            RequestableSeason(number: 2, name: "Season 2", episodeCount: 8, state: .missing),
        ])
        #expect(AIWords.worthAskingLine(show) == "2019 · Show · 2 seasons", "specials aren't a season")
        #expect(AIWords.worthAskingLine(Requestable(mediaType: .movie, tmdbID: 2, title: "Tin Sky", year: 2021, state: .requestable)) == "2021 · Movie")
        #expect(AIWords.worthAskingLine(Requestable(mediaType: .tv, tmdbID: 3, title: "Untold", state: .requestable)) == "Show")
        #expect(AIWords.worthAskingState(show) == nil, "Request instead")
        var asked = show
        asked.state = .requested
        #expect(AIWords.worthAskingState(asked) == "Requested")
        asked.request = RequestState(id: 1, status: .pending, requestedBy: "Jordan", mine: false, createdAt: saturday)
        #expect(AIWords.worthAskingState(asked) == "Requested by Jordan")
        asked.request?.mine = true
        #expect(AIWords.worthAskingState(asked) == "Requested by you")
        asked.state = .downloading
        #expect(AIWords.worthAskingState(asked) == "Downloading")
        asked.state = .available
        #expect(AIWords.worthAskingState(asked) == "In your library")
        #expect(AIWords.worthAskingTitle == "Worth asking for" && AIWords.worthAskingNote == "not in your library · looked up on TMDB")
        #expect(AIWords.worthAskingFoot == "A model knows nothing released after it was trained, so these lean older than TMDB’s own lists.")
    }

    @Test func appleTVsTonightLineSaysWhatThePicksCameFrom() {
        let on = TonightInfo(state: .on, day: "2026-12-11", evening: true, pickedAt: at("2026-12-11T09:00:00Z"))
        #expect(AIWords.tvTonightNote(on, now: at("2026-12-11T18:00:00Z"), calendar: utc) == "for Friday evening · from what you could watch and what you finished")
        // Yesterday's picks say why, as everywhere else.
        let stale = TonightInfo(state: .stale, day: "2026-12-11", failure: AIFailure(reason: .provider))
        #expect(AIWords.tvTonightNote(stale, now: saturday, calendar: utc) == AIWords.tonightNote(stale, now: saturday, calendar: utc))
    }

    @Test func appleTVsRecapResumeNamesTheEpisode() {
        #expect(AIWords.recapResume(resumes: true, season: 3, episode: 7) == "Resume S3 E7")
        #expect(AIWords.recapResume(resumes: false, season: 3, episode: 7) == "Play S3 E7")
        #expect(AIWords.pausedAt(1_420_000) == "Paused at 23:40")
    }
}
