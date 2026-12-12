import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// The questions about the moment, along the top of the picture once Up is
/// pressed (or swiped) while watching: the title, the three questions and
/// Ask something else, which opens tvOS's keyboard screen, where the Siri
/// Remote's microphone dictates. The picture plays on until one is asked.
///
/// Focus opens on the first question, or the one asked last; Left and
/// Right move along them; Down or Menu puts them away, leaving the picture
/// as it is.
struct TVSceneQuestionRow: View {
    let title: String
    let subtitle: String?
    /// Where focus opens: Who, or the question whose answer just closed.
    let first: SceneQuestion
    let ask: (SceneQuestion, String?) -> Void
    let hide: () -> Void
    @State private var typed = ""
    @FocusState private var focus: SceneQuestion?

    var body: some View {
        VStack(alignment: .leading, spacing: 26) {
            VStack(alignment: .leading, spacing: 6) {
                Text(title).font(.tv(.headline, .bold)).foregroundStyle(Palette.text).lineLimit(1)
                if let subtitle, !subtitle.isEmpty {
                    Text(subtitle).font(.tv(.body)).foregroundStyle(Palette.textSecondary).lineLimit(1)
                }
            }
            .accessibilityElement(children: .combine)
            HStack(spacing: 20) {
                ForEach(SceneQuestion.offered, id: \.self) { question in
                    Button { ask(question, nil) } label: { Text(AIWords.question(question)) }
                        .buttonStyle(TVChipStyle(selected: false, height: 72))
                        .focused($focus, equals: question)
                        .accessibilityIdentifier("scene-question-\(question.rawValue)")
                }
                // Dictated or typed on tvOS's own keyboard screen; Done asks.
                TextField(AIWords.askSomethingElse, text: $typed)
                    .font(.tv(.body, .semibold))
                    .frame(width: 520)
                    .focused($focus, equals: .own)
                    .onSubmit {
                        let text = typed
                        typed = ""
                        ask(.own, text)
                    }
                    .accessibilityLabel(AIWords.askSomethingElse)
                    .accessibilityIdentifier("scene-question-own")
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .focusSection()
            Text(AIWords.tvQuestionsHint).font(.tv(.caption1)).foregroundStyle(Palette.muted)
        }
        .padding(.horizontal, TVLayout.gutter)
        .padding(.top, TVLayout.safeTop)
        .padding(.bottom, 60)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background {
            LinearGradient(colors: [.black.opacity(0.85), .black.opacity(0.55), .clear], startPoint: .top, endPoint: .bottom)
                .ignoresSafeArea()
        }
        .frame(maxHeight: .infinity, alignment: .top)
        // The player under them was just disabled, and focus left with nowhere set to go:
        // asked for until it lands (tvOS 27.2 simulator, where `defaultFocus` alone left it nowhere).
        .task { await focusOn(first) }
        .onMoveCommand { if $0 == .down { hide() } }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(AIWords.sceneRowLabel)
        .accessibilityIdentifier("scene-questions")
    }
}

extension TVSceneQuestionRow {
    /// Moves focus to `question`, asking again until it lands, unless it already went to another.
    private func focusOn(_ question: SceneQuestion) async {
        for _ in 0..<20 {
            if focus != nil { return }
            focus = question
            try? await Task.sleep(for: .milliseconds(150))
        }
    }
}

/// The answer, at the side of the paused picture: on the left the title and
/// "Paused at 23:40"; on the right the question, the picture it was asked
/// at with the people numbered on it, who they are, what AI made it from,
/// then Resume (where focus opens) and the other questions.
///
/// Focus: Resume first; Up from it reaches what the answer says, a block at
/// a time, so a long one scrolls; Down reaches the other questions. Menu
/// closes the answer and the picture stays paused, with the questions back
/// and focus on the one asked (as Back does on the other TVs); Resume or
/// Play/Pause plays on.
struct TVSceneAnswer: View {
    let model: SceneQuestionsModel
    let shown: SceneQuestionsModel.Shown
    let title: String
    let subtitle: String?
    let ask: (SceneQuestion, String?) -> Void
    let resume: () -> Void
    @FocusState private var focus: Place?

    private enum Place: Hashable {
        case resume
        case question(SceneQuestion)
    }

