import Foundation
import WMMModel

/// When a play's first picture came and how long it took. Noted for every
/// play, as two numbers, so the server's log can still be told when it asks
/// a little later.
struct FirstPicture: Equatable {
    /// When the play was asked for; nil when the first picture isn't timed.
    private var askedAt: Int?
    private(set) var at: Int?
    /// From asking for the play to its first picture; nil when that wasn't timed.
    private(set) var tookMs: Int?

    init(askedAt: Int) {
        self.askedAt = askedAt
    }

    /// A picture that was on already: there is no first one to time.
    init(onAt at: Int) {
        self.at = at
    }

    /// Somebody paused before it came, or had an error's message to read: how long it took is theirs.
    mutating func waitedForSomebody() {
        askedAt = nil
    }

    mutating func came(at now: Int) {
        guard at == nil else { return }
        at = now
        tookMs = askedAt.map { max(now - $0, 1) }
    }
}

/// What a player tells the server while an admin has detailed logging on:
/// six kinds of event (``PlayerLogEvent``), sent with the play's own reports.
/// One of these is made for a play when the answer to its report asks
/// (``heard(_:wanted:told:make:)``), and is let go when an answer doesn't.
/// Until then a controller holds none, so telling one
/// (`playerLog?.waiting()`) costs nothing.
///
/// Files, recordings and Live TV share it, on every device. It is what
/// web/src/lib/play/playerEvents.ts does for the web and the other TV app.
/// What the server says of a play comes from the reports' own counts
/// (``StreamMeasure``), not from these: they are detail for the log.
@MainActor
final class PlayerLog {
    /// How many the server reads of one report.
    static let reportEvents = 20
    /// Three reports' worth.
    static let heldEvents = 60
    /// Why a quality changed when the person changed it, and when the app went back.
    static let picked = "picked in the player"
    static let failedStream = "the new stream failed"
    /// A picture that stands still for less isn't told as a wait.
    private static let waitMs = 500
    /// Jumps this close together are one, as quick presses are; and one no longer than this goes nowhere.
    private static let jumpMs = 1_000
    /// A wait this soon after a jump is for where it went, unless the picture has moved since.
    private static let afterJumpMs = 10_000
    /// The picture is this far past where a jump went before it is said to move there.
    private static let movedMs = 100
    /// A first picture up to this old is still told when the server first asks: Live TV's heartbeats come 10 s apart.
    private static let freshMs = 15_000
    private static let codeLength = 100
    /// The player's words are sent up to here, cut between words: the server cleans them whole and keeps 200.
    private static let messageLength = 500

    /// What came of an error: the player tries again by itself, the app
    /// loads the stream again, or playback stopped.
    enum AfterError { case retried, reloaded, stopped }

    /// What one report took with it.
    struct Told {
        let events: [PlayerLogEvent]
        fileprivate let held: [Held]
    }

    /// An event waiting for a report. A class, as an error's ending may still
    /// be learnt while it waits, or while it is out and may come back.
    fileprivate final class Held {
        var at: Int
        var event: PlayerLogEvent

        init(at: Int, event: PlayerLogEvent) {
            self.at = at
            self.event = event
        }
    }

    private let clock: any PlaybackClock
    /// Where the picture is in the title; nil in a channel, which has no such place.
    private let position: @MainActor () -> Int?
    /// Whether an error message is up: no wait begins under one.
    private let failed: @MainActor () -> Bool
    private var held: [Held] = []
    /// The first picture came.
    private var showing: Bool
    /// Told that it plays, and of nothing else since.
    private var moving = false
    /// Told that somebody paused or that it came to the end, and of nothing else since: no wait begins there by itself.
    private(set) var resting = false
    private var wait: (since: Int, at: Int?, afterJump: Bool)?
    /// The last jump, until the picture moves where it went.
    private var jump: (at: Int, to: Int?)?
    /// Errors told that nobody is known to have got past, by code: each is told once and not for every try.
    private var tried: [String: Held] = [:]
    /// The one the app loads the stream again for.
    private var reloading: Held?
    /// The tracks playing, in the menus' words, once known.
    private var tracks: [PlayerLogEvent.Track: String] = [:]
    /// The next report brings events: cleared by one that got no answer.
    private var asked = true

