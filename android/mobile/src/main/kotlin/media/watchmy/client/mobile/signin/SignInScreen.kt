package media.watchmy.client.mobile.signin

import androidx.activity.compose.LocalActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.layout.layout
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.contentType
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import media.watchmy.client.mobile.components.FieldText
import media.watchmy.client.mobile.components.FilledButton
import media.watchmy.client.mobile.components.GoldTextButton
import media.watchmy.client.mobile.components.IconTile
import media.watchmy.client.mobile.components.KeyboardPaddedByContent
import media.watchmy.client.mobile.components.TonalButton
import media.watchmy.client.mobile.components.comeForward
import media.watchmy.client.mobile.components.openServerPage
import media.watchmy.client.mobile.components.panel
import media.watchmy.client.mobile.servers.ConnectFieldShape
import media.watchmy.client.mobile.servers.ConnectBrand
import media.watchmy.client.mobile.servers.ConnectTitle
import media.watchmy.client.mobile.servers.connectTop
import media.watchmy.client.mobile.servers.connectFieldColors
import media.watchmy.client.mobile.settings.deviceWord
import media.watchmy.client.model.ConnectWords
import media.watchmy.client.model.DeepLink
import media.watchmy.client.model.PairingState
import media.watchmy.client.model.PasskeyWords
import media.watchmy.client.model.SavedServer
import media.watchmy.client.model.displayAddress
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.TestTags
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.presentation.signin.LinkedName
import media.watchmy.client.presentation.signin.SignInViewModel
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextObfuscationMode
import androidx.compose.material3.OutlinedSecureTextField
import media.watchmy.client.ui.rememberModelTextField
import kotlinx.coroutines.flow.first
import media.watchmy.client.mobile.components.WithName

/**
 * Sign in to the server just connected to, with the user name and password
 * whoever runs it gave; its address is at the bottom, with Change
 * ([showServerChange]) for another. Linking a TV needs a signed-in phone, so
 * the Link a TV row (or a watchmymedia://link deep link, [linkTv]) marks the
 * sign-in as one that goes on to Link a TV; [onLinkTv] records that.
 * [linkedName] is the user name a link to this server came with: the form has
 * it filled in, and starts at the password.
 *
 * Where the server has passkeys at this address, Sign in with a passkey
 * under the form signs in by code on the server's own page, which opens in a
 * Custom Tab over the app once the code is in; so does a server's link page
 * when it checks for a browser first. Once the code is approved there, the
 * app comes back in front of the page.
 */
