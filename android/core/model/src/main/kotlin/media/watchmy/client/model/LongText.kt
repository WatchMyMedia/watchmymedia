package media.watchmy.client.model

import kotlin.math.roundToInt

// Words that run past their room in a panel or sheet: an AI answer, a
// recap, a file's details, a programme's description. The body scrolls,
// its edges fade while there is more beyond them, and on a TV the remote
// reads on with Up and Down. The arithmetic is here, apart from drawing,
// so every panel on the phone, the tablet and the TV agrees.

/** The TV's hint while a panel's words run past its room and focus is on its buttons. */
const val READ_MORE = "Read more"

/** How much of the body's visible height one press moves it: most of a page, so a few lines stay in view. */
const val READ_STEP = 0.6f

/** Which edges of a scrolling body fade: the top while there is more above it, the bottom while there is more below. */
data class FadeEdges(val top: Boolean, val bottom: Boolean) {
    companion object {
        val None = FadeEdges(top = false, bottom = false)
    }
}

/**
 * The edges to fade for a body scrolled to [offset] of [max], the most it
 * scrolls (0 when everything fits, and then nothing fades).
 */
fun fadeEdges(offset: Int, max: Int): FadeEdges = if (max <= 0) FadeEdges.None else FadeEdges(top = offset > 0, bottom = offset < max)

/** What Up or Down does to a body being read with a remote. */
sealed interface ReadMove {
    /** The words move to this offset. */
    data class To(val offset: Int) : ReadMove

    /** Up at the top: on to whatever can take focus above, if anything. */
    data object LeaveUp : ReadMove

    /** Down at the end: back to the button focus came from. */
    data object LeaveDown : ReadMove
}

/**
 * Where Up ([down] false) or Down takes a body scrolled to [offset] of
 * [max], [visible] high: by [READ_STEP] of what is visible, stopping at
 * either end, and out of the body once it is already there.
 */
fun readMove(down: Boolean, offset: Int, max: Int, visible: Int): ReadMove {
    val step = (visible * READ_STEP).roundToInt().coerceAtLeast(1)
    val at = offset.coerceIn(0, max.coerceAtLeast(0))
    return when {
        down && at >= max -> ReadMove.LeaveDown
        down -> ReadMove.To((at + step).coerceAtMost(max))
        at <= 0 -> ReadMove.LeaveUp
        else -> ReadMove.To((at - step).coerceAtLeast(0))
    }
}
