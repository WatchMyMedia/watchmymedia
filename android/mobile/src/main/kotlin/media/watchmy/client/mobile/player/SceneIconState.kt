package media.watchmy.client.mobile.player

/** Where the questions about this moment are: folded into their icon, out beside it, in its menu, or the field for one's own. */
internal enum class SceneIconState { Folded, Out, Menu, Typing }

/**
 * The questions about this moment, beside the file player's controls. They
 * come out beside their icon whenever the controls appear, so the tap that
 * shows the controls is the only one before a question; and they fold back
 * into it [FOLD_AFTER_MS] after they came out or were last touched, at a
 * press on another control, or as the controls hide. Folded, a tap on the
 * icon opens its menu. An answer put away shows the controls with them
 * folded: the person has just asked.
 */
internal data class SceneIcon(
    val state: SceneIconState = SceneIconState.Folded,
    val touchedMs: Long = 0,
    /** Whether the controls they sit in are up. */
    val shown: Boolean = false,
    /** The next time the controls appear, the questions stay folded (an answer was put away under them). */
    val foldOnShow: Boolean = false,
) {
    /** The controls appeared: out, unless an answer was just put away. */
    fun controlsShown(nowMs: Long) =
        if (foldOnShow) SceneIcon(SceneIconState.Folded, shown = true) else SceneIcon(SceneIconState.Out, nowMs, shown = true)

    /** The controls went: folded, the menu with them. A field being typed in keeps the controls up, so it stays. */
    fun controlsHidden() = copy(state = if (state == SceneIconState.Typing) state else SceneIconState.Folded, shown = false)

    /** A touch on the questions while they are out: they stay out a while longer. */
    fun touched(nowMs: Long) = copy(touchedMs = nowMs)

    /** A press on another control folds them. */
    fun pressedElsewhere() = if (state == SceneIconState.Out) copy(state = SceneIconState.Folded) else this

    fun folded() = copy(state = SceneIconState.Folded)

    fun menu(open: Boolean) = copy(state = if (open) SceneIconState.Menu else SceneIconState.Folded)

    /** The field for one's own question opened, or × closed it and the questions are back beside the icon. */
    fun typing(on: Boolean, nowMs: Long) = if (on) copy(state = SceneIconState.Typing) else copy(state = SceneIconState.Out, touchedMs = nowMs)

    /**
     * An answer put away: folded. Where the answer had the controls hidden
     * under it, they show again with the questions still folded; on a
     * tabletop they never went.
     */
    fun answered() = SceneIcon(SceneIconState.Folded, shown = shown, foldOnShow = !shown)

    /** When they fold by themselves; null unless they are out. */
    fun foldAtMs(): Long? = if (state == SceneIconState.Out) touchedMs + FOLD_AFTER_MS else null

    companion object {
        const val FOLD_AFTER_MS = 3_000L
    }
}
