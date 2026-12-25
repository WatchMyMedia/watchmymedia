package media.watchmy.client.mobile.servers

import android.content.ClipboardManager
import android.content.ClipDescription
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.input.clearText
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextFieldColors
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboard
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.launch
import media.watchmy.client.mobile.components.BackTopBar
import media.watchmy.client.mobile.components.fieldColors
import media.watchmy.client.mobile.components.FieldText
import media.watchmy.client.mobile.components.FilledButton
import media.watchmy.client.mobile.components.GoldTextButton
import media.watchmy.client.mobile.components.IconTile
import media.watchmy.client.mobile.components.KeyboardPaddedByContent
import media.watchmy.client.mobile.components.ListRow
import media.watchmy.client.mobile.components.NotEncryptedMark
import media.watchmy.client.mobile.components.panel
import media.watchmy.client.mobile.components.WithName
import media.watchmy.client.mobile.settings.deviceWord
import media.watchmy.client.mobile.settings.NoteTone
import media.watchmy.client.mobile.settings.StatusCard
import media.watchmy.client.model.AddServerStep
import media.watchmy.client.model.alreadyAdded
import media.watchmy.client.model.ConnectProblem
import media.watchmy.client.model.ConnectWords
import media.watchmy.client.model.MAX_SERVERS
import media.watchmy.client.model.plural
import media.watchmy.client.model.serversFull
import media.watchmy.client.presentation.servers.ServerPickerViewModel
import media.watchmy.client.ui.components.BrandMark
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.LocalNetworkAccess
import media.watchmy.client.ui.rememberLocalNetworkAccess
import media.watchmy.client.ui.rememberModelTextField
import media.watchmy.client.ui.TestTags
import media.watchmy.client.ui.WmmColors

/**
 * Connect to your server: the address someone was given, then the servers
 * used before. Most people who meet this screen were invited to a server
 * that isn't in their home, so it asks for its address and nothing else:
 * looking on this network is a sheet they open, except where looking asks
 * nothing of them, when what it finds shows under Connect by itself.
 * [onBack] is null when there is nowhere to go back to (no server chosen
 * yet).
 *
 * [adding] is Add a server's first step: the same screen without the servers
 * already registered, which are named under the lists, since choosing one of
 * those is a switch, made in Servers.
 *
 * [link] is one to a server that the person said yes to: its address goes in
 * the field and is connected to, as if they had typed it and pressed Connect.
 */
