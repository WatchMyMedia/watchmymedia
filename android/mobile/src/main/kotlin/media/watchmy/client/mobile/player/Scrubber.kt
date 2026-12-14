package media.watchmy.client.mobile.player

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import media.watchmy.client.model.Chapter
import media.watchmy.client.model.chapterDescription
import media.watchmy.client.model.endOf
import media.watchmy.client.model.indexAt
import media.watchmy.client.model.markStarts
import media.watchmy.client.ui.components.ChapterName
import media.watchmy.client.ui.components.ChapterNameStyle
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.graphics.Path
import media.watchmy.client.model.PlaybackProgress
import media.watchmy.client.model.ScrubberBand
import media.watchmy.client.model.Segment
import media.watchmy.client.model.Trickplay
import media.watchmy.client.model.formatClock
import media.watchmy.client.model.fractionOf
import media.watchmy.client.model.scrubberBands
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.PrefetchSeekThumbnails
import media.watchmy.client.ui.components.ScrubberLayout
import media.watchmy.client.ui.components.SeekThumbnail
import media.watchmy.client.ui.components.SeekThumbnailStyle
import kotlin.math.abs

/**
 * The elapsed time, the scrubber and the time left. Dragging the scrubber
 * previews the position in the elapsed time, and with [trickplay] in a seek
 * thumbnail above the thumb, and seeks on release; a tap seeks at once. A
 * file's [chapters] are marks on the track; while dragging, the chapter under
 * the thumb stands out and its name, when it has one, shows over the
 * thumbnail. [onScrubbing] reports drags so the controls
 * stay up. While the drag is held, [onScrub] hears each position, so the
 * picture can follow where the player can seek quickly; a drag that ends
 * without a release (cancelled, or the row gone with it held) calls
 * [onScrubCancel]. It reads [progress] itself, so the position's ticks
 * recompose only this row.
 */
@Composable
internal fun ScrubberRow(
    progress: () -> PlaybackProgress,
    segments: List<Segment>,
    onSeek: (Long) -> Unit,
    onScrubbing: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    trickplay: Trickplay? = null,
    chapters: List<Chapter> = emptyList(),
    onScrub: (Long) -> Unit = {},
    onScrubCancel: () -> Unit = {},
) {
    val (positionMs, durationMs, bufferedMs) = progress()
    var dragMs by remember { mutableStateOf<Long?>(null) }
    // After a seek, hold the target until the player's position catches up so the thumb does not jump back.
    var heldMs by remember { mutableStateOf<Long?>(null) }
    LaunchedEffect(heldMs) {
        if (heldMs != null) {
            delay(1_000)
            heldMs = null
        }
    }
    trickplay?.let { PrefetchSeekThumbnails(it) { progress().positionMs } }
    // Gone with the scrubber held (the screen left mid-drag): as a cancelled drag.
    val holding by rememberUpdatedState(dragMs != null)
    val cancel by rememberUpdatedState(onScrubCancel)
    DisposableEffect(Unit) { onDispose { if (holding) cancel() } }
    val shownMs = dragMs ?: heldMs?.takeIf { abs(it - positionMs) >= 1_500 } ?: positionMs
    val seek: (Long) -> Unit = {
        heldMs = it
        onSeek(it)
    }
    val tablet = LocalConfiguration.current.smallestScreenWidthDp >= 600
    val nameStyle = if (tablet) ChapterNameStyle.Tablet else ChapterNameStyle.Phone
    // The name changes only when the drag crosses into another chapter.
    val chapterName = dragMs?.let { chapters.getOrNull(chapters.indexAt(it))?.name }
    ScrubberLayout(
        fraction = { fractionOf(dragMs ?: 0, durationMs) },
        gap = 12.dp,
        previewLift = if (tablet) 20.dp else 18.dp,
        elapsed = { Text(formatClock(shownMs), style = PlayerType.Time, modifier = Modifier.widthIn(min = 44.dp)) },
        track = {
            Scrubber(
                shownMs = shownMs,
                durationMs = durationMs,
                bufferedEndMs = positionMs + bufferedMs,
                segments = segments,
                chapters = chapters,
                tablet = tablet,
                dragging = dragMs != null,
                onDrag = {
                    if ((dragMs == null) != (it == null)) onScrubbing(it != null)
                    dragMs = it
                    if (it != null) onScrub(it)
                },
                onSeek = seek,
                onCancel = onScrubCancel,
                modifier = Modifier.height(32.dp),
            )
        },
        remaining = { Text(remainingLabel(shownMs, durationMs), style = PlayerType.Time, textAlign = TextAlign.End, modifier = Modifier.widthIn(min = 52.dp)) },
        modifier = modifier,
        preview = if (trickplay != null && dragMs != null) {
            { SeekThumbnail(trickplay, { dragMs ?: 0 }, if (tablet) SeekThumbnailStyle.Tablet else SeekThumbnailStyle.Phone) }
        } else {
            null
        },
        label = chapterName?.let { name -> { ChapterName(name, nameStyle) } },
        labelGap = nameStyle.gap,
    )
}

