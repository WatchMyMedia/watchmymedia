import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// Recap, beside Resume: a ghost button with a gold spark. It stands as
/// wide as Resume once the person last watched a while ago.
struct RecapButton: View {
    let model: RecapModel
    var height: CGFloat = 46

    var body: some View {
        Button { Task { await model.press() } } label: {
            Label {
                Text(AIWords.recapButton)
            } icon: {
                Image(systemName: "sparkles").foregroundStyle(Palette.gold)
            }
            .lineLimit(1)
        }
        .buttonStyle(GhostButtonStyle(height: height, fullWidth: true))
        .disabled(model.open && model.making)
        .accessibilityIdentifier("recap-button")
    }
}

/// The story so far, under the buttons once Recap is pressed: up to the
/// person's place, what happened last time, and that AI made it from what
/// the server has of the show and nothing after their place. While it is
/// made, lines where it will be and what is being read, which says once it
/// has run long that the model is still working; failed, why and Try
/// again. Closing it keeps the recap: pressing Recap again shows it
/// without asking.
struct RecapSection: View {
    let model: RecapModel
    @Environment(\.horizontalSizeClass) private var sizeClass

    var body: some View {
        if let shown = model.shown {
            VStack(alignment: .leading, spacing: 10) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(AIWords.recapHeading)
                            .scaledFont(17, weight: .semibold)
                            .foregroundStyle(Palette.text)
                            .accessibilityAddTraits(.isHeader)
                        if let upTo = model.recap?.upTo {
                            Text(AIWords.upTo(upTo)).scaledFont(13).foregroundStyle(Palette.muted)
                        }
                    }
                    .accessibilityElement(children: .combine)
                    Spacer(minLength: 0)
                    Button(action: model.close) {
                        Image(systemName: "xmark")
                            .font(.system(size: 15, weight: .semibold))
                            .foregroundStyle(Palette.textSecondary)
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .padding(.trailing, -10)
                    .accessibilityLabel(AIWords.closeRecap)
                    .accessibilityIdentifier("recap-close")
                }
                switch shown {
                case .making(let words):
                    AIWaitingView(groups: AIWaitingView.longAnswer, text: words, font: .subheadline, metrics: .phone)
                        .padding(.top, 4)
                        .accessibilityElement(children: .combine)
                        .accessibilityIdentifier("recap-making")
                case .story(let story, let lastTime):
                    Text(story)
                        .scaledFont(15)
                        .lineSpacing(3)
                        .foregroundStyle(Palette.text)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                        .accessibilityIdentifier("recap-story")
                    if let lastTime, !lastTime.isEmpty {
                        Text(AIWords.lastTime(model.recap?.upTo))
                            .scaledFont(14, weight: .semibold)
                            .foregroundStyle(Palette.textSecondary)
                            .padding(.top, 2)
                            .accessibilityAddTraits(.isHeader)
                        Text(lastTime)
                            .scaledFont(15)
                            .lineSpacing(3)
                            .foregroundStyle(Palette.text)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    let by = AIWords.recapMadeBy(model.recap?.upTo)
                    Text("\(Text(Image(systemName: "sparkles")).foregroundStyle(Palette.gold)) \(Text(by.bold).bold()) \(by.rest)")
                        .scaledFont(13)
                        .foregroundStyle(Palette.muted)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.top, 2)
                        .accessibilityLabel("\(by.bold) \(by.rest)")
                        .accessibilityIdentifier("recap-made-by")
                case .failed(let title, let body):
                    VStack(alignment: .leading, spacing: 4) {
                        Text(title).scaledFont(15, weight: .semibold).foregroundStyle(Palette.text)
                        Text(body).scaledFont(14).foregroundStyle(Palette.textSecondary).fixedSize(horizontal: false, vertical: true)
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityIdentifier("recap-failed")
                    Button { Task { await model.tryAgain() } } label: { TryAgainLabel(SettingsWords.tryAgain) }
                        .buttonStyle(SmallGhostButtonStyle())
                        .accessibilityIdentifier("recap-try-again")
                }
            }
            .padding(16)
            .frame(maxWidth: sizeClass.isWide ? 640 : .infinity, alignment: .leading)
            .background(Palette.surfaceRaised, in: RoundedRectangle(cornerRadius: 14))
            .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(Palette.gold.opacity(0.28)))
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("recap")
        }
    }
}
