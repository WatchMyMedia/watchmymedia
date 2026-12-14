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
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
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
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import media.watchmy.client.mobile.components.AiWaiting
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
import media.watchmy.client.model.sceneResume
import media.watchmy.client.presentation.player.SceneViewModel
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.Artwork
import media.watchmy.client.ui.components.WmmIcons
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.runtime.Stable
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.DpOffset
import media.watchmy.client.model.SCENE_ASK_ELSE

private val Chip = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 14.sp, color = Color.White)
private val Body = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 21.sp, color = WmmColors.TextSoft)
private val Heading = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 18.sp, lineHeight = 24.sp, color = WmmColors.Text)

/** What the icon of questions about this moment calls. */
internal class SceneIconCalls(
    /** One of the three, or a question of one's own with its words. */
    val onAsk: (SceneQuestion, String?) -> Unit,
    /** The field for a question of one's own opened (true), or its × closed it. */
    val onTyping: (Boolean) -> Unit,
    /** A tap on the icon while the questions are out beside it: they fold back into it. */
    val onFold: () -> Unit,
    /** The icon's menu opened (true) or closed. */
    val onMenu: (Boolean) -> Unit,
    /** A touch on the questions while they are out: they stay out a while longer. */
    val onTouched: () -> Unit,
)

/** The icon's dark disc, and the strip the questions come out on. */
private val IconGround = Color(0xFF0F0F10)
private val MenuGround = Color(0xFF202024)
private val MenuRule = Color(0xFF3A3A3F)
private val MenuHead = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 12.sp, color = Color(0xFFA3A3A3))
private val MenuItem = TextStyle(fontFamily = Inter, fontSize = 15.sp, color = WmmColors.Text)

/**
 * The questions about this moment, folded into one icon at the top of the
 * player, under Back: the gold sparkle, named Ask about this moment (on a
 * long press, or while a mouse rests on it). The screen pulls the questions
 * out beside it with the tap that shows the controls ([SceneIconState.Out]):
 * the three, then Ask something else…, which becomes a field to type one.
 * Folded, a tap on the icon opens its menu of the same four; open, a tap
 * folds them. Asking goes to [SceneIconCalls.onAsk], which keeps the picture
 * paused for the answer.
 */
@Composable
internal fun SceneIcon(state: SceneIconState, calls: SceneIconCalls, modifier: Modifier = Modifier) {
    val out = state == SceneIconState.Out
    val touched by rememberUpdatedState(calls.onTouched)
    Row(
        modifier
            .then(if (out) Modifier.clip(CircleShape).background(IconGround.copy(alpha = 0.42f)).padding(end = 4.dp) else Modifier)
            // Any touch on them while they are out, a scroll along them included, keeps them out.
            .pointerInput(Unit) {
                awaitPointerEventScope {
                    while (true) {
                        awaitPointerEvent(PointerEventPass.Initial)
                        touched()
                    }
                }
            },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box {
            SceneIconButton(open = state != SceneIconState.Folded) {
                when (state) {
                    SceneIconState.Folded -> calls.onMenu(true)
                    SceneIconState.Out -> calls.onFold()
                    SceneIconState.Menu -> calls.onMenu(false)
                    SceneIconState.Typing -> calls.onTyping(false)
                }
            }
            SceneMenu(open = state == SceneIconState.Menu, calls)
        }
        when (state) {
            SceneIconState.Out -> {
                val scroll = rememberScrollState()
                Row(
                    Modifier.weight(1f, fill = false).fadeAtEnd { scroll.canScrollForward }.horizontalScroll(scroll),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    SCENE_QUESTIONS.forEach { (q, words) -> QuestionChip(words, onClick = { calls.onAsk(q, null) }) }
                    QuestionChip(SCENE_ASK_ELSE, onClick = { calls.onTyping(true) })
                }
            }
            // Asking keeps the picture paused for the answer; only × lets it play on.
            SceneIconState.Typing -> OwnQuestion(onAsk = { text -> calls.onAsk(SceneQuestion.Own, text) }, onClose = { calls.onTyping(false) }, Modifier.weight(1f, fill = false))
            else -> Unit
        }
    }
}