@Composable
fun SignInScreen(
    onSwitchServer: () -> Unit,
    linkTv: DeepLink.LinkTv? = null,
    onLinkTv: () -> Unit = {},
    showServerChange: Boolean = true,
    showBrand: Boolean = true,
    linkedName: LinkedName? = null,
) {
    val services = LocalAppServices.current
    val vm = viewModel { SignInViewModel(services.auth, services.servers) }
    val state by vm.state.collectAsStateWithLifecycle()
    val server by vm.server.collectAsStateWithLifecycle()
    val nameFocus = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    // Username has the focus as the screen opens, so a password manager offers to fill it; the keyboard comes up once it is used.
    var typing by remember { mutableStateOf(false) }
    // The fields hold their text; the model hears it as it is typed.
    val nameField = rememberModelTextField(state.name, state.revision, vm::setName)
    val passwordField = rememberModelTextField(state.password, state.revision, vm::setPassword)
    LaunchedEffect(vm, linkedName) { linkedName?.let(vm::fillName) }
    val submit = {
        vm.setName(nameField.text.toString())
        vm.setPassword(passwordField.text.toString())
        vm.signIn()
    }
    // Back from the server's web page: see whether its first account is there now.
    LifecycleResumeEffect(state.setupRequired) {
        if (state.setupRequired) vm.checkSetup(quiet = true)
        onPauseOrDispose {}
    }
    // Shown, and back in the app: what the server says of itself now, a passkey added since for one.
    LifecycleResumeEffect(vm) {
        vm.checkServer()
        onPauseOrDispose {}
    }
    // The server's sign-in or link page, over the app; a device with no browser at all says so.
    val context = LocalContext.current
    var noBrowser by remember { mutableStateOf(false) }
    val openPage = { url: String ->
        noBrowser = !openServerPage(context, url)
        if (!noBrowser) vm.pageOpened()
    }
    // Sign in with a passkey opens the page by itself, once its code is in.
    val waiting = state.pairing as? PairingState.Waiting
    LaunchedEffect(state.openPage, waiting) { if (state.openPage && waiting != null) openPage(waiting.code.ownLinkUrl) }
    // The page is in front, so the app is stopped when the code is approved there, and nothing that follows the
    // lifecycle hears of it: this waits on the model itself, and brings the app back over the page.
    val activity = LocalActivity.current
    LaunchedEffect(vm, activity) {
        vm.state.first { it.signedInOnPage }
        activity?.comeForward()
    }

    activity?.let { KeyboardPaddedByContent(it.window) }
    BoxWithConstraints(Modifier.fillMaxSize().background(WmmColors.Ground).statusBarsPadding().navigationBarsPadding().imePadding()) {
        Column(
            Modifier.align(Alignment.TopCenter).widthIn(max = 508.dp).fillMaxWidth().verticalScroll(rememberScrollState()).heightIn(min = maxHeight).padding(
                start = 24.dp,
                end = 24.dp,
                top = connectTop(underBar = !showBrand),
            ),
        ) {
            if (showBrand) ConnectBrand()
            ConnectTitle(
                ConnectWords.signInTo(server?.server?.name ?: "your server"),
                when {
                    // The panel under it says what to do instead.
                    state.setupRequired || state.onServerPage -> null
                    state.codeSignIn -> ConnectWords.SIGN_IN_PAGE_LINE
                    else -> ConnectWords.SIGN_IN_LINE
                },
            )
            when {
                state.setupRequired -> SetupPanel(server, state.checking, state.error, onCheck = { vm.checkSetup() }, modifier = Modifier.padding(top = 24.dp))
                state.codeSignIn && state.onServerPage -> CodePanel(
                    state.pairing,
                    minutes = state.codeMinutes,
                    onNewCode = vm::newCode,
                    onOpen = openPage,
                    noBrowser = noBrowser,
                    onUsePassword = vm::usePassword,
                    modifier = Modifier.padding(top = 24.dp),
                )
                state.codeSignIn -> ServerPageSignIn(
                    state.pairing,
                    onNewCode = vm::newCode,
                    onOpen = openPage,
                    noBrowser = noBrowser,
                    passkeys = state.passkeys,
                    modifier = Modifier.padding(top = 24.dp),
                )
                else -> {
                    if (server?.server?.notEncrypted == true) NotEncryptedNote(Modifier.padding(top = 16.dp))
                    val passwordFocus = remember { FocusRequester() }
                    LaunchedEffect(Unit) { if (linkedName == null) nameFocus.requestFocus() }
                    // With the name filled in by a link the password is all there is to type, so the keyboard comes up for it.
                    LaunchedEffect(linkedName) { if (linkedName != null) passwordFocus.requestFocus() }
                    var focused by remember { mutableStateOf(false) }
                    OutlinedTextField(
                        state = nameField,
                        label = { Text("Username") },
                        lineLimits = TextFieldLineLimits.SingleLine,
                        enabled = !state.busy,
                        textStyle = FieldText,
                        shape = ConnectFieldShape,
                        colors = connectFieldColors(),
                        keyboardOptions = KeyboardOptions(
                            capitalization = KeyboardCapitalization.None,
                            autoCorrectEnabled = false,
                            keyboardType = KeyboardType.Text,
                            imeAction = ImeAction.Next,
                            showKeyboardOnFocus = typing,
                        ),
                        modifier = Modifier.padding(top = 16.dp).fillMaxWidth().focusRequester(nameFocus)
                            .onFocusChanged {
                                if (focused && !it.isFocused) typing = true
                                focused = it.isFocused
                            }
                            .semantics { contentType = ContentType.Username }.testTag(TestTags.SIGN_IN_NAME),
                    )
                    OutlinedSecureTextField(
                        state = passwordField,
                        label = { Text("Password") },
                        enabled = !state.busy,
                        isError = state.error != null,
                        supportingText = state.error?.let { { Text(it) } },
                        textStyle = FieldText,
                        shape = ConnectFieldShape,
                        colors = connectFieldColors(),
                        textObfuscationMode = if (state.showPassword) TextObfuscationMode.Visible else TextObfuscationMode.RevealLastTyped,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
                        onKeyboardAction = { submit() },
                        trailingIcon = {
                            WithName(if (state.showPassword) "Hide password" else "Show password") {
                                IconButton(onClick = vm::toggleShowPassword) {
                                    Icon(
                                        if (state.showPassword) WmmIcons.Hide else WmmIcons.Show,
                                        contentDescription = if (state.showPassword) "Hide password" else "Show password",
                                        modifier = Modifier.size(22.dp),
                                    )
                                }
                            }
                        },
                        modifier = Modifier.padding(top = 4.dp).fillMaxWidth().focusRequester(passwordFocus).semantics { contentType = ContentType.Password }.testTag(TestTags.SIGN_IN_PASSWORD),
                    )
                    FilledButton(
                        text = if (linkTv != null) "Sign in and link a TV" else "Sign in",
                        onClick = submit,
                        large = true,
                        busy = state.busy,
                        modifier = Modifier.padding(top = 24.dp).fillMaxWidth().testTag(TestTags.SIGN_IN),
                    )
                    if (state.passkeyButton) PasskeyButton(onClick = vm::signInWithPasskey, enabled = !state.busy, modifier = Modifier.padding(top = 10.dp))
                }
            }
            // Linking a TV needs an account, which a server that isn't set up has none of.
            if (!state.setupRequired) {
                LinkTvRow(
                    pending = linkTv,
                    onClick = {
                        onLinkTv()
                        when {
                            // Signed in by the code, the phone goes on to Link a TV.
                            state.codeSignIn -> Unit
                            state.canSubmit -> submit()
                            nameField.text.isBlank() -> {
                                typing = true
                                nameFocus.requestFocus()
                                keyboard?.show()
                            }
                        }
                    },
                    modifier = Modifier.padding(top = 24.dp),
                )
            }
            Spacer(Modifier.weight(1f).heightIn(min = 24.dp))
            server?.let { ConnectedTo(displayAddress(it.server.baseUrl), onSwitchServer.takeIf { showServerChange }) }
        }
    }
}

