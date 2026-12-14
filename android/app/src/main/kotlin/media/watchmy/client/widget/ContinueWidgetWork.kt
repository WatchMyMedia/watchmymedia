package media.watchmy.client.widget

import android.content.Context
import android.graphics.Bitmap
import androidx.glance.appwidget.GlanceAppWidgetManager
import androidx.glance.appwidget.updateAll
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequest
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import coil3.SingletonImageLoader
import coil3.request.ImageRequest
import coil3.request.SuccessResult
import coil3.request.allowHardware
import coil3.size.Scale
import coil3.toBitmap
import java.util.concurrent.TimeUnit
import media.watchmy.client.WatchMyMediaApp
import media.watchmy.client.model.AppServices

/**
 * The widget's refreshes with the app closed: every 15 minutes, the
 * shortest period Android allows periodic work, with a network, while a
 * widget is placed; and one at once when the first is placed. Android runs
 * them when it chooses within each period, later while the phone is idle.
 * The receiver schedules them when the first widget is placed and cancels
 * them when the last is taken away, so the app does no work for a widget
 * no one has.
 */
internal object ContinueWidgetWork {
    const val NAME = "continue-widget"
    const val NOW = "continue-widget-now"

    private val network = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()

    fun schedule(context: Context) {
        val work = WorkManager.getInstance(context)
        work.enqueueUniquePeriodicWork(
            NAME, ExistingPeriodicWorkPolicy.UPDATE,
            PeriodicWorkRequestBuilder<ContinueWidgetWorker>(PeriodicWorkRequest.MIN_PERIODIC_INTERVAL_MILLIS, TimeUnit.MILLISECONDS).setConstraints(network).build(),
        )
        work.enqueueUniqueWork(NOW, ExistingWorkPolicy.REPLACE, OneTimeWorkRequestBuilder<ContinueWidgetWorker>().build())
    }

    fun cancel(context: Context) {
        val work = WorkManager.getInstance(context)
        work.cancelUniqueWork(NAME)
        work.cancelUniqueWork(NOW)
    }
}

/** One refresh ([WatchMyMediaApp.refreshContinueWidget]); a server that doesn't answer waits for the next. */
class ContinueWidgetWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        (applicationContext as? WatchMyMediaApp)?.refreshContinueWidget()
        return Result.success()
    }
}

/** [ContinueWidgetRefresh] for this app: its services, the no-backup store, Glance's widgets and the app's image loader. */
internal fun continueWidgetRefresh(context: Context, services: () -> AppServices): ContinueWidgetRefresh {
    val app = context.applicationContext
    return ContinueWidgetRefresh(
        services = services,
        store = ContinueWidgetStore(app),
        placed = { GlanceAppWidgetManager(app).getGlanceIds(ContinueWidget::class.java).isNotEmpty() },
        fetchArt = { url -> loadArt(app, url) },
        show = { ContinueWidget().updateAll(app) },
    )
}

/** A picture at about the size the widget draws it, as a software bitmap a widget can carry. */
private suspend fun loadArt(context: Context, url: String): Bitmap? {
    val request = ImageRequest.Builder(context).data(url).size(ART_WIDTH, ART_HEIGHT).scale(Scale.FILL).allowHardware(false).build()
    return (SingletonImageLoader.get(context).execute(request) as? SuccessResult)?.image?.toBitmap()
}

/** 16:9, about the first title's picture on a dense screen; three of them stay well under a widget's bitmap allowance. */
private const val ART_WIDTH = 480
private const val ART_HEIGHT = 270
