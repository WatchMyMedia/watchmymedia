package media.watchmy.client.ui.components

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.unit.dp

/**
 * Every picture the phone, tablet and TV draw, named by the idea it stands
 * for: a screen asks for [Watched] or [Stop], never for "a tick in a circle".
 * One idea has one picture and one picture one idea, as on the web and the
 * other apps, whose set these are drawn from: 24×24, a 2 px line with round
 * caps and joins, filled parts drawn with the same line round them. Each
 * follows the shape of the Material Symbol people know on Android (the
 * arrow for Back, the upright dots for More). They are white, so the
 * caller's tint colours them.
 *
 * Only the ideas in a "stands alone" note may be a button with no words,
 * and such a button still has a name, shown on a long press (the phone's
 * tooltip) or while it has focus (the TV). Every other picture sits beside
 * its word.
 */
object WmmIcons {
    // Playing.

    /** Play. Stands alone. */
    val Play = icon("play") { solid("M7.5 4.5v15l12-7.5z") }

    /** Pause. Stands alone. */
    val Pause = icon("pause") { line("M7 5v14M17 5v14", width = 3.4f) }

    /** Back 10 seconds: the turning arrow, with its 10. Stands alone. */
    val Back10 = icon("back-10") {
        line(TURN_BACK)
        line("M8.9 11.4 10.2 10.45V14.65M14 10.45a1.25 2.1 0 1 0 0 4.2a1.25 2.1 0 1 0 0-4.2z", width = 1.3f)
    }

    /** Forward 10 seconds, the other way round. Stands alone. */
    val Forward10 = icon("forward-10") {
        line(TURN_ON)
        line("M8.3 11.4 9.6 10.45V14.65M13.4 10.45a1.25 2.1 0 1 0 0 4.2a1.25 2.1 0 1 0 0-4.2z", width = 1.3f)
    }

    /** Next episode. Stands alone. */
    val Next = icon("next") {
        solid("M6 5.5v13l9.5-6.5z")
        line("M18.5 5v14")
    }

    /** Go live: the same picture as [Next], to the end of what has been sent. */
    val GoLive = Next

    /** From the start, with its word. */
    val FromTheStart = lines("from-the-start", TURN_BACK)

    /** Subtitles. Stands alone. */
    val Subtitles = lines("subtitles", "M5 5h14a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2zM7 11h4M14 11h3M7 15h2M12 15h5")

    /** Audio: a sound's bars, with its word. */
    val Audio = lines("audio", "M4 10v4M8 6.5v11M12 3.5v17M16 7.5v9M20 10.5v3")

    /** Episodes: a stack of stills, with its word. Not TV Shows' set. */
    val Episodes = lines("episodes", "M5 9h14a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1v-9a1 1 0 0 1 1-1zM6.5 6h11M8.5 3h7")

    /** Full screen. Stands alone. */
    val FullScreen = lines("full-screen", "M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5")

    /** Leave full screen. Stands alone. */
    val LeaveFullScreen = lines("leave-full-screen", "M9 4v5H4M20 9h-5V4M15 20v-5h5M4 15h5v5")

    /** Picture in picture. Stands alone. */
    val PictureInPicture = icon("picture-in-picture") {
        line(FRAME)
        solid("M12.5 12.5h5.5v3.5h-5.5z")
    }

    /**
     * Casting, beside words that say where ("Playing on Living room"). The
     * Cast button itself is Google's own, as its rules ask; this stands in
     * for it only where there is no Cast library (previews, the fakes).
     */
    val Cast = lines("cast", "M3 18.5a2.5 2.5 0 0 1 2.5 2.5M3 14.5A6.5 6.5 0 0 1 9.5 21M3 10.5A10.5 10.5 0 0 1 13.5 21M3 7V6a1 1 0 0 1 1-1h16a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1h-3.5")

    /** Trailer: play in a frame, with its word. Not the film, which means Movies. */
    val Trailer = lines("trailer", "${FRAME}M10 9v6l5-3z")

    /** Skip Intro and the other Skip buttons, after their words; the seek thumbnail's step. */
    val Skip = lines("skip", "m5 5 8 7-8 7M13 5l8 7-8 7", width = 2.4f)

