import Foundation
import Network
import XCTest
@testable import WatchMyMedia

/// Setup's pages for every state and fault the program reports.
final class SetupTests: XCTestCase {
    private func status(_ state: WorkerStatus.State, error: WorkerStatus.Fault? = nil, code: String? = nil,
                        expires: Date? = nil, server: String = "3.3.0", update: String? = nil) -> WorkerStatus {
        WorkerStatus(rev: 1, state: state,
            server: WorkerStatus.Server(id: "srv", name: "Robin's server", address: "http://192.0.2.10:27587", version: server),
            code: code, expiresAt: expires, plays: 0, maxPlays: 0, measuredPlays: 7, paused: state == .paused,
            name: "Robin's Mac mini", encoder: "h264_videotoolbox", gpu: nil, error: error,
            update: update.map { WorkerStatus.Update(version: $0) })
    }

    private let joining = SetupContext(step: .joining, appVersion: "3.3.0")

    func testEveryStateHasAPage() {
        let expected: [WorkerStatus.State: SetupPage] = [
            .finding: .asking,
            .asking: .asking,
            .waiting: .approve(code: "4F7K"),
            .turnedAway: .fault(.turnedAway),
            .testing: .testing,
            .joined: .ready,
            .paused: .ready,
            .needsUpdate: .fault(.serverBehind(server: "3.2.3", mac: "3.3.0")),
            .unreachable: .fault(.noAnswer),
            .removed: .fault(.removed),
            .stopping: .asking,
            .unknown: .asking,
        ]
        for state in WorkerStatus.State.allCases {
            let server = state == .needsUpdate ? "3.2.3" : "3.3.0"
            XCTAssertEqual(joining.page(for: status(state, code: "4F7K", server: server)), expected[state], "\(state)")
        }
    }

    func testEveryFaultHasAPage() {
        let expected: [WorkerStatus.Fault: SetupPage] = [
            .notLocal: .fault(.notLocal),
            .noAnswer: .fault(.noAnswer),
            .busy: .fault(.busy),
            .version: .fault(.serverBehind(server: "3.2.3", mac: "3.3.0")),
            .noGPU: .fault(.noGPU),
            // Nobody approved it in time: Ask Again gets a new code.
            .expired: .fault(.expired),
            .serverChanged: .fault(.serverChanged),
            .duplicate: .fault(.duplicate),
            .proxied: .fault(.proxied),
            // Said after Leave, on the page that chooses the next server.
            .leftOffline: .asking,
            // A fault from a newer program than this app falls back to the state.
            .unknown: .asking,
        ]
        for fault in WorkerStatus.Fault.allCases {
            XCTAssertEqual(joining.page(for: status(.asking, error: fault, server: "3.2.3")), expected[fault], "\(fault)")
        }
    }

    func testServerAheadUpdatesThisMacInsteadOfAFault() {
        XCTAssertEqual(joining.page(for: status(.needsUpdate, server: "3.3.1", update: "3.3.1")), .updating(version: "3.3.1"))
        XCTAssertEqual(joining.page(for: status(.asking, error: .version, server: "3.4.0", update: "3.4.0")), .updating(version: "3.4.0"))
    }

    func testBeforeTheProgramAnswers() {
        XCTAssertEqual(joining.page(for: nil), .asking)
        XCTAssertEqual(joining.page(for: status(.waiting, code: nil)), .asking)
    }

    func testFirstQuestionsComeBeforeTheStatus() {
        XCTAssertEqual(SetupContext(step: .role).page(for: status(.joined)), .role)
        XCTAssertEqual(SetupContext(step: .chooseServer).page(for: status(.joined)), .chooseServer)
        XCTAssertEqual(SetupContext(step: .chooseServer, localNetworkDenied: true).page(for: nil), .fault(.localNetwork))
    }

