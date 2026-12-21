package media.watchmy.client

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import media.watchmy.client.model.SavedServer
import media.watchmy.client.model.Server
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class LocalNetworkGateTest {
    private val home = listOf("http://192.168.1.20:27587", "https://tv.example.net")

    /** A server that answers from the [from]th try on, as one does once the network is allowed. */
    private class Caster(private val from: Int) {
        var tries = 0
        fun reach(): String? = if (++tries >= from) "reached" else null
    }

    @Test fun `a cast from a server that answers asks nothing`() = runTest {
        val question = LocalNetworkQuestion(open = false) { error("not looked at") }
        assertEquals("reached", question.reaching(home) { "reached" })
        assertFalse(question.open.value)
    }

    @Test fun `a cast from a server at home asks when it can't be reached, and tries again after the answer`() = runTest {
        val question = LocalNetworkQuestion(open = false) { true }
        val caster = Caster(from = 2)
        val cast = async { question.reaching(home) { caster.reach() } }
        runCurrent()
        assertTrue("asking", question.open.value)
        advanceTimeBy(30_000)
        runCurrent()
        assertFalse("waiting for the answer", cast.isCompleted)
        question.answer()
        assertEquals("reached", cast.await())
        assertEquals(2, caster.tries)
    }

    @Test fun `no one at the TV takes the question away after a while, and the cast ends`() = runTest {
        val question = LocalNetworkQuestion(open = false) { true }
        val cast = async { question.reaching(home) { null } }
        advanceTimeBy(LocalNetworkQuestion.ANSWER_TIMEOUT_MS - 1)
        runCurrent()
        assertTrue(question.open.value)
        advanceTimeBy(2)
        runCurrent()
        assertFalse(question.open.value)
        assertNull(cast.await())
    }

    @Test fun `a cast waits for a question that is up already, and leaves it up`() = runTest {
        val question = LocalNetworkQuestion(open = true) { true }
        val cast = async { question.reaching(home) { null } }
        advanceTimeBy(LocalNetworkQuestion.ANSWER_TIMEOUT_MS + 1)
        runCurrent()
        assertNull(cast.await())
        assertTrue("the app's screens still wait behind it", question.open.value)
    }

    @Test fun `nothing is asked when access isn't why, was refused before, or isn't needed`() = runTest {
        val elsewhere = LocalNetworkQuestion(open = false) { error("not looked at") }
        assertNull(elsewhere.reaching(listOf("https://tv.example.net", "http://203.0.113.5:27587")) { null })
        assertFalse(elsewhere.open.value)
        val refused = LocalNetworkQuestion(open = false) { false }
        assertNull(refused.reaching(home) { null })
        assertFalse(refused.open.value)
    }

    @Test fun `the app asks as it opens only for a server at home it is signed in to`() {
        fun signedInTo(url: String, signedIn: Boolean = true) = atHome(SavedServer(Server("srv-1", "Harbour House", url, "3.3.0", 40), "Sam", signedIn, 0))
        assertTrue(signedInTo("http://192.168.1.20:27587"))
        assertTrue(signedInTo("http://nas.local:27587"))
        assertFalse("signed out: its sign-in is on the first screen", signedInTo("http://192.168.1.20:27587", signedIn = false))
        assertFalse(signedInTo("https://tv.example.net"))
        assertFalse("reached over a tailnet", signedInTo("http://100.101.102.103:27587"))
        assertFalse("this device itself", signedInTo("http://127.0.0.1:27610"))
    }
}
