import Foundation
import Network
import XCTest
@testable import WatchMyMedia

/// Setup's pages for every state and fault the program reports.
final class SetupTests: XCTestCase {
    private func status(_ state: WorkerStatus.State, error: WorkerStatus.Fault? = nil, code: String? = nil,
                        expires: Date? = nil, server: String = "3.3.0", update: String? = nil,
                        gpu: String? = "Apple M4") -> WorkerStatus {
        WorkerStatus(rev: 1, state: state,
            server: WorkerStatus.Server(id: "srv", name: "Robin's server", address: "http://192.0.2.10:27587", version: server),
            code: code, expiresAt: expires, plays: 0, maxPlays: 0, measuredPlays: 7, paused: state == .paused,
            name: "Robin's Mac mini", encoder: "h264_videotoolbox", gpu: gpu, error: error,
            update: update.map { WorkerStatus.Update(version: $0) })
    }

    private let joining = SetupContext(step: .joining, appVersion: "3.3.0")

    func testEveryStateHasAPage() {
        let expected: [WorkerStatus.State: SetupPage] = [
            .finding: .asking,
            .asking: .asking,
            .waiting: .approve(code: "4F7K"),
            .turnedAway: .fault(.turnedAway(after: nil)),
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
            .busy: .fault(.busy(retry: nil)),
            .version: .fault(.serverBehind(server: "3.2.3", mac: "3.3.0")),
            .noGPU: .fault(.noGPU(plays: 7, canContinue: false)),
            // Nobody approved it in time: Ask Again gets a new code.
            .expired: .fault(.expired),
            .serverChanged: .fault(.serverChanged(host: "192.0.2.10")),
            .duplicate: .fault(.duplicate(from: nil)),
            .proxied: .fault(.proxied(example: nil)),
            // Said after Leave, on the page that chooses the next server.
            .leftOffline: .asking,
            // A fault from a newer program than this app falls back to the state.
            .unknown: .asking,
        ]
        for fault in WorkerStatus.Fault.allCases {
            XCTAssertEqual(joining.page(for: status(.asking, error: fault, server: "3.2.3")), expected[fault], "\(fault)")
        }
    }

    /// A server ahead: Updating only while Sparkle installs its release; a
    /// moment looking for it; and a fault when this Mac can't get it.
    func testServerAheadUpdatesThisMacOnlyWhileSparkleInstalls() {
        var context = joining
        context.update = .installing("3.3.1")
        XCTAssertEqual(context.page(for: status(.needsUpdate, server: "3.3.1", update: "3.3.1")), .updating(version: "3.3.1"))
        context.update = .looking("3.4.0")
        XCTAssertEqual(context.page(for: status(.asking, error: .version, server: "3.4.0", update: "3.4.0")), .asking)
        for why in [UpdateHold.notOut, .failed, .turnedOff, .unavailable] {
            context.update = .held("3.4.0", why)
            XCTAssertEqual(context.page(for: status(.needsUpdate, server: "3.4.0", update: "3.4.0")),
                           .fault(.cantUpdate(version: "3.4.0", why: why)))
        }
        XCTAssertEqual(joining.page(for: status(.needsUpdate, server: "3.4.0", update: "3.4.0")),
                       .fault(.cantUpdate(version: "3.4.0", why: .unavailable)), "nobody installing it is no update")
        // A server on the beta before this Mac's release is behind it.
        XCTAssertEqual(joining.page(for: status(.needsUpdate, server: "3.3.0-beta.2")),
                       .fault(.serverBehind(server: "3.3.0-beta.2", mac: "3.3.0")))
    }

    /// Only a removal the program explains as such says an admin did it.
    func testAnUnexplainedRemovalDoesntBlameAnAdmin() {
        XCTAssertEqual(joining.page(for: status(.removed)), .fault(.removed))
        XCTAssertEqual(joining.page(for: status(.removed, error: .serverChanged)), .fault(.serverChanged(host: "192.0.2.10")))
        XCTAssertEqual(joining.page(for: status(.removed, error: .unknown)), .fault(.refused))
        XCTAssertFalse(FaultCard.words(.refused, server: "Robin's server", code: nil).text.contains("admin removed"))
    }

