package media.watchmy.client.model

/** The level that brought cast tokens; senders offer casting only from it. */
const val CAST_API_LEVEL = 2

/** The level that brought opt-in Automatic recovery and acknowledged quality switches. */
const val AUTO_RECOVERY_API_LEVEL = 24

/**
 * The level that brought the media token with the decision, a Live TV status
 * call that waits while the channel tunes, and ETags on Live TV's
 * capabilities and channels.
 */
const val DECISION_TOKEN_API_LEVEL = 28

/**
 * The level that brought what the redesigned screens read: TMDB's person ids
 * on credits and a person's titles, hiding a title from Continue watching,
 * the cards' facts (episodes left, seasons, a content rating and overview on
 * Continue watching), the rating filter, recordings' New flag and progress,
 * and a title's copies found by its TMDB id, with that id on every kind of
 * card, which one card for a title on several servers needs.
 */
const val REDESIGN_API_LEVEL = 34

/**
 * The level that brought viewing limits: an admin limits what a person can
 * watch, and the person's highest quality comes with their account
 * ([StreamQuality.capOf]), so the quality pickers stop there.
 */
const val VIEWING_LIMITS_API_LEVEL = 38

/**
 * The level that brought the next episode of each show the person is
 * watching to Continue watching, for an app that asks for it, one card a
 * show; removing such a card takes the show off the row until one of its
 * episodes is played.
 */
const val NEXT_UP_API_LEVEL = 40

/**
 * The level that brought a format for each row of titles, posters or wide
 * cards, which each person chooses in Edit rows and an admin chooses for the
 * household, and Home's built-in titles with what the row holds first
 * ("Movies · Recently added", where older servers send "Recently added ·
 * Movies").
 */
const val ROW_FORMATS_API_LEVEL = 41

/**
 * The level that made a Live TV channel change one request: the start names
 * the session being left (`replaces`), and with a tuner and a conversion free
 * the old channel plays on until the player reads the new one (`replacing`).
 */
const val LIVE_CHANGE_API_LEVEL = 42

/**
 * What a server at API [level] offers, by name, so a check says what it gates
 * rather than a number. The levels are the
 * server's (`APILevel` in server/internal/api/system.go, whose comment says
 * what each one brought); a feature is offered from its level and hidden
 * below it. The `*_API_LEVEL` constants stay for the code outside core:data
 * that still compares them.
 */
