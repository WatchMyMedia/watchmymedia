package media.watchmy.client.presentation.signin

import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeAuthRepository
import media.watchmy.client.fake.FakeServerRepository
import media.watchmy.client.fake.MediaServer
import media.watchmy.client.fake.OfficeMini
import media.watchmy.client.fake.RemoteHome
import media.watchmy.client.presentation.MainDispatcherRule
import media.watchmy.client.presentation.TestAuth
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.DiscoveredServer
import media.watchmy.client.model.PairingState
import media.watchmy.client.model.ReadAddress
import media.watchmy.client.model.SavedServer
import media.watchmy.client.model.Server
import media.watchmy.client.model.ServerRepository
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

class SignInViewModelTest {
    @get:Rule val main = MainDispatcherRule(UnconfinedTestDispatcher())

    private val auth = TestAuth()
    private val vm by lazy { SignInViewModel(auth, FakeServerRepository(signedIn = false)) }

    @Test fun `signs in and clears the password`() = runTest {
        vm.setName(" sam ")
        vm.setPassword("password")
        vm.signIn()
        assertEquals("sam", auth.user.value?.name)
        val s = vm.state.value
        assertFalse(s.busy)
        assertEquals("", s.password)
        assertNull(s.error)
    }

    @Test fun `a wrong password says so`() = runTest {
        vm.setName("sam")
        vm.setPassword("nope")
        vm.signIn()
        assertNull(auth.user.value)
        assertEquals("Wrong name or password.", vm.state.value.error)
        assertEquals("nope", vm.state.value.password)
    }

