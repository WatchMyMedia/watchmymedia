package media.watchmy.client.mobile.select

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.RadioButton
import androidx.compose.material3.RadioButtonDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.DialogProperties
import media.watchmy.client.mobile.components.GoldTextButton
import media.watchmy.client.mobile.components.WithName
import media.watchmy.client.mobile.detail.DangerButton
import media.watchmy.client.model.BulkDeleteApp
import media.watchmy.client.model.BulkDeletePlan
import media.watchmy.client.model.BulkDeleteRun
import media.watchmy.client.model.BulkDeleteWords
import media.watchmy.client.model.DELETE_HISTORY_NOTE
import media.watchmy.client.model.SelectWords
import media.watchmy.client.model.SeveralWords
import media.watchmy.client.model.Watchlist
import media.watchmy.client.presentation.select.BulkDeleteViewModel
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons

private val Title = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 24.sp, lineHeight = 30.sp, color = WmmColors.Text)
private val Body = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 21.sp, color = WmmColors.TextSoft)
private val Small = TextStyle(fontFamily = Inter, fontSize = 13.sp, lineHeight = 19.sp, color = WmmColors.TextMuted)
private val Heading = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, color = WmmColors.Text)
private val Kicker = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 12.sp, letterSpacing = 0.8.sp, color = WmmColors.TextMuted)

/** The warning color of an app that deletes for good. */
private val Warm = Color(0xFFFDBA74)

private val DialogWidth = Modifier.padding(horizontal = 24.dp).widthIn(max = 560.dp).fillMaxWidth()

/**
 * The one delete dialog for several: what goes ("14 files · 31.4 GB"), a
 * block for each Radarr and Sonarr with what it does and no choice of app,
 * what else goes or stays, what an app that didn't answer leaves out, Keep
 * in Radarr with the import-lists box unticked, the list of what goes behind
 * a disclosure, and, away from home, the password again, kept in view above
 * the buttons. When nothing can go, it says why and asks nothing, with OK
 * alone. [show] names the episodes' show in the title; [listed] is what the
 * disclosure lists.
 */
@Composable
internal fun BulkDeleteDialog(
    state: BulkDeleteViewModel.State,
    userName: String?,
    show: String?,
    listed: List<String>,
    onKeep: (Boolean) -> Unit,
    onExclude: (Boolean) -> Unit,
    onPassword: (String) -> Unit,
    onDelete: () -> Unit,
    onCancel: () -> Unit,
    leftOut: Int = 0,
) {
    val step = state.step
    // Once the server has it, the dialog closes and the line above the tabs takes over.
    if (step is BulkDeleteViewModel.Step.Started) return
    val confirm = step as? BulkDeleteViewModel.Step.Confirm
    val busy = confirm?.busy == true
    // Everything ticked stays: no app manages it, or an app that holds it didn't answer.
    val nothing = confirm?.plan?.nothing == true
    AlertDialog(
        onDismissRequest = { if (!busy) onCancel() },
        modifier = DialogWidth,
        properties = DialogProperties(usePlatformDefaultWidth = false),
        containerColor = WmmColors.Surface2,
        shape = RoundedCornerShape(28.dp),
        title = {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                val title = when {
                    confirm == null -> "Delete ${state.picked?.let { SeveralWords.titlesWord(it.movies.size, it.shows.size, it.episodes.size) }.orEmpty()}?"
                    nothing -> BulkDeleteWords.nothingTitle(confirm.plan, show)
                    else -> BulkDeleteWords.title(confirm.plan, show)
                }
                Text(title, style = Title)
                if (confirm != null && !nothing) Text(BulkDeleteWords.files(confirm.plan), style = TextStyle(fontFamily = Inter, fontSize = 14.sp, color = WmmColors.TextMuted))
            }
        },
        text = {
            when (step) {
                BulkDeleteViewModel.Step.Checking, is BulkDeleteViewModel.Step.Started -> Box(Modifier.fillMaxWidth().padding(vertical = 8.dp), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator(Modifier.size(28.dp), color = WmmColors.Accent, strokeWidth = 3.dp)
                }
                is BulkDeleteViewModel.Step.Failed -> Text(step.message, style = Body)
                is BulkDeleteViewModel.Step.Confirm -> if (nothing) {
                    Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                        BulkDeleteWords.nothingWhy(step.plan).forEach { Text(it, style = Body) }
                        if (leftOut > 0) Text(SeveralWords.leftOut(leftOut), style = Small)
                    }
                } else Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
                    Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                        DeletePlanBody(step, show, listed, leftOut, onKeep, onExclude)
                    }
                    if (step.needsPassword) PasswordStep(step, userName, onPassword)
                    step.error?.takeIf { !step.needsPassword || it != BulkDeleteWords.AWAY }?.let {
                        Text(it, style = Body.copy(color = WmmColors.Warn), modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite })
                    }
                }
            }
        },
        confirmButton = {
            when {
                nothing -> GoldTextButton(BulkDeleteWords.OK, onCancel)
                confirm != null -> DangerButton(BulkDeleteWords.button(confirm.plan), onDelete, enabled = confirm.canDelete, busy = busy)
            }
        },
        dismissButton = if (nothing) null else ({ GoldTextButton(SelectWords.CANCEL, onCancel, enabled = !busy, color = WmmColors.TextSoft) }),
    )
}

