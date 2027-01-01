import AVKit
import SwiftUI
#if DEBUG
import WMMFakes
#endif
import WMMFeatures
import WMMModel
import WMMUI

/// The live player: the system's transport bar at the live edge with
/// Record as its button, Channels, Subtitles and Quality as its tabs, and a
/// banner after every channel change saying it is live, what is on, how
/// long is left and what is next, and what the subtitles show when that
/// changed. Nothing about the stream is on the picture.
/// Channels leads with Last channel, Go to channel and Guide; the channel
/// and Page keys open it on the channel after or before, and tune nothing.
/// The guide opens over the picture, which keeps playing. Back closes one
/// layer at a time, stays on the old channel while a change tunes, then
/// leaves: for the Live TV tab's guide, the channel still playing, or for
/// where the person came from, and the channel stops. A channel that can't
/// play says why in a sheet, the most useful thing to do first.
struct LivePlayerScreen: View {
    let request: LivePlayRequest
    @Environment(LiveWatch.self) private var watch
    @Environment(LiveRecordingsStore.self) private var recordings
    @Environment(AppServices.self) private var services
    @Environment(\.scenePhase) private var scenePhase
    @State private var model: TVLivePlayerModel?

    var body: some View {
        ZStack {
            Color.black
            if let model, !model.live.isDisposed { TVLivePlayerContent(model: model) }
        }
        .ignoresSafeArea()
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("live-player-screen")
        // The channel is Live TV's; this full picture of it is the screen's.
        .onChange(of: watch.model.map(ObjectIdentifier.init), initial: true) { _, _ in
            guard let live = watch.model, model?.live !== live else { return }
            model?.dispose()
            let size = LiveSubtitleSizeModel(preferences: services.preferences) { [weak services] in services?.servers.current?.server.apiLevel }
            let model = TVLivePlayerModel(live: live, recordings: recordings, subtitleSize: size)
            self.model = model
            TVLiveWatching.shared.watched(live.state.channel ?? request.channel)
            #if DEBUG
            TVLiveLaunchArguments.apply(to: live)
            #endif
        }
        .onChange(of: model?.state.channel?.id) { _, _ in TVLiveWatching.shared.watched(model?.state.channel) }
        .onDisappear {
            // Only the full picture goes: Live TV says whether the channel stops.
            model?.dispose()
            TVLiveWatching.shared.playerClosed()
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .background { model?.enteredBackground() }
            else if phase == .active { model?.becameActive() }
        }
    }
}

#if DEBUG
/// Screenshots and UI tests: the fakes' states, once for each channel kept.
@MainActor
enum TVLiveLaunchArguments {
    private static weak var applied: LivePlayerModel?

    /// The states are set at once, before a panel opened from the launch
    /// takes its first focus (a warning that came later wouldn't move it).
    static func apply(to model: LivePlayerModel) {
        guard applied !== model, let fake = model.controller as? FakeLivePlaybackController else { return }
        applied = model
        let args = ProcessInfo.processInfo.arguments
        if args.contains("-liveStillWatching") { fake.showStillWatching() }
        if args.contains("-livePauseExpired") { fake.showStopped(reason: "pause_expired") }
        if args.contains("-liveBusy") { fake.showError(reason: "tuners_busy") }
        if args.contains("-liveNoSignal") { fake.showError(reason: "no_signal") }
        if args.contains("-liveTakeover") { fake.showTakeover() }
        if args.contains("-liveTakenOver") { fake.showStopped(reason: "recording") }
        if args.contains("-liveRetryFails") { fake.failsAgain = "no_signal" }
        // Still watching a moment in, unanswered until Live TV stops by itself.
        if args.contains("-liveUnanswered") {
            Task {
                try? await Task.sleep(for: .milliseconds(1_500))
                fake.showStillWatching()
                try? await Task.sleep(for: .seconds(4))
                fake.showStopped(reason: "inactive")
            }
        }
        if args.contains("-liveAutoLow") { fake.setAutomaticStep(.p480) }
        if args.contains("-liveGuide") { model.guideOpen = true }
        // Changes of channel, one every 10 s (`-liveChangeTo 7.1,14.1`), for the subtitles' line after each.
        if let at = args.firstIndex(of: "-liveChangeTo"), args.indices.contains(at + 1) {
            let numbers = args[at + 1].split(separator: ",").map(String.init)
            Task {
                for number in numbers {
                    try? await Task.sleep(for: .seconds(10))
                    if let channel = model.channels.first(where: { $0.number == number }) { model.switchChannel(channel) }
                }
            }
        }
        // A change held while it tunes, and one that fails: to the channel after.
        let changing = args.contains("-liveChanging"), failing = args.contains("-liveFailedChange")
        guard changing || failing else { return }
        fake.holdsChanges = true
        Task {
            for _ in 0..<50 where model.channels.count < 2 { try? await Task.sleep(for: .milliseconds(100)) }
            guard let next = model.channel(steppedBy: 1) else { return }
            model.switchChannel(next)
            if failing { fake.failChange(reason: "no_signal", backPlaying: true) }
        }
    }
}
#endif