/** At the bottom: the address the app is connected to, and Change, which goes back to ask for another. */
@Composable
private fun ConnectedTo(address: String, onChange: (() -> Unit)?) {
    HorizontalDivider(color = WmmColors.Line2)
    Row(Modifier.fillMaxWidth().heightIn(min = 72.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Icon(WmmIcons.Done, contentDescription = null, tint = Color(0xFF4ADE80), modifier = Modifier.size(20.dp))
        Column(Modifier.weight(1f).semantics(mergeDescendants = true) {}) {
            val words = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 19.sp, color = WmmColors.TextMuted)
            Text(ConnectWords.CONNECTED_TO, style = words)
            Text(address, style = words.copy(color = WmmColors.TextSoft), maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        onChange?.let { GoldTextButton(ConnectWords.CHANGE, it) }
    }
}

/** Over plain http beyond this network: the password can be read on the way. */
@Composable
internal fun NotEncryptedNote(modifier: Modifier = Modifier) {
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Icon(WmmIcons.NotEncrypted, contentDescription = null, tint = WmmColors.Warn, modifier = Modifier.padding(top = 1.dp).size(16.dp))
        Text(
            buildAnnotatedString {
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = WmmColors.Warn)) { append("Not encrypted.") }
                append(" Your password and what you watch can be read on the way to this server.")
            },
            style = TextStyle(fontFamily = Inter, fontSize = 13.sp, lineHeight = 19.sp, color = WmmColors.TextSoft),
        )
    }
}

