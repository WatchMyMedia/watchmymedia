package media.watchmy.client

import android.content.Intent
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import media.watchmy.client.model.DeepLink

/**
 * Where MainActivity sends the intents it is started or brought back with.
 * A cast to this TV (Cast Connect's LOAD) goes to [castConnect], which takes
 * it when it is one and plays it; anything else with a link
 * (watchmymedia://play/…, a reminder's Watch, the TV launcher's Watch Next)
 * goes to the UI as [deepLink]. A launcher's own intent has no link and
 * changes nothing. [deepLinkCount] goes up with every link, so the same link
 * opened twice is handled twice. A link to a server (`connect`) that Android
 * hands over again, because the app was closed with Back and is opened from
 * the recent apps, has been answered: the question isn't asked again.
 */
class IntentRouter(private val castConnect: (Intent) -> Boolean) {
    var deepLink by mutableStateOf<String?>(null)
        private set

    var deepLinkCount by mutableLongStateOf(0L)
        private set

    fun receive(intent: Intent?) {
        if (intent == null || castConnect(intent)) return
        val link = intent.dataString ?: return
        val again = intent.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY != 0
        if (again && DeepLink.parse(link) is DeepLink.Connect) return
        deepLink = link
        deepLinkCount++
    }
}
