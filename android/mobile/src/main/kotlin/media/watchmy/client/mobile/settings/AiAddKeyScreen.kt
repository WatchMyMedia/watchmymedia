package media.watchmy.client.mobile.settings

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.TextObfuscationMode
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedSecureTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.RadioButtonDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextFieldLabelPosition
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import media.watchmy.client.mobile.components.BarIconButton
import media.watchmy.client.mobile.components.FilledButton
import media.watchmy.client.mobile.components.GoldTextButton
import media.watchmy.client.mobile.components.fieldColors
import media.watchmy.client.model.AI_ADD_KEY
import media.watchmy.client.model.AI_KEY_BILLING
import media.watchmy.client.model.AI_KEY_FIELD_NOTE
import media.watchmy.client.model.AI_NOTHING_SAVED_YET
import media.watchmy.client.model.AI_SAVE_FAILED_BODY
import media.watchmy.client.model.AI_SAVE_FAILED_TITLE
import media.watchmy.client.model.AiProvider
import media.watchmy.client.model.MyAi
import media.watchmy.client.model.aiAddKeyStep
import media.watchmy.client.model.aiKeyProblem
import media.watchmy.client.model.aiSavedChanged
import media.watchmy.client.model.aiSavedLede
import media.watchmy.client.model.aiSavedNext
import media.watchmy.client.model.aiSavedTitle
import media.watchmy.client.model.aiTurnsOn
import media.watchmy.client.presentation.settings.AiAddKeyViewModel
import media.watchmy.client.presentation.settings.AiAddKeyViewModel.Step
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

private val Title = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 22.sp, color = WmmColors.Text)
private val Question = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 18.sp, lineHeight = 24.sp, color = WmmColors.Text)
private val Heading = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, color = WmmColors.Text)
private val Body = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 21.sp, color = WmmColors.TextSoft)

/**
 * Add your key, on a phone (a full-screen task) and a tablet ([asDialog], a
 * centred surface), in three steps: the provider and the key, checked with
 * the provider before anything is saved; the model; and what was saved.
 * Replace key is the same flow: saving replaces the key in use.
 *
 * The key is typed once into a field that is never saved with the screen's
 * state, and sent to the server: never stored on the device, never logged,
 * never shown again. [my] is Settings › AI as it was, for what the key turns
 * on and who sees it; [onSaved] hands the page what the server said once the
 * key is saved. [onOpenSearch] is step 3's Open search; [onClose] leaves.
 */
@Composable
internal fun AiAddKeyScreen(
    my: MyAi?,
    serverName: String?,
    onSaved: (MyAi) -> Unit,
    onOpenSearch: () -> Unit,
    onClose: () -> Unit,
    asDialog: Boolean,
    modifier: Modifier = Modifier,
) {
    val services = LocalAppServices.current
    val vm = viewModel { AiAddKeyViewModel(services.ai) }
    val state by vm.state.collectAsStateWithLifecycle()
    val saved by rememberUpdatedState(onSaved)
    LaunchedEffect(state.saved) { state.saved?.let { saved(it) } }
    // Back on the model goes back to the key; elsewhere it leaves, as Close does.
    BackHandler(enabled = state.step == Step.Model && !state.saving, onBack = vm::backToKey)

    val step = when (state.step) {
        Step.Key -> 1
        Step.Model -> 2
        Step.Saved -> 3
    }
    val body: @Composable ColumnScope.() -> Unit = {
        StepLine(step)
        when (state.step) {
            Step.Key -> KeyStep(state, vm, serverName, my?.status?.admin)
            Step.Model -> ModelStep(state, vm, my)
            Step.Saved -> SavedStep(state, my, serverName)
        }
    }
    val foot: @Composable () -> Unit = {
        when (state.step) {
            Step.Key -> Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(AI_NOTHING_SAVED_YET, style = FootStyle)
                FilledButton(if (state.checking) "Checking…" else "Check this key", vm::check, Modifier.fillMaxWidth(), enabled = state.typed, busy = state.checking)
            }
            Step.Model -> Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                GoldTextButton("Key", vm::backToKey, enabled = !state.saving, color = WmmColors.TextSoft, icon = WmmIcons.Back)
                FilledButton(if (state.saving) "Saving…" else "Save key and use it", vm::save, Modifier.weight(1f), enabled = state.model != null, busy = state.saving)
            }
            Step.Saved -> Row(horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End), verticalAlignment = Alignment.CenterVertically) {
                GoldTextButton("Open search", onOpenSearch)
                FilledButton("Back to AI settings", onClose)
            }
        }
    }

    if (asDialog) {
        Column(
            modifier.widthIn(max = 560.dp).fillMaxWidth().clip(RoundedCornerShape(28.dp)).background(WmmColors.Surface2)
                .padding(start = 8.dp, end = 8.dp, top = 12.dp, bottom = 20.dp).semantics { paneTitle = AI_ADD_KEY },
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                BarIconButton(WmmIcons.Close, "Close", onClose)
                Text(AI_ADD_KEY, style = Title, modifier = Modifier.semantics { heading() })
            }
            Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()).padding(horizontal = 16.dp), content = body)
            Box(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 18.dp)) { foot() }
        }
    } else {
        Column(modifier.fillMaxSize().background(WmmColors.Ground).navigationBarsPadding().imePadding()) {
            Row(
                Modifier.fillMaxWidth().statusBarsPadding().height(64.dp).padding(horizontal = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                BarIconButton(WmmIcons.Back, "Back", onClose)
                Text(AI_ADD_KEY, style = Title, modifier = Modifier.weight(1f).semantics { heading() })
            }
            Column(Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp).padding(bottom = 16.dp), content = body)
            Column(Modifier.fillMaxWidth().background(WmmColors.Ground)) {
                HorizontalDivider(thickness = 1.dp, color = WmmColors.Line)
                Box(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp)) { foot() }
            }
        }
    }
}