    /** Automatic quality changed, or a subtitle didn't load: the connection. */
    val Signal = icon("signal") {
        line("M5 12.5a10 10 0 0 1 14 0M8.5 16a5 5 0 0 1 7 0")
        filled("M12 18.5a1 1 0 1 1 0 2a1 1 0 1 1 0-2z")
    }

    // Getting around.

    /** Home, with its word. */
    val Home = lines("home", "M3 11 12 3l9 8M5 9.5V20h5v-6h4v6h5V9.5")

    /** Movies: the film, with its word. It means Movies and nothing else. */
    val Movies = lines("movies", "M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zM7 4v16M17 4v16M3 9h4M3 15h4M17 9h4M17 15h4")

    /** TV Shows: a set on its stand, with its word. */
    val TvShows = lines("tv-shows", "M4 5h16a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1zM8 21h8M12 17v4")

    /** A television as a device (Link a TV, a TV among the devices signed in): TV Shows' set. */
    val TvSet = TvShows

    /** Live TV: a mast sending, with its word. */
    val LiveTv = lines(
        "live-tv",
        "M12 13v8M8.5 21h7M12 13a1.5 1.5 0 1 0 0-3a1.5 1.5 0 0 0 0 3zM8.1 15.4a5.5 5.5 0 0 1 0-7.8M15.9 7.6a5.5 5.5 0 0 1 0 7.8M5.3 18.2a9.5 9.5 0 0 1 0-13.4M18.7 4.8a9.5 9.5 0 0 1 0 13.4",
    )

    /** The Live TV guide, with its word. */
    val Guide = lines("guide", "M4 5h16a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1zM3 10h18M3 14.5h18M9 5v14")

    /** Search. Stands alone. */
    val Search = lines("search", "M11 4a7 7 0 1 0 0 14a7 7 0 0 0 0-14zM20.5 20.5 16 16")

    /** Download and Downloads, with its word: the button, and a download on its way. */
    val Download = lines("download", "M12 4v11M7.5 10.5 12 15l4.5-4.5M5 19.5h14")

    /** A watchlist, with its word. */
    val Watchlist = lines("watchlist", BOOKMARK)

    /** On a watchlist: the bookmark filled. */
    val WatchlistSaved = icon("watchlist-saved") { solid(BOOKMARK) }

    /** New watchlist: the bookmark with a plus. */
    val NewWatchlist = lines("new-watchlist", BOOKMARK, "M12 7.5v5M9.5 10h5")

    /** Requests and the Inbox, with its word. */
    val Requests = lines("requests", "M3 13h5l1.5 3h5l1.5-3h5M5.5 5h13L21 13v5a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1v-5z")

    /** Settings: the gear. Stands alone. */
    val Settings = icon("settings") {
        line(
            "M12 15a3 3 0 1 0 0-6a3 3 0 0 0 0 6z",
            "M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z",
        )
    }

    /** An account, with its word. */
    val Account = lines("account", "M12 12a4 4 0 1 0 0-8a4 4 0 0 0 0 8zM4.5 20.5a7.5 7.5 0 0 1 15 0")

    /** A server, with its word. */
    val Server = lines("server", "M4 5h16v6H4zM4 13h16v6H4zM7.5 8h.01M7.5 16h.01")

    /** Back: the arrow, as Android draws it. Stands alone. */
    val Back = lines("back", "M19 12H5M11 6l-6 6 6 6")

    /** Close, and clear a field. Stands alone. Not Stop, which ends something. */
    val Close = lines("close", "M6 6l12 12M18 6 6 18")

    /** More: the upright dots, as Android draws them. Stands alone. */
    val More = lines("more", "M12 5.5h.01M12 12h.01M12 18.5h.01", width = 3.2f)

    /** More on a TV, where it is a word in a row of buttons: the same dots, level, as the other TV apps draw them. */
    val MoreInRow = lines("more-in-row", "M5.5 12h.01M12 12h.01M18.5 12h.01", width = 3.2f)

    /** Opens a page: the chevron at a row's end. Stands alone. */
    val Opens = lines("opens", CHEVRON_RIGHT)

