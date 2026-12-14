import Foundation

// The AI features' words, as the web app words them, so every app says the
// same. The server sends what each feature sends and never sends, the
// failures' details and the names (the provider's, the admin's); the rest of
// the words are here. Where the Apple boards word a thing their own way
// (the made-by lines that say how to take a filter off, the TV's rows) the
// words say so.

/// A feature's name, where a person finds it, and its words.
public enum AIWords {
    // MARK: Names

    /// "Questions while you watch".
    public static func name(_ feature: AIFeature) -> String {
        switch feature {
        case .ask: "Ask the library"
        case .recap: "Recap"
        case .scene: "Questions while you watch"
        case .tonight: "Tonight"
        }
    }

    /// Where Apple TV's Settings says a feature is, before what it sends.
    public static func tvWhere(_ feature: AIFeature) -> String {
        switch feature {
        case .ask: "In search."
        case .recap: "On a show’s page."
        case .scene: "At the top of the player."
        case .tonight: "A row on Home."
        }
    }

    /// The switches in the order the Apple apps' Settings draw them; one this app doesn't know is left out.
    public static func switchOrder(_ switches: [AISwitch]) -> [AISwitch] {
        let order: [AIFeature] = [.scene, .recap, .ask, .tonight]
        return order.compactMap { feature in switches.first { $0.feature == feature.rawValue } }
    }

    /// The provider's name for a key, from its code when the server sends no name.
    public static func providerName(_ code: String?, name: String? = nil) -> String {
        if let name, !name.isEmpty { return name }
        switch code {
        case "anthropic": return "Anthropic"
        case "openai": return "OpenAI"
        case "google": return "Google"
        case "compatible": return "your own model"
        case let code?: return code.isEmpty ? "the provider" : code
        case nil: return "the provider"
        }
    }

    /// The provider by name for "Anthropic didn’t answer"; "The AI service" when none is named.
    public static func providerWords(_ name: String?) -> String {
        guard let name, !name.isEmpty else { return "The AI service" }
        return name
    }

    // MARK: Sentences

    /// The server's words as a sentence: a capital first and a full stop last.
    public static func asSentence(_ text: String) -> String {
        let t = capital(text.trimmingCharacters(in: .whitespacesAndNewlines))
        guard let last = t.last else { return t }
        return ".!?…".contains(last) ? t : t + "."
    }

    public static func capital(_ s: String) -> String {
        guard let first = s.first else { return s }
        return first.uppercased() + s.dropFirst()
    }

    /// "Sends one picture, the subtitles so far and the cast." with " Never …." when the server says what never goes.
    public static func sendsLine(_ sends: String, notSent: String? = nil) -> String {
        let s = trimStop(sends)
        guard let n = notSent.map(trimStop), !n.isEmpty else { return "Sends \(s)." }
        return "Sends \(s). Never \(n)."
    }

    /// Apple TV's switch line: "At the top of the player. Sends one picture, …", Tonight's ending in why it is off.
    public static func tvSwitchLine(_ feature: AIFeature, sends: String, notSent: String?, on: Bool) -> String {
        let s = trimStop(sends)
        let never = notSent.map(trimStop).flatMap { $0.isEmpty ? nil : ", never \($0)" } ?? ""
        let off = feature == .tonight && !on ? " Off until you turn it on." : ""
        return "\(tvWhere(feature)) Sends \(s)\(never).\(off)"
    }

    static func trimStop(_ s: String) -> String {
        var t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.hasSuffix(".") { t.removeLast() }
        return t
    }

    /// "1 January", in the device's time zone.
    public static func day(_ date: Date, calendar: Calendar = .current) -> String {
        let f = DateFormatter()
        f.calendar = calendar
        f.timeZone = calendar.timeZone
        f.locale = Locale(identifier: "en_GB")
        f.dateFormat = "d MMMM"
        return f.string(from: date)
    }

    /// "December".
    static func month(_ date: Date, calendar: Calendar = .current) -> String {
        let f = DateFormatter()
        f.calendar = calendar
        f.timeZone = calendar.timeZone
        f.locale = Locale(identifier: "en_GB")
        f.dateFormat = "MMMM"
        return f.string(from: date)
    }

