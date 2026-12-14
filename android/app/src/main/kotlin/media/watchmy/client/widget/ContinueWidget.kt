package media.watchmy.client.widget

import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import androidx.compose.runtime.Composable
import androidx.compose.runtime.produceState
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.net.toUri
import androidx.glance.ColorFilter
import androidx.glance.GlanceId
import androidx.glance.GlanceModifier
import androidx.glance.Image
import androidx.glance.ImageProvider
import androidx.glance.LocalSize
import androidx.glance.action.Action
import androidx.glance.action.clickable
import androidx.glance.appwidget.GlanceAppWidget
import androidx.glance.appwidget.GlanceAppWidgetReceiver
import androidx.glance.appwidget.LinearProgressIndicator
import androidx.glance.appwidget.SizeMode
import androidx.glance.appwidget.action.actionStartActivity
import androidx.glance.appwidget.appWidgetBackground
import androidx.glance.appwidget.cornerRadius
import androidx.glance.appwidget.provideContent
import androidx.glance.background
import androidx.glance.layout.Alignment
import androidx.glance.layout.Box
import androidx.glance.layout.Column
import androidx.glance.layout.ContentScale
import androidx.glance.layout.Row
import androidx.glance.layout.Spacer
import androidx.glance.layout.fillMaxHeight
import androidx.glance.layout.fillMaxSize
import androidx.glance.layout.fillMaxWidth
import androidx.glance.layout.height
import androidx.glance.layout.padding
import androidx.glance.layout.size
import androidx.glance.layout.width
import androidx.glance.semantics.contentDescription
import androidx.glance.semantics.semantics
import androidx.glance.text.FontWeight
import androidx.glance.text.Text
import androidx.glance.text.TextStyle
import androidx.glance.unit.ColorProvider
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import media.watchmy.client.MainActivity
import media.watchmy.client.R
import media.watchmy.client.WatchMyMediaApp

/**
 * Continue watching on the home screen: at 2 × 2 the first title, its
 * picture large; from about 4 × 2 the next two beside it under a heading
 * that opens Home. A tap on a title resumes it. Signed out it asks to sign
 * in; with nothing in progress it offers Browse; when the server didn't
 * answer, the titles it had stay dimmed under "Can't reach" the server, and
 * a tap opens the app. It draws what [ContinueWidgetStore] keeps, which
 * [ContinueWidgetRefresh] fills.
 */
class ContinueWidget : GlanceAppWidget() {
    // Laid out for the size the launcher gives it, which differs from one
    // launcher and screen to the next; the medium layout from MEDIUM's width.
    override val sizeMode = SizeMode.Exact

    override suspend fun provideGlance(context: Context, id: GlanceId) {
        val read = ContinueWidgetStore.version.value
        val first = shown(context)
        provideContent {
            val (state, pictures) = produceState(first) {
                ContinueWidgetStore.version.filter { it != read }.collectLatest { value = shown(context) }
            }.value
            WidgetContent(context, state, pictures)
        }
    }

    /** What the store keeps, with its pictures. */
    private suspend fun shown(context: Context): Pair<WidgetState, Map<String, Bitmap>> = withContext(Dispatchers.IO) {
        val store = ContinueWidgetStore(context)
        val state = store.read() ?: firstState(context)
        state to state.titles.mapNotNull { t -> t.art?.let { name -> store.art(name)?.let { name to it } } }.toMap()
    }

    /** Before the first refresh: Loading while someone is signed in, else Sign in. */
    private fun firstState(context: Context): WidgetState {
        val services = (context.applicationContext as? WatchMyMediaApp)?.services ?: return WidgetState.SignedOut
        val account = media.watchmy.client.model.watchNextAccount(services.servers.current.value?.server, services.auth.user.value)
            ?: return WidgetState.SignedOut
        return WidgetState(WidgetState.Kind.Loading, account, media.watchmy.client.model.DeepLink.widgetHome(account))
    }

    companion object {
        /** From about 4 × 2 cells, the next two titles sit beside the first. */
        internal val MEDIUM = DpSize(250.dp, 110.dp)
    }
}

/** The system's way in for [ContinueWidget]; placing the first starts its refreshes, taking the last away stops them. */
class ContinueWidgetReceiver : GlanceAppWidgetReceiver() {
    override val glanceAppWidget: GlanceAppWidget = ContinueWidget()

    override fun onEnabled(context: Context) {
        super.onEnabled(context)
        inBackground { ContinueWidgetWork.schedule(context) }
    }