    /** Later, beside its word (the guide, subtitle timing). */
    val Later = Opens

    /** Earlier, beside its word. */
    val Earlier = lines("earlier", "M15 5.5 8.5 12l6.5 6.5")

    /** Opens a list, or more is below. */
    val Expand = lines("expand", CHEVRON_DOWN)

    /** Closes a list, or more is above. */
    val Collapse = lines("collapse", CHEVRON_UP)

    /** Channel down: [Expand]'s chevron, named Channel down. */
    val ChannelDown = Expand

    /** Channel up: [Collapse]'s chevron, named Channel up. */
    val ChannelUp = Collapse

    /** Opens somewhere else (a browser, YouTube). Stands alone. */
    val OpensElsewhere = lines("opens-elsewhere", "M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5")

    // Marks and states.

    /** Watched, and Mark watched: a tick in a circle. Stands alone as a mark on a card. */
    val Watched = lines("watched", "${RING}M8 12.2l2.8 2.8L16 9.5")

    /** Chosen: the plain tick, after the option in use. Not Watched. */
    val Chosen = lines("chosen", "M5 12.5l4.5 4.5L19 7.5")

    /** Done (saved, linked, approved, in the library): the same tick as [Chosen]. */
    val Done = Chosen

    /** Select, and Select episodes…: two ticked lines, with its word. */
    val Select = lines("select", "M3.5 6.5l1.8 1.8L8.5 5M12.5 7H21M3.5 16.5l1.8 1.8L8.5 15M12.5 17H21")

    /** Mark watched up to here: two ticks over a line, with its words. */
    val UpToHere = lines("up-to-here", "M2.5 11.5l4 4 7.5-8.5M11 14.5l1.5 1.5 8-9M5 21h14")

    /** Mark unwatched, with its word. */
    val MarkUnwatched = lines("mark-unwatched", KEY_BACK)

    /** Downloaded, with its word. */
    val Downloaded = lines("downloaded", "M5 19.5h14M6.5 10l4 4.5 7-8.5")

    /** Record and Recording: a dot, drawn red, with its word. */
    val Record = icon("record") { filled("M12 5.5a6.5 6.5 0 1 0 0 13a6.5 6.5 0 0 0 0-13z") }

    /** Stop: ends something (a download, a recording, casting). With its word. */
    val Stop = icon("stop") { solid("M7 7h10v10H7z") }

    /** Remind me, with its word. */
    val RemindMe = lines("remind-me", BELL, BELL_CLAPPER)

    /** A reminder that is set: the bell filled. */
    val ReminderSet = icon("reminder-set") {
        solid(BELL)
        line(BELL_CLAPPER)
    }

    /** A reminder that is gone (the programme left the listings), or Remove reminder. */
    val ReminderGone = lines("reminder-gone", BELL, BELL_CLAPPER, "M4 4l16 16")

    /** A reminder whose programme moved: a clock with an arrow leaving it. */
    val ReminderMoved = lines("reminder-moved", "M12 3a9 9 0 1 0 9 9", "M12 7v5l3 2", "M16 3h5v5")

    /** Notifications for new episodes: Remind me's bell, off and on. */
    val Notifications = RemindMe
    val NotificationsOn = ReminderSet

    /** Make a channel a favourite. Stands alone. */
    val Favourite = lines("favourite", STAR)

    /** A favourite channel: the star filled. Stands alone. */
    val FavouriteOn = icon("favourite-on") { solid(STAR) }

    /** A rating, before its number: the filled star. It never sits beside a favourite. */
    val Rating = FavouriteOn

    /** Locked, with its word. */
    val Locked = lines("locked", LOCK_BODY, "M8.5 11V8a3.5 3.5 0 0 1 7 0v3")

    /** Not encrypted (a server over plain http): the lock, open. */
    val NotEncrypted = lines("not-encrypted", LOCK_BODY, "M8.5 11V8a3.5 3.5 0 0 1 6.6-1.6")

    /** Needs attention, and a failure. With its word. */
    val Warning = lines("warning", "M12 4 2.8 19.5h18.4zM12 10v4.5M12 17h.01")

    /** More about this, and Go to the movie or show. */
    val Info = lines("info", "${RING}M12 11v5.5M12 7.5h.01")