/// The info panel's tabs, in order: Subtitles only where the app draws them.
private enum LivePanel: String, CaseIterable { case channels, subtitles, quality
    var title: String {
        switch self {
        case .channels: "Channels"
        case .subtitles: LiveSubtitles.title
        case .quality: "Quality"
        }
    }

    @MainActor static func shown(_ model: TVLivePlayerModel) -> [LivePanel] {
        let subtitles = model.offersSubtitles
        return allCases.filter { $0 != .subtitles || subtitles }
    }
}

private struct TVLivePlayerContent: View {
    let model: TVLivePlayerModel
    @State private var standIn = AVPlayer()
    @State private var previewPanel: LivePanel?
    /// The reminder banner Menu put away; the store keeps it up for its ten seconds elsewhere.
    @State private var closedBanner: String?
    @Environment(LiveExtrasStore.self) private var extras
    @Environment(LiveRecordingsStore.self) private var recordings
    @Environment(Navigator.self) private var navigator
    @Environment(AppServices.self) private var services

    init(model: TVLivePlayerModel) {
        self.model = model
        #if DEBUG
        // The stand-in panel is there from the first frame. Opened on appear,
        // the player under it could take focus first on a busy Mac, and focus
        // then moved to the nearest card, past the panel's default focus.
        let args = ProcessInfo.processInfo.arguments
        if model.controller.player == nil, let index = args.firstIndex(of: "-livePanel"), args.indices.contains(index + 1) {
            _previewPanel = State(initialValue: LivePanel(rawValue: args[index + 1]))
        }
        #endif
    }

    var body: some View {
        content
            // AVKit closes its own info panel first; only bubbled commands reach the app.
            .onExitCommand {
                if previewPanel != nil { previewPanel = nil; return }
                // A failed change: Back does what its first row does, back to the old channel.
                if model.state.failedChange != nil { model.live.backFromFailedChange(); return }
                if problem != nil { backToGuide(); return }
                if model.back(bannerShowing: banner != nil) == .closeBanner { closedBanner = banner?.id }
            }
            // A channel or Page key: Channels, on the channel after or before. Nothing tunes.
            .onChange(of: model.channelsAsked) { _, asked in if asked != nil { previewPanel = .channels } }
            .onChange(of: previewPanel) { _, panel in if panel == nil { model.channelsAsked = nil } }
            // Guide, from Channels' tile: the panel gives way to it.
            .onChange(of: model.guideOpen) { _, open in if open { previewPanel = nil } }
            .onPlayPauseCommand { model.playPause() }
            .tvLiveSheet(item: Binding(get: { model.clash }, set: { model.clash = $0 })) { found in
                TVLiveRecordingClashView(clash: found) { kept in
                    if kept { recordings.message = found.kept }
                    model.clash = nil
                }
            }
    }

    /// What the channel can't do, in the viewer's words; nil while it plays.
    private var problem: TVLiveProblem? {
        TVLiveProblem(state: model.state, recordingNow: recordings.page(.now)?.items ?? [], otherChannels: model.changesChannel,
                      channels: model.channels)
    }

