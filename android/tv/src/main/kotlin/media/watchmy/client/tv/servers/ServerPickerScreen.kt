package media.watchmy.client.tv.servers

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredWidth
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.rememberViewModelStoreOwner
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.tv.material3.Icon
import androidx.tv.material3.Text
import media.watchmy.client.model.ConnectProblem
import media.watchmy.client.model.ConnectWords
import media.watchmy.client.model.TOO_OLD_FOR_APP
import media.watchmy.client.model.alreadyAdded
import media.watchmy.client.model.needsHttpsNudge
import media.watchmy.client.model.serversFull
import media.watchmy.client.presentation.servers.ServerPickerViewModel
import media.watchmy.client.tv.components.FocusGrowth
import media.watchmy.client.tv.components.FocusableBox
import media.watchmy.client.tv.components.HintBar
import media.watchmy.client.tv.components.KeepInViewSpec
import media.watchmy.client.tv.components.KeyHint
import media.watchmy.client.tv.components.KeyboardDialog
import media.watchmy.client.tv.components.Kicker
import media.watchmy.client.tv.components.RemoteKey
import media.watchmy.client.tv.components.SafeX
import media.watchmy.client.tv.components.SafeY
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.tryFocus
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.LocalFireTv
import media.watchmy.client.ui.LocalNetworkAccess
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.BrandMark
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.ui.rememberLocalNetworkAccess

/** The rows that are always there, by the keys their focus is told apart with; a server's is its id. */
private const val ADDRESS = "row:address"
private const val NETWORK = "row:network"
private const val ALLOW = "row:allow"
private const val TOP = "row:top"
private const val BOTTOM = "row:bottom"

/**
 * Connect to your server, on the TV: typing is the most a remote can be
 * asked to do, so the screen is two rows, and the keyboard opens from the
 * first. The second looks on this network, a screen of its own
 * ([OnThisNetwork]); where looking asks nothing of anyone, the servers it
 * finds have that row's place by themselves. The servers this TV used before
 * are under them.
 *
 * [onBack], when given, leaves without changing the server (picking again
 * from sign-in or Settings).
 *
 * [adding] is Add a server: the same screen without the servers this TV is
 * signed in to already, which are named under the list, since choosing one
 * of those is a switch, made in Servers.
 */
@Composable
fun ServerPickerScreen(onServerChosen: () -> Unit, onBack: (() -> Unit)? = null, adding: Boolean = false) {
    val services = LocalAppServices.current
    // Its own for each visit, not the Activity's: a second visit starts afresh, and looking for servers stops when it goes.
    val vm = viewModel(rememberViewModelStoreOwner()) { ServerPickerViewModel(services.servers, adding = adding, device = "TV") }
    val form by vm.state.collectAsStateWithLifecycle()
    LaunchedEffect(vm) { vm.chosen.collect { onServerChosen() } }
    var looking by remember { mutableStateOf(false) }
    var typing by remember { mutableStateOf(false) }
    // The row the first screen opens on: the address, and after On this network the row that led there.
    var openOn by remember { mutableStateOf(ADDRESS) }
    val access = rememberLocalNetworkAccess(onGranted = { vm.accessAllowed(toLook = looking) })
    LaunchedEffect(vm, access.needed) { vm.setAccessNeeded(access.needed, access.blocksAddresses) }

    val leave = when {
        // Back gives up on a server that is slow to answer before it leaves the screen.
        form.connecting != null -> vm::cancel
        looking -> {
            {
                openOn = NETWORK
                looking = false
            }
        }
        else -> onBack
    }
    if (leave != null) BackHandler(onBack = leave)

    Box(Modifier.fillMaxSize().background(WmmColors.Ground)) {
        BrandMark(64.dp, Modifier.padding(start = SafeX, top = 60.dp))
        if (looking) {
            OnThisNetwork(
                form,
                vm,
                access,
                adding,
                onEnterAddress = {
                    openOn = ADDRESS
                    looking = false
                    typing = true
                },
            )
        } else {
            Connect(
                form,
                vm,
                access,
                adding,
                openOn,
                onType = {
                    vm.cancel()
                    typing = true
                },
                onLook = {
                    // Asked for, so looked for afresh, rather than told at once what an earlier look came to.
                    if (form.found != null) vm.lookAgain()
                    looking = true
                },
            )
        }
        val back = when {
            form.connecting != null -> "Cancel"
            looking -> ConnectWords.TITLE
            onBack == null -> "Leaves WatchMyMedia"
            adding -> "Servers"
            else -> "Sign in"
        }
        HintBar(listOf(KeyHint(RemoteKey.Back, back)), Modifier.align(Alignment.BottomStart).padding(start = SafeX, bottom = SafeY))
    }
    if (typing) {
        KeyboardDialog(
            title = ConnectWords.ADDRESS,
            initial = form.address,
            placeholder = ConnectWords.EXAMPLE,
            submitLabel = ConnectWords.CONNECT,
            extraKeys = listOf("https://", ".com", ".net", ".local"),
            warning = { typed -> if (needsHttpsNudge(typed)) ConnectWords.USE_HTTPS else null },
            onDismiss = { typing = false },
            onSubmit = {
                typing = false
                vm.setAddress(it)
                vm.connectToAddress()
            },
        )
    }
}

