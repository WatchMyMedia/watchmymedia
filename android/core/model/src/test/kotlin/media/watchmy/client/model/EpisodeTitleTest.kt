package media.watchmy.client.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

// The same cases as the web's and the Apple apps' tests of this rule.
class EpisodeTitleTest {
    @Test
    fun keepsARealTitle() {
        assertEquals("The Long Dark", ownEpisodeTitle("The Long Dark", 7))
        assertEquals("Squall Line", ownEpisodeTitle("  Squall Line ", 8))
    }

    @Test
    fun dropsTheEpisodeNTmdbGivesAnEpisodeBeforeItHasATitle() {
        assertEquals("", ownEpisodeTitle("Episode 3", 3))
        assertEquals("", ownEpisodeTitle("episode 03", 3))
        assertEquals("", ownEpisodeTitle(" Episode  3 ", 3))
    }

    @Test
    fun keepsEpisodeNForAnotherNumberWhichSaysSomethingTheNumberDoesnt() {
        assertEquals("Episode 27", ownEpisodeTitle("Episode 27", 3))
        assertEquals("Episode 3", ownEpisodeTitle("Episode 3", null))
    }

    @Test
    fun keepsTitlesThatOnlyStartOrEndWithIt() {
        assertEquals("Episode 3: The Return", ownEpisodeTitle("Episode 3: The Return", 3))
        assertEquals("The Last Episode 3", ownEpisodeTitle("The Last Episode 3", 3))
    }

    @Test
    fun givesNothingForNoTitle() {
        assertEquals("", ownEpisodeTitle(null, 3))
        assertEquals("", ownEpisodeTitle("", 3))
    }

    @Test
    fun codeAndTitleSayTheNumberOnce() {
        assertEquals("S03 E07 · The Long Dark", episodeCodeTitle(3, 7, "The Long Dark"))
        assertEquals("S03 E03", episodeCodeTitle(3, 3, "Episode 3"))
        assertEquals("S03 E03", episodeCodeTitle(3, 3, ""))
        assertEquals("S03 E03 · Episode 27", episodeCodeTitle(3, 3, "Episode 27"))
    }

    @Test
    fun continueSubtitleDropsOnlyANumberedTitle() {
        assertEquals("S03E03", continueSubtitle("S03E03 Episode 3", 3))
        assertEquals("S03E07 The Long Dark", continueSubtitle("S03E07 The Long Dark", 7))
        assertEquals("S03E03 Episode 27", continueSubtitle("S03E03 Episode 27", 3))
        assertEquals("S03E03", continueSubtitle("S03E03 ", 3))
        assertEquals("S02 E04", continueSubtitle("S02 E04 · Episode 4", 4))
        assertEquals("2019", continueSubtitle("2019", null))
        assertNull(continueSubtitle(null, 3))
    }
}
