package media.watchmy.client.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import media.watchmy.client.model.ScoresLine

/**
 * Review scores in a line ([media.watchmy.client.model.scoresLine]): each
 * label in [style]'s colour and its number in [numberColor] at semibold,
 * and a dot in [style]'s colour after every score but the last, [gap] either
 * side of it. A score never splits: the line wraps between scores, so a
 * wrapped line ends on a dot. TalkBack reads the line as one, each source by
 * its full name. Words, never a control: on a TV it takes no focus.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ReviewScores(line: ScoresLine, style: TextStyle, numberColor: Color, gap: Dp, modifier: Modifier = Modifier) {
    FlowRow(
        modifier.clearAndSetSemantics { contentDescription = line.spoken },
        horizontalArrangement = Arrangement.spacedBy(gap),
        itemVerticalAlignment = Alignment.CenterVertically,
    ) {
        line.scores.forEach { score ->
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(scoreText(score, numberColor), style = style, maxLines = 1, softWrap = false)
                if (score.dot) Text("·", style = style, maxLines = 1, softWrap = false, modifier = Modifier.padding(start = gap))
            }
        }
    }
}

/** "RT 92%": the label and the number in [numberColor] at semibold, no-break spaces between their words. */
fun scoreText(score: ScoresLine.Score, numberColor: Color): AnnotatedString = buildAnnotatedString {
    append(score.label.replace(' ', NBSP))
    append(NBSP)
    withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = numberColor)) { append(score.display) }
}

private const val NBSP = ' '
