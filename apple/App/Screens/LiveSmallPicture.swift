import AVFoundation
import SwiftUI
import UIKit
import WMMFeatures
import WMMModel
import WMMUI

/// The channel playing, drawn small: at the head of the iPad guide's panel
/// while a channel is on (and in the phone's guide on its side). It is the
/// same player as the full picture, with its sound; Pause and Full screen
/// sit on it, and no channel buttons: a channel is picked in the guide.
struct LiveSmallPicture: View {
    let model: LivePlayerModel
    /// Full screen; nil where the picture is already inside the player.
    var fullScreen: (() -> Void)?
    /// Draws the label under the picture.
    var labelled = true

    private var state: LivePlayerState { model.state }

    var body: some View {
        TimelineView(.periodic(from: .now, by: 30)) { context in
            let channel = model.listedChannel ?? state.channel
            VStack(alignment: .leading, spacing: 8) {
                ZStack {
                    Color.black
                    if let player = model.controller.player { LiveVideoLayer(player: player) }
                    if state.changingFrom != nil || state.status == .paused { Color.black.opacity(0.45) }
                    marks(channel: channel, now: context.date)
                }
                .aspectRatio(16 / 9, contentMode: .fit)
                .clipShape(RoundedRectangle(cornerRadius: 12))
                .contentShape(RoundedRectangle(cornerRadius: 12))
                .onTapGesture { fullScreen?() }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(channel.map { livePlayingAccessibilityLabel($0, now: context.date) } ?? liveFullScreenTitle)
                .accessibilityAddTraits(.isButton)
                .accessibilityAction { fullScreen?() }
                .accessibilityAction(named: state.status == .paused ? "Play" : "Pause") { model.togglePlayPause() }
                .accessibilityIdentifier("live-small-picture")
                if labelled, let channel {
                    Text(livePlayingLine(channel, now: context.date))
                        .font(.footnote.weight(.semibold)).foregroundStyle(Palette.textSecondary).lineLimit(1)
                        .accessibilityHidden(true)
                }
            }
        }
        .foregroundStyle(Palette.text)
    }

    @ViewBuilder private func marks(channel: LiveChannel?, now: Date) -> some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                if state.changingFrom != nil {
                    TuningMark()
                } else if state.status != .paused {
                    LiveBadge(size: 10)
                }
                if let channel { Text("\(channel.number) \(channel.name)").font(.caption.weight(.bold)).lineLimit(1) }
                Spacer(minLength: 0)
            }
            .padding(8)
            Spacer(minLength: 0)
            if state.changingFrom != nil {
                ProgressView().tint(.white)
                Spacer(minLength: 0)
            } else if state.status == .paused {
                Text(liveTunerReleasesIn(seconds: state.pauseRemainingSeconds)).font(.caption.weight(.semibold))
                    .padding(.horizontal, 10).padding(.vertical, 6).background(.black.opacity(0.7), in: Capsule())
                Spacer(minLength: 0)
            }
            HStack(spacing: 10) {
                Button { model.togglePlayPause() } label: {
                    Image(symbol: state.status == .paused ? .play : .pause).font(.system(size: 15, weight: .bold))
                        .frame(width: 36, height: 36).background(PlayerStyle.scrim, in: Circle())
                }
                .buttonStyle(.plain)
                .disabled(state.changingFrom != nil)
                .iconOnly(state.status == .paused ? "Play live TV" : "Pause live TV", symbol: state.status == .paused ? .play : .pause)
                Spacer(minLength: 0)
                if let fullScreen {
                    Button(action: fullScreen) {
                        Image(symbol: .fullScreen).font(.system(size: 15, weight: .bold))
                            .frame(width: 36, height: 36).background(PlayerStyle.scrim, in: Circle())
                    }
                    .buttonStyle(.plain)
                    .iconOnly(liveFullScreenTitle, symbol: .fullScreen)
                    .accessibilityIdentifier("live-small-full-screen")
                }
            }
            .padding(8)
            if let programme = channel?.programme(at: now) {
                LiveProgressBar(progress: programme.progress(at: now), height: 3, track: .black.opacity(0.5))
            }
        }
        .foregroundStyle(PlayerStyle.light)
    }
}

/// "TUNING", where Live goes while a change tunes.
struct TuningMark: View {
    var size: CGFloat = 10
    var body: some View {
        Text("TUNING").font(.system(size: size, weight: .heavy)).tracking(0.6)
            .padding(.horizontal, 6).padding(.vertical, 3)
            .background(Palette.outlineStrong, in: RoundedRectangle(cornerRadius: 4))
            .foregroundStyle(Palette.text)
            .accessibilityLabel("Tuning")
    }
}

/// A second `AVPlayerLayer` on the channel's player: the same picture and
/// sound as the full one, with no Picture in Picture of its own.
private struct LiveVideoLayer: UIViewRepresentable {
    let player: AVPlayer

    func makeUIView(context: Context) -> PlayerLayerView {
        let view = PlayerLayerView()
        view.backgroundColor = .black
        view.playerLayer.videoGravity = .resizeAspect
        return view
    }

    func updateUIView(_ view: PlayerLayerView, context: Context) {
        if view.playerLayer.player !== player { view.playerLayer.player = player }
    }
}
