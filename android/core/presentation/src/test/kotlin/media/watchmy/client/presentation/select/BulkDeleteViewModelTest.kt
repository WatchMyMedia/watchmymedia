package media.watchmy.client.presentation.select

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeBulkDeleteRepository
import media.watchmy.client.model.BulkDeleteRefused
import media.watchmy.client.model.BulkDeleteRepository
import media.watchmy.client.model.BulkDeleteRun
import media.watchmy.client.model.BulkDeleteWords
import media.watchmy.client.model.Picked
import media.watchmy.client.model.User
import media.watchmy.client.presentation.MainDispatcherRule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** The one delete dialog for several, and the run's line, on the fakes. */
class BulkDeleteViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    private val deletes = FakeBulkDeleteRepository({ User(1, "Sam", isAdmin = true) }, seerr = true, scope = CoroutineScope(main.dispatcher), stepMs = 1_000, latencyMs = { 0 })

    /** Two movies in Radarr, one in Radarr 4K and one no app manages. */
    private val movies = Picked(movies = listOf(2, 4, 15, 7))

    private fun confirm(vm: BulkDeleteViewModel) = vm.state.value.step as BulkDeleteViewModel.Step.Confirm

    @Test
    fun `the dialog shows what each Radarr does, and Delete starts the run with the choices made`() = runTest(main.dispatcher) {
        val vm = BulkDeleteViewModel(deletes)
        vm.open(movies)
        assertEquals(BulkDeleteViewModel.Step.Checking, vm.state.value.step)
        advanceUntilIdle()
        val plan = confirm(vm).plan
        assertEquals(listOf("Radarr", "Radarr 4K"), plan.apps.map { it.name })
        assertEquals(1, plan.kept.size)
        assertTrue(plan.offersKeep)
        assertFalse("the import-lists box starts unticked", confirm(vm).exclude)
        assertEquals("Delete 3 movies", BulkDeleteWords.button(plan))
        vm.setExclude(true)
        vm.delete()
        advanceTimeBy(10)
        assertTrue(vm.state.value.step is BulkDeleteViewModel.Step.Started)
        assertEquals(Triple(movies, false, true), deletes.lastStart)
        assertEquals("the start keeps to the preview shown", plan.check, deletes.lastCheck)
    }

    @Test
    fun `a start the server has no record of the check for checks again, with Delete off until it has`() = runTest(main.dispatcher) {
        val slow = FakeBulkDeleteRepository({ User(1, "Sam", isAdmin = true) }, seerr = true, scope = CoroutineScope(main.dispatcher), stepMs = 1_000, latencyMs = { 100 })
        val vm = BulkDeleteViewModel(slow)
        vm.open(movies)
        advanceUntilIdle()
        val first = confirm(vm).plan.check
        vm.setExclude(true)
        // As a server that restarted since the preview.
        slow.forgetChecks()
        vm.delete()
        // The start's refusal comes after two calls of 100 ms (the password's state, then the start); the new preview takes one more.
        advanceTimeBy(250)
        assertTrue("checking again", confirm(vm).rechecking)
        assertFalse("Delete waits for the new preview", confirm(vm).canDelete)
        advanceUntilIdle()
        assertFalse(confirm(vm).rechecking)
        assertEquals(BulkDeleteWords.CHECKED_AGAIN, confirm(vm).error)
        assertTrue("the choices made stay", confirm(vm).exclude)
        val again = confirm(vm).plan.check
        assertTrue(again != null && again != first)
        assertTrue(confirm(vm).canDelete)
        vm.delete()
        advanceUntilIdle()
        assertTrue(vm.state.value.step is BulkDeleteViewModel.Step.Started)
        assertEquals(again, slow.lastCheck)
    }

    @Test
    fun `a check that is used is refused the second time`() = runTest(main.dispatcher) {
        val vm = BulkDeleteViewModel(deletes)
        vm.open(movies)
        advanceUntilIdle()
        val check = confirm(vm).plan.check
        deletes.start(movies, check, keep = false, exclude = false)
        // Once that run is over, so the second start isn't turned away for it.
        advanceUntilIdle()
        val refused = runCatching { deletes.start(movies, check, keep = false, exclude = false) }.exceptionOrNull()
        assertTrue(refused.toString(), refused is BulkDeleteRefused && refused.why == BulkDeleteRefused.Why.Unchecked)
    }

    @Test
    fun `a start whose preview let nothing go checks again and says nothing was started`() = runTest(main.dispatcher) {
        var refuse = true
        val nothing = object : BulkDeleteRepository by deletes {
            override suspend fun start(picked: Picked, check: String?, keep: Boolean, exclude: Boolean): BulkDeleteRun {
                if (refuse) throw BulkDeleteRefused(BulkDeleteRefused.Why.Nothing, 422, BulkDeleteWords.NOTHING_STARTED)
                return deletes.start(picked, check, keep, exclude)
            }
        }
        val vm = BulkDeleteViewModel(nothing)
        vm.open(movies)
        advanceUntilIdle()
        vm.delete()
        advanceUntilIdle()
        assertEquals(BulkDeleteWords.NOTHING_STARTED, confirm(vm).error)
        refuse = false
        vm.delete()
        advanceUntilIdle()
        assertTrue(vm.state.value.step is BulkDeleteViewModel.Step.Started)
    }

    @Test
    fun `titles an app didn't answer for are left out of the counts and said`() = runTest(main.dispatcher) {
        val vm = BulkDeleteViewModel(deletes)
        // One in Radarr, one in Radarr Archive, which doesn't answer, one Radarr no longer has, and one no app manages.
        vm.open(Picked(movies = listOf(502, 509, 503, 507)))
        advanceUntilIdle()
        val plan = confirm(vm).plan
        assertEquals(4, plan.ticked)
        assertEquals("Delete 1 movie?", BulkDeleteWords.title(plan))
        assertEquals("1 of the 4 isn’t managed by Radarr or Sonarr, so it stays.", BulkDeleteWords.kept(plan))
        assertEquals(
            listOf(
                "Radarr Archive can’t delete its movie now: it didn’t answer. It’s left out, so it stays.",
                "Radarr can’t delete An Honest Winter now: it no longer has it. It’s left out, so it stays.",
            ),
            BulkDeleteWords.leftOut(plan),
        )
        assertEquals("Seerr is told too, so it stops showing it as available and it can be requested again.", BulkDeleteWords.seerr(plan))
        assertTrue(confirm(vm).canDelete)
        vm.delete()
        advanceTimeBy(10)
        val run = (vm.state.value.step as BulkDeleteViewModel.Step.Started).run
        assertEquals("the run counts what goes", 1, run.titles)
    }

    @Test
    fun `when nothing can go, Delete is off`() = runTest(main.dispatcher) {
        val vm = BulkDeleteViewModel(deletes)
        vm.open(Picked(movies = listOf(509, 507)))
        advanceUntilIdle()
        val plan = confirm(vm).plan
        assertTrue(plan.nothing)
        assertFalse(confirm(vm).canDelete)
        assertEquals("Can’t delete these 2 movies", BulkDeleteWords.nothingTitle(plan))
        assertEquals(
            listOf("1 of the 2 isn’t managed by Radarr or Sonarr, so it stays.", "Radarr Archive can’t delete its movie now: it didn’t answer. It’s left out, so it stays."),
            BulkDeleteWords.nothingWhy(plan),
        )
    }

    @Test
    fun `Keep in Radarr leaves the import-lists box unticked and off`() = runTest(main.dispatcher) {
        val vm = BulkDeleteViewModel(deletes)
        vm.open(movies)
        advanceUntilIdle()
        vm.setExclude(true)
        vm.setKeep(true)
        assertFalse(confirm(vm).exclude)
        vm.setExclude(true)
        assertFalse("not while keeping", confirm(vm).exclude)
    }

    @Test
    fun `away from home the password is asked for, and a wrong one says so`() = runTest(main.dispatcher) {
        deletes.away = true
        val vm = BulkDeleteViewModel(deletes)
        vm.open(movies)
        advanceUntilIdle()
        assertTrue(confirm(vm).needsPassword)
        assertFalse("Delete waits for the password", confirm(vm).canDelete)
        vm.setPassword("wrong")
        vm.delete()
        advanceTimeBy(10)
        assertEquals(BulkDeleteWords.WRONG_PASSWORD, confirm(vm).error)
        vm.setPassword("password")
        assertNull(confirm(vm).error)
        vm.delete()
        advanceTimeBy(10)
        assertTrue(vm.state.value.step is BulkDeleteViewModel.Step.Started)
    }

    @Test
    fun `the run's line follows the run, Stop stops it, and Dismiss takes it away`() = runTest(main.dispatcher) {
        val start = BulkDeleteViewModel(deletes)
        start.open(movies)
        advanceUntilIdle()
        start.delete()
        advanceTimeBy(10)
        val run = (start.state.value.step as BulkDeleteViewModel.Step.Started).run
        val line = DeleteRunViewModel(deletes)
        line.started(run)
        runCurrent()
        assertEquals("the run counts what goes, not what no app manages", "Deleting 0 of 3…", BulkDeleteWords.running(line.state.value.run!!))
        advanceTimeBy(1_500)
        line.read()
        runCurrent()
        assertEquals(1, line.state.value.run?.done)
        line.stop()
        runCurrent()
        assertTrue(line.state.value.stopping)
        advanceTimeBy(1_500)
        runCurrent()
        assertEquals(BulkDeleteRun.State.Stopped, line.state.value.run?.state)
        line.dismiss()
        assertNull(line.state.value.run)
        line.read()
        runCurrent()
        assertNull("a dismissed run stays off the line", line.state.value.run)
    }

    @Test
    fun `a run that finished says what it deleted`() = runTest(main.dispatcher) {
        val start = BulkDeleteViewModel(deletes)
        start.open(movies)
        advanceUntilIdle()
        start.delete()
        advanceTimeBy(10)
        val line = DeleteRunViewModel(deletes)
        line.started((start.state.value.step as BulkDeleteViewModel.Step.Started).run)
        advanceTimeBy(10_000)
        runCurrent()
        val run = line.state.value.run!!
        assertFalse(run.running)
        assertTrue(BulkDeleteWords.finished(run), BulkDeleteWords.finished(run).startsWith("Deleted 3 movies"))
    }
}