    override fun onDisabled(context: Context) {
        super.onDisabled(context)
        inBackground {
            ContinueWidgetWork.cancel(context)
            ContinueWidgetStore(context).clear()
        }
    }

    /** [work] off the main thread, which WorkManager's start and the store's files would hold up. */
    private fun inBackground(work: () -> Unit) {
        val pending = goAsync()
        CoroutineScope(Dispatchers.IO).launch {
            try {
                work()
            } finally {
                pending.finish()
            }
        }
    }
}

private object WidgetColors {
    val Surface = Color(0xFF1A1A1D)
    val Picture = Color(0xFF0E1F29)
    val Text = Color(0xFFF5F5F5)
    val Soft = Color(0xFFD4D4D4)
    val Muted = Color(0xFFA3A3A3)
    val Accent = Color(0xFFFFB612)
    val Brand = Color(0xFF5A1414)
    val Button = Color(0xFF2A2A2E)
    val Warning = Color(0xFFFDBA74)
    val Scrim = Color(0x8C1A1A1D)
    val MarkGround = Color(0xB80F0F10)
    val Track = Color(0x99000000)
    val ThinTrack = Color(0x2EFFFFFF)
}

/** What the titles' text loses while the server can't be reached. */
private const val DIM = 0.55f

@Composable
private fun WidgetContent(context: Context, state: WidgetState, pictures: Map<String, Bitmap>) {
    val size = LocalSize.current
    val medium = size.width >= ContinueWidget.MEDIUM.width
    Box(
        GlanceModifier.fillMaxSize().appWidgetBackground().cornerRadius(24.dp).background(WidgetColors.Surface).padding(12.dp),
    ) {
        when (state.kind) {
            WidgetState.Kind.SignedOut -> SignedOut(context, medium)
            WidgetState.Kind.Loading -> Loading(medium)
            WidgetState.Kind.Nothing -> NothingToContinue(context, state, medium)
            WidgetState.Kind.Titles -> if (medium) MediumTitles(context, state, pictures, size) else SmallTitles(context, state, pictures, size)
        }
    }
}

/** The app at [link], or its first screen without one. */
private fun open(context: Context, link: String?): Action {
    val intent = Intent(context, MainActivity::class.java).setAction(Intent.ACTION_VIEW)
    if (link != null) intent.data = link.toUri()
    return actionStartActivity(intent)
}

/** What a title's tap does: resume it, or, while the server can't be reached, open the app at Home. */
private fun tapFor(context: Context, state: WidgetState, title: WidgetTitle): Action =
    open(context, if (state.unreachable != null) state.home else title.link)

/** "Harbor Lights. Home server could not be reached at 9:40 PM. Opens WatchMyMedia." */
private fun spokenFor(state: WidgetState, title: WidgetTitle): String {
    val server = state.unreachable ?: return title.spoken
    val at = state.unreachableAtMs?.let {
        " at " + DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT).format(Instant.ofEpochMilli(it).atZone(ZoneId.systemDefault()))
    }.orEmpty()
    return "${title.title}. $server could not be reached$at. Opens WatchMyMedia."
}

private fun style(size: Int, color: Color, bold: Boolean = false) =
    TextStyle(color = ColorProvider(color), fontSize = size.sp, fontWeight = if (bold) FontWeight.Medium else FontWeight.Normal)

private fun Color.dimmed(dim: Boolean) = if (dim) copy(alpha = DIM) else this

@Composable
private fun SmallTitles(context: Context, state: WidgetState, pictures: Map<String, Bitmap>, size: DpSize) {
    val first = state.titles.first()
    val dim = state.unreachable != null
    Column(GlanceModifier.fillMaxSize().clickable(tapFor(context, state, first)).semantics { contentDescription = spokenFor(state, first) }) {
        // The picture takes the height the text under it leaves: the
        // launcher's cells are rarely the 16:9 the picture is, and the size
        // it reports can be several dp more than the widget gets.
        Picture(first, pictures, dim, markSize = 30.dp, modifier = GlanceModifier.fillMaxWidth().defaultWeight())
        Spacer(GlanceModifier.height(8.dp))
        Text(first.title, style = style(14, WidgetColors.Text.dimmed(dim), bold = true), maxLines = 1)
        Spacer(GlanceModifier.height(2.dp))
        if (state.unreachable != null) Text("Can’t reach ${state.unreachable}", style = style(12, WidgetColors.Warning), maxLines = 1)
        else Text(first.line, style = style(12, WidgetColors.Muted), maxLines = 1)
    }
}