    private var content: some View {
        ZStack {
            if model.showsVideo {
                SystemPlayer(
                    player: model.controller.player ?? standIn,
                    contextualActions: model.contextualActions,
                    transportBarActions: model.transportBarActions,
                    behavior: .live(model, extras: extras, recordings: recordings),
                    overlay: LiveVideoOverlay(model: model, standIn: model.controller.player == nil)
                )
                    .disabled(!model.videoTakesInput || previewPanel != nil || model.goTo != nil || model.guideOpen || problem != nil)
            }
            // The guide over the picture: a layer of the player, the channel still playing.
            if model.guideOpen && model.videoTakesInput {
                TVLiveGuideScreen(repository: services.liveTV, extras: extras, overPicture: true)
                    .transition(.opacity)
            }
            PlayerPieceLayer(.prompt, previewPanel == nil ? problem : nil) { LiveProblemSheet(problem: $0, perform: perform) }
            PlayerPieceLayer(.prompt, stopsIn) { seconds in
                LiveStillWatchingSheet(seconds: seconds) { model.answerStillWatching(keepWatching: $0) }
            }
            if let previewPanel, model.overlay == nil || problem != nil {
                // The fake player has no AVPlayerItem, so AVKit cannot open its
                // native tabs; and a channel that can't play shows Other
                // channels here. The same panel content either way.
                LiveOptions(model: model, panel: previewPanel, extras: extras, recordings: recordings)
                    .padding(.horizontal, TVLayout.gutter)
                    .padding(.bottom, TVLayout.safeBottom)
                    .frame(maxHeight: .infinity, alignment: .bottom)
                    // The subtitle lines move above it, as above AVKit's.
                    .onAppear { model.panelShown("stand-in", true) }
                    .onDisappear { model.panelShown("stand-in", false) }
            }
            // Like the reminder banner it never takes focus: Don't record it is first in Channels.
            if let takeover = model.state.takeover, model.overlay == nil {
                VStack(alignment: .leading, spacing: 8) {
                    Text(takeover.message()).font(.tv(.body, .semibold)).foregroundStyle(Palette.warning)
                    Text(takeover.title).font(.tv(.caption1)).foregroundStyle(Palette.textSecondary)
                }
                .padding(.horizontal, 34).padding(.vertical, 24).frame(maxWidth: 1100, alignment: .leading)
                .background(Color(hex: 0x18181B).opacity(0.96), in: RoundedRectangle(cornerRadius: 24))
                .padding(.top, TVLayout.safeTop).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                .allowsHitTesting(false)
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("live-recording-takeover")
            }
            // A Live TV reminder: Channels shows it first.
            if let reminder = banner, model.overlay == nil {
                TVLiveReminderBanner(reminder: reminder, inPlayer: true)
                    .padding(.top, TVLayout.safeTop)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topTrailing)
            }
            // Go to channel's keypad.
            if model.overlay == nil { LiveChannelKeysLayer(model: model) }
        }
        .animation(.easeOut(duration: 0.3), value: banner)
        .animation(.easeOut(duration: 0.25), value: model.guideOpen)
        .messagePill(Binding(get: { model.clash == nil ? recordings.message : nil }, set: { recordings.message = $0 }))
        // No tuner free: what is recording now, to offer from its start.
        .task(id: model.state.stopReason) {
            if model.state.status == .error, model.state.stopReason == "tuners_busy", recordings.available { await recordings.load(.now, force: true) }
        }
    }

    /// The reminder banner, unless Menu put it away.
    private var banner: LiveReminder? {
        guard let banner = extras.banner, banner.id != closedBanner else { return nil }
        return banner
    }

    /// The seconds until Live TV stops by itself, while it asks whether anyone is watching.
    private var stopsIn: Int? {
        guard model.overlay == .stillWatching, problem == nil || previewPanel != nil else { return nil }
        return model.state.stillWatchingSeconds
    }

    private func perform(_ action: TVLiveProblem.Action) {
        switch action {
        case .watch(let request):
            model.close()
            navigator.play(request)
        case .stopARecording:
            model.close()
            navigator.setPath([.liveRecordings], for: .liveTV)
            if navigator.tab != .liveTV { navigator.select(.liveTV) }
        case .tryAgain:
            model.retry()
        case .otherChannels:
            if model.state.failedChange != nil { model.live.channelsFromFailedChange() }
            previewPanel = .channels
        case .backToGuide:
            backToGuide()
        case .backToChannel:
            model.live.backFromFailedChange()
        case .tryChange:
            model.live.tryFailedChangeAgain()
        }
    }

    /// Leaves for the guide, on the channel watched.
    private func backToGuide() {
        model.close()
        if navigator.tab != .liveTV {
            navigator.setPath([], for: .liveTV)
            navigator.select(.liveTV)
        }
    }
}

/// "Are you still watching?" over the channel, with focus on Keep watching.
/// Unanswered, Live TV stops by itself in `seconds`.
private struct LiveStillWatchingSheet: View {
    let seconds: Int
    let onAnswer: (Bool) -> Void
    @FocusState private var focus: Bool?

    var body: some View {
        TVSheet(width: 900) {
            Text("Are you still watching?").font(.tv(.title3)).foregroundStyle(Palette.text)
            Text("Live TV stops in \(seconds) seconds so the tuner is free for someone else.")
                .font(.tv(.body)).foregroundStyle(Palette.textSecondary)
            VStack(spacing: 12) {
                TVSheetRow(title: "Keep watching", symbol: .play, rest: .main) { onAnswer(true) }
                    .focused($focus, equals: true)
                    .accessibilityLabel("Keep watching")
                    .accessibilityIdentifier("live-keep-watching")
                // Stop, as the film player's prompt names it.
                TVSheetRow(title: "Stop", symbol: .stop, rest: .bare) { onAnswer(false) }
                    .focused($focus, equals: false)
                    .accessibilityLabel("Stop")
                    .accessibilityIdentifier("live-stop-watching")
            }
            .padding(.top, 8)
            .focusSection()
        }
        .defaultFocus($focus, true, priority: .userInitiated)
        .onAppear { focus = true }
    }
}

/// Why the channel can't play, then what can be done, with focus on the first.
private struct LiveProblemSheet: View {
    let problem: TVLiveProblem
    let perform: (TVLiveProblem.Action) -> Void
    /// The row with focus, counted from the top.
    @FocusState private var focus: Int?