/** The bar of three steps and "Step 1 of 3 · Key · next: Model". */
@Composable
private fun StepLine(step: Int) {
    Column(Modifier.fillMaxWidth()) {
        Row(Modifier.fillMaxWidth().padding(top = 4.dp), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            repeat(3) { i ->
                Box(Modifier.weight(1f).height(4.dp).clip(RoundedCornerShape(2.dp)).background(if (i < step) WmmColors.Accent else WmmColors.Line2))
            }
        }
        Text(aiAddKeyStep(step), style = FootStyle.copy(color = WmmColors.TextMuted), modifier = Modifier.padding(top = 8.dp, bottom = 4.dp))
    }
}

/** Step 1: whose service, then the key, with why it wasn't taken when the provider refused it. */
@Composable
private fun KeyStep(state: AiAddKeyViewModel.State, vm: AiAddKeyViewModel, serverName: String?, admin: String?) {
    Column(Modifier.fillMaxWidth()) {
        Text("Whose AI service do you want to use?", style = Question, modifier = Modifier.padding(top = 8.dp, bottom = 8.dp).semantics { heading() })
        Column(Modifier.clip(RoundedCornerShape(12.dp)).background(WmmColors.Surface).border(1.dp, WmmColors.Line, RoundedCornerShape(12.dp)).selectableGroup()) {
            AiProvider.entries.forEach { p ->
                Row(
                    Modifier.fillMaxWidth().selectable(selected = p == state.provider, enabled = !state.checking, role = Role.RadioButton, onClick = { vm.chooseProvider(p) })
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    RadioButton(selected = p == state.provider, onClick = null, colors = RadioButtonDefaults.colors(selectedColor = WmmColors.Accent))
                    Column {
                        Text(p.label, style = Heading)
                        Text(p.models, style = FootStyle.copy(color = WmmColors.TextMuted))
                    }
                }
            }
        }
        Text("Your ${state.provider.label} key", style = Heading, modifier = Modifier.padding(top = 20.dp).semantics { heading() })
        KeyField(state.step, checking = state.checking, refused = state.check?.ok == false, onTyped = vm::typed, onDone = vm::check)
        val check = state.check
        when {
            check != null && !check.ok -> {
                val problem = aiKeyProblem(check, serverName, admin)
                ProblemNote(problem.title, problem.body, Modifier.padding(top = 12.dp), action = problem.retry, onAction = vm::check)
            }
            state.checkError != null -> ProblemNote("Couldn’t check this key", "Nothing was saved. " + state.checkError!!.trimEnd('.') + ".", Modifier.padding(top = 12.dp), action = "Try again", onAction = vm::check)
        }
        Text(AI_KEY_BILLING, style = FootStyle, modifier = Modifier.padding(top = 16.dp))
    }
}

/**
 * The key's field. Its text is held here alone, in a plain remembered state
 * (android/AGENTS.md, Passwords in fields): it is never saved with the
 * screen's instance state, so it never outlives the process, and the model
 * holds it only until it is saved.
 */
@Composable
private fun KeyField(step: AiAddKeyViewModel.Step, checking: Boolean, refused: Boolean, onTyped: (String) -> Unit, onDone: () -> Unit) {
    val field = remember(step) { TextFieldState() }
    val report by rememberUpdatedState(onTyped)
    LaunchedEffect(field) { snapshotFlow { field.text.toString() }.collect { report(it) } }
    OutlinedSecureTextField(
        state = field,
        label = { Text("API key", style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 12.sp)) },
        labelPosition = TextFieldLabelPosition.Above(),
        enabled = !checking,
        isError = refused,
        supportingText = { Text(AI_KEY_FIELD_NOTE) },
        textObfuscationMode = TextObfuscationMode.Hidden,
        colors = fieldColors(),
        onKeyboardAction = { onDone() },
        modifier = Modifier.fillMaxWidth().padding(top = 6.dp),
    )
}

