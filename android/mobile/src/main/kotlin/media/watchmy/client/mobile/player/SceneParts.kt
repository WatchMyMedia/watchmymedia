package media.watchmy.client.mobile.player

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import media.watchmy.client.mobile.components.FilledButton
import media.watchmy.client.mobile.components.TonalButton
import media.watchmy.client.mobile.components.WithName
import media.watchmy.client.model.SCENE_ALSO_IN_LIBRARY
import media.watchmy.client.model.SCENE_FAILED_TITLE
import media.watchmy.client.model.SCENE_IN_EPISODE
import media.watchmy.client.model.SCENE_MADE_BY
import media.watchmy.client.model.SCENE_QUESTIONS
import media.watchmy.client.model.SCENE_ROW_LABEL
import media.watchmy.client.model.SCENE_TYPE
import media.watchmy.client.model.SCENE_TYPE_LABEL
import media.watchmy.client.model.SCENE_TYPE_PLACEHOLDER
import media.watchmy.client.model.SceneAnswer
import media.watchmy.client.model.SceneOutcome
import media.watchmy.client.model.ScenePerson
import media.watchmy.client.model.SceneQuestion
import media.watchmy.client.model.sceneAsking
import media.watchmy.client.model.sceneCastLine
import media.watchmy.client.model.sceneFailed
import media.watchmy.client.model.sceneHeading
import media.watchmy.client.model.sceneLessToGoOn
import media.watchmy.client.model.sceneLimit
import media.watchmy.client.model.sceneMadeFrom
import media.watchmy.client.model.sceneOtherQuestions
import media.watchmy.client.model.scenePersonLines
import media.watchmy.client.model.scenePersonName
import media.watchmy.client.model.sceneResume
import media.watchmy.client.presentation.player.SceneViewModel
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.Artwork
import media.watchmy.client.ui.components.WmmIcons

private val Chip = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 14.sp, color = Color.White)
private val Body = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 21.sp, color = WmmColors.TextSoft)
private val Heading = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 18.sp, lineHeight = 24.sp, color = WmmColors.Text)

/**
 * The row of questions at the top of the player, under its title, whenever
 * the controls show: the three questions and Ask…, which becomes a field to
 * type one. [onTyping] tells the screen the field is open, so the controls
 * stay up and the picture waits while it is, and that × closed it; Ask
 * goes to [onAsk] alone, which keeps the picture paused for the answer.
 */
@Composable
internal fun SceneRow(onAsk: (SceneQuestion, String?) -> Unit, onTyping: (Boolean) -> Unit, modifier: Modifier = Modifier) {
    var typing by remember { mutableStateOf(false) }
    val set = { on: Boolean ->
        typing = on
        onTyping(on)
    }
    Box(modifier.semantics { paneTitle = SCENE_ROW_LABEL }) {
        if (typing) {
            // Asking keeps the picture paused for the answer; only × lets it play on.
            OwnQuestion(onAsk = { text -> typing = false; onAsk(SceneQuestion.Own, text) }, onClose = { set(false) })
        } else {
            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Icon(WmmIcons.Ai, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.size(18.dp))
                SCENE_QUESTIONS.forEach { (q, words) -> QuestionChip(words, onClick = { onAsk(q, null) }) }
                QuestionChip(SCENE_TYPE, onClick = { set(true) }, description = SCENE_TYPE_LABEL)
            }
        }
    }
}

@Composable
private fun QuestionChip(words: String, onClick: () -> Unit, selected: Boolean = false, description: String? = null) {
    Box(
        Modifier.heightIn(min = 40.dp).clip(CircleShape)
            .background(if (selected) WmmColors.Accent.copy(alpha = 0.22f) else Color.Black.copy(alpha = 0.45f))
            .border(1.dp, if (selected) WmmColors.Accent else Color.White.copy(alpha = 0.28f), CircleShape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp)
            .then(if (description != null) Modifier.semantics { contentDescription = description } else Modifier),
        contentAlignment = Alignment.Center,
    ) { Text(words, style = Chip, maxLines = 1) }
}

/**
 * A question of the person's own: a field, Ask and ×. Its words are held
 * here, not saved with the screen: a question is asked or let go.
 */
