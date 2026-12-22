package media.watchmy.client.presentation.servers

import androidx.lifecycle.SavedStateHandle
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.Cabin
import media.watchmy.client.fake.Den
import media.watchmy.client.fake.FakeAuthRepository
import media.watchmy.client.fake.FakeServerRepository
import media.watchmy.client.fake.LivingRoom
import media.watchmy.client.fake.MediaServer
import media.watchmy.client.fake.OfficeMini
import media.watchmy.client.fake.RemoteHome
import media.watchmy.client.model.AddServerStep
import media.watchmy.client.model.DeepLink
import media.watchmy.client.model.NOW_ON_MS
import media.watchmy.client.model.ReadAddress
import media.watchmy.client.model.SavedServer
import media.watchmy.client.model.ServerLink
import media.watchmy.client.model.ServerRepository
import media.watchmy.client.model.ServerSwitch
import media.watchmy.client.model.linkAccount
import media.watchmy.client.model.watchNextAccount
import media.watchmy.client.presentation.MainDispatcherRule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * What the app does around a change of server, on the fakes: the Living
 * room server in use, the Cabin and Den servers signed in (the Den server
 * never answers), one more signed out, and the Office Mac mini not added.
 */
class ServerSwitchViewModelTest {
    @get:Rule val main = MainDispatcherRule(StandardTestDispatcher())

    /** The fake servers, noting each switch and whether it asked the server first. */
    private class TestServers(val fake: FakeServerRepository = FakeServerRepository()) : ServerRepository by fake {
        val switches = mutableListOf<Pair<String, Boolean>>()

        /** The saved list as it stood, when set: the real one is published a moment after the server in use. */
        var stale: List<SavedServer>? = null

        override val saved: Flow<List<SavedServer>> get() = stale?.let(::flowOf) ?: fake.saved

        override suspend fun switchTo(serverId: String, ask: Boolean): ServerSwitch {
            switches += serverId to ask
            return fake.switchTo(serverId, ask)
        }
    }

    private val servers = TestServers()
    private val auth = FakeAuthRepository(servers = servers.fake)
    private fun model(addedStep: Boolean = true) = ServerSwitchViewModel(servers, addedStep = addedStep)

    private val current get() = servers.current.value?.server?.id

    @Test fun `a switch to another server signed in says where the app is now, for four seconds`() = runTest {
        val vm = model()
        runCurrent()
        assertNull("nothing to say at the start", vm.state.value.note)
        servers.switchTo(Cabin.id)
        runCurrent()
        assertEquals("Now on Cabin server", vm.state.value.note)
        advanceTimeBy(NOW_ON_MS - 1)
        assertEquals("Now on Cabin server", vm.state.value.note)
        advanceTimeBy(2)
        assertNull(vm.state.value.note)
    }

    @Test fun `a second switch replaces the note, and it can be put away`() = runTest {
        val vm = model()
        runCurrent()
        servers.switchTo(Cabin.id)
        runCurrent()
        advanceTimeBy(NOW_ON_MS - 500)
        servers.switchTo(LivingRoom.id)
        runCurrent()
        assertEquals("Now on Living room server", vm.state.value.note)
        advanceTimeBy(600)
        assertEquals("the first note's time doesn't end the second", "Now on Living room server", vm.state.value.note)
        vm.noteShown()
        assertNull(vm.state.value.note)
    }

    @Test fun `removing or signing out of the server in use says where the app moved`() = runTest {
        val vm = model()
        runCurrent()
        servers.forget(LivingRoom.id)
        runCurrent()
        assertEquals("Now on Cabin server", vm.state.value.note)
        auth.signOut()
        runCurrent()
        assertEquals("Now on Den server", vm.state.value.note)
    }

    @Test fun `a first sign-in says nothing`() = runTest {
        val alone = FakeServerRepository(signedIn = false)
        val vm = ServerSwitchViewModel(alone)
        runCurrent()
        FakeAuthRepository(signedIn = false, servers = alone).signIn("Sam", "password")
        runCurrent()
        assertNull(vm.state.value.note)
        assertNull(vm.state.value.returnTo)
    }

    @Test fun `a server that needs a sign-in keeps the way back, and Cancel takes it without a note`() = runTest {
        val vm = model()
        runCurrent()
        assertEquals(ServerSwitch.NeedsSignIn, servers.switchTo(RemoteHome.id))
        runCurrent()
        assertEquals(RemoteHome.id, current)
        assertEquals(LivingRoom.id, vm.state.value.returnTo)
        assertNull("no note for a sign-in screen", vm.state.value.note)

        vm.cancelSignIn()
        runCurrent()
        assertEquals("back on the server it was on", LivingRoom.id, current)
        assertEquals("without asking it again", LivingRoom.id to false, servers.switches.last())
        assertNull(vm.state.value.returnTo)
        assertNull(vm.state.value.note)
        assertTrue("the signed-out server stays registered", servers.saved.first().any { it.server.id == RemoteHome.id })
    }

