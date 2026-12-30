import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// Select episodes…: the show's episodes with a file in the system's list in
/// edit mode, so a drag down the circles ticks as it goes. A season a tab,
/// each with how many of it are ticked; the ticks last across the tabs. On
/// iPad a centred sheet, its rows with stills.
struct EpisodePickerSheet: View {
    @Bindable var model: EpisodePickerModel
    /// The page's width: inside a form sheet the size class is compact.
    let wide: Bool
    @Environment(AppServices.self) private var services
    @Environment(\.dismiss) private var dismiss

    private var selection: TitleSelection { model.selection }

    var body: some View {
        VStack(spacing: 0) {
            header
            tabs
            seasonLine
            Divider().overlay(Palette.outline)
            list
        }
        .selectionOverlays(selection)
        .safeAreaInset(edge: .bottom, spacing: 0) {
            SelectionBottomBar(selection: selection, watchlist: false, downloads: services.downloads.canDownload, delete: askDelete)
        }
        .background(Palette.sheet)
        .task { await model.run() }
        // A confirmed delete ends selecting, and the sheet with it.
        .onChange(of: selection.active) { _, active in if !active { dismiss() } }
        .onDisappear { selection.cancel() }
        .presentationDragIndicator(.visible)
        .frame(idealWidth: wide ? 680 : nil, idealHeight: wide ? 770 : nil)
        .presentationSizing(.form.fitted(horizontal: wide, vertical: wide))
        .preferredColorScheme(.dark)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("episode-picker")
    }

    private var header: some View {
        ZStack {
            VStack(spacing: 2) {
                Text("Select episodes")
                    .font(.system(size: 17, weight: .semibold))
                    .foregroundStyle(Palette.text)
                    .accessibilityAddTraits(.isHeader)
                Text(model.countLine)
                    .font(.system(size: 13))
                    .foregroundStyle(Palette.muted)
                    .monospacedDigit()
                    .accessibilityAddTraits(.updatesFrequently)
                    .accessibilityIdentifier("episode-picker-count")
            }
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }
                    .font(.system(size: 17))
                    .foregroundStyle(Palette.gold)
                    .frame(minHeight: 44)
                    .keyboardShortcut(.cancelAction)
                    .accessibilityIdentifier("episode-picker-cancel")
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 14)
        .padding(.bottom, 6)
    }

    private var tabs: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 4) {
                ForEach(model.tabs, id: \.self) { number in
                    let on = model.tab == number
                    let ticked = model.picked(in: number)
                    Button { model.tab = number } label: {
                        HStack(spacing: 6) {
                            Text(model.tabName(number))
                            if ticked > 0 {
                                Text(formatCount(ticked))
                                    .font(.system(size: 12, weight: .bold))
                                    .monospacedDigit()
                                    .foregroundStyle(Palette.ground)
                                    .padding(.horizontal, 6)
                                    .frame(minWidth: 20, minHeight: 18)
                                    .background(Palette.gold, in: Capsule())
                            }
                        }
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(on ? Palette.text : Palette.muted)
                        .padding(.horizontal, 10)
                        .frame(minHeight: 44)
                        .overlay(alignment: .bottom) {
                            if on { Rectangle().fill(Palette.gold).frame(height: 2) }
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(on ? .isSelected : [])
                    .accessibilityLabel(ticked > 0 ? "\(model.tabName(number)), \(formatCount(ticked)) selected" : model.tabName(number))
                }
            }
            .padding(.horizontal, 6)
        }
        .scrollIndicators(.hidden)
        .overlay(alignment: .bottom) { Rectangle().fill(Palette.outline).frame(height: 1) }
    }

    private var seasonLine: some View {
        HStack {
            Button(model.seasonButton) { model.toggleSeason() }
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(Palette.gold)
                .frame(minHeight: 44)
                .disabled(model.episodes.isEmpty)
                .accessibilityIdentifier("episode-picker-season")
            Spacer()
            Text(model.seasonCount)
                .font(.system(size: 13))
                .foregroundStyle(Palette.muted)
                .monospacedDigit()
        }
        .padding(.horizontal, 16)
        .frame(minHeight: 46)
    }

    @ViewBuilder private var list: some View {
        switch model.seasons {
        case .loading:
            ProgressView().tint(Palette.muted).frame(maxWidth: .infinity, maxHeight: .infinity)
        case .failed(let message):
            ErrorState(message: message, retry: { await model.load() })
                .frame(maxHeight: .infinity)
        case .loaded:
            List(selection: ticks) {
                ForEach(model.episodes) { episode in
                    row(episode)
                        .tag(episode.id)
                        .listRowBackground(Palette.sheet)
                        .listRowSeparatorTint(Palette.outline)
                }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .environment(\.editMode, .constant(.active))
            .tint(Palette.gold)
            .accessibilityLabel(model.tabName(model.tab))
        }
    }

    /// The list's ticks for the tab, read and written through the selection.
    private var ticks: Binding<Set<Int>> {
        Binding {
            Set(model.episodes.filter { model.isPicked($0) }.map(\.id))
        } set: { now in
            for episode in model.episodes where now.contains(episode.id) != model.isPicked(episode) {
                model.toggle(episode)
            }
        }
    }

    private func row(_ episode: EpisodeDetail) -> some View {
        HStack(spacing: 12) {
            if wide {
                Color.clear
                    .frame(width: 112, height: 63)
                    .overlay { Artwork(url: services.library.imageURL(episode.stillPath, size: .w300), seed: "\(model.showID)-\(episode.id)") }
                    .clipShape(RoundedRectangle(cornerRadius: 6))
                    .accessibilityHidden(true)
            }
            VStack(alignment: .leading, spacing: 2) {
                Text("\(episode.number). \(episode.title)")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(Palette.text)
                    .lineLimit(1)
                Text(model.line(episode))
                    .font(.system(size: 13))
                    .foregroundStyle(Palette.muted)
                    .lineLimit(1)
            }
            Spacer(minLength: 8)
            if let state = model.state(episode) {
                HStack(spacing: 4) {
                    // The symbol reads as Selected to VoiceOver, which here would say the row is ticked.
                    if episode.watched { Image(symbol: .watched).font(.system(size: 12, weight: .bold)).accessibilityHidden(true) }
                    Text(state)
                }
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(episode.watched ? Palette.gold : Palette.muted)
            }
        }
        .frame(minHeight: wide ? 72 : 52)
        .accessibilityElement(children: .combine)
        .accessibilityLabel([model.name(episode), model.line(episode), model.state(episode)].compactMap { $0 }.joined(separator: ", "))
    }

    private func askDelete() {
        Task {
            let away = await services.auth.adminAccess() == .away
            selection.askDelete(away: away, account: services.auth.user?.name)
        }
    }
}
