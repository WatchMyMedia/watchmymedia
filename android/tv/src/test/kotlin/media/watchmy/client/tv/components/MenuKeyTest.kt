package media.watchmy.client.tv.components

import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Text
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.unit.dp
import media.watchmy.client.fake.FakeData
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.tv.watchlists.holdFor
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** The remote's Menu key (☰, on every Fire TV remote): the menu that holding OK opens, at once, and nothing else. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class MenuKeyTest {
    @get:Rule val compose = createComposeRule()

    private var clicks = 0
    private var holds = 0
    private var passedOn = 0

    private fun box(hold: (() -> Unit)? = { holds++ }) {
        compose.setContent {
            TvTheme {
                val first = remember { FocusRequester() }
                Row(Modifier.onKeyEvent { if (it.key == Key.Menu) passedOn++; false }) {
                    FocusableBox(
                        onClick = { clicks++ }, modifier = Modifier.size(100.dp).focusRequester(first),
                        onLongClick = hold,
                    ) { Text("A card") }
                }
                InitialFocus(first)
            }
        }
        compose.waitForIdle()
    }

    private fun menu() {
        compose.onRoot().performKeyInput { pressKey(Key.Menu) }
        compose.waitForIdle()
    }

    @Test fun `Menu does what holding OK does, once for each press, and never what OK does`() {
        box()
        menu()
        assertEquals(1, holds)
        menu()
        assertEquals(2, holds)
        assertEquals("OK's own is untouched", 0, clicks)
    }

    @Test fun `Menu held down opens it once`() {
        box()
        compose.onRoot().performKeyInput {
            keyDown(Key.Menu)
            advanceEventTime(3_000)
            keyUp(Key.Menu)
        }
        compose.waitForIdle()
        assertEquals(1, holds)
    }

    @Test fun `with nothing to hold for, Menu is left to whatever is around it`() {
        box(hold = null)
        menu()
        assertEquals(0, clicks)
        assertEquals("the key's press and release", 2, passedOn)
    }

    @Test fun `where the hold acts at once instead of opening a menu, Menu does nothing`() {
        box(hold = AtOnce { holds++ })
        menu()
        assertEquals(0, holds)
        assertEquals(0, clicks)
    }

    @Test fun `without watchlists holding OK marks a movie watched, and Menu doesn't`() {
        val movie = FakeData.home().recentlyAddedMovies.first()
        compose.setContent {
            TvTheme {
                val first = remember { FocusRequester() }
                FocusableBox(onClick = {}, modifier = Modifier.size(100.dp).focusRequester(first), onLongClick = holdFor(movie) { holds++ }) { Text(movie.title) }
                InitialFocus(first)
            }
        }
        compose.waitForIdle()
        menu()
        assertEquals(0, holds)
        compose.onRoot().performKeyInput {
            keyDown(Key.DirectionCenter)
            advanceEventTime(1_500)
            keyUp(Key.DirectionCenter)
        }
        compose.waitForIdle()
        assertEquals(1, holds)
    }
}
