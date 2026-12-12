package media.watchmy.client.presentation.player

import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeAiRepository
import media.watchmy.client.model.AiFailure
import media.watchmy.client.model.AiFeature
import media.watchmy.client.model.AiState
import media.watchmy.client.model.SceneAsk
import media.watchmy.client.model.SceneOutcome
import media.watchmy.client.model.SceneQuestion
import media.watchmy.client.presentation.MainDispatcherRule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** Questions while watching: asked once per moment, answers kept, failures drawn in place. */
class SceneViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    private val who = SceneAsk(fileId = 7, positionMs = 1_420_000, question = SceneQuestion.Who)

    @Test
    fun `a question waits, then answers with who is in the picture`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own)
        val vm = SceneViewModel(ai)
        runCurrent()
        assertTrue(vm.state.value.available)
        vm.ask(who)
        runCurrent()
        assertTrue(vm.state.value.waiting)
        advanceUntilIdle()
        val a = vm.state.value.answer!!
        assertEquals(SceneOutcome.Answer, a.outcome)
        assertEquals(listOf(1, 2), a.people.map { it.number })
        assertFalse(vm.state.value.waiting)
    }

    @Test
    fun `the same question at the same moment is answered again without a call`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own)
        val vm = SceneViewModel(ai)
        runCurrent()
        vm.ask(who)
        advanceUntilIdle()
        vm.close()
        runCurrent()
        assertFalse(vm.state.value.open)
        vm.ask(who)
        runCurrent()
        assertEquals(SceneOutcome.Answer, vm.state.value.answer!!.outcome)
        assertEquals(1, ai.sceneAsks)
    }

    @Test
    fun `the same question a moment on, at the paused picture, is the same moment`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own)
        val vm = SceneViewModel(ai)
        runCurrent()
        // Asked while playing at 23:40.0; the pause landed at 23:40.6, and Back closed the answer there.
        vm.ask(who)
        advanceUntilIdle()
        vm.close()
        vm.ask(who.copy(positionMs = who.positionMs + 600))
        runCurrent()
        assertEquals(SceneOutcome.Answer, vm.state.value.answer!!.outcome)
        assertEquals(who.positionMs, vm.state.value.asked!!.positionMs)
        assertEquals(1, ai.sceneAsks)
        // Further on it is another moment, and so is another question.
        vm.close()
        vm.ask(who.copy(positionMs = who.positionMs + 10_000))
        advanceUntilIdle()
        vm.close()
        vm.ask(who.copy(question = SceneQuestion.Happened))
        advanceUntilIdle()
        assertEquals(3, ai.sceneAsks)
    }

    @Test
    fun `closing while it waits doesn't drop the call, and its answer is kept`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own)
        val vm = SceneViewModel(ai)
        runCurrent()
        vm.ask(who)
        runCurrent()
        vm.close()
        advanceUntilIdle()
        assertNull(vm.state.value.answer)
        vm.ask(who)
        runCurrent()
        assertTrue(vm.state.value.answer != null)
        assertEquals(1, ai.sceneAsks)
    }

    @Test
    fun `an own question needs words`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own)
        val vm = SceneViewModel(ai)
        runCurrent()
        vm.ask(who.copy(question = SceneQuestion.Own, text = "   "))
        assertFalse(vm.state.value.open)
        vm.ask(who.copy(question = SceneQuestion.Own, text = " What buoy does he mean? "))
        advanceUntilIdle()
        assertEquals("What buoy does he mean?", vm.state.value.asked!!.text)
        assertEquals(SceneOutcome.Answer, vm.state.value.answer!!.outcome)
    }

    @Test
    fun `the share's limit is a failure of its own, and Try again asks again`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Server).apply { sceneFailure = AiFailure("limit", own = false, untilMs = 1_900_000_000_000) }
        val vm = SceneViewModel(ai)
        runCurrent()
        vm.ask(who)
        advanceUntilIdle()
        assertTrue(vm.state.value.failed)
        assertTrue(vm.state.value.limit)
        ai.sceneFailure = null
        vm.retry()
        advanceUntilIdle()
        assertFalse(vm.state.value.failed)
        assertEquals("a failure isn't kept as an answer", 2, ai.sceneAsks)
    }

    @Test
    fun `without Scene for the person the row isn't offered and nothing is asked`() = runTest(main.dispatcher) {
        val ai = FakeAiRepository(AiState.Own).apply { withheld = setOf(AiFeature.Scene) }
        val vm = SceneViewModel(ai)
        runCurrent()
        assertFalse(vm.state.value.available)
        vm.ask(who)
        advanceUntilIdle()
        assertFalse(vm.state.value.open)
        assertEquals(0, ai.sceneAsks)
    }
}
