import Foundation
import Security

/// Where the key the server made for this Mac is kept.
protocol WorkerKeyStore {
    func read() throws -> String?
    func save(_ key: String) throws
    func delete() throws
}

/// The key in the Keychain, as a generic password only this app reads: in
/// the data protection keychain, where a build can reach it. That needs the
/// app signed with a provisioning profile naming its keychain access group:
/// a Developer ID build with only an app group gets errSecMissingEntitlement
/// (checked on macOS 27.3). A build without one keeps the key in the login
/// keychain; one with one moves a key kept there over the first time it
/// reads it.
struct KeychainWorkerKeys: WorkerKeyStore {
    var service = "media.watchmy.WatchMyMedia.worker"
    var account = "key"

    struct Failure: Error, Equatable {
        let status: OSStatus
    }

    private func query(protected: Bool) -> [String: Any] {
        var q: [String: Any] = [kSecClass as String: kSecClassGenericPassword,
                                kSecAttrService as String: service,
                                kSecAttrAccount as String: account]
        if protected { q[kSecUseDataProtectionKeychain as String] = true }
        return q
    }

    /// Without the entitlement, the data protection keychain isn't there.
    private static func unavailable(_ status: OSStatus) -> Bool {
        status == errSecMissingEntitlement
    }

    func read() throws -> String? {
        do {
            if let key = try read(protected: true) { return key }
        } catch let failure as Failure where Self.unavailable(failure.status) {
            return try read(protected: false)
        }
        // Once: from the login keychain, where releases before kept it.
        guard let key = try read(protected: false) else { return nil }
        do {
            try save(key, protected: true)
        } catch let failure as Failure where Self.unavailable(failure.status) {
            // Reading finds nothing there without the entitlement; writing says why.
            return key
        }
        try? delete(protected: false)
        return key
    }

    func save(_ key: String) throws {
        do {
            try save(key, protected: true)
        } catch let failure as Failure where Self.unavailable(failure.status) {
            try save(key, protected: false)
        }
    }

    func delete() throws {
        do {
            try delete(protected: true)
        } catch let failure as Failure where Self.unavailable(failure.status) {}
        try delete(protected: false)
    }

    private func read(protected: Bool) throws -> String? {
        var q = query(protected: protected)
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        let status = SecItemCopyMatching(q as CFDictionary, &item)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let data = item as? Data else { throw Failure(status: status) }
        return String(data: data, encoding: .utf8)
    }

    private func save(_ key: String, protected: Bool) throws {
        let data = Data(key.utf8)
        let query = query(protected: protected)
        let updated = SecItemUpdate(query as CFDictionary, [kSecValueData as String: data] as CFDictionary)
        if updated == errSecSuccess { return }
        guard updated == errSecItemNotFound else { throw Failure(status: updated) }
        var add = query
        add[kSecValueData as String] = data
        add[kSecAttrLabel as String] = "WatchMyMedia worker key"
        // Only on this Mac, and only once someone has logged in.
        add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let status = SecItemAdd(add as CFDictionary, nil)
        guard status == errSecSuccess else { throw Failure(status: status) }
    }

    private func delete(protected: Bool) throws {
        let status = SecItemDelete(query(protected: protected) as CFDictionary)
        guard status == errSecSuccess || status == errSecItemNotFound else { throw Failure(status: status) }
    }
}

/// The worker program makes its key when it asks to join, its own Ed25519
/// private key (`wmo_…`), in `<worker dir>/key` (mode 0600). Once approved,
/// the app moves it to the Keychain and deletes the file, and gives the key
/// back to the program as its stdin's first line on later starts
/// (WATCHMYMEDIA_WORKER_KEY_STDIN), never in its environment. A worker
/// run as the system service keeps it in that file instead, since the login
/// Keychain is locked before anyone logs in.
enum WorkerKeyHandoff {
    static func keyFile(in folder: URL) -> URL {
        folder.appendingPathComponent("key")
    }

    /// Besides its key, what makes the program this machine on its server:
    /// the server's key, pinned when it first joined, and the machine's ID.
    static let identityFiles = ["server.json", "machine-id"]

    /// Writes the key for a program that reads it from its folder. It never
    /// writes over a key the program has.
    static func write(_ key: String, to folder: URL) throws {
        try create(Data(key.utf8), at: keyFile(in: folder))
    }

    /// Copies the identity files from one program's folder to another's,
    /// replacing what that one had, for it to join as the same machine.
    static func copyIdentity(from source: URL, to destination: URL) throws {
        for name in identityFiles {
            guard let data = try? Data(contentsOf: source.appendingPathComponent(name)) else { continue }
            let file = destination.appendingPathComponent(name)
            let temporary = destination.appendingPathComponent(".\(name).\(UUID().uuidString)")
            try create(data, at: temporary)
            guard rename(temporary.path, file.path) == 0 else {
                try? FileManager.default.removeItem(at: temporary)
                throw CocoaError(.fileWriteUnknown, userInfo: [NSFilePathErrorKey: file.path])
            }
        }
    }

    /// A new file only this user reads, from the moment it exists.
    private static func create(_ data: Data, at file: URL) throws {
        let descriptor = open(file.path, O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC, 0o600)
        guard descriptor >= 0 else { throw CocoaError(.fileWriteNoPermission, userInfo: [NSFilePathErrorKey: file.path]) }
        let handle = FileHandle(fileDescriptor: descriptor, closeOnDealloc: true)
        do {
            try handle.write(contentsOf: data)
        } catch {
            try? FileManager.default.removeItem(at: file)
            throw error
        }
    }

    /// Whether a folder may go without losing the key: it has no key file,
    /// or the store holds the same key.
    static func storeHolds(keyIn folder: URL, _ store: WorkerKeyStore) -> Bool {
        let file = keyFile(in: folder)
        guard FileManager.default.fileExists(atPath: file.path) else { return true }
        guard let data = try? Data(contentsOf: file) else { return false }
        let key = String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
        return key.isEmpty || (try? store.read()) == key
    }

    /// Moves a key file into the store, or copies it when not `removing`.
    /// True when there was one. The file goes only once the store holds the
    /// same key.
    @discardableResult
    static func adopt(from folder: URL, into store: WorkerKeyStore, removing: Bool = true) throws -> Bool {
        let file = keyFile(in: folder)
        guard let data = try? Data(contentsOf: file) else { return false }
        let key = String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
        if !key.isEmpty {
            try store.save(key)
            guard try store.read() == key else { throw KeychainWorkerKeys.Failure(status: errSecDecode) }
        }
        if removing { try FileManager.default.removeItem(at: file) }
        return !key.isEmpty
    }
}
