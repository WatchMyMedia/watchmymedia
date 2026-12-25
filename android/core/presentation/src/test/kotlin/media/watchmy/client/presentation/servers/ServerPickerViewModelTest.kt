package media.watchmy.client.presentation.servers

import app.cash.turbine.test
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.emitAll
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.onCompletion
import kotlinx.coroutines.flow.onStart
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import media.watchmy.client.fake.FakeServerRepository
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.ConnectProblem
import media.watchmy.client.model.DiscoveredServer
import media.watchmy.client.model.REQUIRED_API_LEVEL
import media.watchmy.client.model.SavedServer
import media.watchmy.client.model.Server
import media.watchmy.client.model.ServerRepository
import media.watchmy.client.model.ServerUnreachableException
import media.watchmy.client.model.alreadyAdded
import media.watchmy.client.presentation.MainDispatcherRule
import media.watchmy.client.presentation.keepCollecting
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ServerPickerViewModelTest {
    @get:Rule val main = MainDispatcherRule(UnconfinedTestDispatcher())

    /** The fake, plus an old server, one that isn't there, and one a name leads to on the local network. */
    private class TestServers(val fake: FakeServerRepository = FakeServerRepository(signedIn = true)) : ServerRepository by fake {
        override suspend fun probe(address: String): Server = when {
            "old" in address -> Server("srv-old", "Attic NAS", "http://old.local:27587", "0.8.2", 0)
            "router" in address -> throw ApiException(null, "$address doesn't look like a WatchMyMedia server.")
            "split" in address -> throw ServerUnreachableException("Couldn't reach $address.", onLocalNetwork = true)
            "down" in address || address.substringAfter("://").startsWith("10") -> throw ServerUnreachableException("Couldn't reach $address.")
            else -> fake.probe(address)
        }
    }

    private val servers = TestServers()

    private fun picker(repository: ServerRepository = servers, adding: Boolean = false, device: String = "phone", accessNeeded: Boolean? = false) =
        ServerPickerViewModel(repository, adding = adding, device = device).also { vm -> accessNeeded?.let(vm::setAccessNeeded) }

    private val vm by lazy { picker() }

    private fun found(id: String, name: String = id, url: String = "http://192.168.1.50:27587", level: Int = REQUIRED_API_LEVEL) = DiscoveredServer(id, name, url, "0.9.3", level)

    /** [servers] with this test's own network: what it finds is set, and each look at it counted. */
    private class Network(servers: ServerRepository) : ServerRepository by servers {
        val here = MutableStateFlow(emptyList<DiscoveredServer>())
        var looks = 0
        var looking = 0
        override val discovered: Flow<List<DiscoveredServer>> = flow {
            looks++
            emitAll(here)
        }.onStart { looking++ }.onCompletion { looking-- }
    }

    @Test fun `lists the servers on this network, and the ones used before that aren't on it`() = runTest {
        keepCollecting(vm.state)
        val s = vm.state.value
        assertTrue(s.ready)
        assertEquals(listOf("Living room server", "Office Mac mini"), s.found!!.map { it.name })
        assertEquals(listOf("Sam · last used just now", "Not signed in"), s.found!!.map { it.detail })
        assertEquals("the most recent first", listOf("Cabin server", "Den server", "home.watchmy.media"), s.used.map { it.name })
        assertEquals(listOf("Sam · last used yesterday", "Sam · last used 2 days ago", "Sam · last used 3 days ago"), s.used.map { it.detail })
    }

    @Test fun `a server too old for the app says so, on this network and among those used before`() = runTest {
        val attic = SavedServer(Server("srv-attic", "Attic NAS", "http://attic.local:27587", "0.0.9", 0), "Sam", false, System.currentTimeMillis())
        val network = Network(object : ServerRepository by servers {
            override val saved: Flow<List<SavedServer>> = servers.saved.map { it + attic }
        })
        network.here.value = listOf(found("srv-shed", "Shed", level = 0))
        val vm = picker(network)
        keepCollecting(vm.state)
        assertEquals("Too old for this app", vm.state.value.found!!.single().detail)
        assertEquals("Sam · last used just now · too old for this app", vm.state.value.used.last().detail)
        assertTrue(vm.state.value.used.last().tooOld)
    }

    @Test fun `a server used before over plain http beyond this network is marked Not encrypted`() = runTest {
        val lake = SavedServer(Server("srv-lake", "Lake house", "http://203.0.113.20:27587", "0.9.3", 7), null, false, 0)
        val withLake = object : ServerRepository by servers {
            override val saved: Flow<List<SavedServer>> = servers.saved.map { it + lake }
        }
        val vm = picker(withLake)
        keepCollecting(vm.state)
        val s = vm.state.value
        assertEquals("on this network", listOf(false, false), s.found!!.map { it.notEncrypted })
        assertEquals(
            mapOf("Cabin server" to false, "Den server" to false, "home.watchmy.media" to false, "Lake house" to true),
            s.used.associate { it.name to it.notEncrypted },
        )
        assertEquals("no one has signed in to it here", "Not signed in", s.used.last().detail)
    }

    @Test fun `nothing is looked for until the screen says that asks nothing`() = runTest {
        val network = Network(servers).apply { here.value = listOf(found("srv-1")) }
        val vm = picker(network, accessNeeded = null)
        keepCollecting(vm.state)
        advanceTimeBy(60_000)
        assertTrue("what the device keeps is read all the same", vm.state.value.ready)
        assertNull(vm.state.value.found)
        vm.setAccessNeeded(true)
        advanceTimeBy(60_000)
        assertEquals("not once", 0, network.looks)
        assertNull(vm.state.value.found)

        // Allowed: it looks.
        vm.setAccessNeeded(false)
        assertEquals(1, network.looks)
        assertEquals(listOf("srv-1"), vm.state.value.found!!.map { it.id })
        // Taken away in the settings: it stops.
        vm.setAccessNeeded(true)
        assertEquals(0, network.looking)
        assertNull(vm.state.value.found)
    }

    @Test fun `finding none is said once looking has had its time, and Look again looks afresh`() = runTest {
        val network = Network(servers)
        val vm = picker(network)
        keepCollecting(vm.state)
        advanceTimeBy(ServerPickerViewModel.LOOK_MS - 1)
        assertNull("still looking", vm.state.value.found)
        advanceTimeBy(2)
        assertEquals(emptyList<ServerPickerViewModel.Row>(), vm.state.value.found)

        vm.lookAgain()
        assertEquals("a new look, not what the last one found", 2, network.looks)
        assertEquals(1, network.looking)
        assertNull(vm.state.value.found)
        network.here.value = listOf(found("srv-1"))
        assertEquals("as soon as one is found", listOf("srv-1"), vm.state.value.found!!.map { it.id })
    }

    @Test fun `servers keep their places as others come, answer again and go`() = runTest {
        val network = Network(servers).apply { here.value = listOf(found("b"), found("c")) }
        val vm = picker(network)
        keepCollecting(vm.state)
        fun ids() = vm.state.value.found!!.map { it.id }
        // One that sorts before them comes after them, so nothing under the finger or the remote moves.
        network.here.value = listOf(found("a"), found("b"), found("c"))
        assertEquals(listOf("b", "c", "a"), ids())
        network.here.value = listOf(found("a"), found("b", url = "http://192.168.1.51:27587"))
        assertEquals("one slow to answer again keeps its place while looking", listOf("b", "c", "a"), ids())
        assertEquals("http://192.168.1.51:27587", vm.state.value.found!!.first().key)
        advanceTimeBy(ServerPickerViewModel.LOOK_MS + 1)
        assertEquals("and goes once it has had its time", listOf("b", "a"), ids())
        network.here.value = listOf(found("a"))
        assertEquals("after that, one that says goodbye goes at once", listOf("a"), ids())
    }

    @Test fun `coming back to the screen shows what was found at once, and checks it`() = runTest {
        val network = Network(servers).apply { here.value = listOf(found("a"), found("b")) }
        val vm = picker(network)
        val shown = backgroundScope.launch { vm.state.collect {} }
        runCurrent()
        assertEquals(1, network.looking)
        shown.cancel()
        advanceTimeBy(5_001)
        assertEquals("not looking once the screen is gone", 0, network.looking)

        network.here.value = listOf(found("b"))
        backgroundScope.launch { vm.state.collect {} }
        runCurrent()
        assertEquals(listOf("a", "b"), vm.state.value.found!!.map { it.id })
        advanceTimeBy(ServerPickerViewModel.LOOK_MS + 1)
        assertEquals(listOf("b"), vm.state.value.found!!.map { it.id })
    }

    @Test fun `choosing a server selects it and reports back`() = runTest {
        keepCollecting(vm.state)
        vm.chosen.test {
            vm.choose(vm.state.value.found!![1])
            awaitItem()
        }
        assertEquals("srv-office", servers.current.value?.server?.id)
        assertNull(vm.state.value.connecting)
    }

    @Test fun `a typed address connects`() = runTest {
        keepCollecting(vm.state)
        vm.chosen.test {
            vm.setAddress("https://home.watchmy.media")
            vm.connectToAddress()
            awaitItem()
        }
        assertEquals("srv-remote", servers.current.value?.server?.id)
        assertEquals("", vm.state.value.address)
    }

    /** Types [address], which nothing answers at, and returns what is said about it. */
    private fun ServerPickerViewModel.fail(address: String): ConnectProblem? {
        setAddress(address)
        connectToAddress()
        return state.value.addressProblem
    }

    private val noAnswer = ConnectProblem("No answer from that address", "Check the spelling with the person who runs the server. It may also be switched off.")

    @Test fun `a name that doesn't answer says to check it, and keeps what was typed`() = runTest {
        keepCollecting(vm.state)
        assertEquals(noAnswer, vm.fail(" down.example.net/login"))
        assertEquals(" down.example.net/login", vm.state.value.address)
        assertNull(vm.state.value.connecting)
        assertEquals("srv-living", servers.current.value?.server?.id)
        // Fixing it takes the message away.
        vm.setAddress("down.example.ne")
        assertNull(vm.state.value.problem)
    }

    @Test fun `an address that only works at home says so`() = runTest {
        keepCollecting(vm.state)
        val homeOnly = ConnectProblem(
            "That address only works at the server’s home",
            "Numbers like 192.168 are for people on the same Wi-Fi as the server. Ask the person who runs it for the address that works from anywhere.",
        )
        for (address in listOf("10.0.0.9", "http://10.0.0.9:8080/web", "down.local", "down", "http://down")) {
            assertEquals(address, homeOnly, vm.fail(address))
        }
        // Tailscale's: it answers from anywhere on the same tailnet, so home has nothing to do with it.
        for (address in listOf("100.101.102.103", "100.64.0.1", "http://100.64.0.1:27587")) {
            assertEquals(address, noAnswer, vm.fail(address))
        }
    }

    @Test fun `without local network access, an address on this network says that is why`() = runTest {
        val vm = picker(device = "TV", accessNeeded = true)
        keepCollecting(vm.state)
        // The second is a public name that leads home, as a router that answers for it has it.
        for (address in listOf("10.0.0.9:8080", "split.example.net")) {
            assertEquals(
                ConnectProblem(
                    null,
                    "Couldn't reach $address. Local network access is off for WatchMyMedia, so this TV can't reach addresses on your network.",
                    accessOff = true,
                ),
                vm.fail(address),
            )
        }
        assertEquals("a name elsewhere has nothing to do with it", noAnswer, vm.fail("down.example.net"))

        // Allowed since: what failed for want of it is worth another try.
        assertTrue(vm.fail("10.0.0.9")!!.accessOff)
        vm.setAccessNeeded(false)
        assertNull(vm.state.value.problem)
        assertEquals("10.0.0.9", vm.state.value.address)
    }

    @Test fun `where only looking needs access, an address is tried and fails in its usual words, with the offer to allow it`() = runTest {
        val vm = picker(device = "TV", accessNeeded = null)
        vm.setAccessNeeded(true, blocksAddresses = false)
        keepCollecting(vm.state)
        assertNull("nothing is looked for", vm.state.value.found)
        val homeOnly = vm.fail("10.0.0.9:8080")!!
        assertEquals("That address only works at the server’s home", homeOnly.title)
        assertTrue("it may be why", homeOnly.accessOff)
        assertEquals(noAnswer.copy(accessOff = true), vm.fail("split.example.net"))
        assertEquals("a name elsewhere has nothing to do with it", noAnswer, vm.fail("down.example.net"))
        vm.choose(vm.state.value.used.first { it.name == "Den server" })
        assertEquals(ConnectProblem("Couldn’t reach Den server", "It may be off, or only reachable on its own network.", accessOff = true), vm.state.value.problem)

        // Refused for good, an address on this network that answers connects all the same.
        vm.setAddress("192.168.4.31")
        vm.connectToAddress()
        assertNull(vm.state.value.problem)
        assertEquals("http://192.168.4.31:27587", servers.current.value?.server?.baseUrl)
    }

    @Test fun `once access is allowed, what failed for want of it is tried again, unless it was allowed to look`() = runTest {
        val network = Network(servers)
        var blocked = true
        val vm = picker(object : ServerRepository by network {
            override suspend fun probe(address: String): Server = if (blocked) throw ServerUnreachableException("No answer") else network.probe(address)

            override suspend fun select(server: Server) = if (blocked) throw ServerUnreachableException("No answer") else network.select(server)
        }, accessNeeded = true)
        keepCollecting(vm.state)
        val chosen = mutableListOf<Unit>()
        backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) { vm.chosen.collect { chosen += it } }

        assertTrue(vm.fail("192.168.1.50")!!.accessOff)
        blocked = false
        vm.accessAllowed(toLook = true)
        assertNull("no longer true", vm.state.value.problem)
        assertEquals("they were about to pick from the list", 0, chosen.size)

        blocked = true
        vm.setAccessNeeded(true)
        assertTrue(vm.fail("192.168.1.50")!!.accessOff)
        blocked = false
        vm.accessAllowed(toLook = false)
        assertEquals(1, chosen.size)
    }

    @Test fun `something there that isn't a server, or one too old, keeps the words that say so`() = runTest {
        keepCollecting(vm.state)
        assertEquals(ConnectProblem(null, "router.local doesn't look like a WatchMyMedia server."), vm.fail("router.local"))
        assertEquals(ConnectProblem(null, "Attic NAS runs version 0.8.2, which is too old for this app. Update the server."), vm.fail("old.local"))
        assertEquals("srv-living", servers.current.value?.server?.id)
    }

    @Test fun `a listed server that doesn't answer is named, away from the field`() = runTest {
        keepCollecting(vm.state)
        val den = vm.state.value.used.first { it.name == "Den server" }
        vm.choose(den)
        val s = vm.state.value
        assertEquals(ConnectProblem("Couldn’t reach Den server", "It may be off, or only reachable on its own network."), s.problemOf(s.used))
        assertNull(s.addressProblem)
        assertNull("not one of these", s.problemOf(s.found!!))
        vm.dismissProblem()
        assertNull(vm.state.value.problem)

        // Without local network access that is likely why, and the server is called by its name.
        vm.setAccessNeeded(true)
        vm.choose(den)
        assertEquals(
            "Couldn't reach Den server. Local network access is off for WatchMyMedia, so this phone can't reach addresses on your network.",
            vm.state.value.problem?.body,
        )
        assertTrue(vm.state.value.problem!!.accessOff)
    }

    @Test fun `Connect with nothing typed asks for the address first`() = runTest {
        keepCollecting(vm.state)
        for (typed in listOf("", "  ")) assertEquals(ConnectProblem(null, "Enter the address first."), vm.fail(typed))
        assertNull(vm.state.value.connecting)
        vm.setAddress("n")
        assertNull(vm.state.value.addressProblem)
    }

    @Test fun `Cancel stops connecting and says nothing, and another choice takes over`() = runTest {
        val gate = CompletableDeferred<Unit>()
        val slow = object : ServerRepository by servers {
            override suspend fun probe(address: String): Server {
                if (address != "slow.example.net") return servers.probe(address)
                gate.await()
                return servers.probe("https://media.example.com")
            }
        }
        val vm = picker(slow)
        keepCollecting(vm.state)
        vm.chosen.test {
            vm.setAddress("slow.example.net")
            vm.connectToAddress()
            assertEquals(ServerPickerViewModel.ADDRESS, vm.state.value.connecting)
            vm.cancel()
            assertNull(vm.state.value.connecting)
            assertNull(vm.state.value.problem)
            assertEquals("slow.example.net", vm.state.value.address)

            // Once more, and then a listed server instead, without waiting for it.
            vm.connectToAddress()
            vm.choose(vm.state.value.found!![1])
            awaitItem()
            assertEquals("srv-office", servers.current.value?.server?.id)
            gate.complete(Unit)
            advanceUntilIdle()
            expectNoEvents()
        }
        assertEquals("the slow one came too late", "srv-office", servers.current.value?.server?.id)
        assertNull(vm.state.value.connecting)
    }

    @Test fun `forgetting a server used before removes it`() = runTest {
        keepCollecting(vm.state)
        vm.forget(vm.state.value.used.first { it.name == "home.watchmy.media" })
        assertEquals(listOf("Cabin server", "Den server"), vm.state.value.used.map { it.name })
        val office = vm.state.value.found!![1]
        assertFalse("nothing is kept of one only found on this network", office.saved)
        vm.forget(office)
        assertTrue(office in vm.state.value.found!!)
    }

    @Test fun `Add a server leaves out the servers already registered and names them`() = runTest {
        val vm = picker(adding = true)
        keepCollecting(vm.state)
        val s = vm.state.value
        assertEquals("the Living room server is on this network, and added already", listOf("Office Mac mini"), s.found!!.map { it.name })
        assertTrue(s.used.isEmpty())
        assertEquals("the one in use first", listOf("Living room server", "Cabin server", "Den server", "home.watchmy.media"), s.alreadyAdded)
        assertEquals("Already added: Living room server, Cabin server, Den server, home.watchmy.media.", alreadyAdded(s.alreadyAdded))
        assertFalse(s.full)
    }

    @Test fun `Add a server chooses one that isn't registered`() = runTest {
        val vm = picker(adding = true)
        keepCollecting(vm.state)
        vm.chosen.test {
            vm.choose(vm.state.value.found!!.single())
            awaitItem()
        }
        assertEquals("srv-office", servers.current.value?.server?.id)
    }

    @Test fun `an address that reaches a registered server says it is added already, and chooses nothing`() = runTest {
        val vm = picker(adding = true)
        keepCollecting(vm.state)
        assertEquals("Cabin server is already added. Choose it in Servers to switch to it.", vm.fail("192.168.4.31")?.body)
        assertEquals("srv-living", servers.current.value?.server?.id)
        assertNull(vm.state.value.connecting)
    }

    @Test fun `with twelve registered, Add a server adds nothing until one is removed`() = runTest {
        val twelve = (1..12).map { SavedServer(Server("srv-$it", "Server $it", "http://10.0.0.$it:27587", "0.9.3", 7), "Sam", true, it.toLong(), 1) }
        val full = object : ServerRepository by servers {
            override val saved: Flow<List<SavedServer>> = MutableStateFlow(twelve)
        }
        val vm = picker(full, adding = true, device = "tablet")
        keepCollecting(vm.state)
        assertTrue(vm.state.value.full)
        assertEquals(
            "This tablet keeps up to 12 servers. Remove one in Settings › Account & devices › Servers, then add this one.",
            vm.fail("office-mini.local")?.body,
        )
        assertEquals("srv-living", servers.current.value?.server?.id)
        // Outside Add a server the picker has no limit: it only chooses among servers.
        val picker = picker(full)
        keepCollecting(picker.state)
        assertFalse(picker.state.value.full)
    }

    @Test fun `each choice is told once, and a later look at the picker is not told again`() = runTest {
        val vm = picker(FakeServerRepository(signedIn = true))
        keepCollecting(vm.state)
        advanceUntilIdle()
        vm.chosen.test {
            vm.choose(vm.state.value.found!![1])
            awaitItem()
            vm.choose(vm.state.value.found!![0])
            awaitItem()
            expectNoEvents()
        }
        vm.chosen.test { expectNoEvents() }
    }

    @Test fun `a link's address connects as a typed one does, and says which server answered before it is chosen`() = runTest {
        keepCollecting(vm.state)
        val before = vm.state.value.revision
        val reached = mutableListOf<Pair<String, String?>>()
        vm.chosen.test {
            vm.connectTo("office-mini.local:27587") { reached += it.id to servers.current.value?.server?.id }
            awaitItem()
        }
        assertEquals(listOf("srv-office" to "srv-living"), reached)
        assertEquals("srv-office", servers.current.value?.server?.id)
        assertTrue(vm.state.value.revision > before)
    }

    @Test fun `a link's address that doesn't answer stays in the field with the usual words, and trying it again is still the link's`() = runTest {
        val gone = object : ServerRepository by servers {
            var up = false
            override suspend fun probe(address: String): Server = if (up) servers.fake.probe("office-mini.local") else throw ServerUnreachableException("No answer")
        }
        val vm = picker(gone)
        keepCollecting(vm.state)
        val reached = mutableListOf<String>()
        vm.connectTo("tv.harbourhouse.example") { reached += it.id }
        assertEquals("tv.harbourhouse.example", vm.state.value.address)
        assertEquals(noAnswer, vm.state.value.addressProblem)
        assertNull(vm.state.value.connecting)
        assertTrue(reached.isEmpty())

        gone.up = true
        vm.connectToAddress()
        assertEquals("the server was only off", listOf("srv-office"), reached)

        // Another address is the person's own, not the link's.
        gone.up = false
        vm.connectTo("tv.harbourhouse.example") { reached += it.id }
        gone.up = true
        vm.setAddress("media.example.com")
        vm.connectToAddress()
        assertEquals(1, reached.size)
    }

    @Test fun `a link takes over from a connection being tried`() = runTest {
        val gate = CompletableDeferred<Unit>()
        val slow = object : ServerRepository by servers {
            override suspend fun probe(address: String): Server {
                if (address == "slow.example.net") gate.await()
                return servers.probe(address)
            }
        }
        val vm = picker(slow)
        keepCollecting(vm.state)
        vm.setAddress("slow.example.net")
        vm.connectToAddress()
        assertEquals(ServerPickerViewModel.ADDRESS, vm.state.value.connecting)
        vm.connectTo("office-mini.local") {}
        gate.complete(Unit)
        advanceUntilIdle()
        assertEquals("srv-office", servers.current.value?.server?.id)
    }

    @Test fun `Add a server keeps its rules for a link's address`() = runTest {
        val vm = picker(adding = true)
        keepCollecting(vm.state)
        val reached = mutableListOf<String>()
        vm.connectTo("192.168.4.31:27587") { reached += it.id }
        assertEquals("Cabin server is already added. Choose it in Servers to switch to it.", vm.state.value.addressProblem?.body)
        vm.connectTo("old.local") { reached += it.id }
        assertEquals("Attic NAS runs version 0.8.2, which is too old for this app. Update the server.", vm.state.value.addressProblem?.body)
        assertTrue("the server is none of the link's business until it can be added", reached.isEmpty())
        assertEquals("srv-living", servers.current.value?.server?.id)
    }

    @Test fun `a choice made as the screen closes isn't told to the screen the next time it opens`() = runTest {
        // The server in use changes at once and is written to storage a moment later, by when the first screen has given way to the sign-in.
        val written = CompletableDeferred<Unit>()
        val vm = picker(object : ServerRepository by servers {
            override suspend fun select(server: Server) {
                servers.select(server)
                written.await()
            }
        })
        keepCollecting(vm.state)
        vm.choose(vm.state.value.found!![1])
        assertEquals("srv-office", servers.current.value?.server?.id)
        written.complete(Unit)
        advanceUntilIdle()
        vm.chosen.test { expectNoEvents() }
    }
}