/** Sign in with a passkey, under Sign in, and what it does: the server's page, where the passkey works. */
@Composable
private fun PasskeyButton(onClick: () -> Unit, enabled: Boolean, modifier: Modifier = Modifier) {
    Column(modifier, verticalArrangement = Arrangement.spacedBy(10.dp)) {
        TonalButton(PasskeyWords.SIGN_IN, onClick, Modifier.fillMaxWidth().testTag(TestTags.SIGN_IN_PASSKEY), large = true, enabled = enabled, icon = WmmIcons.Passkey)
        Text(
            PasskeyWords.signInCaption(deviceWord()),
            style = TextStyle(fontFamily = Inter, fontSize = 13.sp, lineHeight = 18.sp, color = WmmColors.TextMuted),
            textAlign = TextAlign.Center,
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

private val PanelWords = TextStyle(fontFamily = Inter, fontSize = 15.sp, lineHeight = 21.sp, color = WmmColors.TextMuted)

/** A code as people read it out: "KQ7 F2W", said letter by letter. */
@Composable
private fun CodeText(code: String, color: Color, modifier: Modifier = Modifier) {
    Text(
        code.chunked(3).joinToString(" "),
        style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 36.sp, letterSpacing = 4.sp, color = color),
        modifier = modifier.semantics { contentDescription = "Code ${code.toList().joinToString(" ")}" },
    )
}

/**
 * Sign-in on a server that checks for a browser before a password sign-in,
 * which an app can't show: Continue opens the server's own page over the
 * app, the page shows the code here, and approving it there signs this
 * device in. Where the server has [passkeys] it says they work there too.
 */
@Composable
private fun ServerPageSignIn(pairing: PairingState?, onNewCode: () -> Unit, onOpen: (String) -> Unit, noBrowser: Boolean, passkeys: Boolean, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(24.dp)) {
        val centred = PanelWords.copy(textAlign = TextAlign.Center)
        when (pairing) {
            // Its place is kept while the code is on its way, which is a moment.
            null, PairingState.Starting -> {
                FilledButton(ConnectWords.CONTINUE, onClick = {}, modifier = Modifier.fillMaxWidth(), large = true, busy = true)
                Text(PasskeyWords.GETTING_CODE, style = centred)
            }
            is PairingState.Waiting -> {
                FilledButton(ConnectWords.CONTINUE, onClick = { onOpen(pairing.code.ownLinkUrl) }, modifier = Modifier.fillMaxWidth(), large = true)
                // The page's address as people read it: displayAddress leaves its query (the code) out.
                if (noBrowser) Text(PasskeyWords.noBrowser(displayAddress(pairing.code.linkUrl)), style = centred.copy(color = WmmColors.Error))
                Text(ConnectWords.PAGE_SHOWS_CODE, style = centred)
                CodeText(pairing.code.code, WmmColors.Text)
                if (passkeys) Text(PasskeyWords.PROTECTED_NOTE, style = centred.copy(fontSize = 13.sp, lineHeight = 18.sp))
            }
            is PairingState.Approved -> Text(PasskeyWords.CODE_ACCEPTED, style = centred.copy(color = WmmColors.Accent))
            PairingState.Expired -> {
                Text(PasskeyWords.CODE_RAN_OUT, style = centred.copy(color = WmmColors.Text))
                FilledButton(PasskeyWords.NEW_CODE, onClick = onNewCode, modifier = Modifier.fillMaxWidth(), large = true)
            }
            is PairingState.Failed -> {
                Text(pairing.message.ifBlank { PasskeyWords.NO_CODE }, style = centred.copy(color = WmmColors.Error))
                FilledButton(PasskeyWords.TRY_AGAIN, onClick = onNewCode, modifier = Modifier.fillMaxWidth(), large = true)
            }
        }
    }
}

/**
 * Sign in with a passkey, on the server's page: the code it shows, to check
 * against this one before approving, and the way back to a password. The
 * device signs itself in once it is approved.
 */
@Composable
private fun CodePanel(
    pairing: PairingState?,
    minutes: Long,
    onNewCode: () -> Unit,
    onOpen: (String) -> Unit,
    noBrowser: Boolean,
    onUsePassword: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(modifier.fillMaxWidth().panel().padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(PasskeyWords.PAGE_TITLE, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 16.sp, lineHeight = 22.sp, color = WmmColors.Text))
        Text(PasskeyWords.pageBody(deviceWord()), style = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 20.sp, color = WmmColors.TextSoft))
        when (pairing) {
            null, PairingState.Starting -> Text(PasskeyWords.GETTING_CODE, style = PanelWords)
            is PairingState.Waiting -> {
                CodeText(pairing.code.code, WmmColors.Accent)
                // This phone opens the page for its own sign-in: the page signs the browser out again after approving.
                FilledButton(PasskeyWords.OPEN_PAGE, onClick = { onOpen(pairing.code.ownLinkUrl) }, modifier = Modifier.fillMaxWidth())
                if (noBrowser) Text(PasskeyWords.noBrowser(displayAddress(pairing.code.linkUrl)), style = PanelWords.copy(fontSize = 13.sp, lineHeight = 18.sp, color = WmmColors.Error))
                WaitLine(minutes)
            }
            is PairingState.Approved -> Text(PasskeyWords.CODE_ACCEPTED, style = PanelWords.copy(color = WmmColors.Accent))
            PairingState.Expired -> {
                Text(PasskeyWords.CODE_RAN_OUT, style = PanelWords.copy(color = WmmColors.Text))
                FilledButton(PasskeyWords.NEW_CODE, onClick = onNewCode, modifier = Modifier.fillMaxWidth())
            }
            is PairingState.Failed -> {
                Text(pairing.message.ifBlank { PasskeyWords.NO_CODE }, style = PanelWords.copy(color = WmmColors.Error))
                FilledButton(PasskeyWords.TRY_AGAIN, onClick = onNewCode, modifier = Modifier.fillMaxWidth())
            }
        }
        if (pairing !is PairingState.Approved) {
            // The text buttons' words line up with the panel's, so their own padding hangs outside it.
            Row(Modifier.fillMaxWidth().offsetPanelEdges(), horizontalArrangement = Arrangement.SpaceBetween) {
                if (pairing is PairingState.Waiting) GoldTextButton(PasskeyWords.NEW_CODE, onNewCode) else Spacer(Modifier)
                GoldTextButton(PasskeyWords.USE_PASSWORD, onUsePassword)
            }
        }
    }
}