    /// "today", "yesterday" or "on 2 December".
    public static func dayOrDate(_ date: Date, now: Date, calendar: Calendar = .current) -> String {
        if calendar.isDate(date, inSameDayAs: now) { return "today" }
        if let yesterday = calendar.date(byAdding: .day, value: -1, to: now), calendar.isDate(date, inSameDayAs: yesterday) { return "yesterday" }
        return "on \(day(date, calendar: calendar))"
    }

    /// "this morning", "this afternoon", "this evening", "yesterday" or "on 2 December".
    public static func partOfDay(_ date: Date, now: Date, calendar: Calendar = .current) -> String {
        if calendar.isDate(date, inSameDayAs: now) {
            let hour = calendar.component(.hour, from: date)
            return hour < 12 ? "this morning" : hour < 18 ? "this afternoon" : "this evening"
        }
        return dayOrDate(date, now: now, calendar: calendar)
    }

    // MARK: Failures

    /// Where a failure is drawn, which changes how "didn’t answer" is put.
    public enum Where: Sendable {
        case answer, recap, ask, tonight
    }

    /// What went wrong, in one sentence: the server's own words when it sent
    /// some for a provider's failure, else the provider by name, whose key
    /// and until when.
    public static func failureCause(_ f: AIFailure, where place: Where, calendar: Calendar = .current) -> String {
        let p = capital(providerWords(f.providerName))
        switch f.reason {
        case .provider:
            if let detail = f.detail, !detail.trimmingCharacters(in: .whitespaces).isEmpty { return asSentence(detail) }
            switch place {
            case .answer: return "\(p) didn’t reply in time."
            case .ask: return "\(p) didn’t answer in time."
            default: return "\(p) didn’t answer."
            }
        case .keyRefused:
            return f.whose == .own ? "\(p) refused your key." : "\(p) refused the key in use."
        case .declined:
            return "\(p) declined to answer this."
        case .limit:
            if f.whose == .server, let until = f.until { return "The server’s key has reached its limit until \(day(until, calendar: calendar))." }
            if let until = f.until { return "Answers are paused until \(day(until, calendar: calendar))." }
            return "The key’s limit has been reached."
        case .other:
            if let detail = f.detail, !detail.isEmpty { return asSentence(detail) }
            return "It didn’t work."
        }
    }

    /// The cause without its full stop, to go on with ", so …".
    public static func causeClause(_ f: AIFailure, where place: Where, calendar: Calendar = .current) -> String {
        trimStop(failureCause(f, where: place, calendar: calendar))
    }
}

// MARK: - Waiting on a model

extension AIWords {
    /// How long a wait on a model runs before its line says it is still working.
    public static let slowAfter: Duration = .seconds(8)

    /// Added once a wait has run long: a small or busy model can take most of a minute.
    public static let stillWorking = "Still working. Some models take up to a minute."

    /// What a wait says beside its spark: what is being read, and once it has
    /// run ``slowAfter``, that it is still working, since a screen that stays
    /// the same for most of a minute reads as stuck.
    public static func waiting(_ doing: String, slow: Bool) -> String {
        slow ? "\(doing) \(stillWorking)" : doing
    }
}

// MARK: - Ask the library

extension AIWords {
    /// Words before search offers Ask: a question, not a title's first word.
    public static let askMinWords = 3

    /// The typed words are a question: Ask is offered beside the titles.
    public static func offersAsk(_ typed: String) -> Bool {
        typed.split(whereSeparator: \.isWhitespace).count >= askMinWords
    }

    /// The Ask row: "Ask: short comedies from the 90s I haven’t seen", and where the words go.
    public static func askRow(_ typed: String, provider: String?) -> (title: String, note: String) {
        ("Ask: \(typed.trimmingCharacters(in: .whitespacesAndNewlines))", "Answered from your library. Sends these words to \(providerWords(provider)).")
    }

    /// Apple TV's second row, for the titles' own search.
    public static let searchTitlesRow = (title: "Search titles for these words", note: "Typing sends nothing. Only Ask does.")

    public static let readAs = "Read as"
    public static let inYourLibrary = "In your library"
    public static let asking = "Reading your question…"

    /// Under the chips: the bold part, then how a chip comes off on this device.
    public static func askMadeBy(tv: Bool) -> (bold: String, rest: String) {
        ("AI turned your words into these filters.",
         tv ? "The titles come from your library. Move up to a filter and press OK to take it off." : "The titles come from your library. Tap a filter to take it off.")
    }

