import Foundation

public enum FakeFirstRunState: String, Sendable {
    case noLibraries, scanning, failed, empty

    public static func from(_ arguments: [String]) -> Self? {
        guard let index = arguments.firstIndex(of: "-fakesFirstRun"), arguments.indices.contains(index + 1) else { return nil }
        return Self(rawValue: arguments[index + 1])
    }
}

/// How Home's first screen looks on the fakes, for screenshots and UI tests
/// (`-fakesHome pick|long|loading`): nothing in progress, so no Continue
/// watching (Apple TV opens on the first row there is); a title in progress
/// with a long name; or Home still on its way.
public enum FakeHomeShape: String, Sendable {
    case pick, long, loading

    public static func from(_ arguments: [String]) -> Self? {
        guard let index = arguments.firstIndex(of: "-fakesHome"), arguments.indices.contains(index + 1) else { return nil }
        return Self(rawValue: arguments[index + 1])
    }
}
