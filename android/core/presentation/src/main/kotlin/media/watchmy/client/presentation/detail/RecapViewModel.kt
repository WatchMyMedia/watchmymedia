package media.watchmy.client.presentation.detail

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import media.watchmy.client.model.AiChange
import media.watchmy.client.model.AiFeature
import media.watchmy.client.model.AiRepository
import media.watchmy.client.model.AiUnavailableException
import media.watchmy.client.model.RecapState
import media.watchmy.client.model.ShowRecap
import media.watchmy.client.model.errorMessage
import media.watchmy.client.presentation.Latest
import media.watchmy.client.presentation.ShownPage
import media.watchmy.client.presentation.aiCall

/**
 * A show's Recap, beside Resume on its page, on the phone, the tablet and
 * the TV. The page reads what the server keeps for the person's place,
 * which asks no model; the button shows once they have finished an episode.
 * Recap opens the story so far: the one kept, or one made then, which is
 * the only call that costs anything. The server keeps it, so coming back,
 * turning the phone or rebuilding the page reads it again for nothing.
 *
 * Read again each time the page is shown (the person may have watched on),
 * and on recap.changed for this show.
 */
class RecapViewModel(private val ai: AiRepository, private val showId: Long) : ViewModel(), ShownPage, RecapActions {
    data class State(
        /** The person has Recap on this server. */
        val available: Boolean = false,
        val recap: ShowRecap? = null,
        /** The story so far is open. */
        val open: Boolean = false,
        /** A call that didn't reach an answer, in its words: shown in the panel with Try again. */
        val error: String? = null,
    ) {
        /** Recap shows beside Resume. */
        val offered: Boolean get() = available && recap?.offered == true
        val making: Boolean get() = recap?.state == RecapState.Making
    }

    private val own = MutableStateFlow(State())
    private val reads = Latest(viewModelScope)
    private var shown = true

    val state: StateFlow<State> = combine(own, ai.status) { s, status ->
        val available = status.has(AiFeature.Recap)
        if (available) s.copy(available = true) else State()
    }.stateIn(viewModelScope, SharingStarted.Eagerly, State())

    init {
        viewModelScope.launch {
            var had = ai.status.value.has(AiFeature.Recap)
            ai.status.collect { status ->
                val has = status.has(AiFeature.Recap)
                if (has && !had) load()
                had = has
            }
        }
        if (ai.status.value.has(AiFeature.Recap)) load()
        viewModelScope.launch {
            ai.changes.collect { c -> if (c is AiChange.Recap && c.showId == showId && !own.value.making) load() }
        }
    }

    override fun setShown(shown: Boolean) {
        val opened = shown && !this.shown
        this.shown = shown
        if (opened && !own.value.making) load()
    }

    private fun load() {
        if (!ai.status.value.has(AiFeature.Recap)) return
        reads.launch {
            aiCall { ai.recap(showId, null) }
                // A failure on screen stays until Try again: the server doesn't keep failed recaps, so a read after one says None.
                .onSuccess { r -> own.update { if (it.making || (it.open && it.recap?.state == RecapState.Failed && r.state != RecapState.Ready)) it else it.copy(recap = r) } }
                .onFailure { e -> if (e is AiUnavailableException) own.update { State() } }
        }
    }

    /** Recap: opens the story so far, making it first when there is none for this place. */
    override fun open() {
        val s = own.value
        if (s.recap?.offered != true) return
        own.update { it.copy(open = true, error = null) }
        if (s.recap.state == RecapState.Ready || s.making) return
        make()
    }

    /** Try again, after a recap that couldn't be made. */
    override fun retry() = make()

    private fun make() {
        val before = own.value.recap ?: return
        own.update { it.copy(recap = before.copy(state = RecapState.Making, failure = null), error = null) }
        reads.launch {
            aiCall { ai.makeRecap(showId, null) }
                .onSuccess { r -> own.update { it.copy(recap = r) } }
                .onFailure { e ->
                    own.update {
                        if (e is AiUnavailableException) State()
                        else it.copy(recap = before, error = errorMessage(e))
                    }
                }
        }
    }

    override fun close() = own.update { it.copy(open = false, error = null) }
}

/** What a show page's Recap and its panel call, so the page's parts take this rather than the ViewModel. */
interface RecapActions {
    /** Recap: opens the story so far, making it first when there is none for the person's place. */
    fun open()

    /** Try again, after a recap that couldn't be made. */
    fun retry()

    /** The panel's ×. */
    fun close()
}
