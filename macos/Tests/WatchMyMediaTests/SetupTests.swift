import Foundation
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
            .turnedAway: .fault(.notApproved),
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
            .expired: .fault(.notApproved),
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

    func testApprovalSheetOutcomes() {
        let waiting = status(.waiting, code: "4F7K", expires: Date().addingTimeInterval(600))
        var context = joining
        context.signInClosed = true
        XCTAssertEqual(context.page(for: waiting), .fault(.notApproved))
        context.signInClosed = false
        context.notAdmin = .some("Sam")
        XCTAssertEqual(context.page(for: waiting), .fault(.notAdmin(name: "Sam")))
        context.notAdmin = .some(nil)
        XCTAssertEqual(context.page(for: waiting), .fault(.notAdmin(name: nil)))
        // Approved on the server's page all the same: the window moves on.
        XCTAssertEqual(context.page(for: status(.testing)), .testing)
    }

    func testCodeRunsOutAfterTenMinutes() {
        var context = joining
        context.now = Date()
        XCTAssertEqual(context.page(for: status(.waiting, code: "4F7K", expires: context.now.addingTimeInterval(-1))), .fault(.notApproved))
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

    func testApprovalPageMayEndTheSheet() {
        XCTAssertEqual(ApprovalSheet.result(from: URL(string: "watchmymedia-worker://approve?result=approved")!), .approved)
        XCTAssertEqual(ApprovalSheet.result(from: URL(string: "watchmymedia-worker://approve?result=not_admin&name=Sam")!), .notAdmin("Sam"))
        XCTAssertEqual(ApprovalSheet.result(from: URL(string: "watchmymedia-worker://approve?result=not_admin")!), .notAdmin(nil))
        XCTAssertEqual(ApprovalSheet.result(from: URL(string: "watchmymedia-worker://approve")!), .closed)
    }

    func testEveryFaultIsWordedWithAFix() {
        let faults: [SetupFault] = [.localNetwork, .noAnswer, .notLocal, .notApproved, .notAdmin(name: "Sam"),
                                    .serverBehind(server: "3.2.3", mac: "3.3.0"), .busy, .noGPU, .removed]
        for fault in faults {
            let words = FaultCard.words(fault, server: "Robin's server", code: "4F7K")
            XCTAssertFalse(words.fixes.isEmpty, "\(fault)")
            XCTAssertTrue(words.text.hasSuffix("."), "\(fault)")
        }
        XCTAssertEqual(FaultCard.words(.notAdmin(name: "Sam"), server: "Robin's server", code: "4F7K").text,
            "You signed in as Sam, who isn't an admin of Robin's server. Sign in as an admin, or ask one to approve code 4F7K on the server. This Mac keeps waiting.")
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
    }
}

/// What the menu says in each state.
final class WorkerSummaryTests: XCTestCase {
    private func summary(_ state: WorkerStatus.State, plays: Int = 0, installing: String? = nil, update: String? = nil) -> WorkerSummary {
        let status = WorkerStatus(rev: 1, state: state,
            server: WorkerStatus.Server(id: "srv", name: "Robin's server", address: "http://192.0.2.10:27587", version: "3.3.0"),
            code: "4F7K", expiresAt: nil, plays: plays, maxPlays: 0, measuredPlays: 7, paused: state == .paused,
            name: "Robin's Mac mini", encoder: "h264_videotoolbox", gpu: nil, error: nil,
            update: update.map { WorkerStatus.Update(version: $0) })
        return WorkerSummary.of(status, server: "Robin's server", running: true, installing: installing, lastReached: nil, setUp: true)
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
