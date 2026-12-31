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
import androidx.compose.ui.test.onRoot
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
                        PlayerControl("Audio & subtitles", {}, value = track, maxValueWidth = 240.dp)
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

    @Test fun `controls too many for the screen cut the far one's value short, then drop the others' from the end, and keep every name`() {
        var room by mutableStateOf<Dp?>(null)
        compose.setContent {
            TvTheme {
                MockupScale {
                    val width = room
                    PlayerControls((if (width == null) Modifier else Modifier.width(width)).testTag("row")) {
                        PlayerControl("Episodes", {}, Modifier.testTag("first"), value = "Season 3, the first half")
                        PlayerControl("Audio & subtitles", {}, Modifier.testTag("second"), value = "English · Spanish subtitles, forced")
                        PlayerControl("Next episode", {}, Modifier.testTag("last"), value = "S03 E08 · Squall Line, the second part", atEnd = true)
                    }
                }
            }
        }
        fun shown(text: String) = compose.onNodeWithText(text, useUnmergedTree = true).fetchSemanticsNode().layoutInfo.isPlaced
        fun values() = listOf("Season 3, the first half", "English · Spanish subtitles, forced", "S03 E08 · Squall Line, the second part").map(::shown)
        fun bounds(tag: String) = compose.onNodeWithTag(tag).fetchSemanticsNode().boundsInRoot
        assertEquals(listOf(true, true, true), values())

        // Just short of what the three want, with the 8 between each two of them.
        val wanted = listOf("first", "second", "last").sumOf { bounds(it).width.toDouble() } / (compose.onRoot().fetchSemanticsNode().boundsInRoot.width / 1920f) + 16
        fun width(text: String) = compose.onNodeWithText(text, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot.width
        val spare = width("S03 E08 · Squall Line, the second part") - width("Next episode")
        val second = bounds("second").left
        room = (wanted - spare / 2).dp
        compose.waitForIdle()
        assertEquals("all are there, the far one's in the room left", listOf(true, true, true), values())
        assertEquals(spare / 2, width("S03 E08 · Squall Line, the second part") - width("Next episode"), 2f)
        assertEquals("nothing before it moved", second, bounds("second").left, 0f)

        room = (wanted - spare - 10).dp
        compose.waitForIdle()
        assertEquals(listOf(true, false, true), values())
        assertTrue(listOf("Episodes", "Audio & subtitles", "Next episode").all(::shown))
        compose.onNode(hasText("Next episode") and hasText("S03 E08 · Squall Line, the second part") and hasClickAction()).assertExists()
        assertEquals("the last one stays at the end", bounds("row").right, bounds("last").right, 1f)
    }
}
