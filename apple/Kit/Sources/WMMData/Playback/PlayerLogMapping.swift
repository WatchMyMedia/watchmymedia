import WMMAPI
import WMMModel

// What a player tells the server's log, on the three routes a play reports
// to: a file's, a recording's and a channel's.

extension Components.Schemas.PlayerEvent {
    init(_ event: PlayerLogEvent) {
        func whole(_ ms: Int?) -> Int64? { ms.map { Int64(max($0, 0)) } }
        let kind: KindPayload = switch event.kind {
        case .started: .started
        case .waited: .waited
        case .jumped: .jumped
        case .quality: .quality
        case .error: .error
        case .track: .track
        }
        self.init(
            afterJump: event.afterJump, agoMs: whole(event.agoMs), code: event.code, from: event.from, kind: kind,
            message: event.message, positionMs: whole(event.positionMs), recovered: event.recovered, to: event.to, toMs: whole(event.toMs), tookMs: whole(event.tookMs),
            track: event.track.map { $0 == .sound ? .sound : .subtitles }, why: event.why
        )
    }
}

extension PlaybackMapping {
    /// Whether an answer's `wants` asks for the player's events. Words this app doesn't know are left alone.
    static func wantsEvents(_ wants: [String]?) -> Bool { wants?.contains("events") == true }
}