@Composable
private fun DeletePlanBody(step: BulkDeleteViewModel.Step.Confirm, show: String?, listed: List<String>, leftOut: Int, onKeep: (Boolean) -> Unit, onExclude: (Boolean) -> Unit) {
    val plan = step.plan
    if (plan.running) Text(BulkDeleteWords.RUNNING, style = Body.copy(color = WmmColors.Warn))
    BulkDeleteWords.kept(plan)?.let { Warning(it) }
    // Deleting acts on the server in use: what is ticked on another server is counted, not deleted.
    if (leftOut > 0) Text(SeveralWords.leftOut(leftOut), style = Small)
    // Titles an app couldn't say what it would do with stay, and are said apart, with their names.
    val leftOutLines = BulkDeleteWords.leftOut(plan)
    leftOutLines.forEach { Warning(it) }
    if (leftOutLines.isNotEmpty()) Disclosure(BulkDeleteWords.leftOutHeading(plan), plan.leftOut.map { it.title }, startOpen = true)
    val apps = plan.apps.filter { it.files > 0 || it.titles > 0 }
    // One app for episodes needs no heading of its own: its words name it.
    val plain = apps.size == 1 && plan.goingMovies == 0 && plan.goingShows == 0
    apps.forEach { app -> AppBlock(app, plan, step.keep, heading = !plain) }
    BulkDeleteWords.recordings(plan)?.let { Text(it, style = Body) }
    BulkDeleteWords.otherEpisodes(plan)?.let { Warning(it) }
    BulkDeleteWords.trailers(plan)?.let { Text(it, style = Small) }
    Text(DELETE_HISTORY_NOTE, style = Small)
    BulkDeleteWords.seerr(plan)?.let { Text(it, style = Small) }
    if (plan.offersKeep) KeepChoice(step, apps.filter { it.titles > 0 }, onKeep, onExclude)
    if (listed.isNotEmpty()) Disclosure(BulkDeleteWords.listHeading(plan), listed)
}

/** One Radarr or Sonarr: its name and what of it goes, then what it does. */
@Composable
private fun AppBlock(app: BulkDeleteApp, plan: BulkDeletePlan, keep: Boolean, heading: Boolean) {
    val forGood = app.recycleBin == null
    Column(
        Modifier.fillMaxWidth().background(WmmColors.Surface, RoundedCornerShape(12.dp)).border(1.dp, WmmColors.Line2, RoundedCornerShape(12.dp)).padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (heading) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(app.name, style = Heading, modifier = Modifier.weight(1f).semantics { heading() })
                Text(BulkDeleteWords.appLine(app), style = Small)
            }
        }
        Text(BulkDeleteWords.appDoes(app, plan, keep), style = Body.copy(color = if (forGood) Warm else WmmColors.TextSoft))
    }
}