    var body: some View {
        TVSheet {
            Text(problem.title).font(.tv(.title3)).foregroundStyle(Palette.text)
                .accessibilityAddTraits(.isHeader)
                .accessibilityIdentifier("live-problem-title")
            Text(problem.why).font(.tv(.body)).foregroundStyle(Palette.textSecondary)
            VStack(spacing: 12) {
                ForEach(Array(problem.rows.enumerated()), id: \.element.id) { index, row in
                    TVSheetRow(title: row.title, value: row.value, rest: index == 0 ? .main : .bare) { perform(row.action) }
                        .focused($focus, equals: index)
                        .accessibilityIdentifier(identifier(row.action))
                }
            }
            .padding(.top, 8)
            .focusSection()
        }
        .defaultFocus($focus, 0, priority: .userInitiated)
        .onAppear { focus = 0 }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("live-problem")
    }

    private func identifier(_ action: TVLiveProblem.Action) -> String {
        switch action {
        case .watch: "live-watch-recording"
        case .stopARecording: "live-stop-a-recording"
        case .tryAgain: "live-retry"
        case .otherChannels: "live-other-channels"
        case .backToGuide: "live-back"
        case .backToChannel: "live-back-to-channel"
        case .tryChange: "live-try-change"
        }
    }
}

/// Over the picture: the banner for five seconds after a channel change
/// (six when it says what the subtitles show now), and with the transport
/// bar; while a change tunes, the old picture dimmed with what it still is,
/// the new channel's banner and Back's Stay; a spinner while tuning;
/// Automatic's note when it changes quality; and the subtitle lines, at the
/// person's size, above the banner or the panel while either is up.
private struct LiveVideoOverlay: View {
    let model: TVLivePlayerModel
    let standIn: Bool
    @State private var banner = true
    /// The banner's words, from their foot to their top.
    @State private var bannerHeight: CGFloat = 0

    var body: some View {
        let state = model.state
        let changing = state.changingFrom != nil
        let note = model.subtitles.note
        let bannerUp = banner || changing || model.transportBarVisible || standIn || state.status == .paused || note != nil
        ZStack {
            if standIn {
                Artwork(url: nil, seed: state.channel?.name ?? "Live TV", maxPixel: 1920)
                    .overlay(.black.opacity(0.45))
            }
            if changing { Color.black.opacity(0.4) }
            if bannerUp {
                TimelineView(.periodic(from: .now, by: 30)) { context in
                    TVLiveBanner(channel: model.listedChannel ?? state.channel, now: context.date, state: state, barUp: model.transportBarVisible,
                                 hint: changing ? state.changingFrom.map { "Back · Stay on \($0.number) \($0.name)" } : model.transportBarVisible ? nil : "Swipe down · Channels and Guide",
                                 subtitleNote: changing ? nil : note, height: $bannerHeight)
                }
                .transition(.opacity)
            }
            let lines = model.subtitles.lines
            if !lines.isEmpty {
                SubtitleCuesView(cues: [SubtitleCue(startMs: 0, endMs: 0, text: lines.joined(separator: "\n"))],
                                 bottomPadding: cueBottom(bannerUp: bannerUp), sidePadding: 160, baseSize: 46,
                                 size: model.subtitleSize?.size ?? .normal)
                    .accessibilityLabel(model.subtitles.linesLabel)
                    .accessibilityIdentifier("live-subtitle-lines")
            }
            if let still = state.stillShowing {
                Text(still).font(.tv(.caption1, .semibold))
                    .padding(.horizontal, 24).padding(.vertical, 12)
                    .background(Color(hex: 0x18181B).opacity(0.85), in: Capsule())
                    .padding(.top, TVLayout.safeTop).padding(.leading, TVLayout.gutter)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                    .accessibilityIdentifier("live-still-showing")
            }
            if state.status == .tuning || state.status == .buffering {
                TVSpinner()
            }
            if let message = state.message ?? state.switchMessage {
                Text(message).font(.tv(.caption1, .semibold))
                    .padding(.horizontal, 28).padding(.vertical, 16)
                    .background(Color(hex: 0x18181B).opacity(0.92), in: RoundedRectangle(cornerRadius: 20))
                    .padding(.top, TVLayout.safeTop).frame(maxHeight: .infinity, alignment: .top)
                    .accessibilityIdentifier(state.message == nil ? "live-switch-message" : "live-message")
            }
        }
        .foregroundStyle(Palette.text)
        .animation(.easeOut(duration: 0.25), value: bannerUp)
        .task(id: model.listings) { if model.listings { await model.live.followSchedule() } }
        .task(id: state.channel?.id) {
            banner = true
            guard (try? await Task.sleep(for: .seconds(5))) != nil else { return }
            banner = false
        }
        .allowsHitTesting(false)
    }

