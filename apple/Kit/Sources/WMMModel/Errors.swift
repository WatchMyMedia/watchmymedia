import Foundation

/// A request that failed. `message` is the server's detail when it sent one,
/// ready to show as it is.
public struct APIError: Error, LocalizedError, Equatable, Sendable {
    /// The HTTP status; nil when the request never got an answer.
    public let status: Int?
    public let message: String
    /// The refusal's problem type (`https://watchmy.media/problems/…`), when the server named one.
    public let problemType: String?

    public init(status: Int?, message: String, problemType: String? = nil) {
        self.status = status
        self.message = message
        self.problemType = problemType
    }

    public var errorDescription: String? { message }
}

/// The server's API level is below ``requiredAPILevel``.
public struct ServerTooOldError: Error, LocalizedError, Equatable, Sendable {
    public let server: Server

    public init(server: Server) { self.server = server }

    public var errorDescription: String? {
        "\(server.name) runs version \(server.version), which is too old for this app. Update the server."
    }
}

/// Nothing answered at an address someone typed or this device keeps.
public struct ServerUnreachableError: Error, LocalizedError, Equatable, Sendable {
    /// The address as it was given.
    public let address: String
    /// It only works at the server's own home (``isHomeOnlyHost(_:)``).
    public let homeOnly: Bool

    public init(address: String, homeOnly: Bool) {
        self.address = address
        self.homeOnly = homeOnly
    }

    public var errorDescription: String? { "Couldn't reach \(address). Check the address and that the server is running." }
}

/// What was typed can't be a server's address.
public let notAServerAddress = APIError(status: nil, message: "That doesn't look like a server address. Try one like 192.168.1.20 or nas.local.")

/// Not signed in, or the session was revoked: show sign-in.
public struct SignedOutError: Error, LocalizedError, Equatable, Sendable {
    public init() {}

    public var errorDescription: String? { "Signed out" }
}

extension Error {
    /// What a screen shows for this error: the server's message, or the
    /// system's description of a network failure.
    public var displayMessage: String {
        if let described = self as? LocalizedError, let text = described.errorDescription { return text }
        return localizedDescription
    }
}