@Composable
private fun Warning(text: String) {
    Row(
        Modifier.fillMaxWidth().background(WmmColors.Warn.copy(alpha = 0.10f), RoundedCornerShape(10.dp)).padding(12.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Icon(WmmIcons.Warning, contentDescription = null, tint = WmmColors.Warn, modifier = Modifier.size(20.dp))
        Text(text, style = Body.copy(color = WmmColors.Text))
    }
}

/** In Radarr: Remove from Radarr, or Keep in Radarr, unmonitored; and the import-lists box, unticked. */
@Composable
private fun KeepChoice(step: BulkDeleteViewModel.Step.Confirm, apps: List<BulkDeleteApp>, onKeep: (Boolean) -> Unit, onExclude: (Boolean) -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Text(BulkDeleteWords.keepHeading(apps).uppercase(), style = Kicker, modifier = Modifier.semantics { heading() })
        Choice(BulkDeleteWords.removeFrom(apps), selected = !step.keep, enabled = !step.busy) { onKeep(false) }
        Choice(BulkDeleteWords.keepIn(apps), selected = step.keep, enabled = !step.busy) { onKeep(true) }
        Row(
            Modifier.fillMaxWidth().heightIn(min = 48.dp)
                .toggleable(value = step.exclude, enabled = !step.keep && !step.busy, role = Role.Checkbox, onValueChange = onExclude),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Checkbox(
                checked = step.exclude,
                onCheckedChange = null,
                enabled = !step.keep && !step.busy,
                colors = CheckboxDefaults.colors(checkedColor = WmmColors.Accent, checkmarkColor = WmmColors.OnAccent, uncheckedColor = WmmColors.TextMuted),
            )
            Text(BulkDeleteWords.EXCLUDE, style = Body.copy(color = if (step.keep) WmmColors.TextFaint else WmmColors.TextSoft), modifier = Modifier.padding(start = 12.dp))
        }
    }
}

@Composable
private fun Choice(label: String, selected: Boolean, enabled: Boolean, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 48.dp).selectable(selected = selected, enabled = enabled, role = Role.RadioButton, onClick = onClick),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        RadioButton(selected = selected, onClick = null, enabled = enabled, colors = RadioButtonDefaults.colors(selectedColor = WmmColors.Accent, unselectedColor = WmmColors.TextMuted))
        Text(label, style = Body.copy(color = WmmColors.Text), modifier = Modifier.padding(start = 12.dp))
    }
}

/** "The 14 episodes", opening to the seasons' runs, or the movies by name; open at first when [startOpen]. */
@Composable
private fun Disclosure(heading: String, lines: List<String>, startOpen: Boolean = false) {
    var open by rememberSaveable { mutableStateOf(startOpen) }
    Column {
        Row(
            Modifier.fillMaxWidth().heightIn(min = 44.dp).clickable(role = Role.Button, onClickLabel = if (open) "Hide" else "Show") { open = !open },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(if (open) WmmIcons.Collapse else WmmIcons.Expand, contentDescription = null, tint = WmmColors.TextSoft, modifier = Modifier.size(20.dp))
            Text(heading, style = Heading)
        }
        if (open) lines.forEach { Text(it, style = Body, modifier = Modifier.padding(start = 28.dp, top = 2.dp, bottom = 2.dp)) }
    }
}

