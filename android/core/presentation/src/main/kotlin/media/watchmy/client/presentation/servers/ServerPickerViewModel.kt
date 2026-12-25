package media.watchmy.client.presentation.servers

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.flow.channelFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.conflate
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.ConnectProblem
import media.watchmy.client.model.ConnectWords
import media.watchmy.client.model.DiscoveredServer
import media.watchmy.client.model.MAX_SERVERS
import media.watchmy.client.model.REQUIRED_API_LEVEL
import media.watchmy.client.model.SavedServer
import media.watchmy.client.model.Server
import media.watchmy.client.model.ServerRepository
import media.watchmy.client.model.ServerTooOldException
import media.watchmy.client.model.ServerUnreachableException
import media.watchmy.client.model.TOO_OLD_FOR_APP
import media.watchmy.client.model.alreadyAddedMessage
import media.watchmy.client.model.attempt
import media.watchmy.client.model.couldntReach
import media.watchmy.client.model.couldntReachBody
import media.watchmy.client.model.errorMessage
import media.watchmy.client.model.isHomeOnlyAddress
import media.watchmy.client.model.isLocalAddress
import media.watchmy.client.model.isNotEncrypted
import media.watchmy.client.model.localNetworkOff
import media.watchmy.client.model.needsHttpsNudge
import media.watchmy.client.model.registered
import media.watchmy.client.model.serversFull
import media.watchmy.client.model.usedBeforeLine

/**
 * Connecting to a server, on the phone, the tablet and the TV: by the
 * address someone was given, one on this network, or one this device used
 * before. Choosing one checks it answers and is new enough, then makes it
 * the server in use ([chosen]).
 *
 * The address comes first. This network is looked at only once the screen
 * says that asks nothing of the person ([setAccessNeeded]), and only while
 * the screen shows (and for 5 s after).
 *
 * [adding] is Add a server: the servers already registered are left out of
 * the lists and named under them ([State.alreadyAdded]), an address that
 * reaches one says so rather than choosing it, and with the most a device
 * keeps registered ([State.full]) nothing more is added.
 */
