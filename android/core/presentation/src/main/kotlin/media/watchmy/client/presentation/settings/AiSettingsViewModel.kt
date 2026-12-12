package media.watchmy.client.presentation.settings

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import media.watchmy.client.model.AiChange
import media.watchmy.client.model.AiModel
import media.watchmy.client.model.AiRepository
import media.watchmy.client.model.AiStatus
import media.watchmy.client.model.MyAi
import media.watchmy.client.model.errorMessage
import media.watchmy.client.presentation.Load
import media.watchmy.client.presentation.ShownPage
import media.watchmy.client.presentation.aiCall

/**
 * Settings › AI, on the phone, the tablet and the TV: whose key the
 * person's AI features use, their own key (check it again, change its
 * model, remove it) and their switches. Adding or replacing a key is
 * [AiAddKeyViewModel]'s. The page is read each time it opens and on
 * ai.changed (another device, an admin).
 *
 * [status] is what the data layer last read, which decides whether the
 * page is offered at all ([AiStatus.shown]).
 */
class AiSettingsViewModel(private val ai: AiRepository) : ViewModel(), ShownPage {
    data class State(
        val my: Load<MyAi> = Load.Loading,
        /** Switches on their way to the server, by feature: drawn as asked. */
        val switching: Map<String, Boolean> = emptyMap(),
        /** A switch the server refused, with why: shown under the switches. */
        val switchError: String? = null,
        /** The change that didn't save, for Try again. */
        val switchFailed: Pair<String, Boolean>? = null,
        val rechecking: Boolean = false,
        val recheckError: String? = null,
        /** The remove dialog is open. */
        val confirmRemove: Boolean = false,
        val removing: Boolean = false,
        val removeFailed: Boolean = false,
        /** Change model: the models the saved key can use, while its sheet is open. */
        val models: Load<List<AiModel>>? = null,
        val modelSaving: String? = null,
        val modelError: String? = null,
    ) {
        val value: MyAi? get() = (my as? Load.Ready)?.data
    }

    private val _state = MutableStateFlow(State())
    val state: StateFlow<State> = _state.asStateFlow()

    val status: StateFlow<AiStatus> = ai.status

    private var shown = true

    init {
        load()
        viewModelScope.launch {
            ai.changes.collect { if (it is AiChange.Status && shown && !busy()) load(quiet = true) }
        }
    }

    private fun busy() = _state.value.let { it.switching.isNotEmpty() || it.removing || it.rechecking || it.modelSaving != null }

    override fun setShown(shown: Boolean) {
        val opened = shown && !this.shown
        this.shown = shown
        if (opened) load(quiet = true)
    }

    fun retry() = load()

    private fun load(quiet: Boolean = false) {
        if (!quiet || _state.value.value == null) _state.update { it.copy(my = Load.Loading) }
        viewModelScope.launch {
            aiCall { ai.my() }
                .onSuccess { my -> _state.update { it.copy(my = Load.Ready(my)) } }
                .onFailure { e -> if (!quiet || _state.value.value == null) _state.update { it.copy(my = Load.Failed(errorMessage(e))) } }
        }
    }

    /** Turns a switch; drawn at once, and put back with why if the server refuses. */
    fun setSwitch(feature: String, on: Boolean) {
        if (feature in _state.value.switching) return
        _state.update { it.copy(switching = it.switching + (feature to on), switchError = null, switchFailed = null) }
        viewModelScope.launch {
            aiCall { ai.setSwitches(mapOf(feature to on)) }
                .onSuccess { my -> _state.update { it.copy(my = Load.Ready(my), switching = it.switching - feature) } }
                .onFailure { e -> _state.update { it.copy(switching = it.switching - feature, switchError = errorMessage(e), switchFailed = feature to on) } }
        }
    }

    /** The banner's Check it again, after the provider refused the person's key. */
    fun recheck() {
        if (_state.value.rechecking) return
        _state.update { it.copy(rechecking = true, recheckError = null) }
        viewModelScope.launch {
            aiCall { ai.recheckKey() }
                .onSuccess { my ->
                    val still = my.ownKey?.refused == true
                    _state.update { it.copy(my = Load.Ready(my), rechecking = false, recheckError = if (still) "${my.ownKey?.providerName ?: "The provider"} still refuses it." else null) }
                }
                .onFailure { e -> _state.update { it.copy(rechecking = false, recheckError = errorMessage(e)) } }
        }
    }

    fun askRemove() = _state.update { it.copy(confirmRemove = true, removeFailed = false) }

    fun keepKey() = _state.update { it.copy(confirmRemove = false, removeFailed = false) }

    /** Removes the key; the dialog stays open with its failure if the server refuses. */
    fun remove() {
        if (_state.value.removing) return
        _state.update { it.copy(removing = true, removeFailed = false) }
        viewModelScope.launch {
            aiCall { ai.removeKey() }
                .onSuccess { my -> _state.update { it.copy(my = Load.Ready(my), removing = false, confirmRemove = false) } }
                .onFailure { _state.update { it.copy(removing = false, removeFailed = true) } }
        }
    }

    /** Opens Change model: the models the saved key can use. Asking for them costs nothing. */
    fun openModels() {
        _state.update { it.copy(models = Load.Loading, modelError = null) }
        viewModelScope.launch {
            aiCall { ai.models() }
                .onSuccess { list -> _state.update { if (it.models == null) it else it.copy(models = Load.Ready(list)) } }
                .onFailure { e -> _state.update { if (it.models == null) it else it.copy(models = Load.Failed(errorMessage(e))) } }
        }
    }

    fun closeModels() = _state.update { it.copy(models = null, modelSaving = null, modelError = null) }

    fun chooseModel(model: String) {
        if (_state.value.modelSaving != null) return
        if (model == _state.value.value?.ownKey?.model) return closeModels()
        _state.update { it.copy(modelSaving = model, modelError = null) }
        viewModelScope.launch {
            aiCall { ai.setModel(model) }
                .onSuccess { my -> _state.update { it.copy(my = Load.Ready(my), models = null, modelSaving = null) } }
                .onFailure { e -> _state.update { it.copy(modelSaving = null, modelError = errorMessage(e)) } }
        }
    }

    /** A key was saved on the Add your key flow: what it answered is the page now. */
    fun saved(my: MyAi) = _state.update { it.copy(my = Load.Ready(my)) }

    /** Try again, under a switch that didn't save: the same change again. */
    fun retrySwitch() {
        val (feature, on) = _state.value.switchFailed ?: return
        setSwitch(feature, on)
    }
}

