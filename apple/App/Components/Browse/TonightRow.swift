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

/// Worth asking for, under Tonight's picks on iPhone and iPad: titles the
/// library lacks, found on TMDB, each with its reason and Request, or where
/// its request stands. On the iPad's paged Home they are a screen of their
/// own after Tonight's; two panels side by side where the width allows, so
/// a short screen (an iPhone Duo held wide) still holds them.
struct TonightWorthAsking: View {
    let asks: [TonightAsk]
    let actions: TonightAskActions
    @Environment(AppServices.self) private var services
    @State private var width: CGFloat = 0

    private var columns: Int { width >= 900 && asks.count > 1 ? 2 : 1 }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: 8) { heading; note }
                VStack(alignment: .leading, spacing: 2) { heading; note }
            }
            HStack(alignment: .top, spacing: 12) {
                let perColumn = (asks.count + columns - 1) / columns
                ForEach(0..<columns, id: \.self) { column in
                    panel(Array(asks.dropFirst(column * perColumn).prefix(perColumn)))
                }
            }
            Text(AIWords.worthAskingFoot)
                .font(.footnote)
                .foregroundStyle(Palette.muted)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: columns > 1 ? .infinity : 720, alignment: .leading)
        // The width there is to fill, not the block's own: one column stops at 720.
        .frame(maxWidth: .infinity, alignment: .leading)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("tonight-worth-asking")
    }

    private var heading: some View {
        Text(AIWords.worthAskingTitle)
            .scaledFont(17, weight: .semibold)
            .foregroundStyle(Palette.text)
            .accessibilityAddTraits(.isHeader)
    }

    private var note: some View {
        Text(AIWords.worthAskingNote)
            .scaledFont(13)
            .foregroundStyle(Palette.muted)
            .lineLimit(1)
    }

    private func panel(_ asks: [TonightAsk]) -> some View {
        VStack(spacing: 0) {
            ForEach(Array(asks.enumerated()), id: \.element.id) { index, ask in
                if index > 0 { Divider().overlay(Palette.separator) }
                row(ask)
            }
        }
        .background(Palette.surfaceRaised, in: RoundedRectangle(cornerRadius: 12))
        .clipShape(RoundedRectangle(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Palette.separator))
        .frame(maxWidth: .infinity, alignment: .top)
    }

    private func row(_ ask: TonightAsk) -> some View {
        let title = ask.title
        return HStack(alignment: .center, spacing: 12) {
            Artwork(url: services.library.imageURL(title.posterPath, size: .w185), seed: title.title, maxPixel: 200)
                .frame(width: 40, height: 60)
                .clipShape(RoundedRectangle(cornerRadius: 5))
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(title.title).scaledFont(15, weight: .semibold).foregroundStyle(Palette.text).lineLimit(1)
                Text(AIWords.worthAskingLine(title)).scaledFont(13).foregroundStyle(Palette.muted).lineLimit(1)
                Text(ask.reason)
                    .scaledFont(13)
                    .foregroundStyle(Palette.textSecondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.top, 2)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityElement(children: .combine)
            stateOrRequest(title)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("tonight-ask-\(title.id)")
    }

    @ViewBuilder private func stateOrRequest(_ title: Requestable) -> some View {
        if let state = AIWords.worthAskingState(title) {
            let symbol: Symbol = title.state == .downloading ? .download : title.state == .available ? .downloaded : .chosen
            Text("\(Image(symbol: symbol)) \(state)")
                .scaledFont(13, weight: .semibold)
                .foregroundStyle(title.state == .requested ? Palette.textSecondary : Palette.gold)
                .lineLimit(1)
                .padding(.horizontal, 10)
                .frame(minHeight: 30)
                .background(title.state == .requested ? Palette.outline : Palette.gold.opacity(0.14), in: Capsule())
                .fixedSize()
                .accessibilityIdentifier("tonight-ask-state")
        } else if actions.canRequest(title) {
            Button { actions.request(title) } label: {
                Text("\(Image(symbol: .add)) \(AIWords.request)")
                    .scaledFont(13, weight: .semibold)
                    .foregroundStyle(Palette.gold)
                    .lineLimit(1)
                    .padding(.horizontal, 12)
                    .frame(minHeight: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .background(Palette.gold.opacity(0.14), in: Capsule().inset(by: 7))
            .fixedSize()
            .accessibilityLabel("\(AIWords.request) \(title.title)")
            .accessibilityIdentifier("tonight-request")
        }
    }
}
