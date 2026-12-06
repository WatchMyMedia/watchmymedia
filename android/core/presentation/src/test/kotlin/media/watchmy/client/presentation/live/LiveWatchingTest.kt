package media.watchmy.client.presentation.live

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeLivePlaybackController
import media.watchmy.client.model.LastChannels
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.PlayerStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class LiveWatchingTest {
    private val news = LiveChannel("news", "antenna", "4.1", "Northfield News")
    private val bake = LiveChannel("bake", "antenna", "7.1", "Valley Kitchen")
    private val ferry = LiveChannel("ferry", "antenna", "9.1", "Harbour TV")
    private val channels = listOf(news, bake, ferry)

    private class Made(val watching: LiveWatching, val controllers: MutableList<FakeLivePlaybackController>, val kept: LastChannels.InMemory)

    private fun TestScope.made(kept: LastChannels.InMemory = LastChannels.InMemory(), key: String? = "server-1/7"): Made {
        val controllers = mutableListOf<FakeLivePlaybackController>()
        val watching = LiveWatching({
            FakeLivePlaybackController(scope = backgroundScope, clock = { testScheduler.currentTime }, latencyMs = TUNE_MS).also { controllers += it }
        }, kept, key)
        return Made(watching, controllers, kept)
    }

    private fun TestScope.tuned() { advanceTimeBy(TUNE_MS + 1); runCurrent() }

    @Test fun `one controller serves Live TV until the person leaves it`() = runTest {
        val m = made()
        assertNull("nothing is made before a pick", m.watching.current.value)
        m.watching.watch(news)
        tuned()
        val first = m.watching.controller()
        m.watching.watch(bake)
        tuned()
        assertSame(first, m.watching.controller())
        assertEquals(1, m.controllers.size)
        m.watching.leave()
        assertNull(m.watching.current.value)
        assertEquals(PlayerStatus.Ended, first.state.value.status)
        m.watching.release()
    }

    @Test fun `the channel left becomes Last channel and is kept on the device`() = runTest {
        val m = made()
        m.watching.watch(news)
        tuned()
        assertNull("the first channel leaves none", m.watching.lastChannelId.value)
        m.watching.watch(bake)
        tuned()
        assertEquals(news.id, m.watching.lastChannelId.value)
        assertEquals(news, m.watching.lastChannel(channels))
        assertEquals(news.id, m.kept.recalled("server-1/7"))
        m.watching.release()
        val again = made(m.kept)
        assertEquals("a later visit, and a later start of the app, recall it", news.id, again.watching.lastChannelId.value)
        again.watching.release()
    }

    @Test fun `Last channel goes back and forth`() = runTest {
        val m = made()
        m.watching.watch(news)
        tuned()
        m.watching.watch(bake)
        tuned()
        assertTrue(m.watching.watchLast(channels))
        tuned()
        assertEquals(news, m.watching.controller().state.value.target?.channel)
        assertEquals(bake.id, m.watching.lastChannelId.value)
        m.watching.release()
    }

    @Test fun `Last channel is not offered for the channel playing, nor once it is no longer listed`() = runTest {
        val m = made(LastChannels.InMemory().apply { keep("server-1/7", news.id) })
        assertEquals(news, m.watching.lastChannel(channels))
        m.watching.watch(news)
        tuned()
        assertNull(m.watching.lastChannel(channels))
        assertNull(m.watching.onNow(channels).last)
        assertNull(m.watching.lastChannel(listOf(bake)))
        assertFalse(m.watching.watchLast(listOf(bake)))
        m.watching.release()
    }

    @Test fun `On now opens on Last channel when there is one, else on the channel being watched`() = runTest {
        val m = made()
        m.watching.watch(news)
        tuned()
        assertEquals(news.id, m.watching.onNow(channels).opening(news.id))
        m.watching.watch(bake)
        tuned()
        val onNow = m.watching.onNow(channels)
        assertEquals(news, onNow.last)
        assertEquals(channels, onNow.channels)
        assertEquals(OnNow.LAST, onNow.opening(bake.id))
        m.watching.release()
    }

    @Test fun `staying on the channel a change is leaving puts Last channel back`() = runTest {
        val m = made()
        m.watching.watch(ferry)
        tuned()
        m.watching.watch(news)
        tuned()
        assertEquals(ferry.id, m.watching.lastChannelId.value)
        m.watching.watch(bake)
        runCurrent()
        assertEquals("while it tunes, the channel left is Last channel", news.id, m.watching.lastChannelId.value)
        assertEquals("and On now offers it, as the way back", news, m.watching.lastChannel(channels))
        assertEquals(news, m.watching.watching())
        m.watching.stay()
        runCurrent()
        val state = m.watching.controller().state.value
        assertEquals(news, state.target?.channel)
        assertEquals(PlayerStatus.Playing, state.status)
        assertEquals(ferry.id, m.watching.lastChannelId.value)
        m.watching.release()
    }

    @Test fun `a second pick during a change keeps the channel it is leaving as Last channel`() = runTest {
        val m = made()
        m.watching.watch(news)
        tuned()
        m.watching.watch(bake)
        runCurrent()
        m.watching.watch(ferry)
        runCurrent()
        assertEquals(news.id, m.watching.lastChannelId.value)
        tuned()
        assertEquals(ferry, m.watching.controller().state.value.target?.channel)
        assertEquals(news.id, m.watching.lastChannelId.value)
        m.watching.release()
    }

    @Test fun `picking the channel a change is leaving stays on it`() = runTest {
        val m = made()
        m.watching.watch(news)
        tuned()
        m.watching.watch(bake)
        runCurrent()
        m.watching.watch(news)
        runCurrent()
        val state = m.watching.controller().state.value
        assertEquals(news, state.target?.channel)
        assertEquals("no tune: it was still playing", PlayerStatus.Playing, state.status)
        assertNull(m.watching.lastChannelId.value)
        m.watching.release()
    }

    @Test fun `a failed change offers the channel left, and going back puts Last channel back`() = runTest {
        val m = made()
        m.watching.watch(ferry)
        tuned()
        m.watching.watch(news)
        tuned()
        m.controllers.single().nextFailure = "no_signal"
        m.watching.watch(bake)
        tuned()
        val failed = m.watching.controller().state.value
        assertEquals(PlayerStatus.Error, failed.status)
        assertEquals(news, failed.change?.from)
        assertEquals(news, m.watching.lastChannel(channels))
        assertTrue(m.watching.watchLast(channels))
        runCurrent()
        assertEquals(news, m.watching.controller().state.value.target?.channel)
        assertEquals(PlayerStatus.Playing, m.watching.controller().state.value.status)
        assertEquals(ferry.id, m.watching.lastChannelId.value)
        m.watching.release()
    }

    @Test fun `picking the channel already playing changes nothing`() = runTest {
        val m = made()
        m.watching.watch(news)
        tuned()
        val session = m.watching.controller().state.value.session
        m.watching.watch(news)
        runCurrent()
        assertSame(session, m.watching.controller().state.value.session)
        assertNull(m.watching.lastChannelId.value)
        m.watching.release()
    }

    @Test fun `with no sign-in to keep it under, Last channel is for this visit only`() = runTest {
        val kept = LastChannels.InMemory()
        val m = made(kept, key = null)
        m.watching.watch(news)
        tuned()
        m.watching.watch(bake)
        tuned()
        assertEquals(news.id, m.watching.lastChannelId.value)
        assertNull(kept.recalled("server-1/7"))
        m.watching.release()
    }

    @Test fun `after release nothing tunes`() = runTest {
        val m = made()
        m.watching.release()
        m.watching.watch(news)
        assertNull(m.watching.current.value)
        assertNotNull(m.watching)
    }

    private companion object {
        const val TUNE_MS = 1_000L
    }
}