@Composable
private fun Scrubber(
    shownMs: Long,
    durationMs: Long,
    bufferedEndMs: Long,
    segments: List<Segment>,
    chapters: List<Chapter>,
    tablet: Boolean,
    dragging: Boolean,
    onDrag: (Long?) -> Unit,
    onSeek: (Long) -> Unit,
    onCancel: () -> Unit,
    modifier: Modifier,
) {
    val bands = remember(segments, durationMs) { scrubberBands(segments, durationMs) }
    val marks = remember(chapters, durationMs) { chapters.markStarts().map { fractionOf(it, durationMs) } }
    val currentDrag by rememberUpdatedState(onDrag)
    val currentSeek by rememberUpdatedState(onSeek)
    val currentCancel by rememberUpdatedState(onCancel)
    val currentSegments by rememberUpdatedState(segments)
    var lastDragMs by remember { mutableLongStateOf(0L) }
    // A tick as the drag takes hold, and a lighter one at each edge of an intro or credits band.
    val haptics = LocalHapticFeedback.current
    Canvas(
        modifier
            .semantics {
                contentDescription = "Seek"
                stateDescription = "${formatClock(shownMs)} of ${formatClock(durationMs)}${chapterDescription(chapters, shownMs)}"
                progressBarRangeInfo = ProgressBarRangeInfo(fractionOf(shownMs, durationMs), 0f..1f)
                setProgress { v ->
                    currentSeek((v * durationMs).toLong())
                    true
                }
            }
            .pointerInput(durationMs) {
                detectTapGestures(onTap = { currentSeek(positionAt(it.x, size.width.toFloat(), durationMs)) })
            }
            .pointerInput(durationMs) {
                detectHorizontalDragGestures(
                    onDragStart = {
                        haptics.performHapticFeedback(HapticFeedbackType.GestureThresholdActivate)
                        lastDragMs = positionAt(it.x, size.width.toFloat(), durationMs)
                        currentDrag(lastDragMs)
                    },
                    onHorizontalDrag = { change, _ ->
                        change.consume()
                        val next = positionAt(change.position.x, size.width.toFloat(), durationMs)
                        if (crossesSegmentEdge(currentSegments, lastDragMs, next)) haptics.performHapticFeedback(HapticFeedbackType.SegmentTick)
                        lastDragMs = next
                        currentDrag(lastDragMs)
                    },
                    onDragEnd = {
                        currentDrag(null)
                        currentSeek(lastDragMs)
                    },
                    onDragCancel = {
                        currentDrag(null)
                        currentCancel()
                    },
                )
            },
    ) {
        val cy = size.height / 2
        val track = 4.dp.toPx()
        val round = CornerRadius(2.dp.toPx())
        fun bar(fraction: Float, color: Color) {
            if (fraction > 0f) drawRoundRect(color, Offset(0f, cy - track / 2), Size(size.width * fraction, track), round)
        }
        bar(1f, PlayerColors.Track)
        bar(fractionOf(bufferedEndMs, durationMs), PlayerColors.Buffer)
        val played = fractionOf(shownMs, durationMs)
        bar(played, WmmColors.Accent)
        // While dragging, the chapter under the thumb stands out, gold as far as the thumb.
        val raised = track + 4.dp.toPx()
        if (dragging) {
            val i = chapters.indexAt(shownMs)
            if (i >= 0) {
                val from = fractionOf(chapters[i].startMs, durationMs)
                val to = fractionOf(chapters.endOf(i, durationMs), durationMs)
                drawChapter(from, to, played, raised, cy, tablet)
            }
        }
        for (band in bands) drawBand(band, cy)
        for (mark in marks) drawRect(PlayerColors.ChapterMark, Offset(size.width * mark - 1.5.dp.toPx(), cy - raised / 2), Size(3.dp.toPx(), raised))
        val x = size.width * played
        val radius = (if (dragging) 10.dp else 8.dp).toPx()
        drawCircle(PlayerColors.ThumbHalo, radius + 3.dp.toPx(), Offset(x, cy))
        drawCircle(WmmColors.Accent, radius, Offset(x, cy))
    }
}

