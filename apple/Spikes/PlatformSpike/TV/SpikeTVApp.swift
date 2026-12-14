import AVFoundation
import Security
import SwiftUI
import TVServices

/// Apple TV with the user-management entitlement
/// (runs-as-current-user-with-user-independent-keychain): what each store holds
/// per user and per box, logged at every launch and on each change of scene
/// phase, and the generated-subtitle probe (-probe <url> <seconds>).
@main
struct SpikeTVApp: App {
    @Environment(\.scenePhase) private var phase
    @State private var lines: [String] = []

    init() {
        TVLog.write("launched pid=\(ProcessInfo.processInfo.processIdentifier)")
        Stores.report()
        let args = ProcessInfo.processInfo.arguments
        if let i = args.firstIndex(of: "-probe"), args.indices.contains(i + 1), let url = URL(string: args[i + 1]) {
            let seconds = args.indices.contains(i + 2) ? Double(args[i + 2]) ?? 40 : 40
            Task { @MainActor in TVProbe.shared.run(url: url, seconds: seconds) }
        }
    }

    var body: some Scene {
        WindowGroup {
            VStack(alignment: .leading, spacing: 12) {
                Text("WMM Spike TV").font(.title)
                ForEach(lines, id: \.self) { Text($0).font(.caption.monospaced()) }
                Button("Save a profile for this user") {
                    UserDefaults.standard.set("Profile \(Int.random(in: 1...99))", forKey: "profile")
                    Stores.report()
                    lines = TVLog.tail()
                }
            }
            .padding(60)
            .onAppear { lines = TVLog.tail() }
        }
        .onChange(of: phase) { _, new in
            TVLog.write("scene phase \(new)")
            lines = TVLog.tail()
        }
    }
}

enum Stores {
    static let service = "media.watchmy.spike.tv"

    static func report() {
        let manager = TVUserManager()
        TVLog.write("shouldStorePreferencesForCurrentUser=\(manager.shouldStorePreferencesForCurrentUser)")
        TVLog.write("UserDefaults profile=\(UserDefaults.standard.string(forKey: "profile") ?? "nil")")
        let group = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: "group.media.watchmy.spike")
        TVLog.write("app group container=\(group?.path ?? "nil")")
        TVLog.write("documents=\(FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0].path)")
        for shared in [true, false] {
            let account = shared ? "box" : "user"
            var query: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: account,
                                          kSecReturnData: true]
            if shared { query[kSecUseUserIndependentKeychain] = true }
            var out: AnyObject?
            let status = SecItemCopyMatching(query as CFDictionary, &out)
            if status == errSecItemNotFound {
                var add: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: account,
                                            kSecValueData: Data("written at \(Date())".utf8)]
                if shared { add[kSecUseUserIndependentKeychain] = true }
                TVLog.write("keychain \(account): none, add status=\(SecItemAdd(add as CFDictionary, nil))")
            } else {
                let value = (out as? Data).flatMap { String(data: $0, encoding: .utf8) } ?? "?"
                TVLog.write("keychain \(account): status=\(status) value=\(value)")
            }
        }
    }
}

enum TVLog {
    static let url = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0].appendingPathComponent("spike.log")
    static func write(_ message: String) {
        let line = "\(Date().formatted(date: .omitted, time: .standard)) \(message)\n"
        print(line, terminator: "")
        if let h = try? FileHandle(forWritingTo: url) {
            h.seekToEndOfFile(); h.write(Data(line.utf8)); try? h.close()
        } else {
            try? Data(line.utf8).write(to: url)
        }
    }
    static func tail() -> [String] {
        ((try? String(contentsOf: url, encoding: .utf8)) ?? "").split(separator: "\n").suffix(14).map(String.init)
    }
}

@MainActor
final class TVProbe: NSObject, AVPlayerItemLegibleOutputPushDelegate {
    static let shared = TVProbe()
    private let player = AVPlayer()
    private var cues = 0

    func run(url: URL, seconds: Double) {
        let asset = AVURLAsset(url: url)
        let item = AVPlayerItem(asset: asset)
        let output = AVPlayerItemLegibleOutput(mediaSubtypesForNativeRepresentation: [])
        output.suppressesPlayerRendering = true
        output.setDelegate(self, queue: .main)
        item.add(output)
        player.appliesMediaSelectionCriteriaAutomatically = false
        player.isMuted = true
        player.replaceCurrentItem(with: item)
        Task {
            if let group = try? await asset.loadMediaSelectionGroup(for: .legible) {
                for option in group.options {
                    TVLog.write("probe legible '\(option.displayName)' machineGenerated=\(option.hasMediaCharacteristic(.machineGenerated))")
                }
                if #available(tvOS 27.0, *) {
                    TVLog.write("probe selectable: \(item.selectableMediaSelectionOptions(in: group).map(\.displayName))")
                }
                if let option = group.options.first(where: { $0.hasMediaCharacteristic(.machineGenerated) }) {
                    item.select(option, in: group)
                    TVLog.write("probe selected '\(option.displayName)'")
                }
            } else {
                TVLog.write("probe: no legible group")
            }
            player.play()
            try? await Task.sleep(for: .seconds(seconds))
            TVLog.write(String(format: "probe done time=%.1f cues=%d", item.currentTime().seconds, cues))
        }
    }

    nonisolated func legibleOutput(_ output: AVPlayerItemLegibleOutput, didOutputAttributedStrings strings: [NSAttributedString],
                                   nativeSampleBuffers nativeSamples: [Any], forItemTime itemTime: CMTime) {
        let text = strings.map(\.string).joined(separator: " | ")
        MainActor.assumeIsolated {
            guard !text.isEmpty else { return }
            cues += 1
            TVLog.write(String(format: "probe CUE @%.2f: %@", itemTime.seconds, text))
        }
    }
}
