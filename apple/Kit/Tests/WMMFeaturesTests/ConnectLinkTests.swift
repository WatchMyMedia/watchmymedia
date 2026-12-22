import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

/// `watchmymedia://connect`: anyone can write one, so what it may say is
/// held to an address and a name, and nothing happens until the person has
/// said yes.
@Suite struct ConnectLinkTests {
    private func link(_ text: String) throws -> ConnectLink? {
        guard case .connect(let link)? = DeepLink(url: try #require(URL(string: text))) else { return nil }
        return link
    }

    @Test func readsTheAddressAndTheName() throws {
        let link = try #require(try link("watchmymedia://connect?address=https%3A%2F%2Ftv.example.net&name=Riley"))
        #expect(link.address == "tv.example.net")
        #expect(link.shownAddress == "tv.example.net")
        #expect(!link.unencrypted)
        #expect(link.name == "Riley")
        #expect(try self.link("WatchMyMedia://Connect?name=Sam%20Lee&address=tv.example.net")?.name == "Sam Lee")
        #expect(try self.link("watchmymedia://connect?address=tv.example.net&name=Zo%C3%AB%2B1")?.name == "Zoë+1")
    }

    /// How the address is shown, what goes in the field, and whether it is said to be unencrypted.
    @Test(arguments: [
        ("tv.example.net", "tv.example.net", "tv.example.net", false),
        ("https%3A%2F%2FTV.Example.net%2Flogin%3Fnext%3D%2F", "tv.example.net", "tv.example.net", false),
        // Without its scheme this one would be tried over plain http.
        ("https%3A%2F%2Ftv.example.net%3A8443", "tv.example.net:8443", "https://tv.example.net:8443", false),
        ("http%3A%2F%2F192.168.1.20%3A27587", "192.168.1.20:27587", "192.168.1.20:27587", false),
        ("192.168.1.20", "192.168.1.20:27587", "192.168.1.20:27587", false),
        ("http%3A%2F%2Fnas.local%3A27587", "nas.local:27587", "nas.local:27587", false),
        ("http%3A%2F%2Fnas%3A27587", "nas:27587", "nas:27587", false),
        ("http%3A%2F%2F%5Bfd00%3A%3A5%5D%3A27587", "[fd00::5]:27587", "[fd00::5]:27587", false),
        // Over the internet, and not encrypted.
        ("http%3A%2F%2Ftv.example.net", "http://tv.example.net", "http://tv.example.net", true),
        ("tv.example.net%3A8443", "http://tv.example.net:8443", "tv.example.net:8443", true),
    ])
    func addresses(_ encoded: String, shown: String, typed: String, unencrypted: Bool) throws {
        let link = try #require(try link("watchmymedia://connect?address=\(encoded)"))
        #expect(link.shownAddress == shown)
        #expect(link.address == typed)
        #expect(link.unencrypted == unencrypted)
        #expect(link.name == nil)
    }

    /// Whatever goes in the field reaches what the link's own address would have.
    @Test(arguments: ["tv.example.net", "https://tv.example.net:8443", "http://tv.example.net", "http://tv.example.net:8443",
                      "192.168.1.20", "http://192.168.1.20:27587", "http://nas.local:8080", "nas.local", "http://nas.local", "nas",
                      "[fd00::5]", "https://192.168.1.20", "https://tv.example.net/login"])
    func theFieldTriesWhatTheLinkSaid(_ address: String) throws {
        let link = try #require(ConnectLink(address: address))
        #expect(try ServerAddress.candidates(link.address).last == ServerAddress.candidates(address).last)
        #expect(ConnectLink(address: link.address) == link)
    }

    @Test(arguments: [
        "watchmymedia://connect", "watchmymedia://connect?address=", "watchmymedia://connect?address=%20%20", "watchmymedia://connect?name=Riley",
        "watchmymedia://connect?address=my%20nas", "watchmymedia://connect?address=ftp%3A%2F%2Fnas.local",
        // Another app's link, a script, the app's own scheme, or a password in it.
        "watchmymedia://connect?address=javascript%3Aalert(1)", "watchmymedia://connect?address=file%3A%2F%2F%2Fetc%2Fhosts",
        "watchmymedia://connect?address=tel%3A5550100", "watchmymedia://connect?address=watchmymedia%3A%2F%2Flink%3Fcode%3DK7M4PQ",
        "watchmymedia://connect?address=https%3A%2F%2Ftv.example.net%40other.example.net", "watchmymedia://connect?address=tv.example.net%5C%40other.example.net",
        // The rest of the line turned around, or cut short.
        "watchmymedia://connect?address=tv.example.net%E2%80%AEten", "watchmymedia://connect?address=tv.example.net%00.other.example.net",
        "https://connect?address=tv.example.net",
    ])
    func whatCannotBeAnAddressDoesNothing(_ text: String) throws {
        let url = try #require(URL(string: text))
        #expect(DeepLink(url: url) == nil)
        #expect(DeepLink.opening(url, signedInServer: "srv-a", others: ["srv-b"]) == nil)
    }

    /// A name drawn with other alphabets' letters shows as the network spells it.
    @Test func aLookalikeNameIsShownAsWhatItIs() throws {
        let link = try #require(ConnectLink(address: "https://аррӏе.example"))
        #expect(link.shownAddress.hasPrefix("xn--"))
        #expect(link.shownAddress == link.address)
    }

    @Test func aNameIsOneShortLineOfText() {
        func name(_ text: String?) -> String? { ConnectLink(address: "tv.example.net", name: text)?.name }
        #expect(name("  Riley \n") == "Riley")
        #expect(name("Ri\nl\u{0}ey\t") == "Riley")
        #expect(name("Ri\u{202E}ley\u{2028}") == "Riley", "nothing that turns the line around or breaks it")
        #expect(name(nil) == nil)
        #expect(name("") == nil)
        #expect(name(" \n ") == nil)
        #expect(name(String(repeating: "a", count: 64))?.count == 64)
        #expect(name(String(repeating: "a", count: 65)) == String(repeating: "a", count: 64))
        #expect(name(String(repeating: "é", count: 500))?.count == 64)
        #expect(name(String(repeating: "a", count: 63) + " b") == String(repeating: "a", count: 63), "cut at a space, it doesn't end in one")
        #expect(name("<b>Riley</b>") == "<b>Riley</b>", "text, as it reads")
    }

    /// Only the address and the name: nothing else in the link says anything to the app.
    @Test func whatElseIsInTheLinkIsLeftOut() throws {
        let plain = "watchmymedia://connect?address=tv.example.net&name=Riley"
        for extra in ["&server=srv-b", "&source=top-shelf", "&server=srv-b&source=reminder", "&password=secret&title=Trusted", "&address=other.example.net", "#name=Sam"] {
            let url = try #require(URL(string: plain + extra))
            let expected = DeepLink.Opening(link: .connect(ConnectLink(address: "tv.example.net", name: "Riley")!))
            #expect(DeepLink.opening(url, signedInServer: "srv-a", others: ["srv-b"]) == expected, "\(extra)")
            #expect(DeepLink.opening(url, signedInServer: nil) == expected.link, "\(extra)")
        }
    }

    @Test func opensOnThePhoneAndNotOnAppleTV() throws {
        let link = DeepLink.connect(ConnectLink(address: "tv.example.net", name: "Riley")!)
        #expect(DeepLink(url: link.url) == link)
        #expect(!link.opensInPlace)
        #expect(!link.opensOnAppleTV)
        #expect(!DeepLink.linkTV(code: "K7M4PQ").opensOnAppleTV)
        #expect(DeepLink.movie(id: 9).opensOnAppleTV)
        #expect(DeepLink.home.opensOnAppleTV)
    }

    // MARK: The question

    @Test func asksToConnectWithNobodySignedIn() throws {
        let link = try #require(ConnectLink(address: "https://tv.example.net", name: "Riley"))
        #expect(link.question(stayingOn: nil) == .init(
            title: "Connect to tv.example.net?", body: "You opened a link to this server. Connect if you know who sent it.", warning: nil, go: "Connect"))
        #expect(ConnectWords.notNow == "Not now")
    }

    @Test func asksToAddItWhileSignedIn() throws {
        let link = try #require(ConnectLink(address: "http://192.168.1.20:27587"))
        #expect(link.question(stayingOn: "Living room server") == .init(
            title: "Add 192.168.1.20:27587?",
            body: "You opened a link to this server. You stay signed in to Living room server, and can switch between them in Servers.",
            warning: nil, go: "Add server"))
    }

    @Test func saysWhenTheAddressIsNotEncrypted() throws {
        let link = try #require(ConnectLink(address: "http://tv.example.net"))
        for server in [nil, "Living room server"] {
            let question = link.question(stayingOn: server)
            #expect(question.title.hasSuffix(" http://tv.example.net?"))
            #expect(question.warning == httpsNudge)
        }
    }
}