@Composable
private fun MediumTitles(context: Context, state: WidgetState, pictures: Map<String, Bitmap>, size: DpSize) {
    val first = state.titles.first()
    val dim = state.unreachable != null
    // The first takes 172 dp, as drawn, and never more than half the widget.
    val firstWidth = minOf(172.dp, (size.width - 36.dp) / 2)
    Row(GlanceModifier.fillMaxSize()) {
        Column(GlanceModifier.width(firstWidth).fillMaxHeight().clickable(tapFor(context, state, first)).semantics { contentDescription = spokenFor(state, first) }) {
            Picture(first, pictures, dim, markSize = 32.dp, modifier = GlanceModifier.fillMaxWidth().defaultWeight())
            Spacer(GlanceModifier.height(7.dp))
            Text(first.title, style = style(14, WidgetColors.Text.dimmed(dim), bold = true), maxLines = 1)
            Spacer(GlanceModifier.height(1.dp))
            Text(first.line, style = style(12, WidgetColors.Muted.dimmed(dim)), maxLines = 1)
        }
        Spacer(GlanceModifier.width(12.dp))
        Column(GlanceModifier.defaultWeight().fillMaxHeight()) {
            Row(
                GlanceModifier.fillMaxWidth().height(20.dp).clickable(open(context, state.home)),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (state.unreachable != null) {
                    Image(ImageProvider(R.drawable.ic_widget_warning), contentDescription = null, modifier = GlanceModifier.size(14.dp))
                    Spacer(GlanceModifier.width(6.dp))
                    Text("Can’t reach ${state.unreachable}", style = style(12, WidgetColors.Warning, bold = true), maxLines = 1)
                } else {
                    Text("Continue watching", style = style(12, WidgetColors.Muted, bold = true), maxLines = 1)
                }
            }
            state.titles.drop(1).forEach { title ->
                Spacer(GlanceModifier.height(8.dp))
                Column(GlanceModifier.fillMaxWidth().clickable(tapFor(context, state, title)).semantics { contentDescription = spokenFor(state, title) }) {
                    Text(title.title, style = style(13, WidgetColors.Text.dimmed(dim), bold = true), maxLines = 1)
                    Spacer(GlanceModifier.height(1.dp))
                    Text(title.line, style = style(12, WidgetColors.Muted.dimmed(dim)), maxLines = 1)
                    title.progress?.takeIf { it > 0f }?.let {
                        Spacer(GlanceModifier.height(4.dp))
                        LinearProgressIndicator(
                            it, GlanceModifier.fillMaxWidth().height(3.dp).cornerRadius(2.dp),
                            color = ColorProvider(WidgetColors.Accent.dimmed(dim)), backgroundColor = ColorProvider(WidgetColors.ThinTrack),
                        )
                    }
                }
            }
        }
    }
}

/** A title's picture: the app's mark at its top left, a play mark at its bottom right, how far in along its foot. */
@Composable
private fun Picture(title: WidgetTitle, pictures: Map<String, Bitmap>, dim: Boolean, markSize: Dp, modifier: GlanceModifier = GlanceModifier) {
    Box(modifier.cornerRadius(12.dp).background(WidgetColors.Picture)) {
        title.art?.let(pictures::get)?.let {
            Image(ImageProvider(it), contentDescription = null, modifier = GlanceModifier.fillMaxSize(), contentScale = ContentScale.Crop)
        }
        if (dim) Box(GlanceModifier.fillMaxSize().background(WidgetColors.Scrim)) {}
        Box(GlanceModifier.fillMaxSize().padding(8.dp), contentAlignment = Alignment.TopStart) {
            Box(GlanceModifier.size(22.dp).cornerRadius(7.dp).background(WidgetColors.Brand), contentAlignment = Alignment.Center) {
                Image(ImageProvider(R.drawable.ic_widget_reel), contentDescription = null, modifier = GlanceModifier.size(15.dp))
            }
        }
        if (!dim) {
            Box(GlanceModifier.fillMaxSize().padding(end = 8.dp, bottom = 12.dp), contentAlignment = Alignment.BottomEnd) {
                Box(GlanceModifier.size(markSize).cornerRadius(markSize / 2).background(WidgetColors.MarkGround), contentAlignment = Alignment.Center) {
                    Image(ImageProvider(R.drawable.ic_widget_play), contentDescription = null, modifier = GlanceModifier.size(markSize / 2))
                }
            }
        }
        title.progress?.let {
            Box(GlanceModifier.fillMaxSize(), contentAlignment = Alignment.BottomStart) {
                LinearProgressIndicator(
                    it, GlanceModifier.fillMaxWidth().height(4.dp),
                    color = ColorProvider(WidgetColors.Accent.dimmed(dim)), backgroundColor = ColorProvider(WidgetColors.Track),
                )
            }
        }
    }
}