    /// Joined on its processor where the server allows it: the card says
    /// so once, and Continue with the Processor goes on to Ready.
    func testOnTheProcessorItSaysSoOnce() {
        XCTAssertEqual(joining.page(for: status(.joined, gpu: nil)), .fault(.noGPU(plays: 7, canContinue: true)))
        var context = joining
        context.continuedOnProcessor = true
        XCTAssertEqual(context.page(for: status(.joined, gpu: nil)), .ready)
        XCTAssertEqual(joining.page(for: status(.testing, gpu: nil)), .testing)
        XCTAssertEqual(joining.page(for: status(.joined, error: .noGPU, gpu: nil)), .fault(.noGPU(plays: 7, canContinue: false)),
                       "until an admin allows it")
    }

    /// A proxied server's own address, as found on the network by its id.
    func testAProxiedServersOwnAddress() throws {
        var context = joining
        context.found = [try XCTUnwrap(ServerBrowser.server(name: "Robin's Server", host: .ipv4(IPv4Address("192.0.2.10")!), port: 27587, txt: ["id": "srv"]))]
        var proxied = status(.asking, error: .proxied)
        proxied.server?.address = "https://media.example.com"
        XCTAssertEqual(context.page(for: proxied), .fault(.proxied(example: "192.0.2.10:27587")))
        XCTAssertEqual(context.page(for: status(.asking, error: .proxied)), .fault(.proxied(example: nil)),
                       "not the address it was reached at")
    }

    /// The faults after joining, which Settings shows with their fix.
    func testFaultsAfterJoining() {
        XCTAssertEqual(SetupFault.afterJoining(status(.removed)), .removed)
        XCTAssertEqual(SetupFault.afterJoining(status(.removed, error: .serverChanged)), .serverChanged(host: "192.0.2.10"))
        var duplicate = status(.unreachable, error: .duplicate)
        duplicate.duplicateFrom = "192.0.2.40"
        XCTAssertEqual(SetupFault.afterJoining(duplicate), .duplicate(from: "192.0.2.40"))
        XCTAssertEqual(SetupFault.afterJoining(status(.removed, error: .unknown)), .refused)
        XCTAssertNil(SetupFault.afterJoining(status(.joined)))
        XCTAssertNil(SetupFault.afterJoining(nil))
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
        XCTAssertEqual(url?.absoluteString, "http://192.0.2.10:27587/settings/transcoding/approve?code=4F7K&from=app")
    }

    func testApprovalPageEndsTheSheet() {
        XCTAssertEqual(ApprovalSheet.result(from: URL(string: "watchmymedia-worker://approved")!), .approved)
        // Not Now: the request still waits on the server.
        XCTAssertEqual(ApprovalSheet.result(from: URL(string: "watchmymedia-worker://closed")!), .closed)
        XCTAssertEqual(ApprovalSheet.result(from: URL(string: "https://approved")!), .closed)
    }