/** The sparkle on its 48 dp disc: gold-ringed while the questions are out of it. */
@Composable
private fun SceneIconButton(open: Boolean, onClick: () -> Unit) {
    WithName(SCENE_ROW_LABEL) {
        Box(
            Modifier.size(48.dp).clip(CircleShape)
                .background(if (open) WmmColors.Accent.copy(alpha = 0.16f) else IconGround.copy(alpha = 0.55f))
                .border(if (open) 1.5.dp else 1.dp, if (open) WmmColors.Accent else Color.White.copy(alpha = 0.28f), CircleShape)
                .clickable(role = Role.Button, onClickLabel = if (open) "Fold the questions" else "Show the questions", onClick = onClick)
                .semantics { stateDescription = if (open) "Expanded" else "Collapsed" },
            contentAlignment = Alignment.Center,
        ) {
            Icon(WmmIcons.Ai, contentDescription = SCENE_ROW_LABEL, tint = WmmColors.Accent, modifier = Modifier.size(24.dp))
        }
    }
}

/** Material's menu under the folded icon: its name, the three questions, and Ask something else… under a rule. */
@Composable
private fun SceneMenu(open: Boolean, calls: SceneIconCalls) {
    DropdownMenu(
        expanded = open,
        onDismissRequest = { calls.onMenu(false) },
        offset = DpOffset(0.dp, 4.dp),
        shape = RoundedCornerShape(4.dp),
        containerColor = MenuGround,
        modifier = Modifier.widthIn(min = 112.dp, max = 280.dp).width(232.dp),
    ) {
        Row(
            Modifier.height(36.dp).padding(horizontal = 12.dp).clearAndSetSemantics {},
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(WmmIcons.Ai, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.size(16.dp))
            Text(SCENE_ROW_LABEL, style = MenuHead, maxLines = 1)
        }
        SCENE_QUESTIONS.forEach { (q, words) ->
            DropdownMenuItem(text = { Text(words, style = MenuItem, maxLines = 1) }, onClick = {
                calls.onMenu(false)
                calls.onAsk(q, null)
            })
        }
        HorizontalDivider(color = MenuRule)
        DropdownMenuItem(text = { Text(SCENE_ASK_ELSE, style = MenuItem, maxLines = 1) }, onClick = {
            calls.onMenu(false)
            calls.onTyping(true)
        })
    }
}

/** Fades the last 96 dp to nothing while [more] says there is more to scroll to. */
private fun Modifier.fadeAtEnd(more: () -> Boolean): Modifier =
    graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen }.drawWithContent {
        drawContent()
        if (more()) {
            drawRect(
                Brush.horizontalGradient(listOf(Color.Black, Color.Transparent), startX = size.width - 96.dp.toPx(), endX = size.width),
                blendMode = BlendMode.DstIn,
            )
        }
    }

/**
 * Where the questions sit within the controls around them, so that a press
 * on them can be told from a press on another control, which folds them.
 */
@Stable
internal class QuestionsArea {
    internal var around: LayoutCoordinates? = null
    internal var rect: Rect = Rect.Zero
}

/** On the controls around the questions: [onElsewhere] at each press that starts outside them. */
internal fun Modifier.pressesAround(area: QuestionsArea, onElsewhere: () -> Unit): Modifier =
    onPlaced { area.around = it }.pointerInput(area) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
            if (!area.rect.contains(down.position)) onElsewhere()
        }
    }