/** Away from home: who it checks, and the password field, kept in view with the buttons. */
@Composable
private fun PasswordStep(step: BulkDeleteViewModel.Step.Confirm, userName: String?, onPassword: (String) -> Unit) {
    var shown by rememberSaveable { mutableStateOf(false) }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        HorizontalDivider(color = WmmColors.Line2)
        Text(BulkDeleteWords.AWAY, style = Body)
        OutlinedTextField(
            value = step.password,
            onValueChange = onPassword,
            label = { Text(userName?.let(BulkDeleteWords::passwordFor) ?: "Password") },
            singleLine = true,
            enabled = !step.busy,
            isError = step.error != null && step.error != BulkDeleteWords.AWAY,
            supportingText = step.error?.takeIf { it != BulkDeleteWords.AWAY }?.let { e -> { Text(e) } },
            visualTransformation = if (shown) VisualTransformation.None else PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
            trailingIcon = {
                val name = if (shown) "Hide password" else "Show password"
                WithName(name) {
                    IconButton(onClick = { shown = !shown }) { Icon(if (shown) WmmIcons.Hide else WmmIcons.Show, contentDescription = name, tint = WmmColors.TextSoft) }
                }
            },
            colors = OutlinedTextFieldDefaults.colors(focusedBorderColor = WmmColors.Accent, focusedLabelColor = WmmColors.Accent, cursorColor = WmmColors.Accent),
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

/**
 * Add to watchlist…, when the person has more than one: their watchlists to
 * choose from, each with how many it holds.
 */
@Composable
internal fun WatchlistChooser(count: Int, lists: List<Watchlist>, onPick: (Long) -> Unit, onDismiss: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        modifier = DialogWidth,
        properties = DialogProperties(usePlatformDefaultWidth = false),
        containerColor = WmmColors.Surface2,
        shape = RoundedCornerShape(28.dp),
        title = { Text("Add ${SelectWords.number(count)} to a watchlist", style = Title) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                lists.forEach { list ->
                    Row(
                        Modifier.fillMaxWidth().heightIn(min = 56.dp).clip8().clickable(role = Role.Button) { onPick(list.id) }.padding(horizontal = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(14.dp),
                    ) {
                        Icon(WmmIcons.Watchlist, contentDescription = null, tint = WmmColors.TextSoft, modifier = Modifier.size(22.dp))
                        Column(Modifier.weight(1f)) {
                            Text(list.name, style = Body.copy(color = WmmColors.Text, fontWeight = FontWeight.Medium))
                            Text(if (list.titles == 1) "1 title" else "${SelectWords.number(list.titles)} titles", style = Small)
                        }
                    }
                }
            }
        },
        confirmButton = {},
        dismissButton = { GoldTextButton(SelectWords.CANCEL, onDismiss, color = WmmColors.TextSoft) },
    )
}

private fun Modifier.clip8() = clip(RoundedCornerShape(8.dp))

/**
 * A delete of several on the server, above the tabs: what it is deleting,
 * with a gold meter along its top and Stop; once it ends, what it deleted,
 * with Dismiss.
 */
@Composable
fun DeleteRunLine(run: BulkDeleteRun, stopping: Boolean, onStop: () -> Unit, onDismiss: () -> Unit, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxWidth().background(Color(0xFF242428))) {
        if (run.running) {
            val progress = if (run.titles > 0) run.done.toFloat() / run.titles else 0f
            if (run.titles > 1) {
                LinearProgressIndicator(progress = { progress }, modifier = Modifier.fillMaxWidth().height(3.dp), color = WmmColors.Accent, trackColor = WmmColors.Line2, drawStopIndicator = {})
            } else {
                LinearProgressIndicator(modifier = Modifier.fillMaxWidth().height(3.dp), color = WmmColors.Accent, trackColor = WmmColors.Line2)
            }
        } else {
            HorizontalDivider(thickness = 1.dp, color = WmmColors.Line)
        }
        Row(
            Modifier.fillMaxWidth().heightIn(min = 56.dp).padding(start = 16.dp, end = 4.dp).semantics { liveRegion = LiveRegionMode.Polite },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Icon(if (run.running) WmmIcons.Delete else WmmIcons.Done, contentDescription = null, tint = if (run.running) WmmColors.TextSoft else WmmColors.Accent, modifier = Modifier.size(20.dp))
            Text(
                if (run.running) BulkDeleteWords.running(run) else BulkDeleteWords.finished(run),
                style = Body.copy(color = WmmColors.Text),
                modifier = Modifier.weight(1f),
            )
            if (run.running) {
                GoldTextButton(SelectWords.STOP, onStop, enabled = !stopping && run.state != BulkDeleteRun.State.Stopping)
            } else {
                WithName(SelectWords.DISMISS) {
                    IconButton(onClick = onDismiss) { Icon(WmmIcons.Close, contentDescription = SelectWords.DISMISS, tint = WmmColors.TextSoft) }
                }
            }
        }
    }
}

/** The movies the delete dialog lists, by name and year. */
internal fun movieLines(titles: List<Pair<String, Int?>>): List<String> = titles.map { (title, year) -> if (year != null) "$title ($year)" else title }
