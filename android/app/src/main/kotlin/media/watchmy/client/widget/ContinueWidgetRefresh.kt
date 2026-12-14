package media.watchmy.client.widget

import android.graphics.Bitmap
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.DeepLink
import media.watchmy.client.model.ImageSize
import media.watchmy.client.model.ServerTag
import media.watchmy.client.model.SignedOutException
import media.watchmy.client.model.at
import media.watchmy.client.model.attempt
import media.watchmy.client.model.linkAccount
import media.watchmy.client.model.mergeContinue
import media.watchmy.client.model.watchNextAccount
import media.watchmy.client.presentation.servers.OtherServers

/**
 * Fills the Continue watching widget from Home's Continue watching: the
 * server in use's, joined by every other server signed in here as Home
 * joins them ([mergeContinue]), each asked as its own account, so the
 * person's own limits apply. It runs from WorkManager every 15 minutes
 * while a widget is placed ([ContinueWidgetWork]), when the app goes to the
 * background, and when who is signed in where changes; never with no widget
 * placed ([placed]).
 *
 * A server in use that doesn't answer keeps the titles the widget had,
 * dimmed under a warning ([unreachable]). Signing out ([signedOut]) clears
 * everything the widget kept before it says to sign in, and a refresh for
 * another account starts from nothing, so no title or picture of one account
 * is ever shown for another.
 */
internal class ContinueWidgetRefresh(
    private val services: () -> AppServices,
    private val store: ContinueWidgetStore,
    /** Whether a widget is on a home screen. */
    private val placed: suspend () -> Boolean,
    /** A picture at [url], through the app's image loader, which signs it for its server; null when it doesn't load. */
    private val fetchArt: suspend (url: String) -> Bitmap?,
    /** Draws every placed widget again from the store. */
    private val show: suspend () -> Unit,
    private val now: () -> Long = System::currentTimeMillis,
) {
    private val lock = Mutex()

    suspend fun refresh() = lock.withLock {
        if (!placed()) return@withLock
        val s = services()
        val current = s.servers.current.value
        val account = watchNextAccount(current?.server, s.auth.user.value)
        if (current == null || account == null) return@withLock signOut()
        val kept = store.read()?.takeIf { it.account == account }
        // Another account's titles and pictures go before anything of this one's is kept.
        if (kept == null) store.clear()
        val saved = s.servers.saved.first()
        val signedIn = saved.filter { it.signedIn }.map { it.server.id }.toSet()
        val home = DeepLink.widgetHome(account)
        val next = attempt { s.library.continueWatching() }.fold(
            onSuccess = { mine ->
                val merged = mergeContinue(listOf(ServerTag(null, current.server.name) to mine) + elsewhere(s)).take(MAX_TITLES)
                fun accountOf(serverId: String?) = if (serverId == null) account else saved.firstOrNull { it.server.id == serverId }?.linkAccount()
                val pictures = merged.associateWith { picture(s, it, current.server.id) }
                val titles = widgetTitles(merged, current.server.id, ::accountOf) { pictures[it] }
                WidgetState(if (titles.isEmpty()) WidgetState.Kind.Nothing else WidgetState.Kind.Titles, account, home, titles)
            },
            onFailure = { e ->
                if (e is SignedOutException) return@withLock signOut()
                (kept ?: WidgetState(WidgetState.Kind.Nothing, account, home)).unreachable(current.server.name, now(), signedIn)
            },
        )
        store.write(next)
        show()
    }

    /** Signed out: nothing of the account stays, and a placed widget asks to sign in. */
    suspend fun signedOut() = lock.withLock { signOut() }

    private suspend fun signOut() {
        store.clear()
        if (!placed()) return
        store.write(WidgetState.SignedOut)
        show()
    }

    /** Continue watching on each other server signed in here, those that answer in time. */
    private suspend fun elsewhere(s: AppServices): List<Pair<ServerTag, List<ContinueItem>>> {
        val others = OtherServers(s.servers, s.library)
        val asked = others.others()
        if (asked.isEmpty()) return emptyList()
        return others.ask(asked) { it.continueWatching() }.toList().mapNotNull { (other, answer) -> answer.getOrNull()?.let { other.tag to it } }
    }

    /** [item]'s picture file, fetched once and kept: its still, else its backdrop, else its poster. */
    private suspend fun picture(s: AppServices, item: ContinueItem, inUse: String): String? {
        val path = item.stillPath ?: item.backdropPath ?: item.posterPath ?: return null
        val name = ContinueWidgetStore.artName(item.where.serverId ?: inUse, path)
        if (store.hasArt(name)) return name
        val url = s.library.at(item.where.serverId)?.imageUrl(path, ImageSize.W780) ?: return null
        val bitmap = attempt { fetchArt(url) }.getOrNull() ?: return null
        store.saveArt(name, bitmap)
        return name
    }
}