@Composable
private fun OwnQuestion(onAsk: (String) -> Unit, onClose: () -> Unit, modifier: Modifier = Modifier) {
    val field = remember { TextFieldState() }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    val send = {
        val text = field.text.toString().trim()
        if (text.isNotEmpty()) {
            onAsk(text)
            field.clearText()
        }
    }
    Row(modifier.widthIn(max = 640.dp).fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        TextField(
            state = field,
            placeholder = { Text(SCENE_TYPE_PLACEHOLDER, style = TextStyle(fontFamily = Inter, fontSize = 15.sp)) },
            lineLimits = TextFieldLineLimits.SingleLine,
            textStyle = TextStyle(fontFamily = Inter, fontSize = 15.sp, color = Color.White),
            shape = CircleShape,
            colors = TextFieldDefaults.colors(
                focusedContainerColor = Color.Black.copy(alpha = 0.6f),
                unfocusedContainerColor = Color.Black.copy(alpha = 0.6f),
                focusedIndicatorColor = Color.Transparent,
                unfocusedIndicatorColor = Color.Transparent,
                cursorColor = WmmColors.Accent,
                focusedPlaceholderColor = Color.White.copy(alpha = 0.55f),
                unfocusedPlaceholderColor = Color.White.copy(alpha = 0.55f),
            ),
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
            onKeyboardAction = { send() },
            modifier = Modifier.weight(1f).height(52.dp).border(1.dp, Color.White.copy(alpha = 0.28f), CircleShape).focusRequester(focus)
                .semantics { contentDescription = SCENE_TYPE_LABEL },
        )
        TonalButton("Ask", send, compact = true)
        WithName("Close") {
            IconButton(onClick = onClose) { Icon(WmmIcons.Close, contentDescription = "Close", tint = Color.White) }
        }
    }
}

/** What an answer's panel calls. */
internal class SceneActions(
    val onResume: () -> Unit,
    val onClose: () -> Unit,
    val onAsk: (SceneQuestion, String?) -> Unit,
    val onRetry: () -> Unit,
)

/**
 * The answer on a phone: it rises from the bottom over the paused picture,
 * Resume at its foot ready.
 */
@Composable
internal fun SceneSheet(state: SceneViewModel.State, actions: SceneActions, modifier: Modifier = Modifier) {
    val asked = state.asked ?: return
    // Above the keyboard while a question of one's own is typed: the window doesn't make room for it by itself.
    BoxWithConstraints(modifier.imePadding()) {
        Column(
            Modifier.align(Alignment.BottomCenter).widthIn(max = 720.dp).fillMaxWidth().heightIn(max = maxHeight * 0.9f)
                .clip(RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp)).background(WmmColors.Surface2)
                .semantics { paneTitle = sceneHeading(asked.question, asked.text) },
        ) {
            Box(Modifier.fillMaxWidth().padding(top = 8.dp), contentAlignment = Alignment.Center) {
                Box(Modifier.size(width = 36.dp, height = 4.dp).clip(CircleShape).background(WmmColors.Line2))
            }
            Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()).padding(horizontal = 20.dp, vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                SceneBody(state, actions, side = false)
            }
            SceneButtons(state, actions, side = false, Modifier.padding(start = 20.dp, end = 20.dp, bottom = 16.dp, top = 4.dp))
        }
    }
}

/** The answer on a tablet: a panel at the side of the paused picture, with the other questions and Resume. */
@Composable
internal fun SceneSide(state: SceneViewModel.State, actions: SceneActions, modifier: Modifier = Modifier) {
    val asked = state.asked ?: return
    Column(modifier.width(452.dp).fillMaxHeight().background(WmmColors.Surface2).imePadding().semantics { paneTitle = sceneHeading(asked.question, asked.text) }) {
        Row(Modifier.fillMaxWidth().padding(start = 20.dp, end = 4.dp, top = 12.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(sceneHeading(asked.question, asked.text), style = Heading, modifier = Modifier.weight(1f).semantics { heading() })
            WithName("Close") { IconButton(onClick = actions.onClose) { Icon(WmmIcons.Close, contentDescription = "Close", tint = WmmColors.TextSoft) } }
        }
        Column(Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(horizontal = 20.dp, vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            SceneBody(state, actions, side = true)
        }
        SceneButtons(state, actions, side = true, Modifier.padding(20.dp))
    }
}

/** The answer's middle: waiting, why there is none, or the frame, who is in it and what was sent. */
@Composable
private fun SceneBody(state: SceneViewModel.State, actions: SceneActions, side: Boolean) {
    val asked = state.asked ?: return
    val a = state.answer
    val heading = sceneHeading(asked.question, asked.text)
    when {
        state.waiting -> {
            if (!side) Text(heading, style = Heading, modifier = Modifier.semantics { heading() })
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
                modifier = Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
            ) {
                CircularProgressIndicator(Modifier.size(20.dp), color = WmmColors.Accent, strokeWidth = 2.dp)
                Text(sceneAsking(asked.positionMs, state.pictures), style = Body)
            }
        }
        state.limit && a?.failure != null -> {
            val (title, body, own) = sceneLimit(a.failure!!, System.currentTimeMillis())
            if (!side) Text(heading, style = Heading, modifier = Modifier.semantics { heading() })
            Failure(title, "$body $own")
        }
        state.failed -> {
            if (!side) Text(heading, style = Heading, modifier = Modifier.semantics { heading() })
            Failure(SCENE_FAILED_TITLE, sceneFailed(a?.failure, asked.positionMs, state.error))
        }
        a != null -> Answer(a, heading, side)
    }
}

@Composable
private fun Failure(title: String, body: String) {
    Column(Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Assertive }, verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(title, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, color = WmmColors.Text))
        Text(body, style = Body)
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Answer(a: SceneAnswer, heading: String, side: Boolean) {
    val madeBy = @Composable {
        Text(
            buildAnnotatedString {
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = WmmColors.TextSoft)) { append(SCENE_MADE_BY) }
                append(" ")
                append(sceneMadeFrom(a))
            },
            style = TextStyle(fontFamily = Inter, fontSize = 12.sp, lineHeight = 17.sp, color = WmmColors.TextMuted),
        )
    }
    a.frameUrl?.let { Frame(it, a) }
    if (!side) madeBy()
    sceneLessToGoOn(a.madeFrom)?.let { (title, body) ->
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(WmmColors.Surface).padding(10.dp)) {
            Text(title, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 13.sp, color = WmmColors.Warn))
            Text(body, style = Body.copy(fontSize = 13.sp, lineHeight = 18.sp))
        }
    }
    if (!side) Text(heading, style = Heading, modifier = Modifier.semantics { heading() })
    if (a.text.isNotBlank()) Text(a.text, style = Body.copy(color = WmmColors.Text, fontSize = 15.sp, lineHeight = 22.sp))
    a.people.forEach { Person(it) }
    if (a.cast.isNotEmpty() && a.people.isEmpty()) {
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(SCENE_IN_EPISODE, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 13.sp, color = WmmColors.TextMuted))
            Text(sceneCastLine(a.cast), style = Body.copy(fontSize = 13.sp))
        }
    }
    val also = a.people.flatMap { it.alsoIn }.distinctBy { it.kind to it.id }
    if (also.isNotEmpty()) {
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(SCENE_ALSO_IN_LIBRARY, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 13.sp, color = WmmColors.TextMuted))
            Text(also.joinToString(" · ") { it.title }, style = Body.copy(fontSize = 13.sp))
        }
    }
    if (side) madeBy()
}