    /** Can't reach the server, or offline. With its word. */
    val Offline = lines("offline", WIFI, "M4 4l16 16")

    /** Wi-Fi (waiting for it, downloads only on it). */
    val Wifi = lines("wifi", WIFI)

    /** Declined. */
    val Declined = lines("declined", "${RING}M9 9l6 6M15 9l-6 6")

    /** Not in the library yet. */
    val NotInLibrary = lines("not-in-library", "${RING}M12 8v8M8 12h8")

    /** Removed from the server: a ring with a bar. */
    val Removed = lines("removed", RING, "M8 12h8")

    /** A title that couldn't be found: the magnifier with a question in it. */
    val NotFound = lines("not-found", "M18 11a7 7 0 1 1-14 0a7 7 0 1 1 14 0", "m20 20-3.5-3.5M9 9.2a2 2 0 1 1 2.6 1.9c-.4.2-.6.5-.6.9v.4M11 14.5h.01")

    /** Something else to say (Other in a report, why a trailer can't play). */
    val Question = lines("question", RING, "M12 8v5M12 16h.01")

    /** The AI features: a four-pointed spark with a small one beside it. */
    val Ai = lines("ai", "M10 3.5l1.6 4.4 4.4 1.6-4.4 1.6L10 15.5l-1.6-4.4L4 9.5l4.4-1.6z", "M17.5 14l.8 2.2 2.2.8-2.2.8-.8 2.2-.8-2.2-2.2-.8 2.2-.8z")

    // Changing things.

    /** Add, New and Request, with its word. */
    val Add = lines("add", "M12 5v14M5 12h14")

    /** Edit and Rename, with its word. */
    val Edit = lines("edit", "M4 20l.9-4.2L16.2 4.5a1.5 1.5 0 0 1 2.1 0l1.2 1.2a1.5 1.5 0 0 1 0 2.1L8.2 19.1zM14 6.7l3.3 3.3")

    /** Delete and Remove, with its word. */
    val Delete = lines("delete", "M4.5 7h15M9.5 7V4.5h5V7M6.5 7l1 12.5h9l1-12.5M10 11v5M14 11v5")

    /** Report a problem, with its word. */
    val Report = lines("report", "M5.5 21V4M5.5 4.5h11l-2 4 2 4h-11")

    /** Refresh, with its word. */
    val Refresh = lines("refresh", TURN_ON)

    /** Try again: Refresh's arrow. */
    val TryAgain = Refresh

    /** Replace one thing with another (a file, the server in use), with its word. */
    val Replace = lines("replace", "M4 8h14M14.5 4.5 18 8l-3.5 3.5M20 16H6M9.5 12.5 6 16l3.5 3.5")

    /** Sort, with its word. */
    val Sort = lines("sort", "M7 4.5v15M3.5 16 7 19.5l3.5-3.5M17 19.5v-15M13.5 8 17 4.5 20.5 8")

    /** Filter, with its word. */
    val Filter = lines("filter", "M4 6h16M7 12h10M10 18h4")

    /** A grid of titles. Stands alone. */
    val Grid = lines("grid", "M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z")

    /** A list. Stands alone. */
    val ListView = lines("list", "M8.5 6H20M8.5 12H20M8.5 18H20M4.5 6h.01M4.5 12h.01M4.5 18h.01")

    /** Drag to reorder. Stands alone. */
    val DragHandle = lines("drag-handle", "M9 6h.01M15 6h.01M9 12h.01M15 12h.01M9 18h.01M15 18h.01", width = 2.8f)

    /** Move up. Stands alone. */
    val MoveUp = lines("move-up", "M12 19V5M6 11l6-6 6 6")

    /** Move down. Stands alone. */
    val MoveDown = lines("move-down", "M12 5v14M6 13l6 6 6-6")

    /** Show (a row, a password), with its word. */
    val Show = lines("show", EYE)

    /** Hide, with its word. */
    val Hide = lines("hide", EYE, "M4.5 3.5l15 17")

    /** Sign out, with its word. */
    val SignOut = lines("sign-out", "M10 4H5a1 1 0 0 0-1 1v14a1 1 0 0 0 1 1h5M15 8l4 4-4 4M19 12H9")