    @Test fun `signing in on the server the app switched to says where it is`() = runTest {
        val vm = model()
        runCurrent()
        servers.switchTo(RemoteHome.id)
        runCurrent()
        auth.signIn("Sam", "password")
        runCurrent()
        assertEquals("Now on home.watchmy.media", vm.state.value.note)
        assertNull(vm.state.value.returnTo)
    }

    @Test fun `a sign-in the server ended after the switch still has Cancel, back to the server before`() = runTest {
        val vm = model()
        runCurrent()
        servers.switchTo(Cabin.id)
        runCurrent()
        assertNull(vm.state.value.returnTo)
        // The Cabin server's first reply: another device signed this one out.
        servers.fake.signInEnded()
        runCurrent()
        assertEquals(Cabin.id, current)
        assertEquals("the server used last that is still signed in", LivingRoom.id, vm.state.value.returnTo)

        vm.cancelSignIn()
        runCurrent()
        assertEquals(LivingRoom.id, current)
        assertNull(vm.state.value.returnTo)
        assertTrue("the Cabin server stays on the list, signed out", servers.fake.saved.first().any { it.server.id == Cabin.id && it.registered && !it.signedIn })
    }

    @Test fun `a sign-in that ends with no other server signed in has nowhere for Cancel to go`() = runTest {
        val one = TestServers(FakeServerRepository(several = false))
        val vm = ServerSwitchViewModel(one)
        runCurrent()
        one.fake.signInEnded()
        runCurrent()
        assertNull(vm.state.value.returnTo)
    }

    @Test fun `Add a server goes from choosing to signing in to Added, and says what changed`() = runTest {
        val vm = model()
        runCurrent()
        vm.startAdding()
        assertEquals(AddServerStep.Choose, vm.state.value.adding)
        assertEquals("Step 1 of 3 · Choose a server · next: Sign in", vm.state.value.adding!!.line)

        // The picker chose the Office Mac mini, which no one has signed in to.
        servers.select(OfficeMini)
        runCurrent()
        assertEquals(AddServerStep.SignIn, vm.state.value.adding)
        assertEquals("Step 2 of 3 · Sign in · next: Added", vm.state.value.adding!!.line)
        assertEquals(LivingRoom.id, vm.state.value.returnTo)

        auth.signIn("Sam", "password")
        runCurrent()
        assertEquals(AddServerStep.Added, vm.state.value.adding)
        assertEquals("Step 3 of 3 · Added", vm.state.value.adding!!.line)
        assertEquals(ServerSwitchViewModel.Added("Office Mac mini", "Sam", signedIn = 4), vm.state.value.added)
        assertNull("the last step says it, not a note", vm.state.value.note)
        assertEquals(OfficeMini.id, current)

        vm.doneAdding()
        assertNull(vm.state.value.adding)
        assertNull(vm.state.value.added)
    }

    @Test fun `the Added step counts the server just signed in to before the saved list has it`() = runTest {
        val vm = model()
        runCurrent()
        vm.startAdding()
        servers.select(OfficeMini)
        runCurrent()
        // The list still has the Office Mac mini as it was chosen, with no one signed in.
        servers.stale = servers.fake.saved.first()
        auth.signIn("Sam", "password")
        runCurrent()
        assertEquals(ServerSwitchViewModel.Added("Office Mac mini", "Sam", signedIn = 4), vm.state.value.added)
    }

    @Test fun `Add a server on a TV ends on the new server's Home with the note`() = runTest {
        val vm = model(addedStep = false)
        runCurrent()
        vm.startAdding()
        servers.select(OfficeMini)
        runCurrent()
        auth.signIn("Sam", "password")
        runCurrent()
        assertNull(vm.state.value.adding)
        assertEquals("Now on Office Mac mini", vm.state.value.note)
    }

    @Test fun `closing Add a server before choosing changes nothing`() = runTest {
        val vm = model()
        runCurrent()
        vm.startAdding()
        vm.doneAdding()
        assertNull(vm.state.value.adding)
        assertEquals(LivingRoom.id, current)
    }

    @Test fun `Cancel on the sign-in of a server being added leaves the app where it was and doesn't keep the server`() = runTest {
        val vm = model()
        runCurrent()
        vm.startAdding()
        servers.select(OfficeMini)
        runCurrent()
        vm.cancelSignIn()
        runCurrent()
        assertEquals(LivingRoom.id, current)
        assertNull(vm.state.value.adding)
        assertNull(vm.state.value.note)
        assertFalse("never signed in to, so not kept", servers.saved.first().any { it.server.id == OfficeMini.id })
    }