/** The chapter being dragged through, [from] to [to] of the track, [height] tall: pale, and gold up to [played]. */
private fun DrawScope.drawChapter(from: Float, to: Float, played: Float, height: Float, cy: Float, tablet: Boolean) {
    val round = CornerRadius((if (tablet) 3 else 2).dp.toPx())
    val top = cy - height / 2
    val left = size.width * from
    drawRoundRect(Color.White.copy(alpha = if (tablet) 0.40f else 0.34f), Offset(left, top), Size(size.width * (to - from), height), round)
    val gold = size.width * (played.coerceIn(from, to) - from)
    if (gold > 0f) {
        val path = Path().apply {
            addRoundRect(RoundRect(Rect(Offset(left, top), Size(gold, height)), topLeft = round, bottomLeft = round))
        }
        drawPath(path, WmmColors.Accent)
    }
}

/** A segment's band: 12 dp tall over the 4 dp track, at least 4 dp wide so a short recap still shows. */
private fun DrawScope.drawBand(band: ScrubberBand, cy: Float) {
    val h = 12.dp.toPx()
    val line = 1.dp.toPx()
    val left = size.width * band.start
    val width = (size.width * (band.end - band.start)).coerceAtLeast(4.dp.toPx())
    val (fill, edge) = if (band.opening) PlayerColors.OpeningFill to PlayerColors.OpeningLine else PlayerColors.ClosingFill to PlayerColors.ClosingLine
    val round = CornerRadius(2.dp.toPx())
    drawRoundRect(fill, Offset(left, cy - h / 2), Size(width, h), round)
    drawRoundRect(edge, Offset(left + line / 2, cy - h / 2 + line / 2), Size(width - line, h - line), round, style = Stroke(line))
}

/** The small progress line beside the Next Episode card: elapsed, a 220 dp bar, and the length. */
@Composable
internal fun MiniProgress(progress: () -> PlaybackProgress, modifier: Modifier = Modifier) {
    val (positionMs, durationMs) = progress()
    Row(modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Text(formatClock(positionMs), style = PlayerType.MiniTime)
        Box(Modifier.size(220.dp, 4.dp).background(Color.White.copy(alpha = 0.18f), RoundedCornerShape(2.dp))) {
            Box(Modifier.fillMaxHeight().fillMaxWidth(fractionOf(positionMs, durationMs)).background(WmmColors.Accent, RoundedCornerShape(2.dp)))
        }
        Text(formatClock(durationMs), style = PlayerType.MiniTime)
    }
}

/** Whether a drag from [fromMs] to [toMs] passes the start or end of one of [segments]: where the scrubber ticks. */
internal fun crossesSegmentEdge(segments: List<Segment>, fromMs: Long, toMs: Long): Boolean {
    if (fromMs == toMs) return false
    // Past [fromMs] and up to [toMs], either way: an edge the drag sits on isn't crossed again.
    val passed = if (toMs > fromMs) (fromMs + 1)..toMs else toMs until fromMs
    return segments.any { s -> listOfNotNull(s.startMs, s.endMs).any { it in passed } }
}
