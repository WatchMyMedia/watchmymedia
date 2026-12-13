import Foundation
import HTTPTypes
import OpenAPIRuntime
import OpenAPIURLSession
import WMMAPI

/// The API calls that wait on an AI model, and how long the app waits for
/// one. The server gives a model two minutes, and a small or busy one can
/// use most of them; with the usual limit the app gave up first and the
/// answer, already paid for, was thrown away. So these calls go on a
/// session of their own with a longer limit, a little past the server's,
/// so its own answer or failure arrives first. Every other call keeps the
/// usual limit, so a server that has gone away is still noticed quickly.
enum ModelCalls {
    /// How long the app waits on a call that waits on a model.
    static let timeLimit: TimeInterval = 130

    /// How long it waits on any other call.
    static let usualLimit: TimeInterval = 30

    /// The operations that wait on a model: a question about a moment, a
    /// question to the library, and making a recap.
    static let operations: Set<String> = [
        Operations.AskAboutScene.id,
        Operations.AskLibrary.id,
        Operations.MakeShowRecap.id,
    ]

    static func waitsOnAModel(_ operationID: String) -> Bool {
        operations.contains(operationID)
    }
}

/// Sends the calls that wait on a model on `models` and every other on `usual`.
struct ModelCallsTransport: ClientTransport {
    let usual: any ClientTransport
    let models: any ClientTransport

    func send(_ request: HTTPRequest, body: HTTPBody?, baseURL: URL, operationID: String) async throws -> (HTTPResponse, HTTPBody?) {
        let transport = ModelCalls.waitsOnAModel(operationID) ? models : usual
        return try await transport.send(request, body: body, baseURL: baseURL, operationID: operationID)
    }
}
