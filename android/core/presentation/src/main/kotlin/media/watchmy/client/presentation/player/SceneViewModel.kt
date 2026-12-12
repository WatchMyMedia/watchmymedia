package media.watchmy.client.presentation.player

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlin.math.abs
import media.watchmy.client.model.AiFeature
import media.watchmy.client.model.AiRepository
import media.watchmy.client.model.AiUnavailableException
import media.watchmy.client.model.SceneAnswer
import media.watchmy.client.model.SceneAsk
import media.watchmy.client.model.SceneOutcome
import media.watchmy.client.model.SceneQuestion
import media.watchmy.client.model.errorMessage
import media.watchmy.client.presentation.aiCall

/**
 * Questions about what is on screen, from the row at the top of the player,
 * on the phone, the tablet and the TV. The player pauses as a question is
 * asked, and the answer opens over the paused picture with Resume ready.
 *
 * The ViewModel is the player entry's, so turning the phone keeps the
 * answer, and the same question at the same moment is answered from here
 * without a second call. Live TV, a download played offline and a cast
 * show no row ([available] is the screen's to combine with those).
 */
class SceneViewModel(private val ai: AiRepository) : ViewModel() {
    data class State(
        /** The person has questions while watching on this server. */
        val available: Boolean = false,
        /** The model in use reads pictures; without, answers come from the subtitles and say so. */
        val pictures: Boolean = true,
        /** The question on screen; null while the panel is closed. */
        val asked: SceneAsk? = null,
        val answer: SceneAnswer? = null,
        /** A call that didn't reach the server, in its words. */
        val error: String? = null,
    ) {
        val open: Boolean get() = asked != null
        val waiting: Boolean get() = asked != null && answer == null && error == null

        /** The answer, or why there is none, is a failure the panel draws in place. */
        val failed: Boolean get() = error != null || answer?.outcome == SceneOutcome.Failed

        /** The failure is the limit of the person's share: the panel says until when, and how a key of their own avoids it. */
        val limit: Boolean get() = answer?.outcome == SceneOutcome.Failed && answer.failure?.reason == "limit"
    }

    private val own = MutableStateFlow(State())
    private val answered = HashMap<SceneAsk, SceneAnswer>()
    private val pending = HashSet<SceneAsk>()

    val state: StateFlow<State> = combine(own, ai.status) { s, status ->
        val available = status.has(AiFeature.Scene)
        if (!available) State() else s.copy(available = true, pictures = status.key?.pictures != false)
    }.stateIn(viewModelScope, SharingStarted.Eagerly, State())

    /**
     * Asks [ask], or shows its answer again when it was asked at this moment
     * before. A call on its way is never dropped: closing the panel or
     * asking something else leaves it to finish, and its answer is kept for
     * when the same is asked again.
     *
     * A moment is a few seconds wide ([SAME_MOMENT_MS]): the first question
     * reads the position while the picture still plays and the pause lands
     * a little later, so the same question after Back, at the paused
     * picture, comes a fraction of a second on. A phone emulator asked the
     * model twice that way, at 0:31.2 and 0:31.8.
     */
    fun ask(ask: SceneAsk) {
        if (!state.value.available) return
        val asked = ask.copy(text = ask.text?.trim()?.takeIf { ask.question == SceneQuestion.Own && it.isNotEmpty() })
        if (asked.question == SceneQuestion.Own && asked.text == null) return
        val normal = (answered.keys + pending).firstOrNull { it.sameMomentAs(asked) } ?: asked
        answered[normal]?.let { a ->
            own.update { it.copy(asked = normal, answer = a, error = null) }
            return
        }
        own.update { it.copy(asked = normal, answer = null, error = null) }
        if (!pending.add(normal)) return
        viewModelScope.launch {
            val result = aiCall { ai.askAboutScene(normal, null) }
            pending.remove(normal)
            result
                .onSuccess { a ->
                    if (a.outcome != SceneOutcome.Failed) answered[normal] = a
                    own.update { if (it.asked == normal) it.copy(answer = a) else it }
                }
                .onFailure { e ->
                    own.update {
                        if (it.asked != normal) it
                        else if (e is AiUnavailableException) State()
                        else it.copy(error = errorMessage(e))
                    }
                }
        }
    }

    /** Ask again, after a failure: the same question at the same moment. */
    fun retry() {
        val asked = own.value.asked ?: return
        answered.remove(asked)
        ask(asked)
    }

    /** Resume, Close, Back: the panel goes; the screen plays on itself. */
    fun close() {
        own.update { it.copy(asked = null, answer = null, error = null) }
    }

    private fun SceneAsk.sameMomentAs(other: SceneAsk): Boolean =
        copy(positionMs = other.positionMs) == other && abs(positionMs - other.positionMs) <= SAME_MOMENT_MS

    companion object {
        /** How far apart two asks of one question can be and still be one moment. */
        const val SAME_MOMENT_MS = 3_000L
    }
}
