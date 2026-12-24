/// One thing a player saw, for the server's log. The server asks for these
/// in its answers to a play's reports while an admin has detailed logging
/// on, and the next reports bring them; nobody else hears of them. They say
/// nothing about the device. What isn't known stays nil and isn't sent.
public struct PlayerLogEvent: Hashable, Sendable {
    public enum Kind: String, Hashable, Sendable { case started, waited, jumped, quality, error, track }
    public enum Track: String, Hashable, Sendable { case sound, subtitles }

    public var kind: Kind
    /// How long before its report was sent it happened.
    public var agoMs: Int
    /// To the first picture, or how long the picture stood still.
    public var tookMs: Int?
    /// Where in the title; nil in a channel, which has no such place.
    public var positionMs: Int?
    public var toMs: Int?
    /// Two qualities, or the track now, as the menus say them.
    public var from: String?
    public var to: String?
    public var why: String?
    /// An error in the player's own code and words.
    public var code: String?
    public var message: String?
    /// Whether playback got past the error; nil while that isn't known.
    public var recovered: Bool?
    public var afterJump: Bool?
    public var track: Track?

    public init(_ kind: Kind, agoMs: Int = 0, tookMs: Int? = nil, positionMs: Int? = nil, toMs: Int? = nil, from: String? = nil, to: String? = nil, why: String? = nil,
                code: String? = nil, message: String? = nil, recovered: Bool? = nil, afterJump: Bool? = nil, track: Track? = nil) {
        self.kind = kind; self.agoMs = agoMs; self.tookMs = tookMs; self.positionMs = positionMs; self.toMs = toMs
        self.from = from; self.to = to; self.why = why; self.code = code; self.message = message
        self.recovered = recovered; self.afterJump = afterJump; self.track = track
    }
}
