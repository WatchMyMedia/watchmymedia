import AVFoundation
import Foundation

/// Lists a stream's legible options, selects a machine-generated one if the
/// system offers it, and reads its cues as the app reads its own.
@MainActor
final class LegibleProbe: NSObject, AVPlayerItemLegibleOutputPushDelegate {
    static let shared = LegibleProbe()
    private let player = AVPlayer()
    private var item: AVPlayerItem?
    private var cues = 0
    private var selected = false

    func run(url: URL, seconds: Double) {
        let asset = AVURLAsset(url: url)
        let item = AVPlayerItem(asset: asset)
        let output = AVPlayerItemLegibleOutput(mediaSubtypesForNativeRepresentation: [])
        output.suppressesPlayerRendering = true
        output.setDelegate(self, queue: .main)
        item.add(output)
        self.item = item
        player.appliesMediaSelectionCriteriaAutomatically = false
        player.isMuted = true
        player.replaceCurrentItem(with: item)
        Task {
            await report(asset: asset, item: item, label: "before play")
            player.play()
            let start = Date.now
            while Date.now.timeIntervalSince(start) < seconds {
                try? await Task.sleep(for: .seconds(10))
                Log.write(String(format: "probe time=%.1f rate=%.1f cues=%d status=%d", item.currentTime().seconds, player.rate, cues, item.status.rawValue))
                if !selected { await report(asset: asset, item: item, label: "playing") }
            }
            Log.write("probe done: cues=\(cues) selected=\(selected)")
        }
    }

    private func report(asset: AVURLAsset, item: AVPlayerItem, label: String) async {
        for characteristic in [AVMediaCharacteristic.legible, .audible] {
            guard let group = try? await asset.loadMediaSelectionGroup(for: characteristic) else {
                Log.write("probe [\(label)] \(characteristic.rawValue): no group"); continue
            }
            for option in group.options {
                let generated = option.hasMediaCharacteristic(.machineGenerated)
                Log.write("probe [\(label)] \(characteristic.rawValue) option '\(option.displayName)' lang=\(option.extendedLanguageTag ?? "-") machineGenerated=\(generated)")
            }
            if #available(iOS 27.0, tvOS 27.0, *) {
                Log.write("probe [\(label)] selectable: \(item.selectableMediaSelectionOptions(in: group).map(\.displayName))")
            }
            if characteristic == .legible, !selected, let option = group.options.first(where: { $0.hasMediaCharacteristic(.machineGenerated) }) {
                item.select(option, in: group)
                selected = true
                Log.write("probe selected '\(option.displayName)'")
            }
        }
    }

    nonisolated func legibleOutput(_ output: AVPlayerItemLegibleOutput, didOutputAttributedStrings strings: [NSAttributedString],
                                   nativeSampleBuffers nativeSamples: [Any], forItemTime itemTime: CMTime) {
        let text = strings.map(\.string).joined(separator: " | ")
        MainActor.assumeIsolated {
            guard !text.isEmpty else { return }
            cues += 1
            Log.write(String(format: "probe CUE @%.2f: %@", itemTime.seconds, text))
        }
    }
}