    /** What a report has attached. */
    val Attached = lines("attached", "M21 11.5 12.5 20a5 5 0 0 1-7-7l9-9a3.3 3.3 0 0 1 4.7 4.7l-9 9a1.7 1.7 0 0 1-2.4-2.4l8.3-8.3")

    /** A file. */
    val File = lines("file", "M14 3H6v18h12V7zM14 3v4h4")

    // Settings groups.

    /** Playback, with its word. */
    val Playback = lines("playback", "M4 7h9M17 7h3M4 17h3M11 17h9M15 4.5v5M9 14.5v5")

    /** Quality: Playback's sliders. */
    val Quality = Playback

    /** Audio and subtitles' languages: the globe. */
    val Languages = lines("languages", "${RING}M3 12h18M12 3c2.5 2.5 3.5 5.5 3.5 9s-1 6.5-3.5 9c-2.5-2.5-3.5-5.5-3.5-9s1-6.5 3.5-9z")

    /** The web, and a browser: the same globe. */
    val Web = Languages

    /** Home rows, with its word. */
    val HomeRows = lines("home-rows", "M4 6h16M4 12h16M4 18h10")

    /** Users, and everyone on the server. */
    val Users = lines("users", "M9 11a3.5 3.5 0 1 0 0-7a3.5 3.5 0 0 0 0 7zM2.5 20a6.5 6.5 0 0 1 13 0M16 4.2a3.5 3.5 0 0 1 0 6.6M18 14.3a6.5 6.5 0 0 1 3.5 5.7")

    /** A phone or tablet among the devices. */
    val Devices = lines("devices", "M8 3h8a1.5 1.5 0 0 1 1.5 1.5v15A1.5 1.5 0 0 1 16 21H8a1.5 1.5 0 0 1-1.5-1.5v-15A1.5 1.5 0 0 1 8 3zM11 17.5h2")

    /** Any other screen among the devices; a report about the picture. */
    val Screen = lines("screen", "M3 5h18v12H3z", "M8 21h8M12 17v4")

    /** A passkey: a key's ring, and its shaft with two teeth. */
    val Passkey = lines("passkey", "M3 15.5a4.5 4.5 0 1 0 9 0a4.5 4.5 0 1 0-9 0", "M10.8 12.2 20 3M16 7l2.5 2.5M19 4l2.5 2.5")

    /** Free space on the device: a drive. */
    val Storage = lines("storage", "M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z", "M3 15h18M7 18h.01")

    /** Days and what is to come. */
    val Calendar = lines("calendar", "M5 5.5h14a1 1 0 0 1 1 1V19a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V6.5a1 1 0 0 1 1-1zM4 10h16M8.5 3.5v4M15.5 3.5v4")

    /** Time: waiting, history, what was searched before. */
    val Clock = lines("clock", "${RING}M12 7.5V12l3 2")

    // Remote keys and the TV's keyboard, drawn in a key cap.

    /** The remote's Back key, as the remote prints it. */
    val KeyBack = lines("key-back", KEY_BACK)

    /** The remote's Play/Pause key. */
    val KeyPlayPause = icon("key-play-pause") {
        solid("M4 6v12l8-6z")
        line("M15.5 6v12M19.5 6v12", width = 2.4f)
    }

    /** The Menu key, as a Fire TV's remote prints it. */
    val KeyMenu = lines("key-menu", "M4.5 7h15M4.5 12h15M4.5 17h15")

    val KeyUp = icon("key-up") { solid("M12 7l6.5 9.5h-13z") }
    val KeyDown = icon("key-down") { solid("M12 17l6.5-9.5h-13z") }
    val KeyLeft = icon("key-left") { solid("M7 12l9.5-6.5v13z") }
    val KeyRight = icon("key-right") { solid("M17 12 7.5 5.5v13z") }

    /** Speak: search by voice. Stands alone. */
    val Speak = lines("speak", "M12 3a3 3 0 0 0-3 3v5a3 3 0 0 0 6 0V6a3 3 0 0 0-3-3zM5.5 11a6.5 6.5 0 0 0 13 0M12 17.5V21")