/** Step 2: the models the key can use, what will be saved, and why a save failed. */
@Composable
private fun ModelStep(state: AiAddKeyViewModel.State, vm: AiAddKeyViewModel, my: MyAi?) {
    Column(Modifier.fillMaxWidth()) {
        val provider = state.check?.providerName?.takeIf { it.isNotBlank() } ?: state.provider.label
        Text("Your key works. Which model should answer?", style = Question, modifier = Modifier.padding(top = 8.dp).semantics { heading() })
        Text("$provider listed the models this key can use. Asking for that list cost nothing.", style = Body, modifier = Modifier.padding(top = 4.dp, bottom = 8.dp))
        ModelChoices(state.models, state.model, enabled = !state.saving, onChoose = vm::chooseModel)
        Text("A model that can’t read pictures answers questions while you watch from the subtitles alone, and says so.", style = FootStyle, modifier = Modifier.padding(top = 8.dp))
        WillBeSaved(provider, state, my, Modifier.padding(top = 16.dp))
        if (state.saveFailed) ProblemNote(AI_SAVE_FAILED_TITLE, AI_SAVE_FAILED_BODY, Modifier.padding(top = 12.dp), action = "Try again", onAction = vm::save)
    }
}

@Composable
private fun WillBeSaved(provider: String, state: AiAddKeyViewModel.State, my: MyAi?, modifier: Modifier = Modifier) {
    val usedFor = "Your questions only, on every device you sign in on." + if (my?.serverKey == true) " In place of the server’s key." else ""
    Column(
        modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(WmmColors.Surface).border(1.dp, WmmColors.Line, RoundedCornerShape(12.dp)).padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text("What will be saved", style = Heading, modifier = Modifier.semantics { heading() })
        Fact("Provider", provider)
        if (state.last4.isNotEmpty()) Fact("Key", "Ends in ••••${state.last4}. Checked a moment ago.")
        Fact("Used for", usedFor)
        Fact("Turns on", aiTurnsOn(my?.switches.orEmpty()))
    }
}

@Composable
private fun Fact(label: String, value: String) {
    Column(Modifier.semantics(mergeDescendants = true) { }) {
        Text(label.uppercase(), style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 11.sp, letterSpacing = 0.88.sp, color = WmmColors.TextMuted))
        Text(value, style = Body)
    }
}

/** Step 3: the key is in use, what changed and what happens next. */
@Composable
private fun SavedStep(state: AiAddKeyViewModel.State, my: MyAi?, serverName: String?) {
    Column(Modifier.fillMaxWidth()) {
        val now = state.saved ?: my
        val provider = now?.ownKey?.providerName?.takeIf { it.isNotBlank() } ?: state.provider.label
        val model = now?.ownKey?.modelName ?: state.chosen?.name ?: ""
        Text(aiSavedTitle(provider), style = Question, modifier = Modifier.padding(top = 8.dp).semantics { heading(); liveRegion = LiveRegionMode.Polite })
        Text(aiSavedLede(serverName), style = Body, modifier = Modifier.padding(top = 4.dp))
        ListCard("What changed", aiSavedChanged(model, now?.switches.orEmpty(), now?.status?.admin), Modifier.padding(top = 16.dp))
        ListCard("What happens next", aiSavedNext(provider), Modifier.padding(top = 12.dp))
    }
}

@Composable
private fun ListCard(title: String, lines: List<String>, modifier: Modifier = Modifier) {
    Column(
        modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(WmmColors.Surface).border(1.dp, WmmColors.Line, RoundedCornerShape(12.dp)).padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(title, style = Heading, modifier = Modifier.semantics { heading() })
        lines.forEach { line ->
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Box(Modifier.padding(top = 8.dp).size(5.dp).clip(RoundedCornerShape(3.dp)).background(WmmColors.TextMuted))
                Text(line, style = Body)
            }
        }
    }
}

/** Why a key wasn't taken, or a save didn't happen, in the warning colours, with what to do. */
@Composable
private fun ProblemNote(title: String, body: String, modifier: Modifier = Modifier, action: String? = null, onAction: () -> Unit = {}) {
    Row(
        modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(ProblemGround).border(1.dp, ProblemRim, RoundedCornerShape(12.dp))
            .padding(horizontal = 14.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Icon(WmmIcons.Warning, contentDescription = null, tint = WmmColors.Error, modifier = Modifier.padding(top = 1.dp).size(20.dp))
        Column(Modifier.weight(1f)) {
            Column(Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Assertive }) {
                Text(title, style = Heading)
                Text(body, style = Body, modifier = Modifier.padding(top = 2.dp))
            }
            if (action != null) GoldTextButton(action, onAction, Modifier.padding(top = 4.dp))
        }
    }
}

private val ProblemGround = Color(0xFF1F1010)
private val ProblemRim = Color(0xFF7F1D1D)
