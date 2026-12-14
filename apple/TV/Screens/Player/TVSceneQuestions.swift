import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// The questions about the moment, folded into a sparkle that nothing shows
/// until Up is pressed (or swiped) while watching. Up pulls them out along
/// the top of the picture, headed by the gold sparkle and its name, with
/// focus straight on a question: the sparkle takes no focus, so each
/// question takes the presses it took before. Three questions, then Ask
/// something else…, which opens tvOS's keyboard screen, where the Siri
/// Remote's microphone dictates. The picture plays on until one is asked.
///
/// Focus opens on the first question, or the one asked last; Left and
/// Right move along them and stop at the ends, the row scrolling inside
/// the safe area if it is longer than the screen; Up does nothing; Down or
/// Menu folds it all away, leaving the picture as it is and the remote
/// with the player. The row doesn't fold by itself.
struct TVSceneQuestionRow: View {
    /// Where focus opens: Who, or the question whose answer just closed.
    let first: SceneQuestion
    let ask: (SceneQuestion, String?) -> Void
    let hide: () -> Void
    @State private var typing = false
    @State private var cut = RowCut()
    @FocusState private var focus: SceneQuestion?

    /// The black behind the row, from the top of the screen.
    private static let scrimHeight: CGFloat = 400
    /// Room in the scrolling row for a focused chip's lift.
    private static let lift: CGFloat = 30

    var body: some View {
        VStack(alignment: .leading, spacing: 28) {
            HStack(spacing: 20) {
                TVQuestionsSparkle()
                Text(AIWords.sceneRowLabel).font(.tv(.callout)).foregroundStyle(Palette.text).lineLimit(1)
            }
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isHeader)
            .accessibilityIdentifier("scene-questions-head")
            questions
        }
        .padding(.horizontal, TVLayout.gutter)
        .padding(.top, TVLayout.safeTop)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(alignment: .top) {
            LinearGradient(stops: [.init(color: .black.opacity(0.85), location: 0), .init(color: .black.opacity(0.55), location: 0.48), .init(color: .clear, location: 1)],
                           startPoint: .top, endPoint: .bottom)
                .frame(height: Self.scrimHeight)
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

    /// The questions as chips, then Ask something else…, in a row that
    /// scrolls inside the safe area when it runs past it; a cut end fades.
    private var questions: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 20) {
                ForEach(SceneQuestion.offered, id: \.self) { question in
                    Button { ask(question, nil) } label: { Text(AIWords.question(question)) }
                        .buttonStyle(TVChipStyle(selected: false, height: 72))
                        .focused($focus, equals: question)
                        .accessibilityIdentifier("scene-question-\(question.rawValue)")
                }
                // The microphone inside the words: a focused chip lifts an Image beside them.
                Button { typing = true } label: { Text("\(Image(systemName: "mic.fill")) \(AIWords.askSomethingElse)") }
                    .buttonStyle(TVChipStyle(selected: false, height: 72))
                    .focused($focus, equals: .own)
                    .accessibilityLabel(AIWords.askSomethingElse)
                    .accessibilityIdentifier("scene-question-own")
                    .background {
                        TVKeyboardScreen(prompt: AIWords.askSomethingElse, open: $typing) { ask(.own, $0) }
                            .frame(width: 1, height: 1)
                            .accessibilityHidden(true)
                    }
            }
            .padding(.vertical, Self.lift)
        }
        .scrollIndicators(.hidden)
        .contentMargins(.horizontal, Self.lift, for: .scrollContent)
        .onScrollGeometryChange(for: RowCut.self) { RowCut($0) } action: { _, now in cut = now }
        // On the scroll view's own frame, which reaches past the gutter for the lift.
        .mask { cut.mask(fade: 200) }
        .padding(.horizontal, -Self.lift)
        .padding(.vertical, -Self.lift)
        .focusSection()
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

/// The questions' sparkle: gold on a round dark plate the size of the
/// player's other buttons. It heads the row and takes no focus.
private struct TVQuestionsSparkle: View {
    var body: some View {
        Image(systemName: "sparkles")
            .font(.system(size: 32, weight: .semibold))
            .foregroundStyle(Palette.gold)
            .frame(width: 72, height: 72)
            .background(Color(hex: 0x0F0F10).opacity(0.82), in: Circle())
            .overlay(Circle().strokeBorder(.white.opacity(0.26), lineWidth: 2))
            .accessibilityHidden(true)
    }
}

