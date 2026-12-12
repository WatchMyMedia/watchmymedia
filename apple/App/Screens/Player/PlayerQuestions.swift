import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// The questions about this moment, along the top whenever the controls
/// show: three asked with a tap, and Ask… to type one. A question pauses
/// the picture (the player does that); the answer opens over it.
struct SceneQuestionRow: View {
    let ask: (SceneQuestion, String?) -> Void
    /// The field has the keyboard: the controls stay up while it does.
    let typing: (Bool) -> Void
    /// The three, or under an answer the other two.
    var questions: [SceneQuestion] = SceneQuestion.offered
    var large = false
    @State private var text = ""
    @State private var editing = false
    @FocusState private var focused: Bool

    var body: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 8) {
                ForEach(questions, id: \.self) { question in
                    Button { ask(question, nil) } label: { chip(AIWords.question(question)) }
                        .buttonStyle(.plain)
                        .accessibilityIdentifier("scene-question-\(question.rawValue)")
                }
                field
            }
            .padding(.horizontal, 2)
        }
        .scrollIndicators(.hidden)
        .scrollClipDisabled()
        .accessibilityElement(children: .contain)
        .accessibilityLabel(AIWords.sceneRowLabel)
        .onChange(of: focused) { _, on in
            typing(on)
            if !on && text.isEmpty { editing = false }
        }
    }

    /// Ask… until tapped, then a field that asks on Return.
    @ViewBuilder private var field: some View {
        if editing {
            TextField(AIWords.typeQuestion, text: $text)
                .focused($focused)
                .submitLabel(.send)
                .onSubmit(send)
                .font(.system(size: large ? 15 : 14, weight: .medium))
                .foregroundStyle(.white)
                .tint(Palette.gold)
                .padding(.horizontal, 14)
                .frame(width: large ? 280 : 220, height: large ? 40 : 36)
                .background(.black.opacity(0.55), in: Capsule())
                .overlay(Capsule().strokeBorder(Palette.gold))
                .accessibilityLabel(AIWords.typeQuestionLabel)
                .accessibilityIdentifier("scene-question-field")
                .onAppear { focused = true }
        } else {
            Button { editing = true } label: {
                chip("\(AIWords.typeQuestion)", icon: "keyboard")
            }
            .buttonStyle(.plain)
            .accessibilityLabel(AIWords.typeQuestionLabel)
            .accessibilityIdentifier("scene-question-type")
        }
    }

    private func send() {
        let words = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !words.isEmpty else { return }
        focused = false
        editing = false
        text = ""
        ask(.own, words)
    }

    private func chip(_ title: String, icon: String? = nil) -> some View {
        HStack(spacing: 6) {
            if let icon { Image(systemName: icon).font(.system(size: 12, weight: .semibold)).foregroundStyle(Palette.textSecondary) }
            Text(title).lineLimit(1)
        }
        .font(.system(size: large ? 15 : 14, weight: .semibold))
        .foregroundStyle(.white)
        .padding(.horizontal, 14)
        .frame(height: large ? 40 : 36)
        .background(.black.opacity(0.55), in: Capsule())
        .overlay(Capsule().strokeBorder(.white.opacity(0.28)))
        .contentShape(Capsule())
    }
}

/// The answer to a question about the moment: the picture it was asked at
/// with the people numbered on it, what AI made it from, the question and
/// its answer; then Resume at the moment, the other questions and Ask….
/// On iPhone it rises from the bottom; on iPad it opens at the side.
struct SceneAnswerPanel: View {
    let model: SceneQuestionsModel
    let shown: SceneQuestionsModel.Shown
    let side: Bool
    let ask: (SceneQuestion, String?) -> Void
    let resume: () -> Void
    let close: () -> Void
    let typing: (Bool) -> Void

    private var positionMs: Int { shown.ask.positionMs }