@Composable
fun ServerPickerScreen(onServerChosen: () -> Unit, onBack: (() -> Unit)? = null, adding: Boolean = false, link: LinkToTake? = null) {
    val services = LocalAppServices.current
    val device = deviceWord()
    // Add a server's own model: this screen's lives as long as the app, and lists every server.
    val vm = viewModel(key = if (adding) "add-server" else "connect") { ServerPickerViewModel(services.servers, adding = adding, device = device) }
    val state by vm.state.collectAsStateWithLifecycle()
    LaunchedEffect(vm) { vm.chosen.collect { onServerChosen() } }
    val actions = remember(vm) { ServerActions(vm::choose, vm::forget, vm::dismissProblem) }
    // The field holds its text; the model hears it as it is typed.
    val address = rememberModelTextField(state.address, state.revision, vm::setAddress)
    var looking by rememberSaveable { mutableStateOf(false) }
    val access = rememberLocalNetworkAccess(onGranted = { vm.accessAllowed(toLook = looking) })
    LaunchedEffect(vm, access.needed) { vm.setAccessNeeded(access.needed) }
    // After the field has told the model what it holds, and the model has heard whether it may reach this network.
    LaunchedEffect(vm, link?.link) {
        if (link == null) return@LaunchedEffect
        looking = false
        vm.connectTo(link.link.address.typed) { server -> link.onLedTo(server.id, link.link.name) }
        link.onTaken()
    }
    if (onBack != null) BackHandler(onBack = onBack)

    val tablet = LocalConfiguration.current.smallestScreenWidthDp >= 600
    // The field has the focus as the screen opens, and on a phone the keyboard is up with it, but not over the servers
    // used before, which are likelier. A tablet's would cover Look on this network, so there it waits for a tap.
    val focus = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    var keyboardUp by remember(state.ready) { mutableStateOf(!tablet && state.used.isEmpty()) }
    LaunchedEffect(state.ready) { if (state.ready && !looking) focus.requestFocus() }
    val connect = {
        // Whatever is wrong with it, the address is what comes next, with the keyboard.
        keyboardUp = true
        vm.setAddress(address.text.toString())
        vm.connectToAddress()
    }
    // Enter an address, in the sheet, leads back to the field, once this window is in front again.
    var typing by remember { mutableStateOf(false) }
    val inFront = LocalWindowInfo.current.isWindowFocused
    LaunchedEffect(typing, inFront) {
        if (typing && inFront) {
            typing = false
            focus.requestFocus()
            keyboard?.show()
        }
    }

    LocalActivity.current?.let { KeyboardPaddedByContent(it.window) }
    Column(Modifier.fillMaxSize().background(WmmColors.Ground)) {
        when {
            adding -> Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
                Column(Modifier.widthIn(max = 720.dp)) {
                    AddServerBar(onBack ?: {})
                    AddServerSteps(AddServerStep.Choose)
                }
            }
            onBack != null -> BackTopBar(null, onBack)
        }
        Box(
            (if (adding || onBack != null) Modifier else Modifier.statusBarsPadding()).weight(1f).fillMaxWidth().navigationBarsPadding().imePadding(),
            contentAlignment = Alignment.TopCenter,
        ) {
            Column(
                Modifier.widthIn(max = 508.dp).fillMaxWidth().verticalScroll(rememberScrollState()).padding(
                    start = 24.dp,
                    end = 24.dp,
                    top = connectTop(underBar = adding || onBack != null),
                    bottom = 24.dp,
                ),
            ) {
                if (!adding) ConnectBrand()
                ConnectTitle(ConnectWords.TITLE, ConnectWords.LINE)
                if (state.full) StatusCard("${plural(MAX_SERVERS, "server")} are added", serversFull(device), NoteTone.Warn, Modifier.padding(top = 20.dp))
                AddressForm(state, address, focus, keyboardUp, access, onConnect = connect, onCancel = vm::cancel)

                val found = state.found.orEmpty()
                when {
                    // While connecting, Cancel has the link's place.
                    found.isEmpty() && state.connecting != ServerPickerViewModel.ADDRESS -> GoldTextButton(
                        ConnectWords.LOOK_INSTEAD,
                        onClick = {
                            keyboard?.hide()
                            // Asked for, so looked for afresh, rather than told at once what an earlier look came to.
                            if (state.found != null) vm.lookAgain()
                            looking = true
                        },
                        modifier = Modifier.padding(top = 10.dp).align(Alignment.CenterHorizontally),
                    )
                    found.isNotEmpty() -> ServerList(ConnectWords.ON_THIS_NETWORK, found, state, actions, access)
                }
                if (state.used.isNotEmpty()) ServerList(ConnectWords.USED_BEFORE, state.used, state, actions, access)
                // The ones this device is signed in to already aren't offered again.
                alreadyAdded(state.alreadyAdded)?.let { line -> Text(line, style = SmallText, modifier = Modifier.padding(top = 20.dp)) }
            }
        }
    }
    if (looking) {
        OnThisNetworkSheet(
            state,
            actions,
            access,
            onLookAgain = vm::lookAgain,
            onEnterAddress = {
                looking = false
                keyboardUp = true
                typing = true
            },
            onDismiss = { looking = false },
        )
    }
}

private val SmallText = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 20.sp, color = WmmColors.TextMuted)

/** The room over the first screen's and sign-in's title, the same on both, so it stays put from one to the next. */
@Composable
@ReadOnlyComposable
internal fun connectTop(underBar: Boolean): Dp = when {
    underBar -> 8.dp
    windowHeight() < 700.dp -> 20.dp
    LocalConfiguration.current.smallestScreenWidthDp >= 600 -> 104.dp
    else -> 44.dp
}