    /// The sheet closes on approval, from here or the server's page, and
    /// not on a testing that isn't one.
    func testTheSheetClosesOnApproval() {
        XCTAssertTrue(SetupModel.approvalIsOver(from: .waiting, to: .testing))
        XCTAssertTrue(SetupModel.approvalIsOver(from: .waiting, to: .joined))
        XCTAssertTrue(SetupModel.approvalIsOver(from: .testing, to: .joined))
        XCTAssertTrue(SetupModel.approvalIsOver(from: nil, to: .paused))
        XCTAssertFalse(SetupModel.approvalIsOver(from: .asking, to: .testing))
        XCTAssertFalse(SetupModel.approvalIsOver(from: nil, to: .testing))
        XCTAssertFalse(SetupModel.approvalIsOver(from: .waiting, to: .waiting))
        XCTAssertFalse(SetupModel.approvalIsOver(from: .waiting, to: .turnedAway))
    }

    func testCodeRunsOutAfterTenMinutes() {
        var context = joining
        context.now = Date()
        XCTAssertEqual(context.page(for: status(.waiting, code: "4F7K", expires: context.now.addingTimeInterval(-1))), .fault(.expired))
        XCTAssertEqual(context.page(for: status(.waiting, code: "4F7K", expires: context.now.addingTimeInterval(60))), .approve(code: "4F7K"))
    }

    func testStepDots() {
        XCTAssertNil(SetupPage.role.step)
        XCTAssertEqual(SetupPage.chooseServer.step, 1)
        XCTAssertEqual(SetupPage.approve(code: "4F7K").step, 2)
        XCTAssertEqual(SetupPage.fault(.noAnswer).step, 2)
        XCTAssertEqual(SetupPage.ready.step, 3)
    }

    func testApprovalPageAddress() {
        let url = SetupModel.approvalURL(server: URL(string: "http://192.0.2.10:27587")!, code: "4F7K")
        XCTAssertEqual(url?.absoluteString, "http://192.0.2.10:27587/settings/transcoding/approve?code=4F7K")
    }

    func testApprovalPageEndsTheSheet() {
        XCTAssertEqual(ApprovalSheet.result(from: URL(string: "watchmymedia-worker://approved")!), .approved)
        // Not Now: the request still waits on the server.
        XCTAssertEqual(ApprovalSheet.result(from: URL(string: "watchmymedia-worker://closed")!), .closed)
        XCTAssertEqual(ApprovalSheet.result(from: URL(string: "https://approved")!), .closed)
    }

    func testEveryFaultIsWordedWithAFix() {
        let faults: [SetupFault] = [.localNetwork, .noAnswer, .notLocal, .turnedAway, .expired,
                                    .serverBehind(server: "3.2.3", mac: "3.3.0"), .busy, .noGPU, .removed,
                                    .serverChanged, .duplicate, .proxied, .leftOffline]
        for fault in faults {
            let words = FaultCard.words(fault, server: "Robin's server", code: "4F7K")
            XCTAssertFalse(words.fixes.isEmpty, "\(fault)")
            XCTAssertTrue(words.text.hasSuffix("."), "\(fault)")
        }
        XCTAssertEqual(FaultCard.words(.expired, server: "Robin's server", code: "4F7K").text,
            "Code 4F7K ran out after 10 minutes. Ask again for a new one, and approve it on Robin's server.")
        XCTAssertEqual(FaultCard.words(.noGPU, server: "Robin's server", code: nil).fixes.map(\.fix), [.openServer, .retest],
                       "the server holds it until an admin allows the processor")
        XCTAssertEqual(FaultCard.words(.serverChanged, server: "Robin's server", code: nil).fixes.first?.fix, .askAgain)
        XCTAssertEqual(FaultCard.words(.proxied, server: "Robin's server", code: nil).fixes.map(\.fix), [.chooseAnother])
        XCTAssertEqual(FaultCard.words(.leftOffline, server: "Robin's server", code: nil).text,
            "This Mac forgot its key, but Robin's server didn't answer. Remove this Mac on Robin's server's Transcoding page, so it no longer lists it.")
        XCTAssertEqual(FaultCard.words(.localNetwork, server: "Robin's server", code: nil).fixes.first?.fix, .openPrivacy)
    }
}