    /// Two machines announcing the server this Mac follows: the program
    /// joins neither, and setup, Settings and the menu say so and name
    /// both, with Choose Server….
    func testTwoMachinesAnsweringAsTheServerAreBothNamed() {
        var finding = status(.finding)
        let robin = WorkerStatus.Server(id: "srv", name: "Robin's server", address: "http://192.0.2.10:27587", version: "3.3.0")
        var copy = robin
        copy.address = "http://192.0.2.11:27587"
        let cellar = WorkerStatus.Server(id: "cellar", name: "Cellar", address: "http://192.0.2.40:27587", version: "3.3.0")
        finding.servers = [robin, cellar]
        XCTAssertEqual(finding.twins, [], "one announcement: the program joins it")
        XCTAssertEqual(joining.page(for: finding), .asking)

        finding.servers = [robin, cellar, copy]
        XCTAssertEqual(finding.twins, [robin, copy])
        let fault = SetupFault.twoServers(addresses: ["192.0.2.10", "192.0.2.11"])
        XCTAssertEqual(joining.page(for: finding), .fault(fault))
        XCTAssertEqual(SetupFault.afterJoining(finding), fault)
        XCTAssertEqual(FaultCard.words(fault, server: "Robin's server", code: nil), FaultCard.Words(
            title: "Two machines answer as Robin's server",
            text: "Machines at 192.0.2.10 and 192.0.2.11 both announce Robin's server, so this Mac joins neither. One may be a copy of the server. Choose the one that's yours.",
            warning: true, fixes: [FaultCard.Labelled(label: "Choose Server…", fix: .chooseAnother)]))
        let summary = WorkerSummary.of(finding, server: "Robin's server", running: true, update: nil, lastReached: nil, setUp: true)
        XCTAssertEqual(summary, WorkerSummary(mark: .problem, title: "Two machines answer as Robin's server",
                                              detail: "Choose yours in Settings", action: nil))

        var joined = finding
        joined.state = .joined
        XCTAssertEqual(joined.twins, [], "joined: it proved which one has its key")
    }

    /// Each status is worded in one place, setup's page for it: wherever
    /// the menu or the top of Settings names a fault, it is that page's,
    /// by its title, for every state, fault and update there is.
    func testTheMenuAndSettingsWordAStatusAsSetupDoes() {
        let progress: [UpdateProgress?] = [nil, .looking("3.3.1"), .held("3.3.1", .notOut), .held("3.3.1", .failed),
                                           .held("3.3.1", .turnedOff), .held("3.3.1", .unavailable)]
        var named = Set<String>()
        for state in WorkerStatus.State.allCases {
            for error in [nil] + WorkerStatus.Fault.allCases {
                for update in progress {
                    for twins in [false, true] {
                        var status = self.status(state, error: error, update: "3.3.1")
                        if twins {
                            var copy = status.server!
                            copy.address = "http://192.0.2.11:27587"
                            status.servers = [status.server!, copy]
                        }
                        let page = SetupContext(step: .joining, appVersion: "3.3.0", update: update).page(for: status)
                        let summary = WorkerSummary.of(status, server: "Robin's server", running: true, update: update,
                                                       lastReached: nil, setUp: true, app: "3.3.0")
                        let fault: SetupFault? = if case .fault(let fault) = page { fault } else { nil }
                        let what = "\(state) \(String(describing: error)) \(String(describing: update)) twins \(twins)"
                        if let fault, let line = fault.inMenu {
                            XCTAssertEqual(summary.title, FaultCard.words(fault, server: "Robin's server", code: nil).title, what)
                            XCTAssertEqual(summary.detail, line.detail, what)
                            named.insert(summary.title)
                        }
                        XCTAssertEqual(SetupFault.afterJoining(status), fault.flatMap { $0.outlastsSetup ? $0 : nil }, what)
                    }
                }
            }
        }
        XCTAssertTrue(named.contains("Robin's server is reached through a proxy"))
        XCTAssertTrue(named.contains("Two machines answer as Robin's server"))
        XCTAssertTrue(named.contains("Robin's server no longer lets this Mac in"))
    }

    /// Each page's heading, said in one place; the pages the program's
    /// status brings by itself are announced with it, the approval with
    /// its code letter by letter.
    func testEveryPageHasATitleAndThoseThatComeByThemselvesAreAnnounced() {
        let expected: [(SetupPage, String, String?)] = [
            (.role, "What will this Mac do?", nil),
            (.chooseServer, "Which server will this Mac help?", nil),
            (.asking, "Asking Robin's server", "Asking Robin's server"),
            (.approve(code: "4F7K"), "Approve this Mac", "Approve this Mac. Code 4 F 7 K"),
            (.testing, "Setting up this Mac", "Setting up this Mac"),
            (.ready, "This Mac now helps Robin's server", "This Mac now helps Robin's server"),
            (.updating(version: "3.3.1"), "Updating this Mac", "Updating this Mac"),
            (.fault(.removed), "Robin's server removed this Mac", "Robin's server removed this Mac"),
        ]
        for (page, title, announced) in expected {
            XCTAssertEqual(page.title(server: "Robin's server", code: nil), title)
            XCTAssertEqual(page.announcement(server: "Robin's server", code: nil), announced, "\(page)")
        }
    }

