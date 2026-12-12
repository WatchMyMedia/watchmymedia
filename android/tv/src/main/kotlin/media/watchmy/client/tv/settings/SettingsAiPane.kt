package media.watchmy.client.tv.settings

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.key
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.Icon
import androidx.tv.material3.Text
import media.watchmy.client.model.AI_TONIGHT_STARTS_OFF
import media.watchmy.client.model.AI_TV_ADD_KEY_BODY
import media.watchmy.client.model.AI_TV_ADD_KEY_TITLE
import media.watchmy.client.model.AI_WHAT_A_KEY_TURNS_ON
import media.watchmy.client.model.AI_WHAT_YOU_CAN_USE
import media.watchmy.client.model.AI_YOUR_KEY
import media.watchmy.client.model.AiFeature
import media.watchmy.client.model.AiState
import media.watchmy.client.model.MyAi
import media.watchmy.client.model.aiFeatureName
import media.watchmy.client.model.aiFeatureWhere
import media.watchmy.client.model.aiProviderName
import media.watchmy.client.model.aiSendsLine
import media.watchmy.client.model.aiServerKeyTitle
import media.watchmy.client.model.aiSwitchOrder
import media.watchmy.client.model.aiTvLede
import media.watchmy.client.presentation.Load
import media.watchmy.client.presentation.settings.AiSettingsViewModel
import media.watchmy.client.tv.components.inter
import media.watchmy.client.ui.ReportShown
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

/** What Settings › AI on the TV calls: its switches, and reading the page again. */
internal interface AiPaneCalls {
    fun setSwitch(feature: String, on: Boolean)
    fun retrySwitch()
    fun retry()
    fun setShown(shown: Boolean)
}

/** [AiSettingsViewModel] as the pane's calls, so the pane takes no ViewModel. */
internal fun AiSettingsViewModel.paneCalls(): AiPaneCalls = object : AiPaneCalls {
    override fun setSwitch(feature: String, on: Boolean) = this@paneCalls.setSwitch(feature, on)
    override fun retrySwitch() = this@paneCalls.retrySwitch()
    override fun retry() = this@paneCalls.retry()
    override fun setShown(shown: Boolean) = this@paneCalls.setShown(shown)
}

/**
 * Settings › AI on the TV: what is on for this person and on whose key,
 * each feature's switch with where it is and what it sends, the key in use,
 * and where a key is added. A key is never typed or shown on a TV: adding,
 * replacing or removing one is on the web or a phone.
 */
@Composable
internal fun ColumnScope.AiPane(state: AiSettingsViewModel.State, first: FocusRequester, calls: AiPaneCalls) {
    ReportShown(calls::setShown)
    val now = System.currentTimeMillis()
    when (val my = state.my) {
        Load.Loading -> Note("Loading…", Modifier.padding(vertical = 12.dp))
        is Load.Failed -> SettingRow("Your AI settings didn’t load", onClick = calls::retry, description = my.message, stacked = true, modifier = Modifier.focusRequester(first), focusKey = "ai-failed") { Value("Try again") }
        is Load.Ready -> AiPaneContent(my.data, state, now, first, calls)
    }
}

@Composable
private fun ColumnScope.AiPaneContent(my: MyAi, state: AiSettingsViewModel.State, now: Long, first: FocusRequester, calls: AiPaneCalls) {
    val st = my.status.state
    Note(aiTvLede(my, now), Modifier.padding(top = 4.dp, bottom = 6.dp), color = if (st == AiState.Failing) WmmColors.Warn else WmmColors.TextMuted)
    val switching = st == AiState.Own || st == AiState.Server || st == AiState.Failing
    var focused = false
    if (switching) {
        PaneHeading(AI_WHAT_YOU_CAN_USE)
        aiSwitchOrder(my.switches).forEach { sw ->
            key(sw.feature) {
                val on = state.switching[sw.feature] ?: sw.on
                val where = aiFeatureWhere(sw.feature)
                val description = listOfNotNull(where, aiSendsLine(sw.sends, sw.notSent), AI_TONIGHT_STARTS_OFF.takeIf { sw.feature == AiFeature.Tonight.wire && !on }).joinToString(" ")
                val failed = state.switchFailed?.first == sw.feature && state.switchError != null
                SettingRow(
                    aiFeatureName(sw.feature),
                    onClick = { if (failed) calls.retrySwitch() else calls.setSwitch(sw.feature, !on) },
                    description = description,
                    stacked = true,
                    minHeight = 104.dp,
                    modifier = (if (!focused) Modifier.focusRequester(first) else Modifier).switch(on),
                    focusKey = "ai-${sw.feature}",
                    status = when {
                        sw.feature in state.switching -> RowStatus.Saving
                        failed -> RowStatus.Failed((state.switchError ?: "").trimEnd('.') + ". " + PRESS_OK_AGAIN)
                        else -> RowStatus.Idle
                    },
                ) { Toggle(on) }
                focused = true
            }
        }
    }
    val key = my.ownKey
    when {
        key != null && (st == AiState.Own || st == AiState.Failing) -> {
            val provider = aiProviderName(key.provider, key.providerName)
            val line = listOfNotNull(provider, key.modelName, key.last4.takeIf { it.isNotBlank() }?.let { "ends in $it" }).joinToString(" · ")
            SettingRow(
                AI_YOUR_KEY, onClick = {}, description = line, stacked = true,
                modifier = if (!focused) Modifier.focusRequester(first) else Modifier, focusKey = "ai-key",
            ) { Value(if (key.refused) "Refused" else "Working") }
            focused = true
        }
        st == AiState.Server -> {
            val share = my.status.share
            SettingRow(
                AI_YOUR_KEY, onClick = {}, description = aiServerKeyTitle(my.status.admin), stacked = true,
                modifier = if (!focused) Modifier.focusRequester(first) else Modifier, focusKey = "ai-key",
            ) { Value(share?.let { "${it.usedPercent}% used" } ?: "") }
            focused = true
        }
        st == AiState.NoKey -> {
            PaneHeading("What a key turns on")
            AI_WHAT_A_KEY_TURNS_ON.forEach { (name, line) ->
                SettingRow(name, onClick = {}, description = line, stacked = true, modifier = if (!focused) Modifier.focusRequester(first) else Modifier, focusKey = "ai-$name") { Value("") }
                focused = true
            }
        }
    }
    if (my.ownKeysAllowed || st == AiState.Own || st == AiState.Failing) AddKeyNote()
}

/** Where a key is added: on the web or a phone, never on a TV. */
@Composable
private fun AddKeyNote() {
    Row(
        Modifier.padding(top = 14.dp).fillMaxWidth().background(WmmColors.Surface3, RoundedCornerShape(12.dp)).border(1.dp, WmmColors.Line3, RoundedCornerShape(12.dp))
            .padding(horizontal = 18.dp, vertical = 16.dp).semantics(mergeDescendants = true) { },
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Icon(WmmIcons.Info, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.padding(top = 1.dp).size(26.dp))
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(AI_TV_ADD_KEY_TITLE, style = inter(19.sp, FontWeight.SemiBold, lineHeight = 26.sp), color = WmmColors.Text)
            Text(AI_TV_ADD_KEY_BODY, style = inter(17.sp, lineHeight = 25.sp), color = WmmColors.TextSoft)
        }
    }
}
