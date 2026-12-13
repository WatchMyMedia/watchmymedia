import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// Ask, offered over the titles once the words read as a question: the
/// question, and where those words go when it is tapped. Typing sends
/// nothing; only this does.
struct AskOfferRow: View {
    let typed: String
    let provider: String?
    let ask: () -> Void

    var body: some View {
        let words = AIWords.askRow(typed, provider: provider)
        Button(action: ask) {
            HStack(alignment: .top, spacing: 12) {
                Image(systemName: "sparkles")
                    .font(.system(size: 17, weight: .semibold))
                    .foregroundStyle(Palette.gold)
                    .frame(width: 34, height: 34)
                    .background(Palette.gold.opacity(0.16), in: Circle())
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(words.title)
                        .scaledFont(15, weight: .semibold)
                        .foregroundStyle(Palette.text)
                        .lineLimit(2)
                    Text(words.note)
                        .scaledFont(13)
                        .foregroundStyle(Palette.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .multilineTextAlignment(.leading)
                Image(symbol: .opensPage)
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(Palette.faint)
                    .padding(.top, 10)
                    .accessibilityHidden(true)
            }
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Palette.surfaceRaised, in: RoundedRectangle(cornerRadius: 12))
            .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Palette.gold.opacity(0.32)))
            .contentShape(RoundedRectangle(cornerRadius: 12))
        }
        .buttonStyle(CardButtonStyle())
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("ask-offer")
    }
}

/// The answer to a question asked in search, in place of the titles'
/// groups: what it was read as (chips that come off), who did that, and the
/// library's titles; or nothing fitting, with what would; or words it
/// couldn't read, with plain title matches; or the call failing.
struct AskAnswerView: View {
    let model: AskModel
    let open: (BrowseItem) -> Void
    let imageURL: (BrowseItem) -> URL?
    @Environment(\.horizontalSizeClass) private var sizeClass

    private var wide: Bool { sizeClass.isWide }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            switch model.phase {
            case .idle:
                EmptyView()
            case .asking:
                // Lines where the answer will be, and what is being done; it says once
                // the wait has run long that the model is still working.
                AIWaitingView(groups: AIWaitingView.answer, text: model.waitingLine ?? AIWords.asking, font: .subheadline, metrics: .phone)
                    .frame(maxWidth: wide ? 560 : .infinity, alignment: .leading)
                    .padding(.vertical, 8)
                    .accessibilityElement(children: .combine)
                    .accessibilityIdentifier("ask-asking")
            case .answered(let answer):
                answered(answer)
            case .failed(_, let gone, let message):
                let words = AIWords.askFailed(gone: gone, message: message)
                notice(title: words.title, body: words.body, id: "ask-failed")
            }
        }
    }

    @ViewBuilder private func answered(_ answer: AskAnswer) -> some View {
        switch answer.outcome {
        case .results, .none:
            chips(answer)
            madeBy
            if let error = model.refilterError {
                Text(error)
                    .scaledFont(13)
                    .foregroundStyle(Palette.warning)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("ask-refilter-failed")
            }
            if answer.outcome == .results {
                SectionHeading(AIWords.inYourLibrary, detail: AIWords.resultsNote(answer))
                    .padding(.top, 6)
                    .accessibilityIdentifier("ask-results-heading")
                grid(answer.items)
            } else {
                nothingFits(answer)
            }
        case .unclear:
            let words = AIWords.unclearWords(answer.failure, matches: answer.items.count)
            notice(title: words.title, body: words.body, id: "ask-unclear")
            if !answer.items.isEmpty {
                SectionHeading(AIWords.titlesWithTheseWords, detail: formatCount(answer.items.count)).padding(.top, 6)
                grid(answer.items)
            }
        }
    }

    /// "Read as" and a chip for each part; a removable one comes off on a tap.
    private func chips(_ answer: AskAnswer) -> some View {
        FlowLayout(spacing: 8, lineSpacing: 8) {
            Text("\(Text(Image(systemName: "sparkles")).foregroundStyle(Palette.gold)) \(AIWords.readAs)")
                .scaledFont(13, weight: .semibold)
                .foregroundStyle(Palette.textSecondary)
                .accessibilityIdentifier("ask-read-as")
            ForEach(answer.parts) { part in
                Button { Task { await model.remove(part.part) } } label: { chipLabel(part) }
                    .buttonStyle(CardButtonStyle())
                    .disabled(!part.removable || model.refiltering)
                    .accessibilityLabel(part.removable ? AIWords.removeChip(part) : [part.label, part.value].filter { !$0.isEmpty }.joined(separator: " "))
                    .accessibilityIdentifier("ask-chip-\(part.part)")
            }
            if model.refiltering { ProgressView().controlSize(.small).tint(Palette.gold) }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("What your question was read as")
    }

    private func chipLabel(_ part: AskPart) -> some View {
        HStack(spacing: 5) {
            if !part.label.isEmpty {
                Text(part.label).scaledFont(11, weight: .semibold).foregroundStyle(Palette.muted)
            }
            Text(part.value).scaledFont(13, weight: .semibold).foregroundStyle(Palette.text).lineLimit(1)
            if part.removable {
                Image(systemName: "xmark").font(.system(size: 10, weight: .bold)).foregroundStyle(Palette.muted)
            }
        }
        .padding(.horizontal, 10)
        .frame(minHeight: 32)
        .background(Palette.surfaceRaised, in: Capsule())
        .overlay(Capsule().strokeBorder(Palette.outlineStrong))
        .contentShape(Capsule())
    }

    private var madeBy: some View {
        let words = AIWords.askMadeBy(tv: false)
        return Text("\(Image(systemName: "sparkles")) \(Text(words.bold).bold()) \(words.rest)")
            .scaledFont(13)
            .foregroundStyle(Palette.muted)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityLabel("\(words.bold) \(words.rest)")
            .accessibilityIdentifier("ask-made-by")
    }

    /// Nothing fits every part: what would, each a button that takes that part off.
    private func nothingFits(_ answer: AskAnswer) -> some View {
        let words = AIWords.noneWords(answer)
        return VStack(alignment: .leading, spacing: 10) {
            notice(title: words.title, body: words.body, id: "ask-none")
            if !words.offers.isEmpty {
                FlowLayout(spacing: 8, lineSpacing: 8) {
                    ForEach(words.offers, id: \.part) { offer in
                        Button(offer.label) { Task { await model.remove(offer.part) } }
                            .buttonStyle(SmallGhostButtonStyle())
                            .disabled(model.refiltering)
                            .accessibilityIdentifier("ask-widen-\(offer.part)")
                    }
                }
            }
        }
    }

    private func notice(title: String, body: String, id: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title)
                .scaledFont(17, weight: .semibold)
                .foregroundStyle(Palette.text)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
            Text(body)
                .scaledFont(15)
                .foregroundStyle(Palette.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier(id)
    }

    /// Three posters across on iPhone, as many as fit on iPad.
    private func grid(_ items: [BrowseItem]) -> some View {
        let columns = wide
            ? [GridItem(.adaptive(minimum: PadLayout.posterMinimum), spacing: 16, alignment: .top)]
            : Array(repeating: GridItem(.flexible(), spacing: 12, alignment: .top), count: 3)
        return LazyVGrid(columns: columns, spacing: 16) {
            ForEach(items, id: \.cardID) { item in
                Button { open(item) } label: {
                    PosterCard(item: item, imageURL: imageURL(item), compact: true)
                }
                .buttonStyle(CardButtonStyle())
                .accessibilityIdentifier("ask-result-\(item.cardID)")
            }
        }
    }
}
