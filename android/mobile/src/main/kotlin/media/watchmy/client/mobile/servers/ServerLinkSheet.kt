package media.watchmy.client.mobile.servers

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import media.watchmy.client.mobile.components.FilledButton
import media.watchmy.client.mobile.components.GoldTextButton
import media.watchmy.client.mobile.signin.NotEncryptedNote
import media.watchmy.client.model.ConnectWords
import media.watchmy.client.model.ReadAddress
import media.watchmy.client.model.ServerLink
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors

/**
 * A link to a server that the person said yes to, for [ServerPickerScreen] to
 * connect to: [onTaken] once it is doing so, and [onLedTo] with the id of the
 * server that answered and the user name the link came with, if any.
 */
class LinkToTake(val link: ServerLink, val onTaken: () -> Unit, val onLedTo: (serverId: String, name: String?) -> Unit)

/**
 * The question a link to a server opens the app with. Anyone can send one, so
 * it names the address and nothing is sent there before Connect. The
 * server's name isn't here either: learning it would take asking the server.
 * With someone signed in, on [currentServer], the server is one to add beside
 * it. Not now, Back and a tap outside all leave everything as it was.
 */
@Composable
internal fun ServerLinkSheet(address: ReadAddress, currentServer: String?, onConnect: () -> Unit, onNotNow: () -> Unit) {
    // The keyboard may be up for what is under the question, and would cover it.
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(address) { keyboard?.hide() }
    val title = if (currentServer == null) ConnectWords.connectTo(address.shown) else ConnectWords.addServer(address.shown)
    ConnectSheet(title, onDismiss = onNotNow) {
        Text(
            title,
            style = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 22.sp, lineHeight = 28.sp, color = WmmColors.Text),
            modifier = Modifier.semantics { heading() },
        )
        Text(
            if (currentServer == null) ConnectWords.LINK_LINE else ConnectWords.linkLineAdding(currentServer),
            style = TextStyle(fontFamily = Inter, fontSize = 17.sp, lineHeight = 24.sp, color = WmmColors.TextMuted),
            modifier = Modifier.padding(top = 10.dp),
        )
        if (address.notEncrypted) NotEncryptedNote(Modifier.padding(top = 16.dp))
        FilledButton(if (currentServer == null) ConnectWords.CONNECT else ConnectWords.ADD_SERVER, onConnect, Modifier.padding(top = 24.dp).fillMaxWidth(), large = true)
        GoldTextButton(ConnectWords.NOT_NOW, onNotNow, Modifier.padding(top = 6.dp).fillMaxWidth().heightIn(min = 48.dp))
    }
}