class ServerPickerViewModel(
    private val servers: ServerRepository,
    private val now: () -> Long = System::currentTimeMillis,
    private val adding: Boolean = false,
    /** "phone", "tablet" or "TV", for what is said when the list is full or local network access is off. */
    private val device: String = "phone",
) : ViewModel() {
    /** One server in a list. [key] is its address, which is also what connecting probes. */
    data class Row(
        /** The server's own id: the same one found on this network and used before. */
        val id: String,
        val key: String,
        val name: String,
        /** Who used it here last, or that no one has signed in; that it is too old, when it is. */
        val detail: String,
        val tooOld: Boolean = false,
        /** Kept on this device, so it can be forgotten ([forget]). */
        val saved: Boolean = false,
        /** Plain http beyond this network ([media.watchmy.client.model.Server.notEncrypted]): marked Not encrypted. */
        val notEncrypted: Boolean = false,
    )

    data class State(
        /** What this device keeps has been read: until then [used] being empty says nothing. */
        val ready: Boolean = false,
        /** The servers on this network; null while still looking, and while nothing is looked for. */
        val found: List<Row>? = null,
        /** Servers this device used before that aren't in [found], the most recent first. */
        val used: List<Row> = emptyList(),
        /** The typed address, as the screen's field reports it ([setAddress]). */
        val address: String = "",
        /** The key of the row (or [ADDRESS]) being connected to. */
        val connecting: String? = null,
        /** Why connecting to [problemKey] failed. */
        val problem: ConnectProblem? = null,
        /** The key of the row (or [ADDRESS]) [problem] is about. */
        val problemKey: String? = null,
        /** Moves on when the model clears [address] itself, for the screen's field to take it. */
        val revision: Int = 0,
        /** Add a server: the registered servers, which it doesn't offer again, the one in use first. */
        val alreadyAdded: List<String> = emptyList(),
        /** Add a server: as many are registered as a device keeps, so one is removed first. */
        val full: Boolean = false,
    ) {
        /** An address typed with http:// is a host name, which needs https. */
        val addressNeedsHttps: Boolean get() = needsHttpsNudge(address)

        /** Why connecting to the typed address failed. */
        val addressProblem: ConnectProblem? get() = problem.takeIf { problemKey == ADDRESS }

        /** Why connecting to one of [rows] failed. */
        fun problemOf(rows: List<Row>): ConnectProblem? = problem.takeIf { problemKey != ADDRESS && rows.any { it.key == problemKey } }
    }

    private data class Local(
        val address: String = "",
        val connecting: String? = null,
        val problem: ConnectProblem? = null,
        val problemKey: String? = null,
        val revision: Int = 0,
    )

    /**
     * Whether this network may be looked at, whether an address on it is out
     * of reach until it may ([setAccessNeeded]), and how many times the
     * person asked to look again.
     */
    private data class Look(val allowed: Boolean = false, val blocksAddresses: Boolean = true, val times: Int = 0)

    private val local = MutableStateFlow(Local())
    private val look = MutableStateFlow(Look())
    private val chosenEvents = MutableSharedFlow<Unit>(extraBufferCapacity = 1)

    /** The connection being tried. */
    private var trying: Job? = null

    /** The address a link brought, and who wants to know which server answers there. */
    private class Linked(val address: String, val reached: (Server) -> Unit)

    private var linked: Linked? = null

    /** The servers on this network as they were last shown: they keep their places, and show at once when the screen comes back. */
    private var shown: List<DiscoveredServer> = emptyList()

    /**
     * Emits once each time a server has been chosen and is now in use, to a
     * screen that is there to hear it. Nothing is kept for later: the first
     * screen is often gone by then (the server in use changes a moment
     * before), and told when it next opened, by Change on the sign-in, it
     * closed again at once.
     */
    val chosen: Flow<Unit> = chosenEvents.asSharedFlow()

    @OptIn(ExperimentalCoroutinesApi::class)
    val state: StateFlow<State> = combine(
        look.flatMapLatest { if (it.allowed) onThisNetwork() else flowOf(null) },
        servers.saved,
        servers.current,
        local,
    ) { discovered, saved, current, l ->
        val savedById = saved.associateBy { it.server.id }
        val registered = if (adding) saved.registered(current?.server?.id) else emptyList()
        val registeredIds = registered.map { it.server.id }.toSet()
        val foundIds = discovered.orEmpty().map { it.id }.toSet()
        State(
            ready = true,
            found = discovered?.filter { it.id !in registeredIds }?.map { it.toRow(savedById[it.id]) },
            used = saved.filter { it.server.id !in foundIds && it.server.id !in registeredIds }.map { it.toRow() },
            address = l.address,
            connecting = l.connecting,
            problem = l.problem,
            problemKey = l.problemKey,
            revision = l.revision,
            alreadyAdded = registered.map { it.server.name },
            full = registered.size >= MAX_SERVERS,
        )
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), State())

    /**
     * The servers announcing themselves on this network: null while looking
     * has found none yet, and empty once it has had [LOOK_MS] to. Within
     * that, servers shown before stay where they were, so coming back to the
     * screen, or a server being slow to answer again, moves nothing.
     */
    private fun onThisNetwork(): Flow<List<DiscoveredServer>?> = channelFlow {
        var here = emptyList<DiscoveredServer>()
        var looked = false
        suspend fun tell() {
            val byId = here.associateBy { it.id }
            val known = shown.filter { !looked || it.id in byId }.map { byId[it.id] ?: it }
            val ids = known.map { it.id }.toSet()
            shown = known + byId.values.filter { it.id !in ids }
            send(shown.takeIf { looked || it.isNotEmpty() })
        }
        tell()
        launch {
            servers.discovered.catch { emit(emptyList()) }.collect {
                here = it
                tell()
            }
        }
        delay(LOOK_MS)
        looked = true
        tell()
    }.conflate()

    private fun DiscoveredServer.toRow(used: SavedServer?): Row {
        val tooOld = apiLevel < REQUIRED_API_LEVEL
        return Row(
            id = id,
            key = baseUrl,
            name = name,
            detail = when {
                tooOld -> TOO_OLD_FOR_APP
                used != null -> usedBeforeLine(used, now())
                else -> "Not signed in"
            },
            tooOld = tooOld,
            saved = used != null,
            notEncrypted = isNotEncrypted(baseUrl),
        )
    }

    private fun SavedServer.toRow() = Row(
        id = server.id,
        key = server.baseUrl,
        name = server.name,
        detail = usedBeforeLine(this, now()) + if (server.tooOld) " · too old for this app" else "",
        tooOld = server.tooOld,
        saved = true,
        notEncrypted = server.notEncrypted,
    )

    /**
     * Whether the person has to allow local network access before this
     * network can be looked at, and an address on it reached (Android 17).
     * Nothing is looked for until the screen says they don't. Once they
     * don't, what failed for want of it is worth trying again, so its
     * message goes.
     *
     * Where the system is only known to ask before looking (Fire OS 16),
     * [blocksAddresses] is false: an address is tried as ever, and one that
     * fails says what it says anywhere, with the offer to allow access
     * ([ConnectProblem.accessOff]) in case that was why.
     */
    fun setAccessNeeded(needed: Boolean, blocksAddresses: Boolean = true) {
        look.update { it.copy(allowed = !needed, blocksAddresses = blocksAddresses) }
        if (!needed) local.update { if (it.problem?.accessOff == true) it.copy(problem = null, problemKey = null) else it }
    }

    /**
     * Local network access was just allowed. What failed for want of it is
     * tried again, but not when the person allowed it only to look
     * ([toLook]).
     */
    fun accessAllowed(toLook: Boolean) {
        val failed = local.value.takeIf { it.problem?.accessOff == true }?.problemKey
        setAccessNeeded(false)
        when (failed.takeUnless { toLook }) {
            null -> Unit
            ADDRESS -> connectToAddress()
            else -> state.value.let { it.found.orEmpty() + it.used }.firstOrNull { it.key == failed }?.let(::choose)
        }
    }

    /** Looks on this network afresh. */
    fun lookAgain() {
        shown = emptyList()
        look.update { it.copy(times = it.times + 1) }
    }

    fun setAddress(address: String) = local.update {
        when {
            it.address == address -> it
            it.problemKey == ADDRESS -> it.copy(address = address, problem = null, problemKey = null)
            else -> it.copy(address = address)
        }
    }

    /** Connects to a listed server. */
    fun choose(row: Row) = connect(row.key, row.key, problem = { e -> rowProblem(e, row) })

    /**
     * Connects to the address a link brought, as if it had been typed and
     * Connect pressed, giving up on any connection being tried. [reached] is
     * told which server answers there, just before it is chosen: at this try,
     * or a later one while the address is still the link's.
     */
    fun connectTo(address: String, reached: (Server) -> Unit) {
        cancel()
        linked = Linked(address, reached)
        local.update { it.copy(address = address, problem = null, problemKey = null, revision = it.revision + 1) }
        connectToAddress()
    }

    /** Connects to the typed address. */
    fun connectToAddress() {
        val address = local.value.address.trim()
        if (address.isEmpty()) {
            local.update { it.copy(problem = ConnectProblem(null, ConnectWords.NOTHING_TYPED), problemKey = ADDRESS) }
            return
        }
        connect(address, ADDRESS, linked?.takeIf { it.address == address }?.reached) { e -> addressProblem(e, address) }
    }

    /** Stops connecting: what was typed stays, and nothing is said about it. */
    fun cancel() {
        trying?.cancel()
        local.update { it.copy(connecting = null) }
    }

    fun forget(row: Row) {
        if (!row.saved) return
        viewModelScope.launch { attempt { servers.forget(row.id) } }
    }

    fun dismissProblem() = local.update { it.copy(problem = null, problemKey = null) }

    /** One connection at a time: choosing another server gives up on the one before it. */
    private fun connect(address: String, key: String, reached: ((Server) -> Unit)? = null, problem: (Throwable) -> ConnectProblem) {
        if (local.value.connecting == key) return
        trying?.cancel()
        local.update { it.copy(connecting = key, problem = null, problemKey = null) }
        trying = viewModelScope.launch {
            attempt {
                val known = if (adding) servers.saved.first().filter { it.registered } else emptyList()
                if (known.size >= MAX_SERVERS) throw ApiException(null, serversFull(device))
                val server = servers.probe(address)
                if (server.tooOld) throw ServerTooOldException(server)
                // Add a server never chooses one already registered: that is a switch, made in Servers.
                known.firstOrNull { it.server.id == server.id }?.let { throw ApiException(null, alreadyAddedMessage(it.server.name)) }
                reached?.invoke(server)
                // Once it is being chosen it is chosen: Cancel comes too late to leave it half done.
                withContext(NonCancellable) { servers.select(server) }
            }.onSuccess {
                linked = null
                local.update { if (key == ADDRESS) it.copy(connecting = null, address = "", revision = it.revision + 1) else it.copy(connecting = null) }
                chosenEvents.tryEmit(Unit)
            }.onFailure { e ->
                local.update { it.copy(connecting = null, problem = problem(e), problemKey = key) }
            }
        }
    }

    /** Nothing answered at the typed address: which way that is likely, and whom to ask. Anything else says itself. */
    private fun addressProblem(e: Throwable, address: String): ConnectProblem {
        if (e !is ServerUnreachableException) return ConnectProblem(null, errorMessage(e))
        val off = keptOff(e, address)
        return when {
            off && look.value.blocksAddresses -> ConnectProblem(null, localNetworkOff(address, device), accessOff = true)
            isHomeOnlyAddress(address) -> ConnectProblem(ConnectWords.HOME_ONLY, ConnectWords.HOME_ONLY_BODY, accessOff = off)
            else -> ConnectProblem(ConnectWords.NO_ANSWER, ConnectWords.NO_ANSWER_BODY, accessOff = off)
        }
    }

    /** A listed server's address wasn't typed, so it is called by its name. */
    private fun rowProblem(e: Throwable, row: Row): ConnectProblem {
        if (e !is ServerUnreachableException) return ConnectProblem(null, errorMessage(e))
        val off = keptOff(e, row.key)
        return when {
            off && look.value.blocksAddresses -> ConnectProblem(null, localNetworkOff(row.name, device), accessOff = true)
            else -> ConnectProblem(couldntReach(row.name), couldntReachBody(stillOn = null), accessOff = off)
        }
    }

    /** Local network access isn't allowed here, and the address is on the local network. */
    private fun keptOff(e: ServerUnreachableException, address: String) = !look.value.allowed && (e.onLocalNetwork || isLocalAddress(address))

    companion object {
        /** [State.connecting] and [State.problemKey] for the typed address. */
        const val ADDRESS = "address"

        /** How long looking goes on before none found is said: a server on the network answers within a second or two. */
        const val LOOK_MS = 5_000L
    }
}
