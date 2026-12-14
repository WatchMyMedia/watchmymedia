import SwiftUI
import UIKit
import WMMCast
#if DEBUG
import WMMFakes
#endif
import WMMFeatures
import WMMModel
import WMMUI

/// A dedicated live surface: no file scrubber, progress or next episode.
/// It is drawn inside the players' shell (``PlayerShell``), so its controls
/// hide by themselves as the film player's do and the status bar and home
/// indicator stay off the picture. The channel belongs to Live TV
/// (``LiveWatch``), not to this screen: leaving the full picture for the
/// iPad's Live TV guide keeps it playing there, drawn small.
struct LivePlayerScreen: View {
    let request: LivePlayRequest
    @Environment(LiveWatch.self) private var watch

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()
            if let model = watch.model, !model.isDisposed { LivePlayerContent(model: model) }
            else { ProgressView("Opening live channel") }
        }
        // Watch on this device, for a channel that was to play on a Cast device.
        .task { watch.startHere(request) }
        #if DEBUG
        .task(id: watch.model.map(ObjectIdentifier.init)) { if let model = watch.model { await LiveLaunchArguments.apply(to: model, watch: watch) } }
        #endif
    }
}

#if DEBUG
/// Screenshots and UI tests: the fakes' states, once for each channel kept.
@MainActor
enum LiveLaunchArguments {
    private static weak var applied: LivePlayerModel?

    static func apply(to model: LivePlayerModel, watch: LiveWatch) async {
        guard applied !== model else { return }
        applied = model
        let args = ProcessInfo.processInfo.arguments
        // The controls stay up, as in the film player.
        if args.contains("-playerKeepControls") { model.controls.hold("kept", true) }
        // A phone on its side, as Full screen turns it: asked once the player's
        // cover has finished presenting, since iOS refuses a turn before.
        if args.contains("-liveLandscape") {
            Task {
                try? await Task.sleep(for: .seconds(1.5))
                OrientationLock.allow(.landscape, in: .phone)
            }
        }
        guard let fake = model.controller as? FakeLivePlaybackController else { return }
        if args.contains("-liveStillWatching") { fake.showStillWatching() }
        if args.contains("-livePauseExpired") { fake.showStopped(reason: "pause_expired") }
        if args.contains("-liveBusy") { fake.showError(reason: "tuners_busy") }
        if args.contains("-liveTakeover") { fake.showTakeover() }
        if args.contains("-liveTakenOver") { fake.showStopped(reason: "recording") }
        if args.contains("-liveAutoLow") { fake.setAutomaticStep(.p480) }
        if args.contains("-liveChannels") { model.channelsOpen = true }
        // The guide as Guide opens it: the Live TV tab's, with the channel
        // kept, where the window is wide; the player's own on a phone.
        if args.contains("-liveGuide") {
            if watch.keepsPlayingInGuide {
                for _ in 0..<50 where !model.listings { try? await Task.sleep(for: .milliseconds(100)) }
                watch.showGuide()
            } else {
                model.lowerPanel = .guide; model.guideOpen = true
            }
        }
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
        for _ in 0..<50 where model.channels.count < 2 { try? await Task.sleep(for: .milliseconds(100)) }
        guard let next = model.channel(steppedBy: 1) else { return }
        model.switchChannel(next)
        if failing { fake.failChange(reason: "no_signal", backPlaying: true) }
    }
}
#endif

