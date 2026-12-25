package media.watchmy.client.tv.components

import android.view.View
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputConnection
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsNotFocused
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.pressKey
import androidx.core.graphics.Insets
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.presentation.watchlists.Naming
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.tv.search.SearchScreen
import media.watchmy.client.tv.watchlists.NamingTv
import media.watchmy.client.ui.LocalAppServices
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Typing on the TV's own keyboard, through "Use the TV's keyboard": one OK
 * opens it, each time, and the key that finishes there does what the app's
 * own keyboard's last key does. The system's keyboard is played by the test,
 * through the input connection it would be given and the window insets it
 * would change.
 */
@OptIn(ExperimentalTestApi::class, ExperimentalComposeUiApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class TvKeyboardHandOffTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val field = TextFieldState()
    private val done = mutableListOf<String>()
    private var latency = 0L

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    private fun address() {
        compose.setContent {
            TvTheme {
                val first = remember { FocusRequester() }
                OnScreenKeyboard(field = field, onDone = { done += field.text.toString() }, doneLabel = "Connect", firstKey = first)
                InitialFocus(first)
            }
        }
        compose.waitForIdle()
    }

    private val theKey get() = compose.onNodeWithText("Use the TV’s keyboard")

    /** OK on the key, as the remote presses it. */
    private fun open() {
        theKey.performSemanticsAction(SemanticsActions.RequestFocus)
        theKey.performKeyInput { pressKey(Key.DirectionCenter) }
        compose.waitForIdle()
    }

    private val composeView: View get() = checkNotNull(compose.activity.window.decorView.findFocus()) { "nothing has the focus" }

    /** What the system's keyboard types through, and what it was told about the field. */
    private fun connection(info: EditorInfo = EditorInfo()): InputConnection {
        val c = compose.runOnUiThread { composeView.onCreateInputConnection(info) }
        assertNotNull("the field takes no typing", c)
        return checkNotNull(c)
    }

    /** The system's keyboard comes up or goes away, as the window hears of it. */
    private fun keyboardUp(up: Boolean) {
        compose.runOnUiThread {
            val insets = WindowInsetsCompat.Builder()
                .setInsets(WindowInsetsCompat.Type.ime(), Insets.of(0, 0, 0, if (up) 500 else 0))
                .setVisible(WindowInsetsCompat.Type.ime(), up)
                .build()
            ViewCompat.dispatchApplyWindowInsets(composeView, insets)
        }
        compose.waitForIdle()
    }

    private fun type(words: String) = compose.runOnUiThread { connection().commitText(words, 1) }

    private fun finish(action: Int) {
        compose.runOnUiThread { connection().performEditorAction(action) }
        compose.waitForIdle()
    }

    @Test
    fun `whatever the TV's keyboard calls its last key, it connects`() {
        address()
        val actions = listOf(EditorInfo.IME_ACTION_GO, EditorInfo.IME_ACTION_DONE, EditorInfo.IME_ACTION_NEXT, EditorInfo.IME_ACTION_SEND, EditorInfo.IME_ACTION_SEARCH)
        actions.forEachIndexed { i, action ->
            open()
            keyboardUp(true)
            type("a")
            finish(action)
            keyboardUp(false)
            assertEquals("action $action", "a".repeat(i + 1), done.lastOrNull())
            assertEquals("once each", i + 1, done.size)
            theKey.assertIsFocused()
        }
    }

    @Test
    fun `an Enter sent as a key connects too, and leaves no line break in the address`() {
        address()
        open()
        type("tv.example.net")
        val info = EditorInfo()
        connection(info)
        assertEquals("one line", 0, info.inputType and EditorInfo.TYPE_TEXT_FLAG_MULTI_LINE)
        compose.onRoot().performKeyInput { pressKey(Key.Enter) }
        compose.waitForIdle()
        assertEquals(listOf("tv.example.net"), done)
    }

    @Test
    fun `Back on the TV's keyboard only closes it, with focus back on the key`() {
        address()
        open()
        keyboardUp(true)
        type("tv")
        theKey.assertIsNotFocused()
        keyboardUp(false)
        theKey.assertIsFocused()
        assertEquals(emptyList<String>(), done)
    }

    @Test
    fun `one OK opens it again after its last key closed it`() {
        address()
        open()
        keyboardUp(true)
        finish(EditorInfo.IME_ACTION_DONE)
        keyboardUp(false)
        open()
        // The keyboard isn't up yet, and nothing takes the focus back from the field while it comes.
        theKey.assertIsNotFocused()
        type("x")
        assertEquals("x", field.text.toString())
        keyboardUp(true)
        keyboardUp(false)
        theKey.assertIsFocused()
    }

    @Test
    fun `the D-pad comes down on the key, never on the field out of sight`() {
        address()
        // From the left of the keyboard, where that field is nearest.
        compose.onNodeWithContentDescription("Capitals").performSemanticsAction(SemanticsActions.RequestFocus)
        compose.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
        compose.waitForIdle()
        theKey.assertIsFocused()
        // Nothing is under it.
        compose.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
        compose.waitForIdle()
        theKey.assertIsFocused()
    }

    @Test
    fun `naming a watchlist, its last key creates it once there is a name`() {
        val named = mutableListOf<String>()
        compose.setContent { TvTheme { Column { NamingTv(Naming(), onCancel = {}, onConfirm = { named += it }, onChanged = {}) } } }
        compose.waitForIdle()
        open()
        finish(EditorInfo.IME_ACTION_NEXT)
        assertEquals("no name yet", emptyList<String>(), named)
        open()
        type("Sunday")
        finish(EditorInfo.IME_ACTION_NEXT)
        assertEquals(listOf("Sunday"), named)
    }

    @Test
    fun `in Search its last key goes to the results, and clears nothing`() {
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides FakeAppServices(tv = true)) { TvTheme { SearchScreen(onOpenShow = {}, onOpenMovie = {}, onPlay = {}, onNavigate = {}) } }
        }
        compose.waitForIdle()
        open()
        type("harbor")
        compose.waitUntil(5_000) { compose.onAllNodesWithText("Harbor Lights").fetchSemanticsNodes().isNotEmpty() }
        finish(EditorInfo.IME_ACTION_NEXT)
        compose.onNode(isFocused()).assertTextContains("Harbor Lights")
        assertTrue("what was typed is still in the box", compose.onAllNodesWithText("harbor").fetchSemanticsNodes().isNotEmpty())
    }
}
