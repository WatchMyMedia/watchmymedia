import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// The story so far, over a show's page once Recap is pressed: up to the
/// person's place, what happened last time and what AI made it from; while
/// it is made, lines where it will be and what is being read, which says
/// once it has run long that the model is still working (Resume and Close
/// stay in reach); failed, why and Try again.
/// Resume plays the episode on top; Close and Menu go back to Recap on the
/// page. Closing keeps the recap, so Recap shows it again without asking.
///
/// Focus: it opens on Resume (Try again when it failed), with Close beside
/// it. A story longer than the screen scrolls between the heading and the
/// buttons, which stay, and says to swipe up to read more: Up reaches it,
/// Up and Down move it, and Down at its end comes back to the button it
/// came from (`TVReadingBody`).
struct TVRecapView: View {
    let model: RecapModel
    /// "Resume S3 E7", or nil when nothing plays from here.
    let resumeTitle: String?
    let resume: () -> Void
    @FocusState private var focused: Choice?

    private enum Choice: Hashable { case resume, tryAgain, close }

    var body: some View {
        VStack(alignment: .leading, spacing: 26) {
            VStack(alignment: .leading, spacing: 8) {
                Text(AIWords.recapHeading)
                    .font(.tv(.title3))
                    .foregroundStyle(Palette.text)
                    .accessibilityAddTraits(.isHeader)
                if let upTo = model.recap?.upTo {
                    Text(AIWords.upTo(upTo, capitalised: true)).font(.tv(.body)).foregroundStyle(Palette.gold)
                }
            }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("recap-heading")
            TVReadingBody(id: "recap-body", label: readingLabel, fills: false, spacing: 26, actions: $focused) { shown }
            buttons
        }
        .frame(maxWidth: 1200, alignment: .leading)
        .padding(.horizontal, TVLayout.gutter)
        .padding(.vertical, 80)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
        .background(Palette.ground.opacity(0.97).ignoresSafeArea())
        .defaultFocus($focused, resumeTitle == nil ? .close : .resume)
        .onExitCommand(perform: model.close)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("recap")
    }

    /// What VoiceOver reads once Up reaches a long story.
    private var readingLabel: String {
        guard case .story(let story, let lastTime)? = model.shown else { return AIWords.recapHeading }
        return [story, lastTime].compactMap { $0 }.joined(separator: " ")
    }

    /// The story so far and last time, or the wait for them, or why there is none.
    @ViewBuilder private var shown: some View {
        switch model.shown {
        case .making(let words)?:
            AIWaitingView(groups: AIWaitingView.longAnswer, text: words, font: .tv(.body), metrics: .tv)
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("recap-making")
        case .story(let story, let lastTime)?:
            Text(story)
                .font(.tv(.body))
                .lineSpacing(6)
                .foregroundStyle(Palette.text)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("recap-story")
            if let lastTime, !lastTime.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    Text(AIWords.lastTime(model.recap?.upTo)).font(.tv(.callout)).foregroundStyle(Palette.textSecondary)
                    Text(lastTime).font(.tv(.body)).lineSpacing(6).foregroundStyle(Palette.text).fixedSize(horizontal: false, vertical: true)
                }
                .accessibilityElement(children: .combine)
            }
            let by = AIWords.recapMadeBy(model.recap?.upTo)
            Text("\(Text(Image(systemName: "sparkles")).foregroundStyle(Palette.gold)) \(Text(by.bold).bold()) \(by.rest)")
                .font(.tv(.caption1))
                .foregroundStyle(Palette.muted)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("recap-made-by")
        case .failed(let title, let body)?:
            VStack(alignment: .leading, spacing: 10) {
                Text(title).font(.tv(.headline)).foregroundStyle(Palette.text)
                Text(body).font(.tv(.body)).foregroundStyle(Palette.textSecondary).fixedSize(horizontal: false, vertical: true)
            }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("recap-failed")
        case nil:
            EmptyView()
        }
    }

    /// Resume (Try again when it failed) and Close.
    private var buttons: some View {
        HStack(spacing: 24) {
            if case .failed? = model.shown {
                Button { Task { await model.tryAgain() } } label: { Text("\(Image(symbol: .tryAgain)) \(SettingsWords.tryAgain)") }
                    .buttonStyle(TVButtonStyle(kind: .primary))
                    .focused($focused, equals: .tryAgain)
                    .accessibilityIdentifier("recap-try-again")
            } else if let resumeTitle {
                Button(action: resume) { Text("\(Image(symbol: .play)) \(resumeTitle)") }
                    .buttonStyle(TVButtonStyle(kind: .primary))
                    .focused($focused, equals: .resume)
                    .accessibilityIdentifier("recap-resume")
            }
            Button(AIWords.close, action: model.close)
                .buttonStyle(TVButtonStyle())
                .focused($focused, equals: .close)
                .accessibilityIdentifier("recap-close")
        }
        .padding(.top, 8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .focusSection()
    }
}
