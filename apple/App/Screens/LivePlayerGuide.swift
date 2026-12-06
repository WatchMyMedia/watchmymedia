import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// The guide inside the phone's player: upright under the pinned picture
/// (the Channels / Guide switch's Guide), and on its side around the picture
/// drawn small at the top left (`beside`). The selected programme, Go to
/// channel, the days and the grid. It opens on the programme being watched;
/// Watch on another channel's programme changes the picture (upright, where
/// it is; on its side, back to the full picture), and nothing in it leaves
/// the player.
struct LivePlayerGuide: View {
    let player: LivePlayerModel
    @Bindable var guide: LiveGuideModel
    /// On its side: where the picture is drawn small. The selected programme sits to its right.
    let beside: CGRect?
    @Environment(LiveExtrasStore.self) private var extras
    @Environment(LiveRecordingsStore.self) private var recordings
    @Environment(\.liveRemind) private var remind

    /// The channel playing (or tuning): marked in the grid.
    private var watching: String? { player.state.channel?.id }

    var body: some View {
        TimelineView(.periodic(from: .now, by: 30)) { context in
            let now = context.date
            if let beside {
                VStack(alignment: .leading, spacing: 10) {
                    HStack(alignment: .top, spacing: 16) {
                        VStack(alignment: .leading, spacing: 6) {
                            // The picture is drawn here by the player, small, in its own place.
                            Color.clear.frame(width: beside.width, height: beside.height)
                            if let channel = player.listedChannel ?? player.state.channel {
                                Text(livePlayingLine(channel, now: now))
                                    .font(.footnote.weight(.semibold)).foregroundStyle(Palette.textSecondary).lineLimit(1)
                                    .frame(width: beside.width, alignment: .leading)
                            }
                        }
                        selectedCard(now: now, beside: true)
                    }
                    .padding(.horizontal, 16).padding(.top, 12)
                    ScrollView { content(now: now) }
                }
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 12) {
                        selectedCard(now: now, beside: false)
                        search
                        days
                        content(now: now).padding(.horizontal, -16)
                    }
                    .padding(.horizontal, 16).padding(.vertical, 12)
                }
            }
        }
        .foregroundStyle(Palette.text)
        .liveRemindFlow()
        .task {
            await guide.load()
            reveal()
        }
        .task(id: guide.start) { await guide.load() }
        // Its marks follow recording events without waiting for the listings to age.
        .task(id: guide.end) { await recordings.showGuide(from: guide.start, to: guide.end) }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("live-player-guide")
    }

    /// Opens on the programme being watched.
    private func reveal() {
        guard let id = watching else { return }
        let channel = player.listedChannel ?? player.state.channel
        guide.reveal(.init(channelID: id, programmeID: channel?.programme(at: .now)?.id, start: .now))
    }

    @ViewBuilder private func content(now: Date) -> some View {
        if guide.loading {
            ProgressView(liveLoadingListings).frame(maxWidth: .infinity).padding(30)
        } else if let error = guide.error {
            ErrorState(title: liveListingsFailedTitle, message: liveListingsFailed(error)) { Task { await guide.load() } }
        } else {
            LiveGuideGrid(model: guide, now: now, wide: false, stars: extras.available, watching: watching) { row, cell in
                player.input()
                guide.select(row, cell)
            }
        }
    }

    /// The selected programme: Watch on another channel's programme on now,
    /// Full screen (on its side) on the one playing, Remind me on a later one.
    @ViewBuilder private func selectedCard(now: Date, beside: Bool) -> some View {
        if let selected = guide.selected {
            let channel = selected.channel
            let programme = selected.programme
            let onNow = programme.map { $0.isOn(at: now) } ?? true
            let playing = channel.id == watching
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 4) {
                    Text(channel.number).font(.footnote.weight(.bold))
                    Text(channel.name).font(.footnote).foregroundStyle(Palette.muted)
                    if let programme {
                        Text("·").foregroundStyle(Palette.muted)
                        Text(liveStatus(programme, now: now)).font(.footnote)
                            .foregroundStyle(programme.isOn(at: now) ? Palette.liveText : Palette.muted)
                    }
                    Spacer(minLength: 0)
                    if beside {
                        Button("Done") { player.input(); player.guideOpen = false }
                            .buttonStyle(GoldTextButtonStyle(font: .body.weight(.semibold)))
                            .accessibilityIdentifier("live-guide-done")
                    }
                }
                .lineLimit(1)
                Text(programme?.title ?? channel.name).font(.headline).lineLimit(1)
                if let programme {
                    HStack(spacing: 5) {
                        if !programme.tags.isEmpty { LiveTags(programme.tags, size: 10) }
                        Text([programme.episodeLine, liveTimeLine(programme, now: now)].compactMap(\.self).joined(separator: " · "))
                            .font(.footnote).foregroundStyle(Palette.muted).lineLimit(1)
                    }
                    if beside, let description = programme.description {
                        Text(description).font(.footnote).foregroundStyle(Palette.textSecondary).lineLimit(2)
                    }
                }
                HStack(spacing: 10) {
                    if onNow && playing {
                        if beside {
                            Button { player.input(); player.guideOpen = false } label: { Label(liveFullScreenTitle, symbol: .fullScreen) }
                                .buttonStyle(PrimaryButtonStyle(height: 40, fullWidth: false))
                                .accessibilityIdentifier("live-guide-full-screen")
                        } else {
                            Text("Watching").font(.subheadline.weight(.semibold)).foregroundStyle(Palette.gold)
                        }
                    } else if onNow {
                        Button { player.switchChannel(channel) } label: {
                            Label(liveWatchLabel(channel, programme: programme, now: now), systemImage: "play.fill")
                        }
                        .buttonStyle(PrimaryButtonStyle(height: 40, fullWidth: false))
                        .disabled(!channel.available)
                        .accessibilityIdentifier("live-guide-watch")
                    } else if let programme {
                        laterActions(programme, on: channel, now: now)
                    }
                    Spacer(minLength: 0)
                }
                .padding(.top, 4)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(beside ? 0 : 14)
            .background { if !beside { RoundedRectangle(cornerRadius: 16).fill(Palette.surface) } }
        } else if beside {
            HStack {
                Spacer()
                Button("Done") { player.guideOpen = false }.buttonStyle(GoldTextButtonStyle(font: .body.weight(.semibold)))
            }
        }
    }

    /// A later programme: Remind me, its reminder, or when it is on.
    @ViewBuilder private func laterActions(_ programme: LiveProgramme, on channel: LiveChannel, now: Date) -> some View {
        switch LiveProgrammeActions(programme, on: channel, now: now, extras: extras).reminder {
        case .offered?:
            Button { remind?(programme, on: channel) } label: { Label(liveRemindMe, systemImage: "bell") }
                .buttonStyle(GhostButtonStyle(height: 40, fullWidth: false))
        case .set?:
            Label(liveReminderSetTitle, systemImage: "bell.fill").font(.subheadline.weight(.semibold)).foregroundStyle(Palette.gold)
        default:
            Text(liveOnAt(channel, programme: programme, now: now)).font(.subheadline.weight(.semibold))
        }
    }

    private var search: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass").foregroundStyle(Palette.muted)
            TextField(liveGoToChannel, text: $guide.query, prompt: Text("Go to a channel by number or name").foregroundStyle(Palette.muted))
                .textInputAutocapitalization(.never).autocorrectionDisabled()
                .accessibilityIdentifier("live-player-channel-search")
        }
        .padding(.horizontal, 12).frame(minHeight: 44)
        .background(Palette.surfaceRaised, in: RoundedRectangle(cornerRadius: 12))
    }

    private var days: some View {
        HStack(spacing: 8) {
            HStack(spacing: 2) {
                ForEach(guide.days) { day in
                    let selected = guide.clock.calendar.isDate(day.date, inSameDayAs: guide.start)
                    Button { guide.choose(day) } label: {
                        Text(day.title).font(.subheadline.weight(selected ? .semibold : .medium))
                            .lineLimit(1).fixedSize()
                            .padding(.horizontal, 10).frame(minHeight: 36)
                            .foregroundStyle(selected ? Palette.text : Palette.textSecondary)
                            .background(selected ? Palette.outlineStrong : .clear, in: RoundedRectangle(cornerRadius: 8))
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(selected ? .isSelected : [])
                }
            }
            .padding(3)
            .background(Palette.surfaceRaised, in: RoundedRectangle(cornerRadius: 11))
            Spacer(minLength: 0)
            Button("Now") { guide.goNow() }
                .font(.subheadline.weight(.semibold)).lineLimit(1).fixedSize().padding(.horizontal, 14).frame(minHeight: 36)
                .background(Palette.surfaceRaised, in: Capsule())
                .accessibilityAddTraits(guide.showingNow ? .isSelected : [])
        }
    }
}