    /// "Remove: Genre Comedy", for VoiceOver and the TV's chip.
    public static func removeChip(_ part: AskPart) -> String {
        "Remove: " + [part.label, part.value].filter { !$0.isEmpty }.joined(separator: " ")
    }

    /// "movie", "show" or "title", and their plurals.
    public static func kindNoun(_ kind: String?, _ n: Int) -> String {
        let one = kind == "movie" ? "movie" : kind == "show" ? "show" : "title"
        return n == 1 ? one : one + "s"
    }

    /// "highest score first": the order the titles are in.
    public static func sortWords(_ filter: AskFilter?) -> String {
        let words: [String: (String, String)] = [
            "rating": ("highest score first", "lowest score first"),
            "year": ("newest first", "oldest first"),
            "added": ("added most recently first", "added longest ago first"),
            "runtime": ("longest first", "shortest first"),
            "title": ("A to Z", "Z to A"),
        ]
        let sort = filter?.sort ?? "rating"
        let (usual, reverse) = words[sort] ?? words["rating"]!
        let ascending = filter?.order == "asc"
        if sort == "title" { return ascending || filter?.order == nil ? usual : reverse }
        return ascending ? reverse : usual
    }

    /// "7 movies · highest score first" over the titles; "· the first 24" when more fit than came.
    public static func resultsNote(_ a: AskAnswer) -> String {
        let shown = !a.items.isEmpty && a.items.count < a.total ? " · the first \(a.items.count)" : ""
        return "\(a.total.formatted()) \(kindNoun(a.filter?.kind, a.total)) · \(sortWords(a.filter))\(shown)"
    }

    /// Nothing fits: the heading, the sentence naming what would, and an offer for each part.
    public static func noneWords(_ a: AskAnswer) -> (title: String, body: String, offers: [(part: String, label: String)]) {
        let counts = ["", "one", "both", "all three", "all four", "all five", "all six", "all seven", "all eight"]
        let n = a.parts.count
        let all = n <= 1 ? "it" : (counts.indices.contains(n) ? counts[n] : "all \(n)")
        func named(_ part: String) -> String {
            guard let p = a.parts.first(where: { $0.part == part }) else { return "that part" }
            return p.label.isEmpty ? "“\(p.value)”" : "the \(p.label.lowercased())"
        }
        let clauses = a.widen.enumerated().map { i, w in
            "\(i == 0 ? "Without" : "without") \(named(w.part)) there \(w.total == 1 ? "is" : "are") \(w.total.formatted()) \(kindNoun(a.filter?.kind, w.total))"
        }
        let body: String
        if clauses.isEmpty {
            body = "Nothing comes back with one filter off either. Ask in other words, or take filters off above."
        } else {
            let joined = clauses.count > 1 ? clauses.dropLast().joined(separator: ", ") + ", and " + clauses.last! : clauses[0]
            body = "\(joined). Take a filter off above to see them."
        }
        let offers = a.widen.map { (part: $0.part, label: "\($0.label) · \($0.total.formatted()) \(kindNoun(a.filter?.kind, $0.total))") }
        return ("Nothing in your library fits \(all)", body, offers)
    }

    /// Couldn't turn the question into a search: why, and what the titles below are.
    /// The question couldn't be read: the titles shown under it are plain title
    /// matches for the words, or there are none (`matches` 0).
    public static func unclearWords(_ failure: AIFailure?, matches: Int) -> (title: String, body: String) {
        let why = failure.map { causeClause($0, where: .ask) } ?? "It couldn’t tell what to look for"
        let then = matches == 0 ? "and no title has these words" : "so these are plain title matches for your words"
        return ("Couldn’t turn that into a search", "\(why), \(then). Nothing else changed.")
    }

    public static let titlesWithTheseWords = "Titles with these words"

    /// The call itself failed (not the provider): what the screen says.
    public static func askFailed(gone: Bool, message: String?) -> (title: String, body: String) {
        ("Couldn’t turn that into a search",
         gone ? "Ask the library isn’t on for you any more. Nothing was sent." : asSentence(message ?? "The server didn’t answer. Nothing else changed"))
    }