    /** The keyboard's Delete a letter key. Stands alone. */
    val DeleteLetter = lines("delete-letter", "M9 5.5h11a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H9L3 12zM12 9.5l5 5M17 9.5l-5 5")

    /** The keyboard's Space key. Stands alone. */
    val Space = lines("space", "M4.5 10v4.5h15V10")

    /** The keyboard's Capitals key. Stands alone. */
    val Shift = lines("shift", "M12 4l8 8.5h-4.5V20h-7v-7.5H4z")

    /** Use the TV's own keyboard, with its word. */
    val Keyboard = lines("keyboard", "M3.5 6.5h17a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1h-17a1 1 0 0 1-1-1v-9a1 1 0 0 1 1-1zM6.5 10.5h.01M10 10.5h.01M13.5 10.5h.01M17.5 10.5h.01M7.5 14.5h9")

    // The set's shared strokes.
    private const val FRAME = "M4 5h16a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1z"
    private const val RING = "M12 3a9 9 0 1 0 0 18a9 9 0 0 0 0-18z"
    private const val TURN_BACK = "M3 12a9 9 0 1 0 9-9a9.75 9.75 0 0 0-6.74 2.74L3 8M3 3v5h5"
    private const val TURN_ON = "M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8M21 3v5h-5"
    private const val CHEVRON_RIGHT = "M9 5.5l6.5 6.5L9 18.5"
    private const val CHEVRON_DOWN = "M5.5 9l6.5 6.5L18.5 9"
    private const val CHEVRON_UP = "M5.5 15l6.5-6.5 6.5 6.5"
    private const val BOOKMARK = "M7 4h10a1 1 0 0 1 1 1v15l-6-4-6 4V5a1 1 0 0 1 1-1z"
    private const val BELL = "M6 16.5V11a6 6 0 0 1 12 0v5.5l1.5 2h-15z"
    private const val BELL_CLAPPER = "M10 20.5a2 2 0 0 0 4 0"
    private const val STAR = "M12 3.5l2.6 5.4 5.9 0.8-4.3 4.1 1.1 5.9L12 16.9l-5.3 2.8 1.1-5.9-4.3-4.1 5.9-0.8z"
    private const val LOCK_BODY = "M6.5 11h11a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1h-11a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1z"
    private const val EYE = "M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12zM12 9.5a2.5 2.5 0 1 0 0 5a2.5 2.5 0 0 0 0-5z"
    private const val WIFI = "M12 19.5h.01M8.5 16a5 5 0 0 1 7 0M5.5 12.5a9.5 9.5 0 0 1 13 0M2.5 9a14 14 0 0 1 19 0"
    private const val KEY_BACK = "M9 14 4.5 9.5 9 5M4.5 9.5H15a4.5 4.5 0 0 1 0 9h-3"

    /** One picture's parts: lines, filled parts with the line round them as the set draws them, and fills alone. */
    private class Drawing(val builder: ImageVector.Builder) {
        fun line(vararg paths: String, width: Float = 2f) = paths.forEach { path ->
            builder.addPath(
                PathParser().parsePathString(path).toNodes(),
                stroke = SolidColor(Color.White),
                strokeLineWidth = width,
                strokeLineCap = StrokeCap.Round,
                strokeLineJoin = StrokeJoin.Round,
            )
        }

        fun solid(path: String) {
            builder.addPath(
                PathParser().parsePathString(path).toNodes(),
                fill = SolidColor(Color.White),
                stroke = SolidColor(Color.White),
                strokeLineWidth = 2f,
                strokeLineCap = StrokeCap.Round,
                strokeLineJoin = StrokeJoin.Round,
            )
        }

        fun filled(path: String) {
            builder.addPath(PathParser().parsePathString(path).toNodes(), fill = SolidColor(Color.White))
        }
    }

    private fun icon(name: String, draw: Drawing.() -> Unit): ImageVector =
        Drawing(ImageVector.Builder(name, 24.dp, 24.dp, 24f, 24f)).apply(draw).builder.build()

    private fun lines(name: String, vararg paths: String, width: Float = 2f): ImageVector = icon(name) { line(*paths, width = width) }
}