/** The servers the first screen lists, as they were when focus was last on Enter its address. */
private data class Listed(val found: List<ServerPickerViewModel.Row>, val used: List<ServerPickerViewModel.Row>)

@Composable
private fun BoxScope.Connect(
    form: ServerPickerViewModel.State,
    vm: ServerPickerViewModel,
    access: LocalNetworkAccess,
    adding: Boolean,
    openOn: String,
    onType: () -> Unit,
    onLook: () -> Unit,
) {
    val address = remember { FocusRequester() }
    val second = remember { FocusRequester() }
    var focused by remember { mutableStateOf<String?>(null) }
    // A server that turns up, or goes, never moves focus or takes the place of the row that has it: the rows under
    // Enter its address change only while focus isn't among them.
    var listed by remember { mutableStateOf(Listed(form.found.orEmpty(), form.used)) }
    val settled = focused == null || focused == ADDRESS
    LaunchedEffect(form.found, form.used, settled) { if (settled) listed = Listed(form.found.orEmpty(), form.used) }

    LaunchedEffect(Unit) {
        withFrameNanos { }
        if (openOn != NETWORK || !second.tryFocus()) address.tryFocus()
    }
    val connecting = form.connecting == ServerPickerViewModel.ADDRESS
    val allow = form.problem?.accessOff == true && access.needed
    // An address that failed leads back to it, once: not again as the screen comes back with what it says still there.
    var told by remember { mutableStateOf(form.addressProblem) }
    LaunchedEffect(form.addressProblem) {
        if (form.addressProblem != null && form.addressProblem != told) address.tryFocus()
        told = form.addressProblem
    }
    // The row that allows access goes once it has.
    LaunchedEffect(allow) { if (!allow && focused == ALLOW) address.tryFocus() }

    Screen(ConnectWords.TITLE, adding, lead = { Text(ConnectWords.LINE, style = TvType.Body, color = WmmColors.TextSoft) }, warning = serversFull("TV").takeIf { form.full }) {
        fun Modifier.row(key: String) = onFocusChanged { if (it.isFocused) focused = key }
        item(key = ADDRESS) {
            ConnectRow(
                if (connecting) ConnectWords.CONNECTING else ConnectWords.TV_ENTER_ADDRESS,
                line = form.address.ifBlank { ConnectWords.TV_ENTER_ADDRESS_LINE },
                icon = WmmIcons.Web,
                onClick = onType,
                busy = connecting,
                modifier = Modifier.focusRequester(address).row(ADDRESS),
            )
        }
        val problem = form.problem
        // Under the two rows, however many servers have the second one's place: any lower, and it could be off the screen.
        val addressProblem: LazyListScope.() -> Unit = {
            if (problem != null && form.addressProblem != null) {
                item(key = "problem") { Problem(problem) }
                if (allow) item(key = ALLOW) { AllowRow(access, Modifier.row(ALLOW)) }
            }
        }
        if (listed.found.isEmpty()) {
            item(key = NETWORK) {
                ConnectRow(ConnectWords.TV_LOOK, ConnectWords.TV_LOOK_LINE, WmmIcons.Server, onLook, Modifier.focusRequester(second).row(NETWORK))
            }
            addressProblem()
        }
        fun rows(rows: List<ServerPickerViewModel.Row>, found: Boolean) = rows.forEachIndexed { i, row ->
            item(key = row.id) {
                WithProblem(problem.takeIf { form.problemKey == row.key }, allow = { if (allow) AllowRow(access, Modifier.row(ALLOW)) }) {
                    ServerRow(row, found, form.connecting == row.key, { vm.choose(row) }, (if (found && i == 0) Modifier.focusRequester(second) else Modifier).row(row.id))
                }
            }
            if (found && i == 0) addressProblem()
        }
        rows(listed.found, found = true)
        if (listed.used.isNotEmpty()) {
            item(key = "used") {
                Text(ConnectWords.USED_BEFORE, style = TvType.Second.copy(fontWeight = FontWeight.SemiBold), color = TvPalette.Muted, modifier = Modifier.padding(top = 8.dp).semantics { heading() })
            }
            rows(listed.used, found = false)
        }
        // The ones this TV is signed in to already aren't offered again.
        alreadyAdded(form.alreadyAdded)?.let { line -> item(key = "added") { Text(line, style = TvType.Second, color = TvPalette.Muted, modifier = Modifier.padding(top = 8.dp)) } }
    }
    Column(Modifier.align(Alignment.TopStart).padding(start = 1220.dp, top = 370.dp).width(600.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text(ConnectWords.TV_PHONE, style = TvType.CardTitle, color = WmmColors.Text)
        Text(if (LocalFireTv.current) ConnectWords.TV_PHONE_LINE_FIRE_TV else ConnectWords.TV_PHONE_LINE, style = TvType.Body, color = WmmColors.TextSoft)
    }
}

/** What On this network has to show. */
private enum class Look { Ask, Off, Looking, None, Found }

/**
 * On this network: the servers here, each saying so, then the way back to
 * an address. Android 17 and Fire OS 16 ask before an app may look, so there
 * it says why first, and after a no what is left to do, with focus on the
 * address. Finding none is said to be normal, with entering an address first.
 *
 * Two rows are always there, so what comes and goes between them never
 * takes focus with it: the top one is what there is to do, and becomes the
 * first server found; the bottom one enters an address instead.
 */
@Composable
private fun OnThisNetwork(form: ServerPickerViewModel.State, vm: ServerPickerViewModel, access: LocalNetworkAccess, adding: Boolean, onEnterAddress: () -> Unit) {
    val found = form.found
    val look = when {
        access.needed -> if (access.stopped) Look.Off else Look.Ask
        found == null -> Look.Looking
        found.isEmpty() -> Look.None
        else -> Look.Found
    }
    val top = remember { FocusRequester() }
    val bottom = remember { FocusRequester() }
    var focused by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) {
        withFrameNanos { }
        top.tryFocus()
    }
    // Told no: focus goes to the address, which needs nothing allowed. Not on a later visit, by someone who came to look.
    val refusedBefore = remember { access.refusals }
    LaunchedEffect(access.refusals) {
        if (access.refusals == refusedBefore) return@LaunchedEffect
        withFrameNanos { }
        bottom.tryFocus()
    }
    // Entering an address moves to the top when none is found, and focus with it; a server that goes gives it up.
    val gone = focused != null && focused != TOP && focused != BOTTOM && found.orEmpty().drop(1).none { it.id == focused }
    LaunchedEffect(look, gone) { if (look == Look.None && focused == BOTTOM || gone) top.tryFocus() }

    val fireTv = LocalFireTv.current
    val (title, words) = when (look) {
        Look.Ask ->
            if (access.refusals > 0) ConnectWords.TV_REFUSED to ConnectWords.TV_REFUSED_BODY
            else ConnectWords.LET_IT_LOOK to if (fireTv) ConnectWords.LET_IT_LOOK_BODY_FIRE_TV else ConnectWords.LET_IT_LOOK_BODY
        Look.Off -> ConnectWords.ACCESS_OFF to if (fireTv) ConnectWords.ACCESS_OFF_BODY_FIRE_TV else ConnectWords.ACCESS_OFF_BODY
        Look.None -> (if (form.alreadyAdded.isEmpty()) ConnectWords.NONE_FOUND else ConnectWords.NO_OTHERS_FOUND) to ConnectWords.NONE_FOUND_BODY
        Look.Looking, Look.Found -> null to ConnectWords.TV_FOUND_LINE
    }
    Screen(
        ConnectWords.ON_THIS_NETWORK,
        adding,
        lead = {
            Column(Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (title != null) Text(title, style = TvType.CardTitle, color = WmmColors.Text)
                Text(words, style = TvType.Body, color = WmmColors.TextSoft)
            }
        },
    ) {
        fun Modifier.row(key: String) = onFocusChanged { if (it.isFocused) focused = key }
        // Each is one row whatever it shows, rather than a row for each case, which would drop the focus as it changed.
        item(key = TOP) {
            val at = Modifier.focusRequester(top).row(TOP)
            val server = found?.firstOrNull()?.takeIf { look == Look.Found }
            WithProblem(form.problem.takeIf { server != null && form.problemKey == server.key }) {
                ConnectRow(
                    when (look) {
                        Look.Ask -> ConnectWords.CONTINUE
                        Look.Off -> ConnectWords.OPEN_SETTINGS
                        Look.Looking -> ConnectWords.LOOKING
                        Look.None -> ConnectWords.ENTER_AN_ADDRESS
                        Look.Found -> server?.name.orEmpty()
                    },
                    when (look) {
                        Look.None -> ConnectWords.TV_ENTER_ADDRESS_LINE
                        Look.Found -> server?.line(found = true, connecting = form.connecting == server.key)
                        else -> null
                    },
                    when (look) {
                        Look.Off -> WmmIcons.Settings
                        Look.None -> WmmIcons.Web
                        else -> WmmIcons.Server
                    },
                    onClick = {
                        when (look) {
                            Look.Ask, Look.Off -> access.ask()
                            Look.Looking -> Unit
                            Look.None -> onEnterAddress()
                            Look.Found -> server?.let(vm::choose)
                        }
                    },
                    at,
                    enabled = server?.tooOld != true,
                    busy = look == Look.Looking || server != null && form.connecting == server.key,
                    end = if (server?.notEncrypted == true) ({ NotEncryptedTag() }) else null,
                )
            }
        }
        if (look == Look.Found) {
            items(found.orEmpty().drop(1), key = { it.id }) { row ->
                WithProblem(form.problem.takeIf { form.problemKey == row.key }) { ServerRow(row, true, form.connecting == row.key, { vm.choose(row) }, Modifier.row(row.id)) }
            }
        }
        item(key = BOTTOM) {
            val none = look == Look.None
            ConnectRow(
                if (none) ConnectWords.LOOK_AGAIN else ConnectWords.TV_ADDRESS_INSTEAD,
                ConnectWords.TV_ADDRESS_INSTEAD_LINE.takeUnless { none },
                if (none) WmmIcons.Server else WmmIcons.Web,
                onClick = {
                    if (none) {
                        vm.lookAgain()
                        top.tryFocus()
                    } else {
                        onEnterAddress()
                    }
                },
                Modifier.focusRequester(bottom).row(BOTTOM),
            )
        }
    }
}

