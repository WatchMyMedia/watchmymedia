package media.watchmy.client.widget

import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.DeepLink
import media.watchmy.client.model.cardSubtitle
import media.watchmy.client.model.playLabel
import org.json.JSONArray
import org.json.JSONObject

/**
 * What the Continue watching widget shows. It holds no sign-in and no
 * server's address: titles, the lines under them, how far in each is, links
 * that name the account they are for ([DeepLink.widgetPlay]), and the names
 * of picture files the widget's folder keeps ([ContinueWidgetStore]).
 */
internal data class WidgetState(
    val kind: Kind,
    /** Who it is for ([media.watchmy.client.model.watchNextAccount]); null when no one is signed in. */
    val account: String? = null,
    /** Home for [account]: the heading, Browse, and every tap while [unreachable]. */
    val home: String? = null,
    val titles: List<WidgetTitle> = emptyList(),
    /** The server in use's name, when it last didn't answer: its titles show dimmed under a warning. */
    val unreachable: String? = null,
    /** When it last didn't answer, for the spoken warning. */
    val unreachableAtMs: Long? = null,
) {
    enum class Kind {
        /** No one is signed in: Sign in opens the app, and nothing of an earlier account stays. */
        SignedOut,

        /** Signed in, the first refresh not back yet. */
        Loading,

        /** Signed in with nothing in progress: Browse opens Home. */
        Nothing,

        /** Continue watching's first [MAX_TITLES] titles, in its order. */
        Titles,
    }

    companion object {
        val SignedOut = WidgetState(Kind.SignedOut)
    }
}

/** A title on the widget. */
internal data class WidgetTitle(
    val title: String,
    /** "S03 E07 · 29 min left", "Next · S09 E06 · 52 min": as Home's card says it. */
    val line: String,
    /** How far in, 0 to 1; null for a next episode, which starts from the beginning. */
    val progress: Float?,
    /** Plays it, for the account whose copy it is. */
    val link: String,
    /** Its picture's file in the widget's folder; null when it has none. */
    val art: String?,
    /** The registered server whose copy plays, so signing out there takes it away. */
    val serverId: String,
    /** What a screen reader says for it: "Resume Harbor Lights, S03 E07 · 29 min left". */
    val spoken: String,
)

/** How many titles the widget keeps: the first large, the next two beside it on the medium size. */
internal const val MAX_TITLES = 3

/**
 * Continue watching's [items] as the widget's titles, in their order.
 * [inUse] is the registered id of the server in use; [accountOf] the
 * account a server's links are published for (null: no one signed in
 * there, and its titles are left out); [artOf] the picture file kept for
 * an item.
 */
internal fun widgetTitles(
    items: List<ContinueItem>,
    inUse: String,
    accountOf: (serverId: String?) -> String?,
    artOf: (ContinueItem) -> String?,
): List<WidgetTitle> = items.mapNotNull { item ->
    val account = accountOf(item.where.serverId) ?: return@mapNotNull null
    val start = if (item.next) 0L else item.positionMs
    WidgetTitle(
        title = item.title,
        line = item.cardSubtitle,
        progress = if (item.next || item.durationMs <= 0) null else (item.positionMs.toFloat() / item.durationMs).coerceIn(0f, 1f),
        link = DeepLink.widgetPlay(item.fileId, start, item.title, item.subtitle, account),
        art = artOf(item),
        serverId = item.where.serverId ?: inUse,
        spoken = "${item.playLabel} ${item.title}, ${item.cardSubtitle}",
    )
}.take(MAX_TITLES)

/**
 * The widget after the server in use, [server], didn't answer at [atMs]:
 * the titles it had stay, dimmed under a warning, but for those of servers
 * no longer in [signedIn]. With none left it says there is nothing to
 * continue.
 */
internal fun WidgetState.unreachable(server: String, atMs: Long, signedIn: Set<String>): WidgetState {
    val kept = titles.filter { it.serverId in signedIn }
    return if (kept.isEmpty()) copy(kind = WidgetState.Kind.Nothing, titles = emptyList(), unreachable = null, unreachableAtMs = null)
    else copy(kind = WidgetState.Kind.Titles, titles = kept, unreachable = server, unreachableAtMs = atMs)
}

/** The widget's state as the store keeps it. */
internal fun WidgetState.toJson(): String = JSONObject().apply {
    put("v", 1)
    put("kind", kind.name)
    account?.let { put("account", it) }
    home?.let { put("home", it) }
    unreachable?.let { put("unreachable", it) }
    unreachableAtMs?.let { put("unreachableAt", it) }
    put("titles", JSONArray().apply {
        titles.forEach { t ->
            put(JSONObject().apply {
                put("title", t.title)
                put("line", t.line)
                t.progress?.let { put("progress", it.toDouble()) }
                put("link", t.link)
                t.art?.let { put("art", it) }
                put("server", t.serverId)
                put("spoken", t.spoken)
            })
        }
    })
}.toString()

/** [toJson] read back; null for anything it can't read, which the widget treats as nothing kept. */
internal fun widgetStateFromJson(text: String): WidgetState? = runCatching {
    val o = JSONObject(text)
    val titles = o.optJSONArray("titles") ?: JSONArray()
    WidgetState(
        kind = WidgetState.Kind.valueOf(o.getString("kind")),
        account = o.optString("account").ifEmpty { null },
        home = o.optString("home").ifEmpty { null },
        unreachable = o.optString("unreachable").ifEmpty { null },
        unreachableAtMs = if (o.has("unreachableAt")) o.getLong("unreachableAt") else null,
        titles = (0 until titles.length()).map { i ->
            val t = titles.getJSONObject(i)
            WidgetTitle(
                title = t.getString("title"),
                line = t.getString("line"),
                progress = if (t.has("progress")) t.getDouble("progress").toFloat() else null,
                link = t.getString("link"),
                art = t.optString("art").ifEmpty { null },
                serverId = t.getString("server"),
                spoken = t.getString("spoken"),
            )
        },
    )
}.getOrNull()
