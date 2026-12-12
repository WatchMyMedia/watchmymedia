package media.watchmy.client.mobile.settings

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.RadioButton
import androidx.compose.material3.RadioButtonDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import media.watchmy.client.mobile.components.FilledButton
import media.watchmy.client.mobile.components.GoldTextButton
import media.watchmy.client.mobile.components.ListRow
import media.watchmy.client.mobile.components.TonalButton
import media.watchmy.client.model.AI_ADD_KEY
import media.watchmy.client.model.AI_ADD_KEY_STEP
import media.watchmy.client.model.AI_CHANGE_MODEL
import media.watchmy.client.model.AI_CHECK_AGAIN
import media.watchmy.client.model.AI_REMOVE_FAILED_BODY
import media.watchmy.client.model.AI_REMOVE_FAILED_TITLE
import media.watchmy.client.model.AI_REMOVE_KEY
import media.watchmy.client.model.AI_REPLACE_KEY
import media.watchmy.client.model.AI_SWITCHES_NOTE
import media.watchmy.client.model.AI_USE_OWN_KEY
import media.watchmy.client.model.AI_WHAT_A_KEY_TURNS_ON
import media.watchmy.client.model.AI_WHAT_YOU_CAN_USE
import media.watchmy.client.model.AI_WHO_SEES_KEY
import media.watchmy.client.model.AI_YOUR_KEY
import media.watchmy.client.model.AiFeature
import media.watchmy.client.model.AiModel
import media.watchmy.client.model.AiOwnKey
import media.watchmy.client.model.AiState
import media.watchmy.client.model.AiSwitch
import media.watchmy.client.model.MyAi
import media.watchmy.client.model.SettingsAnchor
import media.watchmy.client.model.aiFailingBanner
import media.watchmy.client.model.aiFeatureName
import media.watchmy.client.model.aiKeyBadge
import media.watchmy.client.model.aiKeyLine
import media.watchmy.client.model.aiKeyTitle
import media.watchmy.client.model.aiLede
import media.watchmy.client.model.aiModelCan
import media.watchmy.client.model.aiOwnKeyInstead
import media.watchmy.client.model.aiProviderName
import media.watchmy.client.model.aiRemoveWords
import media.watchmy.client.model.aiSendsLine
import media.watchmy.client.model.aiServerKeyTitle
import media.watchmy.client.model.aiShareLine
import media.watchmy.client.model.aiSwitchOrder
import media.watchmy.client.model.aiWhoSeesYourKey
import media.watchmy.client.presentation.Load
import media.watchmy.client.presentation.settings.AiSettingsViewModel
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.ReportShown
import media.watchmy.client.ui.WmmColors

/** Settings › AI's model, from the Settings route's own models, so the Add your key flow can hand it what was saved. */
@Composable
internal fun aiSettingsModel(): AiSettingsViewModel {
    val services = LocalAppServices.current
    return viewModel(key = "settings-ai") { AiSettingsViewModel(services.ai) }
}

/**
 * Settings › AI, on the phone and beside the tablet's list: whose key is in
 * use, the person's own key with Replace key, Change model and Remove key…,
 * the switches for what they can use, each with what it sends, and who can
 * see a key. Without a key of their own, what one would turn on and Add your
 * key ([onAddKey]); on the server's key, its share and Use your own key
 * instead. While their own key is refused, a card says so with Replace key
 * and Check it again.
 *
 * A key is typed only in the Add your key flow, and never shown again: the
 * page has its last four characters, from the server.
 */