/** A server's [row], and why it could not be used under it, in the list as one: it comes into sight with the row. */
@Composable
private fun WithProblem(problem: ConnectProblem?, allow: @Composable () -> Unit = {}, row: @Composable () -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(20.dp)) {
        row()
        if (problem != null) {
            Problem(problem)
            allow()
        }
    }
}

/** A title, a [lead] under it and a list of rows, as both screens have them. */
@Composable
private fun Screen(title: String, adding: Boolean, lead: @Composable () -> Unit, warning: String? = null, rows: LazyListScope.() -> Unit) {
    Column(Modifier.padding(start = SafeX, top = if (adding) 138.dp else 172.dp).width(1020.dp)) {
        if (adding) Kicker("Add a server · step 1 of 2", Modifier.padding(bottom = 10.dp))
        Text(title, style = TvType.Display, color = WmmColors.Text, modifier = Modifier.semantics { heading() })
        Box(Modifier.padding(top = 16.dp).width(1000.dp)) { lead() }
        if (warning != null) Text(warning, modifier = Modifier.padding(top = 16.dp), style = TvType.Second, color = WmmColors.Warn)
        // Wider on each side than the column, and kept as far from the ends, so a focused row's ring and growth aren't clipped.
        val density = LocalDensity.current
        val spec = remember(density) { with(density) { KeepInViewSpec(leading = 20.dp.toPx(), trailing = 20.dp.toPx()) } }
        CompositionLocalProvider(LocalBringIntoViewSpec provides spec) {
            LazyColumn(
                Modifier.padding(top = 24.dp).requiredWidth(1060.dp).weight(1f, fill = false).padding(bottom = SafeY + 48.dp),
                verticalArrangement = Arrangement.spacedBy(24.dp),
                contentPadding = PaddingValues(20.dp),
                content = rows,
            )
        }
    }
}