    /// The subtitle lines' foot: above the info panel while it is open, above
    /// the banner's words while they show, else near the foot of the picture.
    private func cueBottom(bannerUp: Bool) -> CGFloat {
        if model.panelOpen { return 540 }
        guard bannerUp, bannerHeight > 0 else { return 80 }
        return (model.transportBarVisible ? TVLiveBanner.barBottom : TVLayout.safeBottom) + bannerHeight + 24
    }
}

/// The banner at the foot of the picture: live (or behind, or paused) and the
/// channel, the programme, its episode, then how long is left in gold, its
/// times and what is next, and after a change of channel what the subtitles
/// show now. Above the transport bar while the bar is up.
private struct TVLiveBanner: View {
    let channel: LiveChannel?
    let now: Date
    let state: LivePlayerState
    let barUp: Bool
    /// What the remote does from here: Swipe down for Channels and Guide, or Back's Stay during a change.
    var hint: String?
    /// What the subtitles show on this channel, when that changed with it.
    var subtitleNote: LiveSubtitleNote?
    /// The words' height, for the subtitle lines above them.
    @Binding var height: CGFloat

    var body: some View {
        let programme = channel?.programme(at: now)
        let name = channel.map { "\($0.number) \($0.name)" } ?? "Live TV"
        VStack(alignment: .leading, spacing: 12) {
            TVKicker(text: "\(status) · \(name)", color: Palette.text, live: state.status != .paused && state.status != .tuning && state.changingFrom == nil)
            Text(programme?.title ?? channel?.name ?? "Live TV")
                .font(.tv(.title3)).lineLimit(1)
                .accessibilityIdentifier("live-player-title")
            if let programme {
                if let line = programme.episodeLine {
                    Text(line).font(.tv(.body)).foregroundStyle(Palette.textSecondary).lineLimit(1)
                }
                FactsLine(lead: liveTimeLeft(programme, now: now), parts: [LiveClock.device.range(programme.start, programme.end)],
                          after: [channel?.programme(after: now).map { "Next: \($0.title)" }].compactMap { $0 })
            } else {
                Text("No program listings").font(.tv(.body)).foregroundStyle(Palette.textSecondary)
            }
            if state.status == .paused {
                Text("Paused · \(liveTunerReleasesIn(seconds: state.pauseRemainingSeconds))")
                    .font(.tv(.body, .semibold)).foregroundStyle(Palette.gold)
            }
            if let subtitleNote {
                // Gold while something shows, grey while nothing does.
                Text("\(Image(symbol: .subtitles)) \(subtitleNote.text)")
                    .font(.tv(.caption1, .semibold))
                    .foregroundStyle(subtitleNote.showing ? Palette.gold : Palette.textSecondary)
                    .lineLimit(1)
                    .accessibilityLabel(subtitleNote.text)
                    .accessibilityIdentifier("live-subtitle-note")
            }
            if let hint {
                Text(hint).font(.tv(.caption2)).foregroundStyle(Palette.muted).padding(.top, 4)
                    .accessibilityIdentifier("live-banner-hint")
            }
        }
        .frame(maxWidth: 1200, alignment: .leading)
        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
        .padding(.horizontal, TVLayout.gutter)
        .padding(.bottom, barUp ? Self.barBottom : TVLayout.safeBottom)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomLeading)
        .background(LinearGradient(stops: [.init(color: .black.opacity(0.55), location: 0), .init(color: .clear, location: 0.22),
                                           .init(color: .clear, location: 0.46), .init(color: .black.opacity(0.88), location: 1)],
                                   startPoint: .top, endPoint: .bottom))
        .accessibilityElement(children: .contain)
    }

    /// Where the words end above the transport bar.
    static let barBottom: CGFloat = 300

    /// "Live", "Behind live", "Paused" or "Tuning".
    private var status: String {
        if state.changingFrom != nil { return "Tuning" }
        return switch state.status {
        case .tuning: "Tuning"
        case .paused: "Paused"
        default: state.isAtLiveEdge ? "Live" : "Behind live"
        }
    }
}

/// Live TV on the shared ``SystemPlayer``: AVKit keeps its familiar
/// transport, but seeking and file skips are off; Record is its transport
/// bar's button and Go live its contextual action, Page Up and Page Down
/// open Channels on the channel after or before, the 123 key opens Go to
/// channel, Channels, Subtitles and Quality are its tabs, and picture in
/// picture stays on. The system's own subtitle menu stays hidden
/// (``SystemPlayer``): the app draws the subtitles and lists them itself.
private extension SystemPlayerBehavior where Action == TVLivePlayerAction {
    @MainActor static func live(_ model: TVLivePlayerModel, extras: LiveExtrasStore, recordings: LiveRecordingsStore) -> Self {
        Self(
            linear: true,
            pictureInPicture: PictureInPicture(
                possible: { model.pictureInPicturePossibleChanged($0) },
                changed: { model.pictureInPictureChanged(active: $0, appActive: $1) },
                canRestore: { model.controller.player?.currentItem != nil }
            ),
            infoTabs: { LivePanel.shown(model).map { LiveOptionsController(model: model, panel: $0, extras: extras, recordings: recordings) } },
            uiAction: { item in
                let result = UIAction(title: item.title, image: UIImage(systemName: item.systemImage), identifier: .init("media.watchmy.live.\(item.kind.rawValue)")) { [weak model] _ in
                    model?.perform(item.kind)
                }
                result.subtitle = item.subtitle
                result.accessibilityLabel = item.accessibilityLabel
                return result
            },
            transportBarChanged: { model.transportBarChanged(visible: $0) },
            // Nothing moves: a press on the bar counts as input.
            seek: { old, _ in
                model.controller.noteUserInput()
                return old
            },
            presses: livePresses(model)
        )
    }

