package media.watchmy.client.tv.player

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Icon
import androidx.tv.material3.Text
import kotlinx.coroutines.launch
import media.watchmy.client.model.SCENE_ALSO_IN_LIBRARY
import media.watchmy.client.model.SCENE_ASK_SOMETHING_ELSE
import media.watchmy.client.model.SCENE_FAILED_TITLE
import media.watchmy.client.model.SCENE_IN_EPISODE
import media.watchmy.client.model.SCENE_MADE_BY
import media.watchmy.client.model.SCENE_QUESTIONS
import media.watchmy.client.model.SCENE_ROW_LABEL
import media.watchmy.client.model.SceneAnswer
import media.watchmy.client.model.SceneAsk
import media.watchmy.client.model.ScenePerson
import media.watchmy.client.model.SceneQuestion
import media.watchmy.client.model.formatClock
import media.watchmy.client.model.sceneAsking
import media.watchmy.client.model.sceneCastLine
import media.watchmy.client.model.sceneFailed
import media.watchmy.client.model.sceneHeading
import media.watchmy.client.model.sceneLessToGoOn
import media.watchmy.client.model.sceneLimit
import media.watchmy.client.model.sceneMadeFrom
import media.watchmy.client.model.sceneOtherQuestions
import media.watchmy.client.model.scenePersonHow
import media.watchmy.client.model.scenePersonName
import media.watchmy.client.model.scenePersonStory
import media.watchmy.client.presentation.player.SceneViewModel
import media.watchmy.client.tv.components.HintBar
import media.watchmy.client.tv.components.KeyHint
import media.watchmy.client.tv.components.KeyboardField
import media.watchmy.client.tv.components.OnScreenKeyboard
import media.watchmy.client.tv.components.RemoteKey
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvButtonSize
import media.watchmy.client.tv.components.TvButtonStyle
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvSidePanel
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.TvWaitDoing
import media.watchmy.client.tv.components.TvWaitLines
import media.watchmy.client.tv.components.WidePanelWidth
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.Artwork
import media.watchmy.client.ui.components.rememberAiWaitMotion
import media.watchmy.client.ui.components.WmmIcons

/** The TV's dim beside the answer: lighter than a panel's, so the paused picture can be seen. */
private val SceneDim = Color.Black.copy(alpha = 0.45f)

/**
 * The questions over the controls, under what is playing, folded into one
 * icon: the gold sparkle on a round button the questions' height, never
 * focused. Going up to them ([open]) opens it: its name shows beside it,
 * then the three questions and Ask something else, which listens through the
 * remote's microphone where the TV offers speech and else opens a keyboard,
 * with focus on the first ([first]). ◀ ▶ move along them and stop at the
 * ends. Focus leaving them by any way ([onLeft]: Down, Back, an answer, the
 * controls hiding) folds them again. While focused, the keys' hints say OK
 * asks and Back goes back to the controls.
 */
