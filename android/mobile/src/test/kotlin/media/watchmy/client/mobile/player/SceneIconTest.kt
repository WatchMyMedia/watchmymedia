package media.watchmy.client.mobile.player

import media.watchmy.client.mobile.player.SceneIconState.Folded
import media.watchmy.client.mobile.player.SceneIconState.Menu
import media.watchmy.client.mobile.player.SceneIconState.Out
import media.watchmy.client.mobile.player.SceneIconState.Typing
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** When the questions about this moment come out of their icon beside the phone's controls, and when they fold back. */
class SceneIconTest {
    @Test fun `they come out whenever the controls appear and fold as they go`() {
        val out = SceneIcon().controlsShown(1_000)
        assertEquals(Out, out.state)
        assertEquals(Folded, out.controlsHidden().state)
        assertEquals(Out, out.controlsHidden().controlsShown(9_000).state)
    }

    @Test fun `out, they fold three seconds after they came out or were last touched`() {
        val out = SceneIcon().controlsShown(1_000)
        assertEquals(1_000 + SceneIcon.FOLD_AFTER_MS, out.foldAtMs())
        assertEquals(2_500 + SceneIcon.FOLD_AFTER_MS, out.touched(2_500).foldAtMs())
        assertNull("folded, nothing to fold", out.folded().foldAtMs())
        assertNull("nor with the menu open", out.folded().menu(open = true).foldAtMs())
    }

    @Test fun `a press on another control folds them, and does nothing to the menu or the field`() {
        val out = SceneIcon().controlsShown(1_000)
        assertEquals(Folded, out.pressedElsewhere().state)
        assertEquals(Menu, out.folded().menu(open = true).pressedElsewhere().state)
        assertEquals(Typing, out.typing(on = true, nowMs = 2_000).pressedElsewhere().state)
    }

    @Test fun `folded, the icon opens its menu, and closing it leaves them folded`() {
        val menu = SceneIcon().controlsShown(1_000).folded().menu(open = true)
        assertEquals(Menu, menu.state)
        assertEquals(Folded, menu.menu(open = false).state)
        assertEquals("the menu goes with the controls", Folded, menu.controlsHidden().state)
    }

    @Test fun `the field stays while the controls are kept up for it, and its close brings the questions back out`() {
        val typing = SceneIcon().controlsShown(1_000).typing(on = true, nowMs = 2_000)
        assertEquals(Typing, typing.controlsHidden().state)
        val back = typing.typing(on = false, nowMs = 5_000)
        assertEquals(Out, back.state)
        assertEquals(5_000 + SceneIcon.FOLD_AFTER_MS, back.foldAtMs())
    }

    @Test fun `after an answer the controls come back with them folded, and the next show brings them out`() {
        // The answer had the controls hidden under it.
        val answered = SceneIcon().controlsShown(1_000).folded().controlsHidden().answered()
        val shown = answered.controlsShown(9_000)
        assertEquals(Folded, shown.state)
        assertEquals(Out, shown.controlsHidden().controlsShown(12_000).state)
    }

    @Test fun `on a tabletop, where the controls stay under the answer, an answer leaves them folded and nothing waiting`() {
        val answered = SceneIcon().controlsShown(1_000).folded().answered()
        assertEquals(Folded, answered.state)
        assertEquals(false, answered.foldOnShow)
    }
}
