package media.watchmy.client.presentation.select

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeBulkDeleteRepository
import media.watchmy.client.fake.FakeData
import media.watchmy.client.fake.FakeLibraryRepository
import media.watchmy.client.fake.FakeRowsData
import media.watchmy.client.fake.FakeWatchlistRepository
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.ItemKind
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.MarkedSeveral
import media.watchmy.client.model.Picked
import media.watchmy.client.model.SelectWords
import media.watchmy.client.model.SeveralMark
import media.watchmy.client.model.User
import media.watchmy.client.model.WATCHLISTS_API_LEVEL
import media.watchmy.client.presentation.MainDispatcherRule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** A Movies or TV Shows grid's selection, on the fakes. */
class SelectViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    private var several = true
    private var admin = true
    private val fake = FakeLibraryRepository(several = { several })

    /** The fake library, with each mark of several recorded. */
    private val marks = mutableListOf<Pair<SeveralMark, Picked>>()
    private val undone = mutableListOf<String>()
    private val library = object : LibraryRepository by fake {
        override suspend fun markSeveral(mark: SeveralMark, picked: Picked): MarkedSeveral {
            marks += mark to picked
            return fake.markSeveral(mark, picked)
        }

        override suspend fun undoMarks(token: String): Int {
            undone += token
            return fake.undoMarks(token)
        }
    }
    private val data = FakeRowsData(watchlistsOn = { true })
    private val watchlists = FakeWatchlistRepository(data, level = { WATCHLISTS_API_LEVEL }, scope = CoroutineScope(main.dispatcher))
    private val deletes = FakeBulkDeleteRepository({ User(1, "Sam", isAdmin = admin) }, seerr = false, scope = CoroutineScope(main.dispatcher), several = { several }, latencyMs = { 0 })

    private val movies = FakeData.movies.take(8)

    private fun vm() = SelectViewModel(library, watchlists, deletes = deletes).also { it.listed(movies) }

    @Test
    fun `Select from a card's menu starts with it ticked, and a press ticks or unticks`() {
        val vm = vm()
        vm.start(movies[2])
        assertTrue(vm.state.value.selecting)
        assertEquals(setOf(movies[2].selectKey()), vm.state.value.selection.keys.toSet())
        assertEquals("1 selected", SelectWords.count(vm.state.value.count))
        vm.tick(movies[4])
        vm.tick(movies[2])
        assertEquals(listOf(movies[4].selectKey()), vm.state.value.selection.keys)
        vm.cancel()
        assertFalse(vm.state.value.selecting)
        assertEquals(0, vm.state.value.count)
    }

    @Test
    fun `Select from the menu starts with nothing ticked`() {
        val vm = vm()
        vm.start()
        assertTrue(vm.state.value.selecting)
        assertEquals(0, vm.state.value.count)
    }

    @Test
    fun `Shift and a press takes the range in the grid's order`() {
        val vm = vm()
        vm.start(movies[1])
        vm.range(movies[5], movies)
        assertEquals(movies.subList(1, 6).map { it.selectKey() }.toSet(), vm.state.value.selection.keys.toSet())
    }

    @Test
    fun `Select all takes what the grid lists, and a card the grid drops leaves the selection`() {
        val vm = vm()
        vm.start()
        vm.selectAll(movies)
        assertEquals(movies.size, vm.state.value.count)
        vm.listed(movies.drop(2))
        assertEquals(movies.size - 2, vm.state.value.count)
        assertEquals(movies.size - 2, vm.state.value.picked.size)
    }

    @Test
    fun `Mark watched marks the ticked titles, ends the mode, and Undo puts back what was there`() = runTest(main.dispatcher) {
        val vm = vm()
        val unwatched = movies.filter { !it.watched }.take(3)
        vm.start(unwatched[0])
        unwatched.drop(1).forEach(vm::tick)
        assertFalse(vm.state.value.markUnwatched)
        var shown: Pair<Set<String>, Boolean>? = null
        vm.mark(watched = true) { keys, watched -> shown = keys to watched }
        assertFalse("the mode ends at once", vm.state.value.selecting)
        assertEquals(unwatched.map { it.selectKey() }.toSet() to true, shown)
        advanceUntilIdle()
        assertEquals(SeveralMark.Watched to Picked(movies = unwatched.map { it.id }), marks.single())
        assertEquals("3 movies marked watched", vm.state.value.message)
        assertNotNull(vm.state.value.undo)
        var reloaded = false
        vm.undo { reloaded = true }
        advanceUntilIdle()
        assertEquals(1, undone.size)
        assertTrue(reloaded)
        assertNull(vm.state.value.message)
    }

    @Test
    fun `everything ticked watched offers Mark unwatched`() {
        val watched = movies.map { it.withWatched(true) }
        val vm = SelectViewModel(library).also { it.listed(watched) }
        vm.start(watched[0])
        vm.tick(watched[1])
        assertTrue(vm.state.value.markUnwatched)
    }

    @Test
    fun `More offers Remove from Continue watching for a movie partway, and Delete to admins`() {
        val partway = movies.first().copy(progress = 0.4f, watched = false)
        val plain = movies.drop(1).map { it.copy(progress = null) }
        val vm = SelectViewModel(library, deletes = deletes).also { it.listed(listOf(partway) + plain) }
        vm.start(plain[0])
        assertFalse(vm.state.value.canRemoveFromContinue)
        assertTrue(vm.state.value.canDelete)
        vm.tick(partway)
        assertTrue(vm.state.value.canRemoveFromContinue)
        admin = false
        val other = SelectViewModel(library, deletes = deletes).also { it.listed(movies) }
        other.start(movies[1])
        assertFalse("not an admin", other.state.value.canDelete)
    }

    @Test
    fun `Delete takes the movies on the server in use to the dialog, and a confirmed delete ends the mode`() {
        val show = FakeData.shows.first()
        val vm = SelectViewModel(library, deletes = deletes).also { it.listed(movies + show) }
        vm.start(movies[0])
        vm.tick(movies[1])
        vm.tick(show)
        vm.delete()
        assertEquals(Picked(movies = listOf(movies[0].id, movies[1].id)), vm.state.value.deleting)
        assertTrue("the mode stays until it is confirmed", vm.state.value.selecting)
        vm.deleteClosed(started = false)
        assertNull(vm.state.value.deleting)
        assertTrue(vm.state.value.selecting)
        vm.delete()
        vm.deleteClosed(started = true)
        assertFalse(vm.state.value.selecting)
    }

    @Test
    fun `Add to watchlist asks which when the person has several, then saves the ticked titles`() = runTest(main.dispatcher) {
        val matched = movies.map { it.copy(tmdbId = FakeData.tmdbId(it.id)) }
        val vm = SelectViewModel(library, watchlists).also { it.listed(matched) }
        advanceUntilIdle()
        vm.start(matched[0])
        vm.tick(matched[1])
        assertTrue(vm.state.value.canWatchlist)
        vm.addToWatchlist()
        advanceUntilIdle()
        val lists = vm.state.value.choosing
        assertNotNull("the fakes have three watchlists", lists)
        assertTrue(vm.state.value.selecting)
        vm.saveTo(lists!!.first().id)
        assertFalse(vm.state.value.selecting)
        advanceUntilIdle()
        val said = vm.state.value.message!!
        assertTrue(said, said.startsWith("Added ") || said.startsWith("Already on "))
        assertNotNull(vm.state.value.undo)
    }

    @Test
    fun `a show and a movie ticked together mark both`() = runTest(main.dispatcher) {
        val show = FakeData.shows.first { !it.watched }
        val movie = movies.first { !it.watched }
        val vm = SelectViewModel(library).also { it.listed(listOf(movie, show)) }
        vm.start(movie)
        vm.tick(show)
        vm.mark(watched = true)
        advanceUntilIdle()
        assertEquals(Picked(movies = listOf(movie.id), shows = listOf(show.id)), marks.single().second)
        assertEquals("1 movie and 1 show marked watched", vm.state.value.message)
    }

    @Test
    fun `an unmatched file can't be ticked`() {
        val file = movies[0].copy(kind = ItemKind.Unmatched)
        val vm = SelectViewModel(library).also { it.listed(listOf(file)) }
        vm.start(file)
        assertEquals(0, vm.state.value.count)
    }

    private fun BrowseItem.withWatched(watched: Boolean) = copy(watched = watched)
}
