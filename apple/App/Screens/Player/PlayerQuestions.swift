import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// The questions about this moment behind one sparkle under Close: out
/// beside it while ``SceneQuestionsFold/isOut`` (the tap that shows the
/// controls pulls them out), folded into it otherwise. The sparkle is always
/// a menu of the same questions, so a finger can press it, slide to a
/// question and lift to ask. On iPad the pointer resting on it brings the
/// questions out. The rules are the Kit's (`SceneQuestionsFold`).
struct SceneQuestionsSparkle: View {
    let model: PlayerChromeModel
    let ask: (SceneQuestion, String?) -> Void
    var metrics: PlayerMetrics = .phone
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var large: Bool { metrics.sidePanelPicker }

    var body: some View {
        let fold = model.questionsFold
        HStack(spacing: large ? 10 : 8) {
            sparkle(out: fold.isOut)
            if fold.isOut {
                SceneQuestionRow(
                    ask: ask,
                    typing: { model.holdQuestions("typing", $0) },
                    large: large,
                    editing: Binding(get: { fold.typing }, set: { $0 ? model.askSomethingElse() : model.stopTyping() }),
                    fieldAlone: true,
                    scrolling: { model.holdQuestions("scrolling", $0) }
                )
                .onHover { model.holdQuestions("pointerOnQuestions", $0) }
                .transition(reduceMotion ? .opacity : .opacity.combined(with: .move(edge: .leading)))
            }
        }
        .animation(.easeOut(duration: 0.2), value: fold.isOut)
        .animation(.easeOut(duration: 0.2), value: fold.typing)
    }

    /// The sparkle, gold, on the player's round dark button; edged in gold while the questions are out.
    private func sparkle(out: Bool) -> some View {
        Menu {
            Section(AIWords.sceneRowLabel) {
                ForEach(SceneQuestion.offered, id: \.self) { question in
                    Button(AIWords.question(question)) { ask(question, nil) }
                        .accessibilityIdentifier("scene-menu-\(question.rawValue)")
                }
            }
            Section {
                Button(AIWords.askSomethingElse) { model.askSomethingElse() }
                    .accessibilityIdentifier("scene-menu-type")
            }
            // Open: the questions fold into it, and the controls stay so the menu keeps its button.
            Color.clear.frame(width: 0, height: 0)
                .onAppear { model.questionsMenu(open: true) }
                .onDisappear { model.questionsMenu(open: false) }
        } label: {
            Image(systemName: "sparkles")
                .font(.system(size: metrics.buttonIcon + 4, weight: .semibold))
                .foregroundStyle(Palette.gold)
                .frame(width: metrics.button, height: metrics.button)
                .background(out ? Palette.gold.opacity(0.2) : PlayerStyle.scrim, in: Circle())
                .overlay(Circle().strokeBorder(Palette.gold.opacity(out ? 0.55 : 0)))
                .contentShape(Circle())
        }
        .menuOrder(.fixed)
        .menuStyle(.button)
        .buttonStyle(.plain)
        .hoverEffect(.lift)
        .onHover { model.holdQuestions("pointer", $0) }
        .iconOnly(AIWords.sceneRowLabel, systemImage: "sparkles")
        .accessibilityIdentifier("scene-questions")
    }
}

/// The questions as chips that scroll sideways: the three, or under an
/// answer the other two, then Ask something else…, which opens a field that
/// asks on Return. A question pauses the picture (the player does that);
/// the answer opens over it.
struct SceneQuestionRow: View {
    let ask: (SceneQuestion, String?) -> Void
    /// The field has the keyboard: the controls stay up while it does.
    let typing: (Bool) -> Void
    /// The three, or under an answer the other two.
    var questions: [SceneQuestion] = SceneQuestion.offered
    var large = false
    /// Whether the field is open, where someone else keeps it (the sparkle's
    /// fold, which the menu also opens it from); nil keeps it the row's own.
    var editing: Binding<Bool>?
    /// The field stands alone while open, the questions making way for it.
    var fieldAlone = false
    /// The row is being scrolled: it stays out meanwhile.
    var scrolling: ((Bool) -> Void)?
    @State private var text = ""
    @State private var ownEditing = false
    @FocusState private var focused: Bool

    private var isEditing: Bool { editing?.wrappedValue ?? ownEditing }

    private func setEditing(_ on: Bool) {
        if let editing { editing.wrappedValue = on } else { ownEditing = on }
    }

