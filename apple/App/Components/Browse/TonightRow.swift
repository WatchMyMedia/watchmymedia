import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// Tonight's offer on Home, in the row's place: what it would do, what it
/// sends and to whom, and Turn on Tonight or Not now. Not now takes it
/// away for good; turned on, the row of picks takes its place.
struct TonightOfferCard: View {
    let row: ScreenRow
    let actions: TonightOfferActions

    var body: some View {
        let words = AIWords.tonightOffer(actions.status, row.tonight)
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(AIWords.tonightTitle)
                    .scaledFont(20, weight: .semibold)
                    .foregroundStyle(Palette.text)
                    .accessibilityAddTraits(.isHeader)
                Text(row.tonight.map { AIWords.tonightNote($0, now: .now) } ?? "")
                    .scaledFont(13)
                    .foregroundStyle(Palette.muted)
            }
            Text(words.title)
                .font(.headline)
                .foregroundStyle(Palette.text)
                .fixedSize(horizontal: false, vertical: true)
            Text(words.body)
                .font(.subheadline)
                .foregroundStyle(Palette.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 8) { buttons }
                VStack(alignment: .leading, spacing: 4) { buttons }
            }
            .padding(.top, 2)
            if let error = actions.error {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(Palette.warning)
                    .speaksSaving(.failed(error))
                    .accessibilityIdentifier("tonight-offer-error")
            }
        }
        .padding(16)
        .frame(maxWidth: 720, alignment: .leading)
        .background(Palette.surfaceRaised, in: RoundedRectangle(cornerRadius: 14))
        .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(Palette.gold.opacity(0.32)))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("tonight-offer")
    }

    @ViewBuilder private var buttons: some View {
        Button { actions.answer(true) } label: {
            BusyLabel(title: AIWords.turnOnTonight, busy: actions.answering == true)
        }
        .buttonStyle(PrimaryButtonStyle(height: 44, fullWidth: false))
        .disabled(actions.answering != nil)
        .accessibilityIdentifier("tonight-turn-on")
        Button(AIWords.notNow) { actions.answer(false) }
            .buttonStyle(GoldTextButtonStyle(font: .subheadline.weight(.semibold)))
            .padding(.horizontal, 8)
            .disabled(actions.answering != nil)
            .accessibilityIdentifier("tonight-not-now")
    }
}

/// Under Tonight's picks: they were picked by AI, from what, and that the reasons are its own words.
struct TonightMadeBy: View {
    let row: ScreenRow

    var body: some View {
        let words = AIWords.tonightMadeBy(row.tonight)
        Text("\(Image(systemName: "sparkles")) \(Text(words.bold).bold()) \(words.rest)")
            .font(.footnote)
            .foregroundStyle(Palette.muted)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: 720, alignment: .leading)
            .accessibilityLabel("\(words.bold) \(words.rest)")
            .accessibilityIdentifier("tonight-made-by")
    }
}
