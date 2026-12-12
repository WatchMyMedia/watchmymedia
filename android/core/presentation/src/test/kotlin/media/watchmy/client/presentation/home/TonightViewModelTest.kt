package media.watchmy.client.presentation.home

import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeAiRepository
import media.watchmy.client.model.AiState
import media.watchmy.client.model.TonightState
import media.watchmy.client.presentation.MainDispatcherRule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** Tonight's offer on Home: Turn on Tonight and Not now are each saved once, then Home reads its rows again. */
class TonightViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    @Test
    fun `Turn on Tonight saves the answer, then Home reads its rows`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own)
        assertEquals(TonightState.Offer, ai.tonightNow()!!.state)
        val vm = TonightViewModel(ai)
        var reloads = 0
        vm.answer(true) { reloads++ }
        assertEquals(true, vm.state.value.answering)
        vm.answer(false) { reloads++ }
        runCurrent()
        advanceUntilIdle()
        assertNull(vm.state.value.answering)
        assertEquals(1, reloads)
        assertEquals(TonightState.On, ai.tonightNow()!!.state)
    }

    @Test
    fun `Not now turns the offer off for good`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Server)
        val vm = TonightViewModel(ai)
        vm.answer(false) {}
        advanceUntilIdle()
        assertEquals(TonightState.Off, ai.tonightNow()!!.state)
    }

    @Test
    fun `an answer the server refuses says why, and the offer stays`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own)
        val vm = TonightViewModel(ai)
        ai.state = AiState.Off
        var reloads = 0
        vm.answer(true) { reloads++ }
        advanceUntilIdle()
        assertTrue(vm.state.value.error!!.isNotBlank())
        assertNull(vm.state.value.answering)
        assertEquals(0, reloads)
    }
}
