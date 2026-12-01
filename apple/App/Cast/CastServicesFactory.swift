import Foundation
import WMMCast
import WMMModel

@MainActor
enum CastServicesFactory {
    static func make(services: AppServices, arguments: [String]) -> CastService {
        // The fakes are for debug builds only, as in ServicesFactory.
        #if DEBUG
        if arguments.contains(where: { $0.hasPrefix("-fakes") }) {
            let gateway = FakeCastGateway()
            // At API level 35 the remote has Sound and Subtitle timing, as the fakes' server does.
            if arguments.contains("-fakesDialogue") { gateway.apiLevel = ServerFeatures.Level.dialogueAndSubtitles }
            let transport = FakeCastTransport()
            transport.failLoads = arguments.contains("-fakesCastError")
            let service = CastService(gateway: gateway, transport: transport, client: services.client)
            if arguments.contains("-fakesCast") || arguments.contains("-fakesCastError") || arguments.contains("-fakesCastStopped") { transport.connect() }
            // The server stops what is cast 5 s after it starts, as for a title hidden from the person.
            if arguments.contains("-fakesCastStopped") {
                Task {
                    while transport.loads.isEmpty { try? await Task.sleep(for: .milliseconds(250)) }
                    try? await Task.sleep(for: .seconds(5))
                    transport.stopByServer("This title isn't available any more.")
                }
            }
            return service
        }
        #endif
        return CastService(gateway: services.casting, transport: GoogleCastTransport(), client: services.client)
    }
}