/** On the questions: where they are within the controls that [pressesAround] watches. */
internal fun Modifier.questionsIn(area: QuestionsArea): Modifier = onGloballyPositioned { placed ->
    val around = area.around
    area.rect = if (around != null && around.isAttached && placed.isAttached) around.localBoundingBoxOf(placed) else Rect.Zero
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

/** How the answer is laid out: down one column, in two side by side (a phone held sideways), or in the tablet's panel. */
private enum class SceneLayout { Column, Beside, Side }

/** The lines where an answer will be: two groups beside the frame on a phone, three under it at the side. */
private val SheetWait = listOf(listOf(0.96f, 0.88f, 0.6f), listOf(0.42f, 0.94f, 0.7f))
private val SideWait = listOf(listOf(1f, 0.94f, 0.62f), listOf(0.44f, 0.96f, 0.72f), listOf(0.4f, 0.9f, 0.56f))

/** The frame is drawn while a picture may come, and kept only when one did. */
private fun SceneViewModel.State.frameShown(): Boolean = answer?.let { it.frameUrl != null } ?: (waiting && pictures)

/**
 * The answer on a phone: it rises from the bottom over the paused picture,
 * Resume at its foot ready. Held sideways, the frame and how the answer was
 * made sit at the sheet's left and the answer beside them, so the scene's
 * words are in sight without scrolling past the picture.
 */
@Composable
internal fun SceneSheet(state: SceneViewModel.State, actions: SceneActions, modifier: Modifier = Modifier) {
    val asked = state.asked ?: return
    // Above the keyboard while a question of one's own is typed: the window doesn't make room for it by itself.
    BoxWithConstraints(modifier.imePadding()) {
        val beside = maxWidth >= 600.dp && maxWidth > maxHeight
        val size = if (beside) Modifier.fillMaxWidth().height(maxHeight * 0.86f) else Modifier.widthIn(max = 720.dp).fillMaxWidth().heightIn(max = maxHeight * 0.9f)
        Column(
            Modifier.align(Alignment.BottomCenter).then(size)
                .clip(RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp)).background(WmmColors.Surface2)
                .semantics { paneTitle = sceneHeading(asked.question, asked.text) },
        ) {
            Box(Modifier.fillMaxWidth().padding(top = 8.dp), contentAlignment = Alignment.Center) {
                Box(Modifier.size(width = 36.dp, height = 4.dp).clip(CircleShape).background(WmmColors.Line2))
            }
            val a = state.answer
            val frame = state.frameShown()
            if (beside && frame) {
                Row(Modifier.weight(1f).padding(start = 20.dp, end = 20.dp, top = 10.dp), horizontalArrangement = Arrangement.spacedBy(18.dp)) {
                    Column(Modifier.width(236.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Frame(a, a?.positionMs ?: asked.positionMs)
                        if (a != null && !state.failed) MadeBy(a)
                    }
                    Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(if (state.waiting) 14.dp else 8.dp)) {
                        SceneBody(state, SceneLayout.Beside)
                    }
                }
            } else {
                Column(
                    Modifier.weight(1f, fill = !beside).verticalScroll(rememberScrollState()).padding(horizontal = 20.dp, vertical = 12.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    if (frame) Frame(a, a?.positionMs ?: asked.positionMs)
                    SceneBody(state, SceneLayout.Column)
                }
            }
            SceneButtons(state, actions, side = false, Modifier.padding(start = 20.dp, end = 20.dp, bottom = 16.dp, top = 10.dp))
        }
    }
}

/** The answer on a tablet: a panel at the side of the paused picture, with the other questions and Resume. */
@Composable
internal fun SceneSide(state: SceneViewModel.State, actions: SceneActions, modifier: Modifier = Modifier) {
    val asked = state.asked ?: return
    val a = state.answer
    Column(modifier.width(452.dp).fillMaxHeight().background(WmmColors.Surface2).imePadding().semantics { paneTitle = sceneHeading(asked.question, asked.text) }) {
        Row(Modifier.fillMaxWidth().padding(start = 20.dp, end = 4.dp, top = 12.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(sceneHeading(asked.question, asked.text), style = Heading, modifier = Modifier.weight(1f).semantics { heading() })
            WithName("Close") { IconButton(onClick = actions.onClose) { Icon(WmmIcons.Close, contentDescription = "Close", tint = WmmColors.TextSoft) } }
        }
        Column(
            Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(horizontal = 20.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(if (state.waiting) 16.dp else 14.dp),
        ) {
            if (state.frameShown()) Frame(a, a?.positionMs ?: asked.positionMs)
            SceneBody(state, SceneLayout.Side)
        }
        // Under a rule at the foot: how it was made, the other questions, and Resume.
        Column(
            Modifier.fillMaxWidth().padding(horizontal = 20.dp).drawBehind { drawLine(WmmColors.Line2, Offset.Zero, Offset(size.width, 0f), 1.dp.toPx()) }
                .padding(top = 14.dp, bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (a != null && !state.failed && !state.waiting) MadeBy(a)
            SceneButtons(state, actions, side = true)
        }
    }
}

/**
 * The answer's words: waiting, why there is none, or the answer, led by
 * the scene and then each person's story, with what picks them out after
 * it. The frame and its made-by line are drawn by the layout around it.
 */
@Composable
private fun SceneBody(state: SceneViewModel.State, layout: SceneLayout) {
    val asked = state.asked ?: return
    val a = state.answer
    val heading = sceneHeading(asked.question, asked.text)
    // The tablet's panel has the question in its header.
    if (layout != SceneLayout.Side) Text(heading, style = Heading, modifier = Modifier.semantics { heading() })
    when {
        state.waiting -> AiWaiting(
            sceneAsking(asked.positionMs, state.pictures),
            if (layout == SceneLayout.Side) SideWait else SheetWait,
            key = asked,
            gap = if (layout == SceneLayout.Side) 16.dp else 14.dp,
        )
        state.limit && a?.failure != null -> {
            val (title, body, own) = sceneLimit(a.failure!!, System.currentTimeMillis())
            Failure(title, "$body $own")
        }
        state.failed -> Failure(SCENE_FAILED_TITLE, sceneFailed(a?.failure, asked.positionMs, state.error))
        a != null -> {
            Answer(a)
            // Down one column, and beside no frame, how it was made comes last.
            if (layout == SceneLayout.Column || (layout == SceneLayout.Beside && !state.frameShown())) MadeBy(a)
        }
    }
}

@Composable
private fun Failure(title: String, body: String) {
    Column(Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Assertive }, verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(title, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, color = WmmColors.Text))
        Text(body, style = Body)
    }
}

/** "Made by AI from this picture, the subtitles up to 23:40 and the cast…", beside the spark. */
@Composable
private fun MadeBy(a: SceneAnswer) {
    Row(horizontalArrangement = Arrangement.spacedBy(7.dp), modifier = Modifier.semantics(mergeDescendants = true) { }) {
        Icon(WmmIcons.Ai, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.padding(top = 2.dp).size(14.dp))
        Text(
            buildAnnotatedString {
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = WmmColors.TextSoft)) { append(SCENE_MADE_BY) }
                append(" ")
                append(sceneMadeFrom(a))
            },
            style = TextStyle(fontFamily = Inter, fontSize = 12.5.sp, lineHeight = 18.sp, color = WmmColors.TextMuted),
        )
    }
}

