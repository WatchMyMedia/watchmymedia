package media.watchmy.client.tv.player

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.text.TextLayoutResult
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.FakeLiveChannels
import media.watchmy.client.model.AudioOption
import media.watchmy.client.model.GrowingRecording
import media.watchmy.client.model.LiveCastSender
import media.watchmy.client.model.LiveClockFormat
import media.watchmy.client.model.LivePlayerState
import media.watchmy.client.model.LiveProgramme
import media.watchmy.client.model.PlaybackProgress
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.PlayerUiState
import media.watchmy.client.model.SCENE_ROW_LABEL
import media.watchmy.client.tv.components.SafeY
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.live.LiveChannelBanner
import media.watchmy.client.tv.live.LiveControls
import media.watchmy.client.ui.ProvideAppServices
import media.watchmy.client.ui.WmmColors
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.time.ZoneOffset
import java.util.Locale

/**
 * The words over the video have no box, so the shades under them give all
 * their contrast. Each is measured where it is laid out, in its own color,
 * over a white picture, the worst there is: 4.5:1 or better.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class VideoContrastTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val episode = PlayerUiState(
        status = PlayerStatus.Playing,
        title = "Harbor Lights",
        subtitle = "S03 E07 · The Long Dark",
        durationMs = 3_120_000,
        audio = listOf(AudioOption(1, "English · EAC3 5.1 (Default)", "en", true)),
        selectedAudio = 1,
    )

    private fun chrome(state: PlayerUiState, asking: Boolean = false) = show {
        val row: @Composable () -> Unit = {
            SceneQuestions(open = asking, first = remember { FocusRequester() }, listening = false, heard = "", onAsk = {}, onSomethingElse = {}, onFocused = {}, onLeft = {})
        }
        PlayerChrome(
            state, positionMs = { 60_000 }, progress = { PlaybackProgress(60_000, state.durationMs) },
            focus = remember { ChromeFocus(null, FocusRequester(), FocusRequester(), PickerSection.entries.associateWith { FocusRequester() }) },
            actions = ChromeActions({}, {}, {}, {}),
            asking = asking,
            questions = row.takeIf { asking },
        )
    }

    @Test fun `what is playing, the clock, the times and the buttons`() {
        chrome(episode)
        check(TITLE, CONTROLS, "Harbor Lights", "S03 E07 · The Long Dark", "1:00", "ends", "Audio & subtitles", "English")
        // Neither says anything to TalkBack, so they are measured by their lines: the clock is beside the show's name, the keys are the times' line.
        check("the clock", WmmColors.TextSoft, SafeY.value..SafeY.value + 32, TITLE)
        val times = words().first { it.words() == "1:00" }.boundsInRoot
        check("the scrubber's keys", TvPalette.OnVideo, times.center.y - 15..times.center.y + 15, CONTROLS)
    }

    @Test fun `the questions and their keys`() {
        chrome(episode, asking = true)
        check(TITLE + QUESTIONS, CONTROLS, "Harbor Lights", SCENE_ROW_LABEL, "Who is in this scene?", "Ask something else")
        // Their keys show only with focus, which nothing takes here: 14 under the row, which is 64 high, in caps of 40.
        val row = words().first { it.words() == SCENE_ROW_LABEL }.boundsInRoot.center.y + 32
        check("the questions' keys", TvPalette.OnVideo, row + 14..row + 54, TITLE + QUESTIONS)
    }

    @Test fun `a recording still being made, whose mark moves its title down`() {
        chrome(episode.copy(growing = GrowingRecording(0, 3_600_000), chapters = emptyList()))
        check(TITLE, CONTROLS, "Harbor Lights", "S03 E07 · The Long Dark", "52:00", "Go live", "behind")
    }

    @Test fun `Live TV's banner over the controls, paused and with its longest words`() {
        live(LivePlayerState(status = PlayerStatus.Paused, atLiveEdge = false), controls = true)
        check(LIVE, LIVE, "HRBR-HD", "Coast to Coast", "The Causeway", "next:", "The tuner is given back", "Go live", "Behind")
    }

    @Test fun `Live TV's banner behind live, and for a cast with its keys`() {
        live(LivePlayerState(status = PlayerStatus.Playing, atLiveEdge = false), controls = true, cast = LiveCastSender("Pixel 9"))
        check(LIVE, LIVE, "HRBR-HD", "0:31 behind live", "Change channel", "Stop casting")
    }

    @Test fun `Live TV's banner alone, with its keys`() {
        live(LivePlayerState(status = PlayerStatus.Playing), controls = false)
        check(LIVE, LIVE, "HRBR-HD", "Coast to Coast", "On now", "Controls")
    }

    private fun live(state: LivePlayerState, controls: Boolean, cast: LiveCastSender? = null) = show {
        val channel = FakeLiveChannels.first().copy(
            now = LiveProgramme(id = "1", title = "Coast to Coast", episodeTitle = "The Causeway", startMs = 0, endMs = 3_600_000),
            next = LiveProgramme(id = "2", title = "Weather Now", startMs = 3_600_000, endMs = 5_400_000),
        )
        LiveChannelBanner(
            state, channel, controls, Modifier.align(Alignment.BottomStart), listings = true, now = 600_000,
            format = LiveClockFormat(ZoneOffset.UTC, twentyFourHour = false, locale = Locale.US), cast = cast, behindMs = 31_000,
        )
        if (controls) LiveControls(
            state, FakeLiveChannels, channel, remember { FocusRequester() }, remember { FocusRequester() }, remember { FocusRequester() }, {}, {}, {}, {}, {}, {}, {},
            Modifier.align(Alignment.BottomCenter), listings = true, cast = cast != null,
        )
    }

    private fun show(content: @Composable BoxScope.() -> Unit) {
        compose.setContent {
            ProvideAppServices(FakeAppServices(tv = true)) { MockupScale { Box(Modifier.fillMaxSize(), content = content) } }
        }
        compose.waitForIdle()
    }

    private fun words() = compose.onAllNodes(SemanticsMatcher.keyIsDefined(SemanticsActions.GetTextLayoutResult), useUnmergedTree = true).fetchSemanticsNodes()
        .filter { it.layoutInfo.isPlaced && it.words().isNotEmpty() }

    private fun SemanticsNode.words() = config[SemanticsProperties.Text].joinToString(" ") { it.text }

    /** Every color a line is drawn in: its spans', and its own where they leave any of it. */
    private fun SemanticsNode.colors(): Set<Color> {
        val line = mutableListOf<TextLayoutResult>().also { config[SemanticsActions.GetTextLayoutResult].action?.invoke(it) }.first().layoutInput
        val spans = line.text.spanStyles.filter { it.item.color.isSpecified }
        val own = line.text.text.indices.any { i -> spans.none { i in it.start until it.end } }
        return spans.map { it.item.color }.toSet() + setOfNotNull(line.style.color.takeIf { own })
    }

    /** All the words on the screen, those over its middle against [top] and the rest against [foot], with [expected] among them. */
    private fun check(top: List<Placed>, foot: List<Placed>, vararg expected: String) {
        val all = words()
        expected.forEach { e -> assertTrue("\"$e\" is there: ${all.map { it.words() }}", all.any { e in it.words() }) }
        for (node in all) {
            if (node.words() in OWN_GROUND) continue
            val at = node.boundsInRoot
            for (color in node.colors()) check("\"${node.words()}\"", color, at.top..at.bottom, if (at.center.y < 540) top else foot)
        }
    }

    private fun check(what: String, color: Color, at: ClosedFloatingPointRange<Float>, shades: List<Placed>) {
        val lowest = generateSequence(at.start) { it + 1 }.takeWhile { it <= at.endInclusive }.minOf { y ->
            val picture = shades.fold(1f) { light, shade -> light * (1 - shade.at(y)) }
            (color.luminance() + 0.05f) / (Color(picture, picture, picture).luminance() + 0.05f)
        }
        assertTrue("$what at $at is $lowest:1", lowest >= 4.5f)
    }

    /** A shade where the players put it, [top] down the 1080 of the screen. */
    private class Placed(private val shade: VideoShade, private val top: Int) {
        fun at(y: Float): Float {
            val (above, below) = shade.stops.zipWithNext().firstOrNull { (_, b) -> y - top <= b.first } ?: return 0f
            val way = ((y - top - above.first) / (below.first - above.first)).coerceIn(0f, 1f)
            return above.second + (below.second - above.second) * way
        }
    }

    private companion object {
        /** What is drawn on a ground of its own: the red marks, the channel's own picture, who cast. */
        val OWN_GROUND = setOf("Recording", "Live", "HRBR", "Cast from Pixel 9", "Quality and the channel list are on the phone.")
        val TITLE = listOf(Placed(VideoShade.Title, 0))
        val QUESTIONS = listOf(Placed(VideoShade.Questions, 0))
        val CONTROLS = listOf(Placed(VideoShade.Controls, 1080 - VideoShade.Controls.height))
        val LIVE = listOf(Placed(VideoShade.Live, 1080 - VideoShade.Live.height))
    }
}
