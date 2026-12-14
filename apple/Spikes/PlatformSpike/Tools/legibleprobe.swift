import AVFoundation
import Foundation

// Spike probe: does AVPlayer offer a machine-generated legible option for a
// stream, can the app select it, and can it read the cues itself?
// Usage: legibleprobe <url> [seconds] [auto]
//   auto: leave appliesMediaSelectionCriteriaAutomatically on (the app turns it off).

final class Probe: NSObject, AVPlayerItemLegibleOutputPushDelegate {
    let player = AVPlayer()
    let item: AVPlayerItem
    let asset: AVURLAsset
    let start = Date()
    let output = AVPlayerItemLegibleOutput(mediaSubtypesForNativeRepresentation: [])
    var selected: AVMediaSelectionOption?
    var cueCount = 0
    let auto: Bool

    init(url: URL, auto: Bool) {
        self.auto = auto
        asset = AVURLAsset(url: url)
        item = AVPlayerItem(asset: asset)
        super.init()
        player.appliesMediaSelectionCriteriaAutomatically = auto
        player.isMuted = true
        output.setDelegate(self, queue: .main)
        // The app draws its own cues; ask the system not to.
        output.suppressesPlayerRendering = true
        item.add(output)
        player.replaceCurrentItem(with: item)
    }

    func t() -> String { String(format: "%6.1fs", Date().timeIntervalSince(start)) }

    func describe(_ o: AVMediaSelectionOption) -> String {
        let chars: [(String, AVMediaCharacteristic)] = [
            ("machineGenerated", .machineGenerated), ("transcribesDialog", .transcribesSpokenDialogForAccessibility),
            ("describesMusic", .describesMusicAndSoundForAccessibility), ("forcedOnly", .containsOnlyForcedSubtitles),
            ("easyToRead", .easyToRead), ("languageTranslation", .languageTranslation), ("dubbed", .dubbedTranslation),
            ("original", .isOriginalContent), ("auxiliary", .isAuxiliaryContent), ("main", .isMainProgramContent),
        ]
        let has = chars.filter { o.hasMediaCharacteristic($0.1) }.map(\.0)
        let meta = o.commonMetadata.compactMap { m -> String? in
            guard let k = m.commonKey?.rawValue else { return nil }
            return "\(k)=\(m.stringValue ?? "?")"
        }
        return "'\(o.displayName)' lang=\(o.extendedLanguageTag ?? o.locale?.identifier ?? "-") type=\(o.mediaType.rawValue) sub=\(o.mediaSubTypes.map { fourCC($0.uint32Value) }) playable=\(o.isPlayable) chars=\(has) meta=\(meta) assoc=\(o.propertyList())"
    }

    func fourCC(_ v: UInt32) -> String {
        let b = [UInt8((v >> 24) & 255), UInt8((v >> 16) & 255), UInt8((v >> 8) & 255), UInt8(v & 255)]
        return String(bytes: b, encoding: .ascii) ?? "\(v)"
    }

    func report(_ label: String) async {
        do {
            let groups = try await asset.load(.availableMediaCharacteristicsWithMediaSelectionOptions)
            print("\(t()) [\(label)] characteristics with options: \(groups.map(\.rawValue))")
            for c in [AVMediaCharacteristic.legible, .audible] {
                guard let g = try await asset.loadMediaSelectionGroup(for: c) else {
                    print("\(t()) [\(label)] \(c.rawValue): no group"); continue
                }
                print("\(t()) [\(label)] \(c.rawValue): \(g.options.count) options, allowsEmpty=\(g.allowsEmptySelection), default=\(g.defaultOption.map(\.displayName) ?? "nil")")
                for o in g.options { print("      - \(describe(o))") }
                if #available(macOS 27.0, iOS 27.0, tvOS 27.0, *) {
                    let s = item.selectableMediaSelectionOptions(in: g)
                    print("      selectable now: \(s.map(\.displayName))")
                }
                let cur = item.currentMediaSelection.selectedMediaOption(in: g)
                print("      selected now: \(cur.map(\.displayName) ?? "none")")
                if c == .legible, selected == nil,
                   let gen = g.options.first(where: { $0.hasMediaCharacteristic(.machineGenerated) }) {
                    selected = gen
                    item.select(gen, in: g)
                    print("\(t()) SELECTED generated option '\(gen.displayName)'")
                }
            }
        } catch {
            print("\(t()) [\(label)] load failed: \(error)")
        }
    }

    func legibleOutput(_ output: AVPlayerItemLegibleOutput, didOutputAttributedStrings strings: [NSAttributedString],
                       nativeSampleBuffers nativeSamples: [Any], forItemTime itemTime: CMTime) {
        cueCount += 1
        let text = strings.map { $0.string.replacingOccurrences(of: "\n", with: " / ") }.joined(separator: " | ")
        print("\(t()) CUE @\(String(format: "%.2f", itemTime.seconds)) [\(strings.count)]: \(text)")
    }
}

let args = CommandLine.arguments
guard args.count >= 2, let url = URL(string: args[1]) else {
    print("usage: legibleprobe <url> [seconds] [auto]"); exit(2)
}
let seconds = args.count >= 3 ? Double(args[2]) ?? 60 : 60
let probe = Probe(url: url, auto: args.contains("auto"))
print("url kind: \(url.isFileURL ? "file" : url.pathExtension) auto=\(probe.auto)")
var observation = probe.item.observe(\.status) { item, _ in
    print("\(probe.t()) item status \(item.status.rawValue) \(item.error.map { "\($0)" } ?? "")")
}
Task { @MainActor in
    await probe.report("before play")
    probe.player.play()
    for i in 1... {
        try? await Task.sleep(for: .seconds(10))
        let now = probe.item.currentTime().seconds
        print("\(probe.t()) time=\(String(format: "%.1f", now)) rate=\(probe.player.rate) cues=\(probe.cueCount)")
        if i % 3 == 1 { await probe.report("t+\(i * 10)") }
        if Date().timeIntervalSince(probe.start) > seconds { break }
    }
    print("done: cues=\(probe.cueCount) selected=\(probe.selected.map(\.displayName) ?? "none")")
    exit(0)
}
RunLoop.main.run()