/**
 * The answer itself: the scene first, a sentence or two on what is going on
 * and why these people are in it; then each person, their story before what
 * picks them out in the shot; then what the answer had less of, the cast
 * and where else the actors are.
 */
@Composable
private fun Answer(a: SceneAnswer) {
    if (a.text.isNotBlank()) Text(a.text.trim(), style = TextStyle(fontFamily = Inter, fontSize = 14.sp, lineHeight = 21.sp, color = WmmColors.Text))
    a.people.forEach { Person(it) }
    sceneLessToGoOn(a.madeFrom)?.let { (title, body) ->
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(WmmColors.Surface).padding(10.dp)) {
            Text(title, style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 13.sp, color = WmmColors.Warn))
            Text(body, style = Body.copy(fontSize = 13.sp, lineHeight = 18.sp))
        }
    }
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
}

/**
 * The frame the answer is about, with a numbered mark on each person it
 * names and the moment in its corner. While the answer is awaited it is a
 * plain frame with the moment, where the picture will be.
 */
@Composable
private fun Frame(a: SceneAnswer?, positionMs: Long) {
    val ratio = if ((a?.frameWidth ?: 0) > 0 && (a?.frameHeight ?: 0) > 0) a!!.frameWidth!!.toFloat() / a.frameHeight!! else 16f / 9f
    val shape = RoundedCornerShape(10.dp)
    BoxWithConstraints(
        Modifier.fillMaxWidth().aspectRatio(ratio).clip(shape).background(WmmColors.Surface3).border(1.dp, Color.White.copy(alpha = 0.14f), shape)
            .semantics { contentDescription = "The picture at ${formatClock(positionMs)}" },
    ) {
        a?.frameUrl?.let { Artwork(it, seed = "frame", contentDescription = null, modifier = Modifier.matchParentSize()) }
        val w = maxWidth
        val h = maxHeight
        a?.people?.forEach { p ->
            val box = p.box ?: return@forEach
            Box(
                Modifier.offset(x = w * box.x.toFloat(), y = h * box.y.toFloat()).size(w * box.width.toFloat(), h * box.height.toFloat())
                    .border(2.dp, WmmColors.Accent, RoundedCornerShape(4.dp)).clearAndSetSemantics { },
            ) { Badge(p.number, 18.dp, Modifier.padding(4.dp)) }
        }
        Text(
            formatClock(positionMs),
            style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 12.sp, color = WmmColors.Text),
            modifier = Modifier.align(Alignment.BottomEnd).padding(6.dp).clip(RoundedCornerShape(5.dp))
                .background(WmmColors.Ground.copy(alpha = 0.86f)).padding(horizontal = 7.dp, vertical = 1.dp).clearAndSetSemantics { },
        )
    }
}

