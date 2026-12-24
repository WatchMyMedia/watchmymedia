import Foundation
import os
import WMMModel

private let log = Logger(subsystem: "media.watchmy.client", category: "Playback")

// The reports a file play sends the server: heartbeats, the stops and the
// session ends, in order through one queue that outlives `release()`, and
// what the server's replies change.

extension RealPlaybackController {
    enum Outgoing {
        case report(ProgressReport, of: Viewing)
        case endSession(String)
    }

    func heartbeat(_ v: Viewing, _ status: PlayerStatus, _ pos: Int, _ buffered: Int, force: Bool) {
        let s = playState(for: status)
        guard force || heartbeatDue(s, lastReported: v.lastReported, sinceLastBeatMs: clock.elapsedMs - v.lastBeatAt, auto: asked == .auto, seeked: v.seekLanded) else { return }
        report(v, s, pos, buffered)
    }

    /// Queues a heartbeat; false when none may be sent.
    @discardableResult
    func report(_ v: Viewing, _ playState: PlayState, _ pos: Int, _ buffered: Int) -> Bool {
        guard let d = v.decision, let playID = v.playID, !v.stopped, !v.adminStopped else { return false }
        // After "closed", nothing but the final "stopped" until the app is back.
        if backgrounded && playState != .closed && playState != .stopped { return false }
        v.lastReported = playState
        v.lastBeatAt = clock.elapsedMs
        v.seekLanded = false
        // The play's last: a wait ends here, and not once the reports before this one are through.
        if playState == .closed || playState == .stopped { v.playerLog?.paused() }
        let position = v.finished ? duration(v, d) : pos
        let now = clock.elapsedMs
        let transfer = media?.transfer
        send(.report(ProgressReport(
            fileID: v.request.fileID, positionMs: position, durationMs: duration(v, d), playID: playID, state: playState, bufferedMs: buffered,
            throughputBps: transfer?.bps ?? media?.throughputBps,
            throughputAgeMs: transfer?.ageMs,
            switchGeneration: playState == .playing ? v.switches.accepted : nil,
            switchFailedGeneration: v.switches.failed,
            stalls: v.measure.stalls, stallMs: v.measure.stallMs(at: now), startupMs: v.measure.takeStartup(), recordingID: v.request.recordingID
        ), of: v))
        return true
    }

    /// Queues `message`. The pump holds the controller until the queue is
    /// empty, so the last reports go out after release.
    func send(_ message: Outgoing) {
        reports.submit(message)
    }

    /// Adds `message` to the queue. While the server can't be reached each
    /// report waits for its time-out (`behindDelivery`: one is out), so a
    /// progress report replaces the one of the same viewing still waiting:
    /// only the newest position is worth sending.
    /// Stops, "closed", session ends and reports that acknowledge or
    /// refuse a quality switch are never dropped, and the rest keep their
    /// order. A dropped report's startup time goes with its replacement.
    static func enqueue(_ message: Outgoing, into outbox: inout [Outgoing], behindDelivery: Bool = true) {
        guard behindDelivery, case .report(var new, let viewing) = message, new.isProgress else {
            outbox.append(message)
            return
        }
        outbox.removeAll { queued in
            guard case let .report(old, of) = queued, of === viewing, old.isProgress,
                  old.switchGeneration == nil || old.switchGeneration == new.switchGeneration,
                  old.switchFailedGeneration == nil || old.switchFailedGeneration == new.switchFailedGeneration
            else { return false }
            if new.startupMs == nil { new.startupMs = old.startupMs }
            return true
        }
        outbox.append(.report(new, of: viewing))
    }

    func deliver(_ message: Outgoing) async {
        switch message {
        case .report(var report, let v):
            // Taken as it is sent: a newer report may have replaced the one
            // that was due, and one that waited its turn says how long ago it all was.
            let told = v.playerLog?.take(last: !report.isProgress)
            report.events = told?.events
            let reply = await attempt("send a heartbeat", { [report] in try await gateway.reportProgress(report) })
            hear(v, reply, told)
            if let reply { onReply(v, report, reply) }
        case let .endSession(id):
            _ = await attempt("stop the session") { try await gateway.stopSession(id) }
        }
    }

