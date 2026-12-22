package media.watchmy.client

import android.content.Context
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.content.edit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import media.watchmy.client.model.SavedServer
import media.watchmy.client.model.isHomeOnlyAddress
import media.watchmy.client.model.isLocalAddress
import media.watchmy.client.ui.LocalNetworkAnswer
import media.watchmy.client.ui.WatchMyMediaPhoneTheme
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.BrandMark
import media.watchmy.client.ui.needsLocalNetworkAccess
import media.watchmy.client.ui.rememberLocalNetworkAccess

/**
 * Android 17 blocks traffic to the local network for apps that target it
 * unless the person allows "local network access": finding servers with mDNS,
 * `.local` names, and HTTP to a server's LAN address all fail without it.
 * A server elsewhere needs none of that, so the app doesn't ask as it opens:
 * the first screen asks when someone chooses to look on their network.
 *
 * [question] is open for the two that can't wait for that: a device signed
 * in to a server at a home address, which was allowed to reach it before
 * Android asked (its screens wait behind the question, since they would only
 * fail), and a cast from a server this TV can't reach without it (the
 * question comes over the screen that is up).
 */
@Composable
fun LocalNetworkGate(isTv: Boolean, question: LocalNetworkQuestion, content: @Composable () -> Unit) {
    val asking by question.open.collectAsState()
    var opened by rememberSaveable { mutableStateOf(!asking) }
    LaunchedEffect(asking) { if (!asking) opened = true }
    if (opened || !asking) content()
    if (!asking) return
    if (opened) {
        // Back leaves the question unanswered, as the system's own does: the cast goes on without it.
        Dialog(onDismissRequest = question::answer, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
            LocalNetworkPrompt(isTv, question)
        }
    } else {
        LocalNetworkPrompt(isTv, question)
    }
}

/**
 * Whether the app is asking for local network access, for the whole app.
 * "Not now" is remembered ([mayAsk] is false from then on); the permission
 * can be granted later under Nearby devices in the app's settings, and the
 * first screen offers it again. A system question dismissed without an
 * answer is not a "Not now": it is asked again the next time it matters.
 */
class LocalNetworkQuestion(open: Boolean, private val mayAsk: suspend () -> Boolean) {
    private val state = MutableStateFlow(open)
    val open: StateFlow<Boolean> = state.asStateFlow()

    fun answer() {
        state.value = false
    }

    /**
     * What [reach] finds at one of [urls], a server someone casts from. When
     * nothing answers, and one of them is on the local network that this
     * device may not have been allowed on yet, the question is asked and
     * [reach] tried once more after the answer, or after [timeoutMs] when no
     * one is there to give one.
     */
    suspend fun <T : Any> reaching(urls: List<String>, timeoutMs: Long = ANSWER_TIMEOUT_MS, reach: suspend () -> T?): T? {
        reach()?.let { return it }
        if (urls.none(::isLocalAddress) || !mayAsk()) return null
        val asked = state.compareAndSet(expect = false, update = true)
        val answered = withTimeoutOrNull(timeoutMs) { state.first { !it } } != null
        if (asked && !answered) answer()
        return reach()
    }

    companion object {
        /** Long enough to read the question and answer it. */
        const val ANSWER_TIMEOUT_MS = 2 * 60_000L

        /** Open at the start when this device is signed in, among [servers], to one at a home address, and may not reach it until it is allowed. */
        fun of(context: Context, servers: () -> List<SavedServer>) =
            LocalNetworkQuestion(shouldAsk(context) && servers().any(::atHome)) { withContext(Dispatchers.IO) { shouldAsk(context) } }
    }
}

/** Signed in here, at an address that takes local network access to reach. The device itself (127.0.0.1) takes none. */
internal fun atHome(saved: SavedServer): Boolean {
    val address = saved.server.baseUrl.substringAfter("://")
    val itself = address.startsWith("127.") || address.startsWith("localhost") || address.startsWith("[::1]")
    return saved.signedIn && !itself && isHomeOnlyAddress(saved.server.baseUrl)
}

@Composable
private fun LocalNetworkPrompt(isTv: Boolean, question: LocalNetworkQuestion) {
    val context = LocalContext.current
    fun notNow() {
        decline(context)
        question.answer()
    }
    // Stopped, the prompt stays and offers the settings, which are the only way left.
    val access = rememberLocalNetworkAccess(
        onAnswer = { answer ->
            when (answer) {
                LocalNetworkAnswer.Granted, LocalNetworkAnswer.Dismissed -> question.answer()
                LocalNetworkAnswer.NotNow -> notNow()
                LocalNetworkAnswer.Blocked -> Unit
            }
        },
    )
    WatchMyMediaPhoneTheme {
        LocalNetworkPrompt(
            isTv = isTv,
            blocked = access.stopped,
            onAllow = {
                val toSettings = access.stopped
                access.ask()
                if (toSettings) notNow()
            },
            onNotNow = ::notNow,
        )
    }
}

@Composable
private fun LocalNetworkPrompt(isTv: Boolean, blocked: Boolean, onAllow: () -> Unit, onNotNow: () -> Unit) {
    val allowFocus = remember { FocusRequester() }
    // A TV has no touch: put the D-pad on the main button.
    LaunchedEffect(isTv) { if (isTv) allowFocus.requestFocus() }
    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(WmmColors.Ground)
            .safeDrawingPadding()
            .padding(24.dp),
        contentAlignment = Alignment.Center,
    ) {
        Column(modifier = Modifier.widthIn(max = 440.dp), horizontalAlignment = Alignment.Start) {
            BrandMark(size = 48.dp)
            Spacer(Modifier.height(24.dp))
            Text("Let WatchMyMedia reach your server", style = MaterialTheme.typography.headlineSmall, color = WmmColors.Text)
            Spacer(Modifier.height(12.dp))
            Text(
                text = if (blocked) {
                    "Local network access is turned off for WatchMyMedia. To use a server on this network, " +
                        "allow Nearby devices in the app's settings."
                } else {
                    "The server is on your home network, and WatchMyMedia streams straight from it. " +
                        "Android asks you to allow local network access for that."
                },
                style = MaterialTheme.typography.bodyLarge,
                color = WmmColors.TextMuted,
            )
            Spacer(Modifier.height(32.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Button(onClick = onAllow, modifier = Modifier.focusRequester(allowFocus)) {
                    Text(if (blocked) "Open settings" else "Continue")
                }
                OutlinedButton(onClick = onNotNow) { Text("Not now") }
            }
        }
    }
}

private const val PREFS = "local_network"
private const val DECLINED = "declined"

private fun shouldAsk(context: Context): Boolean =
    needsLocalNetworkAccess(context) && !context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getBoolean(DECLINED, false)

private fun decline(context: Context) {
    context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit { putBoolean(DECLINED, true) }
}