private struct LivePlayerContent: View {
    let model: LivePlayerModel
    @Environment(Navigator.self) private var navigator
    @Environment(LiveWatch.self) private var watch
    @Environment(AppServices.self) private var services
    @Environment(LiveExtrasStore.self) private var extras
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.verticalSizeClass) private var verticalClass
    @Environment(LiveRecordingsStore.self) private var recordings
    @Environment(\.foldPosture) private var posture
    /// The takeover warning OK'd, by its recording.
    @State private var dismissedTakeover: String?
    @State private var takeoverError: String?
    /// Half open on a table or like a book, until Use the whole screen.
    @State private var fold = PlayerFold(hasBook: true)
    /// The guide inside the phone's player, made once listings are known.
    @State private var guide: LiveGuideModel?
    /// How tall the banner and the bottom row are, to lift the subtitles over them.
    @State private var controlsLift: CGFloat = 0
    /// How tall the banner is when it shows alone, after a change of channel.
    @State private var bannerLift: CGFloat = 0

    private var state: LivePlayerState { model.state }
    private var stopped: Bool { state.status == .stopped || state.status == .error }
    private var changing: Bool { state.changingFrom != nil && !stopped }
    /// The Live TV tab's guide shows the picture (iPad, the iPhone Duo open):
    /// Guide goes there, and the player has no guide of its own.
    private var guideInTab: Bool { watch.keepsPlayingInGuide }
    /// Leaving goes back to that guide, the channel still playing. Without
    /// listings there is no guide to keep it in, and leaving stops it.
    private var leavesForGuide: Bool { watch.keepsPlayingInGuide && watch.origin == .liveTV && model.listings }

    var body: some View {
        PlayerShell(model: model, orientations: .allButUpsideDown) { frame in
            content(frame)
        }
        .task(id: model.listings) {
            if model.listings && guide == nil { guide = LiveGuideModel(repository: services.liveTV, extras: extras, spanMinutes: 60) }
            if model.listings { await model.followSchedule() }
        }
        .onChange(of: posture, initial: true) { _, posture in fold.follow(posture) }
        // Folded, the controls sit beside the picture, not over it: they stay.
        .onChange(of: fold.layout, initial: true) { _, layout in
            model.controls.hold("folded", layout != .flat)
            if layout != .flat { model.channelsOpen = false; model.guideOpen = false }
        }
        // A change keeps its banner and Stay up until the new picture comes.
        .onChange(of: changing, initial: true) { _, changing in model.controls.hold("changing", changing) }
        // The guide in the iPad's Live TV tab is the only one there.
        .onChange(of: guideInTab, initial: true) { _, inTab in if inTab { model.guideOpen = false; model.lowerPanel = .channels } }
        .alert(state.failedChange?.title ?? "", isPresented: failedPresented, presenting: state.failedChange) { failed in
            Button(failed.backTitle) { model.backFromFailedChange() }
                .keyboardShortcut(.defaultAction)
            Button("Channels") { model.channelsFromFailedChange(); model.lowerPanel = .channels }
            Button(failed.tryAgainTitle) { model.tryFailedChangeAgain() }
        } message: { failed in
            Text(failed.message)
        }
    }

    /// A failed change's alert, up while it waits for an answer. Every button
    /// answers it; anything else that put it away (a fold) leaves it be.
    private var failedPresented: Binding<Bool> {
        Binding(get: { state.failedChange != nil }, set: { shown in
            guard !shown, let failed = state.failedChange else { return }
            Task { @MainActor in
                if model.state.failedChange == failed { model.controller.dismissFailedChange() }
            }
        })
    }

    /// The picture keeps its place in the tree whatever the layout: a fold
    /// moves and resizes it, and never rebuilds the player layer. On a
    /// phone's side the guide draws it small at the top left, the same way.
    private func content(_ frame: PlayerFrame) -> some View {
        let arrangement = PlayerArrangement.live(size: frame.size, safe: frame.safeInsets, fold: fold.layout)
        let guideBeside = arrangement.kind == .full && model.guideOpen && !guideInTab && model.listings
        let small = CGRect(x: frame.safeArea.leading + 16, y: frame.safeArea.top + 12, width: 280, height: 158)
        let picture = guideBeside ? small : arrangement.picture
        let pip = frame.pictureInPicture
        let book = arrangement.kind == .book
        return ZStack(alignment: .topLeading) {
            (arrangement.kind == .full && !guideBeside ? Color.black : Palette.ground)
            if guideBeside, let guide {
                LivePlayerGuide(player: model, guide: guide, beside: small)
                    .padding(.leading, frame.safeArea.leading)
                    .padding(.trailing, frame.safeArea.trailing)
                    .padding(.top, frame.safeArea.top)
            }
            video(frame.piece(picture), kind: arrangement.kind, pip: pip, small: guideBeside)
                .frame(width: picture.width, height: picture.height)
                .clipShape(RoundedRectangle(cornerRadius: book || guideBeside ? 14 : 0))
                .offset(x: picture.minX, y: picture.minY)
            if arrangement.kind == .portrait, let below = arrangement.below {
                portraitDetails
                    .frame(width: below.width, height: below.height)
                    .offset(x: below.minX, y: below.minY)
            }
            if arrangement.kind == .tabletop, let below = arrangement.below {
                TabletopLiveControls(model: model, safe: frame.piece(below).safeArea, onWholeScreen: { fold.useWholeScreen() }) { channels in
                    channelList(channels, toWatching: true)
                }
                .frame(width: below.width, height: below.height)
                .offset(x: below.minX, y: below.minY)
            }
            if book, let below = arrangement.below, let page = arrangement.panel {
                BookLiveControls(model: model)
                    .frame(width: below.width, height: below.height)
                    .offset(x: below.minX, y: below.minY)
                BookLiveOnNow(model: model, safe: frame.piece(page).safeArea) { channelList(model.channels, toWatching: true) }
                    .frame(width: page.width, height: page.height)
                    .offset(x: page.minX, y: page.minY)
            }
        }
        .frame(width: frame.size.width, height: frame.size.height, alignment: .topLeading)
        .overlay(alignment: .trailing) {
            if model.channelsOpen && arrangement.kind == .full && !pip.isActive {
                channelsPanel(frame)
            }
        }
        .overlay { if state.askStillWatching { stillWatching } }
        .foregroundStyle(Palette.text)
        .animation(.easeInOut(duration: 0.2), value: model.showsControls)
        .animation(.easeInOut(duration: 0.25), value: arrangement)
        .animation(.easeInOut(duration: 0.25), value: guideBeside)
    }

    /// Channels over the full picture, at its right: Last channel first.
    private func channelsPanel(_ frame: PlayerFrame) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("Channels").font(.title2.bold()).accessibilityAddTraits(.isHeader)
                Spacer()
                if model.listings {
                    Button { openGuide() } label: { Label("Guide", symbol: .guide) }
                        .font(.subheadline.weight(.semibold)).foregroundStyle(Palette.gold).frame(minHeight: 44)
                        .accessibilityHint(guideHint)
                        .accessibilityIdentifier("live-channels-guide")
                }
                Button { model.channelsOpen = false } label: { Image(symbol: .close).frame(width: 44, height: 44) }.iconOnly("Close channels", symbol: .close)
            }.padding(.horizontal, 16).padding(.top, 8 + frame.safeArea.top)
            channelList(model.channels)
        }
        .padding(.trailing, frame.safeArea.trailing)
        .frame(width: min(guideInTab ? 384 : 340, frame.size.width * 0.48) + frame.safeArea.trailing)
        // Opaque: the bar's Channels, Guide and Quality under it showed through.
        .background(Palette.ground)
    }

    private var guideHint: String {
        "\(state.channel?.number ?? "The channel") keeps playing"
    }

    /// Guide: the Live TV tab's where it shows the picture, else the player's own.
    private func openGuide() {
        if guideInTab { watch.showGuide() } else { model.toggleGuide() }
    }

    /// Upright and flat: what is on, then Channels or the guide under the
    /// picture. A channel picked in either changes the picture where it is.
    @ViewBuilder private var portraitDetails: some View {
        let showsGuide = model.lowerPanel == .guide && model.listings && !guideInTab
        VStack(spacing: 0) {
            if let channel = model.listedChannel {
                TimelineView(.periodic(from: .now, by: 30)) { context in
                    if showsGuide {
                        // The guide takes the room: the banner is one line.
                        HStack(spacing: 8) {
                            if changing { TuningMark() } else { LiveBadge(size: 10) }
                            Text(livePlayingLine(channel, now: context.date)).font(.subheadline.weight(.semibold)).lineLimit(1)
                            Spacer(minLength: 0)
                        }
                        .padding(.horizontal, 16).padding(.vertical, 10)
                    } else {
                        LiveNowBanner(channel: channel, now: context.date, wide: sizeClass.isWide, cellular: state.cellular, tuning: changing,
                                      subtitleNote: model.subtitles.note) { EmptyView() }
                            .padding(16)
                    }
                }
            } else {
                identity.padding(16)
            }
            lowerSwitch.padding(.horizontal, 16).padding(.bottom, 10)
            Divider().overlay(Palette.separator)
            if showsGuide, let guide {
                LivePlayerGuide(player: model, guide: guide, beside: nil)
            } else {
                channelList(model.channels)
            }
        }
        .frame(maxHeight: .infinity, alignment: .top)
    }

    /// Channels / Guide with Quality beside it; Channels alone where the
    /// guide is the Live TV tab's or there are no listings.
    @ViewBuilder private var lowerSwitch: some View {
        HStack(spacing: 12) {
            if model.listings && !guideInTab {
                Picker("Show", selection: Binding(get: { model.lowerPanel }, set: { model.input(); model.lowerPanel = $0 })) {
                    Text(LiveLowerPanel.channels.title).tag(LiveLowerPanel.channels)
                    Text(LiveLowerPanel.guide.title).tag(LiveLowerPanel.guide)
                }
                .pickerStyle(.segmented)
                .frame(maxWidth: model.subtitles.handled ? 168 : 220)
                .accessibilityIdentifier("live-lower-panel")
                if model.subtitles.handled { subtitlesMenu }
            } else {
                Text("Channels").font(.headline).accessibilityAddTraits(.isHeader)
                if model.listings {
                    Button { openGuide() } label: { Label("Guide", symbol: .guide) }
                        .font(.subheadline.weight(.semibold)).foregroundStyle(Palette.gold).frame(minHeight: 44)
                        .accessibilityHint(guideHint)
                        .accessibilityIdentifier("live-guide")
                }
                if model.subtitles.handled { subtitlesMenu }
            }
            Spacer(minLength: 0)
            qualityMenu
        }
    }

    /// The picture and what is drawn over it, in `frame` (the picture's piece
    /// of the screen). Folded, the controls are beside it, and only the
    /// channel's mark and the notes are over it. `small`: the guide on a
    /// phone's side draws it at its top left, with no controls on it.
    private func video(_ frame: PlayerFrame, kind: PlayerArrangement.Kind, pip: PictureInPicture, small: Bool) -> some View {
        let portrait = kind == .portrait
        let folded = kind == .tabletop || kind == .book
        let insets = frame.insets(portrait: false)
        let metrics = frame.metrics
        return ZStack {
            PlayerVideo(player: model.controller.player, backdrop: nil, seed: state.channel?.name ?? "Live TV", pictureInPicture: pip, layout: frame.videoLayout)
            // Until the new channel's picture: the old one, dimmed.
            if changing { Color.black.opacity(0.4).allowsHitTesting(false) }
            Color.clear.contentShape(Rectangle()).onTapGesture { if small { model.guideOpen = false } else { model.tap() } }
                .pinchToFit(frame, area: frame.size)
                .accessibilityHidden(true)
            if bannerAlone(portrait: portrait, folded: folded, pip: pip), let note = model.subtitles.note {
                // After a change of channel, with the controls gone: the banner says what the subtitles did.
                Group {
                    if let channel = model.listedChannel {
                        TimelineView(.periodic(from: .now, by: 30)) { context in
                            LivePlayerBanner(channel: channel, now: context.date, subtitleNote: note)
                        }
                    } else {
                        LiveSubtitleNoteLine(note: note)
                            .padding(.horizontal, 12).padding(.vertical, 8)
                            .background(.black.opacity(0.72), in: Capsule())
                    }
                }
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { bannerLift = $0 }
                .padding(.leading, insets.leading).padding(.bottom, insets.bottom)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomLeading)
                .allowsHitTesting(false)
                .transition(.opacity)
            }
            if stopped && state.failedChange == nil { if !small { stoppedPrompt } }
            else if small {
                HStack(spacing: 6) {
                    if changing { TuningMark() } else if state.status != .paused { LiveBadge(size: 10) }
                    Spacer(minLength: 0)
                }
                .padding(8).frame(maxHeight: .infinity, alignment: .top).allowsHitTesting(false)
            }
            else if folded && !pip.isActive {
                FoldedLiveMarks(model: model, book: kind == .book, insets: insets) { fold.useWholeScreen() }
            }
            else if model.showsControls && !pip.isActive {
                VStack(spacing: 12) {
                    HStack(spacing: 10) {
                        if leavesForGuide {
                            RoundIconButton(symbol: .leaveFullScreen, label: "Back to the guide", size: metrics.button, iconSize: metrics.buttonIcon) { model.close() }
                                .accessibilityHint(guideHint)
                                .accessibilityIdentifier("live-close")
                        } else {
                            RoundIconButton(symbol: .close, label: "Stop and close live TV", size: metrics.button, iconSize: metrics.buttonIcon) { model.close() }
                                .accessibilityIdentifier("live-close")
                        }
                        VideoFitButton(frame: frame, area: frame.size, metrics: metrics) { model.input() }
                        if !portrait {
                            let programme = model.listedChannel?.programme(at: .now)
                            Text([state.channel?.title ?? "Live TV", programme?.title].compactMap(\.self).joined(separator: " · "))
                                .font(.headline).lineLimit(1)
                        }
                        Spacer()
                        CastLiveHandoverButton(model: model)
                        AirPlayButton()
                            .frame(width: metrics.button, height: metrics.button)
                            .background(PlayerStyle.scrim, in: Circle())
                            .iconOnly("AirPlay", systemImage: AirPlayButton.symbol)
                        if pip.isPossible {
                            RoundIconButton(symbol: .pictureInPicture, label: "Picture in Picture", size: metrics.button, iconSize: metrics.buttonIcon) {
                                model.input()
                                pip.toggle()
                            }
                        }
                    }
                    Spacer(minLength: 0)
                    if changing {
                        // The change's own marks, below, take the middle.
                        Color.clear.frame(height: 1)
                    } else if state.status == .tuning || state.status == .buffering {
                        ProgressView(state.status == .tuning ? "Tuning channel" : "Buffering").tint(.white)
                    } else {
                        RoundIconButton(symbol: state.status == .paused ? .play : .pause, label: state.status == .paused ? "Play live TV" : "Pause live TV",
                                        size: portrait ? 56 : metrics.playButton, iconSize: portrait ? 32 : metrics.playIcon, background: .clear) { model.togglePlayPause() }
                            .accessibilityIdentifier("live-play-pause")
                    }
                    Spacer(minLength: 0)
                    VStack(spacing: 12) {
                        // While subtitles show, the banner makes way for them, unless it has their news.
                        if !portrait, !model.channelsOpen, !model.subtitles.showing || model.subtitles.note != nil, let channel = model.listedChannel {
                            TimelineView(.periodic(from: .now, by: 30)) { context in
                                LivePlayerBanner(channel: channel, now: context.date, tuning: changing, subtitleNote: model.subtitles.note)
                            }
                        } else if !portrait, let note = model.subtitles.note {
                            // No banner without listings: the line on its own.
                            LiveSubtitleNoteLine(note: note)
                                .padding(.horizontal, 12).padding(.vertical, 8)
                                .background(.black.opacity(0.72), in: Capsule())
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        HStack(spacing: 16) {
                            if changing {
                                TuningMark(size: 12)
                            } else if state.isAtLiveEdge && state.status != .paused {
                                LiveBadge(size: 12)
                            } else {
                                Button { model.goLive() } label: { Label("Go live", symbol: .goLive) }.font(.subheadline.bold()).foregroundStyle(Palette.gold)
                            }
                            if state.status == .paused {
                                Text(liveTunerReleasesIn(seconds: state.pauseRemainingSeconds))
                                    .font(.caption).foregroundStyle(Palette.textSecondary)
                            }
                            Spacer(minLength: 0)
                            if !portrait {
                                if let last = model.lastChannel {
                                    Button { model.switchToLastChannel() } label: {
                                        Label(guideInTab ? "Last channel · \(last.number)" : "Last · \(last.number)", symbol: .lastChannel)
                                    }
                                    .font(.subheadline.bold())
                                    .accessibilityLabel("Last channel, \(last.number) \(last.name)")
                                    .accessibilityIdentifier("live-last-channel")
                                }
                                Button("Channels") { model.toggleChannels() }.font(.subheadline.bold())
                                    .accessibilityIdentifier("live-channels")
                                if model.listings {
                                    Button("Guide") { openGuide() }.font(.subheadline.bold())
                                        .accessibilityHint(guideHint)
                                        .accessibilityIdentifier("live-guide")
                                }
                                if model.subtitles.handled { subtitlesMenu }
                                qualityMenu
                            }
                            // A phone's window turns as chosen until Live TV closes. A wide one turns
                            // with the device (the iPhone Duo's inner screen refuses to be turned from code).
                            if PlayerWindow(horizontal: sizeClass, vertical: verticalClass) == .phone {
                                RoundIconButton(symbol: portrait ? .fullScreen : .leaveFullScreen, label: portrait ? "Full screen" : "Portrait view",
                                                size: metrics.button, iconSize: metrics.buttonIcon) {
                                    model.input()
                                    OrientationLock.allow(portrait ? .landscape : .portrait, in: .phone)
                                }
                            }
                        }
                    }
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { controlsLift = $0 }
                }
                .padding(.leading, portrait ? 12 : insets.leading)
                .padding(.trailing, portrait ? 12 : insets.trailing)
                .padding(.top, portrait ? 12 : insets.top)
                .padding(.bottom, portrait ? 12 : insets.bottom)
                .background(LinearGradient(colors: [.black.opacity(0.65), .clear, .black.opacity(0.65)], startPoint: .top, endPoint: .bottom).allowsHitTesting(false))
                .transition(.opacity)
            }
            // Above the controls' shade, which dimmed them.
            if !small && !pip.isActive && !stopped {
                // On its side: over the controls' foot while they show, over the banner while it shows
                // alone, else near the foot. Upright the foot's row leaves its middle free, so they stay.
                let lift = portrait ? 6 : model.showsControls && !folded ? controlsLift + 8 : bannerAlone(portrait: portrait, folded: folded, pip: pip) ? bannerLift + 8 : 8
                LiveSubtitleLines(subtitles: model.subtitles, size: services.preferences.playback.subtitles.drawnSize, baseSize: portrait ? 15 : 20,
                                  bottomPadding: (portrait ? 8 : insets.bottom) + lift,
                                  sidePadding: portrait ? 20 : insets.leading + 40)
            }
            if !portrait && !small && !folded && model.showsControls && !pip.isActive, let nothing = model.subtitles.nothingHere {
                Text(nothing).font(.caption.weight(.semibold)).lineLimit(1)
                    .padding(.horizontal, 12).padding(.vertical, 6)
                    .background(.black.opacity(0.7), in: Capsule())
                    .padding(.top, insets.top + metrics.button + 12)
                    .frame(maxHeight: .infinity, alignment: .top)
                    .allowsHitTesting(false)
                    .accessibilityIdentifier("live-subtitles-none")
            }
            if changing && !small && !folded {
                changeMarks(top: insets.top + (model.showsControls ? metrics.button + 12 : 0), leading: insets.leading, stacked: portrait)
            }
            if let takeover = state.takeover, !stopped, !small, dismissedTakeover != takeover.recordingID {
                takeoverBanner(takeover)
            }
            if let message = state.message, !stopped, !small {
                Text(message).font(.caption).padding(10).background(.black.opacity(0.85), in: Capsule())
                    .padding(.top, 54).frame(maxHeight: .infinity, alignment: .top).allowsHitTesting(false)
            }
            if let message = state.switchMessage, !stopped, !small {
                Text(message).font(.caption).padding(10).background(.black.opacity(0.85), in: Capsule())
                    .padding(.bottom, 52).frame(maxHeight: .infinity, alignment: .bottom).allowsHitTesting(false)
                    .accessibilityIdentifier("live-switch-message")
            }
        }
        .clipped()
    }

    /// On its side, with the controls gone, the banner shows alone while the
    /// subtitles' line after a change of channel is up.
    private func bannerAlone(portrait: Bool, folded: Bool, pip: PictureInPicture) -> Bool {
        !portrait && !folded && !pip.isActive && !model.showsControls && !model.channelsOpen && model.subtitles.note != nil
    }

    /// While a change tunes: what the dimmed picture still is, the channel
    /// tuning and Stay, which goes back to the channel still on screen.
    /// `stacked` (the short upright picture): the note is above the rest
    /// rather than in the corner.
    private func changeMarks(top: CGFloat, leading: CGFloat, stacked: Bool) -> some View {
        ZStack {
            if let still = state.stillShowing, !stacked {
                Text(still).font(.caption.weight(.semibold))
                    .padding(.horizontal, 10).padding(.vertical, 6)
                    .background(.black.opacity(0.7), in: Capsule())
                    .padding(.top, top).padding(.leading, leading)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                    .allowsHitTesting(false)
                    .accessibilityIdentifier("live-still-showing")
            }
            VStack(spacing: stacked ? 10 : 14) {
                if stacked, let still = state.stillShowing {
                    Text(still).font(.caption.weight(.semibold)).padding(.horizontal, 10).padding(.vertical, 4)
                        .background(.black.opacity(0.7), in: Capsule())
                        .accessibilityIdentifier("live-still-showing")
                }
                HStack(spacing: 10) {
                    ProgressView().tint(.white)
                    Text("Tuning \(state.channel?.number ?? "")").font(.headline)
                }
                .padding(.horizontal, 16).padding(.vertical, 10)
                .background(.black.opacity(0.7), in: Capsule())
                .accessibilityElement(children: .combine)
                if let stay = state.stayTitle {
                    Button { model.stay() } label: {
                        Text(stay).font(.subheadline.weight(.semibold))
                            .padding(.horizontal, 18).frame(minHeight: 44)
                            .background(.white.opacity(0.16), in: Capsule())
                            .overlay(Capsule().strokeBorder(.white.opacity(0.35)))
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("live-stay")
                }
            }
        }
        .foregroundStyle(PlayerStyle.light)
    }

    private var identity: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(state.channel?.title ?? "Live TV").font(.title3.bold())
            Text("No programme listings").font(.caption).foregroundStyle(Palette.muted)
            if let note = model.subtitles.note { LiveSubtitleNoteLine(note: note) }
            if state.cellular {
                Text("Live TV is limited to 720p on mobile data.").font(.caption).foregroundStyle(Palette.muted)
            }
        }
    }

    /// Subtitles: Off, the broadcast's captions and English (Generated),
    /// each only where the channel has it, with why one is missing under
    /// them. A choice stays on for the channels after.
    private var subtitlesMenu: some View {
        let subtitles = model.subtitles
        return Menu {
            Section(LiveSubtitles.title) {
                ForEach(subtitles.rows) { row in
                    Toggle(isOn: Binding(get: { row.chosen }, set: { _ in model.input(); subtitles.choose(row.choice) })) {
                        Text(row.label)
                        if let detail = row.detail { Text(detail) }
                    }
                }
            }
            if !subtitles.footnote.isEmpty {
                Section { ForEach(subtitles.footnote, id: \.self) { Text($0) } }
            }
            // Open: the controls stay, so the menu keeps its button.
            Color.clear.frame(width: 0, height: 0)
                .onAppear { subtitles.menuOpen = true }
                .onDisappear { subtitles.menuOpen = false }
        } label: {
            Image(symbol: subtitles.showing ? .subtitlesShowing : .subtitles)
                .font(.system(size: 20, weight: .semibold))
                .foregroundStyle(subtitles.showing ? Palette.gold : Palette.text)
                .frame(width: 44, height: 44)
        }
        // Off first, the line under the list last, also when it opens upward from the bottom row.
        .menuOrder(.fixed)
        .accessibilityLabel(LiveSubtitles.title)
        .accessibilityValue(subtitles.value)
        .accessibilityIdentifier("live-subtitles")
    }

    private var qualityMenu: some View {
        Menu {
            ForEach(state.qualities, id: \.self) { quality in
                Button { model.selectQuality(quality) } label: {
                    if quality == state.quality { Label(quality == .auto ? state.qualityLabel : quality.title, symbol: .chosen) }
                    else { Text(quality.title) }
                }
            }
            if state.qualities.contains(.auto) { Text("Automatic adjusts to this connection. Fixed quality tunes again at live.") }
            if state.cellular { Text("720p maximum on mobile data") }
            // Open: the controls stay, so the menu keeps its button.
            Color.clear.frame(width: 0, height: 0)
                .onAppear { model.qualityMenuOpen = true }
                .onDisappear { model.qualityMenuOpen = false }
        } label: { Label("Quality · \(state.qualityLabel)", symbol: .quality).font(.subheadline) }
        .frame(minHeight: 44).accessibilityIdentifier("live-quality")
    }

    /// The channels to switch to, Last channel first. `toWatching` scrolls
    /// to the one playing, as it changes (the folded layouts, where the list
    /// is always there); a keyboard's up or down scrolls to the one it asked for.
    private func channelList(_ channels: [LiveChannel], toWatching: Bool = false) -> some View {
        ScrollViewReader { proxy in
        ScrollView {
            LazyVStack(spacing: 0) {
                if let last = model.lastChannel {
                    TimelineView(.periodic(from: .now, by: 30)) { context in
                        LiveLastChannelRow(channel: last, now: context.date) { model.switchToLastChannel() }
                    }
                    Divider().overlay(Palette.separator)
                }
                ForEach(channels) { channel in
                    // During a change the channel still on screen is Watching, the new one Tuning.
                    let tuning = changing && state.channel?.id == channel.id
                    let selected = !stopped && (changing ? state.changingFrom?.id : state.channel?.id) == channel.id
                    if model.listings {
                        TimelineView(.periodic(from: .now, by: 30)) { context in
                            LiveChannelNowRow(channel: channel, now: context.date, watching: selected, tuning: tuning) {
                                model.switchChannel(channel)
                            }
                        }
                    } else {
                        LiveChannelRow(channel: channel, selected: selected || tuning) {
                            model.switchChannel(channel)
                        }
                    }
                    Divider().overlay(Palette.separator)
                }
            }
        }
        .accessibilityIdentifier("live-player-channels")
        .onChange(of: toWatching ? state.channel?.id : nil, initial: true) { _, id in
            if let id { withAnimation { proxy.scrollTo(id, anchor: .center) } }
        }
        .onChange(of: model.channelsFocus, initial: true) { _, id in
            if let id { withAnimation { proxy.scrollTo(id, anchor: .center) } }
        }
        }
    }

    /// "At 9:00 PM a recording needs this tuner. Watching stops then." with OK, and
    /// Don't record it for whoever set it and admins. Only its own buttons take taps;
    /// the rest of the video still shows and hides the controls.
    private func takeoverBanner(_ takeover: LiveRecordingTakeover) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            VStack(alignment: .leading, spacing: 4) {
                Text(takeover.message()).font(.subheadline.weight(.semibold)).foregroundStyle(Palette.warning)
                Text(takeover.title).font(.footnote).foregroundStyle(Palette.textSecondary)
                if let takeoverError { Text(takeoverError).font(.footnote).foregroundStyle(Palette.warning).accessibilityIdentifier("live-takeover-error") }
            }
            .allowsHitTesting(false)
            HStack(spacing: 20) {
                if takeover.canCancel {
                    Button("Don’t record it") {
                        takeoverError = nil
                        Task {
                            if await recordings.cancelTakeover(takeover) { dismissedTakeover = takeover.recordingID }
                            else { takeoverError = recordings.message ?? "Couldn’t stop the recording. Try again." }
                        }
                    }
                    .disabled(recordings.changing.contains(takeover.recordingID))
                    .accessibilityIdentifier("live-takeover-cancel")
                }
                Button("OK") { dismissedTakeover = takeover.recordingID }.accessibilityIdentifier("live-takeover-ok")
            }
            .font(.subheadline.weight(.semibold)).foregroundStyle(Palette.gold).frame(minHeight: 44)
        }
        .padding(14)
        .background { RoundedRectangle(cornerRadius: 12).fill(Palette.sheet).allowsHitTesting(false) }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("live-recording-takeover")
        .padding(.horizontal, 24).padding(.top, 65)
        .frame(maxWidth: 640, maxHeight: .infinity, alignment: .top)
    }

    private var stoppedPrompt: some View {
        VStack(spacing: 12) {
            Text(state.stoppedTitle).font(.headline)
            Text(state.stoppedMessage)
                .font(.subheadline).multilineTextAlignment(.center)
            // Side by side where they fit, else one above another (the portrait video is narrow).
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 24) { stoppedButtons }
                VStack(spacing: 10) { stoppedButtons }
            }
            .buttonStyle(.borderedProminent).tint(Palette.burgundy)
        }
        .padding(24).frame(maxWidth: 480)
        .background(Palette.ground.opacity(0.96), in: RoundedRectangle(cornerRadius: 20))
    }

    @ViewBuilder private var stoppedButtons: some View {
        // Only once a recording took the tuner (reason "recording"), not for a warning before it.
        if let taken = state.stoppedForRecording {
            Button("Watch it from the start") { model.close(); navigator.play(.init(fileID: 0, startMs: 0, title: taken.title, recordingID: taken.recordingID)) }
                .accessibilityIdentifier("live-watch-recording")
        }
        Button { model.retry() } label: {
            if state.status == .error { TryAgainLabel() } else { Text("Watch live") }
        }
        Button("Channels") { model.close() }
    }

    private var stillWatching: some View {
        ZStack {
            Color.black.opacity(0.8).ignoresSafeArea()
            VStack(spacing: 18) {
                Text("Are you still watching?").font(.title2.bold())
                Text("The tuner will be released in \(state.stillWatchingSeconds) seconds.").multilineTextAlignment(.center)
                Button("Keep watching") { model.answerStillWatching(keepWatching: true) }
                    .buttonStyle(.borderedProminent).tint(Palette.burgundy)
                Button("Stop watching") { model.answerStillWatching(keepWatching: false) }
            }.padding(24).frame(maxWidth: 480)
        }
    }

}