    /// The state's dot, in the menu and Settings, as the boards colour it.
    func testEachMarkHasItsDot() {
        XCTAssertEqual(WorkerSummary.Mark.ok.color, .systemGreen)
        XCTAssertEqual(WorkerSummary.Mark.idle.color, .tertiaryLabelColor)
        XCTAssertEqual(WorkerSummary.Mark.busy.color, .systemYellow)
        XCTAssertEqual(WorkerSummary.Mark.problem.color, .systemRed)
        let dot = WorkerSummary.Mark.problem.dot
        XCTAssertEqual(dot.size, NSSize(width: 8, height: 8))
        XCTAssertNil(dot.accessibilityDescription)
    }

    func testEveryFaultIsWordedWithAFix() {
        let faults: [SetupFault] = [.localNetwork, .noAnswer, .notLocal, .turnedAway(after: nil), .expired,
                                    .serverBehind(server: "3.2.3", mac: "3.3.0"), .busy(retry: nil),
                                    .noGPU(plays: 2, canContinue: true), .noGPU(plays: 0, canContinue: false), .removed,
                                    .serverChanged(host: nil), .duplicate(from: nil), .proxied(example: nil),
                                    .cantUpdate(version: "3.4.0", why: .notOut), .cantUpdate(version: "3.4.0", why: .failed),
                                    .cantUpdate(version: "3.4.0", why: .turnedOff), .cantUpdate(version: "3.4.0", why: .unavailable),
                                    .refused, .twoServers(addresses: ["192.0.2.10", "192.0.2.11"])]
        for fault in faults {
            let words = FaultCard.words(fault, server: "Robin's server", code: "4F7K")
            XCTAssertFalse(words.fixes.isEmpty, "\(fault)")
            XCTAssertTrue(words.text.hasSuffix("."), "\(fault)")
        }
        XCTAssertEqual(FaultCard.words(.expired, server: "Robin's server", code: "4F7K").text,
            "Code 4F7K ran out after 10 minutes. Ask again for a new one, and approve it on Robin's server.")
        XCTAssertEqual(FaultCard.words(.localNetwork, server: "Robin's server", code: nil).fixes.first?.fix, .openPrivacy)
    }