/** The app's mark over that title, but not in a low window: with the keyboard up, the field and its button need the room. */
@Composable
internal fun ConnectBrand() {
    if (windowHeight() >= 600.dp) BrandMark(56.dp, Modifier.padding(bottom = 22.dp))
}

@Composable
@ReadOnlyComposable
private fun windowHeight(): Dp = with(LocalDensity.current) { LocalWindowInfo.current.containerSize.height.toDp() }

/** The title and the line under it, here and on the sign-in that follows. */
@Composable
internal fun ConnectTitle(title: String, line: String?) {
    Text(
        title,
        style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 30.sp, lineHeight = 36.sp, letterSpacing = (-0.6).sp, color = WmmColors.Text),
        modifier = Modifier.semantics { heading() },
    )
    if (line != null) Text(line, style = TextStyle(fontFamily = Inter, fontSize = 17.sp, lineHeight = 23.sp, color = WmmColors.TextMuted), modifier = Modifier.padding(top = 8.dp))
}

/** The fields of this screen and the sign-in that follows: filled, with rounder corners than a form's. */
internal val ConnectFieldShape = RoundedCornerShape(14.dp)

/** [fieldColors] on their own ground. Read-only while it tries ([resting]), the field keeps the focus but not the gold rim. */
@Composable
internal fun connectFieldColors(resting: Boolean = false): TextFieldColors {
    val colors = fieldColors()
    return colors.copy(
        focusedContainerColor = WmmColors.Surface2,
        unfocusedContainerColor = WmmColors.Surface2,
        disabledContainerColor = WmmColors.Surface2,
        errorContainerColor = WmmColors.Surface2,
        focusedIndicatorColor = if (resting) colors.unfocusedIndicatorColor else colors.focusedIndicatorColor,
    )
}

/** The field with Paste or a clear button in it, what is wrong with the address, and Connect, or Cancel under it while it tries. */
@Composable
private fun ColumnScope.AddressForm(
    state: ServerPickerViewModel.State,
    address: TextFieldState,
    focus: FocusRequester,
    /** Whether the keyboard comes up with the focus, or waits for a tap. */
    keyboardUp: Boolean,
    access: LocalNetworkAccess,
    onConnect: () -> Unit,
    onCancel: () -> Unit,
) {
    val connecting = state.connecting == ServerPickerViewModel.ADDRESS
    val problem = state.addressProblem
    // What went wrong takes the room Connect had, so Connect is brought back above the keyboard, which comes up again with it.
    val button = remember { BringIntoViewRequester() }
    val ime = WindowInsets.ime
    val density = LocalDensity.current
    LaunchedEffect(problem) { if (problem != null) snapshotFlow { ime.getBottom(density) }.collectLatest { button.bringIntoView() } }
    OutlinedTextField(
        state = address,
        // Read-only rather than disabled while it tries: a disabled field gives up the focus, and typing again after a failure would need another tap.
        readOnly = connecting,
        placeholder = { Text(ConnectWords.EXAMPLE, style = TextStyle(fontFamily = Inter, fontSize = 17.sp)) },
        lineLimits = TextFieldLineLimits.SingleLine,
        isError = problem != null,
        textStyle = FieldText.copy(fontSize = 17.sp),
        shape = ConnectFieldShape,
        colors = connectFieldColors(resting = connecting).copy(errorIndicatorColor = WmmColors.Warn, errorCursorColor = WmmColors.Accent),
        trailingIcon = if (connecting) null else ({ PasteOrClear(address, onChanged = { focus.requestFocus() }) }),
        keyboardOptions = KeyboardOptions(
            capitalization = KeyboardCapitalization.None,
            autoCorrectEnabled = false,
            keyboardType = KeyboardType.Uri,
            imeAction = ImeAction.Go,
            showKeyboardOnFocus = keyboardUp,
        ),
        onKeyboardAction = { onConnect() },
        modifier = Modifier.padding(top = 24.dp).fillMaxWidth().focusRequester(focus).semantics { contentDescription = ConnectWords.ADDRESS }.testTag(TestTags.SERVER_ADDRESS),
    )
    when {
        problem != null -> ProblemNote(problem, access, Modifier.padding(top = 14.dp))
        state.addressNeedsHttps -> Text(ConnectWords.USE_HTTPS, style = SmallText.copy(color = WmmColors.Warn), modifier = Modifier.padding(top = 12.dp))
    }
    FilledButton(
        when {
            connecting -> ConnectWords.CONNECTING
            problem?.title == ConnectWords.HOME_ONLY -> ConnectWords.TRY_AGAIN
            else -> ConnectWords.CONNECT
        },
        onClick = onConnect,
        large = true,
        busy = connecting,
        modifier = Modifier.padding(top = 24.dp).fillMaxWidth().bringIntoViewRequester(button).testTag(TestTags.SERVER_CONNECT),
    )
    if (connecting) GoldTextButton("Cancel", onCancel, Modifier.padding(top = 10.dp).align(Alignment.CenterHorizontally))
}

