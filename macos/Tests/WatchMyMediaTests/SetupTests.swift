import AppKit
import Foundation
import Network
import SwiftUI
import XCTest
@testable import WatchMyMedia

/// Setup's pages for every state and fault the program reports.
final class SetupTests: XCTestCase {
    private func status(_ state: WorkerStatus.State, error: WorkerStatus.Fault? = nil, code: String? = nil,
                        expires: Date? = nil, server: String = "3.3.0", update: String? = nil,
                        step: WorkerStatus.Update.Step? = nil, failure: WorkerStatus.Update.Failure? = nil,
                        retry: Date? = nil, autoUpdate: Bool? = nil, gpu: String? = "Apple M4") -> WorkerStatus {
        WorkerStatus(rev: 1, state: state,
            server: WorkerStatus.Server(id: "srv", name: "Robin's server", address: "http://192.0.2.10:27587", version: server),
            code: code, expiresAt: expires, plays: 0, maxPlays: 0, measuredPlays: 7, paused: state == .paused,
            name: "Robin's Mac mini", encoder: "h264_videotoolbox", gpu: gpu, error: error,
            update: update.map { WorkerStatus.Update(version: $0, state: step, error: failure, retryAt: retry) },
            autoUpdate: autoUpdate)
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

    /// The installer's steps, as it reports them in the status, each with
    /// its page: Updating while it gets, waits for the plays and installs;
    /// a fault, with when it tries again, when it failed or is off.
    func testEachStepOfTheInstallerHasItsPage() {
        let steps: [(WorkerStatus.Update.Step?, UpdateStep)] = [
            (nil, .getting), (.downloading, .getting), (.waitingForPlays, .waitingForPlays),
            (.installing, .installing), (.unknown, .getting),
        ]
        for (step, page) in steps {
            XCTAssertEqual(joining.page(for: status(.needsUpdate, server: "3.3.1", update: "3.3.1", step: step)),
                           .updating(version: "3.3.1", step: page), "\(String(describing: step))")
        }
        let at = Date(timeIntervalSince1970: 1_800_000_000)
        for failure in WorkerStatus.Update.Failure.allCases {
            XCTAssertEqual(joining.page(for: status(.needsUpdate, server: "3.3.1", update: "3.3.1", step: .failed, failure: failure, retry: at)),
                           .fault(.cantUpdate(version: "3.3.1", why: UpdateHold(failure), retry: at)), failure.rawValue)
        }
        XCTAssertEqual(UpdateHold(.signature), .untrusted)
        XCTAssertEqual(UpdateHold(.notSigned), .untrusted)
        XCTAssertEqual(UpdateHold(.notSigned, detail: .helper), .helper)
        XCTAssertEqual(UpdateHold(.signature, detail: .helper), .untrusted, "helper only with not_signed")
        XCTAssertEqual(UpdateHold(.notSigned, detail: .unknown), .untrusted,
                       "launch_constraint: a release whose service the updater found not held to WatchMyMedia's helper")
        XCTAssertEqual(UpdateHold(nil), .failed)
        // Too old for the feed, though not below the floor: not_out with
        // its detail.
        var old = status(.needsUpdate, server: "3.3.1", update: "3.3.1", step: .failed, failure: .notOut, retry: at)
        old.update?.detail = .tooOld
        XCTAssertEqual(joining.page(for: old), .fault(.cantUpdate(version: "3.3.1", why: .tooOld, retry: at)))
        // Off: the version is still named, and this Mac says it's behind.
        for step in [nil, WorkerStatus.Update.Step.failed] {
            XCTAssertEqual(joining.page(for: status(.needsUpdate, server: "3.3.1", update: "3.3.1", step: step, failure: .download, autoUpdate: false)),
                           .fault(.cantUpdate(version: "3.3.1", why: .turnedOff, retry: nil)))
        }
        // In setup, a server whose refusal named its version.
        XCTAssertEqual(joining.page(for: status(.asking, error: .version, server: "3.4.0", update: "3.4.0")),
                       .updating(version: "3.4.0", step: .getting))
        XCTAssertEqual(joining.page(for: status(.needsUpdate, server: "3.4.0")), .updating(version: "3.4.0", step: .getting),
                       "the program names the version once the server proved it")
    }

    /// Setup's last page says how the Mac runs from now on, as Starts has
    /// it: not "when you log in" when Open at Login is off, or when it runs
    /// before anyone logs in.
    func testTheReadyPageSaysWhenItStarts() throws {
        XCTAssertEqual(ReadyPage.lead(server: "Robin's server", starts: .atLogin),
            "Robin's server sends it plays to convert by itself. WatchMyMedia stays in the menu bar and starts when you log in; to keep it converting with nobody logged in, choose Before anyone logs in in Settings.")
        XCTAssertEqual(ReadyPage.lead(server: "Robin's server", starts: .whenOpened),
            "Robin's server sends it plays to convert by itself. WatchMyMedia stays in the menu bar and converts while it's open; to start it when you log in, or with nobody logged in, choose under Starts in Settings.")
        XCTAssertEqual(ReadyPage.lead(server: "Robin's server", starts: .beforeLogin),
            "Robin's server sends it plays to convert by itself. It keeps converting with nobody logged in, and WatchMyMedia stays in the menu bar to show how it's doing.")
        let setup = try String(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/WatchMyMedia/SetupWindow.swift"), encoding: .utf8)
        XCTAssertTrue(setup.contains("automatic: worker.updatesAutomatically, starts: model.starts)"))
        XCTAssertTrue(setup.contains("Heading(title: title, lead: Self.lead(server: server, starts: starts))"))
    }

    /// A server on a development build: the program names no update for a
    /// version no feed lists, so this Mac says how to get it rather than
    /// Updating for ever.
    func testADevelopmentServerSaysToInstallByHand() throws {
        let json = #"{"rev":1,"state":"needs_update","server":{"id":"s","name":"Robin's server","address":"http://192.0.2.10:27587","version":"v3.3.0-87-gabcdef"},"plays":0,"maxPlays":0,"measuredPlays":7,"paused":false,"name":"Mac"}"#
        let development = try JSONDecoder.watchMyMedia.decode(WorkerStatus.self, from: Data(json.utf8))
        let fault = SetupFault.cantUpdate(version: "3.3.0-87-gabcdef", why: .development, retry: nil)
        XCTAssertEqual(joining.page(for: development), .fault(fault))
        XCTAssertEqual(SetupContext(step: .joining, appVersion: "3.3.0").page(for: development), .fault(fault))
        let words = FaultCard.words(fault, server: "Robin's server", code: nil)
        XCTAssertEqual(words.title, "Robin's server is on 3.3.0-87-gabcdef")
        XCTAssertEqual(words.text, "3.3.0-87-gabcdef is a development build, which this Mac can't download. Install the same build on this Mac, or a release on Robin's server, and it joins by itself.")
        XCTAssertEqual(words.mark, .warning)
        XCTAssertEqual(words.fixes.map(\.fix), [.openServer])
        let menu = WorkerSummary.of(development, server: "Robin's server", running: true, lastReached: nil, setUp: true, app: "3.3.0")
        XCTAssertEqual(menu.title, "Robin's server is on 3.3.0-87-gabcdef")
        XCTAssertEqual(menu.detail, "A development build · install it by hand")
        XCTAssertEqual(menu.mark, .problem)
        // A release, and a version not known yet, are still being got.
        XCTAssertEqual(joining.page(for: status(.needsUpdate, server: "3.4.0-rc.1")), .updating(version: "3.4.0-rc.1", step: .getting))
        XCTAssertEqual(joining.page(for: status(.needsUpdate, server: "")), .updating(version: "", step: .getting))
    }

    /// From the floor up, a server older than this Mac is followed down;
    /// only one below the floor needs an update first.
    func testAnOlderServerFromTheFloorUpIsFollowedDown() {
        let newer = SetupContext(step: .joining, appVersion: "3.3.2")
        XCTAssertEqual(newer.page(for: status(.needsUpdate, server: "3.3.0", update: "3.3.0")), .updating(version: "3.3.0", step: .getting))
        XCTAssertEqual(newer.page(for: status(.needsUpdate, server: "3.3.0-beta.2", update: "3.3.0-beta.2")),
                       .updating(version: "3.3.0-beta.2", step: .getting), "a pre-release of the floor reaches it")
        XCTAssertEqual(newer.page(for: status(.needsUpdate, server: "3.2.9")), .fault(.serverBehind(server: "3.2.9", mac: "3.3.2")))
        XCTAssertEqual(newer.page(for: status(.asking, error: .version, server: "3.2.9")), .fault(.serverBehind(server: "3.2.9", mac: "3.3.2")))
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

    /// The approval page's link names the request by its id and that it
    /// comes from the app, and nothing else: never the code.
    func testApprovalPageAddress() throws {
        let server = URL(string: "http://192.0.2.10:27587")!
        let url = try XCTUnwrap(SetupModel.approvalURL(server: server, request: "0123456789abcdef"))
        XCTAssertEqual(url.absoluteString, "http://192.0.2.10:27587/settings/transcoding/approve?request=0123456789abcdef&from=app")
        let parts = try XCTUnwrap(URLComponents(url: url, resolvingAgainstBaseURL: false))
        XCTAssertEqual(parts.queryItems, [URLQueryItem(name: "request", value: "0123456789abcdef"), URLQueryItem(name: "from", value: "app")])
        XCTAssertNil(parts.fragment)
        // Only a request's id: a code, or anything else, builds no link.
        for odd in ["4F7K", "0123456789ABCDEF", "0123456789abcde", "0123456789abcdef0", "0123456789abcdef&code=4F7K", ""] {
            XCTAssertNil(SetupModel.approvalURL(server: server, request: odd), odd)
        }
        XCTAssertEqual(SetupWindow.approveLead(server: "Robin's server", signIn: false),
                       "Robin's server lets a machine in once an admin approves it. Approve this code on Robin's server from any device.")
        XCTAssertTrue(SetupWindow.approveLead(server: "Robin's server", signIn: true).contains("Sign in to approve it here"))
    }

    /// The page's two addresses, read exactly: the grant with its request,
    /// approved alone from a server that gives none, and Not Now. Anything
    /// else does nothing.
    func testApprovalPageEndsTheSheet() throws {
        let request = "0123456789abcdef", grant = "Q2xhdWRlIHdyb3RlIHRoaXMgZ3JhbnQgZm9yIHRlc3Q"
        func result(_ address: String) -> ApprovalSheet.Result? { ApprovalSheet.result(from: URL(string: address)!) }
        XCTAssertEqual(result("watchmymedia-worker://approved?request=\(request)&grant=\(grant)"),
                       .approved(try XCTUnwrap(ApprovalGrant(request: request, grant: grant))))
        XCTAssertEqual(result("watchmymedia-worker://approved?grant=\(grant)&request=\(request)"),
                       .approved(ApprovalGrant(request: request, grant: grant)), "in either order")
        XCTAssertEqual(result("watchmymedia-worker://approved"), .approved(nil))
        // Not Now: the request still waits on the server.
        XCTAssertEqual(result("watchmymedia-worker://closed"), .closed)
        for odd in [
            "https://approved", "watchmymedia-worker://Approved", "watchmymedia-worker://approved/x",
            "watchmymedia-worker://elsewhere", "watchmymedia-worker://closed?x=1", "watchmymedia-worker://approved#x",
            "watchmymedia-worker://approved:80", "watchmymedia-worker://someone@approved",
            "watchmymedia-worker://approved?request=\(request)",
            "watchmymedia-worker://approved?grant=\(grant)",
            "watchmymedia-worker://approved?request=\(request)&grant=\(grant)&grant=\(grant)",
            "watchmymedia-worker://approved?request=\(request)&grant=\(grant)&next=https://example.invalid",
            "watchmymedia-worker://approved?request=0123456789ABCDEF&grant=\(grant)",
            "watchmymedia-worker://approved?request=0123456789abcde&grant=\(grant)",
            "watchmymedia-worker://approved?request=\(request)&grant=\(grant.dropLast())",
            "watchmymedia-worker://approved?request=\(request)&grant=\(grant)A",
            "watchmymedia-worker://approved?request=\(request)&grant=\(grant.dropLast())%2B",
            "watchmymedia-worker://approved?request=\(request)&grant=\(grant.dropLast())=",
        ] {
            XCTAssertNil(result(odd), odd)
        }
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
            mark: .warning, fixes: [FaultCard.Labelled(label: "Choose Server…", fix: .chooseAnother)], code: ["192.0.2.10", "192.0.2.11"]))
        // Three or more are counted, and said of all of them.
        let three = FaultCard.words(.twoServers(addresses: ["192.0.2.10", "192.0.2.11", "192.0.2.12"]), server: "Robin's server", code: nil)
        XCTAssertEqual(three.title, "Three machines answer as Robin's server")
        XCTAssertEqual(three.text, "Machines at 192.0.2.10, 192.0.2.11, and 192.0.2.12 all announce Robin's server, so this Mac joins none of them. Some may be copies of the server. Choose the one that's yours.")
        XCTAssertEqual(FaultCard.words(.twoServers(addresses: (10..<22).map { "192.0.2.\($0)" }), server: "Robin's server", code: nil).title,
                       "12 machines answer as Robin's server")
        let summary = WorkerSummary.of(finding, server: "Robin's server", running: true, lastReached: nil, setUp: true)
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
        // Every step the installer reports, each failure, and Update
        // automatically off.
        typealias Update = (step: WorkerStatus.Update.Step?, failure: WorkerStatus.Update.Failure?, auto: Bool?)
        let updates: [Update] = [(nil, nil, nil), (.downloading, nil, nil), (.waitingForPlays, nil, nil), (.installing, nil, nil)]
            + WorkerStatus.Update.Failure.allCases.map { (.failed, $0, nil) } + [(nil, nil, false)]
        let updating: [UpdateStep: String] = [.getting: "Getting 3.3.1", .waitingForPlays: "Waiting for its plays to move",
                                              .installing: "Installing 3.3.1"]
        var named = Set<String>()
        for state in WorkerStatus.State.allCases {
            for error in [nil] + WorkerStatus.Fault.allCases {
                for update in updates {
                    for twins in [false, true] {
                        var status = self.status(state, error: error, server: "3.3.1", update: "3.3.1", step: update.step,
                                                 failure: update.failure, autoUpdate: update.auto)
                        if twins {
                            var copy = status.server!
                            copy.address = "http://192.0.2.11:27587"
                            status.servers = [status.server!, copy]
                        }
                        let page = SetupContext(step: .joining, appVersion: "3.3.0").page(for: status)
                        let summary = WorkerSummary.of(status, server: "Robin's server", running: true,
                                                       lastReached: nil, setUp: true, app: "3.3.0")
                        let fault: SetupFault? = if case .fault(let fault) = page { fault } else { nil }
                        let what = "\(state) \(String(describing: error)) \(update) twins \(twins)"
                        if let fault, let line = fault.inMenu {
                            XCTAssertEqual(summary.title, FaultCard.words(fault, server: "Robin's server", code: nil).title, what)
                            XCTAssertEqual(summary.detail, line.detail, what)
                            named.insert(summary.title)
                        }
                        if case .updating(_, let step) = page {
                            XCTAssertEqual(summary.title, updating[step], what)
                            XCTAssertEqual(summary.mark, .busy, what)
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
        XCTAssertTrue(named.contains("Robin's server is on 3.3.1"))
        XCTAssertTrue(named.isSuperset(of: updating.values))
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
            (.updating(version: "3.3.1", step: .getting), "Updating this Mac", "Updating this Mac"),
            (.fault(.removed), "Robin's server removed this Mac", "Robin's server removed this Mac"),
        ]
        for (page, title, announced) in expected {
            XCTAssertEqual(page.title(server: "Robin's server", code: nil), title)
            XCTAssertEqual(page.announcement(server: "Robin's server", code: nil), announced, "\(page)")
        }
    }

    /// Buttons and menu items that open or leave the server name it in
    /// title case; a name with its own capitals or marks stays as typed.
    func testTheServersNameOnButtons() throws {
        XCTAssertEqual(TitleCase.of("Robin's server"), "Robin's Server")
        XCTAssertEqual(TitleCase.of("Jo\u{2019}s laptop"), "Jo\u{2019}s Laptop")
        XCTAssertEqual(TitleCase.of("the server"), "the Server", "Open the Server…, before one is chosen")
        XCTAssertEqual(TitleCase.of("media server on the nas"), "Media Server on the Nas")
        for kept in ["nas-box", "studio 2", "macOS server", "mac.local", "NAS", ""] {
            XCTAssertEqual(TitleCase.of(kept).lowercased(), kept.lowercased())
        }
        XCTAssertEqual(TitleCase.of("nas-box"), "nas-box")
        XCTAssertEqual(TitleCase.of("studio 2"), "Studio 2")
        XCTAssertEqual(TitleCase.of("macOS server"), "macOS Server")

        // A long name is whole on every button but Settings' Leave, which
        // keeps its start and end, so the footer, as SwiftUI lays it out in
        // the grouped form, fits its 520 points.
        let long = "the robinson family's media server in the upstairs study"
        XCTAssertEqual(TitleCase.of(long), "the Robinson Family's Media Server in the Upstairs Study")
        XCTAssertEqual(TitleCase.of(String(repeating: "w", count: 64)).count, 64)
        XCTAssertEqual(TitleCase.short(long), "the Robinso…tairs Study")
        XCTAssertEqual(TitleCase.short(String(repeating: "w", count: 64)).count, TitleCase.longest)
        XCTAssertEqual(TitleCase.short("media server on the nas"), "Media Server on the Nas", "as long as it gets whole")
        XCTAssertEqual(TitleCase.short("robin's server"), "Robin's Server")
        XCTAssertEqual(FaultCard.words(.serverBehind(server: "3.2.3", mac: "3.3.0"), server: long, code: nil).fixes.map(\.label),
                       ["Open the Robinson Family's Media Server in the Upstairs Study"])
        let footer = HStack {
            Button("Show Logs") {}.fixedSize()
            Spacer()
            Button("Use as a Server…") {}.fixedSize()
            Button(role: .destructive) {} label: { Text("Leave \(TitleCase.short(long))…") }.fixedSize()
        }
        let width = NSHostingView(rootView: Form { footer }.formStyle(.grouped)).fittingSize.width
        XCTAssertLessThanOrEqual(width, 520, "\(width)")
        XCTAssertEqual(FaultCard.words(.serverBehind(server: "3.2.3", mac: "3.3.0"), server: "Robin's server", code: nil).fixes,
                       [FaultCard.Labelled(label: "Open Robin's Server", fix: .openServer)])
        // The sentences keep the name as the server gives it.
        XCTAssertTrue(FaultCard.words(.serverBehind(server: "3.2.3", mac: "3.3.0"), server: "Robin's server", code: nil)
            .text.hasPrefix("It's on 3.2.3 and this Mac on 3.3.0. Update Robin's server,"))
        let menu = try String(contentsOf: Self.sources.appendingPathComponent("WorkerMenu.swift"), encoding: .utf8)
        XCTAssertTrue(menu.contains(#"Button("Open \(TitleCase.of(worker.serverName))…")"#))
        let settings = try String(contentsOf: Self.sources.appendingPathComponent("SettingsWindow.swift"), encoding: .utf8)
        XCTAssertTrue(settings.contains(#"Text("Leave \(TitleCase.short(worker.serverName))…").lineLimit(1).truncationMode(.middle)"#),
                      "a wider name still loses its middle, not its end")
        XCTAssertTrue(settings.contains(#".accessibilityLabel("Leave \(TitleCase.of(worker.serverName))…")"#), "VoiceOver reads it whole")
    }

    private static let sources = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        .appendingPathComponent("Sources/WatchMyMedia")

    /// The state's dot, in the menu and Settings, as the menu colours it.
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
                                    .cantUpdate(version: "3.4.0", why: .turnedOff, retry: nil),
                                    .cantUpdate(version: "3.4.0", why: .notWritable, retry: nil),
                                    .cantUpdate(version: "3.4.0", why: .noInstaller, retry: nil),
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

    /// The installer's steps and failures, word for word: those it tries
    /// again by itself say when, with no button; the others say what to do.
    func testTheInstallersWords() throws {
        let now = try XCTUnwrap(Calendar.current.date(from: DateComponents(year: 2026, month: 12, day: 18, hour: 21, minute: 5)))
        let at = try XCTUnwrap(Calendar.current.date(from: DateComponents(year: 2026, month: 12, day: 18, hour: 22, minute: 5)))
        let clock = at.formatted(date: .omitted, time: .shortened)
        func words(_ why: UpdateHold, retry: Date? = at) -> FaultCard.Words {
            FaultCard.words(.cantUpdate(version: "3.3.1", why: why, retry: retry), server: "Robin's server", code: nil, now: now)
        }
        XCTAssertEqual(words(.notOut).text, "3.3.1 isn't out for Mac yet. This Mac looks for it again by itself at \(clock), installs it, and joins.")
        XCTAssertEqual(words(.download).text, "This Mac couldn't download 3.3.1. It tries again by itself at \(clock), or install 3.3.1 on this Mac yourself, and it joins.")
        XCTAssertEqual(words(.untrusted).text, "The copy of 3.3.1 this Mac downloaded wasn't signed by WatchMyMedia, so it wasn't installed. It tries again by itself at \(clock).")
        // The app refused the worker program in what it installed, and the
        // version before was put back.
        XCTAssertEqual(words(.helper).text, "The worker program in the copy of 3.3.1 this Mac installed wasn't signed by WatchMyMedia, so this Mac didn't run it and put back the version it had. It tries again by itself at \(clock).")
        XCTAssertEqual(SetupFault.cantUpdate(version: "3.3.1", why: .helper, retry: at).inMenu?.detail,
                       "The new version's worker program didn't check out · trying again")
        XCTAssertEqual(words(.plays).text, "The plays converting here didn't move to another machine within 30 minutes, so this Mac kept converting them. It tries again by itself at \(clock).")
        XCTAssertEqual(words(.system).text, "macOS didn't let this Mac install 3.3.1. It tries again by itself at \(clock), or install 3.3.1 on this Mac yourself, and it joins.")
        XCTAssertEqual(words(.failed, retry: nil).text, "This Mac couldn't install 3.3.1. It tries again by itself, or install 3.3.1 on this Mac yourself, and it joins.")
        // Waits, not problems: a version older than the feed keeps, as
        // against one not out yet, and too many installs lately, which says
        // when it tries again.
        XCTAssertEqual(UpdateHold(.notOut, detail: .tooOld), .tooOld)
        XCTAssertEqual(UpdateHold(.notOut), .notOut, "not out yet, or pulled")
        XCTAssertEqual(UpdateHold(.notOut, detail: .unknown), .notOut, "a detail this app doesn't know")
        XCTAssertEqual(UpdateHold(.download, detail: .tooOld), .download, "too_old goes with not_out alone")
        XCTAssertEqual(UpdateHold(.limit), .limit)
        // An install whose app started as another version: its own words,
        // not the generic failure's.
        XCTAssertEqual(WorkerStatus.Update.Failure(rawValue: "wrong_version"), .wrongVersion)
        XCTAssertEqual(UpdateHold(.wrongVersion), .wrongVersion)
        XCTAssertEqual(words(.wrongVersion).text,
                       "The copy of 3.3.1 this Mac installed reports itself as another version, so it can't join Robin's server with it. It tries again by itself at \(clock).")
        XCTAssertEqual(SetupFault.cantUpdate(version: "3.3.1", why: .wrongVersion, retry: at).inMenu?.detail,
                       "The new version reports itself as another · trying again")
        XCTAssertTrue(words(.tooOld).text.hasPrefix("3.3.1 is too old to download for this Mac."), words(.tooOld).text)
        XCTAssertTrue(words(.limit).text.contains("by itself at \(clock)"), words(.limit).text)
        // Waits, not faults: marked in the yellow of the menu's dot for the
        // same state, and every other reason as something to see to.
        for why in UpdateHold.allCases {
            let wait: Set<UpdateHold> = [.notOut, .tooOld, .limit, .plays]
            XCTAssertEqual(words(why).mark, wait.contains(why) ? .wait : .warning, "\(why)")
            let menu = try XCTUnwrap(SetupFault.cantUpdate(version: "3.3.1", why: why, retry: at).inMenu)
            XCTAssertEqual(words(why).mark == .wait, menu.mark == .busy, "the card and the menu agree: \(why)")
        }
        XCTAssertEqual(FaultCard.Mark.wait.symbol, "clock.fill")
        XCTAssertEqual(FaultCard.Mark.wait.color, Color(nsColor: WorkerSummary.Mark.busy.color))
        XCTAssertEqual(FaultCard.Mark.warning.color, .orange)
        XCTAssertEqual(FaultCard.Mark.problem.color, .red)
        for why in [UpdateHold.notOut, .tooOld, .limit, .download, .untrusted, .wrongVersion, .helper, .plays, .system, .failed] {
            XCTAssertEqual(words(why).title, "Robin's server is on 3.3.1")
            XCTAssertEqual(words(why).fixes, [], "it tries again by itself: \(why)")
        }
        // Installed by hand: never a password, only the way to get it.
        XCTAssertEqual(words(.notWritable), FaultCard.Words(title: "Robin's server is on 3.3.1",
            text: "Install the new version by hand. This account can't replace WatchMyMedia: another account installed it, or it's on another disk. Once this Mac has 3.3.1, it joins by itself.",
            mark: .warning, fixes: [FaultCard.Labelled(label: "Open Robin's Server", fix: .openServer)]))
        XCTAssertEqual(words(.noInstaller).fixes, [FaultCard.Labelled(label: "Open Robin's Server", fix: .openServer)])
        XCTAssertEqual(words(.turnedOff, retry: nil).fixes, [FaultCard.Labelled(label: "Turn On Update Automatically", fix: .turnOnUpdates)])

        XCTAssertEqual(SetupWindow.updating("3.3.1", step: .getting, server: "Robin's server"),
                       "Robin's server runs 3.3.1. This Mac installs it, opens again and asks to join by itself.")
        XCTAssertEqual(SetupWindow.updating("3.3.1", step: .waitingForPlays, server: "Robin's server"),
                       "Robin's server runs 3.3.1. This Mac installs it once the plays it's converting have moved to another machine.")
        XCTAssertEqual(SetupWindow.updating("3.3.1", step: .installing, server: "Robin's server"),
                       "Installing 3.3.1. WatchMyMedia opens again by itself in a moment.")
    }

    /// The refusals' and faults' words and buttons, word for word.
    /// This copy's worker program failed its check: the card says so in
    /// setup and at the top of Settings, with no button, and the menu's
    /// line says what happens next.
    /// The version installed failed its first start's check and the one
    /// before couldn't be put back: the program holds, still finding or
    /// waiting, and says so in its update. Setup, the top of Settings and
    /// the menu show that, not the state.
    func testAHeldPutBackShowsWhateverTheState() throws {
        let at = Date(timeIntervalSinceReferenceDate: 820_000_000)
        let now = at.addingTimeInterval(-600)
        let clock = FaultCard.time(at, now: now)
        for state in [WorkerStatus.State.finding, .waiting, .joined, .needsUpdate] {
            var held = status(state, code: "4F7K", update: "3.3.2", step: .failed, failure: .notSigned, retry: at)
            held.update?.detail = .putBack
            XCTAssertEqual(joining.page(for: held), .fault(.cantPutBack(version: "3.3.2", retry: at)), "\(state)")
            XCTAssertEqual(SetupFault.afterJoining(held), .cantPutBack(version: "3.3.2", retry: at), "\(state)")
            let menu = WorkerSummary.of(held, server: "Robin's server", running: true, lastReached: nil, setUp: true, app: "3.3.0")
            XCTAssertEqual(menu, WorkerSummary(mark: .problem, title: "WatchMyMedia 3.3.2 can't convert",
                                               detail: "Couldn't put back the version before · trying again", action: nil), "\(state)")
        }
        // Only with not_signed, failed and put_back.
        var other = status(.finding, update: "3.3.2", step: .failed, failure: .notSigned, retry: at)
        other.update?.detail = .helper
        XCTAssertEqual(joining.page(for: other), .asking)
        other.update?.detail = .putBack
        other.update?.state = .downloading
        XCTAssertEqual(joining.page(for: other), .asking)
        other.update?.state = .failed
        other.update?.error = .download
        XCTAssertEqual(joining.page(for: other), .asking)

        let words = FaultCard.words(.cantPutBack(version: "3.3.2", retry: at), server: "Robin's server", code: nil, now: now)
        XCTAssertEqual(words, FaultCard.Words(title: "WatchMyMedia 3.3.2 can't convert",
            text: "The copy of 3.3.2 this Mac installed didn't check out when it first started, and this Mac couldn't put back the version it had yet, so it doesn't convert. It tries again by itself at \(clock), or download WatchMyMedia again from watchmy.media, and replace this copy with it.",
            mark: .warning, fixes: []))
        XCTAssertTrue(FaultCard.words(.cantPutBack(version: "3.3.2", retry: nil), server: "Robin's server", code: nil, now: now).text
            .contains("It tries again by itself, or download"))
        // The program's own words for it.
        let update = try JSONDecoder().decode(WorkerStatus.Update.self, from: Data(#"{"version":"3.3.2","state":"failed","error":"not_signed","detail":"put_back"}"#.utf8))
        XCTAssertEqual(update.detail, .putBack)
    }

    func testARefusedProgramsWords() {
        let back = FaultCard.words(.notOurs(puttingBack: true), server: "Robin's server", code: nil)
        XCTAssertEqual(back, FaultCard.Words(title: "This copy of WatchMyMedia can't convert",
            text: "Its worker program wasn't signed by WatchMyMedia, so this Mac didn't run it. WatchMyMedia puts back the version it had before, and opens again by itself.",
            mark: .wait, fixes: []))
        let none = FaultCard.words(.notOurs(puttingBack: false), server: "Robin's server", code: nil)
        XCTAssertEqual(none, FaultCard.Words(title: "This copy of WatchMyMedia can't convert",
            text: "Its worker program wasn't signed by WatchMyMedia, so this Mac doesn't run it. Download WatchMyMedia again from watchmy.media, and replace this copy with it.",
            mark: .problem, fixes: []))
        XCTAssertTrue(SetupFault.notOurs(puttingBack: false).outlastsSetup)
        XCTAssertEqual(SetupFault.notOurs(puttingBack: true).inMenu?.mark, .busy)
        XCTAssertEqual(SetupFault.notOurs(puttingBack: true).inMenu?.detail, "Putting back the version before")
        XCTAssertEqual(SetupFault.notOurs(puttingBack: false).inMenu?.mark, .problem)
        XCTAssertEqual(SetupFault.notOurs(puttingBack: false).inMenu?.detail, "Download WatchMyMedia again")
        // Over whatever the program last said, everywhere it shows.
        let joined = status(.joined)
        XCTAssertEqual(SetupContext(step: .joining, program: .notOurs(puttingBack: false)).page(for: joined), .fault(.notOurs(puttingBack: false)))
        XCTAssertEqual(SetupFault.afterJoining(joined, program: .notOurs(puttingBack: true)), .notOurs(puttingBack: true))
        XCTAssertNil(SetupFault.afterJoining(joined))
        let summary = WorkerSummary.inSettings(joined, server: "Robin's server", running: true, lastReached: nil, setUp: true,
                                               program: .notOurs(puttingBack: true))
        XCTAssertEqual(summary, WorkerSummary(mark: .busy, title: "This copy of WatchMyMedia can't convert",
                                              detail: "Putting back the version before", action: nil))
    }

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

        // A problem, red as the menu's dot for it, with the address it
        // names set as code; as is the copy's address.
        XCTAssertEqual(proxied.code, ["192.0.2.10:27587"])
        let changed = words(.serverChanged(host: "192.0.2.10"))
        XCTAssertEqual(changed.mark, .problem)
        XCTAssertEqual(changed.code, ["192.0.2.10"])
        XCTAssertEqual(words(.serverChanged(host: nil)).code, [])
        XCTAssertEqual(words(.duplicate(from: "192.0.2.40")).mark, .problem)
        XCTAssertEqual(words(.duplicate(from: "192.0.2.40")).code, ["192.0.2.40"])
        // The card draws its text so.
        let setup = try String(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/WatchMyMedia/SetupWindow.swift"), encoding: .utf8)
        XCTAssertTrue(setup.contains("Text(Self.styled(words))"))
        let styled = FaultCard.styled(words(.duplicate(from: "192.0.2.40")))
        let runs = styled.runs.map { (String(styled[$0.range].characters), $0.inlinePresentationIntent) }
        XCTAssertEqual(runs.filter { $0.1 == .code }.map(\.0), ["192.0.2.40"])
        let twins = FaultCard.styled(FaultCard.words(.twoServers(addresses: ["192.0.2.10", "192.0.2.11"]), server: "Robin's server", code: nil))
        XCTAssertEqual(twins.runs.filter { $0.inlinePresentationIntent == .code }.map { String(twins[$0.range].characters) },
                       ["192.0.2.10", "192.0.2.11"])
        // Each where it stands, one the start of another included.
        func code(_ styled: AttributedString) -> [String] {
            styled.runs.filter { $0.inlinePresentationIntent == .code }.map { String(styled[$0.range].characters) }
        }
        let prefix = FaultCard.styled(FaultCard.words(.twoServers(addresses: ["192.0.2.10", "192.0.2.1"]), server: "Robin's server", code: nil))
        XCTAssertEqual(code(prefix), ["192.0.2.10", "192.0.2.1"])
        XCTAssertEqual(String(prefix.characters), "Machines at 192.0.2.10 and 192.0.2.1 both announce Robin's server, so this Mac joins neither. One may be a copy of the server. Choose the one that's yours.")
        let twice = FaultCard.styled(FaultCard.Words(title: "", text: "Open 192.0.2.1, not 192.0.2.10 or 192.0.2.1.", mark: .problem, fixes: [],
                                                     code: ["192.0.2.1"]))
        XCTAssertEqual(code(twice), ["192.0.2.1", "192.0.2.1"])
        let inside = FaultCard.styled(FaultCard.Words(title: "", text: "Not 110.0.0.1, but 10.0.0.1.", mark: .problem, fixes: [], code: ["10.0.0.1"]))
        XCTAssertEqual(code(inside), ["10.0.0.1"], "not the end of another")
        XCTAssertEqual(String(inside[inside.runs.first { $0.inlinePresentationIntent == .code }!.range].characters), "10.0.0.1")
        XCTAssertNil(inside.runs.first!.inlinePresentationIntent, "110.0.0.1 is plain")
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
    }

    /// Only a server below the floor can't be picked: from the floor up,
    /// older or newer than this Mac, the Mac moves to its version.
    func testOnlyAServerBelowTheFloorCantBePicked() {
        XCTAssertTrue(Versions.serverIsBehind("3.2.3"))
        XCTAssertTrue(Versions.serverIsBehind("3.2.9-rc.1"))
        XCTAssertFalse(Versions.serverIsBehind("3.3.0"))
        XCTAssertFalse(Versions.serverIsBehind("3.3.1"))
        XCTAssertFalse(Versions.serverIsBehind("dev"), "a development server isn't judged")
        // Nor one whose version isn't a release's, as the server's floor
        // package reads one: a build between tags, or a leading zero.
        for development in ["3.2.3-87-ge202da4c", "3.2.3-87-ge202da4c-dirty", "02.9.0", "3.02.0", "3.2.9-rc.01"] {
            XCTAssertFalse(Versions.serverIsBehind(development), development)
        }
        XCTAssertTrue(Versions.installable("3.3.0"))
        XCTAssertTrue(Versions.installable("3.4.0-beta.1"))
        XCTAssertTrue(Versions.installable("3.3.0-beta.1"), "a pre-release of the floor's own version, as the server's floor package counts it")
        XCTAssertFalse(Versions.serverIsBehind("3.3.0-rc.1"))
        XCTAssertFalse(Versions.installable("3.2.9"))
        XCTAssertFalse(Versions.installable("3.2.9-rc.1"))
        XCTAssertFalse(Versions.installable("dev"))
        // A release's tag form too, as the installer takes it.
        XCTAssertTrue(Versions.installable("v3.3.1"))
        XCTAssertTrue(Versions.installable("v3.4.0-beta.1"))
        XCTAssertTrue(Versions.installable("3.3.123456789"), "nine digits")
        XCTAssertTrue(Versions.isRelease("3.4.0-rc.123456789"))
        XCTAssertFalse(Versions.installable("v3.2.9"))
        XCTAssertTrue(Versions.serverIsBehind("v3.2.9"))
        XCTAssertFalse(Versions.serverIsBehind("v3.3.0"))
        // Only what a release's version looks like, as the installer checks it.
        for odd in ["vv3.3.1", "V3.3.1", "3.3.1+build", " 3.3.1", "3.3", "3.3.1-nightly.1", "3.3.1-beta", "v",
                    "03.3.0", "3.03.0", "3.3.00", "3.3.0-beta.01", "v03.3.1",
                    // Past nine digits, which the server's floor package takes for no release's.
                    "3.3.1234567890", "1234567890.3.0", "3.1234567890.0", "3.4.0-beta.1234567890"] {
            XCTAssertFalse(Versions.installable(odd), odd)
            XCTAssertFalse(Versions.isRelease(odd), odd)
        }
        for release in ["3.3.0", "3.10.0", "10.0.0", "3.3.10", "3.4.0-rc.10", "3.4.0-beta.0", "v3.3.0"] {
            XCTAssertTrue(Versions.isRelease(release), release)
        }
        XCTAssertEqual(Versions.bare("v3.3.1"), "3.3.1")
        XCTAssertEqual(Versions.bare("3.3.1"), "3.3.1")
        XCTAssertEqual(Versions.bare("vv3.3.1"), "v3.3.1", "one v only")
    }

    /// The floor is the server's: its tests' copy for the apps holds it
    /// exactly as the server's test requires, one release version with no
    /// pre-release and a newline, so a copy changed on its way here (with
    /// a carriage return, say) fails rather than passing trimmed.
    func testTheFloorIsTheServers() throws {
        let floor = String(decoding: try serverTestdata("worker-floor.txt"), as: UTF8.self)
        XCTAssertEqual(floor, Versions.floor + "\n", "worker-floor.txt holds one release version and a newline")
        XCTAssertTrue(Versions.isRelease(Versions.floor), "a release's version")
        XCTAssertFalse(Versions.floor.contains("-"), "with no pre-release")
    }

    /// What the bundle says about updates and its helpers: Sparkle's own
    /// question about background checks and installs, as on main, updates
    /// verified before they're unpacked, and each helper signed with a
    /// fixed identifier.
    func testTheBundlesUpdateAndSigningSettings() throws {
        let macos = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let info = try XCTUnwrap(try PropertyListSerialization.propertyList(
            from: Data(contentsOf: macos.appendingPathComponent("Info.plist")), format: nil) as? [String: Any])
        XCTAssertEqual(info["SUVerifyUpdateBeforeExtraction"] as? Bool, true)
        let choices = ["SUEnableAutomaticChecks", "SUAutomaticallyUpdate"]
        let script = try String(contentsOf: macos.appendingPathComponent("build-app.sh"), encoding: .utf8)
        for choice in choices {
            XCTAssertNil(info[choice])
            XCTAssertFalse(script.contains(choice))
        }
        XCTAssertTrue(script.contains(#"sign --identifier "media.watchmy.WatchMyMedia.$tool" "$app/Contents/Helpers/$tool""#))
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

    /// A name is what the server's CheckWorkerName takes, or nothing.
    func testWorkerNames() {
        XCTAssertEqual(WorkerController.workerName("Robin's Mac mini"), "Robin's Mac mini")
        XCTAssertEqual(WorkerController.workerName("a/b\\c"), "a-b-c")
        XCTAssertEqual(WorkerController.workerName(String(repeating: "x", count: 80))?.count, 64)
        for refused in ["add", "Requests", "  ", "", ".", "...", " .. ", "\u{202E}", "\u{200B}\u{0007}"] {
            XCTAssertNil(WorkerController.workerName(refused), refused.debugDescription)
        }
        XCTAssertEqual(WorkerController.workerName("v1.2"), "v1.2", "dots with more")
        // The server counts runes: 64 scalars at most, cut between letters.
        let accented = WorkerController.workerName(String(repeating: "e\u{301}", count: 64))
        XCTAssertEqual(accented?.unicodeScalars.count, 64)
        XCTAssertEqual(accented?.count, 32)
        XCTAssertEqual(WorkerController.workerName("x" + String(repeating: "e\u{301}", count: 40))?.unicodeScalars.count, 63,
                       "an accent isn't cut from its letter")
        // Only what prints: a no-break space is a plain one, and format
        // characters such as a direction override go.
        XCTAssertEqual(WorkerController.workerName("Robin\u{00A0}Mac"), "Robin Mac")
        XCTAssertEqual(WorkerController.workerName("Mac\u{202E}oidutS\u{2066}"), "MacoidutS")
        XCTAssertEqual(WorkerController.workerName("Tab\there"), "Tabhere")
        for name in ["Robin\u{00A0}Mac", "Mac\u{202E}oidutS", String(repeating: "e\u{301}", count: 64), "日本のMac", "Mac 🎬"] {
            let clean = try? XCTUnwrap(WorkerController.workerName(name))
            XCTAssertTrue(clean?.unicodeScalars.allSatisfy(StatedText.prints) ?? false, name.debugDescription)
        }
    }

    /// What prints, as Go's unicode.IsPrint takes it.
    func testWhatPrints() {
        for scalar: Unicode.Scalar in ["a", "Z", "é", "\u{301}", "5", "!", "€", "🎬", " ", "日"] {
            XCTAssertTrue(StatedText.prints(scalar), "\(scalar.value)")
        }
        for scalar: Unicode.Scalar in ["\u{0}", "\t", "\n", "\u{7F}", "\u{A0}", "\u{200B}", "\u{200E}", "\u{202E}", "\u{2066}",
                                       "\u{61C}", "\u{FEFF}", "\u{E000}", "\u{2028}"] {
            XCTAssertFalse(StatedText.prints(scalar), "\(scalar.value)")
        }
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

    /// What a server announces is shown as it prints: a direction override
    /// in its name or model would make a row read as something else.
    func testAnAnnouncementShowsOnlyWhatPrints() throws {
        let found = try XCTUnwrap(ServerBrowser.server(name: "Robin\u{202E}revres", host: .ipv4(IPv4Address("192.0.2.10")!), port: 27587,
                                                       txt: ["id": "x", "version": "3.3.0", "model": "Mac\u{202E}oidutS\u{200B}"]))
        XCTAssertEqual(found.name, "Robinrevres")
        XCTAssertEqual(found.model, "MacoidutS")
        XCTAssertEqual(found.detail, "MacoidutS · 192.0.2.10")
        XCTAssertEqual(found.id, "Robin\u{202E}revres", "told apart by the announcement's own name")
        let blank = try XCTUnwrap(ServerBrowser.server(name: "\u{202E}\u{2066}", host: .ipv4(IPv4Address("192.0.2.11")!), port: 27587, txt: [:]))
        XCTAssertEqual(blank.name, "192.0.2.11", "a name that doesn't print shows the address")
    }

    /// A listed server is found again when its TXT record changes, as an
    /// update's version does, or when the browse says it changed, as one
    /// that moved does; one that hasn't changed isn't.
    func testAChangedAnnouncementIsFoundAgain() {
        let txt = ["id": "srv", "version": "3.3.0"]
        let newer = ["id": "srv", "version": "3.3.1"]
        func again(_ seen: [String: [String: String]], known: Set<String> = ["Robin's Server"], moved: Set<String> = []) -> Set<String> {
            ServerBrowser.toResolve(seen: seen, known: known, resolvedWith: ["Robin's Server": txt], moved: moved)
        }
        XCTAssertEqual(again(["Robin's Server": txt]), [])
        XCTAssertEqual(again(["Robin's Server": newer]), ["Robin's Server"])
        XCTAssertEqual(again(["Robin's Server": txt], moved: ["Robin's Server"]), ["Robin's Server"])
        XCTAssertEqual(again(["Robin's Server": txt, "Cellar": [:]]), ["Cellar"], "a new one")
        XCTAssertEqual(again(["Robin's Server": txt], known: []), ["Robin's Server"], "one whose last try failed")
    }

    /// The browse finds again what changed, as the browse reports it, and
    /// leaves what didn't.
    @MainActor
    func testTheBrowseFindsAgainWhatChanged() throws {
        var connected: [String] = []
        let browser = ServerBrowser(begin: { _ in }, connect: { connection in
            if case .service(let name, _, _, _) = connection.endpoint { connected.append(name) }
        })
        func announce(_ version: String) -> [String: ServerBrowser.Announcement] {
            ["Robin's Server": (.service(name: "Robin's Server", type: "_watchmymedia._tcp", domain: "local.", interface: nil),
                                ["id": "srv", "version": version])]
        }
        browser.changed(announce("3.3.0"), moved: [])
        XCTAssertEqual(connected, ["Robin's Server"])
        browser.changed(announce("3.3.0"), moved: [])
        XCTAssertEqual(connected.count, 1, "nothing changed")
        browser.changed(announce("3.3.1"), moved: [])
        XCTAssertEqual(connected.count, 2, "its TXT record changed")
        browser.changed(announce("3.3.1"), moved: ["Robin's Server"])
        XCTAssertEqual(connected.count, 3, "the browse says it changed")
        XCTAssertEqual(browser.finding, ["Robin's Server"])
        browser.changed([:], moved: [])
        XCTAssertEqual(browser.finding, [], "gone, its look-up stops")
        browser.changed(announce("3.3.1"), moved: [])
        XCTAssertEqual(connected.count, 4, "gone and back")
        browser.stop()
        // The browse's handler passes on what it says changed.
        let source = try String(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/WatchMyMedia/ServerBrowser.swift"), encoding: .utf8)
        XCTAssertTrue(source.contains("self?.changed(Self.seen(results.map { ($0.endpoint, $0.metadata) }), moved: Self.moved(changes.compactMap(\\.changedService)))"))
    }

    /// The browse's results are read by announced name with their TXT
    /// records, and a change counts unless the browse calls it identical.
    func testTheBrowseReadsItsResults() {
        let robin = NWEndpoint.service(name: "Robin's Server", type: "_watchmymedia._tcp", domain: "local.", interface: nil)
        let seen = ServerBrowser.seen([(robin, .bonjour(NWTXTRecord(["id": "srv", "version": "3.3.0"]))),
                                       (.hostPort(host: "192.0.2.1", port: 27587), .none)])
        XCTAssertEqual(Array(seen.keys), ["Robin's Server"], "only announcements")
        XCTAssertEqual(seen["Robin's Server"]?.txt, ["id": "srv", "version": "3.3.0"])
        XCTAssertEqual(seen["Robin's Server"]?.endpoint, robin)
        XCTAssertEqual(ServerBrowser.seen([(robin, .none)])["Robin's Server"]?.txt, [:])
        XCTAssertEqual(ServerBrowser.moved([(robin, .identical)]), [])
        XCTAssertEqual(ServerBrowser.moved([(robin, .metadataChanged)]), ["Robin's Server"])
        XCTAssertEqual(ServerBrowser.moved([(robin, .interfaceAdded)]), ["Robin's Server"])
        XCTAssertEqual(ServerBrowser.moved([(.hostPort(host: "192.0.2.1", port: 27587), .metadataChanged)]), [])
    }

    /// A change to an announcement's TXT record reaches the browse as a
    /// change it reads, over Bonjour itself: a listener announces a
    /// service of the test's own type, on this Mac alone, and changes its
    /// record. Skipped only where this Mac can't announce or see one.
    @MainActor func testTheBrowseSeesATXTRecordChange() async throws {
        let type = "_wmm-test._tcp"
        let name = "WatchMyMedia test \(UUID().uuidString.prefix(8))"
        func service(_ version: String) -> NWListener.Service {
            NWListener.Service(name: name, type: type, domain: "local.", txtRecord: NWTXTRecord(["version": version]))
        }
        let local = NWParameters.tcp
        local.requiredInterfaceType = .loopback
        let listener = try NWListener(using: local)
        listener.service = service("3.3.0")
        listener.newConnectionHandler = { $0.cancel() }
        let announced = expectation(description: "announced")
        announced.assertForOverFulfill = false
        listener.serviceRegistrationUpdateHandler = { if case .add = $0 { announced.fulfill() } }
        listener.start(queue: .main)
        defer { listener.cancel() }
        guard await XCTWaiter().fulfillment(of: [announced], timeout: 10) == .completed else {
            throw XCTSkip("This Mac didn't announce a service over Bonjour")
        }

        let seen = expectation(description: "seen")
        seen.assertForOverFulfill = false
        let moved = expectation(description: "changed")
        moved.assertForOverFulfill = false
        final class Seen { var txt: [String: String]? }
        let record = Seen()
        let browser = NWBrowser(for: .bonjourWithTXTRecord(type: type, domain: nil), using: local)
        browser.browseResultsChangedHandler = { results, changes in
            MainActor.assumeIsolated {
                record.txt = ServerBrowser.seen(results.map { ($0.endpoint, $0.metadata) })[name]?.txt
                if record.txt != nil { seen.fulfill() }
                if ServerBrowser.moved(changes.compactMap(\.changedService)).contains(name) { moved.fulfill() }
            }
        }
        browser.start(queue: .main)
        defer { browser.cancel() }
        guard await XCTWaiter().fulfillment(of: [seen], timeout: 10) == .completed else {
            throw XCTSkip("This Mac didn't see its own Bonjour announcement")
        }
        let first = record.txt
        XCTAssertEqual(first, ["version": "3.3.0"])

        listener.service = service("3.4.0")
        await fulfillment(of: [moved], timeout: 10)
        let changed = record.txt
        XCTAssertEqual(changed, ["version": "3.4.0"])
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
    private func summary(_ state: WorkerStatus.State, plays: Int = 0, update: String? = nil, step: WorkerStatus.Update.Step? = nil,
                         failure: WorkerStatus.Update.Failure? = nil, detail: WorkerStatus.Update.Detail? = nil, autoUpdate: Bool? = nil,
                         error: WorkerStatus.Fault? = nil, inSettings: Bool = false) -> WorkerSummary {
        let status = WorkerStatus(rev: 1, state: state,
            server: WorkerStatus.Server(id: "srv", name: "Robin's server", address: "http://192.0.2.10:27587", version: update ?? "3.3.0"),
            code: "4F7K", expiresAt: nil, plays: plays, maxPlays: 0, measuredPlays: 7, paused: state == .paused,
            name: "Robin's Mac mini", encoder: "h264_videotoolbox", gpu: nil, error: error,
            update: update.map { WorkerStatus.Update(version: $0, state: step, error: failure, detail: detail) }, autoUpdate: autoUpdate)
        return inSettings
            ? WorkerSummary.inSettings(status, server: "Robin's server", running: true, lastReached: nil, setUp: true, app: "3.3.0")
            : WorkerSummary.of(status, server: "Robin's server", running: true, lastReached: nil, setUp: true, app: "3.3.0")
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
        XCTAssertEqual(summary(.unreachable).title, "Can't reach Robin's server")
        XCTAssertEqual(summary(.unreachable).action, .tryNow)
        XCTAssertEqual(summary(.removed).title, "Robin's server removed this Mac")
        XCTAssertEqual(summary(.removed, error: .unknown).title, "Robin's server no longer lets this Mac in")
        XCTAssertFalse(summary(.turnedAway).detail.contains("Settings"), "Settings has no Ask Again")
    }

    /// The installer's steps, as it reports them, and why it holds back:
    /// each said apart, in the menu as setup says it. While it waits for
    /// the plays and installs, Pause is shown but not now.
    func testMenuUpdates() {
        XCTAssertEqual(summary(.needsUpdate, update: "3.3.1"),
            WorkerSummary(mark: .busy, title: "Getting 3.3.1", detail: "Robin's server runs 3.3.1", action: nil))
        XCTAssertEqual(summary(.needsUpdate, plays: 2, update: "3.3.1", step: .waitingForPlays),
            WorkerSummary(mark: .busy, title: "Waiting for its plays to move", detail: "Then it installs 3.3.1", action: .pauseUnavailable))
        XCTAssertEqual(summary(.needsUpdate, update: "3.3.1", step: .installing),
            WorkerSummary(mark: .busy, title: "Installing 3.3.1", detail: "Opens again by itself", action: .pauseUnavailable))
        XCTAssertEqual(summary(.needsUpdate, update: "3.3.0"), summary(.needsUpdate, update: "3.3.0", step: .downloading))
        let held: [(WorkerStatus.Update.Failure?, Bool?, String)] = [
            (.notOut, nil, "3.3.1 isn't out for Mac yet · looking again"),
            (.limit, nil, "Installed several versions lately · waiting"),
            (.download, nil, "Couldn't download 3.3.1 · trying again"),
            (.signature, nil, "The download didn't check out · trying again"),
            (.notSigned, nil, "The download didn't check out · trying again"),
            (.notWritable, nil, "Install 3.3.1 by hand"),
            (.plays, nil, "Its plays didn't move in time · trying again"),
            (.system, nil, "macOS didn't let it install · trying again"),
            (.noInstaller, nil, "This Mac can't get 3.3.1 by itself"),
            (.failed, nil, "Couldn't install 3.3.1 · trying again"),
            (.download, false, "Update automatically is off"),
        ]
        for (failure, auto, detail) in held {
            let line = summary(.needsUpdate, update: "3.3.1", step: .failed, failure: failure, autoUpdate: auto)
            XCTAssertEqual(line.title, "Robin's server is on 3.3.1")
            XCTAssertEqual(line.detail, detail, "\(String(describing: failure)) \(String(describing: auto))")
        }
        for wait in [WorkerStatus.Update.Failure.notOut, .limit, .plays] {
            XCTAssertEqual(summary(.needsUpdate, update: "3.3.1", step: .failed, failure: wait).mark, .busy, wait.rawValue)
        }
        // Too old for the feed: a wait as well, said as such.
        XCTAssertEqual(summary(.needsUpdate, update: "3.3.1", step: .failed, failure: .notOut, detail: .tooOld),
            WorkerSummary(mark: .busy, title: "Robin's server is on 3.3.1", detail: "3.3.1 is too old to download for Mac", action: nil))
        XCTAssertEqual(summary(.needsUpdate, update: "3.3.1", step: .failed, failure: .download).mark, .problem)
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