    var body: some View {
        VStack(spacing: 0) {
            if side {
                HStack {
                    Text(AIWords.question(shown.ask.question, text: shown.ask.text))
                        .font(.headline)
                        .foregroundStyle(.white)
                        .lineLimit(2)
                        .accessibilityAddTraits(.isHeader)
                    Spacer(minLength: 8)
                    Button(action: close) {
                        Image(systemName: "xmark").font(.system(size: 15, weight: .semibold)).foregroundStyle(Palette.textSecondary)
                            .frame(width: 44, height: 44).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(AIWords.closeAndResume)
                    .accessibilityIdentifier("scene-answer-close")
                }
                .padding(.leading, 18)
                .padding(.trailing, 6)
                .padding(.top, 6)
            } else {
                Capsule().fill(.white.opacity(0.3)).frame(width: 36, height: 5).padding(.top, 8).padding(.bottom, 4).accessibilityHidden(true)
            }
            ScrollView {
                VStack(alignment: .leading, spacing: 12) { content }
                    .padding(.horizontal, 18)
                    .padding(.vertical, 12)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollBounceBehavior(.basedOnSize)
            footer
        }
        .background(Color(hex: 0x141416).opacity(0.97), in: RoundedRectangle(cornerRadius: side ? 0 : 20))
        .overlay(RoundedRectangle(cornerRadius: side ? 0 : 20).strokeBorder(.white.opacity(0.08)))
        .environment(\.colorScheme, .dark)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("scene-answer")
    }

    @ViewBuilder private var content: some View {
        switch shown {
        case .asking(let ask):
            if !side { questionHeading }
            HStack(alignment: .top, spacing: 10) {
                ProgressView().tint(Palette.gold)
                Text(AIWords.asking(positionMs: ask.positionMs, pictures: model.readsPictures))
                    .font(.subheadline)
                    .foregroundStyle(Palette.textSecondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("scene-asking")
        case .failed(_, let message):
            if !side { questionHeading }
            failure(title: nil, body: message, own: nil)
        case .answered(_, let answer):
            answered(answer)
        }
    }

    private var questionHeading: some View {
        Text(AIWords.question(shown.ask.question, text: shown.ask.text))
            .font(.headline)
            .foregroundStyle(.white)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityAddTraits(.isHeader)
    }

    @ViewBuilder private func answered(_ answer: SceneAnswer) -> some View {
        if answer.outcome == .failed {
            if !side { questionHeading }
            if let failure = answer.failure, failure.reason == .limit {
                let words = AIWords.limitWords(failure, now: .now)
                self.failure(title: words.title, body: words.body, own: words.own)
            } else {
                self.failure(title: nil, body: AIWords.sceneFailed(answer.failure, positionMs: answer.positionMs), own: nil)
            }
        } else {
            if let url = model.frameURL(answer) { frame(answer, url: url) }
            madeBy(answer)
            if let less = AIWords.lessToGoOn(answer.madeFrom) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(less.title).font(.footnote.weight(.semibold)).foregroundStyle(Palette.gold)
                    Text(less.body).font(.footnote).foregroundStyle(Palette.textSecondary).fixedSize(horizontal: false, vertical: true)
                }
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("scene-less-to-go-on")
            }
            if !side { questionHeading.padding(.top, 2) }
            if answer.people.isEmpty || answer.outcome == .unsure {
                if !answer.text.isEmpty {
                    Text(answer.text)
                        .font(.body)
                        .foregroundStyle(.white)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                        .accessibilityIdentifier("scene-answer-text")
                }
                if answer.outcome == .unsure, !answer.cast.isEmpty {
                    Text(AIWords.castLine(answer.cast)).font(.subheadline).foregroundStyle(Palette.textSecondary).fixedSize(horizontal: false, vertical: true)
                }
            } else {
                ForEach(answer.people) { person in personRow(person) }
            }
        }
    }

    /// The picture at the moment, the people's numbers where the model put them.
    private func frame(_ answer: SceneAnswer, url: URL) -> some View {
        let aspect = (answer.frameWidth.map(Double.init) ?? 16) / max(answer.frameHeight.map(Double.init) ?? 9, 1)
        return Color.clear
            .aspectRatio(aspect, contentMode: .fit)
            .overlay { Artwork(url: url, seed: "frame-\(answer.positionMs)", maxPixel: 800) }
            .overlay {
                GeometryReader { proxy in
                    ForEach(answer.people) { person in
                        if let box = person.box {
                            numberMark(person.number)
                                .position(x: proxy.size.width * (box.x + box.width / 2), y: proxy.size.height * max(box.y, 0.06))
                        }
                    }
                }
            }
            .overlay(alignment: .bottomTrailing) {
                Text(formatClock(ms: answer.positionMs))
                    .font(.caption.weight(.semibold).monospacedDigit())
                    .foregroundStyle(.white)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(.black.opacity(0.6), in: RoundedRectangle(cornerRadius: 4))
                    .padding(6)
            }
            .clipShape(RoundedRectangle(cornerRadius: 10))
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(AIWords.framePicture(answer.positionMs))
            .accessibilityIdentifier("scene-frame")
    }

    private func numberMark(_ number: Int) -> some View {
        Text("\(number)")
            .font(.system(size: 13, weight: .bold))
            .foregroundStyle(.black)
            .frame(width: 24, height: 24)
            .background(Palette.gold, in: Circle())
            .overlay(Circle().strokeBorder(.black.opacity(0.4)))
    }

    private func madeBy(_ answer: SceneAnswer) -> some View {
        let words = AIWords.madeFrom(answer)
        return Text("\(Image(systemName: "sparkles")) \(Text(words.bold).bold()) \(words.rest)")
            .font(.footnote)
            .foregroundStyle(Palette.textSecondary)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityLabel("\(words.bold) \(words.rest)")
            .accessibilityIdentifier("scene-made-by")
    }

    private func personRow(_ person: ScenePerson) -> some View {
        HStack(alignment: .top, spacing: 10) {
            numberMark(person.number)
            VStack(alignment: .leading, spacing: 3) {
                personName(person)
                Text(AIWords.personHow(person))
                    .font(.subheadline)
                    .foregroundStyle(Palette.textSecondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("scene-person-\(person.number)")
    }

    /// "Maren Voss · Ines Calder": the character bold, who plays them after.
    private func personName(_ person: ScenePerson) -> Text {
        let character = person.character.flatMap { $0.isEmpty ? nil : $0 }
        let actor = person.actor.flatMap { $0.isEmpty ? nil : $0 }
        switch (character, actor) {
        case (let c?, let a?): return Text("\(Text(c).bold().foregroundStyle(.white)) \(Text("· \(a)").foregroundStyle(Palette.textSecondary))")
        case (let c?, nil): return Text(c).bold().foregroundStyle(.white)
        default: return Text(AIWords.personName(person)).bold().foregroundStyle(.white)
        }
    }

    private func failure(title: String?, body: String, own: String?) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            if let title { Text(title).font(.headline).foregroundStyle(.white) }
            Text(body).font(.subheadline).foregroundStyle(Palette.textSecondary).fixedSize(horizontal: false, vertical: true)
            if let own { Text(own).font(.footnote).foregroundStyle(Palette.muted).fixedSize(horizontal: false, vertical: true) }
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("scene-failed")
    }

    /// Resume at the moment, then the other two questions and Ask….
    private var footer: some View {
        VStack(alignment: .leading, spacing: 10) {
            Button(action: resume) {
                Label(AIWords.resumeAt(positionMs), symbol: .play).lineLimit(1)
            }
            .buttonStyle(PrimaryButtonStyle(height: 46))
            .accessibilityIdentifier("scene-resume")
            SceneQuestionRow(ask: ask, typing: typing, questions: AIWords.otherQuestions(shown.ask.question))
        }
        .padding(.horizontal, 18)
        .padding(.top, 10)
        .padding(.bottom, 14)
        .background(Color(hex: 0x141416))
        .overlay(alignment: .top) { Rectangle().fill(.white.opacity(0.08)).frame(height: 1) }
    }
}