    /// Taking a chip off failed: the titles stay.
    public static let refilterFailed = "Couldn’t change the filters. The titles shown are unchanged."
}

// MARK: - Recap

extension AIWords {
    /// Two weeks since the person last watched: Recap stands out, and the page says how long it has been.
    public static let recapStandsOutDays = 14

    public static func recapStandsOut(_ r: ShowRecap?, now: Date) -> Bool {
        guard let r, r.upTo != nil, let last = r.lastWatchedAt else { return false }
        return now.timeIntervalSince(last) >= Double(recapStandsOutDays) * 86_400
    }

    /// "3 weeks ago", for "you last watched 3 weeks ago"; nil until Recap stands out.
    public static func lastWatchedAgo(_ r: ShowRecap?, now: Date) -> String? {
        guard recapStandsOut(r, now: now), let last = r?.lastWatchedAt else { return nil }
        let days = Int(now.timeIntervalSince(last) / 86_400)
        if days >= 365 { return "over a year ago" }
        if days >= 60 { return "\(days / 30) months ago" }
        return "\(days / 7) weeks ago"
    }

    /// "You last watched this show 3 weeks ago."
    public static func lastWatchedLine(_ r: ShowRecap?, now: Date) -> String? {
        lastWatchedAgo(r, now: now).map { "You last watched this show \($0)." }
    }

    public static let recapHeading = "The story so far"

    /// "up to Season 3, Episode 6" beside the heading; Apple TV capitalises it as its own line.
    public static func upTo(_ e: RecapEpisode?, capitalised: Bool = false) -> String {
        guard let e else { return "" }
        return "\(capitalised ? "Up" : "up") to Season \(e.season), Episode \(e.episode)"
    }

    /// "Last time · Slack Water".
    public static func lastTime(_ e: RecapEpisode?) -> String {
        guard let e else { return "Last time" }
        let own = ownTitle(e.title, number: e.episode)
        return own.isEmpty ? "Last time" : "Last time · \(own)"
    }

    /// "Made by AI from what the server has of the show up to S3 E6." and the
    /// rest of the line. A server sends the show's description and cast, the
    /// episode summaries and the last finished episode's subtitles (an older
    /// one the summaries alone), so the words name no one source.
    public static func recapMadeBy(_ e: RecapEpisode?) -> (bold: String, rest: String) {
        let code = e.map { "S\($0.season) E\($0.episode)" } ?? ""
        return ("Made by AI from what the server has of the show up to \(code).", "Nothing after your place was sent. It can be wrong.")
    }

    /// While it is being made. A slow model takes most of a minute, so it promises no time.
    public static func recapMaking(_ summaries: Int) -> String {
        guard summaries > 0 else { return "Reading the episode summaries. Made once, the first time anyone asks at this episode." }
        return "Reading \(summaries.formatted()) episode summar\(summaries == 1 ? "y" : "ies"). Made once, the first time anyone asks at this episode."
    }

    /// It couldn't be made: why, and that nothing changed.
    public static func recapFailed(_ failure: AIFailure?, message: String? = nil) -> (title: String, body: String) {
        let why = failure.map { failureCause($0, where: .recap) } ?? message.map(asSentence) ?? "It didn’t work."
        return ("Couldn’t make the recap", "\(why) Nothing was saved, and your place in the show is unchanged.")
    }

    public static let recapButton = "Recap"
    /// Apple TV's button that puts the recap away.
    public static let close = "Close"
    /// Apple TV's Resume under the recap: "Resume S3 E7", "Play S3 E7".
    public static func recapResume(resumes: Bool, season: Int, episode: Int) -> String {
        "\(resumes ? "Resume" : "Play") S\(season) E\(episode)"
    }
    public static let closeRecap = "Close the recap"
}

// MARK: - Questions while watching

extension AIWords {
    /// "Who is in this scene?"; an own question's words, or "Your question".
    public static func question(_ q: SceneQuestion, text: String? = nil) -> String {
        switch q {
        case .who: "Who is in this scene?"
        case .happened: "What just happened?"
        case .missed: "What have I missed?"
        case .own:
            text.map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.flatMap { $0.isEmpty ? nil : $0 } ?? "Your question"
        }
    }