    @Test fun `a search result on another server switches without asking it again, then lands on Search and the title`() = runTest {
        val vm = model()
        runCurrent()
        vm.openFound(Cabin.id, "harbor", DeepLink.Movie(800))
        runCurrent()
        assertEquals(Cabin.id, current)
        assertEquals("it has just answered the search", listOf(Cabin.id to false), servers.switches)
        assertEquals(ServerSwitchViewModel.Landing(Cabin.id, "harbor", DeepLink.Movie(800)), vm.state.value.landing)
        assertNull("the screens of the server it left don't get it", vm.state.value.landingFor(LivingRoom.id))
        assertEquals(vm.state.value.landing, vm.state.value.landingFor(Cabin.id))
        assertEquals("Now on Cabin server", vm.state.value.note)
        vm.landingShown()
        assertNull(vm.state.value.landing)
    }

    @Test fun `a result on a server whose sign-in has ended opens nothing but its sign-in`() = runTest {
        val vm = model()
        runCurrent()
        vm.openFound(RemoteHome.id, "harbor", DeepLink.Show(700))
        runCurrent()
        assertEquals(RemoteHome.id, current)
        assertNull(vm.state.value.landing)
        assertEquals("Cancel goes back", LivingRoom.id, vm.state.value.returnTo)
    }

    @Test fun `a link for another account signed in here opens in place, without switching`() = runTest {
        val vm = model()
        runCurrent()
        val cabin = servers.saved.first().first { it.server.id == Cabin.id }
        val link = DeepLink.newEpisode(showId = 700, season = 2, episodeId = 700023, account = cabin.linkAccount()!!)
        assertTrue(vm.arrive(link))
        runCurrent()
        assertEquals("the app stays where it was", LivingRoom.id, current)
        assertTrue(servers.switches.isEmpty())
        assertNull(vm.state.value.note)
        // The nav host opens it from that server.
        assertEquals(Cabin.id to DeepLink.Show(700, 2, 700023), DeepLink.elsewhere(link, servers.saved.first(), LivingRoom.id))
    }

    @Test fun `another account's Live TV link says which server it is for and opens nothing`() = runTest {
        val vm = model()
        runCurrent()
        val cabin = servers.saved.first().first { it.server.id == Cabin.id }
        assertFalse(vm.arrive(DeepLink.live("7.1", cabin.linkAccount()!!)))
        runCurrent()
        assertEquals(LivingRoom.id, current)
        assertEquals("That’s Cabin server’s Live TV. Switch to it from Servers to watch.", vm.state.value.note)
    }

    @Test fun `a link for the account in use, for none, or for one not on this device switches nothing`() = runTest {
        val vm = model()
        runCurrent()
        val mine = watchNextAccount(servers.current.value?.server, auth.user.value)!!
        assertTrue(vm.arrive(DeepLink.home(mine)))
        assertTrue(vm.arrive("watchmymedia://movies/500"))
        assertTrue(vm.arrive(DeepLink.home("someone-else")))
        assertTrue(vm.arrive(null))
        assertTrue(servers.switches.isEmpty())
        assertEquals(LivingRoom.id, current)
        assertNull("one for an account that isn't here still opens nothing", DeepLink.open(DeepLink.home("someone-else"), mine))
    }

    @Test fun `a link for a server signed in here that doesn't answer still opens in place, and its page says why`() = runTest {
        val vm = model()
        runCurrent()
        val den = servers.saved.first().first { it.server.id == Den.id }
        assertTrue(vm.arrive(DeepLink.home(den.linkAccount()!!)))
        runCurrent()
        assertEquals(LivingRoom.id, current)
        assertTrue(servers.switches.isEmpty())
    }

    private fun link(address: String = "https://office-mini.local:27587", name: String? = "Riley") = DeepLink.Connect(address, name)

    @Test fun `a link to a server only asks, and Not now changes nothing`() = runTest {
        val vm = model()
        runCurrent()
        val before = vm.state.value
        vm.ask(link("https://office-mini.local:27587/login?token=abc"))
        assertEquals(ServerLink(ReadAddress("office-mini.local:27587", "https://office-mini.local:27587", notEncrypted = false), "Riley"), vm.state.value.question)
        runCurrent()
        assertEquals(before, vm.state.value.copy(question = null))
        assertEquals(LivingRoom.id, current)

        vm.notNow()
        assertEquals(before, vm.state.value)
        vm.connect()
        assertEquals("nothing is asked any more", before, vm.state.value)
    }