@Composable
internal fun SceneQuestions(
    open: Boolean,
    first: FocusRequester,
    listening: Boolean,
    heard: String,
    onAsk: (SceneQuestion) -> Unit,
    onSomethingElse: () -> Unit,
    onFocused: () -> Unit,
    onLeft: () -> Unit,
    modifier: Modifier = Modifier,
) {
    var focused by remember { mutableStateOf(false) }
    Column(modifier, verticalArrangement = Arrangement.spacedBy(14.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(18.dp), verticalAlignment = Alignment.CenterVertically) {
            SceneIconMark(open)
            if (open) {
                Text(SCENE_ROW_LABEL, style = TvType.Second.copy(fontWeight = FontWeight.SemiBold), color = WmmColors.Accent, maxLines = 1, modifier = Modifier.padding(start = 4.dp, end = 8.dp))
                Row(
                    Modifier
                        // On the group itself, which keeps focus while ◀ ▶ move between its buttons: after it, the
                        // buttons' own changes passed through a moment with none focused, and the row folded mid-move.
                        .onFocusChanged {
                            if (focused && !it.hasFocus) onLeft()
                            focused = it.hasFocus
                            if (it.hasFocus) onFocused()
                        }
                        .focusProperties { onExit = { if (requestedFocusDirection == FocusDirection.Left || requestedFocusDirection == FocusDirection.Right) cancelFocusChange() } }
                        .focusGroup(),
                    horizontalArrangement = Arrangement.spacedBy(18.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    SCENE_QUESTIONS.forEachIndexed { i, (q, words) ->
                        TvButton(words, { onAsk(q) }, if (i == 0) Modifier.focusRequester(first) else Modifier, size = TvButtonSize.Small, growFrom = if (i == 0) TransformOrigin(0f, 0.5f) else TransformOrigin.Center)
                    }
                    TvButton(if (listening) "Listening…" else SCENE_ASK_SOMETHING_ELSE, onSomethingElse, size = TvButtonSize.Small, icon = WmmIcons.Speak)
                }
            }
        }
        when {
            !open -> Unit
            listening || heard.isNotBlank() -> Text(
                heard.ifBlank { "Say your question. It is asked when you stop talking; Back stops listening." },
                style = TvType.Second,
                color = WmmColors.Text,
                modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            )
            focused -> HintBar(listOf(KeyHint(RemoteKey.Ok, "Ask. The picture pauses while you read."), KeyHint(RemoteKey.Back, "Back to the controls")))
        }
    }
}

/** The questions' icon: tinted gold while they are out of it. A tint, not a ring: on the TV a ring is only ever focus. */
@Composable
private fun SceneIconMark(open: Boolean) {
    Box(
        Modifier
            .size(64.dp)
            .clip(CircleShape)
            .background(if (open) WmmColors.Accent.copy(alpha = 0.16f) else TvPalette.ButtonFill)
            .border(2.dp, if (open) WmmColors.Accent.copy(alpha = 0.6f) else Color.White.copy(alpha = 0.2f), CircleShape)
            // Read as its name; the name is drawn beside it only while it is open.
            .clearAndSetSemantics { if (!open) contentDescription = SCENE_ROW_LABEL },
        contentAlignment = Alignment.Center,
    ) {
        Icon(WmmIcons.Ai, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.size(34.dp))
    }
}

/** What the answer panel calls: Resume, another question, trying again. */
internal interface SceneCalls {
    fun resume()
    fun ask(question: SceneQuestion)
    fun retry()
}

/**
 * The answer at the side, over the paused picture: the question as its
 * heading, then the scene, the frame small beside a sentence or two on what
 * is going on; each person, their story first and what picks them out in
 * the shot after it, smaller; and how it was made. Resume is first and
 * takes focus, with the next question beside it. While it waits there are
 * lines where the answer will be and what it is reading, Resume keeps
 * focus, and the hint says Back stops waiting and plays on. A failure says
 * why in place, with Try again. Long answers scroll with ▲ ▼ once focus
 * moves up off the buttons.
 */
@Composable
internal fun SceneAnswerPanel(state: SceneViewModel.State, resumeFocus: FocusRequester, calls: SceneCalls) {
    val asked = state.asked ?: return
    val a = state.answer
    TvSidePanel(sceneHeading(asked.question, asked.text), width = WidePanelWidth, dim = SceneDim) {
        val scroll = rememberScrollState()
        val scope = rememberCoroutineScope()
        Column(
            Modifier
                .weight(1f)
                .verticalScroll(scroll)
                // Reached with ▲ from the buttons only when there is more than fits; ▲ ▼ then move the words.
                .focusProperties { canFocus = scroll.maxValue > 0 }
                .onPreviewKeyEvent { e ->
                    if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                    val step = 240f
                    when {
                        e.key == Key.DirectionUp && scroll.value > 0 -> { scope.launch { scroll.animateScrollBy(-step) }; true }
                        e.key == Key.DirectionDown && scroll.value < scroll.maxValue -> { scope.launch { scroll.animateScrollBy(step) }; true }
                        else -> false
                    }
                }
                .focusable(),
            verticalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            when {
                state.waiting -> Waiting(asked, state.pictures)
                state.limit && a?.failure != null -> sceneLimit(a.failure!!, System.currentTimeMillis()).let { (t, b, own) -> Failure(t, "$b $own") }
                state.failed -> Failure(SCENE_FAILED_TITLE, sceneFailed(a?.failure, asked.positionMs, state.error))
                a != null -> Answer(a)
            }
        }
        Row(Modifier.fillMaxWidth().padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(20.dp), verticalAlignment = Alignment.CenterVertically) {
            TvButton("Resume", calls::resume, Modifier.focusRequester(resumeFocus), style = TvButtonStyle.Primary, icon = WmmIcons.Play, growFrom = TransformOrigin(0f, 0.5f))
            when {
                state.waiting -> {
                    Spacer(Modifier.weight(1f))
                    HintBar(listOf(KeyHint(RemoteKey.Back, SCENE_BACK_PLAYS_ON)))
                }
                state.failed && !state.limit -> TvButton("Try again", calls::retry)
                else -> sceneOtherQuestions(asked.question).firstOrNull()?.let { (q, words) -> TvButton(words, { calls.ask(q) }) }
            }
        }
    }
}

/** What Back does while an answer is awaited. */
internal const val SCENE_BACK_PLAYS_ON = "Stops waiting and plays on"

/** The lines where the answer will be: one group beside the frame, two under it. */
private val BesideFrameWait = listOf(1f, 0.92f, 0.64f)
private val UnderFrameWait = listOf(listOf(0.46f, 0.96f, 0.88f), listOf(0.4f, 0.94f, 0.58f))

private suspend fun androidx.compose.foundation.ScrollState.animateScrollBy(by: Float) {
    animateScrollTo((value + by.toInt()).coerceIn(0, maxValue))
}

/** While it waits: the frame to come, with lines beside it and under it, and what it is reading. */
@Composable
private fun Waiting(asked: SceneAsk, pictures: Boolean) {
    val motion = rememberAiWaitMotion()
    if (pictures) {
        Row(horizontalArrangement = Arrangement.spacedBy(24.dp)) {
            Frame(null, asked.positionMs)
            TvWaitLines(BesideFrameWait, motion, Modifier.weight(1f).padding(top = 8.dp))
        }
    } else {
        TvWaitLines(BesideFrameWait, motion)
    }
    UnderFrameWait.forEach { TvWaitLines(it, motion) }
    TvWaitDoing(sceneAsking(asked.positionMs, pictures), asked, motion)
}

@Composable
private fun Failure(title: String, body: String) {
    Column(Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Assertive }, verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(title, style = TvType.BodyStrong, color = WmmColors.Text)
        Text(body, style = TvType.Body, color = WmmColors.TextSoft)
    }
}