    /// The questions' name: beside their sparkle while they are pulled out
    /// (Apple TV), the sparkle's own on iPhone and iPad, where it heads its
    /// menu, and the row's name for VoiceOver.
    public static let sceneRowLabel = "Ask about this moment"
    /// The field for a question of one's own, for VoiceOver (iPhone and iPad).
    public static let typeQuestionLabel = "Type a question"
    /// The question typed or dictated, after the others: one name on every
    /// player, for the pill, the menu item and the field's placeholder. On
    /// Apple TV it opens tvOS's keyboard screen, where the Siri Remote's
    /// microphone dictates.
    public static let askSomethingElse = "Ask something else…"

    /// While it waits: a model that reads no pictures isn't sent the frame.
    public static func asking(positionMs: Int, pictures: Bool) -> String {
        "\(pictures ? "Looking at this frame, the subtitles" : "Reading the subtitles") up to \(formatClock(ms: positionMs)) and the cast. Paused while you wait."
    }

    /// "Made by AI from this picture, the subtitles up to 23:40 and the cast. Nothing after this moment was sent. It can be wrong."
    public static func madeFrom(_ a: SceneAnswer) -> (bold: String, rest: String) {
        let m = a.madeFrom
        var parts: [String] = []
        if m.picture { parts.append("this picture") }
        if m.subtitles != .none { parts.append("the subtitles up to \(formatClock(ms: a.positionMs))") }
        if m.summaries == 1 { parts.append("the last episode’s summary") } else if m.summaries > 1 { parts.append("\(m.summaries) earlier episodes’ summaries") }
        if m.cast { parts.append("the cast") }
        let from = parts.count > 1 ? parts.dropLast().joined(separator: ", ") + " and " + parts.last! : parts.first ?? "what the server knows of the title"
        return ("Made by AI", "from \(from). Nothing after this moment was sent. It can be wrong.")
    }

    /// The note when the answer had less to go on; nil when it had all it asks for.
    public static func lessToGoOn(_ m: SceneMadeFrom) -> (title: String, body: String)? {
        if !m.picture {
            return ("Made without the picture",
                    "The model in use reads no pictures, so this answer comes from \(m.subtitles == .none ? "" : "the subtitles, ")the cast and earlier episode summaries only.")
        }
        if m.lessToGoOn || m.subtitles == .none {
            return ("Less to go on for this file",
                    m.pictureSubtitles
                        ? "Its subtitles are pictures, which can’t be read as text, so this answer comes from the frame and earlier episode summaries only."
                        : "It has no subtitles to read as text, so this answer comes from the frame and earlier episode summaries only.")
        }
        return nil
    }

    /// "Ines Calder as Maren Voss · Okon Bassey as Tobias Voss", when it can't tell which is which.
    public static func castLine(_ cast: [SceneCast]) -> String {
        cast.map { "\($0.actor) as \($0.character)" }.joined(separator: " · ")
    }

    /// A person's name line: "Maren Voss · Ines Calder", the character then who plays them; the description's start when neither is known.
    public static func personName(_ p: ScenePerson) -> String {
        let named = [p.character, p.actor].compactMap { $0 }.filter { !$0.isEmpty }
        return named.isEmpty ? "Person \(p.number)" : named.joined(separator: " · ")
    }

    /// What picks them out in the shot and how it knows who they are.
    public static func personHow(_ p: ScenePerson) -> String {
        let how = p.how.map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.flatMap { $0.isEmpty ? nil : asSentence($0) }
        let d = trimStop(p.description)
        return [d.isEmpty ? nil : asSentence(d), how].compactMap { $0 }.joined(separator: " ")
    }

    /// One line under a person's name in an answer about who is in a scene.
    public enum PersonLine: Hashable, Sendable {
        /// Who they are in the story and why they are in the scene now: in the main text colour.
        case story(String)
        /// What picks them out in the shot and how the answer knows: smaller
        /// and secondary under a story, at the story's size without one.
        case identifies(String)
    }

    /// A person's lines in the order they are drawn: their story first, then
    /// what picks them out. Someone who asks who is in a scene can see what
    /// the people look like; what they have lost is who each one is and why
    /// they are there at this point.
    public static func personLines(_ p: ScenePerson) -> [PersonLine] {
        let story = p.story.map { $0.trimmingCharacters(in: .whitespacesAndNewlines) } ?? ""
        let identifies = personHow(p)
        return (story.isEmpty ? [] : [.story(story)]) + (identifies.isEmpty ? [] : [.identifies(identifies)])
    }

