package media.watchmy.client.mobile.player

import android.content.pm.ActivityInfo
import androidx.compose.material3.adaptive.HingeInfo
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** What the players read from a foldable's folds, and what they carry across one. */
class TabletopTest {
    private fun hinge(bounds: Rect, flat: Boolean, vertical: Boolean) =
        HingeInfo(bounds, isFlat = flat, isVertical = vertical, isSeparating = !flat, isOccluding = false)

    // The Pixel 9 Pro Fold emulator's reports, in window pixels at 2.625 dp.
    private val window = Rect(0f, 0f, 2152f, 2076f)
    private val bookFlat = hinge(Rect(1038f, 0f, 1038f, 2152f), flat = true, vertical = true)
    private val book = hinge(Rect(1038f, 0f, 1038f, 2152f), flat = false, vertical = true)
    private val table = hinge(Rect(0f, 1038f, 2152f, 1038f), flat = false, vertical = false)

    @Test fun `only a fold across and half open is a tabletop, but any half-open fold counts as half open`() {
        assertEquals(WindowFold(), windowFold(emptyList()))
        assertEquals(WindowFold(), windowFold(listOf(bookFlat)))
        assertEquals(WindowFold(halfOpen = true), windowFold(listOf(book)))
        assertEquals(WindowFold(halfOpen = true, across = table.bounds), windowFold(listOf(table)))
    }

    @Test fun `the fold is placed in the player's own space`() {
        val fold = foldIn(table.bounds, window, density = 2.625f)!!
        assertEquals(395.4f, fold.top.value, 0.1f)
        assertEquals(fold.top, fold.bottom)
        // A hinge with room of its own, in a player that starts 48 px down the window.
        val hinge = foldIn(Rect(0f, 1000f, 2152f, 1060f), window.copy(top = 48f), density = 2f)!!
        assertEquals(476f, hinge.top.value, 0.01f)
        assertEquals(506f, hinge.bottom.value, 0.01f)
    }

    @Test fun `a fold that doesn't cross the whole player, or leaves a half too small, keeps the flat layout`() {
        assertNull(foldIn(null, window, 2.625f))
        assertNull(foldIn(table.bounds, null, 2.625f))
        // A player wider than the fold's line, and a line that stops short of the player's edge.
        assertNull(foldIn(table.bounds, Rect(0f, 0f, 3000f, 2076f), 2.625f))
        assertNull(foldIn(Rect(0f, 1038f, 1000f, 1038f), window, 2.625f))
        assertNull(foldIn(Rect(0f, 200f, 2152f, 200f), window, 2.625f))
        assertNull(foldIn(Rect(0f, 1900f, 2152f, 1900f), window, 2.625f))
    }

    @Test fun `a half-open fold is never locked to landscape, pinned or not`() {
        assertEquals(ActivityInfo.SCREEN_ORIENTATION_FULL_SENSOR, playerOrientation(pinned = false, tablet = false, halfOpen = true))
        assertEquals(ActivityInfo.SCREEN_ORIENTATION_FULL_SENSOR, playerOrientation(pinned = true, tablet = false, halfOpen = true))
        assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, playerOrientation(pinned = false, tablet = false, halfOpen = false))
        assertEquals(ActivityInfo.SCREEN_ORIENTATION_LOCKED, playerOrientation(pinned = true, tablet = false, halfOpen = false))
        assertEquals(ActivityInfo.SCREEN_ORIENTATION_FULL_SENSOR, playerOrientation(pinned = false, tablet = true, halfOpen = false))
    }

    @Test fun `an episode has Episodes first, a download no Quality`() {
        assertEquals(TabletopTab.entries, tabletopTabs(episode = true, offline = false))
        assertEquals(listOf(TabletopTab.Tracks, TabletopTab.Quality), tabletopTabs(episode = false, offline = false))
        assertEquals(listOf(TabletopTab.Tracks), tabletopTabs(episode = false, offline = true))
        assertEquals(TabletopTab.Episodes, shownTab(null, TabletopTab.entries))
        assertEquals(TabletopTab.Tracks, shownTab(TabletopTab.Quality, listOf(TabletopTab.Tracks)))
    }

    @Test fun `the panel beside the picture becomes the tab below the fold, and back`() {
        assertEquals(TabletopTab.Episodes, tabFromPanel(null, episodes = true, chosen = TabletopTab.Quality))
        assertEquals(TabletopTab.Tracks, tabFromPanel(PickerTab.Subtitles, episodes = false, chosen = null))
        assertEquals(TabletopTab.Quality, tabFromPanel(PickerTab.Quality, episodes = false, chosen = null))
        assertEquals(TabletopTab.Quality, tabFromPanel(null, episodes = false, chosen = TabletopTab.Quality))

        assertEquals(FlatPanel.Episodes, panelFromTab(TabletopTab.Episodes, tablet = true, episodes = true))
        assertEquals(FlatPanel.Picker(PickerTab.Audio), panelFromTab(TabletopTab.Tracks, tablet = true, episodes = true))
        assertEquals(FlatPanel.Picker(PickerTab.Quality), panelFromTab(TabletopTab.Quality, tablet = true, episodes = false))
        assertNull(panelFromTab(TabletopTab.Episodes, tablet = true, episodes = false))
        // A phone's picker is a sheet that pauses: a flip phone laid flat opens none.
        assertNull(panelFromTab(TabletopTab.Tracks, tablet = false, episodes = true))
    }

    @Test fun `the two halves need room`() {
        assertTrue(foldIn(Rect(0f, 160f, 400f, 160f), Rect(0f, 0f, 400f, 400f), 1f) != null)
        assertFalse(foldIn(Rect(0f, 159f, 400f, 159f), Rect(0f, 0f, 400f, 400f), 1f) != null)
        assertEquals(160.dp, foldIn(Rect(0f, 160f, 400f, 160f), Rect(0f, 0f, 400f, 400f), 1f)!!.top)
    }
}