@Composable
internal fun AiPage(
    tablet: Boolean,
    serverName: String?,
    onAddKey: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val vm = aiSettingsModel()
    ReportShown(vm::setShown)
    val state by vm.state.collectAsStateWithLifecycle()
    val inset = if (tablet) 4.dp else 16.dp
    val now = remember(state.my) { System.currentTimeMillis() }

    Column(modifier) {
        when (val my = state.my) {
            Load.Loading -> Box(Modifier.fillMaxWidth().padding(24.dp), contentAlignment = Alignment.CenterStart) {
                CircularProgressIndicator(Modifier.size(20.dp), color = WmmColors.TextMuted, strokeWidth = 2.dp)
            }
            is Load.Failed -> StatusCard("Your AI settings didn’t load", my.message.trimEnd('.') + ".", NoteTone.Warn, Modifier.cardInset(tablet), action = "Try again", onAction = vm::retry)
            is Load.Ready -> AiPageContent(my.data, state, vm, tablet, serverName, now, onAddKey, inset)
        }
    }

    val my = state.value
    val key = my?.ownKey
    if (state.confirmRemove && my != null && key != null) {
        val words = aiRemoveWords(key, my.serverKey, my.status.admin, serverName)
        ConfirmDialog(
            title = words.title,
            lines = listOf(
                ConfirmLine(words.lede),
                ConfirmLine(aiCapitalFirst(words.deleted), "Deleted"),
                ConfirmLine(aiCapitalFirst(words.changes), "Changes"),
                ConfirmLine(aiCapitalFirst(words.stays), "Stays"),
                ConfirmLine(aiCapitalFirst(words.untouched), "Not touched"),
            ),
            keep = "Keep key",
            go = AI_REMOVE_KEY,
            working = "Removing…",
            busy = state.removing,
            failure = if (state.removeFailed) ConfirmFailure(AI_REMOVE_FAILED_TITLE, AI_REMOVE_FAILED_BODY) else null,
            onKeep = vm::keepKey,
            onGo = vm::remove,
        )
    }
    state.models?.let { models ->
        ModelDialog(models, current = key?.model, saving = state.modelSaving, error = state.modelError, onChoose = vm::chooseModel, onRetry = vm::openModels, onClose = vm::closeModels)
    }
}

private fun aiCapitalFirst(s: String) = s.replaceFirstChar { it.uppercaseChar() }

@Composable
private fun AiPageContent(
    my: MyAi,
    state: AiSettingsViewModel.State,
    vm: AiSettingsViewModel,
    tablet: Boolean,
    serverName: String?,
    now: Long,
    onAddKey: () -> Unit,
    inset: androidx.compose.ui.unit.Dp,
) {
    val st = my.status.state
    val key = my.ownKey
    if (st == AiState.Failing) {
        val (title, body) = aiFailingBanner(key, now)
        StatusCard(
            title, body, NoteTone.Warn, Modifier.cardInset(tablet),
            action = if (state.rechecking) "Checking…" else AI_REPLACE_KEY,
            onAction = { if (!state.rechecking) onAddKey() },
            action2 = AI_CHECK_AGAIN.takeIf { !state.rechecking },
            onAction2 = vm::recheck,
        )
        state.recheckError?.let { FailureLine(it, onRetry = vm::recheck) }
    }
    Text(aiLede(my, serverName, now), style = LedeStyle, modifier = Modifier.padding(horizontal = inset).padding(top = 4.dp, bottom = 2.dp))

    when {
        key != null && (st == AiState.Own || st == AiState.Failing) -> {
            PageHeading(AI_YOUR_KEY, tablet)
            OwnKeyCard(key, now, tablet, onReplace = onAddKey, onModel = vm::openModels, onRemove = vm::askRemove)
        }
        st == AiState.Server -> {
            PageHeading(AI_YOUR_KEY, tablet)
            ServerKeyCard(my, tablet, onAddKey)
        }
        st == AiState.NoKey && my.ownKeysAllowed -> NoKeyYet(tablet, inset, onAddKey)
    }

    if (st == AiState.Own || st == AiState.Server || st == AiState.Failing) {
        PageHeading(AI_WHAT_YOU_CAN_USE, tablet)
        SettingsRows(tablet) {
            aiSwitchOrder(my.switches).forEach { sw ->
                val on = state.switching[sw.feature] ?: sw.on
                SwitchRow(sw, on, saving = sw.feature in state.switching, onChange = { vm.setSwitch(sw.feature, it) })
            }
        }
        state.switchError?.let { FailureLine(it.trimEnd('.') + ". The switch is back as it was.", onRetry = vm::retrySwitch) }
        FootNote(AI_SWITCHES_NOTE, tablet = tablet)
    }

    if (key != null && (st == AiState.Own || st == AiState.Failing)) {
        PageHeading(AI_WHO_SEES_KEY, tablet)
        Text(aiWhoSeesYourKey(my.status.admin), style = LedeStyle, modifier = Modifier.padding(horizontal = inset).padding(bottom = 8.dp))
    }
}