/** Paste while the field is empty, which is how most addresses arrive, and a clear button once it isn't. */
@Composable
private fun PasteOrClear(address: TextFieldState, onChanged: () -> Unit) {
    if (address.text.isNotEmpty()) {
        WithName("Clear address") {
            IconButton(onClick = {
                address.clearText()
                onChanged()
            }) { Icon(WmmIcons.Close, contentDescription = "Clear address", tint = WmmColors.TextMuted, modifier = Modifier.size(20.dp)) }
        }
        return
    }
    val clipboard = LocalClipboard.current
    val scope = rememberCoroutineScope()
    // Whether there is text to paste is asked without reading it, which Android tells people about; and only a window in front is told.
    val inFront = LocalWindowInfo.current.isWindowFocused
    val system = LocalContext.current.getSystemService(ClipboardManager::class.java)
    val hasText = remember(system, inFront) { system.holdsText() }
    TextButton(
        onClick = {
            scope.launch {
                val text = clipboard.getClipEntry()?.clipData?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.text?.toString()?.trim()
                if (!text.isNullOrEmpty()) address.setTextAndPlaceCursorAtEnd(text)
                onChanged()
            }
        },
        enabled = hasText,
        shape = RoundedCornerShape(10.dp),
        colors = ButtonDefaults.textButtonColors(
            containerColor = WmmColors.Line2,
            contentColor = WmmColors.Text,
            disabledContainerColor = WmmColors.Line2.copy(alpha = 0.5f),
            disabledContentColor = WmmColors.TextFaint,
        ),
        modifier = Modifier.padding(end = 8.dp),
    ) { Text("Paste", style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 14.sp)) }
}

private fun ClipboardManager.holdsText(): Boolean = primaryClipDescription?.let { it.hasMimeType("text/*") || it.hasMimeType(ClipDescription.MIMETYPE_TEXT_PLAIN) } == true

/** Why connecting didn't work, in the warning colour; where the system keeps the app off this network, with the button that allows it. */
@Composable
private fun ProblemNote(problem: ConnectProblem, access: LocalNetworkAccess, modifier: Modifier = Modifier, onDismiss: (() -> Unit)? = null) {
    Row(modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Icon(WmmIcons.Warning, contentDescription = null, tint = WmmColors.Warn, modifier = Modifier.padding(start = 4.dp).size(20.dp))
        Column(Modifier.weight(1f)) {
            Column(Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }, verticalArrangement = Arrangement.spacedBy(4.dp)) {
                problem.title?.let { Text(it, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 16.sp, lineHeight = 22.sp, color = WmmColors.Warn)) }
                Text(problem.body, style = SmallText.copy(fontSize = 15.sp, lineHeight = 21.sp, color = if (problem.title == null) WmmColors.Warn else WmmColors.TextSoft))
            }
            // The words line up with those above, so the button's own padding hangs outside them.
            if (problem.accessOff && access.needed) GoldTextButton(if (access.stopped) ConnectWords.OPEN_SETTINGS else "Allow", onClick = access::ask, modifier = Modifier.padding(top = 2.dp).offset(x = (-12).dp))
        }
        if (onDismiss != null) WithName("Dismiss") { IconButton(onClick = onDismiss, modifier = Modifier.size(40.dp)) { Icon(WmmIcons.Close, contentDescription = "Dismiss", tint = WmmColors.TextMuted, modifier = Modifier.size(18.dp)) } }
    }
}