/// Which ends of a scrolling row are cut off by its frame.
private struct RowCut: Equatable {
    var leading = false
    var trailing = false

    init() {}

    init(_ geometry: ScrollGeometry) {
        let shown = geometry.visibleRect
        leading = shown.minX > 1
        trailing = shown.maxX < geometry.contentSize.width - 1
    }

    /// Opaque where the row shows whole, fading over `fade` points at a cut end.
    @ViewBuilder func mask(fade: CGFloat) -> some View {
        if !leading && !trailing {
            Color.black
        } else {
            GeometryReader { proxy in
                let edge = min(fade / max(proxy.size.width, 1), 0.5)
                LinearGradient(stops: [
                    .init(color: leading ? .clear : .black, location: 0),
                    .init(color: .black, location: leading ? edge : 0),
                    .init(color: .black, location: trailing ? 1 - edge : 1),
                    .init(color: trailing ? .clear : .black, location: 1),
                ], startPoint: .leading, endPoint: .trailing)
            }
        }
    }
}

/// tvOS's keyboard screen, opened by a button rather than by selecting a
/// text field: a field nobody sees and focus never reaches, made first
/// responder. Done hands over what was typed or dictated; Menu closes the
/// screen and nothing is asked.
private struct TVKeyboardScreen: UIViewRepresentable {
    let prompt: String
    @Binding var open: Bool
    let done: (String) -> Void

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> Field {
        let field = Field()
        field.placeholder = prompt
        field.returnKeyType = .done
        field.alpha = 0
        field.delegate = context.coordinator
        return field
    }

    func updateUIView(_ field: Field, context: Context) {
        let open = $open
        context.coordinator.closed = { open.wrappedValue = false }
        context.coordinator.done = done
        guard open.wrappedValue, !field.isFirstResponder else { return }
        // After this update: taking the keyboard can change state SwiftUI is drawing from.
        Task { @MainActor in
            field.text = ""
            if !field.becomeFirstResponder() { open.wrappedValue = false }
        }
    }

    final class Field: UITextField {
        override var canBecomeFocused: Bool { false }
    }

    final class Coordinator: NSObject, UITextFieldDelegate {
        var closed: () -> Void = {}
        var done: (String) -> Void = { _ in }
        private var submitted = false

        func textFieldShouldReturn(_ field: UITextField) -> Bool {
            submitted = true
            field.resignFirstResponder()
            return true
        }

        func textFieldDidEndEditing(_ field: UITextField, reason: UITextField.DidEndEditingReason) {
            let text = field.text ?? ""
            let asked = submitted
            submitted = false
            field.text = ""
            closed()
            if asked, !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { done(text) }
        }
    }
}

