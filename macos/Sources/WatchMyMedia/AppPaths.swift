import Foundation

/// Where the app keeps things. A server keeps its data in Application
/// Support/WatchMyMedia; a Mac that only converts never makes that folder,
/// and keeps the worker's own (its working files, control.json, its
/// detection) beside it, in Application Support/WatchMyMedia Worker. A
/// worker that starts before anyone logs in runs as a system service, with
/// its folder in /Library instead, owned by the user who chose it.
enum AppPaths {
    static var helpers: URL {
        Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers", isDirectory: true)
    }

    static var serverData: URL {
        applicationSupport.appendingPathComponent("WatchMyMedia", isDirectory: true)
    }

    static var workerData: URL {
        applicationSupport.appendingPathComponent("WatchMyMedia Worker", isDirectory: true)
    }

    /// macos/LaunchDaemons/media.watchmy.WatchMyMedia.worker.plist names
    /// these two as well.
    static let serviceWorkerData = URL(fileURLWithPath: "/Library/Application Support/WatchMyMedia Worker", isDirectory: true)
    static let serviceWorkerLog = URL(fileURLWithPath: "/Library/Logs/WatchMyMedia Worker.log")

    static var logs: URL {
        FileManager.default.urls(for: .libraryDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("Logs/WatchMyMedia", isDirectory: true)
    }

    private static var applicationSupport: URL {
        FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
    }
}

extension JSONDecoder {
    /// Decodes the server's and the worker's replies: Go writes RFC 3339
    /// dates with or without fractional seconds.
    static var watchMyMedia: JSONDecoder {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .custom { decoder in
            let s = try decoder.singleValueContainer().decode(String.self)
            let withFraction = ISO8601DateFormatter()
            withFraction.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
            if let d = withFraction.date(from: s) ?? ISO8601DateFormatter().date(from: s) {
                return d
            }
            throw DecodingError.dataCorrupted(.init(codingPath: decoder.codingPath, debugDescription: "not a date: \(s)"))
        }
        return decoder
    }
}