    /// The refusals' and faults' words and buttons, word for word.
    func testTheFaultsWords() throws {
        func words(_ fault: SetupFault, now: Date = Date()) -> FaultCard.Words {
            FaultCard.words(fault, server: "Robin's server", code: nil, now: now)
        }
        let now = try XCTUnwrap(Calendar.current.date(from: DateComponents(year: 2026, month: 12, day: 18, hour: 21, minute: 5)))
        let tomorrow = try XCTUnwrap(Calendar.current.date(from: DateComponents(year: 2026, month: 12, day: 19, hour: 21, minute: 40)))

        let away = words(.turnedAway(after: tomorrow), now: now)
        XCTAssertEqual(away.title, "Robin's server turned this Mac away")
        XCTAssertEqual(away.text, "An admin chose Turn Away. This Mac can ask again after \(tomorrow.formatted(date: .omitted, time: .shortened)) tomorrow; it won't ask by itself.")
        XCTAssertEqual(away.fixes.map(\.label), ["Choose Another Server"])

        let busy = words(.busy(retry: now.addingTimeInterval(120)), now: now)
        XCTAssertEqual(busy.title, "Five machines are already waiting at Robin's server")
        XCTAssertEqual(busy.text, "An admin has to approve or turn some away first. This Mac asks again by itself in 2 minutes.")
        XCTAssertEqual(busy.fixes.map(\.label), ["Choose Another Server"])

        let proxied = words(.proxied(example: "192.0.2.10:27587"))
        XCTAssertEqual(proxied.title, "Robin's server is reached through a proxy")
        XCTAssertEqual(proxied.text, "From there it can't tell that this Mac is on its network, so it lets no machine ask that way. Choose the server by its own address, such as 192.0.2.10:27587.")
        XCTAssertEqual(proxied.fixes.map(\.fix), [.enterAddress, .chooseAnother])
        XCTAssertEqual(proxied.fixes.first?.label, "Enter an Address…")

        let removed = words(.removed)
        XCTAssertEqual(removed.text, "An admin removed it on the server's page, so it no longer converts there. To help again, ask to join; an admin approves it once more.")
        XCTAssertEqual(removed.fixes.map(\.fix), [.askAgain, .chooseAnother])

        let changed = words(.serverChanged(host: "192.0.2.10"))
        XCTAssertEqual(changed.title, "Robin's server doesn't know this Mac any more")
        XCTAssertEqual(changed.text, "Something at 192.0.2.10 answers as Robin's server, but not with the key this Mac trusts. If Robin's server was reinstalled or restored from a backup, ask to join it again. If not, leave this Mac as it is.")
        XCTAssertEqual(changed.fixes.map(\.fix), [.askAgain])

        let duplicate = words(.duplicate(from: "192.0.2.40"))
        XCTAssertEqual(duplicate.title, "This Mac's approval is in use on another machine")
        XCTAssertEqual(duplicate.text, "Robin's server also sees it from 192.0.2.40, and lets in only one. That's usually a Mac restored from this one's backup. Join this Mac as a new machine, then remove the copy on the server's page.")
        XCTAssertEqual(duplicate.fixes.map(\.label), ["Join as a New Machine"])

        let left = words(.leftOffline)
        XCTAssertEqual(left.title, "Left Robin's server")
        XCTAssertEqual(left.text, "Robin's server didn't answer, so it still lists this Mac. Remove it on the server's Transcoding page when it's back.")
        XCTAssertTrue(left.fixes.isEmpty, "a server that didn't answer wouldn't open")

        let processor = words(.noGPU(plays: 2, canContinue: true))
        XCTAssertEqual(processor.title, "This Mac couldn't use its video encoder")
        XCTAssertTrue(processor.text.contains("converts with its processor: up to 2 plays at once"))
        XCTAssertEqual(processor.fixes.map(\.label), ["Test Again", "Continue with the Processor"])
        XCTAssertEqual(words(.noGPU(plays: 2, canContinue: false)).fixes.map(\.label), ["Test Again"],
                       "only where the server allows it")
    }

    /// Starts' notes, word for word.
    func testStartsNotes() {
        XCTAssertEqual(AppModel.note(.notAdmin, person: "Sam"), AppModel.StartsNote(
            title: "Only an administrator of this Mac can run it before anyone logs in",
            detail: "Sam isn't one, so it keeps converting while Sam is logged in. Log in as an administrator to choose it."))
        XCTAssertEqual(AppModel.note(.taken("Robin Park"), person: "Sam"), AppModel.StartsNote(
            title: "Robin already runs it before anyone logs in",
            detail: "One person on this Mac can. It keeps converting for Robin's choice of server."))
        XCTAssertEqual(FaultCard.time(Date(), now: Date()), Date().formatted(date: .omitted, time: .shortened))
    }
}

/// Picking servers by version, and installing a worker's update.
final class VersionTests: XCTestCase {
    func testCompare() {
        XCTAssertEqual(Versions.compare("v3.2.3", "3.3.0"), -1)
        XCTAssertEqual(Versions.compare("3.3.0", "3.3"), 0)
        XCTAssertEqual(Versions.compare("3.10.0", "3.9.9"), 1)
        XCTAssertNil(Versions.compare("dev", "3.3.0"))
    }

