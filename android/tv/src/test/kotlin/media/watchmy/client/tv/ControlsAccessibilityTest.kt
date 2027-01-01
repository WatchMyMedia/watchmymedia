package media.watchmy.client.tv

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvChip
import media.watchmy.client.tv.player.MockupScale
import media.watchmy.client.tv.player.PlayerControl
import media.watchmy.client.tv.player.PlayerControls
import media.watchmy.client.ui.components.WmmIcons
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * The TV's controls to TalkBack: buttons and the player's controls are
 * buttons, a chip keeps its own role, and a player's control says its name
 * and the whole of its value however much of it is drawn. (Their growing
 * with the TV's text size is checked on an emulator: Robolectric measures
 * text the same at every font scale.)
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class ControlsAccessibilityTest {
    @get:Rule val compose = createComposeRule()

    @Test fun `buttons and the player's controls are buttons, and a chip is still a checkbox`() {
        compose.setContent {
            TvTheme {
                Column {
                    TvButton("Sign in", {})
                    PlayerControls { PlayerControl("Quality", {}, value = "Automatic") }
                    TvChip("Movies", selected = false, onClick = {})
                }
            }
        }
        compose.onNode(hasText("Sign in") and hasClickAction()).assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
        compose.onNode(hasText("Quality") and hasText("Automatic") and hasClickAction()).assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
        compose.onNode(hasText("Movies") and hasClickAction()).assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Checkbox))
    }

    @Test fun `a player's control says its name, all of its value and whether it can be used`() {
        val track = "Portuguese (Brazil), descriptive audio · Portuguese (Portugal) subtitles for the hard of hearing"
        compose.setContent {
            TvTheme {
                MockupScale {
                    PlayerControls {
                        PlayerControl("Pause", {}, icon = WmmIcons.Pause, nameWithFocus = true)
                        PlayerControl("Audio & subtitles", {}, value = track, valueCuts = true)
                        PlayerControl("Go live", {}, value = "You’re live", enabled = false)
                        PlayerControl("Ch 4.2", {}, spoken = "Channel up, 4.2")
                    }
                }
            }
        }
        fun words(name: String) = compose.onNode(hasText(name) and hasClickAction()).fetchSemanticsNode().config[SemanticsProperties.Text].map { it.text }

        // The name isn't drawn before it has focus, and is said all the same.
        compose.onNode(hasContentDescription("Pause") and hasClickAction()).assertIsEnabled()
        assertEquals("the value is cut short on the screen only", listOf("Audio & subtitles", track), words("Audio & subtitles"))
        assertEquals(listOf("Go live", "You’re live"), words("Go live"))
        compose.onNode(hasText("Go live") and hasClickAction()).assertIsNotEnabled()
        compose.onNode(hasContentDescription("Channel up, 4.2") and hasClickAction()).assertIsEnabled()
    }

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test fun `with room for all of them no value is cut, however long, and without it the longest gives way first and no name does`() {
        val season = "Season 2024"
        val tracks = "English · Spanish subtitles, forced"
        val info = "Video converted"
        val next = "S03 E08 · Squall Line, the second part"
        var room by mutableStateOf<Dp?>(null)
        compose.setContent {
            TvTheme {
                MockupScale {
                    val width = room
                    PlayerControls((if (width == null) Modifier else Modifier.width(width)).testTag("row")) {
                        PlayerControl("Shows", {}, Modifier.testTag("season"), value = season)
                        PlayerControl("Audio", {}, Modifier.testTag("tracks"), value = tracks, valueCuts = true)
                        PlayerControl("Info", {}, Modifier.testTag("info"), value = info)
                        PlayerControl("Next", {}, Modifier.testTag("next"), value = next, atEnd = true)
                    }
                }
            }
        }
        val tags = listOf("season", "tracks", "info", "next")
        fun node(text: String) = compose.onNodeWithText(text, useUnmergedTree = true).fetchSemanticsNode()
        /** How wide [text] is drawn, or null where it isn't. */
        fun drawn(text: String) = node(text).takeIf { it.layoutInfo.isPlaced }?.boundsInRoot?.width
        fun bounds(tag: String) = compose.onNodeWithTag(tag).fetchSemanticsNode().boundsInRoot
        val (seasonWide, tracksWide, infoWide, nextWide) = listOf(season, tracks, info, next).map { drawn(it)!! }
        assertTrue("$next is the longest here", nextWide > tracksWide && tracksWide > infoWide && infoWide > seasonWide)
        // What they want together, with 8 between each two of them.
        val wanted = tags.sumOf { bounds(it).width.toDouble() }.toFloat() + 24
        fun squeeze(by: Float) {
            room = (wanted - by).dp
            compose.waitForIdle()
            listOf("Shows", "Audio", "Info", "Next").forEach { assertTrue("$it is there", drawn(it) != null) }
            assertEquals("the far one is at the end", bounds("row").right, bounds("next").right, 1f)
            tags.zipWithNext { a, b -> assertTrue("$a runs into $b", bounds(a).right <= bounds(b).left) }
        }

        squeeze(20f)
        assertEquals("the longest alone gives, and only what is asked", listOf(seasonWide, tracksWide, infoWide, nextWide - 20), listOf(season, tracks, info, next).map(::drawn))

        // All the longest has over its name, and some of the next.
        val all = nextWide - drawn("Next")!!
        squeeze(all + 20)
        assertEquals(listOf(seasonWide, tracksWide - 20, infoWide), listOf(season, tracks, info).map(::drawn))

        // Past both of those a short value goes whole, never in part, and what it leaves over goes back to one that is cut.
        val both = all + tracksWide - drawn("Audio")!!
        squeeze(both + 20)
        assertEquals(listOf(seasonWide, null), listOf(season, info).map(::drawn))
        assertTrue("Audio has some of its value back", drawn(tracks)!! > drawn("Audio")!!)
        compose.onNode(hasText("Info") and hasText(info) and hasClickAction()).assertExists()
    }
}