/**
 * The answer itself. The scene comes first: someone who asks who is in it
 * can see what the people look like, and wants to know why they are there.
 * The frame sits small beside its words, so the people and how it was made
 * fit on the screen at the TV's sizes.
 */
@Composable
private fun Answer(a: SceneAnswer) {
    val text = a.text.trim()
    when {
        a.frameUrl != null && text.isNotEmpty() -> Row(horizontalArrangement = Arrangement.spacedBy(24.dp)) {
            Frame(a, a.positionMs)
            Text(text, style = TvType.Body, color = WmmColors.Text, modifier = Modifier.weight(1f))
        }
        a.frameUrl != null -> Frame(a, a.positionMs)
        text.isNotEmpty() -> Text(text, style = TvType.Body, color = WmmColors.Text)
    }
    a.people.forEach { Person(it) }
    sceneLessToGoOn(a.madeFrom)?.let { (title, body) ->
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(WmmColors.Surface2).padding(16.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(title, style = TvType.Second.copy(fontWeight = FontWeight.SemiBold), color = WmmColors.Warn)
            Text(body, style = TvType.Caption, color = WmmColors.TextSoft)
        }
    }
    if (a.cast.isNotEmpty() && a.people.isEmpty()) {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(SCENE_IN_EPISODE.uppercase(), style = TvType.Group, color = TvPalette.Muted)
            Text(sceneCastLine(a.cast), style = TvType.Second, color = WmmColors.TextSoft)
        }
    }
    val also = a.people.flatMap { it.alsoIn }.distinctBy { it.kind to it.id }
    if (also.isNotEmpty()) {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(SCENE_ALSO_IN_LIBRARY.uppercase(), style = TvType.Group, color = TvPalette.Muted)
            Text(also.joinToString(" · ") { it.title }, style = TvType.Second, color = WmmColors.TextSoft)
        }
    }
    Row(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.semantics(mergeDescendants = true) { }) {
        Icon(WmmIcons.Ai, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.padding(top = 3.dp).size(24.dp))
        Text(
            buildAnnotatedString {
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = WmmColors.TextSoft)) { append(SCENE_MADE_BY) }
                append(" ")
                append(sceneMadeFrom(a))
            },
            style = TvType.Caption,
            color = TvPalette.Muted,
        )
    }
}

/**
 * The frame the answer is about, 300 wide, with a numbered mark on each
 * person it names and the moment in its corner; while the answer is
 * awaited ([a] null), a plain frame with the moment, where the picture
 * will be.
 */
