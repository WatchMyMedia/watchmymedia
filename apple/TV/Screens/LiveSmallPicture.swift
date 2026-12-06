import AVFoundation
import SwiftUI
import UIKit
import WMMFeatures
import WMMModel
import WMMUI

/// The channel playing, drawn small at the right of the guide's details:
/// in the guide opened from the picture, and in the Live TV tab's guide
/// while a channel is kept (384×216 pt). The channel is on the picture and
/// the programme under it, then what Back does. It takes no focus: the
/// guide's own cell for the programme being watched goes back to the full
/// picture, with no retune.
struct TVLiveSmallPicture: View {
    let model: LivePlayerModel
    /// "Back · The picture", or in the tab's guide where Back leaves.
    let hint: String

    static let size = CGSize(width: 384, height: 216)

    var body: some View {
        TimelineView(.periodic(from: .now, by: 30)) { context in
            let state = model.state
            let channel = model.listedChannel ?? state.channel
            let programme = channel?.programme(at: context.date)
            VStack(alignment: .leading, spacing: 8) {
                ZStack(alignment: .topLeading) {
                    Color.black
                    if let player = model.controller.player { TVVideoLayer(player: player) }
                    if state.changingFrom != nil || state.status == .paused { Color.black.opacity(0.45) }
                    VStack(alignment: .leading, spacing: 0) {
                        TVKicker(text: "\(status(state)) · \(channel.map { "\($0.number) \($0.name)" } ?? "Live TV")",
                                 color: Palette.text, live: state.status != .paused && state.changingFrom == nil && state.status != .tuning)
                        Spacer(minLength: 0)
                        if let programme { LiveProgressBar(progress: programme.progress(at: context.date)) }
                    }
                    .padding(16)
                }
                .frame(width: Self.size.width, height: Self.size.height)
                .clipShape(RoundedRectangle(cornerRadius: 16))
                if let programme {
                    Text("\(programme.title) · \(liveTimeLeft(programme, now: context.date))")
                        .font(.tv(.caption1, .semibold)).foregroundStyle(Palette.text).lineLimit(1)
                }
                Text(hint).font(.tv(.caption2)).foregroundStyle(Palette.muted).lineLimit(2)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .frame(width: Self.size.width, alignment: .leading)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(channel.map { "Playing: \($0.number) \($0.name)\(programme.map { ", \($0.title)" } ?? ""). \(hint)" } ?? hint)
            .accessibilityIdentifier("live-small-picture")
        }
    }

    private func status(_ state: LivePlayerState) -> String {
        if state.changingFrom != nil || state.status == .tuning { return "Tuning" }
        if state.status == .paused { return "Paused" }
        return "Live"
    }
}

/// A second `AVPlayerLayer` on the channel's player: the same picture as the
/// full one, which stays under the guide.
private struct TVVideoLayer: UIViewRepresentable {
    let player: AVPlayer

    func makeUIView(context: Context) -> LayerView {
        let view = LayerView()
        view.backgroundColor = .black
        view.playerLayer.videoGravity = .resizeAspect
        return view
    }

    func updateUIView(_ view: LayerView, context: Context) {
        if view.playerLayer.player !== player { view.playerLayer.player = player }
    }

    final class LayerView: UIView {
        override static var layerClass: AnyClass { AVPlayerLayer.self }
        var playerLayer: AVPlayerLayer { layer as! AVPlayerLayer }
    }
}