/** Servers under a heading, in one card, and under it why the last of them chosen could not be used. */
@Composable
private fun ServerList(heading: String, rows: List<ServerPickerViewModel.Row>, state: ServerPickerViewModel.State, actions: ServerActions, access: LocalNetworkAccess) {
    Column(Modifier.padding(top = 28.dp)) {
        Text(
            heading,
            style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, color = WmmColors.TextMuted),
            modifier = Modifier.padding(start = 4.dp, bottom = 10.dp).semantics { heading() },
        )
        ServerCard(rows, state, actions, access, usedBefore = heading == ConnectWords.USED_BEFORE)
    }
}

/** What can be done with the servers listed, and with why one could not be used. */
private class ServerActions(val choose: (ServerPickerViewModel.Row) -> Unit, val forget: (ServerPickerViewModel.Row) -> Unit, val dismissProblem: () -> Unit)

@Composable
private fun ServerCard(rows: List<ServerPickerViewModel.Row>, state: ServerPickerViewModel.State, actions: ServerActions, access: LocalNetworkAccess, usedBefore: Boolean = false) {
    Column {
        Column(Modifier.fillMaxWidth().panel()) {
            rows.forEachIndexed { i, row ->
                if (i > 0) HorizontalDivider(color = WmmColors.Line)
                ServerRow(row, connecting = state.connecting == row.key, usedBefore = usedBefore, onClick = { actions.choose(row) }, onForget = { actions.forget(row) })
            }
        }
        state.problemOf(rows)?.let { problem ->
            // Under a list that fills the screen it would be out of sight.
            val view = remember { BringIntoViewRequester() }
            LaunchedEffect(problem) { view.bringIntoView() }
            ProblemNote(problem, access, Modifier.padding(top = 14.dp).bringIntoViewRequester(view), onDismiss = actions.dismissProblem)
        }
    }
}

/** One server; a long press on one this device keeps offers to forget it. */
@Composable
private fun ServerRow(row: ServerPickerViewModel.Row, connecting: Boolean, usedBefore: Boolean, onClick: () -> Unit, onForget: () -> Unit) {
    var menu by remember { mutableStateOf(false) }
    Box {
        ListRow(
            title = row.name,
            subtitle = row.detail,
            subtitleColor = if (row.tooOld) WmmColors.Warn else WmmColors.TextMuted,
            subtitleSize = 14,
            minHeight = 68.dp,
            modifier = Modifier.combinedClickable(onClick = onClick, onLongClick = if (row.saved) ({ menu = true }) else null, onLongClickLabel = if (row.saved) "Forget" else null),
            leading = {
                if (usedBefore) IconTile(WmmIcons.Web, background = WmmColors.Line2) else IconTile(WmmIcons.Server)
            },
            below = if (row.notEncrypted) ({ NotEncryptedMark() }) else null,
            trailing = {
                if (connecting) CircularProgressIndicator(Modifier.size(22.dp), color = WmmColors.Accent, strokeWidth = 2.dp)
                else Icon(WmmIcons.Opens, contentDescription = null, tint = WmmColors.TextMuted, modifier = Modifier.size(22.dp))
            },
        )
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }, containerColor = WmmColors.Surface3) {
            DropdownMenuItem(text = { Text("Forget this server") }, onClick = {
                menu = false
                onForget()
            })
        }
    }
}

