import Testing
import WMMModel

@Suite struct ChapterTests {
    let chapters = [Chapter(startMs: 0, name: "Cold open"), Chapter(startMs: 250_000), Chapter(startMs: 760_000, name: "The lamp room")]

    @Test func theChapterPlayingIsTheLastToHaveStarted() {
        #expect(chapters.chapter(atMs: 0) == chapters[0])
        #expect(chapters.chapter(atMs: 249_999) == chapters[0])
        #expect(chapters.chapter(atMs: 250_000) == chapters[1], "a chapter starts at its own start")
        #expect(chapters.chapter(atMs: 3_000_000) == chapters[2], "the last runs to the end")
    }

    @Test func beforeTheFirstChapterStartsThereIsNone() {
        let late = [Chapter(startMs: 30_000, name: "Titles")]
        #expect(late.chapter(atMs: 29_999) == nil)
        #expect([Chapter]().chapter(atMs: 10) == nil)
    }
}
