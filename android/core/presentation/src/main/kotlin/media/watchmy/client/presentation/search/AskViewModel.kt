package media.watchmy.client.presentation.search

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import media.watchmy.client.model.AiFeature
import media.watchmy.client.model.AiRepository
import media.watchmy.client.model.AiUnavailableException
import media.watchmy.client.model.AskAnswer
import media.watchmy.client.model.errorMessage
import media.watchmy.client.model.offersAsk
import media.watchmy.client.model.without
import media.watchmy.client.presentation.Latest
import media.watchmy.client.presentation.Load
import media.watchmy.client.presentation.aiCall

/**
 * Ask the library, beside Search, on the phone, the tablet and the TV. Once
 * the words typed read as a question ([offersAsk]) and the person has Ask,
 * Search offers them as Ask; typing sends nothing, only pressing Ask does.
 * The answer is filters the words were read as, and the library's titles
 * that fit; taking a filter off asks the server again without a model.
 *
 * Changing the words puts the answer away. The data layer keeps answers for
 * the sign-in by question, so the same words asked again, or Search shown
 * again, cost no second call.
 */
class AskViewModel(private val ai: AiRepository) : ViewModel() {
    data class State(
        /** The person has Ask on this server: it is offered. */
        val available: Boolean = false,
        /** Whose service the words go to, for "Sends these words to Anthropic". */
        val provider: String? = null,
        val typed: String = "",
        /** The words asked, while their answer is shown or on its way. */
        val question: String? = null,
        val answer: Load<AskAnswer>? = null,
        /** A filter being taken off, by its part. */
        val removing: String? = null,
        val removeError: String? = null,
    ) {
        /** The Ask row shows: the words read as a question, not asked yet. */
        val offered: Boolean get() = available && offersAsk(typed) && answer == null

        /** An answer, or its loading, takes the place of the title results' top. */
        val asking: Boolean get() = answer is Load.Loading
        val ready: AskAnswer? get() = (answer as? Load.Ready)?.data
    }

    private val own = MutableStateFlow(State())
    private val latest = Latest(viewModelScope)

    val state: StateFlow<State> = combine(own, ai.status) { s, status ->
        val available = status.has(AiFeature.Ask)
        s.copy(available = available, provider = status.providerName, answer = s.answer.takeIf { available })
    }.stateIn(viewModelScope, SharingStarted.Eagerly, State())

    /** What is in Search's field. Words other than the ones asked put the answer away. */
    fun typed(text: String) {
        own.update { s ->
            if (s.question != null && text.trim() != s.question) s.copy(typed = text, question = null, answer = null, removing = null, removeError = null)
            else s.copy(typed = text)
        }
    }

    /** Ask: the words go to the server, which reads them on a model. */
    fun ask() {
        val words = own.value.typed.trim()
        if (!state.value.available || words.isEmpty()) return
        own.update { it.copy(question = words, answer = Load.Loading, removing = null, removeError = null) }
        latest.launch {
            aiCall { ai.ask(words, null) }
                .onSuccess { a -> own.update { if (it.question == words) it.copy(answer = Load.Ready(a)) else it } }
                .onFailure { e ->
                    own.update {
                        if (it.question != words) it
                        // No Ask for the person any more: the row leaves with the answer, as the status read again says.
                        else if (e is AiUnavailableException) it.copy(question = null, answer = null)
                        else it.copy(answer = Load.Failed(errorMessage(e)))
                    }
                }
        }
    }

    /**
     * Ask again: after a failed call, the same words go again; after words
     * that couldn't be read as a search, the answer goes so the person can
     * put it another way.
     */
    fun askAgain() {
        val s = own.value
        val failed = s.answer is Load.Failed || s.ready?.failure != null
        if (failed) ask() else own.update { it.copy(question = null, answer = null) }
    }

    /** Takes one filter off; the titles are read again, and no model is asked. */
    fun remove(part: String) {
        val s = own.value
        val answer = s.ready ?: return
        val filter = answer.filter ?: return
        if (s.removing != null) return
        own.update { it.copy(removing = part, removeError = null) }
        latest.launch {
            aiCall { ai.filter(answer.question, filter.without(part), null) }
                .onSuccess { a -> own.update { if (it.question == answer.question) it.copy(answer = Load.Ready(a), removing = null) else it } }
                .onFailure { e ->
                    own.update {
                        if (e is AiUnavailableException) it.copy(question = null, answer = null, removing = null)
                        else it.copy(removing = null, removeError = errorMessage(e))
                    }
                }
        }
    }

    /** Clear: the field is empty again. */
    fun clear() = own.update { State() }
}