/// The programme under the video (`LiveWatch`, `Pad2LiveWatchListings`): the
/// channel with its logo and LIVE, the picture, title, episode line, tags,
/// times and progress, what is next, and on iPad the description.
struct LiveNowBanner<Actions: View>: View {
    let channel: LiveChannel
    let now: Date
    let wide: Bool
    let cellular: Bool
    /// A change to this channel is tuning: Tuning where Live goes.
    var tuning = false
    /// After a change of channel: what the subtitles did.
    var subtitleNote: LiveSubtitleNote?
    @ViewBuilder let actions: () -> Actions

    var body: some View {
        let programme = channel.programme(at: now)
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 10) {
                LivePictureView(programme: nil, channel: channel).frame(width: 40, height: 40).clipShape(RoundedRectangle(cornerRadius: 8))
                Text(channel.number).font(.title3.weight(.bold)).monospacedDigit()
                Text(channel.name).font(.title3.weight(.semibold)).lineLimit(1)
                if wide { badge }
                Spacer(minLength: 0)
                if wide { actions() } else { badge }
            }
            .accessibilityElement(children: .combine)
            .accessibilityLabel("\(channel.number) \(channel.name), \(tuning ? "tuning" : "live")")
            if let programme {
                HStack(alignment: .top, spacing: 14) {
                    LivePictureView(programme: programme, channel: channel)
                        .frame(width: wide ? 172 : 120, height: wide ? 97 : 68)
                        .clipShape(RoundedRectangle(cornerRadius: 8))
                    VStack(alignment: .leading, spacing: 4) {
                        Text(programme.title).font(.title3.weight(.bold)).lineLimit(2)
                            .accessibilityIdentifier("live-banner-title")
                        if let line = programme.episodeLine { Text(line).font(.subheadline).foregroundStyle(Palette.textSecondary).lineLimit(1) }
                        HStack(spacing: 6) {
                            if !programme.tags.isEmpty { LiveTags(programme.tags, size: 10) }
                            Text(liveTimeLine(programme, now: now)).font(.footnote).foregroundStyle(Palette.muted).lineLimit(1)
                        }
                        if wide {
                            LiveProgressBar(progress: programme.progress(at: now)).padding(.top, 4)
                            if let next = channel.programme(after: now) {
                                Text(liveNextLine(next)).font(.footnote).foregroundStyle(Palette.muted)
                            }
                        }
                    }
                }
                if !wide {
                    LiveProgressBar(progress: programme.progress(at: now))
                    if let next = channel.programme(after: now) {
                        Text(liveNextLine(next)).font(.footnote).foregroundStyle(Palette.muted)
                    }
                }
                if wide, let description = programme.description {
                    Text(description).font(.subheadline).foregroundStyle(Palette.textSecondary).lineLimit(3)
                }
            } else {
                Text("No listings for this channel.").font(.subheadline).foregroundStyle(Palette.muted)
            }
            if let subtitleNote { LiveSubtitleNoteLine(note: subtitleNote) }
            if cellular {
                Text("Live TV is limited to 720p on mobile data.").font(.caption).foregroundStyle(Palette.muted)
            }
            if !wide { actions() }
        }
        .foregroundStyle(Palette.text)
    }

    @ViewBuilder private var badge: some View {
        if tuning { TuningMark(size: 11) } else { LiveBadge() }
    }
}

