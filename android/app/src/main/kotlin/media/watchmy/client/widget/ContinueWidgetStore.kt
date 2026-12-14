package media.watchmy.client.widget

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import java.io.File
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update

/**
 * The widget's state and pictures, in a folder of the app's no-backup
 * storage: never backed up, never restored to another phone, and gone with
 * [clear] when the account it was for signs out. The state is written to a
 * file beside it and renamed over it, so the widget never reads half of it.
 */
internal class ContinueWidgetStore(folder: () -> File) {
    constructor(dir: File) : this({ dir })

    // Looked up on first use, off the main thread: noBackupFilesDir reads the disk.
    constructor(context: Context) : this({ File(context.noBackupFilesDir, FOLDER) })

    private val dir by lazy(folder)
    private val state by lazy { File(dir, STATE) }

    fun read(): WidgetState? = synchronized(LOCK) {
        state.takeIf { it.isFile }?.let { runCatching { it.readText() }.getOrNull() }?.let(::widgetStateFromJson)
    }

    /** Keeps [next], and drops the pictures it no longer shows. */
    fun write(next: WidgetState) = synchronized(LOCK) {
        dir.mkdirs()
        val tmp = File(dir, "$STATE.tmp")
        tmp.writeText(next.toJson())
        if (!tmp.renameTo(state)) {
            state.delete()
            tmp.renameTo(state)
        }
        val shown = next.titles.mapNotNull { it.art }.toSet()
        dir.listFiles()?.filter { it.name.startsWith(ART_PREFIX) && it.name !in shown }?.forEach { it.delete() }
        version.update { it + 1 }
    }

    fun hasArt(name: String): Boolean = File(dir, name).isFile

    fun saveArt(name: String, bitmap: Bitmap): Unit = synchronized(LOCK) {
        dir.mkdirs()
        val tmp = File(dir, "$name.tmp")
        tmp.outputStream().use { bitmap.compress(Bitmap.CompressFormat.JPEG, ART_QUALITY, it) }
        tmp.renameTo(File(dir, name))
    }

    fun art(name: String): Bitmap? = File(dir, name).takeIf { it.isFile }?.let { BitmapFactory.decodeFile(it.path) }

    /** Everything the widget kept: signed out, or the widget taken off the home screen. */
    fun clear(): Unit = synchronized(LOCK) {
        dir.deleteRecursively()
        version.update { it + 1 }
    }

    companion object {
        const val FOLDER = "continue-widget"
        const val STATE = "state.json"
        const val ART_PREFIX = "art-"
        private const val ART_QUALITY = 85
        private val LOCK = Any()

        /**
         * Moves on with every write and clear in this process. A widget's
         * Glance session stays open a while after it draws, and asking it to
         * update then only composes it again: it reloads when this moves.
         */
        val version = MutableStateFlow(0L)

        /** A picture's file: one name for one server's picture, so one kept already isn't fetched again. */
        fun artName(serverId: String, path: String): String =
            ART_PREFIX + java.security.MessageDigest.getInstance("SHA-256")
                .digest("$serverId\u0000$path".toByteArray(Charsets.UTF_8))
                .take(12).joinToString("") { "%02x".format(it) } + ".jpg"
    }
}