    /// Page Up and Page Down open Channels (tuning nothing); the 123 key (tvOS 18.1) opens Go to channel.
    @MainActor private static func livePresses(_ model: TVLivePlayerModel) -> [UIPress.PressType: @MainActor () -> Void] {
        var presses: [UIPress.PressType: @MainActor () -> Void] = [
            .pageUp: { [weak model] in model?.pageUp() },
            .pageDown: { [weak model] in model?.pageDown() },
        ]
        if #available(tvOS 18.1, *) {
            presses[.tvRemoteOneTwoThree] = { [weak model] in model?.openGoToChannel() }
        }
        return presses
    }
}

private final class LiveOptionsController: UIHostingController<LiveOptions> {
    private weak var model: TVLivePlayerModel?
    private let panel: LivePanel

    init(model: TVLivePlayerModel, panel: LivePanel, extras: LiveExtrasStore, recordings: LiveRecordingsStore) {
        self.model = model
        self.panel = panel
        super.init(rootView: LiveOptions(model: model, panel: panel, extras: extras, recordings: recordings))
        title = panel.title
        preferredContentSize = CGSize(width: 1920, height: LiveOptions.height)
        view.backgroundColor = .clear
    }

    // The subtitle lines move above the panel while one of its tabs is up.
    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        model?.panelShown(panel.rawValue, true)
    }

    override func viewDidDisappear(_ animated: Bool) {
        super.viewDidDisappear(animated)
        model?.panelShown(panel.rawValue, false)
    }
    @available(*, unavailable)
    @MainActor required dynamic init?(coder: NSCoder) { fatalError("not used") }
}

/// The Channels, Subtitles and Quality tabs. Channels has three tiles in a
/// column at its left, Last channel, Go to channel and Guide, then a card
/// for each channel. It opens on Last channel when there is one (so Down
/// then a click goes back to the channel before), else on the channel being
/// watched, or on the channel a channel or Page key asked for. Moving focus
/// tunes nothing. Don't record it comes first while a recording is about to
/// take the tuner, and a reminder due now comes first among the channels.
/// Subtitles is the list beside Subtitle size and why a kind is missing.
private struct LiveOptions: View {
    let model: TVLivePlayerModel
    let panel: LivePanel
    /// Hosted by AVKit outside the app's environment, so handed in.
    let extras: LiveExtrasStore
    let recordings: LiveRecordingsStore
    @FocusState private var focus: String?
    @State private var takeoverError: String?

    static let height: CGFloat = 440

    /// A reminder due now, and the channel it is on, which comes first and takes focus.
    private var due: (reminder: LiveReminder, channel: LiveChannel)? {
        guard model.listings, let reminder = extras.due(),
              let channel = model.channels.first(where: { $0.id == reminder.channelID }) ?? model.channels.first(where: { $0.number == reminder.number })
        else { return nil }
        return (reminder, channel)
    }

    private var channels: [LiveChannel] {
        guard let due else { return model.channels }
        return [due.channel] + model.channels.filter { $0.id != due.channel.id }
    }

    private var initialFocus: String? {
        if panel == .subtitles { return LiveSubtitles.openingRow(model.subtitles.rows).map { "subtitles-\($0.id)" } }
        guard panel == .channels else { return model.state.quality.rawValue }
        if model.cancellableTakeover != nil { return "takeover" }
        if let asked = model.channelsAsked { return asked.channelID }
        return due?.channel.id ?? model.channelsInitialFocus()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            // AVKit names the tab; this names the panel for VoiceOver and the UI tests.
            Text(panel.title).font(.tv(.caption2, .bold)).foregroundStyle(.clear).frame(height: 1)
                .accessibilityIdentifier("live-panel-\(panel.rawValue)")
            if panel == .channels, let takeover = model.cancellableTakeover {
                takeoverRow(takeover)
            }
            switch panel {
            case .channels:
                // Asked again as time passes and when the banner comes, so a reminder that comes due moves first.
                TimelineView(.periodic(from: .now, by: 15)) { context in
                    channelCards(extras.banner == nil ? due : due, now: context.date)
                }
            case .subtitles:
                LiveSubtitlesTab(model: model, focus: $focus)
            case .quality:
                quality
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 40).padding(.vertical, 24)
        .frame(height: Self.height)
        .background(Color(hex: 0x1E1E22), in: RoundedRectangle(cornerRadius: 32))
        .defaultFocus($focus, initialFocus, priority: .userInitiated)
        .onAppear {
            // AVKit and the stand-in host can already have focus when this panel
            // opens. Request its entry target once; a later warning never moves it.
            focus = initialFocus
        }
    }