/// The answer, at the side of the paused picture: on the left the title and
/// "Paused at 23:40"; on the right the question, the picture it was asked
/// at with the people numbered on it beside what is happening, who each one
/// is in the story and then what picks them out, what AI made it from, then
/// Resume (where focus opens) and the next question.
///
/// While the answer is awaited the panel holds lines where it will be and
/// what is being read; focus stays on Resume, and Menu stops waiting and
/// plays on, as the hint beside Resume says.
///
/// Focus: Resume first; Up from it reaches what the answer says, a block at
/// a time, so a long one scrolls; Right reaches the next question. Menu on
/// an answer closes it and the picture stays paused, with the questions
/// back and focus on the one asked (as Back does on the other TVs); Resume
/// or Play/Pause plays on.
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

    /// Wide enough for two people and what made the answer at tvOS's text
    /// sizes, with the picture small beside what is happening.
    static let width: CGFloat = 900
    /// The picture beside what is happening.
    private static let frameWidth: CGFloat = 300
    /// The picture above an answer that is all words.
    private static let wideFrameWidth: CGFloat = 420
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
                .font(.tv(.headline, .bold))
                .foregroundStyle(Palette.text)
                .lineLimit(2)
                .accessibilityAddTraits(.isHeader)
                .accessibilityIdentifier("scene-answer-question")
                .padding(.bottom, 20)
            ScrollView {
                VStack(alignment: .leading, spacing: 20) { content }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, 8)
            }
            .scrollClipDisabled(false)
            footer.padding(.top, 20)
        }
        .padding(.leading, 48)
        .padding(.trailing, 96)
        .padding(.top, TVLayout.safeTop)
        .padding(.bottom, TVLayout.safeBottom)
        .frame(width: Self.width)
        .frame(maxHeight: .infinity, alignment: .top)
        .background(Color(hex: 0x141416).opacity(0.97).ignoresSafeArea())
        .overlay(alignment: .leading) { Rectangle().fill(.white.opacity(0.08)).frame(width: 2).ignoresSafeArea() }
    }

    @ViewBuilder private var content: some View {
        switch shown {
        case .asking:
            waiting
        case .failed(_, let message):
            failure(title: nil, body: message, own: nil)
        case .answered(_, let answer):
            answered(answer)
        }
    }

    /// Lines where the answer will be, the first beside where the picture
    /// will be when the model reads it, and what is being read.
    @ViewBuilder private var waiting: some View {
        if model.readsPictures {
            HStack(alignment: .top, spacing: 24) {
                framePlaceholder
                AIWaitingLines([1, 0.92, 0.64], metrics: .tv).padding(.top, 8)
            }
        } else {
            AIWaitingLines([1, 0.92, 0.64], metrics: .tv)
        }
        AIWaitingLines([0.46, 0.96, 0.88], metrics: .tv)
        AIWaitingLines([0.4, 0.94, 0.58], metrics: .tv)
        AIWaitingStatus(model.waitingLine ?? "", font: .tv(.caption1), metrics: .tv)
            .padding(.top, 10)
            .accessibilityIdentifier("scene-asking")
    }

    /// Where the picture at the moment will be, with its time.
    private var framePlaceholder: some View {
        RoundedRectangle(cornerRadius: 14)
            .fill(Color(hex: 0x1C1C1F))
            .aspectRatio(16 / 9, contentMode: .fit)
            .frame(width: Self.frameWidth)
            .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(.white.opacity(0.14), lineWidth: 2))
            .overlay(alignment: .bottomTrailing) { time(positionMs) }
            .accessibilityHidden(true)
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
            let people = answer.outcome == .unsure ? [] : answer.people
            let text = AIWords.sceneText(answer)
            let url = model.frameURL(answer)
            if !people.isEmpty {
                // Who is in the scene: the picture small beside what is happening.
                if let url {
                    Readable {
                        HStack(alignment: .top, spacing: 24) {
                            frame(answer, url: url).frame(width: Self.frameWidth)
                            if let text { sceneText(text) }
                        }
                    }
                    .accessibilityIdentifier("scene-answer-text")
                } else if let text {
                    Readable { sceneText(text) }.accessibilityIdentifier("scene-answer-text")
                }
            } else if let url {
                frame(answer, url: url).frame(width: Self.wideFrameWidth)
            }
            if let less = AIWords.lessToGoOn(answer.madeFrom) {
                Readable {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(less.title).font(.tv(.caption1, .semibold)).foregroundStyle(Palette.gold)
                        Text(less.body).font(.tv(.caption1)).foregroundStyle(Palette.textSecondary).fixedSize(horizontal: false, vertical: true)
                    }
                }
                .accessibilityIdentifier("scene-less-to-go-on")
            }
            if people.isEmpty {
                if let text {
                    Readable {
                        Text(text).font(.tv(.body)).foregroundStyle(Palette.text).fixedSize(horizontal: false, vertical: true)
                    }
                    .accessibilityIdentifier("scene-answer-text")
                }
                if answer.outcome == .unsure, !answer.cast.isEmpty {
                    Text(AIWords.castLine(answer.cast)).font(.tv(.caption1)).foregroundStyle(Palette.textSecondary).fixedSize(horizontal: false, vertical: true)
                }
            } else {
                ForEach(people) { person in
                    Readable { personRow(person) }.accessibilityIdentifier("scene-person-\(person.number)")
                }
            }
            madeBy(answer)
        }
    }

    private func sceneText(_ text: String) -> some View {
        Text(text)
            .font(.tv(.caption1))
            .foregroundStyle(Palette.text)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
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
                            numberMark(person.number, size: 34)
                                .position(x: proxy.size.width * (box.x + box.width / 2), y: proxy.size.height * max(box.y, 0.12))
                        }
                    }
                }
            }
            .overlay(alignment: .bottomTrailing) { time(answer.positionMs) }
            .clipShape(RoundedRectangle(cornerRadius: 14))
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(AIWords.framePicture(answer.positionMs))
            .accessibilityIdentifier("scene-frame")
    }

    private func time(_ positionMs: Int) -> some View {
        Text(formatClock(ms: positionMs))
            .font(.system(size: TVText.caption2.rawValue, weight: .semibold).monospacedDigit())
            .foregroundStyle(.white)
            .padding(.horizontal, 10)
            .padding(.vertical, 2)
            .background(.black.opacity(0.6), in: RoundedRectangle(cornerRadius: 8))
            .padding(10)
    }

    private func numberMark(_ number: Int, size: CGFloat = 40) -> some View {
        Text("\(number)")
            .font(.system(size: 22, weight: .bold))
            .foregroundStyle(.black)
            .frame(width: size, height: size)
            .background(Palette.gold, in: Circle())
            .overlay(Circle().strokeBorder(.black.opacity(0.4), lineWidth: 2))
    }

    private func madeBy(_ answer: SceneAnswer) -> some View {
        let words = AIWords.madeFrom(answer)
        return Text("\(Text(Image(systemName: "sparkles")).foregroundStyle(Palette.gold)) \(Text(words.bold).bold().foregroundStyle(Palette.text)) \(words.rest)")
            .font(.tv(.caption2))
            .foregroundStyle(Palette.textSecondary)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityLabel("\(words.bold) \(words.rest)")
            .accessibilityIdentifier("scene-made-by")
    }

    /// The number, the name and who plays them; under it who they are in the
    /// story and why they are here now; last, smaller, what picks them out.
    private func personRow(_ person: ScenePerson) -> some View {
        HStack(alignment: .top, spacing: 16) {
            numberMark(person.number, size: 36)
            VStack(alignment: .leading, spacing: 4) {
                personName(person)
                let lines = AIWords.personLines(person)
                ForEach(lines, id: \.self) { line in
                    switch line {
                    case .story(let story):
                        Text(story).font(.tv(.caption1)).foregroundStyle(Palette.text).fixedSize(horizontal: false, vertical: true)
                    case .identifies(let how):
                        Text(how)
                            .font(.tv(lines.count > 1 ? .caption2 : .caption1))
                            .foregroundStyle(lines.count > 1 ? Palette.muted : Palette.textSecondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
        }
    }

    /// "Maren Voss · Ines Calder": the character bold, who plays them after, smaller.
    private func personName(_ person: ScenePerson) -> Text {
        let character = person.character.flatMap { $0.isEmpty ? nil : $0 }
        let actor = person.actor.flatMap { $0.isEmpty ? nil : $0 }
        switch (character, actor) {
        case (let c?, let a?):
            return Text("\(Text(c).font(.tv(.body, .bold)).foregroundStyle(Palette.text)) \(Text("· \(a)").font(.tv(.caption2)).foregroundStyle(Palette.textSecondary))")
        case (let c?, nil): return Text(c).font(.tv(.body, .bold)).foregroundStyle(Palette.text)
        default: return Text(AIWords.personName(person)).font(.tv(.body, .bold)).foregroundStyle(Palette.text)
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

    /// Resume, then the next question; while the answer is awaited, Resume
    /// and what Menu does instead.
    private var footer: some View {
        HStack(spacing: 16) {
            Button(action: resume) { Text("\(Image(symbol: .play)) \(AIWords.resume)") }
                .buttonStyle(TVButtonStyle(kind: .primary))
                .focused($focus, equals: .resume)
                .accessibilityLabel(AIWords.resumeAt(positionMs))
                .accessibilityIdentifier("scene-resume")
            if shown.waits {
                Spacer(minLength: 16)
                stopWaitingHint
            } else if let next = AIWords.otherQuestions(shown.ask.question).first {
                Button { ask(next, nil) } label: { Text(AIWords.question(next)) }
                    .buttonStyle(TVButtonStyle(fontSize: TVText.caption1.rawValue))
                    .focused($focus, equals: .question(next))
                    .accessibilityIdentifier("scene-question-\(next.rawValue)")
                Spacer(minLength: 0)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .focusSection()
    }

    /// "[Menu] Stops waiting and plays on".
    private var stopWaitingHint: some View {
        HStack(spacing: 10) {
            Text(AIWords.tvStopWaiting.key)
                .font(.tv(.caption2, .bold))
                .foregroundStyle(Palette.text)
                .padding(.horizontal, 8)
                .padding(.vertical, 2)
                .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(Palette.textSecondary, lineWidth: 2))
            Text(AIWords.tvStopWaiting.does)
                .font(.tv(.caption2))
                .foregroundStyle(Palette.textSecondary)
                .lineLimit(1)
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(AIWords.tvStopWaiting.key): \(AIWords.tvStopWaiting.does)")
        .accessibilityIdentifier("scene-stop-waiting")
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