    /// A pre-release comes before its release, and is never the same one.
    func testPreReleases() {
        XCTAssertEqual(Versions.compare("3.3.0-beta.1", "3.3.0"), -1)
        XCTAssertEqual(Versions.compare("3.3.0", "3.3.0-beta.1"), 1)
        XCTAssertEqual(Versions.compare("3.3.0-beta.2", "3.3.0-beta.10"), -1)
        XCTAssertEqual(Versions.compare("3.3.0-beta.1", "3.3.0-rc.1"), -1)
        XCTAssertEqual(Versions.compare("3.3.0-beta", "3.3.0-beta.1"), -1)
        XCTAssertEqual(Versions.compare("3.3.0-beta.1", "3.2.9"), 1)
        XCTAssertEqual(Versions.compare("v3.3.0-beta.1+mac", "3.3.0-beta.1"), 0)
        XCTAssertTrue(Versions.same("v3.3.0-beta.1", "3.3.0-beta.1"))
        XCTAssertFalse(Versions.same("3.3.0-beta.1", "3.3.0"))
        XCTAssertTrue(Versions.isPreRelease("3.3.0-beta.1"))
        XCTAssertFalse(Versions.isPreRelease("3.3.0"))
    }

    /// A server on a beta has a worker look among the betas for that very
    /// beta, never the release it leads to.
    func testAWorkerFollowsItsServersBeta() {
        XCTAssertEqual(UpdatePolicy.channels(serverVersion: "3.3.0-beta.1"), ["beta"])
        XCTAssertEqual(UpdatePolicy.channels(serverVersion: "3.3.0"), [])
        XCTAssertEqual(UpdatePolicy.channels(serverVersion: nil), [])
        let offered = ["3.3.0", "3.3.0-beta.2", "3.3.0-beta.1"]
        XCTAssertEqual(UpdatePolicy.release(among: offered, serverVersion: "3.3.0-beta.2", automatic: true, app: "3.2.3"), 1)
        XCTAssertEqual(UpdatePolicy.release(among: offered, serverVersion: "3.3.0", automatic: true, app: "3.3.0-beta.2"), 0)
        XCTAssertNil(UpdatePolicy.release(among: offered, serverVersion: "3.3.0-beta.3", automatic: true, app: "3.2.3"))
        XCTAssertFalse(UpdatePolicy.workerInstalls("3.3.0", serverVersion: "3.3.0-beta.2", automatic: true))
    }

    func testOnlyAServerBehindCantBePicked() {
        XCTAssertTrue(Versions.serverIsBehind("3.2.3", app: "3.3.0"))
        XCTAssertFalse(Versions.serverIsBehind("3.3.0", app: "3.3.0"))
        XCTAssertFalse(Versions.serverIsBehind("3.3.1", app: "3.3.0"))
        // A development build can't compare itself, but the floor holds.
        XCTAssertTrue(Versions.serverIsBehind("3.2.3", app: "dev"))
        XCTAssertFalse(Versions.serverIsBehind("3.3.0", app: "dev"))
        XCTAssertTrue(Versions.installable("3.3.0"))
        XCTAssertTrue(Versions.installable("3.4.0-beta.1"))
        XCTAssertTrue(Versions.installable("3.3.0-beta.1"), "a pre-release of the floor's own version, as the server's floor package counts it")
        XCTAssertFalse(Versions.serverIsBehind("3.3.0-rc.1", app: "dev"))
        XCTAssertFalse(Versions.installable("3.2.9"))
        XCTAssertFalse(Versions.installable("3.2.9-rc.1"))
        XCTAssertFalse(Versions.installable("dev"))
        // Only what a release's version looks like, as the root service checks it.
        for odd in ["v3.3.1", "3.3.1+build", " 3.3.1", "3.3", "3.3.1-nightly.1", "3.3.1-beta"] {
            XCTAssertFalse(Versions.installable(odd), odd)
        }
    }