@Composable
private fun Frame(a: SceneAnswer?, positionMs: Long) {
    val ratio = if ((a?.frameWidth ?: 0) > 0 && (a?.frameHeight ?: 0) > 0) a!!.frameWidth!!.toFloat() / a.frameHeight!! else 16f / 9f
    val shape = RoundedCornerShape(14.dp)
    BoxWithConstraints(
        Modifier.width(300.dp).aspectRatio(ratio).clip(shape).background(WmmColors.Surface3).border(2.dp, Color.White.copy(alpha = 0.14f), shape)
            .semantics { contentDescription = "The picture at ${formatClock(positionMs)}" },
    ) {
        a?.frameUrl?.let { Artwork(it, seed = "frame", contentDescription = null, modifier = Modifier.matchParentSize()) }
        val w = maxWidth
        val h = maxHeight
        a?.people?.forEach { p ->
            val box = p.box ?: return@forEach
            Box(
                Modifier.offset(x = w * box.x.toFloat(), y = h * box.y.toFloat()).size(w * box.width.toFloat(), h * box.height.toFloat())
                    .border(3.dp, WmmColors.Accent, RoundedCornerShape(8.dp)).clearAndSetSemantics { },
            ) { Badge(p.number, Modifier.padding(4.dp)) }
        }
        Text(
            formatClock(positionMs),
            style = TvType.Caption.copy(fontWeight = FontWeight.SemiBold),
            color = WmmColors.Text,
            modifier = Modifier.align(Alignment.BottomEnd).padding(10.dp).clip(RoundedCornerShape(8.dp))
                .background(WmmColors.Ground.copy(alpha = 0.86f)).padding(horizontal = 10.dp, vertical = 2.dp).clearAndSetSemantics { },
        )
    }
}

@Composable
private fun Badge(n: Int, modifier: Modifier = Modifier) {
    Box(modifier.size(36.dp).clip(CircleShape).background(WmmColors.Accent), contentAlignment = Alignment.Center) {
        Text("$n", style = TvType.Caption.copy(fontWeight = FontWeight.Bold), color = WmmColors.Ground)
    }
}

/**
 * A person: their number, who they are and who plays them; under it their
 * story, why they are in the scene now, in the main text's colour; and
 * last, smaller and grey, what picks them out in the shot and how the
 * answer knows them.
 */
@Composable
private fun Person(p: ScenePerson) {
    val story = scenePersonStory(p)
    Row(horizontalArrangement = Arrangement.spacedBy(16.dp), modifier = Modifier.semantics(mergeDescendants = true) { }) {
        Badge(p.number)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(
                buildAnnotatedString {
                    append(scenePersonName(p))
                    p.actor?.takeIf { it.isNotBlank() }?.let {
                        withStyle(SpanStyle(color = TvPalette.Muted, fontWeight = FontWeight.Normal, fontSize = TvType.Second.fontSize)) { append(" · $it") }
                    }
                },
                style = TvType.CardTitle,
                color = WmmColors.Text,
            )
            if (story != null) Text(story, style = TvType.Second, color = WmmColors.Text)
            Text(scenePersonHow(p), style = if (story != null) TvType.Caption else TvType.Second, color = TvPalette.Muted)
        }
    }
}

/**
 * Ask something else on a TV without speech for apps, or after the
 * microphone was refused: the words on the on-screen keyboard, and Ask
 * as its last key. Back closes it, back to the questions.
 */
@Composable
internal fun SceneTypePanel(field: TextFieldState, firstKey: FocusRequester, onAsk: () -> Unit) {
    TvSidePanel(SCENE_ASK_SOMETHING_ELSE, width = WidePanelWidth, dim = SceneDim, context = "About this moment. The picture stays paused until you ask.") {
        KeyboardField(field.text.toString(), placeholder = "Your question", active = field.text.isNotEmpty())
        OnScreenKeyboard(field = field, onDone = { if (field.text.isNotBlank()) onAsk() }, doneLabel = "Ask", firstKey = firstKey)
    }
    LaunchedEffect(Unit) {
        withFrameNanos { }
        runCatching { firstKey.requestFocus() }
    }
}

/** Under what is playing while the answer is open: where the picture paused. */
@Composable
internal fun PausedAt(words: String, modifier: Modifier = Modifier) {
    Text(words, style = TvType.Second, color = WmmColors.TextSoft, modifier = modifier.heightIn(min = 40.dp))
}