    var body: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 8) {
                if !(fieldAlone && isEditing) {
                    ForEach(questions, id: \.self) { question in
                        Button { ask(question, nil) } label: { chip(AIWords.question(question)) }
                            .buttonStyle(.plain)
                            .accessibilityIdentifier("scene-question-\(question.rawValue)")
                    }
                }
                field
            }
            .padding(.horizontal, 2)
        }
        .scrollIndicators(.hidden)
        .scrollClipDisabled()
        .onScrollPhaseChange { _, phase in scrolling?(phase.isScrolling) }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(AIWords.sceneRowLabel)
        .onChange(of: focused) { _, on in
            typing(on)
            if !on && text.isEmpty { setEditing(false) }
        }
    }

    /// Ask something else… until tapped, then a field that asks on Return.
    @ViewBuilder private var field: some View {
        if isEditing {
            TextField(AIWords.askSomethingElse, text: $text)
                .focused($focused)
                .submitLabel(.send)
                .onSubmit(send)
                .font(.system(size: large ? 15 : 14, weight: .medium))
                .foregroundStyle(.white)
                .tint(Palette.gold)
                .padding(.horizontal, 14)
                .frame(width: large ? 320 : 280, height: large ? 40 : 36)
                .background(.black.opacity(0.55), in: Capsule())
                .overlay(Capsule().strokeBorder(Palette.gold))
                .accessibilityLabel(AIWords.typeQuestionLabel)
                .accessibilityIdentifier("scene-question-field")
                .onAppear { focused = true }
        } else {
            Button { setEditing(true) } label: {
                chip(AIWords.askSomethingElse, icon: "keyboard")
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("scene-question-type")
        }
    }

    private func send() {
        let words = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !words.isEmpty else { return }
        // Asking folds the questions and closes the field; the keyboard goes after.
        text = ""
        ask(.own, words)
        setEditing(false)
        focused = false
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
/// with the people numbered on it, the question, what is happening, and
/// each person: who they are in the story first, then what picks them out;
/// what AI made it from; then Resume at the moment and the other questions.
/// While the answer is awaited, lines where it will be and what is being
/// read, with Resume still in reach.
///
/// On iPhone it rises from the bottom, the picture beside the answer where
/// there is room (in landscape) and above it otherwise; on iPad it opens at
/// the side, with what made it and Resume at the foot. An answer longer
/// than the room scrolls above Resume, which stays, its edges fading where
/// there is more (`readingFade`).
struct SceneAnswerPanel: View {
    let model: SceneQuestionsModel
    let shown: SceneQuestionsModel.Shown
    let side: Bool
    /// The sheet's width when the picture goes beside the answer; nil when it goes above.
    var columnsWidth: CGFloat? = nil
    let ask: (SceneQuestion, String?) -> Void
    let resume: () -> Void
    let close: () -> Void
    let typing: (Bool) -> Void
    @Environment(\.dynamicTypeSize) private var typeSize
    @ScaledMetric(relativeTo: .footnote) private var lineHeight: CGFloat = 12
    @ScaledMetric(relativeTo: .footnote) private var lineGap: CGFloat = 9
    @ScaledMetric(relativeTo: .subheadline) private var leftColumn: CGFloat = 236

    private var positionMs: Int { shown.ask.positionMs }
    /// Two columns only while the words still fit beside the picture.
    private var twoColumns: Bool { columnsWidth != nil && !side && !typeSize.isAccessibilitySize }
    /// The picture's column: as drawn, or narrower on a small screen turned
    /// (the Duo's outer one), so the words keep most of the width.
    private var pictureColumn: CGFloat { min(leftColumn, max(((columnsWidth ?? 0) - 54) * 0.42, 160)) }
    private var waitMetrics: AIWaitingMetrics {
        AIWaitingMetrics(lineHeight: lineHeight, lineGap: lineGap, groupGap: lineGap + 5, sparkGap: 8)
    }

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
                Group {
                    if twoColumns {
                        HStack(alignment: .top, spacing: 18) {
                            if hasPicture {
                                VStack(alignment: .leading, spacing: 10) { picture }
                                    .frame(width: pictureColumn)
                            }
                            VStack(alignment: .leading, spacing: 10) {
                                questionHeading
                                words
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                        }
                    } else {
                        VStack(alignment: .leading, spacing: 12) {
                            picture
                            if !side { questionHeading.padding(.top, 2) }
                            words
                        }
                    }
                }
                .padding(.horizontal, 18)
                .padding(.vertical, 12)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollBounceBehavior(.basedOnSize)
            .readingFade()
            .accessibilityIdentifier("scene-answer-body")
            footer
        }
        .background(Color(hex: 0x141416).opacity(0.97), in: RoundedRectangle(cornerRadius: side ? 0 : 20))
        .overlay(RoundedRectangle(cornerRadius: side ? 0 : 20).strokeBorder(.white.opacity(0.08)))
        .environment(\.colorScheme, .dark)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("scene-answer")
    }

    /// There is a picture, or a place for one, or the words on what made the answer.
    private var hasPicture: Bool {
        switch shown {
        case .asking: model.readsPictures && (twoColumns || side)
        case .failed: false
        case .answered(_, let answer): answer.outcome != .failed
        }
    }

    /// The picture at the moment (or where it will be while the answer is
    /// awaited) and, on iPhone, what AI made the answer from. Its place is
    /// kept only beside the wait or in iPad's panel: across a phone's sheet
    /// it would push the wait's words out of sight on a short screen.
    @ViewBuilder private var picture: some View {
        switch shown {
        case .asking:
            if model.readsPictures, twoColumns || side { framePlaceholder }
        case .failed:
            EmptyView()
        case .answered(_, let answer):
            if answer.outcome != .failed {
                if let url = model.frameURL(answer) { frame(answer, url: url) }
                if !side { madeBy(answer) }
                lessToGoOn(answer)
            }
        }
    }

    /// The answer's words, or the wait for them.
    @ViewBuilder private var words: some View {
        switch shown {
        case .asking:
            AIWaitingView(groups: side ? AIWaitingView.longAnswer : AIWaitingView.answer, text: model.waitingLine ?? "",
                          font: .footnote, metrics: waitMetrics)
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("scene-asking")
        case .failed(_, let message):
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
            if let failure = answer.failure, failure.reason == .limit {
                let words = AIWords.limitWords(failure, now: .now)
                self.failure(title: words.title, body: words.body, own: words.own)
            } else {
                self.failure(title: nil, body: AIWords.sceneFailed(answer.failure, positionMs: answer.positionMs), own: nil)
            }
        } else {
            let people = answer.outcome == .unsure ? [] : answer.people
            // What is happening first; for who is in the scene it says why these people are in it.
            if let text = AIWords.sceneText(answer) {
                Text(text)
                    .font(people.isEmpty ? .body : .subheadline)
                    .foregroundStyle(.white)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                    .accessibilityIdentifier("scene-answer-text")
            }
            if people.isEmpty {
                if answer.outcome == .unsure, !answer.cast.isEmpty {
                    Text(AIWords.castLine(answer.cast)).font(.subheadline).foregroundStyle(Palette.textSecondary).fixedSize(horizontal: false, vertical: true)
                }
            } else {
                ForEach(people) { person in personRow(person) }
            }
        }
    }

    @ViewBuilder private func lessToGoOn(_ answer: SceneAnswer) -> some View {
        if let less = AIWords.lessToGoOn(answer.madeFrom) {
            VStack(alignment: .leading, spacing: 2) {
                Text(less.title).font(.footnote.weight(.semibold)).foregroundStyle(Palette.gold)
                Text(less.body).font(.footnote).foregroundStyle(Palette.textSecondary).fixedSize(horizontal: false, vertical: true)
            }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("scene-less-to-go-on")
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
            .overlay(alignment: .bottomTrailing) { time(answer.positionMs) }
            .clipShape(RoundedRectangle(cornerRadius: 10))
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(AIWords.framePicture(answer.positionMs))
            .accessibilityIdentifier("scene-frame")
    }

    /// Where the picture will be once the answer comes, with its time.
    private var framePlaceholder: some View {
        RoundedRectangle(cornerRadius: 10)
            .fill(Palette.sheet)
            .aspectRatio(16 / 9, contentMode: .fit)
            .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(.white.opacity(0.14)))
            .overlay(alignment: .bottomTrailing) { time(positionMs) }
            .accessibilityHidden(true)
    }

    private func time(_ positionMs: Int) -> some View {
        Text(formatClock(ms: positionMs))
            .font(.caption.weight(.semibold).monospacedDigit())
            .foregroundStyle(.white)
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background(.black.opacity(0.6), in: RoundedRectangle(cornerRadius: 4))
            .padding(6)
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
        return Text("\(Text(Image(systemName: "sparkles")).foregroundStyle(Palette.gold)) \(Text(words.bold).bold()) \(words.rest)")
            .font(.footnote)
            .foregroundStyle(Palette.textSecondary)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityLabel("\(words.bold) \(words.rest)")
            .accessibilityIdentifier("scene-made-by")
    }

    /// The number, the name and who plays them; under it who they are in the
    /// story and why they are here now; last, smaller, what picks them out.
    private func personRow(_ person: ScenePerson) -> some View {
        HStack(alignment: .top, spacing: 10) {
            numberMark(person.number)
            VStack(alignment: .leading, spacing: 2) {
                personName(person)
                let lines = AIWords.personLines(person)
                ForEach(lines, id: \.self) { line in
                    switch line {
                    case .story(let story):
                        Text(story).font(.footnote).foregroundStyle(Palette.text).fixedSize(horizontal: false, vertical: true)
                    case .identifies(let how):
                        Text(how)
                            .font(lines.count > 1 ? .caption : .footnote)
                            .foregroundStyle(lines.count > 1 ? Palette.muted : Palette.textSecondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("scene-person-\(person.number)")
    }

    /// "Maren Voss · Ines Calder": the character bold, who plays them after, smaller.
    private func personName(_ person: ScenePerson) -> Text {
        let character = person.character.flatMap { $0.isEmpty ? nil : $0 }
        let actor = person.actor.flatMap { $0.isEmpty ? nil : $0 }
        switch (character, actor) {
        case (let c?, let a?):
            return Text("\(Text(c).font(.subheadline.weight(.semibold)).foregroundStyle(.white)) \(Text("· \(a)").font(.footnote).foregroundStyle(Palette.muted))")
        case (let c?, nil): return Text(c).font(.subheadline.weight(.semibold)).foregroundStyle(.white)
        default: return Text(AIWords.personName(person)).font(.subheadline.weight(.semibold)).foregroundStyle(.white)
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

    /// Resume at the moment and the other questions; only Resume while the
    /// answer is awaited. On iPad what made the answer comes first, and
    /// Resume last, across the panel.
    @ViewBuilder private var footer: some View {
        let others = AIWords.otherQuestions(shown.ask.question)
        Group {
            if side {
                VStack(alignment: .leading, spacing: 12) {
                    if case .answered(_, let answer) = shown, answer.outcome != .failed { madeBy(answer) }
                    if !shown.waits {
                        FlowLayout(spacing: 8, lineSpacing: 8) {
                            ForEach(others, id: \.self) { question in
                                Button { ask(question, nil) } label: { Text(AIWords.question(question)) }
                                    .buttonStyle(QuestionChipStyle())
                                    .accessibilityIdentifier("scene-question-\(question.rawValue)")
                            }
                        }
                    }
                    resumeButton
                }
            } else if twoColumns {
                HStack(spacing: 8) {
                    resumeButton.fixedSize()
                    if !shown.waits { SceneQuestionRow(ask: ask, typing: typing, questions: others) }
                }
            } else {
                VStack(alignment: .leading, spacing: 10) {
                    resumeButton
                    if !shown.waits { SceneQuestionRow(ask: ask, typing: typing, questions: others) }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 18)
        .padding(.top, 10)
        .padding(.bottom, 14)
        .background(Color(hex: 0x141416))
        .overlay(alignment: .top) { Rectangle().fill(.white.opacity(0.08)).frame(height: 1) }
    }

    private var resumeButton: some View {
        Button(action: resume) {
            Label(AIWords.resumeAt(positionMs), symbol: .play).lineLimit(1)
        }
        .buttonStyle(PrimaryButtonStyle(height: 46, fullWidth: !twoColumns))
        .accessibilityIdentifier("scene-resume")
    }
}

/// One of the other questions under an answer on iPad, as the player's own row draws them.
private struct QuestionChipStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.subheadline.weight(.semibold))
            .foregroundStyle(.white)
            .padding(.horizontal, 14)
            .frame(minHeight: 36)
            .background(.black.opacity(configuration.isPressed ? 0.75 : 0.55), in: Capsule())
            .overlay(Capsule().strokeBorder(.white.opacity(0.28)))
            .contentShape(Capsule())
    }
}
