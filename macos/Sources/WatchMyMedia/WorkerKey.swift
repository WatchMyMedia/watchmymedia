import Foundation
import Security

/// Where the key the server made for this Mac is kept.
protocol WorkerKeyStore {
    func read() throws -> String?
    func save(_ key: String) throws
    func delete() throws
}

/// The key in the login keychain, as a generic password.
///
/// Not the data protection keychain: that needs the app signed with a
/// provisioning profile naming a keychain access group, which a Developer
/// ID build doesn't have (errSecMissingEntitlement, checked on macOS 27.3).
/// An item added to the login keychain without an access of its own gets
/// the default one, which trusts only the app that added it, by its code
/// signature: an update signed the same way reads it, and any other app
/// has to ask the person. The login keychain doesn't sync, so the key
/// stays on this Mac.
struct KeychainWorkerKeys: WorkerKeyStore {
    var service = "media.watchmy.WatchMyMedia.worker"
    var account = "key"

    struct Failure: Error, Equatable {
        let status: OSStatus
    }

    /// The item, in the login keychain and nowhere else.
    var query: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: service,
         kSecAttrAccount as String: account,
         kSecUseDataProtectionKeychain as String: false]
    }

    /// What a new item is added with: no kSecAttrAccess, so the default
    /// access trusts only this app.
    func addition(_ key: String) -> [String: Any] {
        var add = query
        add[kSecValueData as String] = Data(key.utf8)
        add[kSecAttrLabel as String] = "WatchMyMedia worker key"
        add[kSecAttrDescription as String] = "Proves this Mac to the server it converts for"
        return add
    }

    func read() throws -> String? {
        var q = query
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        let status = SecItemCopyMatching(q as CFDictionary, &item)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let data = item as? Data else { throw Failure(status: status) }
        return String(data: data, encoding: .utf8)
    }

    func save(_ key: String) throws {
        let updated = SecItemUpdate(query as CFDictionary, [kSecValueData as String: Data(key.utf8)] as CFDictionary)
        if updated == errSecSuccess { return }
        guard updated == errSecItemNotFound else { throw Failure(status: updated) }
        let status = SecItemAdd(addition(key) as CFDictionary, nil)
        guard status == errSecSuccess else { throw Failure(status: status) }
    }

    func delete() throws {
        let status = SecItemDelete(query as CFDictionary)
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