    /// The floor is the server's: its tests' copy for the apps says the
    /// same.
    func testTheFloorIsTheServers() throws {
        let file = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("server/internal/workers/testdata/worker-floor.txt")
        let floor = try XCTUnwrap(try? String(contentsOf: file, encoding: .utf8), "\(file.path) is missing")
        XCTAssertEqual(floor.trimmingCharacters(in: .whitespacesAndNewlines), Versions.floor)
    }

    /// A server keeps Sparkle's own question and its person's answer; only
    /// a worker checks and installs by itself, and the server's choices,
    /// unset ones included, come back when it is a server again.
    func testUpdateChoicesChangeOnlyForAWorker() throws {
        let suite = "media.watchmy.tests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let choices = UpdateChoices(defaults: defaults)
        choices.server()
        XCTAssertNil(defaults.object(forKey: UpdateChoices.checks), "never chosen: Sparkle asks")
        choices.worker(automatic: true)
        XCTAssertEqual(defaults.object(forKey: UpdateChoices.checks) as? Bool, true)
        XCTAssertEqual(defaults.object(forKey: UpdateChoices.installs) as? Bool, true)
        choices.worker(automatic: false)
        XCTAssertEqual(defaults.object(forKey: UpdateChoices.installs) as? Bool, false)
        choices.server()
        XCTAssertNil(defaults.object(forKey: UpdateChoices.checks))
        XCTAssertNil(defaults.object(forKey: UpdateChoices.installs))

        defaults.set(true, forKey: UpdateChoices.checks)
        defaults.set(false, forKey: UpdateChoices.installs)
        choices.worker(automatic: true)
        choices.server()
        XCTAssertEqual(defaults.object(forKey: UpdateChoices.checks) as? Bool, true)
        XCTAssertEqual(defaults.object(forKey: UpdateChoices.installs) as? Bool, false, "it still asks before installing")
    }