    @Test fun `a link whose address is refused asks nothing, and a later link replaces the one asked about`() = runTest {
        val vm = model()
        runCurrent()
        vm.ask(link("ftp://office-mini.local"))
        assertNull(vm.state.value.question)
        vm.ask(link("tv.example.net", "Riley"))
        vm.ask(link("media.example.com", null))
        assertEquals("media.example.com" to null, vm.state.value.question?.let { it.address.shown to it.name })
        vm.ask(link("sam@tv.example.net"))
        assertEquals("one that asks nothing leaves it", "media.example.com", vm.state.value.question?.address?.shown)
    }

    @Test fun `signed out, Connect hands the link to the first screen`() = runTest {
        val alone = FakeServerRepository(signedIn = false, several = false)
        val vm = ServerSwitchViewModel(alone)
        runCurrent()
        vm.ask(link())
        val asked = vm.state.value.question
        vm.connect()
        assertNull(vm.state.value.question)
        assertEquals(asked, vm.state.value.connecting)
        assertNull("not Add a server", vm.state.value.adding)
        vm.linkTaken()
        assertNull(vm.state.value.connecting)

        // It answered: its name is for that server's sign-in and no other, until someone has signed in there.
        vm.linkLedTo(OfficeMini.id, "Riley")
        alone.select(OfficeMini)
        runCurrent()
        assertEquals("Riley", vm.state.value.linkedNameFor(OfficeMini.id)?.name)
        assertNull(vm.state.value.linkedNameFor(LivingRoom.id))
        FakeAuthRepository(signedIn = false, servers = alone).signIn("Riley", "password")
        runCurrent()
        assertNull(vm.state.value.linkedName)
    }

    @Test fun `a link's name goes when the app leaves the server it led to`() = runTest {
        val vm = model()
        runCurrent()
        vm.linkLedTo(RemoteHome.id, "Riley")
        servers.fake.says(LivingRoom.copy(version = "0.9.4"))
        runCurrent()
        assertEquals("the server in use saying something new is no change of server", "Riley", vm.state.value.linkedName?.name)
        servers.switchTo(RemoteHome.id)
        runCurrent()
        assertEquals("Riley", vm.state.value.linkedNameFor(RemoteHome.id)?.name)
        vm.cancelSignIn()
        runCurrent()
        assertNull(vm.state.value.linkedName)

        // A link without a name takes away the name of the one before.
        vm.linkLedTo(OfficeMini.id, "Riley")
        vm.linkLedTo(OfficeMini.id, null)
        assertNull(vm.state.value.linkedName)
    }

    @Test fun `signed in, Add server hands the link to Add a server, and closing that forgets it`() = runTest {
        val vm = model()
        runCurrent()
        vm.ask(link())
        vm.connect()
        assertEquals(AddServerStep.Choose, vm.state.value.adding)
        assertEquals("office-mini.local:27587", vm.state.value.connecting?.address?.shown)
        assertEquals("still where it was", LivingRoom.id, current)
        vm.doneAdding()
        assertNull(vm.state.value.connecting)
    }

    @Test fun `at the sign-in of a server being added, Add server goes back first and adds the link's to the server before`() = runTest {
        val vm = model()
        runCurrent()
        vm.startAdding()
        servers.select(OfficeMini)
        runCurrent()
        assertEquals("the server they stay signed in to", LivingRoom, vm.state.value.cameFrom)

        vm.ask(link("https://media.example.com"))
        assertEquals("the question leaves the sign-in alone", OfficeMini.id, current)
        vm.connect()
        assertNull("not before the app is back", vm.state.value.connecting)
        runCurrent()
        assertEquals(LivingRoom.id, current)
        assertEquals(LivingRoom.id to false, servers.switches.last())
        assertFalse("never signed in to, so not kept", servers.saved.first().any { it.server.id == OfficeMini.id })
        assertEquals(AddServerStep.Choose, vm.state.value.adding)
        assertEquals("media.example.com", vm.state.value.connecting?.address?.shown)
        assertNull(vm.state.value.note)

        // And closing its sign-in leads to that server too.
        vm.linkTaken()
        servers.select(MediaServer)
        runCurrent()
        assertEquals(AddServerStep.SignIn, vm.state.value.adding)
        assertEquals(LivingRoom.id, vm.state.value.returnTo)
    }

    @Test fun `the question, and the name on the sign-in, outlive the app being closed in the background`() = runTest {
        val kept = SavedStateHandle()
        val vm = ServerSwitchViewModel(servers, kept = kept)
        runCurrent()
        vm.ask(link())
        val asked = vm.state.value.question
        assertEquals(asked, ServerSwitchViewModel(servers, kept = kept).state.value.question)
        vm.notNow()
        assertNull(ServerSwitchViewModel(servers, kept = kept).state.value.question)
        vm.linkLedTo(OfficeMini.id, "Riley")
        assertEquals("Riley", ServerSwitchViewModel(servers, kept = kept).state.value.linkedNameFor(OfficeMini.id)?.name)
    }
}
