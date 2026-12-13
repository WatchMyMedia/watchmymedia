import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// Ask, offered in search once the words read as a question: "Ask: …" and
/// where the words go, then "Search titles for these words" and that typing
/// sends nothing. Both are rows across the width, one move down from the
/// keyboard; Ask is first.
struct TVAskOffer: View {
    let typed: String
    let provider: String?
    let ask: () -> Void
    /// Back to the titles' own search (an answer showing goes).
    let titles: () -> Void

    var body: some View {
        let words = AIWords.askRow(typed, provider: provider)
        VStack(alignment: .leading, spacing: 14) {
            Button(action: ask) { row(words.title, note: words.note, icon: "sparkles") }
                .buttonStyle(TVAskRowStyle())
                .accessibilityIdentifier("ask-offer")
            Button(action: titles) { row(AIWords.searchTitlesRow.title, note: AIWords.searchTitlesRow.note, icon: Symbol.search.name) }
                .buttonStyle(TVAskRowStyle())
                .accessibilityIdentifier("ask-search-titles")
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .focusSection()
    }

    private func row(_ title: String, note: String, icon: String) -> some View {
        // The icon in the text: a focused borderless label would lift an Image of its own.
        VStack(alignment: .leading, spacing: 4) {
            Text("\(Image(systemName: icon)) \(title)").font(.tv(.callout)).lineLimit(1)
            Text(note).font(.tv(.caption1))
        }
        .accessibilityElement(children: .combine)
    }
}

/// A wide row of Ask's: white with dark words when focused.
struct TVAskRowStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View { Styled(configuration: configuration) }

    private struct Styled: View {
        let configuration: Configuration
        @Environment(\.isFocused) private var focused

        var body: some View {
            configuration.label
                .foregroundStyle(focused ? Palette.ground : Palette.text)
                .padding(.horizontal, 32)
                .padding(.vertical, 18)
                .frame(maxWidth: 1400, alignment: .leading)
                .background(focused ? Palette.text : Palette.surfaceRaised, in: RoundedRectangle(cornerRadius: 16))
                .scaleEffect(focused && !configuration.isPressed ? 1.02 : 1)
                .shadow(color: .black.opacity(focused ? 0.5 : 0), radius: focused ? 20 : 0, y: focused ? 14 : 0)
                .animation(.easeOut(duration: 0.15), value: focused)
        }
    }
}

/// The answer to a question asked in search, under Ask's rows: what it was
/// read as (chips; a removable one comes off on Select), who did that, and
/// the library's titles in a row; or nothing fitting and what would; or
/// words it couldn't read, with plain title matches; or the call failing.
struct TVAskAnswer: View {
    let model: AskModel
    let poster: (BrowseItem) -> AnyView

    var body: some View {
        switch model.phase {
        case .idle:
            EmptyView()
        case .asking:
            // Lines where the answer will be, and what is being done; it says once
            // the wait has run long that the model is still working.
            AIWaitingView(groups: AIWaitingView.answer, text: model.waitingLine ?? AIWords.asking, font: .tv(.body), metrics: .tv)
                .frame(maxWidth: 1000, alignment: .leading)
                .padding(.horizontal, TVLayout.gutter)
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("ask-asking")
        case .answered(let answer):
            answered(answer)
        case .failed(_, let gone, let message):
            let words = AIWords.askFailed(gone: gone, message: message)
            notice(words.title, words.body, id: "ask-failed")
        }
    }