/** A switch for one feature: its name, and what it sends and never sends, in the server's words. */
@Composable
private fun SwitchRow(sw: AiSwitch, on: Boolean, saving: Boolean, onChange: (Boolean) -> Unit) {
    val feature = AiFeature.of(sw.feature)
    SettingAnchor(feature?.let { SettingsAnchor.aiSwitch(it) } ?: "ai-${sw.feature}") {
        ListRow(
            aiFeatureName(sw.feature),
            subtitle = if (saving) null else aiSendsLine(sw.sends, sw.notSent),
            below = if (saving) ({ SavingLine() }) else null,
            modifier = Modifier.toggleable(value = on, role = Role.Switch, enabled = !saving, onValueChange = onChange),
            minHeight = 64.dp,
            trailing = { Switch(checked = on, onCheckedChange = null, colors = SettingSwitchColors) },
        )
    }
}

/** The person's own key: its provider and model, its last four characters, and what can be done with it. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun OwnKeyCard(key: AiOwnKey, now: Long, tablet: Boolean, onReplace: () -> Unit, onModel: () -> Unit, onRemove: () -> Unit) {
    val provider = aiProviderName(key.provider, key.providerName)
    KeyCard(tablet) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Box(
                Modifier.size(40.dp).clip(CircleShape).background(WmmColors.Surface3).clearAndSetSemantics { },
                contentAlignment = Alignment.Center,
            ) { Text(aiKeyBadge(provider), style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 16.sp, color = WmmColors.Accent)) }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(aiKeyTitle(key), style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 16.sp, color = WmmColors.Text))
                Text(
                    aiKeyLine(key, now),
                    style = TextStyle(fontFamily = Inter, fontSize = 13.sp, lineHeight = 18.sp, color = if (key.refused) WmmColors.Warn else WmmColors.TextMuted),
                )
            }
        }
        FlowRow(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            SettingAnchor(SettingsAnchor.AI_KEY, fill = false) { TonalButton(AI_REPLACE_KEY, onReplace, compact = true) }
            SettingAnchor(SettingsAnchor.AI_MODEL, fill = false) { TonalButton(AI_CHANGE_MODEL, onModel, compact = true) }
            SettingAnchor(SettingsAnchor.AI_REMOVE, fill = false) { TonalButton("$AI_REMOVE_KEY…", onRemove, compact = true, contentColor = WmmColors.Error) }
        }
    }
}

/** The server's key, as the person uses it: who pays, their share, and their own key instead when they may. */
@Composable
private fun ServerKeyCard(my: MyAi, tablet: Boolean, onAddKey: () -> Unit) {
    KeyCard(tablet) {
        Text(aiServerKeyTitle(my.status.admin), style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 16.sp, color = WmmColors.Text))
        my.status.share?.let { Text(aiShareLine(it), style = TextStyle(fontFamily = Inter, fontSize = 13.sp, lineHeight = 18.sp, color = WmmColors.TextMuted), modifier = Modifier.padding(top = 4.dp)) }
        if (my.ownKeysAllowed) {
            Text(aiOwnKeyInstead(my.status.admin), style = TextStyle(fontFamily = Inter, fontSize = 13.sp, lineHeight = 18.sp, color = WmmColors.TextSoft), modifier = Modifier.padding(top = 10.dp))
            SettingAnchor(SettingsAnchor.AI_ADD_KEY, fill = false, modifier = Modifier.padding(top = 10.dp)) { TonalButton(AI_USE_OWN_KEY, onAddKey, compact = true) }
        }
    }
}

/** No key for the person yet: what one turns on, and Add your key. */
@Composable
private fun NoKeyYet(tablet: Boolean, inset: androidx.compose.ui.unit.Dp, onAddKey: () -> Unit) {
    Column(Modifier.fillMaxWidth()) {
        Text(AI_ADD_KEY_STEP, style = LedeStyle, modifier = Modifier.padding(horizontal = inset).padding(top = 8.dp))
        SettingAnchor(SettingsAnchor.AI_ADD_KEY, fill = false, modifier = Modifier.padding(horizontal = inset).padding(top = 12.dp)) { FilledButton(AI_ADD_KEY, onAddKey) }
        PageHeading("What a key turns on", tablet)
        SettingsRows(tablet) {
            AI_WHAT_A_KEY_TURNS_ON.forEach { (name, line) -> ListRow(name, subtitle = line, minHeight = 60.dp) }
        }
    }
}

