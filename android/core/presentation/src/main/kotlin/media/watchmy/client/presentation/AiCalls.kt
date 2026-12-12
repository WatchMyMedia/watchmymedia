package media.watchmy.client.presentation

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive

/**
 * [block], with the data layer's CancellationException (the account changed
 * while it asked) caught here as a failure rather than ending the collector
 * that asked; this coroutine's own cancellation goes on.
 */
internal suspend fun <T> aiCall(block: suspend () -> T): Result<T> = try {
    Result.success(block())
} catch (e: CancellationException) {
    currentCoroutineContext().ensureActive()
    Result.failure(e)
} catch (e: Exception) {
    Result.failure(e)
}
