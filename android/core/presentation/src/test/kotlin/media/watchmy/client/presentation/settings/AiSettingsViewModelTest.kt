package media.watchmy.client.presentation.settings

import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeAiRepository
import media.watchmy.client.model.AiFeature
import media.watchmy.client.model.AiState
import media.watchmy.client.presentation.Load
import media.watchmy.client.presentation.MainDispatcherRule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** Settings › AI: whose key, the switches, the key's checks, its model and removing it. */
class AiSettingsViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    @Test
    fun `the page reads whose key is in use and each switch`() = runTest(main.dispatcher) {
        val vm = AiSettingsViewModel(FakeAiRepository(AiState.Own))
        assertTrue(vm.state.value.my is Load.Loading)
        advanceUntilIdle()
        val my = vm.state.value.value!!
        assertEquals(AiState.Own, my.status.state)
        assertTrue(my.ownKey!!.last4.isNotBlank())
        assertEquals(listOf("scene", "recap", "ask", "tonight"), my.switches.map { it.feature })
    }

    @Test
    fun `a switch is drawn at once and saved`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Server)
        val vm = AiSettingsViewModel(ai)
        advanceUntilIdle()
        vm.setSwitch(AiFeature.Ask.wire, false)
        assertEquals(false, vm.state.value.switching[AiFeature.Ask.wire])
        advanceUntilIdle()
        assertTrue(vm.state.value.switching.isEmpty())
        assertFalse(vm.state.value.value!!.switches.first { it.feature == "ask" }.on)
        assertFalse(ai.status.value.has(AiFeature.Ask))
    }

    @Test
    fun `a switch the server refuses goes back, says why and tries again`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Server)
        val vm = AiSettingsViewModel(ai)
        advanceUntilIdle()
        ai.state = AiState.Off
        vm.setSwitch(AiFeature.Recap.wire, false)
        advanceUntilIdle()
        val s = vm.state.value
        assertTrue(s.switching.isEmpty())
        assertEquals(AiFeature.Recap.wire to false, s.switchFailed)
        assertTrue(s.switchError!!.isNotBlank())
        ai.state = AiState.Server
        advanceUntilIdle()
        vm.retrySwitch()
        advanceUntilIdle()
        assertNull(vm.state.value.switchFailed)
        assertFalse(vm.state.value.value!!.switches.first { it.feature == "recap" }.on)
    }

    @Test
    fun `Check it again says when the provider still refuses the key`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Failing)
        val vm = AiSettingsViewModel(ai)
        advanceUntilIdle()
        assertTrue(vm.state.value.value!!.ownKey!!.refused)
        vm.recheck()
        assertTrue(vm.state.value.rechecking)
        advanceUntilIdle()
        assertFalse(vm.state.value.rechecking)
        assertFalse("the fake's provider takes the key again", vm.state.value.value!!.ownKey!!.refused)
        assertNull(vm.state.value.recheckError)
    }

    @Test
    fun `Check it again names the provider when it still refuses the key`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Failing)
        val vm = AiSettingsViewModel(ai)
        advanceUntilIdle()
        ai.keyProblem = "refused"
        vm.recheck()
        advanceUntilIdle()
        assertEquals("Anthropic still refuses it.", vm.state.value.recheckError)
    }

    @Test
    fun `Remove key asks first, and a failure keeps the dialog with its words`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own)
        val vm = AiSettingsViewModel(ai)
        advanceUntilIdle()
        vm.askRemove()
        assertTrue(vm.state.value.confirmRemove)
        ai.keyCallFails = "The server didn’t answer."
        vm.remove()
        advanceUntilIdle()
        assertTrue(vm.state.value.confirmRemove)
        assertTrue(vm.state.value.removeFailed)
        ai.keyCallFails = null
        vm.remove()
        advanceUntilIdle()
        assertFalse(vm.state.value.confirmRemove)
        assertNull(vm.state.value.value!!.ownKey)
    }

    @Test
    fun `Change model lists the key's models and saves the one chosen`() = runTest(main.dispatcher) {
        val vm = AiSettingsViewModel(FakeAiRepository(AiState.Own))
        advanceUntilIdle()
        vm.openModels()
        assertTrue(vm.state.value.models is Load.Loading)
        advanceUntilIdle()
        val models = (vm.state.value.models as Load.Ready).data
        val other = models.first { it.id != vm.state.value.value!!.ownKey!!.model }
        vm.chooseModel(other.id)
        assertEquals(other.id, vm.state.value.modelSaving)
        advanceUntilIdle()
        assertNull(vm.state.value.models)
        assertEquals(other.id, vm.state.value.value!!.ownKey!!.model)
    }

    @Test
    fun `AI turned off while the page is shown reads the page again`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own)
        val vm = AiSettingsViewModel(ai)
        advanceUntilIdle()
        ai.state = AiState.NoKey
        runCurrent()
        advanceUntilIdle()
        assertEquals(AiState.NoKey, vm.state.value.value!!.status.state)
    }
}