    private var quality: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text(model.state.qualities.contains(.auto)
                 ? "Automatic adjusts to this connection. A fixed quality tunes this channel again, at live."
                 : "Changing quality tunes this channel again, at live.")
                .font(.tv(.body)).foregroundStyle(Palette.textSecondary)
            HStack(spacing: 24) {
                ForEach(model.state.qualities, id: \.self) { quality in
                    Button(quality.title) { model.pickQuality(quality) }
                        .buttonStyle(TVChipStyle(selected: quality == model.state.quality))
                        .focused($focus, equals: quality.rawValue)
                        .accessibilityIdentifier("live-quality-option-\(quality.rawValue)")
                }
            }
            .padding(.vertical, 12).frame(maxWidth: .infinity, alignment: .leading).focusSection()
            // What is playing, a press away rather than on the picture.
            Text("Now \(model.state.qualityLabel)").font(.tv(.caption1)).foregroundStyle(Palette.muted)
                .accessibilityIdentifier("live-player-quality")
        }
    }

    /// The takeover banner's action, which the banner itself can't take focus for.
    private func takeoverRow(_ takeover: LiveRecordingTakeover) -> some View {
        HStack(spacing: 24) {
            VStack(alignment: .leading, spacing: 4) {
                Text(takeover.message()).font(.tv(.body, .semibold)).foregroundStyle(Palette.warning)
                Text(takeoverError ?? takeover.title).font(.tv(.caption2)).foregroundStyle(takeoverError == nil ? Palette.muted : Palette.warning)
            }
            Spacer(minLength: 0)
            Button("Don’t record it") {
                takeoverError = nil
                Task {
                    if !(await recordings.cancelTakeover(takeover)) {
                        takeoverError = recordings.message ?? "Couldn’t stop the recording. Try again."
                    }
                }
            }
            .buttonStyle(TVChipStyle(selected: false))
            .disabled(recordings.changing.contains(takeover.recordingID))
            .focused($focus, equals: "takeover")
            .accessibilityIdentifier("live-takeover-cancel")
        }
        .frame(maxWidth: .infinity).focusSection()
    }

    /// The tiles, Last channel, Go to channel and Guide, in a column; then
    /// the channels, in a row that scrolls.
    private func channelCards(_ due: (reminder: LiveReminder, channel: LiveChannel)?, now: Date) -> some View {
        HStack(alignment: .top, spacing: TVLayout.cardSpacing) {
            VStack(spacing: 14) {
                ForEach(model.channelsPanelActions(now: now)) { action in
                    Button { model.perform(action.kind) } label: {
                        LiveTile(title: action.kind == .lastChannel ? (action.channel ?? action.title) : action.title,
                                 line: action.kind == .lastChannel ? action.title : action.subtitle ?? "",
                                 lineFirst: action.kind == .lastChannel)
                    }
                    .buttonStyle(TVLiveCardButtonStyle())
                    .focused($focus, equals: action.kind.rawValue)
                    .accessibilityLabel(action.accessibilityLabel)
                    .accessibilityValue(action.subtitle ?? "")
                    .accessibilityIdentifier("live-\(action.kind.rawValue)")
                }
            }
            .frame(width: LiveTile.width)
            .padding(.vertical, 12)
            .focusSection()
            ScrollViewReader { reader in
                ScrollView(.horizontal) {
                    HStack(alignment: .top, spacing: TVLayout.cardSpacing) {
                        ForEach(channels) { channel in
                            Group {
                                if model.listings {
                                    Button { model.switchChannel(channel) } label: {
                                        let reminder = due?.channel.id == channel.id ? due?.reminder : nil
                                        TVLiveOnNowCard(channel: channel, now: now, watching: channel.id == model.state.channel?.id, width: TVCardWidth.wide,
                                                        reminder: reminder, reminderProgramme: reminder.flatMap(extras.programme(for:)))
                                    }
                                    .buttonStyle(TVLiveCardButtonStyle())
                                } else {
                                    Button { model.switchChannel(channel) } label: {
                                        TVLiveChannelCard(channel: channel)
                                            .overlay(alignment: .topTrailing) {
                                                if channel.id == model.state.channel?.id { TVBadge("Watching", style: .gold).padding(12) }
                                            }
                                    }
                                    .buttonStyle(TVLiveCardButtonStyle())
                                }
                            }
                            .focused($focus, equals: channel.id)
                            .disabled(!channel.available)
                            .id(channel.id)
                            .accessibilityIdentifier("live-channel-option-\(channel.id)")
                        }
                    }
                    .padding(.vertical, 24)
                }
                // Clipped beside the tiles: a card scrolled past the row's start
                // goes under its edge rather than over the column. The margin
                // leaves the focused card room to lift.
                .contentMargins(.horizontal, 24, for: .scrollContent)
                .scrollIndicators(.hidden)
                .focusSection()
                // The channel asked for, or the one being watched, in sight.
                .onAppear {
                    if let id = model.channelsAsked?.channelID ?? model.state.channel?.id, (channels.firstIndex { $0.id == id } ?? 0) > 0 {
                        reader.scrollTo(id, anchor: .center)
                    }
                }
                .onChange(of: model.channelsAsked) { _, asked in
                    guard let asked else { return }
                    reader.scrollTo(asked.channelID, anchor: .center)
                    focus = asked.channelID
                }
            }
        }
    }
}