    /// The answer's own words, trimmed; nil when it has none. For a question
    /// about who is in the scene they say what is happening and why these
    /// people are in it, and come before the people.
    public static func sceneText(_ a: SceneAnswer) -> String? {
        let text = a.text.trimmingCharacters(in: .whitespacesAndNewlines)
        return text.isEmpty ? nil : text
    }

    /// "The picture at 23:40", for VoiceOver.
    public static func framePicture(_ positionMs: Int) -> String { "The picture at \(formatClock(ms: positionMs))" }

    /// "Resume at 23:40".
    public static func resumeAt(_ positionMs: Int) -> String { "Resume at \(formatClock(ms: positionMs))" }

    /// Apple TV's line over the answer: "Paused at 23:40".
    public static func pausedAt(_ positionMs: Int) -> String { "Paused at \(formatClock(ms: positionMs))" }

    /// Apple TV's Resume under the answer, where "Paused at 23:40" already says the moment.
    public static let resume = "Resume"

    /// Apple TV's hint beside Resume while an answer is awaited: the key, and what it does.
    public static let tvStopWaiting = (key: "Menu", does: "Stops waiting and plays on")

    /// iPad's close button.
    public static let closeAndResume = "Close and resume"

    /// When answers wait for the limit: the heading, what happened, and what a key of one's own would change.
    public static func limitWords(_ f: AIFailure, now: Date, calendar: Calendar = .current) -> (title: String, body: String, own: String?) {
        let title = f.until.map { "Answers are paused until \(day($0, calendar: calendar))" } ?? "Answers are paused for now"
        if f.whose == .own {
            return (title, "\(failureCause(f, where: .answer, calendar: calendar)) Nothing was sent for this question.", nil)
        }
        return (title, "You have used your share of this server’s key for \(month(now, calendar: calendar)). Nothing was sent for this question.",
                "With a key of your own there is no share to run out. Add one in Settings › You › AI, on the web or your phone.")
    }

    /// When no answer came: why, and that the place is kept.
    public static func sceneFailed(_ f: AIFailure?, positionMs: Int, message: String? = nil) -> String {
        let cause = f.map { failureCause($0, where: .answer) } ?? message.map(asSentence) ?? "Something went wrong."
        return "\(cause) Your place is kept at \(formatClock(ms: positionMs))."
    }

    /// The other questions, offered under an answer: two, never the one asked.
    public static func otherQuestions(_ asked: SceneQuestion) -> [SceneQuestion] {
        Array(SceneQuestion.offered.filter { $0 != asked }.prefix(2))
    }
}

// MARK: - Tonight

extension AIWords {
    public static let tonightTitle = "Tonight"

    /// "2026-12-11" as a day in the device's calendar, so it never moves with the time zone.
    static func localDay(_ day: String, calendar: Calendar) -> Date? {
        let parts = day.split(separator: "-").compactMap { Int($0) }
        guard parts.count == 3 else { return nil }
        return calendar.date(from: DateComponents(year: parts[0], month: parts[1], day: parts[2]))
    }

    static func weekday(_ date: Date, calendar: Calendar) -> String {
        let f = DateFormatter()
        f.calendar = calendar
        f.timeZone = calendar.timeZone
        f.locale = Locale(identifier: "en_GB")
        f.dateFormat = "EEEE"
        return f.string(from: date)
    }