/** "Waiting for approval · the code lasts 10 minutes", after a spinner: the page is out, and the poll is on. [minutes] is the model's, read when the code came. */
@Composable
private fun WaitLine(minutes: Long) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.semantics(mergeDescendants = true) {}) {
        CircularProgressIndicator(Modifier.size(14.dp), color = WmmColors.Accent, trackColor = WmmColors.Line3, strokeWidth = 2.dp)
        Text(PasskeyWords.waiting(minutes), style = TextStyle(fontFamily = Inter, fontSize = 13.sp, lineHeight = 18.sp, color = WmmColors.TextMuted))
    }
}

/** Pulls a row of text buttons out to the panel's edges, so their words line up with the words above. */
private fun Modifier.offsetPanelEdges(): Modifier = layout { measurable, constraints ->
    val extra = 24.dp.roundToPx()
    val placeable = measurable.measure(constraints.copy(minWidth = constraints.minWidth + extra, maxWidth = constraints.maxWidth + extra))
    val trim = 8.dp.roundToPx()
    layout(constraints.maxWidth, (placeable.height - 2 * trim).coerceAtLeast(0)) { placeable.place(-extra / 2, -trim) }
}

/**
 * A server with no accounts yet: its first account (the admin) and its
 * libraries are made on its web page, which an app can't do for it. Coming
 * back to the app, or Try again, asks the server whether that's done.
 */
@Composable
private fun SetupPanel(server: SavedServer?, checking: Boolean, error: String?, onCheck: () -> Unit, modifier: Modifier = Modifier) {
    val uriHandler = LocalUriHandler.current
    Column(modifier.fillMaxWidth().panel().padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text("This server isn't set up yet", style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 16.sp, color = WmmColors.Text))
        Text(
            "It has no accounts. Open its web page to make the first one and add your libraries, then come back here and sign in with it.",
            style = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 20.sp, color = WmmColors.TextMuted),
        )
        if (server != null) {
            FilledButton("Open the server's web page", onClick = { runCatching { uriHandler.openUri(server.server.baseUrl) } }, modifier = Modifier.fillMaxWidth())
        }
        error?.let { Text(it, style = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 20.sp, color = WmmColors.Error)) }
        GoldTextButton(if (checking) "Checking…" else "Try again", onCheck, enabled = !checking)
    }
}

/** "Link a TV": signs in first, then goes on to approve the TV's code. */
@Composable
private fun LinkTvRow(pending: DeepLink.LinkTv?, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val subtitle = when {
        pending?.code != null -> "Sign in to approve the code ${pending.code}"
        pending != null -> "Sign in first, then enter the TV's code"
        else -> "Enter the code shown on your TV"
    }
    Row(
        modifier.fillMaxWidth().panel(selected = pending != null).clickable(onClick = onClick).heightIn(min = 64.dp).padding(horizontal = 16.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        IconTile(WmmIcons.TvSet, background = WmmColors.Line2, tint = WmmColors.Accent)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text("Link a TV", style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 16.sp, color = WmmColors.Text))
            Text(subtitle, style = TextStyle(fontFamily = Inter, fontSize = 14.sp, color = if (pending != null) WmmColors.Accent else WmmColors.TextMuted))
        }
        Icon(WmmIcons.Opens, contentDescription = null, tint = WmmColors.TextMuted, modifier = Modifier.size(22.dp))
    }
}
