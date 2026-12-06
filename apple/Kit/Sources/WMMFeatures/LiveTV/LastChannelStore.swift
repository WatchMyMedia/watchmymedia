import Foundation
import WMMModel

/// The channels watched last, kept on the device for each server and person,
/// so Last channel is there after leaving the player and coming back.
/// Only channel ids are kept: the channel list names them.
@MainActor
public final class LastChannelStore {
    private let defaults: UserDefaults
    private let key: String
    /// Newest first, without repeats.
    public private(set) var recent: [String]
    /// How many it keeps: enough to skip the channel playing.
    static let kept = 3

    /// `scope` names the server and the person ("serverID/personID").
    public init(defaults: UserDefaults = .standard, scope: String) {
        self.defaults = defaults
        key = "live.lastChannels.\(scope)"
        recent = defaults.stringArray(forKey: key) ?? []
    }

    /// For the server in use and the person signed in.
    public convenience init(services: AppServices, defaults: UserDefaults = .standard) {
        let person = services.auth.user.map { String($0.id) } ?? ""
        self.init(defaults: defaults, scope: "\(services.servers.current?.server.id ?? "")/\(person)")
    }

    /// Kept in memory only, for previews and tests.
    public static func inMemory() -> LastChannelStore {
        LastChannelStore(defaults: UserDefaults(suiteName: "live.lastChannels.\(UUID().uuidString)") ?? .standard, scope: "memory")
    }

    /// Channels seen since launch, for one the list doesn't have yet.
    private var seen: [String: LiveChannel] = [:]

    /// `channel` was tuned: it goes first.
    public func watched(_ channel: LiveChannel) {
        seen[channel.id] = channel
        recent = Array(([channel.id] + recent.filter { $0 != channel.id }).prefix(Self.kept))
        defaults.set(recent, forKey: key)
    }

    /// The channel watched before `playing`, as `channels` has it now (or as
    /// it was seen); nil when there is none.
    public func last(playing: String?, in channels: [LiveChannel]) -> LiveChannel? {
        guard let id = recent.first(where: { $0 != playing }) else { return nil }
        return channels.first { $0.id == id } ?? seen[id]
    }
}
