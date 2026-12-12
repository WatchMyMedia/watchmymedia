package media.watchmy.client.presentation.detail

import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeAiRepository
import media.watchmy.client.fake.FakeData
import media.watchmy.client.model.AiFailure
import media.watchmy.client.model.AiFeature
import media.watchmy.client.model.AiState
import media.watchmy.client.model.RecapState
import media.watchmy.client.presentation.MainDispatcherRule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** Recap on the show page: offered once there is a place, made once, kept, and never asked for twice. */
class RecapViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    private val show = FakeData.shows.first().id

    @Test
    fun `Recap is offered up to the person's place, without making one`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own)
        val vm = RecapViewModel(ai, show)
        advanceUntilIdle()
        val s = vm.state.value
        assertTrue(s.offered)
        assertEquals(RecapState.None, s.recap!!.state)
        assertEquals(0, ai.recapsMade)
    }

    @Test
    fun `without Recap on the server it isn't offered`() = runTest(main.dispatcher) {
        val vm = RecapViewModel(FakeAiRepository(AiState.Server).apply { withheld = setOf(AiFeature.Recap) }, show)
        advanceUntilIdle()
        assertFalse(vm.state.value.offered)
        val older = RecapViewModel(FakeAiRepository(), show)
        advanceUntilIdle()
        assertFalse(older.state.value.offered)
    }

    @Test
    fun `opening makes it once, and closing and opening again doesn't ask again`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own)
        val vm = RecapViewModel(ai, show)
        advanceUntilIdle()
        vm.open()
        runCurrent()
        assertTrue(vm.state.value.open)
        assertTrue(vm.state.value.making)
        advanceUntilIdle()
        assertEquals(RecapState.Ready, vm.state.value.recap!!.state)
        vm.close()
        runCurrent()
        assertFalse(vm.state.value.open)
        vm.open()
        vm.setShown(false)
        vm.setShown(true)
        advanceUntilIdle()
        assertEquals(1, ai.recapsMade)
        assertEquals(RecapState.Ready, vm.state.value.recap!!.state)
    }

    @Test
    fun `a recap that fails says why, and Try again makes it`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Server).apply { recapFailure = AiFailure("provider", own = false, providerName = "Anthropic") }
        val vm = RecapViewModel(ai, show)
        advanceUntilIdle()
        vm.open()
        advanceUntilIdle()
        assertEquals("the failure stays though the server says the recap changed", RecapState.Failed, vm.state.value.recap!!.state)
        assertEquals(1, ai.recapsMade)
        ai.recapFailure = null
        vm.retry()
        advanceTimeBy(100)
        assertTrue(vm.state.value.making)
        advanceUntilIdle()
        assertEquals(RecapState.Ready, vm.state.value.recap!!.state)
        assertNull(vm.state.value.error)
    }

    @Test
    fun `AI turned off takes Recap away`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own)
        val vm = RecapViewModel(ai, show)
        advanceUntilIdle()
        ai.state = AiState.Off
        advanceUntilIdle()
        assertFalse(vm.state.value.offered)
    }
}
