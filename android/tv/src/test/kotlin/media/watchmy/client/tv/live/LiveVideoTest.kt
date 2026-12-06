package media.watchmy.client.tv.live

import android.os.Looper
import androidx.activity.ComponentActivity
import androidx.annotation.OptIn
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.Player
import androidx.media3.common.SimpleBasePlayer
import androidx.media3.common.TrackGroup
import androidx.media3.common.Tracks
import androidx.media3.common.util.UnstableApi
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.ui.LocalAppServices
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * The live picture across a channel change: the old channel's last frame
 * stays on screen until the new channel's first frame replaces it, with no
 * black between. The player is scripted with the events ExoPlayer sends when
 * the controller loads the next channel into it: the tracks empty for a new
 * stream, then the new tracks, then its first frame.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@OptIn(UnstableApi::class)
class LiveVideoTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun aChannelChangeKeepsThePictureUntilTheNewChannelsFirstFrame() {
        val player = ScriptedPlayer()
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides FakeAppServices(tv = true)) {
                TvTheme { LiveVideo(player) }
            }
        }
        player.load("4.1")
        assertTrue("Nothing has played: the surface starts covered", covered())
        player.renderFirstFrame()
        assertFalse("4.1's first frame shows", covered())

        // The controller loads 5.1 into the same player once the server says it plays.
        player.load("5.1")
        assertFalse("4.1's last frame stays while 5.1 loads", covered())
        player.prepared()
        assertFalse("5.1's tracks are known: still 4.1's frame, not black", covered())
        player.renderFirstFrame()
        assertFalse("5.1's first frame shows", covered())
    }

    private fun covered(): Boolean {
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
        return compose.onAllNodes(androidx.compose.ui.test.hasTestTag(LIVE_VIDEO_COVER), useUnmergedTree = true)
            .fetchSemanticsNodes().isNotEmpty()
    }
}

/** A player that does nothing itself: each call sends the events ExoPlayer would for that step of a load. */
@OptIn(UnstableApi::class)
private class ScriptedPlayer : SimpleBasePlayer(Looper.getMainLooper()) {
    private var state = State.Builder()
        .setAvailableCommands(
            Player.Commands.Builder().addAll(
                Player.COMMAND_GET_TRACKS,
                Player.COMMAND_GET_TIMELINE,
                Player.COMMAND_GET_CURRENT_MEDIA_ITEM,
                Player.COMMAND_GET_METADATA,
            ).build(),
        )
        .build()
    private var channel = ""

    override fun getState(): State = state

    override fun handleSetVideoOutput(videoOutput: Any): ListenableFuture<*> = Futures.immediateVoidFuture()

    override fun handleClearVideoOutput(videoOutput: Any?): ListenableFuture<*> = Futures.immediateVoidFuture()

    /** A new stream in place of the last one: ExoPlayer has no tracks for it yet. */
    fun load(number: String) {
        channel = number
        update(item(number, Tracks.EMPTY), Player.STATE_BUFFERING)
    }

    /** The stream's playlist and first segment are read: its tracks are known. */
    fun prepared() = update(item(channel, VIDEO), Player.STATE_BUFFERING)

    fun renderFirstFrame() {
        state = state.buildUpon().setPlaylist(listOf(item(channel, VIDEO))).setNewlyRenderedFirstFrame(true).build()
        invalidateState()
        state = state.buildUpon().setNewlyRenderedFirstFrame(false).build()
    }

    private fun update(item: MediaItemData, playbackState: Int) {
        state = state.buildUpon().setPlaylist(listOf(item)).setPlaybackState(playbackState).build()
        invalidateState()
    }

    private fun item(number: String, tracks: Tracks) = MediaItemData.Builder(number)
        .setMediaItem(MediaItem.Builder().setMediaId(number).build())
        .setTracks(tracks)
        .build()

    private companion object {
        val VIDEO = Tracks(
            listOf(
                Tracks.Group(
                    TrackGroup(Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H264).setWidth(1920).setHeight(1080).build()),
                    false, intArrayOf(C.FORMAT_HANDLED), booleanArrayOf(true),
                ),
            ),
        )
    }
}
