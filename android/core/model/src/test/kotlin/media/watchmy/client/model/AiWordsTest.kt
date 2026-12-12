package media.watchmy.client.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZoneOffset

/** The words the AI features' screens draw on the phone, the tablet and the TV. */
class AiWordsTest {
    private val zone: ZoneId = ZoneOffset.UTC
    private val friday = LocalDate.of(2026, 12, 11)
    private val now = friday.atTime(19, 30).atZone(zone).toInstant().toEpochMilli()
    private val day = 24 * 60 * 60 * 1000L

    @Test
    fun `Settings says whose key is in use, and nothing while AI isn't shown`() {
        assertEquals("On · your own key", aiSettingsLine(AiState.Own))
        assertEquals("On · the server’s key", aiSettingsLine(AiState.Server))
        assertEquals("Your key isn’t working", aiSettingsLine(AiState.Failing))
        assertEquals("Needs a key of your own", aiSettingsLine(AiState.NoKey))
        assertNull(aiSettingsLine(AiState.Off))
        assertNull(aiSettingsLine(AiState.NoAccess))
    }

    @Test
    fun `the TV's lede names the key, and its switches come in the boards' order`() {
        val key = AiKeyInUse(true, "anthropic", "Anthropic", "Claude Opus 5.5")
        val own = MyAi(AiStatus(AiState.Own, key = key))
        assertEquals("On for you, using your own Anthropic key. The same on every device you sign in on.", aiTvLede(own, now, zone))
        assertEquals("On for you, on this server’s key. The same on every device you sign in on.", aiTvLede(MyAi(AiStatus(AiState.Server)), now, zone))
        val switches = listOf("tonight", "ask", "something-new", "scene", "recap").map { AiSwitch(it, true, "x") }
        assertEquals(listOf("scene", "recap", "ask", "tonight"), aiSwitchOrder(switches).map { it.feature })
        assertEquals("At the top of the player.", aiFeatureWhere("scene"))
        assertEquals("Sends your question. Never titles or what you watched.", aiSendsLine("your question.", "titles or what you watched"))
    }

    @Test
    fun `Ask is offered for three words or more`() {
        assertFalse(offersAsk("harbor"))
        assertFalse(offersAsk("  harbor   lights "))
        assertTrue(offersAsk("short funny movies"))
        assertEquals("Ask: short funny movies", askRowTitle("  short funny movies "))
        assertEquals("Answered from your library. Sends these words to Anthropic.", askRowNoteTv("Anthropic"))
        assertEquals("Answered from your library. Sends these words to The AI service.", askRowNoteTv(null))
    }

    @Test
    fun `Recap stands out after two weeks, and the TV's Resume names the episode`() {
        val upTo = RecapEpisode(1, 3, 6, "Slack Water")
        assertFalse(recapStandsOut(ShowRecap(RecapState.None, 20, upTo, lastWatchedAtMs = now - 13 * day), now))
        assertTrue(recapStandsOut(ShowRecap(RecapState.None, 20, upTo, lastWatchedAtMs = now - 21 * day), now))
        assertEquals("you last watched 3 weeks ago", recapLastWatched(ShowRecap(RecapState.None, 20, upTo, lastWatchedAtMs = now - 21 * day), now))
        assertEquals("Resume S3 E7", recapResume(3, 7))
        assertEquals("Resume", recapResume(null, null))
        assertEquals("up to Season 3, Episode 6", recapUpTo(upTo))
        assertEquals("Last time · Slack Water", recapLastTimeHeading(upTo))
    }

    @Test
    fun `under an answer, the two other questions and where it paused`() {
        assertEquals(listOf(SceneQuestion.Happened, SceneQuestion.Missed), sceneOtherQuestions(SceneQuestion.Who).map { it.first })
        assertEquals(listOf(SceneQuestion.Who, SceneQuestion.Happened), sceneOtherQuestions(SceneQuestion.Own).map { it.first })
        assertEquals("Paused at 23:40", scenePausedAt(23 * 60_000L + 40_000))
    }

    @Test
    fun `Tonight's line says when the picks are for, and why today's are missing`() {
        val on = Tonight(TonightState.On, day = friday.toString(), evening = true, pickedAtMs = now - 2 * 60 * 60 * 1000L)
        assertEquals("for Friday evening · picked today", tonightNote(on, now, zone))
        assertEquals("for Friday evening · from what you could watch and what you finished", tonightNoteTv(on, now, zone))
        val stale = Tonight(TonightState.Stale, day = friday.minusDays(1).toString(), failure = AiFailure("provider"))
        assertEquals("yesterday’s picks · today’s couldn’t be made, and will be tried again tomorrow", tonightNote(stale, now, zone))
        assertEquals(tonightNote(stale, now, zone), tonightNoteTv(stale, now, zone))
        assertEquals("not turned on", tonightNote(Tonight(TonightState.Offer), now, zone))
    }

    @Test
    fun `where a key is added names places that exist`() {
        val (_, _, todo) = sceneLimit(AiFailure("limit"), nowMs = 0, zone = ZoneOffset.UTC)
        val places = "Settings › AI in the phone app, or Settings › You › AI on the web"
        assertTrue(todo, places in todo)
        assertTrue(AI_TV_ADD_KEY_BODY, places in AI_TV_ADD_KEY_BODY)
    }
}