    /// What the bundle says about updates and its helpers: no background
    /// checks or installs for every install, updates verified before
    /// they're unpacked, and each helper signed with a fixed identifier.
    func testTheBundlesUpdateAndSigningSettings() throws {
        let macos = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let info = try XCTUnwrap(try PropertyListSerialization.propertyList(
            from: Data(contentsOf: macos.appendingPathComponent("Info.plist")), format: nil) as? [String: Any])
        XCTAssertEqual(info["SUVerifyUpdateBeforeExtraction"] as? Bool, true)
        XCTAssertNil(info[UpdateChoices.checks])
        XCTAssertNil(info[UpdateChoices.installs])
        let script = try String(contentsOf: macos.appendingPathComponent("build-app.sh"), encoding: .utf8)
        XCTAssertFalse(script.contains(UpdateChoices.checks))
        XCTAssertFalse(script.contains(UpdateChoices.installs))
        XCTAssertTrue(script.contains(#"sign --identifier "media.watchmy.WatchMyMedia.$tool" "$app/Contents/Helpers/$tool""#))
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
        XCTAssertEqual(WorkerController.workerName("Requests"), "Mac")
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

    /// The line under a server's name says what it runs on, as its TXT
    /// `model` gives it, and where; a server that doesn't say shows its
    /// address alone.
    func testAServerRowShowsItsModel() throws {
        let studio = try XCTUnwrap(ServerBrowser.server(name: "Robin's Server", host: .ipv4(IPv4Address("192.0.2.10")!), port: 27587,
                                                        txt: ["id": "srv", "model": " Mac Studio "]))
        XCTAssertEqual(studio.model, "Mac Studio")
        XCTAssertEqual(studio.detail, "Mac Studio · 192.0.2.10")
        let older = try XCTUnwrap(ServerBrowser.server(name: "Cellar", host: .ipv4(IPv4Address("192.0.2.40")!), port: 27600, txt: ["id": "c"]))
        XCTAssertEqual(older.detail, "192.0.2.40:27600")
        let long = try XCTUnwrap(ServerBrowser.server(name: "Long", host: .ipv4(.loopback), port: 27587,
                                                      txt: ["model": String(repeating: "x", count: 100) + "\nmore"]))
        XCTAssertEqual(long.model.count, 40)
        XCTAssertFalse(long.model.contains("\n"))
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
    private func summary(_ state: WorkerStatus.State, plays: Int = 0, progress: UpdateProgress? = nil, update: String? = nil,
                         error: WorkerStatus.Fault? = nil, inSettings: Bool = false) -> WorkerSummary {
        let status = WorkerStatus(rev: 1, state: state,
            server: WorkerStatus.Server(id: "srv", name: "Robin's server", address: "http://192.0.2.10:27587", version: "3.3.0"),
            code: "4F7K", expiresAt: nil, plays: plays, maxPlays: 0, measuredPlays: 7, paused: state == .paused,
            name: "Robin's Mac mini", encoder: "h264_videotoolbox", gpu: nil, error: error,
            update: update.map { WorkerStatus.Update(version: $0) })
        return inSettings
            ? WorkerSummary.inSettings(status, server: "Robin's server", running: true, update: progress, lastReached: nil, setUp: true, app: "3.3.0")
            : WorkerSummary.of(status, server: "Robin's server", running: true, update: progress, lastReached: nil, setUp: true, app: "3.3.0")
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
        XCTAssertEqual(summary(.joined, progress: .installing("3.3.1")), WorkerSummary(mark: .busy, title: "Updating to 3.3.1",
            detail: "Back in about a minute", action: .pauseUnavailable))
        XCTAssertEqual(summary(.unreachable).title, "Can't reach Robin's server")
        XCTAssertEqual(summary(.unreachable).action, .tryNow)
        XCTAssertEqual(summary(.removed).title, "Robin's server removed this Mac")
        XCTAssertEqual(summary(.removed, error: .unknown).title, "Robin's server no longer lets this Mac in")
        XCTAssertFalse(summary(.turnedAway).detail.contains("Settings"), "Settings has no Ask Again")
    }

    /// Updating only while Sparkle installs it.
    func testMenuUpdates() {
        XCTAssertEqual(summary(.needsUpdate, progress: .looking("3.3.1"), update: "3.3.1").title, "Getting 3.3.1")
        XCTAssertEqual(summary(.needsUpdate, progress: .held("3.3.1", .unavailable), update: "3.3.1"),
            WorkerSummary(mark: .problem, title: "Robin's server is on 3.3.1", detail: "This Mac can't get 3.3.1 by itself", action: nil))
        // Not out yet, failed and turned off, each said apart.
        XCTAssertEqual(summary(.needsUpdate, progress: .held("3.3.1", .notOut), update: "3.3.1").detail,
                       "3.3.1 isn't out for Mac yet · looking again")
        XCTAssertEqual(summary(.needsUpdate, progress: .held("3.3.1", .failed), update: "3.3.1").detail, "Couldn't get 3.3.1 · trying again")
        XCTAssertEqual(summary(.needsUpdate, progress: .held("3.3.1", .turnedOff), update: "3.3.1").detail, "Update automatically is off")
        let words = [UpdateHold.notOut, .failed, .turnedOff, .unavailable].map {
            FaultCard.words(.cantUpdate(version: "3.3.1", why: $0), server: "Robin's server", code: nil).text
        }
        XCTAssertEqual(Set(words).count, 4, "each reason in words of its own")
        XCTAssertEqual(summary(.needsUpdate, update: "3.3.1").mark, .problem)
    }

    /// The top of Settings, word for word.
    func testSettingsLines() {
        XCTAssertEqual(summary(.joined, plays: 2, inSettings: true),
            WorkerSummary(mark: .ok, title: "Converting 2 plays for Robin's server", detail: "Ready for up to 7 at once", action: .pause))
        XCTAssertEqual(summary(.paused, plays: 1, inSettings: true),
            WorkerSummary(mark: .idle, title: "Paused",
                detail: "Robin's server sends it no new plays until Take new plays is on again", action: .resume))
        XCTAssertEqual(summary(.unreachable, inSettings: true).title, "Can't reach Robin's server")
    }
}
