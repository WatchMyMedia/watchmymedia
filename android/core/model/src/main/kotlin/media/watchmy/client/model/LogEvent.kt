package media.watchmy.client.model

/**
 * One thing the player saw happen to its play, for the server's own log: sent
 * with the play's reports, and only while the server asks
 * ([ProgressReply.wantsEvents], [LiveSession.wantsEvents]). Each kind has the
 * fields its comment names; a field that isn't known is left out. Nothing of
 * the device goes with one.
 */
data class LogEvent(
    val kind: Kind,
    /** How long before the report that carries it was sent. */
    val agoMs: Long = 0,
    /** Where in the title or recording; null in a channel, which has no such place. */
    val positionMs: Long? = null,
    val toMs: Long? = null,
    val tookMs: Long? = null,
    /** True for a wait for where a jump went, else null. */
    val afterJump: Boolean? = null,
    val from: String? = null,
    val to: String? = null,
    val why: String? = null,
    val track: Track? = null,
    val code: String? = null,
    val message: String? = null,
    /** True once the player is known to have carried on, false when playback stopped, null while either is still open. */
    val recovered: Boolean? = null,
) {
    enum class Kind {
        /** The first picture came, [tookMs] after the play was asked for. */
        Started,

        /** The picture stood still for [tookMs]. */
        Waited,

        /** From [positionMs] to [toMs]; without them, back to live in a channel. */
        Jumped,

        /** The quality went from [from] to [to], because of [why]. */
        Quality,

        /** The player reported an error, by its own [code] and [message]. */
        Error,

        /** The sound or the subtitles ([track]) are now [to]. */
        Track,
    }

    enum class Track { Sound, Subtitles }
}
