import Foundation
import Testing
import WMMModel

/// The person's highest quality (API level 38): what the pickers offer and
/// ask for, as android/core/model/.../QualityCapTest.kt.
@Suite struct QualityCapTests {
    private let level = ServerFeatures.Level.viewingLimits

    @Test func eachAccountValueIsAStep() {
        #expect(StreamQuality.cap(of: "4K", apiLevel: level) == .uhd)
        #expect(StreamQuality.cap(of: "1080p", apiLevel: level) == .fullHD)
        #expect(StreamQuality.cap(of: "720p", apiLevel: level) == .hd)
        #expect(StreamQuality.cap(of: "SD", apiLevel: level) == .sd)
        #expect(StreamQuality.cap(of: nil, apiLevel: level) == nil, "no limit")
        #expect(StreamQuality.cap(of: "8K", apiLevel: level) == nil, "a value this app doesn't know: the server caps the play")
        #expect(StreamQuality.cap(of: "720p", apiLevel: level - 1) == nil, "an older server")
        #expect(StreamQuality.cap(of: "720p", apiLevel: nil) == nil)
    }

    @Test func thePlayersMenuStopsAtTheCapAndKeepsAutomaticAndOriginal() {
        #expect(StreamQuality.offered(apiLevel: level, cap: .hd) == [.auto, .original, .hd, .sd, .low])
        #expect(StreamQuality.offered(apiLevel: level, cap: .sd) == [.auto, .original, .sd, .low])
        #expect(StreamQuality.offered(apiLevel: level, cap: .uhd) == StreamQuality.allCases)
        #expect(StreamQuality.offered(apiLevel: level, cap: nil) == StreamQuality.allCases)
        #expect(StreamQuality.offered(apiLevel: 2, cap: .fullHD) == [.original, .fullHD, .hd, .sd, .low])
    }

    @Test func aSavedQualityAboveTheCapAsksForTheCap() {
        #expect(StreamQuality.uhd.within(.hd) == .hd)
        #expect(StreamQuality.fullHD.within(.hd) == .hd)
        #expect(StreamQuality.hd.within(.hd) == .hd)
        #expect(StreamQuality.sd.within(.hd) == .sd)
        #expect(StreamQuality.auto.within(.sd) == .auto)
        #expect(StreamQuality.original.within(.sd) == .original)
        #expect(StreamQuality.uhd.within(nil) == .uhd)
    }

    @Test func downloadsStopAtTheCap() {
        #expect(DownloadQuality.offered(cap: .uhd) == DownloadQuality.allCases)
        #expect(DownloadQuality.offered(cap: .fullHD) == DownloadQuality.allCases)
        #expect(DownloadQuality.offered(cap: .hd) == [.original, .p720, .p480])
        #expect(DownloadQuality.offered(cap: .sd) == [.original, .p480])
        #expect(DownloadQuality.offered(cap: nil) == DownloadQuality.allCases)
        #expect(DownloadQuality.p1080.within(.hd) == .p720)
        #expect(DownloadQuality.p1080.within(.sd) == .p480)
        #expect(DownloadQuality.p720.within(.low) == .p480, "nothing lower: the lowest step")
        #expect(DownloadQuality.original.within(.sd) == .original)
    }

    @Test func aPlanLeavesOutWhatIsAboveTheCapAndASavedQualityFallsToTheNextStepDown() {
        let plan = DownloadPlan(fileID: 1, durationMs: 1, options: DownloadQuality.allCases.map {
            DownloadOption(quality: $0, mode: $0 == .original ? .direct : .transcode, protocol: $0 == .original ? .file : .hls, sizeBytes: 1, estimated: $0 != .original)
        })
        let capped = plan.within(.hd)
        #expect(capped.options.map(\.quality) == [.original, .p720, .p480])
        #expect(capped.option(.p1080)?.quality == .p720, "a saved 1080p downloads at 720p, not Original")
        #expect(capped.option(.original)?.quality == .original)
        #expect(plan.within(nil) == plan)
        #expect(plan.option(.p720)?.quality == .p720)
    }
}
