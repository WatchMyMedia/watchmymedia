package media.watchmy.client.presentation.settings

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import media.watchmy.client.model.AiKeyCheck
import media.watchmy.client.model.AiModel
import media.watchmy.client.model.AiProvider
import media.watchmy.client.model.AiRepository
import media.watchmy.client.model.MyAi
import media.watchmy.client.model.errorMessage
import media.watchmy.client.presentation.aiCall

/**
 * Add your key (and Replace key), on phones and tablets only: a key is long,
 * and is never typed on a TV. Three steps: the key, checked with its
 * provider (which saves nothing); the model; and what was saved.
 *
 * The key is typed once and sent to the server. It is held here, in memory,
 * only between the check and the save, and never in [state], a saved
 * state, a log or a message: the field that takes it is a plain remembered
 * one, so a key never outlives the process either. It is dropped once
 * saved, when the person goes back to change it, and when the flow closes.
 */
class AiAddKeyViewModel(private val ai: AiRepository) : ViewModel() {
    enum class Step { Key, Model, Saved }

    data class State(
        val step: Step = Step.Key,
        val provider: AiProvider = AiProvider.Anthropic,
        /** Something is in the field: Check this key can be pressed. */
        val typed: Boolean = false,
        val checking: Boolean = false,
        /** What the provider said of the key, once checked: its models, or why not. */
        val check: AiKeyCheck? = null,
        /** A check that failed to reach the server, in its words. */
        val checkError: String? = null,
        val model: String? = null,
        /** The key's last four characters once it works, as the server would show them: "Ends in ••••7Q2f". */
        val last4: String = "",
        val saving: Boolean = false,
        val saveFailed: Boolean = false,
        /** What the server said once the key was saved: step 3. */
        val saved: MyAi? = null,
    ) {
        val models: List<AiModel> get() = check?.models.orEmpty()
        val chosen: AiModel? get() = models.firstOrNull { it.id == model }
    }

    private val _state = MutableStateFlow(State())
    val state: StateFlow<State> = _state.asStateFlow()

    /** The key between its check and its save; never in [state]. */
    private var key: String = ""

    fun chooseProvider(provider: AiProvider) {
        if (_state.value.checking) return
        _state.update { it.copy(provider = provider, check = null, checkError = null) }
    }

    /** What is in the field now. Changing it after a refusal clears the refusal. */
    fun typed(text: String) {
        key = text
        _state.update { it.copy(typed = text.isNotBlank(), check = it.check?.takeIf { c -> c.ok }, checkError = null) }
    }

    /** Check this key: the provider lists the models it can use; nothing is saved. */
    fun check() {
        val s = _state.value
        if (s.checking || key.isBlank()) return
        _state.update { it.copy(checking = true, check = null, checkError = null) }
        viewModelScope.launch {
            aiCall { ai.checkKey(s.provider, key.trim()) }
                .onSuccess { check ->
                    val model = (check.models.firstOrNull { it.suggested } ?: check.models.firstOrNull())?.id
                    _state.update {
                        it.copy(
                            checking = false,
                            check = check,
                            step = if (check.ok && check.models.isNotEmpty()) Step.Model else Step.Key,
                            model = model,
                            last4 = if (check.ok) key.trim().takeLast(4) else "",
                        )
                    }
                }
                .onFailure { e -> _state.update { it.copy(checking = false, checkError = errorMessage(e)) } }
        }
    }

    /** ← Key: back to the field, which starts empty again, since the key isn't kept. */
    fun backToKey() {
        key = ""
        _state.update { State(provider = it.provider) }
    }

    fun chooseModel(id: String) = _state.update { if (it.saving) it else it.copy(model = id, saveFailed = false) }

    /** Save key and use it. A failure keeps the step and its choices, and says nothing changed. */
    fun save() {
        val s = _state.value
        val model = s.model ?: return
        if (s.saving || key.isBlank()) return
        _state.update { it.copy(saving = true, saveFailed = false) }
        viewModelScope.launch {
            aiCall { ai.saveKey(s.provider, key.trim(), model) }
                .onSuccess { my ->
                    key = ""
                    _state.update { it.copy(saving = false, saved = my, step = Step.Saved) }
                }
                .onFailure { _state.update { it.copy(saving = false, saveFailed = true) } }
        }
    }

    override fun onCleared() {
        key = ""
    }
}
