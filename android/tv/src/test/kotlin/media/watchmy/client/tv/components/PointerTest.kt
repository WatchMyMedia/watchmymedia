package media.watchmy.client.tv.components

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsNotFocused
import androidx.compose.ui.test.click
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performMouseInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeUp
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.unit.dp
import media.watchmy.client.tv.TvTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * A pointer remote on the TV: what it hovers is drawn as focus is, and only
 * that while it is in use, so there is one ring on the screen; a key hands
 * the ring back to focus, which hovering never moved; a click is OK's on
 * what it hits and moves focus there. Without a pointer in use (and in a
 * screen with no [PointerUse] at all) everything is drawn as it always was.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class PointerTest {
    @get:Rule val compose = createComposeRule()

    private val clicks = mutableListOf<String>()
    private val pointer = PointerUse()

    /** Two buttons side by side, the first focused; each says in its description whether it is drawn focused. */
    private fun buttons(pointer: PointerUse?) {
        compose.setContent {
            TvTheme(pointer) {
                Box(Modifier.followPointerUse(pointer)) {
                    val first = remember { FocusRequester() }
                    Row {
                        for (name in listOf("a", "b")) {
                            FocusableBox(
                                onClick = { clicks += name },
                                modifier = Modifier.size(200.dp).testTag(name).then(if (name == "a") Modifier.focusRequester(first) else Modifier),
                            ) { focused -> Box(Modifier.size(200.dp).semantics { contentDescription = if (focused) "$name ringed" else name }) }
                        }
                    }
                    LaunchedEffect(Unit) { first.requestFocus() }
                }
            }
        }
        compose.waitForIdle()
    }

    private fun ringed(name: String): Boolean =
        runCatching { compose.onNodeWithContentDescription("$name ringed", useUnmergedTree = true).fetchSemanticsNode() }.isSuccess

    private fun hover(name: String) {
        compose.onNodeWithTag(name).performMouseInput { moveTo(center) }
        compose.waitForIdle()
    }

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    @Test fun `the pointer's hover takes the ring from focus, and a key gives it back`() {
        buttons(pointer)
        assertTrue(ringed("a"))
        assertFalse(ringed("b"))

        hover("b")
        assertTrue(pointer.active)
        assertTrue("What the pointer is on is drawn focused", ringed("b"))
        assertFalse("One ring: focus isn't drawn while the pointer is in use", ringed("a"))
        compose.onNodeWithTag("a").assertIsFocused()

        press(Key.DirectionUp)
        assertFalse(pointer.active)
        assertTrue("A key draws focus again, where the D-pad left it", ringed("a"))
        assertFalse("and not the hover, though the pointer hasn't moved", ringed("b"))

        compose.onNodeWithTag("b").performMouseInput { moveBy(Offset(12f, 0f)) }
        compose.waitForIdle()
        assertTrue("Moving the pointer again takes the ring back", ringed("b"))
        assertFalse(ringed("a"))

        press(Key.DirectionRight)
        compose.onNodeWithTag("b").assertIsFocused()
        assertTrue(ringed("b"))
        assertFalse(ringed("a"))
    }

    @Test fun `a click is OK on what it hits and moves focus there`() {
        buttons(pointer)
        compose.onNodeWithTag("b").performMouseInput { click(center) }
        compose.waitForIdle()
        assertEquals(listOf("b"), clicks)
        compose.onNodeWithTag("b").assertIsFocused()
        compose.onNodeWithTag("a").assertIsNotFocused()

        press(Key.DirectionLeft)
        compose.onNodeWithTag("a").assertIsFocused()
        assertTrue(ringed("a"))
        press(Key.DirectionCenter)
        assertEquals(listOf("b", "a"), clicks)
    }

    @Test fun `with no pointer in use, hover draws nothing and focus is drawn as always`() {
        buttons(null)
        hover("b")
        assertTrue(ringed("a"))
        assertFalse(ringed("b"))
    }

    @Test fun `a pointer leaving the screen hands the ring back to focus`() {
        buttons(pointer)
        hover("b")
        assertTrue(ringed("b"))
        compose.onRoot().performMouseInput { exit(Offset(-10f, -10f)) }
        compose.waitForIdle()
        assertFalse(pointer.active)
        assertTrue(ringed("a"))
    }

    @Test fun `a wheel notch or a long enough drag pages, and each way is right`() {
        val pages = mutableListOf<Int>()
        compose.setContent {
            val onPage = remember { { step: Int -> pages += step } }
            TvTheme { Box(Modifier.size(400.dp).testTag("pages").pageByPointer(onPage)) }
        }
        compose.waitForIdle()
        compose.onNodeWithTag("pages").performMouseInput {
            moveTo(center)
            scroll(1f)
            scroll(1f)
            scroll(-1f)
        }
        compose.waitForIdle()
        assertEquals("Down twice, then up", listOf(1, 1, -1), pages)

        pages.clear()
        compose.onNodeWithTag("pages").performMouseInput {
            scroll(0.4f)
            scroll(0.4f)
        }
        compose.waitForIdle()
        assertEquals("A touchpad's fractions of a notch don't page until they add up", emptyList<Int>(), pages)
        compose.onNodeWithTag("pages").performMouseInput { scroll(0.4f) }
        compose.waitForIdle()
        assertEquals(listOf(1), pages)

        pages.clear()
        compose.onNodeWithTag("pages").performTouchInput {
            swipeUp(startY = bottom - 10f, endY = bottom - 10f - PageStroke.toPx() - 40f)
        }
        compose.waitForIdle()
        assertEquals("Dragged up brings the next page", listOf(1), pages)
    }
}