/// Picking servers by version, and installing a worker's update.
final class VersionTests: XCTestCase {
    func testCompare() {
        XCTAssertEqual(Versions.compare("v3.2.3", "3.3.0"), -1)
        XCTAssertEqual(Versions.compare("3.3.0", "3.3"), 0)
        XCTAssertEqual(Versions.compare("3.10.0", "3.9.9"), 1)
        XCTAssertEqual(Versions.compare("3.3.0-beta.1", "3.3.0"), 0)
        XCTAssertNil(Versions.compare("dev", "3.3.0"))
    }

    func testOnlyAServerBehindCantBePicked() {
        XCTAssertTrue(Versions.serverIsBehind("3.2.3", app: "3.3.0"))
        XCTAssertFalse(Versions.serverIsBehind("3.3.0", app: "3.3.0"))
        XCTAssertFalse(Versions.serverIsBehind("3.3.1", app: "3.3.0"))
        // A development build can't tell, and picks anything.
        XCTAssertFalse(Versions.serverIsBehind("3.2.3", app: "dev"))
    }

    func testAWorkerInstallsOnlyItsServersRelease() {
        XCTAssertTrue(UpdatePolicy.workerInstalls("3.3.1", serverVersion: "v3.3.1", automatic: true))
        XCTAssertFalse(UpdatePolicy.workerInstalls("3.3.2", serverVersion: "3.3.1", automatic: true))
        XCTAssertFalse(UpdatePolicy.workerInstalls("3.3.1", serverVersion: "3.3.1", automatic: false))
        XCTAssertFalse(UpdatePolicy.workerInstalls("3.3.1", serverVersion: nil, automatic: true))
    }

    /// From an appcast newest first: the server's release, not the newest.
    func testAWorkerPicksItsServersReleaseFromTheAppcast() {
        let offered = ["3.4.0", "3.3.2", "3.3.1", "3.3.0"]
        XCTAssertEqual(UpdatePolicy.release(among: offered, serverVersion: "3.3.1", automatic: true, app: "3.3.0"), 2)
        XCTAssertNil(UpdatePolicy.release(among: offered, serverVersion: "3.3.1", automatic: false, app: "3.3.0"))
        XCTAssertNil(UpdatePolicy.release(among: offered, serverVersion: "3.5.0", automatic: true, app: "3.3.0"))
        // Never back to an older release, nor the one it runs.
        XCTAssertNil(UpdatePolicy.release(among: offered, serverVersion: "3.3.0", automatic: true, app: "3.3.0"))
        XCTAssertNil(UpdatePolicy.release(among: offered, serverVersion: "3.3.0", automatic: true, app: "3.3.1"))
        XCTAssertNil(UpdatePolicy.release(among: offered, serverVersion: nil, automatic: true, app: "3.3.0"))
    }

    /// Converting keeps it awake on battery too; idle, only on power with
    /// Keep awake on.
    func testWhenTheMacStaysAwake() {
        XCTAssertTrue(WorkerController.staysAwake(running: true, converting: 1, keepAwake: false, onPower: false))
        XCTAssertTrue(WorkerController.staysAwake(running: true, converting: 0, keepAwake: true, onPower: true))
        XCTAssertFalse(WorkerController.staysAwake(running: true, converting: 0, keepAwake: true, onPower: false))
        XCTAssertFalse(WorkerController.staysAwake(running: true, converting: 0, keepAwake: false, onPower: true))
        XCTAssertFalse(WorkerController.staysAwake(running: false, converting: 0, keepAwake: true, onPower: true))
    }

    func testWorkerNames() {
        XCTAssertEqual(WorkerController.workerName("Robin's Mac mini"), "Robin's Mac mini")
        XCTAssertEqual(WorkerController.workerName("a/b\\c"), "a-b-c")
        XCTAssertEqual(WorkerController.workerName(String(repeating: "x", count: 80)).count, 64)
        XCTAssertEqual(WorkerController.workerName("add"), "Mac")
        XCTAssertEqual(WorkerController.workerName("  "), "Mac")
    }

