import Foundation
import Testing
@testable import WMMPlayback
import WMMModel

/// The person's highest quality (API level 38): the player's menu offers
/// nothing above it, and a saved quality above it asks for it.
@MainActor
@Suite struct QualityCapTests {
    private let request = PlayRequest(fileID: 1, startMs: 0, title: "Harbor Lights")
    private func servers() -> TestServers {
        TestServers(baseURL: url("http://srv"), local: nil, apiLevel: ServerFeatures.Level.viewingLimits)
    }

    @Test func theMenuAndTheRequestStopAtThePersonsQuality() async {
        let h = Harness(quality: .uhd, servers: servers(), cap: .hd)
        await h.start(request, decision())
        #expect(h.state.qualities == [.auto, .original, .hd, .sd, .low])
        #expect(h.state.quality == .hd)
        #expect(h.gateway.decisions.last?.quality == .hd)
        #expect(h.gateway.decisions.last?.profile.maxHeight == 720)
        #expect(h.prefs.quality == .uhd, "what was saved stays, for other servers and for when the limit is lifted")
    }

    @Test func automaticAndOriginalStay() async {
        let h = Harness(quality: .original, servers: servers(), cap: .sd)
        await h.start(request, decision())
        #expect(h.state.quality == .original)
        #expect(h.state.qualities == [.auto, .original, .sd, .low])
    }

    @Test func noCapOffersEverything() async {
        let h = Harness(quality: .uhd, servers: servers())
        await h.start(request, decision())
        #expect(h.state.qualities == StreamQuality.allCases)
        #expect(h.state.quality == .uhd)
    }
}