    init(clock: any PlaybackClock, first: FirstPicture, position: @escaping @MainActor () -> Int? = { nil }, failed: @escaping @MainActor () -> Bool = { false }) {
        self.clock = clock
        self.position = position
        self.failed = failed
        showing = first.at != nil
        if let at = first.at, now - at < Self.freshMs { tellStart(first) }
    }

    private var now: Int { clock.elapsedMs }

    // MARK: - What the player does

    /// The play's first picture came.
    func started(_ first: FirstPicture) {
        guard !showing else { return }
        showing = true
        tellStart(first)
        moves(stood: true)
    }

    private func tellStart(_ first: FirstPicture) {
        guard let at = first.at, let tookMs = first.tookMs else { return }
        keep(PlayerLogEvent(.started, tookMs: tookMs), at: at)
    }

    /// The picture moves; again while it already does says nothing new.
    func playing() {
        guard showing, !moving, wait != nil || !leavingForJump else { return }
        moves(stood: wait != nil)
    }

    private func moves(stood: Bool) {
        moving = true
        resting = false
        endWait()
        // It stood still by itself and moves again: what was wrong here was got
        // past. After a jump or a pause only the stream loaded again is known to be.
        let proven = stood && jump == nil
        for error in tried.values where proven || error === reloading { error.event.recovered = true }
        tried = [:]
        reloading = nil
        jump = nil
    }

    /// A player goes on saying it plays for a moment after a jump, before it
    /// waits for where that went: the picture moves once it is past there.
    private var leavingForJump: Bool {
        guard let jump else { return false }
        let since = now - jump.at
        guard since < Self.afterJumpMs else { return false }
        guard let to = jump.to, let at = position() else { return since < Self.waitMs }
        return at <= to + Self.movedMs || at >= to + since + Self.jumpMs
    }

    /// The picture stands still, waiting for more; again while it already does is the same wait.
    func waiting() {
        moving = false
        resting = false
        guard showing, wait == nil, !failed() else { return }
        wait = (now, place(), jump.map { now - $0.at < Self.afterJumpMs } ?? false)
    }

    /// Somebody paused, or it came to the end: a wait is over.
    func paused() {
        moving = false
        resting = true
        endWait()
    }

    private func endWait() {
        guard let wait else { return }
        self.wait = nil
        let tookMs = now - wait.since
        guard tookMs >= Self.waitMs else { return }
        keep(PlayerLogEvent(.waited, tookMs: tookMs, positionMs: wait.at, afterJump: wait.afterJump ? true : nil))
    }

    /// To another place, by the person or the app; in a channel with neither, back to live.
    func jumped(from: Int? = nil, to: Int? = nil) {
        let before = held.last.flatMap { $0.event.kind == .jumped && now - $0.at < Self.jumpMs ? $0 : nil }
        if let from, let to {
            if let before {
                before.at = now
                before.event.toMs = to
            } else if abs(to - from) < Self.jumpMs {
                return
            } else {
                keep(PlayerLogEvent(.jumped, positionMs: from, toMs: to))
            }
        } else if before == nil {
            keep(PlayerLogEvent(.jumped))
        }
        moving = false
        // That is no getting past an error, and the same one where it went is another.
        tried = [:]
        jump = (now, to)
        // The picture still stands, now for where this one went.
        if wait?.afterJump == true { wait?.at = to }
    }

    /// Where the picture is, or where a jump went while the player still says
    /// where it left: for as long as it waits there, or for a moment after.
    private func place() -> Int? {
        if let wait, wait.afterJump { return wait.at }
        guard let at = position(), let jump, let to = jump.to else { return position() }
        let since = now - jump.at
        let landed = at > to - Self.jumpMs && at < to + since + Self.jumpMs
        return landed || since >= Self.afterJumpMs ? at : to
    }