    @ViewBuilder private func answered(_ answer: AskAnswer) -> some View {
        switch answer.outcome {
        case .results, .none:
            VStack(alignment: .leading, spacing: 22) {
                chips(answer)
                madeBy
                if let error = model.refilterError {
                    Text(error).font(.tv(.caption1)).foregroundStyle(Palette.warning).padding(.horizontal, TVLayout.gutter)
                        .accessibilityIdentifier("ask-refilter-failed")
                }
            }
            if answer.outcome == .results {
                ShelfRow(title: AIWords.inYourLibrary, detail: AIWords.resultsNote(answer), items: answer.items.map(AskCard.init)) { card in
                    poster(card.item)
                }
                .accessibilityIdentifier("ask-results")
            } else {
                let words = AIWords.noneWords(answer)
                VStack(alignment: .leading, spacing: 24) {
                    notice(words.title, words.body, id: "ask-none", padded: false)
                    if !words.offers.isEmpty {
                        HStack(spacing: 16) {
                            ForEach(words.offers, id: \.part) { offer in
                                Button(offer.label) { Task { await model.remove(offer.part) } }
                                    .buttonStyle(TVChipStyle(selected: false))
                                    .disabled(model.refiltering)
                                    .accessibilityIdentifier("ask-widen-\(offer.part)")
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .focusSection()
                    }
                }
                .padding(.horizontal, TVLayout.gutter)
            }
        case .unclear:
            let words = AIWords.unclearWords(answer.failure, matches: answer.items.count)
            notice(words.title, words.body, id: "ask-unclear")
            if !answer.items.isEmpty {
                ShelfRow(title: AIWords.titlesWithTheseWords, detail: formatCount(answer.items.count), items: answer.items.map(AskCard.init)) { card in
                    poster(card.item)
                }
            }
        }
    }

    /// "Read as", then a chip for each part across the width, so Up from the
    /// titles reaches them; Select takes a removable one off.
    private func chips(_ answer: AskAnswer) -> some View {
        HStack(spacing: 16) {
            Text("\(Image(systemName: "sparkles")) \(AIWords.readAs)")
                .font(.tv(.caption1, .semibold))
                .foregroundStyle(Palette.gold)
                .padding(.trailing, 8)
            ForEach(answer.parts) { part in
                Button { Task { await model.remove(part.part) } } label: { chipText(part) }
                .buttonStyle(TVChipStyle(selected: false, height: 56, fontSize: TVText.caption1.rawValue))
                .disabled(!part.removable || model.refiltering)
                .accessibilityLabel(part.removable ? AIWords.removeChip(part) : [part.label, part.value].filter { !$0.isEmpty }.joined(separator: " "))
                .accessibilityIdentifier("ask-chip-\(part.part)")
            }
            if model.refiltering { ProgressView() }
        }
        .padding(.horizontal, TVLayout.gutter)
        .frame(maxWidth: .infinity, alignment: .leading)
        .focusSection()
        .accessibilityElement(children: .contain)
        .accessibilityLabel("What your question was read as")
    }

    /// The part's label, dimmer than its value in the chip's own colour, so
    /// it reads on the focused chip's white too. Both are `Text`: a label
    /// joined into a `String` drew the `Text`'s description instead.
    private func chipText(_ part: AskPart) -> Text {
        if part.label.isEmpty { return Text(part.value) }
        return Text("\(Text(part.label).foregroundStyle(.secondary)) \(part.value)")
    }

    private var madeBy: some View {
        let words = AIWords.askMadeBy(tv: true)
        return Text("\(Text(words.bold).bold()) \(words.rest)")
            .font(.tv(.caption1))
            .foregroundStyle(Palette.muted)
            .padding(.horizontal, TVLayout.gutter)
            .accessibilityIdentifier("ask-made-by")
    }

    private func notice(_ title: String, _ body: String, id: String, padded: Bool = true) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(title).font(.tv(.headline)).foregroundStyle(Palette.text)
            Text(body).font(.tv(.body)).foregroundStyle(Palette.textSecondary).frame(maxWidth: 1300, alignment: .leading)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.horizontal, padded ? TVLayout.gutter : 0)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier(id)
    }
}

/// A title in Ask's row, keyed so two servers' ids never collide.
struct AskCard: Identifiable, Hashable {
    let item: BrowseItem
    var id: String { item.cardID }
}
