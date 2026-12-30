package media.watchmy.client.presentation.select

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.BulkDeletePlan
import media.watchmy.client.model.BulkDeleteRefused
import media.watchmy.client.model.BulkDeleteRepository
import media.watchmy.client.model.BulkDeleteRun
import media.watchmy.client.model.BulkDeleteWords
import media.watchmy.client.model.Picked
import media.watchmy.client.model.attempt
import media.watchmy.client.model.errorMessage

/**
 * The one delete dialog for several titles: the server's preview of what
 * each Radarr and Sonarr would do, the choice to keep whole titles in them
 * unmonitored and the import-lists box (unticked), and, away from home, the
 * password again. Delete starts the run on the server, which deletes only
 * what the preview shown said goes, and closes the dialog; the run's line
 * takes it from there. When the server has no record of that preview (it
 * restarted, or the dialog stayed open past ten minutes), the dialog checks
 * again and shows what that says before Delete can be pressed.
 */
class BulkDeleteViewModel(private val deletes: BulkDeleteRepository) : ViewModel() {
    sealed interface Step {
        data object Checking : Step

        data class Confirm(
            val plan: BulkDeletePlan,
            val keep: Boolean = false,
            val exclude: Boolean = false,
            /** Away from home: the password field shows, and Delete waits for it. */
            val needsPassword: Boolean = false,
            val password: String = "",
            val busy: Boolean = false,
            /** The server is asked again what would go: Delete waits for the new preview. */
            val rechecking: Boolean = false,
            val error: String? = null,
        ) : Step {
            val canDelete: Boolean get() = !busy && !rechecking && !plan.running && !plan.nothing && (!needsPassword || password.isNotEmpty())
        }

        data class Failed(val message: String) : Step

        /** Confirmed: the run started; the dialog closes. */
        data class Started(val run: BulkDeleteRun) : Step
    }

    data class State(val picked: Picked? = null, val step: Step = Step.Checking)

    private val _state = MutableStateFlow(State())
    val state: StateFlow<State> = _state.asStateFlow()

    private var job: Job? = null

    /** Opens the dialog for [picked]: asks the server what would go, and whether it wants the password. */
    fun open(picked: Picked) {
        if (_state.value.picked == picked && _state.value.step !is Step.Started) return
        job?.cancel()
        _state.value = State(picked, Step.Checking)
        job = viewModelScope.launch {
            val password = async { attempt { deletes.needsPassword() }.getOrDefault(false) }
            attempt { deletes.preview(picked) }
                .onSuccess { plan -> _state.update { it.copy(step = Step.Confirm(plan, needsPassword = password.await())) } }
                .onFailure { e -> _state.update { it.copy(step = Step.Failed(errorMessage(e))) } }
        }
    }

    /** Remove from Radarr, or Keep in Radarr, unmonitored, which leaves the import lists alone. */
    fun setKeep(keep: Boolean) = confirm { it.copy(keep = keep, exclude = if (keep) false else it.exclude) }

    fun setExclude(exclude: Boolean) = confirm { if (it.keep) it else it.copy(exclude = exclude) }

    fun setPassword(password: String) = confirm { it.copy(password = password, error = null) }

    /** Delete: the password first when away from home, then the run. */
    fun delete() {
        val picked = _state.value.picked ?: return
        val step = _state.value.step as? Step.Confirm ?: return
        if (!step.canDelete) return
        confirm { it.copy(busy = true, error = null) }
        job = viewModelScope.launch {
            if (step.needsPassword) {
                val confirmed = attempt { deletes.confirmPassword(step.password) }
                confirmed.exceptionOrNull()?.let { e ->
                    confirm { it.copy(busy = false, error = errorMessage(e), password = if ((e as? ApiException)?.status == 401) "" else it.password) }
                    return@launch
                }
            }
            // The check names the preview this dialog shows, which the run keeps to.
            attempt { deletes.start(picked, step.plan.check, step.keep, step.exclude) }
                .onSuccess { run -> _state.update { it.copy(step = Step.Started(run)) } }
                .onFailure { e ->
                    when {
                        e is BulkDeleteRefused && e.why == BulkDeleteRefused.Why.Unchecked -> checkAgain(picked, BulkDeleteWords.CHECKED_AGAIN)
                        e is BulkDeleteRefused -> checkAgain(picked, BulkDeleteWords.NOTHING_STARTED)
                        // The server wants the password after all: the confirmation ran out, or the device left home.
                        e is ApiException && e.status == 403 -> confirm { it.copy(busy = false, needsPassword = true, error = BulkDeleteWords.AWAY) }
                        else -> confirm { it.copy(busy = false, error = errorMessage(e)) }
                    }
                }
        }
    }

    /**
     * Asks the server again what would go, keeping the choices made and
     * Delete off until it answers, then says [why]. When nothing goes now,
     * the dialog says so and asks nothing.
     */
    private suspend fun checkAgain(picked: Picked, why: String) {
        confirm { it.copy(busy = false, rechecking = true, error = null) }
        attempt { deletes.preview(picked) }
            .onSuccess { plan -> confirm { it.copy(plan = plan, rechecking = false, error = why) } }
            .onFailure { e -> confirm { it.copy(rechecking = false, error = errorMessage(e)) } }
    }

    /** Cancel, or the dialog closed. */
    fun close() {
        job?.cancel()
        _state.value = State()
    }

    private fun confirm(change: (Step.Confirm) -> Step.Confirm) = _state.update { s -> (s.step as? Step.Confirm)?.let { s.copy(step = change(it)) } ?: s }
}

/**
 * The run of a delete of several, for the line above the tabs: what it is
 * deleting while it goes (with Stop), and what it deleted once it ends
 * (with Dismiss). One for the app, so the person can go elsewhere while it
 * runs; it follows the server's delete events, and reads the run again when
 * they come.
 */
class DeleteRunViewModel(private val deletes: BulkDeleteRepository) : ViewModel() {
    data class State(val run: BulkDeleteRun? = null, val stopping: Boolean = false)

    private val _state = MutableStateFlow(State())
    val state: StateFlow<State> = _state.asStateFlow()

    /** Runs the person dismissed, which stay off the line. */
    private val dismissed = mutableSetOf<String>()

    init {
        viewModelScope.launch { deletes.changes.collect { read() } }
    }

    /** A run started here: on the line at once. */
    fun started(run: BulkDeleteRun) {
        dismissed -= run.id
        _state.update { it.copy(run = run, stopping = false) }
        read()
    }

    /** Reads the run again: once at start, and when an event says it moved on. */
    fun read() {
        if (!deletes.supported) return
        viewModelScope.launch {
            attempt { deletes.current() }.onSuccess { run ->
                // A run that was never on the line here, already over (one from before this sign-in), stays off it.
                val shown = _state.value.run
                val keep = run != null && run.id !in dismissed && (run.running || shown?.id == run.id)
                _state.update { it.copy(run = run.takeIf { keep }, stopping = it.stopping && run?.running == true) }
            }
        }
    }

    fun stop() {
        if (_state.value.run?.running != true) return
        _state.update { it.copy(stopping = true) }
        viewModelScope.launch {
            attempt { deletes.stop() }.onSuccess { run -> if (run != null) _state.update { it.copy(run = run) } }
        }
    }

    fun dismiss() {
        _state.value.run?.id?.let(dismissed::add)
        _state.update { State() }
    }
}
