package media.watchmy.client.presentation.settings

import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeAiRepository
import media.watchmy.client.model.AiProvider
import media.watchmy.client.model.AiState
import media.watchmy.client.presentation.MainDispatcherRule
import media.watchmy.client.presentation.settings.AiAddKeyViewModel.Step
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * Add your key: the key is checked before anything is saved, a model is
 * chosen, and it is saved. The key is never in the state, so nothing that
 * saves or shows the state can hold it.
 */
class AiAddKeyViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    // Fictional keys: the fake takes any that starts with "test-".
    private val good = "test-key-for-the-fake-0042"
    private val refused = "test-refused-key-0007"

    @Test
    fun `a key that works goes on to its models, the suggested one chosen`() = runTest(main.dispatcher) {
        val vm = AiAddKeyViewModel(FakeAiRepository(AiState.NoKey))
        vm.typed(good)
        assertTrue(vm.state.value.typed)
        vm.check()
        assertTrue(vm.state.value.checking)
        advanceUntilIdle()
        val s = vm.state.value
        assertEquals(Step.Model, s.step)
        assertEquals("claude-opus-5-5", s.model)
        assertEquals("0042", s.last4)
        assertFalse("the key itself is never in the state", s.toString().contains(good))
    }

    @Test
    fun `a refused key stays on the key's step, and typing again clears the refusal`() = runTest(main.dispatcher) {
        val vm = AiAddKeyViewModel(FakeAiRepository(AiState.NoKey))
        vm.typed(refused)
        vm.check()
        advanceUntilIdle()
        assertEquals(Step.Key, vm.state.value.step)
        assertEquals("refused", vm.state.value.check!!.problem)
        vm.typed(good)
        assertNull(vm.state.value.check)
    }

    @Test
    fun `Save key and use it saves the chosen model and says what changed`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Server)
        val vm = AiAddKeyViewModel(ai)
        vm.chooseProvider(AiProvider.OpenAi)
        vm.typed(good)
        vm.check()
        advanceUntilIdle()
        vm.chooseModel("gpt-test-text")
        vm.save()
        advanceUntilIdle()
        val s = vm.state.value
        assertEquals(Step.Saved, s.step)
        assertEquals(AiState.Own, s.saved!!.status.state)
        assertEquals("gpt-test-text", s.saved!!.ownKey!!.model)
        assertEquals(AiState.Own, ai.status.value.state)
    }

    @Test
    fun `a save that fails keeps the step and its choice`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.NoKey)
        val vm = AiAddKeyViewModel(ai)
        vm.typed(good)
        vm.check()
        advanceUntilIdle()
        ai.keyCallFails = "The server didn’t answer."
        vm.save()
        advanceUntilIdle()
        assertEquals(Step.Model, vm.state.value.step)
        assertTrue(vm.state.value.saveFailed)
        assertEquals("claude-opus-5-5", vm.state.value.model)
        assertEquals(AiState.NoKey, ai.status.value.state)
    }

    @Test
    fun `back to the key starts the field again, with nothing kept`() = runTest(main.dispatcher) {
        val vm = AiAddKeyViewModel(FakeAiRepository(AiState.NoKey))
        vm.chooseProvider(AiProvider.Google)
        vm.typed(good)
        vm.check()
        advanceUntilIdle()
        vm.backToKey()
        val s = vm.state.value
        assertEquals(Step.Key, s.step)
        assertEquals(AiProvider.Google, s.provider)
        assertFalse(s.typed)
        vm.save()
        advanceUntilIdle()
        assertNull("nothing to save once the key is gone", vm.state.value.saved)
        vm.check()
        assertFalse("and nothing to check", vm.state.value.checking)
    }
}
