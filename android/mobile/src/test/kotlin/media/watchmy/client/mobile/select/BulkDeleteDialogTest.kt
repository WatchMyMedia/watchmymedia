package media.watchmy.client.mobile.select

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import media.watchmy.client.model.BulkDeleteApp
import media.watchmy.client.model.BulkDeletePlan
import media.watchmy.client.model.BulkKeptTitle
import media.watchmy.client.model.BulkLeftOutTitle
import media.watchmy.client.model.Picked
import media.watchmy.client.presentation.select.BulkDeleteViewModel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** The phone's delete dialog for several: what it counts, what it says an app that didn't answer leaves out, and OK alone when nothing goes. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class BulkDeleteDialogTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val radarr = BulkDeleteApp("Radarr", BulkDeleteApp.Kind.Radarr, 1, 1, 6_500_000_000, "/data/recycle", 7, 0, null)
    private val archive = BulkDeleteApp("Radarr Archive", BulkDeleteApp.Kind.Radarr, 0, 0, 0, "/data/recycle", 7, 1, "it didn’t answer")

    private fun plan(apps: List<BulkDeleteApp>, kept: List<BulkKeptTitle>, leftOut: List<BulkLeftOutTitle>, going: Int) = BulkDeletePlan(
        movies = going + kept.size + leftOut.size, shows = 0, episodes = 0, recordings = 0, skipped = 0,
        files = apps.sumOf { it.files }, sizeBytes = apps.sumOf { it.sizeBytes }, apps = apps, recordedFiles = 0, trailers = 0,
        otherEpisodes = emptyList(), kept = kept, seerr = null, running = false, titles = going, leftOut = leftOut, check = "c-1",
    )

    private fun show(plan: BulkDeletePlan, onCancel: () -> Unit = {}, onDelete: () -> Unit = {}) {
        val state = BulkDeleteViewModel.State(Picked(movies = List(plan.ticked) { it.toLong() }), BulkDeleteViewModel.Step.Confirm(plan))
        compose.setContent {
            BulkDeleteDialog(state, userName = "Sam", show = null, listed = listOf("Ninety Fathoms (2026)"), onKeep = {}, onExclude = {}, onPassword = {}, onDelete = onDelete, onCancel = onCancel)
        }
        compose.waitForIdle()
    }

    @Test
    fun `what an app didn't answer for is said and listed, and not counted`() {
        var deleted = false
        show(
            plan(listOf(radarr, archive), listOf(BulkKeptTitle("Tin Sky", 7, null)), listOf(BulkLeftOutTitle("A Lesser Moon", 9, null)), going = 1),
            onDelete = { deleted = true },
        )
        compose.onNodeWithText("Delete 1 movie?").assertExists()
        compose.onNodeWithText("1 of the 3 isn’t managed by Radarr or Sonarr, so it stays.").assertExists()
        compose.onNodeWithText("Radarr Archive can’t delete its movie now: it didn’t answer. It’s left out, so it stays.").assertExists()
        compose.onNodeWithText("The one left out").assertExists()
        compose.onNodeWithText("A Lesser Moon").assertExists()
        compose.onNodeWithText("The movie").assertExists()
        compose.onNodeWithText("Cancel").assertExists()
        compose.onNodeWithText("Delete 1 movie").assertIsEnabled().performClick()
        assertTrue(deleted)
    }

    @Test
    fun `when nothing can go the title says so, and OK is the only button`() {
        var closed = 0
        show(plan(listOf(archive), listOf(BulkKeptTitle("Tin Sky", 7, null)), listOf(BulkLeftOutTitle("A Lesser Moon", 9, null)), going = 0), onCancel = { closed++ })
        compose.onNodeWithText("Can’t delete these 2 movies").assertExists()
        compose.onNodeWithText("1 of the 2 isn’t managed by Radarr or Sonarr, so it stays.").assertExists()
        compose.onNodeWithText("Radarr Archive can’t delete its movie now: it didn’t answer. It’s left out, so it stays.").assertExists()
        assertEquals(0, compose.onAllNodesWithText("Cancel").fetchSemanticsNodes().size)
        assertEquals(0, compose.onAllNodesWithText("Delete", substring = true).fetchSemanticsNodes().count())
        compose.onNodeWithText("OK").performClick()
        assertEquals(1, closed)
    }

    @Test
    fun `while the server is asked again, Delete is off`() {
        val plan = plan(listOf(radarr), emptyList(), emptyList(), going = 1)
        val state = BulkDeleteViewModel.State(Picked(movies = listOf(1)), BulkDeleteViewModel.Step.Confirm(plan, rechecking = true))
        compose.setContent {
            BulkDeleteDialog(state, userName = "Sam", show = null, listed = emptyList(), onKeep = {}, onExclude = {}, onPassword = {}, onDelete = {}, onCancel = {})
        }
        compose.onNodeWithText("Delete 1 movie").assertIsNotEnabled()
    }
}