    func testChosenServerFollowsByIdOrAddress() {
        let server = WorkerStatus.Server(id: "srv", name: "Robin's server", address: "http://192.0.2.10:27587", version: "3.3.0")
        XCTAssertTrue(ChosenServer(id: "srv", name: "x", address: nil).matches(server))
        XCTAssertFalse(ChosenServer(id: "other", name: "x", address: "http://192.0.2.10:27587").matches(server))
        XCTAssertTrue(ChosenServer(id: nil, name: "x", address: "192.0.2.10").matches(server))
        XCTAssertTrue(ChosenServer(id: nil, name: "x", address: "http://192.0.2.10:27587").matches(server))
        XCTAssertFalse(ChosenServer(id: nil, name: "x", address: "192.0.2.10:9999").matches(server))
        // A server named by its address hasn't said its id yet.
        let typed = WorkerStatus.Server(id: nil, name: nil, address: "http://192.0.2.10:27587", version: nil)
        XCTAssertTrue(ChosenServer(id: "srv", name: "x", address: "http://192.0.2.10:27587").matches(typed))
    }

    /// Two servers announcing one id (a copied database) are both listed.
    func testAnnouncementsWithOneIdAreListedApart() throws {
        let a = try XCTUnwrap(ServerBrowser.server(name: "Robin's Server", host: .ipv4(.loopback), port: 27587, txt: ["id": "srv"]))
        let b = try XCTUnwrap(ServerBrowser.server(name: "Robin's Server (2)", host: .ipv4(.loopback), port: 27600, txt: ["id": "srv"]))
        XCTAssertNotEqual(a.id, b.id)
        XCTAssertEqual(a.chosen.id, "srv")
        XCTAssertEqual(b.shownAddress, "127.0.0.1:27600")
    }
}

/// What the menu says in each state.
final class WorkerSummaryTests: XCTestCase {
    private func summary(_ state: WorkerStatus.State, plays: Int = 0, installing: String? = nil, update: String? = nil,
                         error: WorkerStatus.Fault? = nil) -> WorkerSummary {
        let status = WorkerStatus(rev: 1, state: state,
            server: WorkerStatus.Server(id: "srv", name: "Robin's server", address: "http://192.0.2.10:27587", version: "3.3.0"),
            code: "4F7K", expiresAt: nil, plays: plays, maxPlays: 0, measuredPlays: 7, paused: state == .paused,
            name: "Robin's Mac mini", encoder: "h264_videotoolbox", gpu: nil, error: error,
            update: update.map { WorkerStatus.Update(version: $0) })
        return WorkerSummary.of(status, server: "Robin's server", running: true, installing: installing, lastReached: nil, setUp: true)
    }

    func testMenuErrors() {
        XCTAssertEqual(summary(.testing, error: .noGPU), WorkerSummary(mark: .busy, title: "Waiting for an admin to allow its processor",
            detail: "On Robin's server's page", action: nil))
        XCTAssertEqual(summary(.removed, error: .serverChanged).title, "Robin's server doesn't know this Mac any more")
        XCTAssertEqual(summary(.unreachable, error: .duplicate).mark, .problem)
        XCTAssertEqual(summary(.unreachable, error: .proxied).detail, "Choose its own address in Settings")
        XCTAssertEqual(summary(.joined, plays: 1, error: .expired).title, "Converting 1 play", "the rest go by the state")
    }

    func testMenuStates() {
        XCTAssertEqual(summary(.joined, plays: 2), WorkerSummary(mark: .ok, title: "Converting 2 plays",
            detail: "For Robin's server · up to 7 at once", action: .pause))
        XCTAssertEqual(summary(.paused), WorkerSummary(mark: .idle, title: "Paused",
            detail: "Robin's server sends it no new plays", action: .resume))
        XCTAssertEqual(summary(.joined, installing: "3.3.1"), WorkerSummary(mark: .busy, title: "Updating to 3.3.1",
            detail: "Back in about a minute", action: .pauseUnavailable))
        XCTAssertEqual(summary(.unreachable).title, "Can't reach Robin's server")
        XCTAssertEqual(summary(.unreachable).action, .tryNow)
    }
}