    static let width: CGFloat = 780
    private var positionMs: Int { shown.ask.positionMs }

    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            VStack(alignment: .leading, spacing: 8) {
                Text(title).font(.tv(.headline, .bold)).foregroundStyle(Palette.text).lineLimit(1)
                if let subtitle, !subtitle.isEmpty {
                    Text(subtitle).font(.tv(.body)).foregroundStyle(Palette.textSecondary).lineLimit(1)
                }
                Text("\(Image(systemName: "pause.fill")) \(AIWords.pausedAt(positionMs))")
                    .font(.tv(.caption1, .semibold))
                    .foregroundStyle(Palette.gold)
                    .padding(.top, 6)
                    .accessibilityIdentifier("scene-paused-at")
            }
            .accessibilityElement(children: .combine)
            .padding(.leading, TVLayout.gutter)
            .padding(.top, TVLayout.safeTop)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .background {
                LinearGradient(colors: [.black.opacity(0.7), .clear], startPoint: .top, endPoint: .center).ignoresSafeArea()
            }
            panel
        }
        // The question that had focus went with the row: Resume is asked for until focus lands.
        .task {
            for _ in 0..<20 {
                if focus != nil { return }
                focus = .resume
                try? await Task.sleep(for: .milliseconds(150))
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("scene-answer")
    }

    private var panel: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(AIWords.question(shown.ask.question, text: shown.ask.text))
                .font(.tv(.headline))
                .foregroundStyle(Palette.text)
                .lineLimit(2)
                .accessibilityAddTraits(.isHeader)
                .padding(.bottom, 20)
            ScrollView {
                VStack(alignment: .leading, spacing: 20) { content }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, 8)
            }
            .scrollClipDisabled(false)
            footer.padding(.top, 20)
        }
        .padding(.horizontal, 48)
        .padding(.top, TVLayout.safeTop)
        .padding(.bottom, TVLayout.safeBottom)
        .frame(width: Self.width)
        .frame(maxHeight: .infinity, alignment: .top)
        .background(Color(hex: 0x141416).opacity(0.97).ignoresSafeArea())
        .overlay(alignment: .leading) { Rectangle().fill(.white.opacity(0.08)).frame(width: 2).ignoresSafeArea() }
    }

    @ViewBuilder private var content: some View {
        switch shown {
        case .asking(let ask):
            HStack(alignment: .top, spacing: 20) {
                TVSpinner()
                Text(AIWords.asking(positionMs: ask.positionMs, pictures: model.readsPictures))
                    .font(.tv(.body))
                    .foregroundStyle(Palette.textSecondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("scene-asking")
        case .failed(_, let message):
            failure(title: nil, body: message, own: nil)
        case .answered(_, let answer):
            answered(answer)
        }
    }

    @ViewBuilder private func answered(_ answer: SceneAnswer) -> some View {
        if answer.outcome == .failed {
            if let failure = answer.failure, failure.reason == .limit {
                let words = AIWords.limitWords(failure, now: .now)
                self.failure(title: words.title, body: words.body, own: words.own)
            } else {
                failure(title: nil, body: AIWords.sceneFailed(answer.failure, positionMs: answer.positionMs), own: nil)
            }
        } else {
            if let url = model.frameURL(answer) { frame(answer, url: url) }
            if let less = AIWords.lessToGoOn(answer.madeFrom) {
                Readable {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(less.title).font(.tv(.caption1, .semibold)).foregroundStyle(Palette.gold)
                        Text(less.body).font(.tv(.caption1)).foregroundStyle(Palette.textSecondary).fixedSize(horizontal: false, vertical: true)
                    }
                }
                .accessibilityIdentifier("scene-less-to-go-on")
            }
            if answer.people.isEmpty || answer.outcome == .unsure {
                if !answer.text.isEmpty {
                    Readable {
                        Text(answer.text).font(.tv(.body)).foregroundStyle(Palette.text).fixedSize(horizontal: false, vertical: true)
                    }
                    .accessibilityIdentifier("scene-answer-text")
                }
                if answer.outcome == .unsure, !answer.cast.isEmpty {
                    Text(AIWords.castLine(answer.cast)).font(.tv(.caption1)).foregroundStyle(Palette.textSecondary).fixedSize(horizontal: false, vertical: true)
                }
            } else {
                ForEach(answer.people) { person in
                    Readable { personRow(person) }.accessibilityIdentifier("scene-person-\(person.number)")
                }
            }
            madeBy(answer)
        }
    }

    /// The picture at the moment, the people's numbers where the model put them.
    private func frame(_ answer: SceneAnswer, url: URL) -> some View {
        let aspect = (answer.frameWidth.map(Double.init) ?? 16) / max(answer.frameHeight.map(Double.init) ?? 9, 1)
        return Color.clear
            .aspectRatio(aspect, contentMode: .fit)
            .overlay { Artwork(url: url, seed: "frame-\(answer.positionMs)", maxPixel: 1000) }
            .overlay {
                GeometryReader { proxy in
                    ForEach(answer.people) { person in
                        if let box = person.box {
                            numberMark(person.number)
                                .position(x: proxy.size.width * (box.x + box.width / 2), y: proxy.size.height * max(box.y, 0.08))
                        }
                    }
                }
            }
            .overlay(alignment: .bottomTrailing) {
                Text(formatClock(ms: answer.positionMs))
                    .font(.system(size: TVText.caption2.rawValue, weight: .semibold).monospacedDigit())
                    .foregroundStyle(.white)
                    .padding(.horizontal, 10)
                    .padding(.vertical, 4)
                    .background(.black.opacity(0.6), in: RoundedRectangle(cornerRadius: 6))
                    .padding(10)
            }
            .clipShape(RoundedRectangle(cornerRadius: 14))
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(AIWords.framePicture(answer.positionMs))
            .accessibilityIdentifier("scene-frame")
    }

    private func numberMark(_ number: Int) -> some View {
        Text("\(number)")
            .font(.system(size: 22, weight: .bold))
            .foregroundStyle(.black)
            .frame(width: 40, height: 40)
            .background(Palette.gold, in: Circle())
            .overlay(Circle().strokeBorder(.black.opacity(0.4), lineWidth: 2))
    }

    private func madeBy(_ answer: SceneAnswer) -> some View {
        let words = AIWords.madeFrom(answer)
        return Text("\(Image(systemName: "sparkles")) \(Text(words.bold).bold()) \(words.rest)")
            .font(.tv(.caption1))
            .foregroundStyle(Palette.textSecondary)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityLabel("\(words.bold) \(words.rest)")
            .accessibilityIdentifier("scene-made-by")
    }

    private func personRow(_ person: ScenePerson) -> some View {
        HStack(alignment: .top, spacing: 18) {
            numberMark(person.number)
            VStack(alignment: .leading, spacing: 6) {
                personName(person).font(.tv(.body))
                Text(AIWords.personHow(person))
                    .font(.tv(.caption1))
                    .foregroundStyle(Palette.textSecondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    /// "Maren Voss · Ines Calder": the character bold, who plays them after.
    private func personName(_ person: ScenePerson) -> Text {
        let character = person.character.flatMap { $0.isEmpty ? nil : $0 }
        let actor = person.actor.flatMap { $0.isEmpty ? nil : $0 }
        switch (character, actor) {
        case (let c?, let a?): return Text("\(Text(c).bold().foregroundStyle(Palette.text)) \(Text("· \(a)").foregroundStyle(Palette.textSecondary))")
        case (let c?, nil): return Text(c).bold().foregroundStyle(Palette.text)
        default: return Text(AIWords.personName(person)).bold().foregroundStyle(Palette.text)
        }
    }

    private func failure(title: String?, body: String, own: String?) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            if let title { Text(title).font(.tv(.callout)).foregroundStyle(Palette.text) }
            Text(body).font(.tv(.body)).foregroundStyle(Palette.textSecondary).fixedSize(horizontal: false, vertical: true)
            if let own { Text(own).font(.tv(.caption1)).foregroundStyle(Palette.muted).fixedSize(horizontal: false, vertical: true) }
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("scene-failed")
    }

    /// Resume, then the other two questions.
    private var footer: some View {
        VStack(alignment: .leading, spacing: 16) {
            Button(action: resume) { Text("\(Image(symbol: .play)) \(AIWords.resumeAt(positionMs))") }
                .buttonStyle(TVButtonStyle(kind: .primary))
                .focused($focus, equals: .resume)
                .accessibilityIdentifier("scene-resume")
            ForEach(AIWords.otherQuestions(shown.ask.question), id: \.self) { question in
                Button { ask(question, nil) } label: { Text(AIWords.question(question)) }
                    .buttonStyle(TVButtonStyle(height: 68, fontSize: TVText.caption1.rawValue))
                    .focused($focus, equals: .question(question))
                    .accessibilityIdentifier("scene-question-\(question.rawValue)")
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .focusSection()
    }
}

/// A block of the answer that takes focus, so Up from Resume reaches a long
/// answer and the panel scrolls to it; focused, a faint plate behind it.
private struct Readable<Content: View>: View {
    @ViewBuilder let content: Content
    @FocusState private var focused: Bool

    var body: some View {
        content
            .padding(14)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(focused ? Color.white.opacity(0.08) : .clear, in: RoundedRectangle(cornerRadius: 14))
            .focusable()
            .focused($focused)
            .accessibilityElement(children: .combine)
    }
}