/** The key's panel: inset on a phone, at most 720 wide on a tablet. */
@Composable
private fun KeyCard(tablet: Boolean, content: @Composable () -> Unit) {
    val shape = RoundedCornerShape(if (tablet) 16.dp else 12.dp)
    Column(
        Modifier.padding(horizontal = if (tablet) 0.dp else 16.dp).widthIn(max = 720.dp).fillMaxWidth()
            .clip(shape).background(WmmColors.Surface).border(1.dp, WmmColors.Line, shape).padding(16.dp),
    ) { content() }
}

/**
 * Change model: the models the saved key can use, the one in use chosen.
 * Choosing one saves it and closes; the key stays as it is.
 */
@Composable
private fun ModelDialog(
    models: Load<List<AiModel>>,
    current: String?,
    saving: String?,
    error: String?,
    onChoose: (String) -> Unit,
    onRetry: () -> Unit,
    onClose: () -> Unit,
) {
    var chosen by remember(current) { mutableStateOf(current) }
    AlertDialog(
        onDismissRequest = { if (saving == null) onClose() },
        containerColor = WmmColors.Surface2,
        title = { Text(AI_CHANGE_MODEL) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                when (models) {
                    Load.Loading -> CircularProgressIndicator(Modifier.size(20.dp), color = WmmColors.TextMuted, strokeWidth = 2.dp)
                    is Load.Failed -> Text(models.message, style = LedeStyle)
                    is Load.Ready -> ModelChoices(models.data, chosen, enabled = saving == null, onChoose = { chosen = it })
                }
                if (error != null) Text(error, style = TextStyle(fontFamily = Inter, fontSize = 13.sp, color = WmmColors.Error), modifier = Modifier.padding(top = 8.dp))
            }
        },
        confirmButton = {
            when {
                models is Load.Failed -> GoldTextButton("Try again", onRetry)
                saving != null -> GoldTextButton("Saving…", {}, enabled = false)
                else -> GoldTextButton("Use this model", { chosen?.let(onChoose) }, enabled = chosen != null && models is Load.Ready)
            }
        },
        dismissButton = { GoldTextButton("Cancel", onClose, enabled = saving == null, color = WmmColors.TextSoft) },
    )
}

/** The models as choices: name, Suggested, the provider's note and what each can do. Shared with Add your key. */
@Composable
internal fun ModelChoices(models: List<AiModel>, chosen: String?, enabled: Boolean, onChoose: (String) -> Unit, modifier: Modifier = Modifier) {
    Column(modifier.selectableGroup()) {
        models.forEach { m ->
            Row(
                Modifier.fillMaxWidth().selectable(selected = m.id == chosen, enabled = enabled, role = Role.RadioButton, onClick = { onChoose(m.id) })
                    .padding(vertical = 8.dp)
                    .semantics(mergeDescendants = true) { contentDescription = listOfNotNull(m.name, "suggested".takeIf { m.suggested }, m.note, aiModelCan(m)).joinToString(". ") },
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                RadioButton(selected = m.id == chosen, onClick = null, enabled = enabled, colors = RadioButtonDefaults.colors(selectedColor = WmmColors.Accent))
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text(m.name, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 15.sp, color = WmmColors.Text))
                        if (m.suggested) SuggestedPill()
                    }
                    m.note?.let { Text(it, style = TextStyle(fontFamily = Inter, fontSize = 13.sp, lineHeight = 18.sp, color = WmmColors.TextSoft)) }
                    Text(aiModelCan(m), style = TextStyle(fontFamily = Inter, fontSize = 12.sp, color = WmmColors.TextMuted))
                }
            }
        }
    }
}

@Composable
private fun SuggestedPill() {
    Text(
        "Suggested",
        style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 11.sp, color = WmmColors.Accent),
        modifier = Modifier.border(1.dp, WmmColors.Accent.copy(alpha = 0.5f), CircleShape).padding(horizontal = 8.dp, vertical = 2.dp),
    )
}