    /// Beside the heading: "for Friday evening · picked today", or why today's are missing.
    public static func tonightNote(_ t: TonightInfo, now: Date, calendar: Calendar = .current) -> String {
        switch t.state {
        case .offer: return "not turned on"
        case .stale:
            let day = t.day.flatMap { localDay($0, calendar: calendar) }
            let yesterday = calendar.date(byAdding: .day, value: -1, to: now)
            let whose: String
            if let day, let yesterday, calendar.isDate(day, inSameDayAs: yesterday) { whose = "yesterday’s picks" }
            else if let day { whose = "the picks for \(weekday(day, calendar: calendar))" }
            else { whose = "the last picks" }
            let again = t.failure?.reason == .limit ? t.failure?.until.map { "will be tried again on \(Self.day($0, calendar: calendar))" } : nil
            return "\(whose) · today’s couldn’t be made, and \(again ?? "will be tried again tomorrow")"
        case .on, .off:
            let forWhen = t.day.flatMap { localDay($0, calendar: calendar) }.map { "for \(weekday($0, calendar: calendar))\(t.evening ? " evening" : "")" }
            let picked = t.pickedAt.map { at -> String in
                if calendar.isDate(at, inSameDayAs: now) { return "picked today" }
                if let y = calendar.date(byAdding: .day, value: -1, to: now), calendar.isDate(at, inSameDayAs: y) { return "picked yesterday" }
                return "picked on \(Self.day(at, calendar: calendar))"
            }
            return [forWhen, picked].compactMap { $0 }.joined(separator: " · ")
        }
    }

    static func titlesWords(_ t: TonightInfo?) -> String {
        t?.sendsTitles.map { "up to \($0) titles you could watch" } ?? "titles you could watch"
    }

    static func finishedWords(_ t: TonightInfo?) -> String {
        t?.sendsFinished.map { "the last \($0) you finished" } ?? "what you finished lately"
    }

    /// Under the picks.
    public static func tonightMadeBy(_ t: TonightInfo?) -> (bold: String, rest: String) {
        ("Picked by AI from \(titlesWords(t))", "and \(finishedWords(t)). The reasons are its own words.")
    }

    // Worth asking for: under Tonight's picks on iPhone and iPad, as the web and Android word it.

    public static let worthAskingTitle = "Worth asking for"
    public static let worthAskingNote = "not in your library · looked up on TMDB"
    public static let worthAskingFoot = "A model knows nothing released after it was trained, so these lean older than TMDB’s own lists."
    public static let request = "Request"

    /// Under a title worth asking for: "2019 · Show · 2 seasons", "2021 · Movie".
    public static func worthAskingLine(_ r: Requestable) -> String {
        let seasons = r.seasons.filter { $0.number > 0 }.count
        return [r.year.map(String.init), r.mediaType == .movie ? "Movie" : "Show",
                r.mediaType == .tv && seasons > 0 ? plural(seasons, "season") : nil].compactMap { $0 }.joined(separator: " · ")
    }

    /// Where a title worth asking for stands, in place of Request: "Requested
    /// by Jordan", "Requested", "Downloading", "In your library"; nil while
    /// it can be asked for.
    public static func worthAskingState(_ r: Requestable) -> String? {
        switch r.state {
        case .requestable: nil
        case .requested: r.request.map { "Requested by \($0.mine ? "you" : $0.requestedBy)" } ?? "Requested"
        case .downloading: "Downloading"
        case .available: "In your library"
        }
    }

    /// The offer to turn Tonight on: what it sends, to whom, on whose key.
    public static func tonightOffer(_ status: AIStatus?, _ t: TonightInfo?) -> (title: String, body: String) {
        let p = providerWords(status?.key?.providerName)
        let whose = status?.key?.whose == .own ? "on your own key" : status?.admin.map { "on \($0)’s key" } ?? "on the server’s key"
        return ("Get picks for tonight, with a reason for each",
                "Once a day, on a day you open Home. It sends \(titlesWords(t)) and \(finishedWords(t)) to \(p), \(whose). Never your name.")
    }

    public static let turnOnTonight = "Turn on Tonight"
    public static let notNow = "Not now"
    /// Turning it on or Not now failed.
    public static let tonightAnswerFailed = "Nothing changed. Try again."

    /// Apple TV's eyebrow over the focused pick.
    public static let tonightEyebrow = "Tonight · picked for you by AI"

    /// Apple TV's line beside the row's name: "for Friday evening · from what
    /// you could watch and what you finished"; with yesterday's picks, why.
    public static func tvTonightNote(_ t: TonightInfo, now: Date, calendar: Calendar = .current) -> String {
        guard t.state == .on || t.state == .off else { return tonightNote(t, now: now, calendar: calendar) }
        let forWhen = t.day.flatMap { localDay($0, calendar: calendar) }.map { "for \(weekday($0, calendar: calendar))\(t.evening ? " evening" : "")" }
        return [forWhen, "from what you could watch and what you finished"].compactMap { $0 }.joined(separator: " · ")
    }
}
