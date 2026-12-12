package media.watchmy.client.presentation.search

import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeAiRepository
import media.watchmy.client.model.AiFailure
import media.watchmy.client.model.AiFeature
import media.watchmy.client.model.AiState
import media.watchmy.client.model.AskOutcome
import media.watchmy.client.presentation.Load
import media.watchmy.client.presentation.MainDispatcherRule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** Ask on Search: offered for a question, sent only by Ask, read as filters that come off one by one. */
class AskViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    private var latency = 0L

    private fun own() = FakeAiRepository(AiState.Own, latencyMs = { latency })

    @Test
    fun `a question offers Ask, a word or two doesn't, and typing sends nothing`() = runTest(main.dispatcher) {
        val ai = own()
        val vm = AskViewModel(ai)
        advanceUntilIdle()
        vm.typed("harbor")
        assertFalse(vm.state.value.offered)
        vm.typed("short comedies from the 90s")
        advanceUntilIdle()
        assertTrue(vm.state.value.offered)
        assertEquals("Anthropic", vm.state.value.provider)
        assertEquals(0, ai.asks)
    }

    @Test
    fun `without Ask on the server, nothing is offered`() = runTest(main.dispatcher) {
        val off = AskViewModel(FakeAiRepository())
        off.typed("short comedies from the 90s")
        advanceUntilIdle()
        assertFalse(off.state.value.offered)
        val withheld = FakeAiRepository(AiState.Server).apply { this.withheld = setOf(AiFeature.Ask) }
        val vm = AskViewModel(withheld)
        vm.typed("short comedies from the 90s")
        advanceUntilIdle()
        assertFalse(vm.state.value.offered)
    }

    @Test
    fun `Ask reads the words as filters and finds the titles`() = runTest(main.dispatcher) {
        val ai = own()
        val vm = AskViewModel(ai)
        advanceUntilIdle()
        vm.typed("crime movies I haven't seen")
        latency = 50
        vm.ask()
        runCurrent()
        assertTrue(vm.state.value.asking)
        advanceUntilIdle()
        val a = vm.state.value.ready!!
        assertEquals(AskOutcome.Results, a.outcome)
        assertEquals(listOf("kind", "genres", "watched"), a.parts.map { it.part })
        assertFalse("the answer replaces the offer", vm.state.value.offered)
        assertEquals(1, ai.asks)
    }

    @Test
    fun `nothing that fits offers the filters to go without`() = runTest(main.dispatcher) {
        val vm = AskViewModel(own())
        advanceUntilIdle()
        vm.typed("comedy movies I haven't seen")
        vm.ask()
        advanceUntilIdle()
        val a = vm.state.value.ready!!
        assertEquals(AskOutcome.Nothing, a.outcome)
        assertTrue(a.widen.isNotEmpty())
        vm.remove(a.widen.first().part)
        advanceUntilIdle()
        assertEquals(AskOutcome.Results, vm.state.value.ready!!.outcome)
    }

    @Test
    fun `taking a filter off reads the titles again without asking the model`() = runTest(main.dispatcher) {
        val ai = own()
        val vm = AskViewModel(ai)
        advanceUntilIdle()
        vm.typed("comedy movies I haven't seen")
        vm.ask()
        advanceUntilIdle()
        latency = 50
        vm.remove("genres")
        runCurrent()
        assertEquals("genres", vm.state.value.removing)
        advanceUntilIdle()
        assertNull(vm.state.value.removing)
        assertEquals(listOf("kind", "watched"), vm.state.value.ready!!.parts.map { it.part })
        assertEquals(1, ai.asks)
    }

    @Test
    fun `other words put the answer away, and the same words keep it`() = runTest(main.dispatcher) {
        val vm = AskViewModel(own())
        advanceUntilIdle()
        vm.typed("comedy movies I haven't seen")
        vm.ask()
        advanceUntilIdle()
        vm.typed("comedy movies I haven't seen ")
        advanceUntilIdle()
        assertTrue(vm.state.value.answer is Load.Ready)
        vm.typed("comedy shows I haven't seen")
        advanceUntilIdle()
        assertNull(vm.state.value.answer)
        assertTrue(vm.state.value.offered)
    }

    @Test
    fun `words it couldn't read give plain matches, and Ask again puts it another way`() = runTest(main.dispatcher) {
        val ai = own().apply { askFailure = AiFailure("unclear", own = true, providerName = "Anthropic") }
        val vm = AskViewModel(ai)
        advanceUntilIdle()
        vm.typed("something zzz with Harbor in it")
        vm.ask()
        advanceUntilIdle()
        assertEquals(AskOutcome.Unclear, vm.state.value.ready!!.outcome)
        ai.askFailure = null
        vm.askAgain()
        advanceUntilIdle()
        assertEquals("a failure asks the same words again", 2, ai.asks)
    }

    @Test
    fun `AI turned off for the person takes the answer and the offer away`() = runTest(main.dispatcher) {
        val ai = own()
        val vm = AskViewModel(ai)
        advanceUntilIdle()
        vm.typed("comedy movies I haven't seen")
        vm.ask()
        advanceUntilIdle()
        ai.state = AiState.Off
        advanceUntilIdle()
        assertNull(vm.state.value.answer)
        assertFalse(vm.state.value.offered)
    }
}