/** The frame the answer is about, with a numbered mark on each person it names. */
@Composable
private fun Frame(url: String, a: SceneAnswer) {
    val ratio = if ((a.frameWidth ?: 0) > 0 && (a.frameHeight ?: 0) > 0) a.frameWidth!!.toFloat() / a.frameHeight!! else 16f / 9f
    BoxWithConstraints(Modifier.fillMaxWidth().aspectRatio(ratio).clip(RoundedCornerShape(10.dp))) {
        Artwork(url, seed = "frame", contentDescription = null, modifier = Modifier.matchParentSize())
        val w = maxWidth
        val h = maxHeight
        a.people.forEach { p ->
            val box = p.box ?: return@forEach
            Box(
                Modifier.offset(x = w * box.x.toFloat(), y = h * box.y.toFloat()).size(w * box.width.toFloat(), h * box.height.toFloat())
                    .border(2.dp, WmmColors.Accent, RoundedCornerShape(4.dp)).clearAndSetSemantics { },
            ) { Badge(p.number, Modifier.padding(4.dp)) }
        }
    }
}

@Composable
private fun Badge(n: Int, modifier: Modifier = Modifier) {
    Box(modifier.size(22.dp).clip(CircleShape).background(WmmColors.Accent), contentAlignment = Alignment.Center) {
        Text("$n", style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 12.sp, color = WmmColors.Ground))
    }
}

@Composable
private fun Person(p: ScenePerson) {
    Row(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.semantics(mergeDescendants = true) { }) {
        Badge(p.number, Modifier.padding(top = 1.dp))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                buildAnnotatedString {
                    append(scenePersonName(p))
                    p.actor?.takeIf { it.isNotBlank() }?.let { withStyle(SpanStyle(color = WmmColors.TextMuted, fontWeight = FontWeight.Normal)) { append(" · $it") } }
                },
                style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, color = WmmColors.Text),
            )
            Text(scenePersonLines(p), style = Body)
        }
    }
}

/**
 * Resume at the moment asked about, first; then the other questions and
 * Ask…, or Try again when there was no answer. On the phone Resume leads the
 * row; at the side the questions come first and Resume is last.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SceneButtons(state: SceneViewModel.State, actions: SceneActions, side: Boolean, modifier: Modifier = Modifier) {
    val asked = state.asked ?: return
    var typing by remember(asked) { mutableStateOf(false) }
    Column(modifier, verticalArrangement = Arrangement.spacedBy(10.dp)) {
        if (typing) {
            OwnQuestion(onAsk = { actions.onAsk(SceneQuestion.Own, it) }, onClose = { typing = false })
        } else if (!state.waiting) {
            val others = sceneOtherQuestions(asked.question)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (!side) FilledButton(sceneResume(asked.positionMs), actions.onResume, icon = WmmIcons.Play)
                if (state.failed) TonalButton("Try again", actions.onRetry, compact = side)
                if (!state.limit) {
                    others.forEach { (q, words) -> TonalButton(words, { actions.onAsk(q, null) }, compact = true) }
                    TonalButton(SCENE_TYPE, { typing = true }, compact = true)
                }
            }
        }
        if (side || state.waiting) FilledButton(sceneResume(asked.positionMs), actions.onResume, Modifier.fillMaxWidth(), icon = WmmIcons.Play)
    }
}