/// The full-screen player's banner (`LivePlayer`): logo and number, picture, title, tags, episode line, times and Next.
struct LivePlayerBanner: View {
    let channel: LiveChannel
    let now: Date
    /// A change to this channel is tuning: Tuning where Live goes.
    var tuning = false
    /// After a change of channel: what the subtitles did.
    var subtitleNote: LiveSubtitleNote?

    var body: some View {
        let programme = channel.programme(at: now)
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 14) {
                VStack(spacing: 4) {
                    LiveLogo(url: channel.logoURL) { Color.clear }.frame(width: 44, height: 22)
                    Text(channel.number).font(.title3.weight(.bold)).monospacedDigit()
                    Text(channel.name).font(.caption2).foregroundStyle(Palette.muted).lineLimit(1)
                }
                .frame(width: 74)
                if let programme {
                    LivePictureView(programme: programme, channel: channel)
                        .frame(width: 120, height: 68).clipShape(RoundedRectangle(cornerRadius: 8))
                    VStack(alignment: .leading, spacing: 3) {
                        HStack(spacing: 6) {
                            Text(programme.title).font(.headline).lineLimit(1)
                            if !programme.tags.isEmpty { LiveTags(programme.tags, size: 10) }
                            Spacer(minLength: 0)
                            if tuning { TuningMark() } else { LiveBadge(size: 10) }
                        }
                        if let line = programme.episodeLine { Text(line).font(.footnote).foregroundStyle(Palette.textSecondary).lineLimit(1) }
                        Text(liveTimeLine(programme, now: now)).font(.footnote).foregroundStyle(Palette.muted).lineLimit(1)
                        LiveProgressBar(progress: programme.progress(at: now))
                        if subtitleNote == nil, let next = channel.programme(after: now) {
                            Text(liveNextLine(next)).font(.caption).foregroundStyle(Palette.muted).lineLimit(1)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                } else {
                    Text("No listings for this channel.").font(.subheadline).foregroundStyle(Palette.muted)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            // In Next's place, along the whole banner so that it fits on one line.
            if let subtitleNote { LiveSubtitleNoteLine(note: subtitleNote) }
        }
        .padding(12)
        .frame(maxWidth: 560)
        .background(.black.opacity(0.72), in: RoundedRectangle(cornerRadius: 14))
        .accessibilityElement(children: .combine)
    }
}

/// A channel in the player's On now list: picture with logo and number, title, progress, channel and time left.
struct LiveChannelNowRow: View {
    let channel: LiveChannel
    let now: Date
    let watching: Bool
    /// A change to it is tuning.
    var tuning = false
    let action: () -> Void

    var body: some View {
        let programme = channel.programme(at: now)
        Button(action: action) {
            HStack(spacing: 14) {
                LivePictureView(programme: programme, channel: channel)
                    .frame(width: 96, height: 54)
                    .overlay(alignment: .topLeading) { if programme != nil { LiveChannelChip(channel: channel, size: 10).padding(4) } }
                    .clipShape(RoundedRectangle(cornerRadius: 8))
                VStack(alignment: .leading, spacing: 4) {
                    Text(programme?.title ?? channel.name).font(.body.weight(.semibold)).lineLimit(1)
                    if let programme {
                        LiveProgressBar(progress: programme.progress(at: now))
                        Text("\(channel.number) \(channel.name) · \(liveChannelLine(channel, now: now) ?? liveTimeLeft(programme, now: now))")
                            .font(.caption).foregroundStyle(Palette.muted).lineLimit(1)
                    } else {
                        Text(channel.available ? "No listings" : (channel.reason.map(LiveTVError.message) ?? "Channel unavailable"))
                            .font(.caption).foregroundStyle(Palette.muted).lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if tuning { Text("Tuning").font(.subheadline.weight(.semibold)).foregroundStyle(Palette.textSecondary) }
                else if watching { Text("Watching").font(.subheadline.weight(.semibold)).foregroundStyle(Palette.gold) }
            }
            .foregroundStyle(Palette.text)
            .padding(.horizontal, 16).padding(.vertical, 10)
            .background(watching ? Palette.gold.opacity(0.08) : .clear)
            .overlay(alignment: .leading) { if watching { Rectangle().fill(Palette.gold).frame(width: 3) } }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!channel.available)
        .accessibilityLabel("\(channel.number) \(channel.name), \(programme.map { "\($0.title), \(liveTimeLeft($0, now: now))" } ?? "No listings")\(tuning ? ", tuning" : watching ? ", playing" : "")")
        .accessibilityIdentifier("live-channel-\(channel.number)")
    }
}

/// The first row of Channels: the channel watched before this one, and what is on it.
struct LiveLastChannelRow: View {
    let channel: LiveChannel
    let now: Date
    let action: () -> Void

    var body: some View {
        let programme = channel.programme(at: now)
        Button(action: action) {
            HStack(spacing: 14) {
                LivePictureView(programme: programme, channel: channel)
                    .frame(width: 96, height: 54)
                    .overlay(alignment: .topLeading) { if programme != nil { LiveChannelChip(channel: channel, size: 10).padding(4) } }
                    .clipShape(RoundedRectangle(cornerRadius: 8))
                VStack(alignment: .leading, spacing: 3) {
                    Label("Last channel", symbol: .lastChannel).font(.caption.weight(.bold)).foregroundStyle(Palette.gold)
                    Text(liveLastChannelLine(channel, now: now)).font(.body.weight(.semibold)).lineLimit(1)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .foregroundStyle(Palette.text)
            .padding(.horizontal, 16).padding(.vertical, 10)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!channel.available)
        .accessibilityLabel("Last channel, \(liveLastChannelLine(channel, now: now))")
        .accessibilityIdentifier("live-last-channel-row")
    }
}

/// The banner's line after a change of channel: what the subtitles did, in
/// gold while something shows.
struct LiveSubtitleNoteLine: View {
    let note: LiveSubtitleNote

    var body: some View {
        HStack(spacing: 6) {
            Image(symbol: note.showing ? .subtitlesShowing : .subtitles).font(.system(size: 13, weight: .semibold))
            // Whole on one line where it fits, then a size smaller, and only then on two.
            ViewThatFits(in: .horizontal) {
                Text(note.text).lineLimit(1).fixedSize(horizontal: true, vertical: false)
                Text(note.text).font(.caption2.weight(.semibold)).lineLimit(1).fixedSize(horizontal: true, vertical: false)
                Text(note.text).lineLimit(2)
            }
        }
        .font(.caption.weight(.semibold))
        .foregroundStyle(note.showing ? Palette.gold : Palette.textSecondary)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(note.text)
        .accessibilityIdentifier("live-subtitle-note")
    }
}

/// The subtitle lines over the picture, at the person's Subtitle size: the
/// only part of the player that follows them.
private struct LiveSubtitleLines: View {
    let subtitles: LiveSubtitlesModel
    let size: SubtitleSize
    let baseSize: CGFloat
    let bottomPadding: CGFloat
    let sidePadding: CGFloat

    var body: some View {
        let lines = subtitles.lines
        if !lines.isEmpty {
            SubtitleCuesView(cues: [SubtitleCue(startMs: 0, endMs: 0, text: lines.joined(separator: "\n"))],
                             bottomPadding: bottomPadding, sidePadding: sidePadding, baseSize: baseSize, size: size)
                .accessibilityLabel(subtitles.linesLabel)
                .accessibilityIdentifier("live-subtitle-lines")
        }
    }
}