/**
 * On this network: the servers on the Wi-Fi this device is using. Android 17
 * asks before an app may look there, so the sheet says why first, and that
 * an address from someone else needs none of it; after a no it says that it
 * can't look, with both ways on. Finding none is said to be normal, with the
 * way back to the address as its main button.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun OnThisNetworkSheet(state: ServerPickerViewModel.State, actions: ServerActions, access: LocalNetworkAccess, onLookAgain: () -> Unit, onEnterAddress: () -> Unit, onDismiss: () -> Unit) {
    ConnectSheet(ConnectWords.ON_THIS_NETWORK, onDismiss) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text(
                ConnectWords.ON_THIS_NETWORK,
                style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 22.sp, color = WmmColors.Text),
                modifier = Modifier.weight(1f).semantics { heading() },
            )
            GoldTextButton("Close", onDismiss)
        }
        val found = state.found
        when {
            access.needed && access.stopped -> SheetWords(ConnectWords.ACCESS_OFF, ConnectWords.ACCESS_OFF_BODY, ConnectWords.OPEN_SETTINGS, access::ask, ConnectWords.ENTER_AN_ADDRESS, onEnterAddress)
            // Told no, where the system can still ask: said, or the same words come back as if nothing had been answered.
            access.needed && access.refusals > 0 -> SheetWords(ConnectWords.REFUSED, ConnectWords.REFUSED_BODY, ConnectWords.CONTINUE, access::ask, ConnectWords.ENTER_AN_ADDRESS, onEnterAddress)
            access.needed -> SheetWords(ConnectWords.LET_IT_LOOK, ConnectWords.LET_IT_LOOK_BODY, ConnectWords.CONTINUE, access::ask, ConnectWords.ENTER_AN_ADDRESS, onEnterAddress)
            found == null -> Row(
                Modifier.fillMaxWidth().heightIn(min = 120.dp).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                CircularProgressIndicator(Modifier.size(18.dp), color = WmmColors.Accent, strokeWidth = 2.dp)
                Text(ConnectWords.LOOKING, style = SmallText.copy(fontSize = 16.sp))
            }
            found.isEmpty() -> SheetWords(
                if (state.alreadyAdded.isEmpty()) ConnectWords.NONE_FOUND else ConnectWords.NO_OTHERS_FOUND,
                ConnectWords.NONE_FOUND_BODY,
                ConnectWords.ENTER_AN_ADDRESS,
                onEnterAddress,
                ConnectWords.LOOK_AGAIN,
                onLookAgain,
            )
            else -> Column(Modifier.padding(top = 16.dp)) {
                ServerCard(found, state, actions, access)
                Text(ConnectWords.ONLY_THIS_WIFI, style = SmallText.copy(fontSize = 15.sp, lineHeight = 22.sp), modifier = Modifier.padding(top = 18.dp, bottom = 16.dp))
            }
        }
    }
}

/**
 * The sheet this screen and a link to a server ask in, read out by its
 * [title] as it opens. It is a window of its own: TalkBack moves into it, and
 * back to where it was once it closes.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ConnectSheet(title: String, onDismiss: () -> Unit, content: @Composable ColumnScope.() -> Unit) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        modifier = Modifier.semantics { paneTitle = title },
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = WmmColors.Surface3,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        dragHandle = {
            Box(
                Modifier.padding(top = 10.dp, bottom = 8.dp).size(32.dp, 4.dp).background(Color(0xFF5A5A5F), RoundedCornerShape(2.dp))
                    // A button to TalkBack and a keyboard, which put the sheet away with it.
                    .semantics { contentDescription = "Drag handle" },
            )
        },
    ) {
        Column(Modifier.navigationBarsPadding().verticalScroll(rememberScrollState()).padding(start = 20.dp, end = 20.dp, bottom = 16.dp), content = content)
    }
}

/** What the sheet says when it has no list, over its main button and the other one. */
@Composable
private fun SheetWords(title: String, body: String, main: String, onMain: () -> Unit, other: String, onOther: () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(top = 16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Column(Modifier.fillMaxWidth().semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }, verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(title, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 19.sp, lineHeight = 25.sp, color = WmmColors.Text))
            Text(body, style = SmallText.copy(fontSize = 16.sp, lineHeight = 23.sp))
        }
        FilledButton(main, onMain, Modifier.padding(top = 40.dp).fillMaxWidth(), large = true)
        GoldTextButton(other, onOther, Modifier.padding(top = 10.dp))
    }
}
