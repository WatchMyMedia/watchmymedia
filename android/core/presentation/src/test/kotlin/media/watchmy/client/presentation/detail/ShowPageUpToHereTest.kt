package media.watchmy.client.presentation.detail

import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeLibraryRepository
import media.watchmy.client.model.ShowArrival
import media.watchmy.client.presentation.MainDispatcherRule
import media.watchmy.client.presentation.TestLibrary
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** Mark watched up to here, on the fakes' Harbor Lights (show 100). */
class ShowPageUpToHereTest {
    @get:Rule val main = MainDispatcherRule()

    private var several = true
    private val fake = FakeLibraryRepository(several = { several })
    private val library = TestLibrary(fake)

    @Test
    fun `More counts what it marks, and the mark says how far with Undo`() = runTest(main.dispatcher) {
        val vm = ShowPageViewModel(library, 100, ShowArrival.Episode(100035, 3))
        advanceUntilIdle()
        val s = vm.state.value
        assertTrue(s.canMarkUpTo)
        assertTrue(s.hasMore)
        assertNull("counted once More opens", s.upToHereCount)
        vm.countUpToHere()
        advanceUntilIdle()
        val before = fake.show(100).seasons.filter { it.number in 1..2 }.sumOf { it.episodeCount }
        assertEquals(before + 5, vm.state.value.upToHereCount)
        vm.markUpToHere()
        advanceUntilIdle()
        assertEquals("${before + 5} episodes marked watched, up to S3 E5", vm.state.value.message)
        assertNotNull(vm.state.value.undo)
        vm.undoMarks()
        advanceUntilIdle()
        assertNull(vm.state.value.undo)
        assertNull("undone without a word", vm.state.value.message)
    }

    @Test
    fun `a TV's line is shorter, with no Undo`() = runTest(main.dispatcher) {
        val vm = ShowPageViewModel(library, 100, ShowArrival.Episode(100035, 3))
        advanceUntilIdle()
        vm.markUpToHere(where = false)
        advanceUntilIdle()
        assertTrue(vm.state.value.message!!.endsWith("episodes marked watched"))
        assertNull(vm.state.value.undo)
    }

    @Test
    fun `not on the show's first episode, nor on a server that can't`() = runTest(main.dispatcher) {
        val first = ShowPageViewModel(library, 100, ShowArrival.Episode(100011, 1))
        advanceUntilIdle()
        assertFalse(first.state.value.canMarkUpTo)
        several = false
        val older = ShowPageViewModel(library, 100, ShowArrival.Episode(100035, 3))
        advanceUntilIdle()
        assertFalse(older.state.value.canMarkUpTo)
    }
}
