package media.watchmy.client.tv.live

import android.view.KeyEvent
import media.watchmy.client.tv.components.RailSection
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LiveRemoteTest {
    @Test fun `with the controls hidden the arrows open On now or the guide and OK the controls`() {
        assertEquals(LiveAction.ChannelsBefore, liveKeyAction(KeyEvent.KEYCODE_DPAD_UP, null, false, false, false))
        assertEquals(LiveAction.ChannelsAfter, liveKeyAction(KeyEvent.KEYCODE_DPAD_DOWN, null, false, false, false))
        assertEquals(LiveAction.Channels, liveKeyAction(KeyEvent.KEYCODE_DPAD_LEFT, null, false, false, false))
        assertEquals(LiveAction.Guide, liveKeyAction(KeyEvent.KEYCODE_DPAD_RIGHT, null, false, false, false))
        assertEquals(LiveAction.Controls, liveKeyAction(KeyEvent.KEYCODE_DPAD_CENTER, null, false, false, false))
        for (code in listOf(KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.KEYCODE_DPAD_RIGHT, KeyEvent.KEYCODE_DPAD_UP, KeyEvent.KEYCODE_DPAD_DOWN, KeyEvent.KEYCODE_DPAD_CENTER)) {
            assertEquals(LiveAction.Pass, liveKeyAction(code, null, true, false, false))
        }
    }

    @Test fun `channel keys open On now before or after and never tune by themselves`() {
        for (controls in listOf(false, true)) {
            for (code in listOf(KeyEvent.KEYCODE_CHANNEL_DOWN, KeyEvent.KEYCODE_PAGE_UP)) {
                assertEquals(LiveAction.ChannelsBefore, liveKeyAction(code, null, controls, false, false))
            }
            for (code in listOf(KeyEvent.KEYCODE_CHANNEL_UP, KeyEvent.KEYCODE_PAGE_DOWN)) {
                assertEquals(LiveAction.ChannelsAfter, liveKeyAction(code, null, controls, false, false))
            }
        }
        // In a panel the list moves itself; the keys don't open another or step.
        for (panel in listOf(LivePanel.Channels, LivePanel.Quality, LivePanel.Number)) {
            for (code in listOf(KeyEvent.KEYCODE_CHANNEL_UP, KeyEvent.KEYCODE_CHANNEL_DOWN, KeyEvent.KEYCODE_PAGE_UP, KeyEvent.KEYCODE_PAGE_DOWN)) {
                assertEquals(LiveAction.Swallow, liveKeyAction(code, panel, true, false, false))
            }
        }
        for (code in KeyEvent.KEYCODE_DPAD_UP..KeyEvent.KEYCODE_DPAD_CENTER) for (panel in listOf(null) + LivePanel.entries) for (controls in listOf(false, true)) {
            val action = liveKeyAction(code, panel, controls, false, false)
            assertTrue("$code in $panel stepped", action != LiveAction.NextChannel && action != LiveAction.PreviousChannel)
        }
    }

    @Test fun `a channel cast to this TV keeps stepping with the arrows and the channel keys`() {
        assertEquals(LiveAction.NextChannel, liveKeyAction(KeyEvent.KEYCODE_DPAD_UP, null, false, false, false, cast = true))
        assertEquals(LiveAction.PreviousChannel, liveKeyAction(KeyEvent.KEYCODE_DPAD_DOWN, null, false, false, false, cast = true))
        assertEquals(LiveAction.Swallow, liveKeyAction(KeyEvent.KEYCODE_DPAD_LEFT, null, false, false, false, cast = true))
        assertEquals(LiveAction.Swallow, liveKeyAction(KeyEvent.KEYCODE_DPAD_RIGHT, null, false, false, false, cast = true))
        for (panel in listOf(null, LivePanel.Quality)) for (controls in listOf(false, true)) {
            assertEquals(LiveAction.NextChannel, liveKeyAction(KeyEvent.KEYCODE_CHANNEL_UP, panel, controls, false, false, cast = true))
            assertEquals(LiveAction.PreviousChannel, liveKeyAction(KeyEvent.KEYCODE_CHANNEL_DOWN, panel, controls, false, false, cast = true))
        }
    }

    @Test fun `the guide over the picture moves with the arrows and keeps the transport keys`() {
        for (code in listOf(KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.KEYCODE_DPAD_RIGHT, KeyEvent.KEYCODE_DPAD_UP, KeyEvent.KEYCODE_DPAD_DOWN, KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_CHANNEL_UP, KeyEvent.KEYCODE_PAGE_DOWN)) {
            assertEquals(LiveAction.Pass, liveKeyAction(code, LivePanel.Guide, false, false, false))
        }
        assertEquals("The guide's programmes offer their own recording", LiveAction.Pass, liveKeyAction(KeyEvent.KEYCODE_MEDIA_RECORD, LivePanel.Guide, false, false, false))
        assertEquals(LiveAction.TogglePause, liveKeyAction(KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE, LivePanel.Guide, false, false, false))
        assertEquals(LiveAction.LastChannel, liveKeyAction(KeyEvent.KEYCODE_LAST_CHANNEL, LivePanel.Guide, false, false, false))
        assertEquals(LiveAction.Guide, liveKeyAction(KeyEvent.KEYCODE_GUIDE, LivePanel.Guide, false, false, false))
    }

    @Test fun `live transport never routes rewind fast forward or next episode to a file operation`() {
        for (panel in listOf(null) + LivePanel.entries) {
            assertEquals(LiveAction.TogglePause, liveKeyAction(KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE, panel, true, false, false))
            assertEquals(LiveAction.Play, liveKeyAction(KeyEvent.KEYCODE_MEDIA_PLAY, panel, true, false, false))
            assertEquals(LiveAction.Pause, liveKeyAction(KeyEvent.KEYCODE_MEDIA_PAUSE, panel, true, false, false))
            for (code in listOf(KeyEvent.KEYCODE_MEDIA_REWIND, KeyEvent.KEYCODE_MEDIA_FAST_FORWARD, KeyEvent.KEYCODE_MEDIA_NEXT)) {
                assertEquals(LiveAction.Swallow, liveKeyAction(code, panel, true, false, false))
            }
        }
    }

    @Test fun `Stop always leaves and Back closes panel then controls then player`() {
        for (panel in listOf(null) + LivePanel.entries) for (terminal in listOf(false, true)) for (prompt in listOf(false, true)) {
            assertEquals(LiveAction.Leave, liveKeyAction(KeyEvent.KEYCODE_MEDIA_STOP, panel, true, terminal, prompt))
        }
        assertEquals(LiveBackAction.ClosePanel, liveBackAction(LivePanel.Channels, true, false, false))
        assertEquals(LiveBackAction.ClosePanel, liveBackAction(LivePanel.Guide, false, false, false))
        assertEquals(LiveBackAction.HideControls, liveBackAction(null, true, false, false))
        assertEquals(LiveBackAction.Leave, liveBackAction(null, false, false, false))
        assertEquals(LiveBackAction.Leave, liveBackAction(null, true, true, false))
        assertEquals(LiveBackAction.KeepWatching, liveBackAction(null, true, false, true))
    }

    @Test fun `Back during a change stays on the channel being left, and after a failed one goes back to it`() {
        for (controls in listOf(false, true)) {
            assertEquals(LiveBackAction.Stay, liveBackAction(null, controls, false, false, changing = true))
            assertEquals(LiveBackAction.Stay, liveBackAction(null, controls, true, false, failed = true))
        }
        // An open panel closes first: On now opened from the failed change returns to its buttons.
        assertEquals(LiveBackAction.ClosePanel, liveBackAction(LivePanel.Channels, false, false, false, changing = true))
        assertEquals(LiveBackAction.ClosePanel, liveBackAction(LivePanel.Channels, false, true, false, failed = true))
    }

    @Test fun `Guide, Last and Record are the remote's own keys`() {
        for (panel in listOf(null, LivePanel.Channels)) {
            assertEquals(LiveAction.LastChannel, liveKeyAction(KeyEvent.KEYCODE_LAST_CHANNEL, panel, true, false, false))
            assertEquals(LiveAction.Record, liveKeyAction(KeyEvent.KEYCODE_MEDIA_RECORD, panel, false, false, false))
        }
        // Guide leaves for the guide even from a stopped channel or the still-watching prompt.
        for ((terminal, prompt) in listOf(false to false, true to false, false to true)) {
            assertEquals(LiveAction.Guide, liveKeyAction(KeyEvent.KEYCODE_GUIDE, null, true, terminal, prompt))
        }
        assertEquals("A stopped channel's prompt keeps the remote for its buttons", LiveAction.Pass, liveKeyAction(KeyEvent.KEYCODE_LAST_CHANNEL, null, true, true, false))
    }

    @Test fun `numeric remotes support digits subchannels and delete without treating Back as delete`() {
        for (n in 0..9) {
            assertEquals('0' + n, liveNumberKey(KeyEvent.KEYCODE_0 + n))
            assertEquals('0' + n, liveNumberKey(KeyEvent.KEYCODE_NUMPAD_0 + n))
        }
        assertEquals('.', liveNumberKey(KeyEvent.KEYCODE_PERIOD))
        assertEquals('.', liveNumberKey(KeyEvent.KEYCODE_MINUS))
        assertEquals('\b', liveNumberKey(KeyEvent.KEYCODE_DEL))
        assertNull(liveNumberKey(KeyEvent.KEYCODE_BACK))
    }

    @Test fun `old servers keep established rail sections and Live TV is inserted only when available`() {
        assertEquals(listOf("Search", "Home", "TV Shows", "Movies", "Settings"), RailSection.shown(false).map { it.label })
        assertEquals(listOf("Search", "Home", "TV Shows", "Movies", "Live TV", "Settings"), RailSection.shown(true).map { it.label })
    }
}
