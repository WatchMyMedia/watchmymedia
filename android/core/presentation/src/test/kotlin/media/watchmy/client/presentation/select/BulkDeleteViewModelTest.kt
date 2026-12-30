package media.watchmy.client.presentation.select

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeBulkDeleteRepository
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
        assertEquals("Deleting 0 of 4…", BulkDeleteWords.running(line.state.value.run!!))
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