/** One of the screen's rows: a large target that says what it is and what it is for. */
@Composable
private fun ConnectRow(
    title: String,
    line: String?,
    icon: ImageVector,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    busy: Boolean = false,
    end: (@Composable () -> Unit)? = null,
) {
    val shape = RoundedCornerShape(20.dp)
    FocusableBox(onClick = onClick, modifier = modifier.fillMaxWidth(), cornerRadius = 20.dp, focusedScale = FocusGrowth.ROW, enabled = enabled, role = Role.Button) { focused ->
        Row(
            Modifier.fillMaxWidth().heightIn(min = 124.dp).background(if (focused) TvPalette.Lift else WmmColors.Surface2, shape).padding(horizontal = 32.dp, vertical = 18.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(28.dp),
        ) {
            if (busy) {
                CircularProgressIndicator(Modifier.size(40.dp), color = WmmColors.Accent, trackColor = TvPalette.Line, strokeWidth = 4.dp)
            } else {
                Icon(icon, contentDescription = null, tint = WmmColors.Text, modifier = Modifier.size(40.dp))
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(title, style = TvType.Heading.copy(fontSize = 32.sp, lineHeight = 39.sp), color = if (enabled) WmmColors.Text else TvPalette.Muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (line != null) Text(line, style = TvType.Second, color = TvPalette.Muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            end?.invoke()
            if (enabled && !busy) Icon(WmmIcons.Opens, contentDescription = null, tint = WmmColors.Text, modifier = Modifier.size(32.dp))
        }
    }
}

/** Under a server's name: that it is on this network, or who last used it here. */
private fun ServerPickerViewModel.Row.line(found: Boolean, connecting: Boolean): String = when {
    connecting -> ConnectWords.CONNECTING
    tooOld -> TOO_OLD_FOR_APP
    found -> ConnectWords.ON_THIS_NETWORK
    else -> detail
}

/** A server [found] on this network, or one used before. */
@Composable
private fun ServerRow(row: ServerPickerViewModel.Row, found: Boolean, connecting: Boolean, onClick: () -> Unit, modifier: Modifier = Modifier) = ConnectRow(
    row.name,
    row.line(found, connecting),
    if (found) WmmIcons.Server else WmmIcons.Web,
    onClick,
    modifier,
    enabled = !row.tooOld,
    busy = connecting,
    // A server reached over plain http beyond this network: a warning, in words, at the row's end.
    end = if (row.notEncrypted) ({ NotEncryptedTag() }) else null,
)

/** Why connecting didn't work, in the warning colour, under the rows it is about. */
@Composable
private fun Problem(problem: ConnectProblem) {
    // Under the last row in sight it would be out of it, and nothing there takes the focus. Once: the list draws it afresh
    // each time it is scrolled back to, and by then focus is elsewhere.
    val view = remember { BringIntoViewRequester() }
    var seen by rememberSaveable(problem) { mutableStateOf(false) }
    LaunchedEffect(problem) {
        if (!seen) view.bringIntoView()
        seen = true
    }
    Row(
        Modifier.bringIntoViewRequester(view).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }.padding(horizontal = 32.dp),
        horizontalArrangement = Arrangement.spacedBy(28.dp),
    ) {
        Icon(WmmIcons.Warning, contentDescription = null, tint = WmmColors.Warn, modifier = Modifier.padding(horizontal = 4.dp).size(32.dp))
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            problem.title?.let { Text(it, style = TvType.CardTitle, color = WmmColors.Warn) }
            Text(problem.body, style = TvType.Second, color = if (problem.title == null) WmmColors.Warn else WmmColors.TextSoft)
        }
    }
}

/** Where the TV keeps the app off this network: OK shows the TV's own question, or its settings once it has stopped asking. */
@Composable
private fun AllowRow(access: LocalNetworkAccess, modifier: Modifier = Modifier) =
    ConnectRow(if (access.stopped) ConnectWords.OPEN_SETTINGS else "Allow local network access", null, if (access.stopped) WmmIcons.Settings else WmmIcons.Server, access::ask, modifier)

/** `.tag.warn`: plain http to a server beyond this network. */
@Composable
private fun NotEncryptedTag(modifier: Modifier = Modifier) {
    Row(
        modifier.border(2.dp, WmmColors.Warn, RoundedCornerShape(8.dp)).padding(horizontal = 10.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(WmmIcons.NotEncrypted, contentDescription = null, tint = WmmColors.Warn, modifier = Modifier.size(24.dp))
        Text("Not encrypted", style = TvType.Caption.copy(fontWeight = FontWeight.SemiBold), color = WmmColors.Warn)
    }
}