@Composable
private fun Badge(n: Int, size: Dp, modifier: Modifier = Modifier) {
    Box(modifier.size(size).clip(CircleShape).background(WmmColors.Accent), contentAlignment = Alignment.Center) {
        Text("$n", style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 11.sp, color = WmmColors.Ground))
    }
}

/**
 * A person in the answer: their number, who they are and who plays them;
 * under it their story, why they are in the scene now, in the main text's
 * colour; and last, smaller and grey, what picks them out in the shot and
 * how the answer knows them.
 */
@Composable
private fun Person(p: ScenePerson) {
    val story = scenePersonStory(p)
    Row(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.semantics(mergeDescendants = true) { }) {
        Badge(p.number, 20.dp, Modifier.padding(top = 1.dp))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                buildAnnotatedString {
                    append(scenePersonName(p))
                    p.actor?.takeIf { it.isNotBlank() }?.let { withStyle(SpanStyle(color = WmmColors.TextMuted, fontWeight = FontWeight.Normal, fontSize = 13.sp)) { append(" · $it") } }
                },
                style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, color = WmmColors.Text),
            )
            if (story != null) Text(story, style = TextStyle(fontFamily = Inter, fontSize = 13.5.sp, lineHeight = 19.5.sp, color = WmmColors.Text))
            Text(
                scenePersonHow(p),
                style = TextStyle(fontFamily = Inter, fontSize = if (story != null) 12.5.sp else 13.5.sp, lineHeight = if (story != null) 18.sp else 19.5.sp, color = WmmColors.TextMuted),
            )
        }
    }
}

/**
 * Resume at the moment asked about, first; then the other questions and
 * Ask…, or Try again when there was no answer. On the phone Resume leads the
 * row; at the side the questions come first and Resume is last. While the
 * answer is awaited Resume is all there is, in reach the whole time.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SceneButtons(state: SceneViewModel.State, actions: SceneActions, side: Boolean, modifier: Modifier = Modifier) {
    val asked = state.asked ?: return
    var typing by remember(asked) { mutableStateOf(false) }
    Column(modifier, verticalArrangement = Arrangement.spacedBy(10.dp)) {
        if (typing) {
            OwnQuestion(onAsk = { actions.onAsk(SceneQuestion.Own, it) }, onClose = { typing = false })
        } else if (!side || !state.waiting) {
            val others = sceneOtherQuestions(asked.question)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (!side) FilledButton(sceneResume(asked.positionMs), actions.onResume, icon = WmmIcons.Play)
                if (!state.waiting) {
                    if (state.failed) TonalButton("Try again", actions.onRetry, compact = side)
                    if (!state.limit) {
                        others.forEach { (q, words) -> TonalButton(words, { actions.onAsk(q, null) }, compact = true) }
                        TonalButton(SCENE_TYPE, { typing = true }, compact = true)
                    }
                }
            }
        }
        if (side) FilledButton(sceneResume(asked.positionMs), actions.onResume, Modifier.fillMaxWidth(), icon = WmmIcons.Play)
    }
}
