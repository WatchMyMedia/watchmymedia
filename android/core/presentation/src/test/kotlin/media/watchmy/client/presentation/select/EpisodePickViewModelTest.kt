package media.watchmy.client.presentation.select

import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeLibraryRepository
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.MarkedSeveral
import media.watchmy.client.model.Picked
import media.watchmy.client.model.SeveralMark
import media.watchmy.client.presentation.MainDispatcherRule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** Select episodes…, on the fakes' Harbor Lights (show 100). */
class EpisodePickViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    private val fake = FakeLibraryRepository()
    private val marks = mutableListOf<Pair<SeveralMark, Picked>>()
    private val library = object : LibraryRepository by fake {
        override suspend fun markSeveral(mark: SeveralMark, picked: Picked): MarkedSeveral {
            marks += mark to picked
            return fake.markSeveral(mark, picked)
        }
    }

    @Test
    fun `the selection lasts across the season tabs, and Mark watched marks every ticked episode`() = runTest(main.dispatcher) {
        val show = fake.show(100)
        val one = fake.season(100, 1).episodes
        val vm = EpisodePickViewModel(library)
        vm.open(show, 1, one)
        assertTrue(vm.state.value.open)
        vm.tick(one[0])
        vm.tick(one[1])
        assertEquals("2 selected", vm.state.value.countLabel)
        vm.selectTab(2)
        advanceUntilIdle()
        val two = vm.state.value.listed
        assertTrue(two.isNotEmpty())
        vm.toggleSeason()
        assertEquals(two.size, vm.state.value.tickedHere)
        assertEquals("${2 + two.size} selected in 2 seasons", vm.state.value.countLabel)
        vm.toggleSeason()
        assertEquals("all of the season, then none of it", 0, vm.state.value.tickedHere)
        assertEquals(2, vm.state.value.count)
        vm.toggleSeason()
        var reloaded = false
        vm.mark(watched = true) { reloaded = true }
        assertFalse("the sheet closes", vm.state.value.open)
        advanceUntilIdle()
        assertTrue(reloaded)
        assertEquals((listOf(one[0].id, one[1].id) + two.map { it.id }).toSet(), marks.single().second.episodes.toSet())
        assertEquals("${2 + two.size} episodes marked watched", vm.state.value.message)
        assertNotNull(vm.state.value.undo)
    }

    @Test
    fun `Delete takes the ticked episodes to the dialog, listed by season and number`() = runTest(main.dispatcher) {
        val show = fake.show(100)
        val one = fake.season(100, 1).episodes.filter { it.hasFile }
        val vm = EpisodePickViewModel(library)
        vm.open(show, 1, one)
        vm.tick(one[0])
        vm.tick(one[1])
        vm.delete()
        assertEquals(Picked(episodes = listOf(one[0].id, one[1].id)), vm.state.value.deleting)
        assertEquals(listOf(1 to one[0].number, 1 to one[1].number), vm.deletingEpisodes())
        vm.deleteClosed(started = true)
        assertFalse(vm.state.value.open)
    }
}