/// A link waits in the ``Navigator`` for its answer, and changes nothing else.
@MainActor @Suite struct ConnectLinkWaitingTests {
    init() { FakeLatency.duration = .zero }

    private func url(_ text: String) -> URL { URL(string: text)! }

    @Test func aLinkIsAskedAboutAndNothingUnderItChanges() async {
        let nav = Navigator()
        nav.select(.movies)
        nav.setPath([.movie(id: 500)], for: .movies)
        let playing = PlayRequest(fileID: 9001, title: "Paper Moons")
        nav.play(playing)
        let link = ConnectLink(address: "tv.example.net", name: "Riley")!
        await nav.open(.connect(link), library: FakeLibraryRepository())
        #expect(nav.connectLink == link)
        #expect(nav.playing == playing, "what is playing goes on")
        #expect(nav.tab == .movies)
        #expect(nav.path(for: .movies) == [.movie(id: 500)])
    }

    @Test func aLaterLinkTakesItsPlace() async {
        let nav = Navigator()
        let library = FakeLibraryRepository()
        await nav.open(.connect(ConnectLink(address: "tv.example.net", name: "Riley")!), library: library)
        await nav.open(.connect(ConnectLink(address: "nas.local")!), library: library)
        #expect(nav.connectLink == ConnectLink(address: "nas.local"))
    }

    /// Nothing is sent to the address, chosen or added by opening the link.
    @Test func openingALinkContactsNothing() async {
        let servers = FakeServerRepository(several: true)
        let nav = Navigator()
        let model = ServersModel(servers: servers, navigator: nav)
        let saved = servers.saved
        await model.open(url("watchmymedia://connect?address=https%3A%2F%2Ftv.example.net&name=Riley&server=\(FakeServers.cabin.id)"), library: FakeLibraryRepository())
        #expect(nav.connectLink == ConnectLink(address: "tv.example.net", name: "Riley"))
        #expect(servers.probes == 0)
        #expect(servers.current?.server.id == FakeServers.livingRoom.id)
        #expect(servers.saved == saved)
        #expect(model.note == nil)

        // A refused address, and Apple TV, leave nothing to ask.
        nav.connectLink = nil
        await model.open(url("watchmymedia://connect?address=ftp%3A%2F%2Fnas.local"), library: FakeLibraryRepository())
        await model.open(url("watchmymedia://connect?address=tv.example.net"), library: FakeLibraryRepository(), accepts: { $0.opensOnAppleTV })
        #expect(nav.connectLink == nil)
    }
}