@JvmInline
value class ServerFeatures(val level: Int) {
    /** 2: cast tokens. */
    val castTokens: Boolean get() = level >= CAST_API_LEVEL

    /** 3: Automatic quality. */
    val automaticQuality: Boolean get() = level >= AUTO_API_LEVEL

    /** 5: requests, problem reports and missing episodes' state. */
    val requests: Boolean get() = level >= REQUESTS_API_LEVEL

    /** 6: deleting from the apps. */
    val delete: Boolean get() = level >= DELETE_API_LEVEL

    /** 8: Profile.hdrTypes and the Dolby Vision keys. */
    val hdrProfile: Boolean get() = level >= HDR_PROFILE_API_LEVEL

    /** 9: seek thumbnails. */
    val trickplay: Boolean get() = level >= TRICKPLAY_API_LEVEL

    /** 10: offline downloads. */
    val offline: Boolean get() = level >= OFFLINE_API_LEVEL

    /** 11: Live TV. */
    val liveTv: Boolean get() = level >= LIVE_TV_API_LEVEL

    /** 13: Live TV listings. */
    val liveGuide: Boolean get() = level >= LIVE_GUIDE_API_LEVEL

    /** 14: casting Live TV. */
    val liveCast: Boolean get() = level >= LIVE_CAST_API_LEVEL

    /** 15: Live TV favourites, listings search and reminders. */
    val livePersonal: Boolean get() = level >= LIVE_PERSONAL_API_LEVEL

    /** 18: per-person subtitle preferences. */
    val subtitlePreferences: Boolean get() = level >= SUBTITLE_PREFERENCES_API_LEVEL

    /** 19: recordings (DVR) and growing playback. */
    val liveRecordings: Boolean get() = level >= LIVE_RECORDING_API_LEVEL

    /** 20: movie trailers. */
    val trailers: Boolean get() = level >= TRAILERS_API_LEVEL

    /** 21: audio languages. */
    val audioLanguages: Boolean get() = level >= AUDIO_LANGUAGES_API_LEVEL

    /** 22: rows people arrange, and lists. */
    val rows: Boolean get() = level >= ROWS_API_LEVEL

    /** 24: opt-in Automatic recovery and acknowledged quality switches. */
    val autoRecovery: Boolean get() = level >= AUTO_RECOVERY_API_LEVEL

    /** 25: Live TV device profiles. */
    val liveProfile: Boolean get() = level >= LIVE_PROFILE_API_LEVEL

    /** 26: opt-in Live TV Automatic. */
    val liveAutomatic: Boolean get() = level >= LIVE_AUTOMATIC_API_LEVEL

    /** 28: a play's decision carries its media token (Decision.mediaToken), so the player needn't ask for one. */
    val tokenWithDecision: Boolean get() = level >= DECISION_TOKEN_API_LEVEL

    /** 28: the Live TV status call waits (waitMs) while the channel tunes, so the player needn't poll. */
    val liveStatusWaits: Boolean get() = level >= DECISION_TOKEN_API_LEVEL

    /** 29: following shows, the feed of their new episodes and Home's `followed` row. */
    val follows: Boolean get() = level >= FOLLOWS_API_LEVEL

    /** 30: related titles at the end of movie and show pages. */
    val related: Boolean get() = level >= RELATED_API_LEVEL

    /**
     * 31: Profile.maxPcmChannels and pcm, copied only in direct play; a
     * converted track may be FLAC, E-AC-3 or AC-3.
     */
    val pcmProfile: Boolean get() = level >= PCM_PROFILE_API_LEVEL

    /** 33: watchlists, and the TMDB id and watchlist mark on cards. */
    val watchlists: Boolean get() = level >= WATCHLISTS_API_LEVEL

    /** 34: credits' person ids and a person's titles (`GET /api/people/{id}`). */
    val people: Boolean get() = level >= REDESIGN_API_LEVEL

    /** 34: hiding a title from Continue watching, keeping its place. */
    val hideFromContinue: Boolean get() = level >= REDESIGN_API_LEVEL

    /** 34: the rating filter in the libraries (`contentRating`, its facets and counts). */
    val ratingFilter: Boolean get() = level >= REDESIGN_API_LEVEL

    /** 34: a title's copies by TMDB id, and the TMDB id on Continue watching's and episode cards. */
    val copies: Boolean get() = level >= REDESIGN_API_LEVEL

    /** 35: the person's Boost dialogue and Reduce loud sounds, which the server applies when it decides. */
    val sound: Boolean get() = level >= SOUND_API_LEVEL

    /** 35: the person's subtitle size, in place of a TV's own. */
    val subtitleSize: Boolean get() = level >= SOUND_API_LEVEL

    /** 35: each subtitle track's saved timing, per person and for everyone. */
    val subtitleTiming: Boolean get() = level >= SOUND_API_LEVEL

    /**
     * 36: the server says whether someone has a passkey for the address asked
     * ([Server.passkeys]), and passkeys sign in on its own page.
     */
    val passkeys: Boolean get() = level >= PASSKEYS_API_LEVEL

    /**
     * 46: restore keys, beside passkeys as the other way in without the
     * password: a phone enrols its key, and a new phone signs in with it,
     * while the server's admin switch allows them.
     */
    val restoreKeys: Boolean get() = level >= RESTORE_KEYS_API_LEVEL

    /** 38: the person's highest quality, which the quality pickers offer nothing above. */
    val qualityCap: Boolean get() = level >= VIEWING_LIMITS_API_LEVEL

    /** 40: Continue watching offers the next episode of each show being watched (`nextUp`). */
    val nextUp: Boolean get() = level >= NEXT_UP_API_LEVEL

    /**
     * 41: a row of titles is drawn as posters or wide cards, as chosen in Edit
     * rows (`RowLayoutEntry.styles`, `RowPlacement.style`), and Home's built-in
     * titles put what the row holds first.
     */
    val rowFormats: Boolean get() = level >= ROW_FORMATS_API_LEVEL

    /**
     * 42: a Live TV channel change is one start that names the session being
     * left, which plays on while the new channel tunes when the server has room.
     */
    val liveChange: Boolean get() = level >= LIVE_CHANGE_API_LEVEL

    /**
     * 44: the AI features, each shown only where [AiStatus.has] says the
     * person has it: Ask the library, Recap, Tonight, questions while
     * watching and a person's own key.
     */
    val ai: Boolean get() = level >= AI_API_LEVEL

    /** 45: a file's chapters, on a play's decision and a download's. */
    val chapters: Boolean get() = level >= CHAPTERS_API_LEVEL

    /**
     * 52: several titles marked, saved to a watchlist or deleted in one call,
     * with an Undo, and Mark watched up to here: what selecting offers.
     */
    val severalAtOnce: Boolean get() = level >= SEVERAL_API_LEVEL
}