/** The app's mark on its red tile, as the signed-out and empty widgets show it. */
@Composable
private fun Tile(size: Dp) {
    Box(GlanceModifier.size(size).cornerRadius(size * 0.3f).background(WidgetColors.Brand), contentAlignment = Alignment.Center) {
        Image(
            ImageProvider(R.drawable.ic_widget_reel), contentDescription = null, modifier = GlanceModifier.size(size * 0.6f),
            colorFilter = ColorFilter.tint(ColorProvider(Color.White)),
        )
    }
}

@Composable
private fun SignedOut(context: Context, medium: Boolean) {
    val signIn = open(context, null)
    if (medium) {
        Row(GlanceModifier.fillMaxSize().clickable(signIn)) {
            Tile(44.dp)
            Spacer(GlanceModifier.width(14.dp))
            Column(GlanceModifier.defaultWeight().fillMaxHeight()) {
                Text("Continue watching", style = style(15, WidgetColors.Text, bold = true), maxLines = 1)
                Spacer(GlanceModifier.height(6.dp))
                Text("Sign in to WatchMyMedia to see what you’re watching here.", style = style(13, WidgetColors.Soft), maxLines = 2)
                Spacer(GlanceModifier.defaultWeight())
                Pill("Sign in", WidgetColors.Brand, WidgetColors.Text, height = 40.dp)
            }
        }
    } else {
        Column(GlanceModifier.fillMaxSize().clickable(signIn)) {
            Tile(36.dp)
            Spacer(GlanceModifier.height(10.dp))
            Text("Sign in to see what you’re watching", style = style(14, WidgetColors.Text, bold = true), maxLines = 2)
            Spacer(GlanceModifier.defaultWeight())
            Pill("Sign in", WidgetColors.Brand, WidgetColors.Text, height = 36.dp, wide = true)
        }
    }
}

@Composable
private fun NothingToContinue(context: Context, state: WidgetState, medium: Boolean) {
    val browse = open(context, state.home)
    if (medium) {
        Row(GlanceModifier.fillMaxSize().clickable(browse)) {
            Tile(44.dp)
            Spacer(GlanceModifier.width(14.dp))
            Column(GlanceModifier.defaultWeight().fillMaxHeight()) {
                Text("Nothing to continue", style = style(15, WidgetColors.Text, bold = true), maxLines = 1)
                Spacer(GlanceModifier.height(6.dp))
                Text("What you start watching on any device shows up here.", style = style(13, WidgetColors.Soft), maxLines = 2)
                Spacer(GlanceModifier.defaultWeight())
                Pill("Browse", WidgetColors.Button, WidgetColors.Text, height = 40.dp)
            }
        }
    } else {
        Column(GlanceModifier.fillMaxSize().clickable(browse)) {
            Tile(36.dp)
            Spacer(GlanceModifier.height(10.dp))
            Text("Nothing to continue", style = style(14, WidgetColors.Text, bold = true), maxLines = 1)
            Spacer(GlanceModifier.height(6.dp))
            Text("What you start watching shows up here.", style = style(12, WidgetColors.Muted), maxLines = 2)
            Spacer(GlanceModifier.defaultWeight())
            Text("Browse", style = style(13, WidgetColors.Accent, bold = true), maxLines = 1)
        }
    }
}

@Composable
private fun Loading(medium: Boolean) {
    Row(GlanceModifier.fillMaxSize()) {
        Tile(if (medium) 44.dp else 36.dp)
        if (medium) {
            Spacer(GlanceModifier.width(14.dp))
            Text("Continue watching", style = style(15, WidgetColors.Text, bold = true), maxLines = 1)
        }
    }
}

@Composable
private fun Pill(label: String, ground: Color, text: Color, height: Dp, wide: Boolean = false) {
    Box(
        (if (wide) GlanceModifier.fillMaxWidth() else GlanceModifier.padding(horizontal = 20.dp)).height(height).cornerRadius(height / 2).background(ground),
        contentAlignment = Alignment.Center,
    ) {
        Text(label, style = style(if (height >= 40.dp) 14 else 13, text, bold = true), maxLines = 1)
    }
}
