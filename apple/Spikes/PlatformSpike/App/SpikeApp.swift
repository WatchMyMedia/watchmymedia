import ActivityKit
import SwiftUI
import UIKit

/// Launch arguments drive each experiment, since nothing can tap a simulator
/// from a script:
///   -record <start in s> <length in s>   start (0) or schedule a recording's Live Activity
///   -probe <url> <seconds>               list legible options, select a generated one, read its cues
///   -downloadURL <url>                   what the Download buttons fetch
///   -download / -downloadContinued       start the download at launch, without / with a continued-processing task
/// Every launch first ends recordings whose end has passed, as the app would on its next run.
@main
struct SpikeApp: App {
    @UIApplicationDelegateAdaptor private var delegate: AppDelegate
    var body: some Scene {
        WindowGroup { ContentView() }
    }
}

final class AppDelegate: NSObject, UIApplicationDelegate {
    func application(_ application: UIApplication, didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        Log.write("launched; args=\(ProcessInfo.processInfo.arguments.dropFirst().filter { !$0.hasPrefix("http") })")
        Task { @MainActor in await Experiments.shared.start() }
        return true
    }

    func application(_ application: UIApplication, handleEventsForBackgroundURLSession identifier: String, completionHandler: @escaping () -> Void) {
        Log.write("handleEventsForBackgroundURLSession \(identifier)")
        Downloads.shared.backgroundCompletion = completionHandler
        Downloads.shared.reconnect(identifier: identifier)
    }
}

@MainActor
final class Experiments {
    static let shared = Experiments()
    let args = ProcessInfo.processInfo.arguments

    func value(after flag: String, offset: Int = 1) -> String? {
        guard let i = args.firstIndex(of: flag), args.indices.contains(i + offset) else { return nil }
        return args[i + offset]
    }

    func start() async {
        await Recordings.endFinished()
        Recordings.list()
        if let start = value(after: "-record").flatMap(Double.init), let length = value(after: "-record", offset: 2).flatMap(Double.init) {
            Recordings.start(in: start, length: length)
        }
        if let url = value(after: "-probe").flatMap(URL.init(string:)) {
            LegibleProbe.shared.run(url: url, seconds: value(after: "-probe", offset: 2).flatMap(Double.init) ?? 60)
        }
        if args.contains("-download") { Downloads.shared.start(continued: false) }
        if args.contains("-downloadContinued") { Downloads.shared.start(continued: true) }
    }
}

struct ContentView: View {
    @State private var log = Log.tail()
    var body: some View {
        NavigationStack {
            List {
                Section("Recording") {
                    Button("Record now, 3 min") { Recordings.start(in: 0, length: 180) }
                    Button("Schedule in 1 min, 3 min long") { Recordings.start(in: 60, length: 180) }
                    Button("End finished recordings") { Task { await Recordings.endFinished() } }
                }
                Section("Download") {
                    Button("Download") { Downloads.shared.start(continued: false) }
                        .accessibilityIdentifier("download")
                    Button("Download with continued processing") { Downloads.shared.start(continued: true) }
                        .accessibilityIdentifier("downloadContinued")
                }
                Section("Log") {
                    Text(log).font(.caption2.monospaced())
                }
            }
            .navigationTitle("WMM Spike")
            .refreshable { log = Log.tail() }
            .task {
                while !Task.isCancelled {
                    try? await Task.sleep(for: .seconds(1))
                    log = Log.tail()
                }
            }
        }
    }
}

/// Lines to stdout (simctl launch --console-pty) and to Documents/spike.log,
/// which outlives the app's suspension and is read with simctl get_app_container.
enum Log {
    static let formatter: DateFormatter = {
        let f = DateFormatter()
        f.dateFormat = "HH:mm:ss.SSS"
        return f
    }()
    static let url = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0].appendingPathComponent("spike.log")
    static let lock = NSLock()

    static func write(_ message: String) {
        let state: String
        if Thread.isMainThread {
            state = MainActor.assumeIsolated {
                switch UIApplication.shared.applicationState {
                case .active: "active"
                case .inactive: "inactive"
                case .background: "background"
                @unknown default: "?"
                }
            }
        } else {
            state = "-"
        }
        let line = "\(formatter.string(from: Date())) [\(state)] \(message)\n"
        print(line, terminator: "")
        lock.lock(); defer { lock.unlock() }
        if let h = try? FileHandle(forWritingTo: url) {
            h.seekToEndOfFile(); h.write(Data(line.utf8)); try? h.close()
        } else {
            try? Data(line.utf8).write(to: url)
        }
    }

    static func tail() -> String {
        let text = (try? String(contentsOf: url, encoding: .utf8)) ?? ""
        return text.split(separator: "\n").suffix(25).joined(separator: "\n")
    }
}