/// The Subtitles tab: Off, the broadcast's captions and English (Generated),
/// each only where the channel has it, the one showing ticked in gold.
/// Picking one changes it at once and the panel stays. It opens on the
/// ticked row, or with Off ticked on the row after, so one click turns them
/// on. Beside the list, Subtitle size while something shows, and why a kind
/// is missing on this channel.
private struct LiveSubtitlesTab: View {
    let model: TVLivePlayerModel
    var focus: FocusState<String?>.Binding

    /// The list's width, the size and the words taking the rest.
    static let listWidth: CGFloat = 760

    var body: some View {
        let subtitles = model.subtitles
        HStack(alignment: .top, spacing: 40) {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(subtitles.rows) { row in
                    Button { model.chooseSubtitles(row.choice) } label: { MenuRow(label: OptionLabel(row.label, detail: row.detail)) }
                        .buttonStyle(MenuItemStyle(ticked: row.chosen))
                        .focused(focus, equals: "subtitles-\(row.id)")
                        .accessibilityIdentifier("live-subtitles-\(row.id)")
                }
            }
            .frame(width: Self.listWidth)
            .padding(.vertical, 12)
            .focusSection()
            side(subtitles)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func side(_ subtitles: LiveSubtitlesModel) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            if subtitles.showing, let size = model.subtitleSize, size.offered {
                TVGroupLabel(SubtitleSizeWords.title)
                HStack(spacing: 12) {
                    ForEach(SubtitleSize.allCases, id: \.self) { option in
                        let chosen = option == size.size
                        Button(option.label) { model.chooseSubtitleSize(option) }
                            .buttonStyle(TVChipStyle(selected: chosen))
                            .focused(focus, equals: "size-\(option.rawValue)")
                            .accessibilityAddTraits(chosen ? .isSelected : [])
                            .accessibilityIdentifier("live-subtitle-size-\(option.rawValue)")
                    }
                }
                .padding(.vertical, 8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .focusSection()
            }
            if let failure = model.subtitleSize?.failure, subtitles.showing {
                Text(failure)
                    .font(.tv(.caption1)).foregroundStyle(Palette.warning)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("live-subtitles-why")
            } else if !subtitles.footnote.isEmpty {
                Text(subtitles.footnote.joined(separator: " "))
                    .font(.tv(.caption1)).foregroundStyle(Palette.textSecondary).lineSpacing(8)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("live-subtitles-why")
            }
        }
        .padding(.top, 18)
        .padding(.horizontal, 24)
        .frame(maxWidth: .infinity, alignment: .topLeading)
    }
}

/// A tile in Channels' column before the channels: Last channel over the
/// channel it goes back to, Go to channel over "By its number", or Guide
/// over "4.1 keeps playing".
private struct LiveTile: View {
    let title: String
    let line: String
    /// The line goes above the title (Last channel).
    var lineFirst = false
    @Environment(\.isFocused) private var focused

    static let width: CGFloat = 420

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if lineFirst { lineText }
            Text(title).font(.tv(.callout)).foregroundStyle(focused ? Palette.ground : Palette.text).lineLimit(1)
            if !lineFirst { lineText }
        }
        .padding(.horizontal, 28)
        .frame(width: Self.width, height: 104, alignment: .leading)
        .background(focused ? Palette.text : Palette.surfaceRaised, in: RoundedRectangle(cornerRadius: 14))
        .overlay { if !focused { RoundedRectangle(cornerRadius: 14).strokeBorder(Color(hex: 0x34343A), lineWidth: 2) } }
        .focusLift(focused, scale: 1.04)
    }

    private var lineText: some View {
        Text(line).font(lineFirst ? .tv(.caption1) : .tv(.caption2)).foregroundStyle(focused ? Color.tvOnWhiteMuted : Palette.muted).lineLimit(1)
    }
}
