package media.watchmy.client.presentation.home

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import media.watchmy.client.model.AiRepository
import media.watchmy.client.model.AiStatus
import media.watchmy.client.model.RequestOptions
import media.watchmy.client.model.RequestRepository
import media.watchmy.client.model.attempt
import media.watchmy.client.model.errorMessage
import media.watchmy.client.presentation.aiCall

/**
 * Home's Tonight row's own actions: answering its offer (Turn on Tonight, Not
 * now). The row itself is one of Home's rows ([HomeViewModel]), which reads
 * Home again once the answer is in ([then]), as it does for tonight.changed.
 */
class TonightViewModel(
    private val ai: AiRepository,
    private val requests: RequestRepository = RequestRepository.Unavailable,
) : ViewModel() {
    data class State(
        /** The answer on its way: true for Turn on Tonight, false for Not now. */
        val answering: Boolean? = null,
        val error: String? = null,
    )

    private val _state = MutableStateFlow(State())
    val state: StateFlow<State> = _state.asStateFlow()

    /** Whose key and provider the offer names. */
    val status: StateFlow<AiStatus> = ai.status

    private val _options = MutableStateFlow(RequestOptions.None)

    /** What a request may be, for Worth asking for's Request: read once it has titles. */
    val options: StateFlow<RequestOptions> = _options.asStateFlow()
    private var optionsAsked = false

    fun loadOptions() {
        if (optionsAsked) return
        optionsAsked = true
        viewModelScope.launch { attempt { requests.options() }.onSuccess { _options.value = it }.onFailure { optionsAsked = false } }
    }

    fun answer(on: Boolean, then: () -> Unit) {
        if (_state.value.answering != null) return
        _state.update { State(answering = on) }
        viewModelScope.launch {
            aiCall { ai.setTonight(on) }
                .onSuccess {
                    _state.update { State() }
                    then()
                }
                .onFailure { e -> _state.update { State(error = errorMessage(e)) } }
        }
    }
}