    /// Between two qualities as the menus say them: nothing when either isn't known, or they are the same.
    func quality(from: String?, to: String?, why: String? = nil) {
        guard let from, let to, from != to else { return }
        keep(PlayerLogEvent(.quality, from: from, to: to, why: why))
    }

    /// The sound or the subtitles now, in the menus' words ("off" for no
    /// subtitles), or nil while they aren't known. A change is told, and not
    /// what the play began with.
    func track(_ track: PlayerLogEvent.Track, now words: String?) {
        guard let words, !words.isEmpty, let before = tracks.updateValue(words, forKey: track), before != words, showing else { return }
        keep(PlayerLogEvent(.track, to: words, track: track))
    }

    /// An error the player reported. Tried again, it is told without
    /// `recovered` and only once, until it is known to be got past (the
    /// picture stood still and moves).
    func error(_ fault: PlayerFault, _ then: AfterError) {
        let code = String(fault.code.prefix(Self.codeLength))
        let event = PlayerLogEvent(.error, positionMs: place(), code: code, message: fault.message.map(Self.cut))
        let before = tried[code]
        if then == .stopped {
            tried[code] = nil
            stopped(on: event, told: before)
            return
        }
        let error = before ?? keep(event)
        tried[code] = error
        if then == .reloaded {
            // The player's own tries leave the picture as it is; the app's take it away.
            reloading = error
            if !resting { waiting() }
        }
    }

    /// The app gave up and says so: a wait is over, and playback stopped on the error it was loading the stream again after.
    func gaveUp() {
        stopped(on: reloading?.event, told: reloading)
    }

    private func stopped(on event: PlayerLogEvent?, told: Held?) {
        paused()
        reloading = nil
        // Not sent yet as one tried again, it is told as this alone.
        if let told { held.removeAll { $0 === told } }
        guard var event else { return }
        event.recovered = false
        keep(event)
    }

    @discardableResult
    private func keep(_ event: PlayerLogEvent, at: Int? = nil) -> Held {
        let one = Held(at: at ?? now, event: event)
        // Full, the newest is left out: what came first says what caused the rest.
        if held.count < Self.heldEvents { held.append(one) }
        return one
    }

    private static func cut(_ words: String) -> String {
        guard words.count > messageLength else { return words }
        let start = words.prefix(messageLength + 1)
        return String(start.lastIndex(of: " ").map { start[..<$0] } ?? start.dropLast())
    }

    // MARK: - The reports

    /// What the next report takes, oldest first, as it is sent; none after
    /// one that got no answer. `last`: the play's last report, which ends a wait.
    func take(last: Bool = false) -> Told? {
        if last { endWait() }
        guard asked else { return nil }
        let now = now
        // A jump just made waits for the next report, as the next press may be part of it.
        let growing = !last && held.last.map { $0.event.kind == .jumped && now - $0.at < Self.jumpMs } == true
        let sent = Array(held.prefix(min(Self.reportEvents, held.count - (growing ? 1 : 0))))
        held.removeFirst(sent.count)
        return Told(events: sent.map {
            var event = $0.event
            event.agoMs = max(now - $0.at, 0)
            return event
        }, held: sent)
    }

    /// For the channel that directly follows this one, while the server
    /// asks: a new one, with nothing of this channel's.
    func next(first: FirstPicture) -> PlayerLog {
        let next = PlayerLog(clock: clock, first: first, position: position, failed: failed)
        next.asked = asked
        return next
    }

    /// What a player tells after a report's answer: `log` as it was, one from
    /// `make` when the server has just asked, or none when it doesn't want it.
    ///
    /// With no answer (`wanted` is nil) what the report took is held again,
    /// and the next report goes without events: a server that was put back to
    /// a version that refuses them then answers it, and asks no more.
    static func heard(_ log: PlayerLog?, wanted: Bool?, told: Told?, make: () -> PlayerLog) -> PlayerLog? {
        guard let wanted else {
            if let log, let told { log.held = Array((told.held + log.held).sorted { $0.at < $1.at }.prefix(heldEvents)) }
            log?.asked = false
            return log
        }
        guard wanted else { return nil }
        let log = log ?? make()
        log.asked = true
        return log
    }
}