    @Test fun `a server that wants a browser check signs in by code instead`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        assertFalse(vm.state.value.codeSignIn)
        servers.select(RemoteHome)
        assertTrue(vm.state.value.codeSignIn)
        assertEquals("KQ7F2W", (vm.state.value.pairing as PairingState.Waiting).code.code)
        vm.setName("sam")
        vm.setPassword("password")
        assertFalse("no password sign-in here", vm.state.value.canSubmit)
        advanceUntilIdle()
        assertTrue(vm.state.value.pairing is PairingState.Approved)
        assertEquals("Sam", auth.user.value?.name)
    }

    @Test fun `signing out after a code sign-in shows a new code, not the approved one`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        servers.select(RemoteHome)
        advanceUntilIdle()
        assertTrue(vm.state.value.pairing is PairingState.Approved)

        auth.signOut()
        assertTrue(vm.state.value.codeSignIn)
        assertEquals("KQ7F2W", (vm.state.value.pairing as PairingState.Waiting).code.code)
        advanceUntilIdle()
        assertEquals("Sam", auth.user.value?.name)
    }

    @Test fun `signing out after a password sign-in starts the form over`() = runTest {
        vm.setName("sam")
        vm.setPassword("password")
        vm.signIn()
        assertEquals("sam", auth.user.value?.name)
        auth.signOut()
        assertEquals(SignInViewModel.State(), vm.state.value.copy(revision = 0))
    }

    @Test fun `a server that turned the browser check on since turns to a code`() = runTest {
        auth.signInFailure = ApiException(403, "This server asks for a browser check before password sign-in. Sign in with a code instead.")
        vm.setName("sam")
        vm.setPassword("password")
        vm.signIn()
        assertTrue(vm.state.value.codeSignIn)
        assertNull(vm.state.value.error)
        assertTrue(vm.state.value.pairing is PairingState.Waiting)
    }

    @Test fun `throttling asks to wait`() = runTest {
        auth.signInFailure = ApiException(429, "too many requests")
        vm.setName("sam")
        vm.setPassword("password")
        vm.signIn()
        assertEquals("Too many tries. Wait a minute, then try again.", vm.state.value.error)
    }

    @Test fun `other failures show the server's message`() = runTest {
        auth.signInFailure = ApiException(null, "Couldn't reach 192.168.1.20.")
        vm.setName("sam")
        vm.setPassword("password")
        vm.signIn()
        assertEquals("Couldn't reach 192.168.1.20.", vm.state.value.error)
    }

    @Test fun `empty fields are caught before asking the server`() = runTest {
        vm.signIn()
        assertEquals("Enter your name and password.", vm.state.value.error)
        vm.setName("sam")
        assertNull("typing clears the error", vm.state.value.error)
        assertFalse(vm.state.value.canSubmit)
    }

    @Test fun `show password toggles`() {
        vm.toggleShowPassword()
        assertTrue(vm.state.value.showPassword)
        vm.toggleShowPassword()
        assertFalse(vm.state.value.showPassword)
    }

    @Test fun `exposes the current server`() {
        assertEquals("Living room server", vm.server.value?.server?.name)
    }

    @Test fun `another server starts the form over`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        auth.signInFailure = ApiException(401, "wrong")
        vm.setName("admin")
        vm.setPassword("nope")
        vm.signIn()
        assertEquals("Wrong name or password.", vm.state.value.error)
        servers.select(OfficeMini)
        val s = vm.state.value
        assertEquals("", s.name)
        assertEquals("", s.password)
        assertNull(s.error)
    }

    @Test fun `a server with no accounts sends you to its web page, then signs in once it has one`() = runTest {
        val servers = NewServer()
        val vm = SignInViewModel(auth, servers)
        assertTrue(vm.state.value.setupRequired)
        vm.setName("sam")
        vm.setPassword("password")
        assertFalse("no sign-in before the first account", vm.state.value.canSubmit)

        vm.checkSetup(quiet = true)
        advanceUntilIdle()
        assertTrue(vm.state.value.setupRequired)
        assertNull("coming back says nothing while it waits", vm.state.value.error)
        vm.checkSetup()
        advanceUntilIdle()
        assertEquals("No account on this server yet. Make one on its web page first.", vm.state.value.error)

        servers.setUp = true
        vm.checkSetup(quiet = true)
        advanceUntilIdle()
        assertFalse(vm.state.value.setupRequired)
        assertFalse(vm.state.value.checking)
        assertFalse("the saved server knows too", servers.current.value!!.server.setupRequired)
    }

    @Test fun `a server with passkeys at this address offers Sign in with a passkey under the form`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        assertFalse("the Living room server has none", vm.state.value.passkeyButton)
        servers.select(MediaServer)
        assertTrue(vm.state.value.passkeyButton)
        assertFalse(vm.state.value.codeSignIn)
        vm.setName("sam")
        vm.setPassword("password")
        assertTrue("the password still signs in", vm.state.value.canSubmit)
    }

    @Test fun `no passkey button over plain http to a name, though the server says someone has one`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        servers.select(MediaServer.copy(baseUrl = "http://media.example.com:27587"))
        assertFalse(vm.state.value.passkeys)
        assertFalse(vm.state.value.passkeyButton)
        assertFalse("the password signs in", vm.state.value.codeSignIn)
    }

    @Test fun `a passkey added while this device is signed out shows once the screen asks the server again`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        // Chosen before anyone had a passkey for it: signed out, nothing else would tell this device.
        servers.select(MediaServer.copy(passkeys = false))
        vm.setName("sam")
        vm.setPassword("secret")
        assertFalse(vm.state.value.passkeyButton)
        vm.checkServer()
        advanceUntilIdle()
        assertTrue("the server says someone has one now", vm.state.value.passkeyButton)
        assertTrue("the saved server knows too", servers.current.value!!.server.passkeys)
        assertEquals("what was typed stays", "sam", vm.state.value.name)
        assertEquals("secret", vm.state.value.password)
    }

    @Test fun `asking the server again takes nothing from another server at its address, nor once signed in`() = runTest {
        val servers = AnswersAs(MediaServer.copy(passkeys = false), MediaServer.copy(id = "someone-else"))
        val vm = SignInViewModel(auth, servers)
        vm.checkServer()
        advanceUntilIdle()
        assertFalse("another server's word isn't this one's", vm.state.value.passkeyButton)
        assertEquals(0, servers.selected)

        val same = AnswersAs(MediaServer.copy(passkeys = false), MediaServer)
        val signedIn = SignInViewModel(auth, same)
        auth.signIn("sam", "password")
        signedIn.checkServer()
        advanceUntilIdle()
        assertEquals("signed in, the sign-in screen isn't showing", 0, same.probed)
    }

    @Test fun `a switch to another server while a passkey code waits on the page starts over, and that code signs nothing in`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        servers.select(MediaServer)
        vm.signInWithPasskey()
        vm.pageOpened()
        assertTrue(vm.state.value.pageShown)
        assertTrue(vm.state.value.pairing is PairingState.Waiting)

        // From the server picker, while the page is out: another server, with no passkeys or browser check.
        servers.select(OfficeMini)
        val s = vm.state.value
        assertFalse("the form, for the new server", s.codeSignIn)
        assertFalse(s.onServerPage)
        assertFalse(s.pageShown)
        assertFalse(s.openPage)
        assertNull(s.pairing)
        assertFalse("its page isn't for this server", s.passkeyButton)
        advanceUntilIdle()
        assertNull("the old server's code was let go, approved or not", auth.user.value)
        assertFalse(vm.state.value.signedInOnPage)
    }

    @Test fun `the phone's code says how long it lasts, and nothing counts it down`() = runTest {
        var clock = 1_000_000L
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers, now = { clock })
        servers.select(MediaServer)
        clock = System.currentTimeMillis()
        vm.signInWithPasskey()
        val waiting = vm.state.value.pairing as PairingState.Waiting
        assertEquals(10L, vm.state.value.codeMinutes)
        assertEquals("no countdown on the phone", 0L, vm.state.value.codeRemainingMs)
        clock = waiting.code.expiresAtMs - 90_000
        testScheduler.advanceTimeBy(5_000)
        assertEquals("still none a moment later", 0L, vm.state.value.codeRemainingMs)
    }

    @Test fun `Sign in with a passkey signs in by code, opening the server's page once the code is in`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        servers.select(MediaServer)
        vm.setName("sam")
        vm.signInWithPasskey()
        val s = vm.state.value
        assertTrue(s.codeSignIn)
        assertTrue(s.onServerPage)
        assertFalse("the form gives way to the code", s.passkeyButton)
        assertEquals("KQ7F2W", (s.pairing as PairingState.Waiting).code.code)
        assertTrue("the page waits to be opened", s.openPage)
        assertFalse(s.signedInOnPage)
        vm.pageOpened()
        assertFalse(vm.state.value.openPage)
        assertTrue(vm.state.value.pageShown)

        advanceUntilIdle()
        assertTrue("the app comes back in front of the page", vm.state.value.signedInOnPage)
        assertEquals("Sam", auth.user.value?.name)
    }

    @Test fun `Use a password instead goes back to the form and stops asking`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        servers.select(MediaServer)
        vm.signInWithPasskey()
        vm.usePassword()
        val s = vm.state.value
        assertFalse(s.codeSignIn)
        assertFalse(s.onServerPage)
        assertFalse(s.openPage)
        assertFalse(s.pageShown)
        assertNull(s.pairing)
        assertTrue(s.passkeyButton)
        advanceUntilIdle()
        assertNull("the code it stopped isn't approved", auth.user.value)
    }

    @Test fun `a new code doesn't open the page again by itself`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        servers.select(MediaServer)
        vm.signInWithPasskey()
        vm.pageOpened()
        vm.newCode()
        assertTrue(vm.state.value.onServerPage)
        assertFalse(vm.state.value.openPage)
    }

    @Test fun `a server that checks for a browser keeps its code, and its passkeys are said to work on its page`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        servers.select(RemoteHome)
        val s = vm.state.value
        assertTrue(s.codeSignIn)
        assertTrue(s.passkeys)
        assertFalse("no second button: the code is the way in", s.passkeyButton)
        assertFalse("the server's rule, not the person's choice", s.onServerPage)
        vm.signInWithPasskey()
        assertFalse(vm.state.value.onServerPage)

        // Its link page opened over the app: the app comes back in front once the code is approved there.
        vm.pageOpened()
        advanceUntilIdle()
        assertTrue(vm.state.value.signedInOnPage)
    }

    @Test fun `the server saying it has passkeys now keeps what was typed`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        servers.select(MediaServer.copy(passkeys = false))
        vm.setName("sam")
        vm.setPassword("secret")
        assertFalse(vm.state.value.passkeyButton)
        servers.select(MediaServer)
        assertTrue(vm.state.value.passkeyButton)
        assertEquals("sam", vm.state.value.name)
        assertEquals("secret", vm.state.value.password)
    }

    @Test fun `starting the form over moves the revision on, so the screen's fields take the new text`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        val first = vm.state.value.revision
        vm.setName("sam")
        vm.setPassword("password")
        assertEquals("typing doesn't", first, vm.state.value.revision)
        vm.signIn()
        assertEquals("", vm.state.value.password)
        assertTrue("a sign-in clears the password", vm.state.value.revision > first)
    }

    @Test fun `the name a link came with is filled in for the server it led to, once`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val auth = FakeAuthRepository(signedIn = false, servers = servers)
        val vm = SignInViewModel(auth, servers)
        vm.setName("sam")
        vm.setPassword("password")
        val before = vm.state.value.revision
        val link = LinkedName(OfficeMini.id, "Riley")
        // Told before the server in use has changed, or after: either way the form that starts over has it.
        vm.fillName(link)
        assertEquals("another server's sign-in keeps its own", "sam", vm.state.value.name)
        servers.select(OfficeMini)
        assertEquals("Riley", vm.state.value.name)
        assertEquals("", vm.state.value.password)
        assertTrue("for the fields to take it", vm.state.value.revision > before)

        // Changed by hand, it stays changed as the screen comes back; the link opened again fills it in again.
        vm.setName("riley.smith")
        vm.fillName(link)
        assertEquals("riley.smith", vm.state.value.name)
        vm.fillName(LinkedName(OfficeMini.id, "Riley"))
        assertEquals("Riley", vm.state.value.name)

        vm.setPassword("password")
        vm.signIn()
        assertEquals("Riley", auth.user.value?.name)
        auth.signOut()
        servers.select(OfficeMini)
        assertEquals("signed in once, the name has done its work", "", vm.state.value.name)
    }

    @Test fun `a server with a sign-in page of its own doesn't use the link's name`() = runTest {
        val servers = FakeServerRepository(signedIn = false)
        val vm = SignInViewModel(auth, servers)
        servers.select(RemoteHome)
        vm.fillName(LinkedName(RemoteHome.id, "Riley"))
        assertTrue(vm.state.value.codeSignIn)
        assertTrue("the code is still up", vm.state.value.pairing is PairingState.Waiting)
    }
}