    /// Whether the server's log wants what the player sees, by its answer to
    /// a report; nil for none. A play that has stopped listens too: its last
    /// report may still wait behind this one.
    func hear(_ v: Viewing, _ reply: ProgressReply?, _ told: PlayerLog.Told?) {
        let listened = v.playerLog != nil
        v.playerLog = PlayerLog.heard(v.playerLog, wanted: reply?.wantsEvents, told: told) {
            let log = PlayerLog(clock: clock, first: v.first, position: { [weak self, weak v] in v.flatMap { self?.position($0) } }, failed: { [weak v] in v?.error != nil })
            tellTracks(log, state)
            return log
        }
        guard (v.playerLog != nil) != listened, viewing === v, !v.stopped else { return }
        guard v.playerLog != nil else { media?.onRetries(nil); return }
        media?.onRetries { [weak self, weak v] fault in
            guard let self, let v, active() === v, v.error == nil else { return }
            v.playerLog?.error(fault, .retried)
        }
    }

    func onReply(_ v: Viewing, _ report: ProgressReport, _ reply: ProgressReply) {
        guard viewing === v else { return }
        if v.switches.acknowledge(accepted: report.switchGeneration) {
            if let pending = v.pendingSwitch, let current = v.decision { endReplacedSession(pending.previous, current) }
            v.pendingSwitch = nil
            if let message = v.stepMessage { showNote(v, message) }
            v.stepMessage = nil
            refresh(0)
        }
        v.switches.acknowledge(failed: report.switchFailedGeneration)
        if reply.completed { v.watched = true }
        guard !v.stopped else { return }
        // The play had ended (timed out, server restarted): the server carries on with a new one.
        if let id = reply.newPlayID { v.playID = id }
        if let message = reply.stopMessage {
            adminStop(v, message)
        } else if let step = reply.lowerTo {
            changeStep(v, to: step, reply: reply)
        }
    }

    /// Tells the server's log how the picture is and which tracks play, as `s` is about to follow ``state``.
    func tell(_ log: PlayerLog, _ s: PlayerState, wantsPlay: Bool) {
        switch s.status {
        case .playing: log.playing()
        case .paused, .ended: log.paused()
        // Somebody paused while the stream loads.
        case .buffering where !wantsPlay: log.paused()
        // Only as it begins, or as they play again: one from before the log asked isn't told.
        case .buffering where state.status != .buffering || log.resting: log.waiting()
        default: break
        }
        tellTracks(log, s)
    }

    func tellTracks(_ log: PlayerLog, _ s: PlayerState) {
        log.track(.sound, now: s.audio.first { $0.index == s.selectedAudio }?.label)
        // A track just downloaded has its words once the next stream lists it.
        log.track(.subtitles, now: s.selectedSubtitle.map { id in
            s.subtitles.first { $0.id == id }.map { [$0.label, $0.format].compactMap { $0 }.joined(separator: " · ") } ?? ""
        } ?? "off")
    }

    /// Ends `d`'s server session unless the viewing plays it, or keeps it to go back to.
    func endUnused(_ d: PlaybackDecision, of v: Viewing) {
        guard let id = d.sessionID, id != v.decision?.sessionID, id != v.pendingSwitch?.previous.sessionID else { return }
        send(.endSession(id))
    }

    func endReplacedSession(_ old: PlaybackDecision, _ new: PlaybackDecision) {
        guard let id = old.sessionID, id != new.sessionID else { return }
        send(.endSession(id))
    }
}

private extension ProgressReport {
    /// Where the play is, which a newer report of the same viewing says better.
    var isProgress: Bool { state == .playing || state == .paused || state == .buffering }
}