/** A server in use that answers GET /api/server as [answer], counting what it was asked. */
private class AnswersAs(server: Server, private val answer: Server) : ServerRepository {
    var probed = 0
    var selected = 0
    override val discovered: Flow<List<DiscoveredServer>> = flowOf(emptyList())
    override val current = MutableStateFlow<SavedServer?>(SavedServer(server, null, false, 0))
    override val saved: Flow<List<SavedServer>> = current.map { listOfNotNull(it) }
    override fun readAddress(address: String): ReadAddress? = null
    override suspend fun probe(address: String): Server = answer.also { probed++ }
    override suspend fun select(server: Server) {
        selected++
        current.value = SavedServer(server, null, false, 0)
    }
    override suspend fun forget(serverId: String) = Unit
}

/** One server with no accounts until [setUp]. */
private class NewServer : ServerRepository {
    var setUp = false
    private fun server() = Server("new", "New server", "http://192.168.1.30:27587", "v0.4.1", 2, setupRequired = !setUp)
    override val discovered: Flow<List<DiscoveredServer>> = flowOf(emptyList())
    override val current = MutableStateFlow<SavedServer?>(SavedServer(server(), null, false, 0))
    override val saved: Flow<List<SavedServer>> = current.map { listOfNotNull(it) }
    override fun readAddress(address: String): ReadAddress? = null
    override suspend fun probe(address: String): Server = server()
    override suspend fun select(server: Server) {
        current.value = SavedServer(server, null, false, 0)
    }
    override suspend fun forget(serverId: String) = Unit
}
